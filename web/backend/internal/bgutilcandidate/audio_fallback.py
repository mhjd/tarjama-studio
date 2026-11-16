"""Private candidate: at most two official formats, only after media HTTP 403.

No extraction, client, token or transport fallback. One cumulative media-body
budget and one deadline cover both formats and native retries. The outer Go
30-minute timeout and broker quotas remain authoritative and unchanged.
"""
import contextlib
import os
import re
import stat
import time
from pathlib import Path
from urllib.parse import urlsplit

AUDIO_SELECTOR = 'ba[protocol=https]/b[height<=1080][protocol=https]'
MAX_BYTES = 1073741824
MAX_SECONDS = 1800
PROXY = 'http://127.0.0.1:18080'


class AudioLimit(Exception):
    pass


class AudioDeadline(AudioLimit):
    pass


def is_audio_invocation(argv):
    return argv.count('--format') == 1 and argv[argv.index('--format') + 1:][:1] == [AUDIO_SELECTOR]


def is_media_url(url):
    try:
        parsed = urlsplit(url)
        return (parsed.scheme == 'https' and parsed.port in (None, 443)
                and parsed.username is None and parsed.password is None
                and (parsed.hostname or '').endswith('.googlevideo.com')
                and parsed.path == '/videoplayback')
    except (ValueError, TypeError):
        return False


def media_403(error):
    from yt_dlp.networking.exceptions import HTTPError
    from yt_dlp.utils import DownloadError
    for _ in range(4):
        if isinstance(error, HTTPError):
            return error.status == 403 and is_media_url(error.response.url)
        if not isinstance(error, DownloadError):
            return False
        info = getattr(error, 'exc_info', None)
        inner = info[1] if isinstance(info, tuple) and len(info) == 3 else None
        if not isinstance(inner, BaseException):
            inner = getattr(error, 'cause', None)
        if inner is error:
            return False
        error = inner
    return False


