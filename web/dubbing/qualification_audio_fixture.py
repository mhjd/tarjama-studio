#!/usr/bin/env python3
"""Create three synthetic PCM takes for offline qualification only."""
import hashlib
import json
import math
import struct
import sys
import wave
from pathlib import Path

if len(sys.argv) != 2:
    raise SystemExit("usage: qualification_audio_fixture.py NEW_DIRECTORY")
root = Path(sys.argv[1])
root.mkdir(mode=0o700, parents=False, exist_ok=False)
takes = []
for i, frequency in enumerate((220, 330, 440)):
    name = f"take-{i:04d}.wav"
    path = root / name
    with wave.open(str(path), "wb") as target:
        target.setparams((1, 2, 48000, 0, "NONE", "not compressed"))
        target.writeframes(b"".join(struct.pack("<h", round(2000 * math.sin(2 * math.pi * frequency * n / 48000))) for n in range(48000)))
    data = path.read_bytes()
    takes.append({"name": name, "size": len(data), "sha256": hashlib.sha256(data).hexdigest(), "duration_ms": 1000, "start_sample": (500 + 2000 * i) * 48})
manifest = {"version": 1, "sample_rate": 48000, "output_samples": 6000 * 48, "takes": takes}
(root / "manifest.json").write_text(json.dumps(manifest, ensure_ascii=False, separators=(",", ":")) + "\n", encoding="utf-8")
