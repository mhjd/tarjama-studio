#!/usr/bin/python3
"""Bounded offline WebRTC VAD for a single trusted, fixed-name FLAC input."""
import audioop
import hashlib
import json
import math
import os
from pathlib import Path
import stat
import subprocess
import sys

sys.path.insert(0, '/vad')
import webrtcvad

SOURCE = Path('/inputs/voice.flac')
TARGET = Path('/outputs/regions.json')
FRAME_BYTES = 960  # 30 ms, 16 kHz, mono s16le
MAX_DURATION_SECONDS = 4 * 60 * 60
MAX_FRAMES = MAX_DURATION_SECONDS * 1000 // 30  # 30 ms frames


def valid_duration(seconds):
    return math.isfinite(seconds) and 0 < seconds <= MAX_DURATION_SECONDS


def regions(flags):
    for index in range(1, len(flags) - 1):
        if not flags[index] and flags[index - 1]:
            end = index
            while end < len(flags) and not flags[end] and (end - index) * 30 <= 90:
                end += 1
            if end < len(flags) and flags[end] and (end - index) * 30 <= 90:
                flags[index:end] = [True] * (end - index)
    result = []
    start = None
    for index, active in enumerate([*flags, False]):
        if active and start is None:
            start = index
        elif not active and start is not None:
            if (index - start) * 30 >= 240:
                result.append([start * 30, index * 30])
                if len(result) > 10000:
                    raise ValueError('too many regions')
            start = None
    return result


def run():
    info = SOURCE.lstat()
    if not stat.S_ISREG(info.st_mode) or not 0 < info.st_size <= 768 * 1024**2:
        raise ValueError('invalid input')
    probe = subprocess.check_output(['/usr/bin/ffprobe', '-v', 'error', '-protocol_whitelist', 'file,pipe',
        '-show_entries', 'stream=codec_type,codec_name,channels,sample_rate:format=duration',
        '-of', 'json', str(SOURCE)], stdin=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
        timeout=30, env={'PATH': '/usr/bin:/bin', 'LANG': 'C.UTF-8'})
    if len(probe) > 32768:
        raise ValueError('probe too long')
    metadata = json.loads(probe)
    streams = metadata['streams']
    if (len(streams) != 1 or streams[0].get('codec_type') != 'audio'
        or streams[0].get('codec_name') != 'flac' or streams[0].get('channels') != 1
        or streams[0].get('sample_rate') != '48000'):
        raise ValueError('unsupported voice audio')
    declared = metadata.get('format', {}).get('duration')
    if declared is not None:
        declared = float(declared)
        if not valid_duration(declared):
            raise ValueError('unsupported voice duration')
    with SOURCE.open('rb') as f:
        sha = hashlib.file_digest(f, 'sha256').hexdigest()
    detector = webrtcvad.Vad(2)
    command = ['/usr/bin/ffmpeg', '-nostdin', '-v', 'error', '-xerror',
               '-protocol_whitelist', 'file,pipe', '-i', str(SOURCE),
               '-map', '0:a:0', '-ar', '16000', '-ac', '1', '-f', 's16le', '-']
    proc = subprocess.Popen(command, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                            stderr=subprocess.DEVNULL, env={'PATH': '/usr/bin:/bin', 'LANG': 'C.UTF-8'})
    flags = []
    decoded_bytes = 0
    try:
        while frame := proc.stdout.read(FRAME_BYTES):
            decoded_bytes += len(frame)
            if len(frame) != FRAME_BYTES:
                break  # Ignore the final sample tail shorter than 30 ms.
            rms = audioop.rms(frame, 2)
            active = detector.is_speech(frame, 16000)
            flags.append(rms >= 32768 * 10 ** (-50 / 20) and active)
            if len(flags) > MAX_FRAMES:
                raise ValueError('voice too long')
        if proc.wait(timeout=10) != 0:
            raise ValueError('decode failed')
    finally:
        if proc.poll() is None:
            proc.kill()
            proc.wait(timeout=5)
    spans = regions(flags)
    duration = decoded_bytes / (16000 * 2)
    if not valid_duration(duration) or (declared is not None and abs(duration - declared) > 0.1):
        raise ValueError('decoded voice duration mismatch')
    payload = json.dumps({'version': 1, 'algorithm': 'webrtcvad-mode2-energy50',
        'input_sha256': sha, 'duration_ms': round(duration * 1000), 'regions': spans},
        separators=(',', ':')).encode()
    if len(payload) > 2 * 1024**2:
        raise ValueError('output too long')
    with TARGET.open('xb') as f:
        f.write(payload)


if __name__ == '__main__':
    try:
        if len(sys.argv) != 1:
            raise ValueError('arguments forbidden')
        run()
    except Exception as exc:
        print('VAD isolé impossible:', type(exc).__name__, str(exc)[:200], file=sys.stderr)
        raise SystemExit(1)