class AudioFallback:
    selector = AUDIO_SELECTOR
    def __init__(self, enabled=False, output=Path('/outputs'), max_bytes=MAX_BYTES,
                 seconds=MAX_SECONDS, clock=time.monotonic):
        if not 0 < max_bytes <= MAX_BYTES or not 0 < seconds <= MAX_SECONDS:
            raise ValueError('audio_budget_invalid')
        self.enabled = enabled
        self.output = Path(output)
        self.max_bytes = max_bytes
        self.clock = clock
        self.deadline = clock() + seconds
        self.bytes = 0
        self.attempts = []
        self.active = False
        self.success = False
        self.started = False

    def check(self):
        if self.clock() >= self.deadline:
            raise AudioDeadline('audio_global_timeout')
        if self.bytes >= self.max_bytes:
            raise AudioLimit('audio_global_byte_limit')

    def guard_response(self, url, response):
        if not self.enabled or not self.active or not is_media_url(url):
            return
        self.check()
        raw_length = response.headers.get('Content-Length')
        left = int(raw_length) if isinstance(raw_length, str) and re.fullmatch(r'[0-9]{1,12}', raw_length) else None
        if left is not None and left > self.max_bytes - self.bytes:
            response.close()
            raise AudioLimit('audio_global_byte_limit')
        read = response.read

        def bounded_read(amt=None):
            nonlocal left
            if amt == 0:
                return b''
            if self.clock() >= self.deadline:
                raise AudioDeadline('audio_global_timeout')
            if left == 0:
                return b''
            remaining = self.max_bytes - self.bytes
            if remaining <= 0:
                raise AudioLimit('audio_global_byte_limit')
            count = remaining if amt is None or amt < 0 else min(amt, remaining)
            if left is not None:
                count = min(count, left)
            data = read(count)
            self.bytes += len(data)
            if self.clock() >= self.deadline:
                raise AudioDeadline('audio_global_timeout')
            if len(data) > count or self.bytes > self.max_bytes:
                raise AudioLimit('audio_global_byte_limit')
            if left is not None:
                left -= len(data)
            return data
        response.read = bounded_read

    def cleanup(self):
        # Only fixed names in this job's output directory, never a supplied path
        # or glob. No symlinks/hardlinks or directories are followed/removed.
        fd = os.open(self.output, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
        try:
            for name in ('media', 'media.part', 'media.ytdl'):
                try:
                    info = os.stat(name, dir_fd=fd, follow_symlinks=False)
                except FileNotFoundError:
                    continue
                if not stat.S_ISREG(info.st_mode) or info.st_nlink != 1:
                    raise AudioLimit('audio_output_invalid')
                os.unlink(name, dir_fd=fd)
        finally:
            os.close(fd)

    def describe(self, info):
        identifier = info.get('format_id')
        identifier = identifier if isinstance(identifier, str) and re.fullmatch(r'[0-9]{1,6}', identifier) else 'other'
        codec = info.get('acodec', '')
        codec = 'aac' if isinstance(codec, str) and codec.startswith('mp4a.') else codec
        codec = codec if codec in ('aac', 'opus', 'vorbis', 'mp3', 'flac') else 'other'
        return {'attempt': len(self.attempts) + 1, 'format_id': identifier, 'codec': codec,
                'kind': 'audio_only' if info.get('vcodec') == 'none' else 'combined', 'status': 'started'}

    def alternative(self, ydl, info):
        if ydl.params.get('check_formats') not in (None, False):
            return None
        formats = info.get('formats')
        if not isinstance(formats, list) or len(formats) > 1024:
            return None
        candidates = [f for f in formats if isinstance(f, dict)
                      and f.get('format_id') != info.get('format_id')
                      and f.get('url') != info.get('url')
                      and f.get('language') == info.get('language')
                      and f.get('protocol') == 'https' and is_media_url(f.get('url'))
                      and not f.get('has_drm') and not f.get('__needs_testing')]
        selected = ydl._select_formats(candidates, ydl.build_format_selector(AUDIO_SELECTOR))
        if len(selected) != 1 or not selected[0].get('acodec') or selected[0].get('acodec') == 'none':
            return None
        return selected[0]

    @contextlib.contextmanager
    def observe(self):
        if not self.enabled:
            yield self
            return
        from yt_dlp import YoutubeDL
        original = YoutubeDL.dl

        def download(ydl, name, info, subtitle=False, test=False):
            if subtitle or ydl.params.get('format') != self.selector:
                return original(ydl, name, info, subtitle=subtitle, test=test)
            if test:
                raise AudioLimit('audio_format_probe_forbidden')
            if (self.started or Path(name) != self.output / 'media'
                    or not is_media_url(info.get('url')) or info.get('protocol') != 'https'
                    or ydl.params.get('proxy') != PROXY or ydl.params.get('nocheckcertificate')
                    or ydl.params.get('source_address')):
                raise AudioLimit('audio_invocation_invalid')
            if any((self.output / n).exists() or (self.output / n).is_symlink()
                   for n in ('media', 'media.part', 'media.ytdl')):
                raise AudioLimit('audio_output_not_empty')
            self.started = True
            self.active = True
            try:
                for ordinal in range(2):
                    self.check()
                    attempt = self.describe(info)
                    self.attempts.append(attempt)
                    try:
                        result = original(ydl, name, info, subtitle=subtitle, test=test)
                        self.success = result[0] is True
                        attempt['status'] = 'success' if self.success else 'failed'
                        return result
                    except Exception as error:
                        attempt['status'] = ('timeout' if isinstance(error, AudioDeadline) else
                                             'byte_limit' if isinstance(error, AudioLimit) else
                                             'http_403' if media_403(error) else 'failed')
                        if ordinal != 0 or not media_403(error):
                            raise
                        try:
                            self.check()
                        except AudioLimit as stop:
                            attempt['status'] = 'timeout' if isinstance(stop, AudioDeadline) else 'byte_limit'
                            raise
                        alternative = self.alternative(ydl, info)
                        if alternative is None:
                            raise
                        self.cleanup()
                        # Keep the same extracted video/project data; change only
                        # its selected format, without extracting or minting again.
                        info.update(alternative)
                raise AudioLimit('audio_attempt_limit')
            finally:
                self.active = False
                if not self.success:
                    self.cleanup()

        YoutubeDL.dl = download
        try:
            yield self
        finally:
            YoutubeDL.dl = original
