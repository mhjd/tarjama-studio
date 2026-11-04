"""Offline candidate for a broker-pinned source. Not wired to the worker.

The broker, not this program, authenticates the job, hashes the source at
admission and guarantees immutable bytes for the lifetime of the mount.
"""
import json
import math
import os
from pathlib import Path
import re
import stat
import sys
import tempfile

from extract_profile import digest, probe
from runtime import bounded_run
from timing import CLIError

MAX_SOURCE = 16 * 1024**3  # Proposed ceiling, not a storage reservation.
MAX_RESULT = 256 * 1024**2
MAX_WINDOW_MS = 60_000
MAX_MEDIA_MS = 7_200_000
MAX_JSON = 16_384


def read_json(path):
    if path.is_symlink() or not path.is_file() or not 0 < path.stat().st_size <= MAX_JSON:
        raise CLIError('Entrée JSON invalide')
    try:
        return json.loads(path.read_bytes())
    except (ValueError, UnicodeError):
        raise CLIError('Entrée JSON invalide') from None


def validate(inputs, authority):
    source = inputs / 'source.mp4'
    if source.is_symlink():
        raise CLIError('Source invalide')
    try:
        source_stat = source.stat()
    except OSError:
        raise CLIError('Source absente') from None
    if not stat.S_ISREG(source_stat.st_mode) or not 0 < source_stat.st_size <= MAX_SOURCE:
        raise CLIError('Source hors limites')
    request = read_json(inputs / 'manifest.json')
    proof = read_json(authority / 'source.json')
    keys = {'version', 'start_ms', 'end_ms', 'source'}
    if not isinstance(request, dict) or set(request) != keys or type(request['version']) is not int or request['version'] != 2:
        raise CLIError('Manifeste invalide')
    start, end = request['start_ms'], request['end_ms']
    if type(start) is not int or type(end) is not int or not 0 <= start < end <= MAX_MEDIA_MS or end - start > MAX_WINDOW_MS:
        raise CLIError('Fenêtre invalide')
    identity = request['source']
    if (not isinstance(identity, dict) or set(identity) != {'sha256', 'size'}
        or not isinstance(identity['sha256'], str) or not re.fullmatch('[0-9a-f]{64}', identity['sha256'])
        or type(identity['size']) is not int or identity['size'] != source_stat.st_size):
        raise CLIError('Identité invalide')
    # This is meaningful only if /authority is populated exclusively by the
    # trusted broker after hashing and pinning an immutable source. Never take
    # this document from a browser, worker request, or the source directory.
    if (not isinstance(proof, dict) or set(proof) != {'version', 'source'}
        or type(proof['version']) is not int or proof['version'] != 1 or proof['source'] != identity):
        raise CLIError('Attestation source invalide')
    video, audio, seconds = probe(source)
    if (not math.isfinite(seconds) or seconds > MAX_MEDIA_MS / 1000 + .05
        or end > round(seconds * 1000) + 50
        or type(video.get('width')) is not int or type(video.get('height')) is not int
        or not 0 < video['width'] <= 1920 or not 0 < video['height'] <= 1080):
        raise CLIError('Média hors limites')
    return source, source_stat, identity, start, end, video, audio, seconds


def run(inputs, authority, outputs):
    inputs, authority, outputs = Path(inputs), Path(authority), Path(outputs)
    source, original_stat, identity, start, end, video, audio, source_seconds = validate(inputs, authority)
    outputs.mkdir(mode=0o700, parents=True, exist_ok=True)
    result, metadata = outputs / 'result.mp4', outputs / 'result.json'
    if any(p.exists() or p.is_symlink() for p in (result, metadata)):
        raise CLIError('Sortie existante')
    with tempfile.TemporaryDirectory(prefix='seek-', dir=outputs) as tmp:
        tmp = Path(tmp)
        partial = tmp / 'clip.mp4'
        # Input-side accurate seek seeks to the preceding keyframe, then decodes
        # and discards frames up to start. Arbitrary cuts need a video encode.
        command = ['ffmpeg', '-nostdin', '-v', 'error', '-protocol_whitelist', 'file,pipe',
                   '-threads', '2', '-ss', f'{start / 1000:.3f}', '-i', str(source), '-t', f'{(end-start) / 1000:.3f}',
                   '-map', '0:v:0', '-map', '0:a:0', '-c:v', 'libx264', '-preset', 'veryfast',
                   '-crf', '20', '-threads', '2', '-pix_fmt', 'yuv420p', '-c:a', 'aac', '-ar', '48000',
                   '-map_metadata', '-1', '-movflags', '+faststart', '-fs', str(MAX_RESULT), str(partial)]
        bounded_run(command, cwd=tmp)
        if not partial.is_file() or not 0 < partial.stat().st_size < MAX_RESULT - 65536:
            raise CLIError('Résultat hors limites')
        out_video, out_audio, duration = probe(partial)
        if (out_video.get('codec_name') != 'h264' or out_audio.get('codec_name') != 'aac'
            or out_video.get('width') != video['width'] or out_video.get('height') != video['height']
            or abs(duration - (end-start)/1000) > .15):
            raise CLIError('Résultat incohérent ou tronqué')
        bounded_run(['ffmpeg', '-nostdin', '-v', 'error', '-threads', '2', '-i', str(partial), '-f', 'null', '-'], cwd=tmp)
        # Detect replacement, not in-place writes. Immutable storage is mandatory.
        after = source.stat()
        if (after.st_dev, after.st_ino, after.st_size, after.st_mtime_ns) != (original_stat.st_dev, original_stat.st_ino, original_stat.st_size, original_stat.st_mtime_ns):
            raise CLIError('Source remplacée ou modifiée')
        info = {'version': 2, 'start_ms': start, 'end_ms': end, 'duration_ms': round(duration*1000),
                'source': identity, 'size': partial.stat().st_size, 'sha256': digest(partial)}
        meta = tmp / 'result.json'
        meta.write_text(json.dumps(info, separators=(',', ':')))
        for path in (partial, meta):
            with path.open('rb') as handle:
                os.fsync(handle.fileno())
        published = []
        try:
            partial.replace(result); published.append(result)
            meta.replace(metadata); published.append(metadata)
            fd = os.open(outputs, os.O_RDONLY)
            try:
                os.fsync(fd)
            finally:
                os.close(fd)
        except BaseException:
            for path in published:
                path.unlink(missing_ok=True)
            raise
    return info


if __name__ == '__main__':
    try:
        if len(sys.argv) != 1:
            raise CLIError('Paramètres interdits')
        run('/inputs', '/authority', '/outputs')
    except Exception:
        print('Extraction isolée impossible', file=sys.stderr)
        raise SystemExit(1)
