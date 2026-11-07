"""Offline candidate for a one-pass long dubbing broker profile.

The broker pins /source.mp4 and stages immutable fixed-name inputs. It owns the
output FIFO and physical reservation. No public API or production activation.
"""
import hashlib
import json
import math
import os
from pathlib import Path
import re
import stat
import subprocess
import sys
import tempfile

from direct_render_candidate import build_graph, MAX_SOURCE_MS, MAX_OUTPUT_MS
from extract_profile import probe
from runtime import bounded_run
from timing import CLIError

MAX_SOURCE = 16 * 1024**3
MAX_VOICE = 768 * 1024**2
MAX_ASS = 4 * 1024**2
MAX_MANIFEST = 2 * 1024**2
MAX_SECONDS = 4 * 60 * 60


def _regular(path, limit):
    if path.is_symlink():
        raise CLIError('Entrée invalide')
    try:
        st = path.stat()
    except OSError:
        raise CLIError('Entrée absente') from None
    if not stat.S_ISREG(st.st_mode) or not 0 < st.st_size <= limit:
        raise CLIError('Entrée hors limites')
    return st


def _verify(path, expected, limit):
    st = _regular(path, limit)
    if (not isinstance(expected, dict) or set(expected) != {'size', 'sha256'}
        or type(expected['size']) is not int or expected['size'] != st.st_size
        or not isinstance(expected['sha256'], str) or not re.fullmatch('[0-9a-f]{64}', expected['sha256'])):
        raise CLIError('Identité invalide')
    digest = hashlib.sha256()
    with path.open('rb') as handle:
        while block := handle.read(1024 * 1024): digest.update(block)
    if digest.hexdigest() != expected['sha256']:
        raise CLIError('Empreinte différente')
    return st


def _voice_duration(path):
    try:
        raw = subprocess.check_output(['ffprobe', '-v', 'error', '-protocol_whitelist', 'file,pipe',
            '-show_entries', 'stream=codec_type,codec_name,channels,sample_rate:format=duration',
            '-of', 'json', str(path)], stdin=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=30,
            env={'PATH': '/usr/bin:/bin', 'LANG': 'C.UTF-8'})
        if len(raw) > 32768: raise ValueError()
        payload = json.loads(raw)
        streams = payload['streams']
        if (len(streams) != 1 or streams[0].get('codec_type') != 'audio'
            or streams[0].get('codec_name') != 'flac' or streams[0].get('channels') != 1
            or streams[0].get('sample_rate') != '48000'):
            raise ValueError()
        duration_value = payload.get('format', {}).get('duration')
        if duration_value is None or duration_value == 'N/A':
            # FLAC written to a FIFO has no seekable STREAMINFO duration.
            # Decode without creating a PCM file, and use FFmpeg's last
            # timestamp. Input and output are bounded by broker policy.
            progress = subprocess.check_output(['ffmpeg', '-nostdin', '-v', 'error',
                '-protocol_whitelist', 'file,pipe', '-i', str(path), '-map', '0:a:0',
                '-stats_period', '30', '-progress', 'pipe:1', '-f', 'null', '-'],
                stdin=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=900,
                env={'PATH': '/usr/bin:/bin', 'LANG': 'C.UTF-8'})
            if len(progress) > 32768: raise ValueError()
            values = re.findall(rb'(?m)^out_time_us=(\d+)$', progress)
            if not values: raise ValueError()
            duration = int(values[-1]) / 1000000
        else:
            duration = float(duration_value)
        if not math.isfinite(duration) or duration <= 0: raise ValueError()
        return duration
    except (subprocess.SubprocessError, OSError, KeyError, ValueError, TypeError):
        raise CLIError('Piste française invalide') from None


def _subtitles(path, width, height, output_ms):
    try:
        text = path.read_text(encoding='utf-8')
    except (OSError, UnicodeError):
        raise CLIError('Sous-titres invalides') from None
    if (not text.startswith('[Script Info]') or '[Events]' not in text
        or '[V4+ Styles]' not in text or '[Fonts]' in text or '[Graphics]' in text
        or any(ord(c) < 32 and c not in '\n\r\t' for c in text)
        or not re.search(r'(?m)^PlayResX:\s*'+str(width)+r'\s*$', text)
        or not re.search(r'(?m)^PlayResY:\s*'+str(height)+r'\s*$', text)):
        raise CLIError('Sous-titres S1 invalides')
    def timestamp(value):
        match = re.fullmatch(r'(\d{1,2}):([0-5]\d):([0-5]\d)\.(\d{2})', value)
        if not match: raise CLIError('Horodatage S1 invalide')
        h, m, s, cs = map(int, match.groups())
        return ((h * 60 + m) * 60 + s) * 1000 + cs * 10
    last_end = count = 0
    for line in text.splitlines():
        if not line.startswith('Dialogue:'): continue
        fields = line.split(',', 9)
        if len(fields) != 10: raise CLIError('Événement S1 invalide')
        start, end = timestamp(fields[1].strip()), timestamp(fields[2].strip())
        if start < last_end or end <= start or end > output_ms + 100:
            raise CLIError('Sous-titre hors limites ou chevauchant')
        last_end, count = end, count + 1
        if count > 50000: raise CLIError('Trop de sous-titres')
    if count == 0: raise CLIError('Sous-titres absents')
    return text


