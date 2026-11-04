"""Read-only local qualification of three windows from an explicitly mounted source."""
import array
import hashlib
import math
import json
from pathlib import Path
import subprocess
import time

from extract_seek_candidate import run

inputs, authority = Path('/inputs'), Path('/authority')
source = inputs / 'source.mp4'
h = hashlib.sha256()
with source.open('rb') as handle:
    for block in iter(lambda: handle.read(1024 * 1024), b''): h.update(block)
identity = {'size': source.stat().st_size, 'sha256': h.hexdigest()}
(authority / 'source.json').write_text(json.dumps({'version': 1, 'source': identity}))
observations = []
for n, start in enumerate((10250, 1800250, 3600250)):
    (inputs / 'manifest.json').write_text(json.dumps({'version': 2, 'source': identity,
                                                      'start_ms': start, 'end_ms': start + 2000}))
    before = time.monotonic()
    output = Path('/tmp') / f'real-out-{n}'
    info = run(inputs, authority, output)
    elapsed = time.monotonic() - before
    def frame(path, seconds):
        return subprocess.check_output(['ffmpeg', '-nostdin', '-v', 'error', '-threads', '2', '-ss', f'{seconds:.3f}',
            '-i', str(path), '-frames:v', '1', '-vf', 'scale=320:180', '-f', 'rawvideo', '-pix_fmt', 'rgb24', '-'])
    reference, extracted = frame(source, start / 1000 + 1), frame(output / 'result.mp4', 1)
    assert len(reference) == len(extracted) == 320 * 180 * 3
    mae = sum(abs(a-b) for a,b in zip(reference,extracted)) / len(reference)
    assert mae < 12, mae
    def sound(path, seconds):
        raw = subprocess.check_output(['ffmpeg', '-nostdin', '-v', 'error', '-threads', '2', '-ss', f'{seconds:.3f}',
            '-i', str(path), '-t', '1', '-map', '0:a:0', '-ac', '1', '-ar', '8000', '-f', 's16le', '-'])
        return array.array('h', raw)
    original, rendered = sound(source, start / 1000 + 0.4), sound(output / 'result.mp4', 0.4)
    assert len(original) >= 7600 and len(rendered) >= 7600
    # Correlation within +/-80ms, sampled for bounded diagnostic work.
    best = (-2.0, 0)
    for lag in range(-640, 641, 8):
        pairs = [(original[i], rendered[i+lag]) for i in range(640, 7040, 4)]
        xy = sum(a*b for a,b in pairs)
        xx = sum(a*a for a,b in pairs); yy = sum(b*b for a,b in pairs)
        score = xy / math.sqrt(xx*yy) if xx and yy else -1
        best = max(best, (score, lag))
    assert best[0] > .5 and abs(best[1]) <= 400, best
    observations.append({'start_ms': start, 'wall_seconds': round(elapsed, 3),
                         'output_bytes': info['size'], 'frame_mae': round(mae, 3),
                         'audio_correlation': round(best[0], 3), 'audio_offset_ms': best[1] / 8})
print(json.dumps({'source_bytes': identity['size'], 'observations': observations}), flush=True)
