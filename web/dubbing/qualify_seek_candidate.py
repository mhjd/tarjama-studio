"""Synthetic offline 2h/1080p seek qualification; no production data or network."""
import hashlib
import json
from pathlib import Path
import subprocess
import tempfile
import time

from extract_seek_candidate import run


def cmd(args, **kw):
    subprocess.run(args, check=True, stdin=subprocess.DEVNULL, **kw)


with tempfile.TemporaryDirectory(prefix='seek-2h-') as root:
    root = Path(root)
    chunk = root / 'chunk.mp4'
    cmd(['ffmpeg', '-nostdin', '-v', 'error', '-f', 'lavfi', '-i',
         "color=c=red:s=1920x1080:r=24:d=5,drawbox=x=0:y=0:w=iw:h=ih:color=blue:t=fill:enable='gte(t,2.5)'",
         '-f', 'lavfi', '-i', "sine=frequency=440:sample_rate=48000:duration=5",
         '-c:v', 'libx264', '-preset', 'ultrafast', '-threads', '2', '-g', '24', '-bf', '0',
         '-pix_fmt', 'yuv420p', '-c:a', 'aac', '-b:a', '24k', '-t', '5', str(chunk)])
    listing = root / 'list.txt'
    listing.write_text("ffconcat version 1.0\n" + "file 'chunk.mp4'\nduration 5\n" * 1440)
    inputs = root / 'inputs'; inputs.mkdir()
    authority = root / 'authority'; authority.mkdir()
    source = inputs / 'source.mp4'
    created = time.monotonic()
    cmd(['ffmpeg', '-nostdin', '-v', 'error', '-f', 'concat', '-safe', '1', '-i', str(listing),
         '-map', '0:v:0', '-map', '0:a:0', '-c', 'copy', '-fs', str(180 * 1024**2), '-movflags', '+faststart', str(source)])
    source_generation_seconds = time.monotonic() - created
    h = hashlib.sha256()
    with source.open('rb') as f:
        for part in iter(lambda: f.read(1024 * 1024), b''): h.update(part)
    identity = {'size': source.stat().st_size, 'sha256': h.hexdigest()}
    (authority / 'source.json').write_text(json.dumps({'version': 1, 'source': identity}))
    observations = []
    for n, start in enumerate((1250, 3596250, 7196250)):
        (inputs / 'manifest.json').write_text(json.dumps({'version': 2, 'source': identity,
                                                          'start_ms': start, 'end_ms': start + 2000}))
        before = time.monotonic(); out = root / f'out{n}'
        info = run(inputs, authority, out)
        # Each period changes from red to blue at 2.5s. The seek starts 1.25s
        # into the period: red at 0.5s, blue at 1.5s, including near 2h.
        colors = []
        for t in ('0.5', '1.5'):
            colors.append(tuple(subprocess.check_output(['ffmpeg', '-nostdin', '-v', 'error', '-threads', '2',
                '-ss', t, '-i', str(out / 'result.mp4'), '-frames:v', '1', '-vf', 'scale=1:1',
                '-f', 'rawvideo', '-pix_fmt', 'rgb24', '-'])))
        assert colors[0][0] > colors[0][2] + 80 and colors[1][2] > colors[1][0] + 80, colors
        observations.append({'start_ms': start, 'wall_seconds': round(time.monotonic()-before, 3),
                             'duration_ms': info['duration_ms'], 'bytes': info['size'], 'colors': colors})
    print(json.dumps({'source_generation_seconds': round(source_generation_seconds, 2), 'source_bytes': identity['size'],
                      'source_sha256': identity['sha256'], 'observations': observations}), flush=True)