def validate(source, inputs):
    source, inputs = Path(source), Path(inputs)
    manifest = inputs / 'manifest.json'
    _regular(manifest, MAX_MANIFEST)
    try:
        def unique(pairs):
            obj = {}
            for key, value in pairs:
                if key in obj: raise ValueError()
                obj[key] = value
            return obj
        data = json.loads(manifest.read_bytes(), object_pairs_hook=unique)
    except (ValueError, UnicodeError):
        raise CLIError('Manifeste invalide') from None
    keys = {'version', 'source', 'voice', 'subtitles', 'source_ms', 'output_ms', 'fps', 'width', 'height', 'pieces', 'windows'}
    if not isinstance(data, dict) or set(data) != keys or type(data['version']) is not int or data['version'] != 1:
        raise CLIError('Manifeste invalide')
    for key, maximum in [('source_ms', MAX_SOURCE_MS), ('output_ms', MAX_OUTPUT_MS), ('width', 1920), ('height', 1080)]:
        if type(data[key]) is not int or not 0 < data[key] <= maximum:
            raise CLIError('Paramètres hors limites')
    voice, ass = inputs / 'voice.flac', inputs / 'subtitles.ass'
    for path, expected, limit in ((source, data['source'], MAX_SOURCE), (voice, data['voice'], MAX_VOICE), (ass, data['subtitles'], MAX_ASS)):
        _verify(path, expected, limit)
    video, audio, duration = probe(source)
    if (video.get('width') != data['width'] or video.get('height') != data['height']
        or abs(duration * 1000 - data['source_ms']) > 100):
        raise CLIError('Durée ou dimensions source différentes')
    if abs(_voice_duration(voice) * 1000 - data['output_ms']) > 100:
        raise CLIError('Durée vocale différente du plan')
    pieces = data['pieces']
    graph = build_graph(pieces, data['fps'], data['windows'])
    if pieces[-1]['source_end_ms'] != data['source_ms'] or pieces[-1]['output_end_ms'] != data['output_ms']:
        raise CLIError('Plan incomplet')
    return graph, _subtitles(ass, data['width'], data['height'], data['output_ms']), voice


def run(source, inputs, output):
    output = Path(output)
    if output.is_symlink(): raise CLIError('Sortie invalide')
    try: mode = output.stat().st_mode
    except OSError: raise CLIError('Sortie absente') from None
    if not stat.S_ISFIFO(mode): raise CLIError('Flux de sortie requis')
    graph, subtitles, voice = validate(source, inputs)
    # Only the broker receives the stream and publishes after it has finished,
    # synced, decoded, and checked the planned duration and identity.
    with tempfile.TemporaryDirectory(prefix='direct-render-') as tmp:
        tmp = Path(tmp)
        (tmp / 'subtitles.ass').write_text(subtitles, encoding='utf-8')
        (tmp / 'graph.txt').write_text(graph, encoding='utf-8')
        bounded_run(['ffmpeg', '-nostdin', '-v', 'error', '-threads', '2', '-protocol_whitelist', 'file,pipe',
            '-i', str(source), '-protocol_whitelist', 'file,pipe', '-i', str(voice), '-filter_complex_threads', '1', '-filter_complex_script', 'graph.txt',
            '-map', '[v]', '-map', '[a]', '-c:v', 'libx264', '-preset', 'veryfast', '-crf', '20',
            # Fragmented MP4 without an edit list otherwise starts x264's
            # B-frame video two frames after audio. Keep both clocks at zero.
            '-threads', '2', '-bf', '0', '-pix_fmt', 'yuv420p', '-c:a', 'aac', '-b:a', '128k', '-map_metadata', '-1',
            '-metadata', 'comment=Voice reference: CML-TTS, Kyutai and ai-coustics; modified and synthesized; CC BY 4.0; https://huggingface.co/kyutai/tts-voices#cml-ttsfr ; https://creativecommons.org/licenses/by/4.0/',
            '-movflags', 'frag_keyframe+empty_moov+default_base_moof', '-f', 'mp4', '-y', str(output)], cwd=tmp, timeout=MAX_SECONDS)


if __name__ == '__main__':
    try:
        if len(sys.argv) != 1: raise CLIError('Paramètres interdits')
        run('/source.mp4', '/inputs', '/outputs/result.mp4')
    except Exception:
        print('Rendu isolé impossible', file=sys.stderr)
        raise SystemExit(1)
