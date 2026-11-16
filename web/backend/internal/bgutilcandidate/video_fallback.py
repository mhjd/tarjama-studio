"""One video-format retry, only after a typed CDN media403, same extraction.

Uses the audio guard's cumulative byte/deadline/file limits. Never extracts,
probes, changes client, obtains a token or relaxes transport protections.
"""
from urllib.parse import parse_qs, urlsplit
from audio_fallback import AudioFallback, is_media_url

VIDEO_SELECTOR = 'bv*[height<=1080][protocol=https]/b[height<=1080][protocol=https]'


def is_video_invocation(argv):
    return argv.count('--format') == 1 and argv[argv.index('--format') + 1:][:1] == [VIDEO_SELECTOR]


def codec_family(value):
    if isinstance(value, str):
        for prefix, name in (('av01', 'av1'), ('avc1', 'h264'), ('h264', 'h264'), ('vp09', 'vp9'), ('vp9', 'vp9')):
            if value.startswith(prefix): return name
    return 'other'


def binding(info):
    # Transient equality only; none of these values is ever emitted in traces.
    url = info.get('url')
    if not is_media_url(url) or len(url) > 65536:
        return None
    query = parse_qs(urlsplit(url).query, keep_blank_values=True, max_num_fields=128)
    values = []
    for name in ('c', 'cver', 'pot'):
        values.append(tuple(query.get(name, ())))
        if len(values[-1]) > 1: return None
    return (info.get('__yt_dlp_client'), *values)


class VideoFallback(AudioFallback):
    selector = VIDEO_SELECTOR

    def describe(self, info):
        value = super().describe(info)
        value['codec'] = codec_family(info.get('vcodec'))
        value['kind'] = 'video_only' if info.get('acodec') == 'none' else 'combined'
        return value

    def alternative(self, ydl, info):
        if ydl.params.get('check_formats') not in (None, False): return None
        formats = info.get('formats')
        if not isinstance(formats, list) or len(formats) > 1024: return None
        try:
            original_binding = binding(info)
        except (ValueError, TypeError):
            return None
        if original_binding is None: return None
        candidates = []
        for fmt in formats:
            if not isinstance(fmt, dict): continue
            try: same_binding = binding(fmt) == original_binding
            except (ValueError, TypeError): continue
            height, width = fmt.get('height'), fmt.get('width')
            if (fmt.get('format_id') == info.get('format_id') or fmt.get('url') == info.get('url')
                    or fmt.get('language') != info.get('language') or not same_binding
                    or fmt.get('protocol') != 'https' or not is_media_url(fmt.get('url'))
                    or fmt.get('has_drm') or fmt.get('__needs_testing')
                    or type(height) is not int or not 0 < height <= 1080
                    or width is not None and (type(width) is not int or not 0 < width <= 1920)
                    or codec_family(fmt.get('vcodec')) == 'other'
                    or 'http_headers' in fmt and fmt['http_headers'] != info.get('http_headers')):
                continue
            candidates.append(fmt)
        selected = ydl._select_formats(candidates, ydl.build_format_selector(self.selector))
        if len(selected) != 1 or codec_family(selected[0].get('vcodec')) == 'other': return None
        return selected[0]
