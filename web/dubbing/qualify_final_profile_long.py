#!/usr/bin/env python3
"""One-hour synthetic qualification of the fixed-name one-pass candidate.

Only ephemeral synthetic media is written to /scratch. Caller must verify
the dedicated mount before launching and enforce CPU, memory and PID limits.
"""
import hashlib
import json
import os
from pathlib import Path
import signal
import subprocess
import sys
import tempfile
import time

RATE, SECONDS, PARTS = 48000, 30, 120


def ffmpeg_pcm(path, cwd, collect=False):
    proc = subprocess.Popen(["ffmpeg", "-nostdin", "-v", "error", "-threads", "1", "-i", str(path), "-ac", "1",
                             "-ar", str(RATE), "-sample_fmt", "s16", "-f", "s16le", "pipe:1"],
                            cwd=cwd, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL)
    digest, count, stored = hashlib.sha256(), 0, bytearray()
    while block := proc.stdout.read(65536):
        digest.update(block)
        count += len(block)
        if collect:
            stored.extend(block)
    proc.stdout.close()
    if proc.wait(timeout=60) != 0:
        raise RuntimeError("décodage audio en échec")
    return digest.digest(), count, bytes(stored)


with tempfile.TemporaryDirectory(prefix="audio-profile-long-", dir="/scratch") as tmp:
    root = Path(tmp)
    inputs, outputs = root / "inputs", root / "outputs"
    inputs.mkdir(mode=0o700)
    outputs.mkdir(mode=0o700)
    subprocess.run(["ffmpeg", "-nostdin", "-v", "error", "-threads", "1", "-f", "lavfi", "-i",
                    f"sine=frequency=330:sample_rate={RATE}:duration={SECONDS}", "-ac", "1", "-c:a", "flac", "part-0000.flac"],
                   cwd=inputs, stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, check=True, timeout=60)
    first = inputs / "part-0000.flac"
    data = first.read_bytes()
    sha = hashlib.sha256(data).hexdigest()
    for i in range(1, PARTS):
        os.link(first, inputs / f"part-{i:04d}.flac")
    manifest = {"version": 1, "sample_rate": RATE, "output_samples": RATE * SECONDS * PARTS,
                "parts": [{"name": f"part-{i:04d}.flac", "size": len(data), "sha256": sha,
                           "samples": RATE * SECONDS} for i in range(PARTS)]}
    (inputs / "manifest.json").write_text(json.dumps(manifest, separators=(",", ":")), encoding="utf-8")
    _, single_len, single = ffmpeg_pcm(first, root, collect=True)
    if single_len != RATE * SECONDS * 2:
        raise RuntimeError("fixture PCM incorrecte")
    expected = hashlib.sha256()
    for _ in range(PARTS):
        expected.update(single)
    helper = ("import sys; sys.path.insert(0,'/code'); from pathlib import Path; import onepass_final_profile as p; "
              "p.INPUTS=Path(sys.argv[1]); p.OUTPUTS=Path(sys.argv[2]); p.main()")
    command = [sys.executable, "-B", "-c", helper, str(inputs), str(outputs)]
    child = subprocess.Popen(command, stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL,
                             stderr=subprocess.DEVNULL, start_new_session=True)
    partial = outputs / "voice.partial"
    deadline = time.monotonic() + 60
    try:
        while time.monotonic() < deadline and child.poll() is None:
            if partial.exists():
                with partial.open("rb") as stream:
                    if stream.read(4) == b"fLaC":
                        break
            time.sleep(.05)
        else:
            raise RuntimeError("écriture audio non observée")
        os.killpg(child.pid, signal.SIGKILL)
        if child.wait(timeout=10) != -signal.SIGKILL:
            raise RuntimeError("arrêt brutal non confirmé")
    finally:
        if child.poll() is None:
            os.killpg(child.pid, signal.SIGKILL)
            child.wait(timeout=10)
    if not partial.exists() or (outputs / "result.json").exists() or (outputs / "voice.flac").exists():
        raise RuntimeError("état après arrêt inattendu")
    reserved = partial.stat().st_blocks * 512
    started = time.monotonic()
    subprocess.run(command, stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
                   check=True, timeout=300)
    elapsed = time.monotonic() - started
    digest, count, _ = ffmpeg_pcm(outputs / "voice.flac", root)
    if count != RATE * SECONDS * PARTS * 2 or digest != expected.digest():
        raise RuntimeError("PCM final différent")
    result = json.loads((outputs / "result.json").read_text())
    if result["samples"] != RATE * SECONDS * PARTS or partial.exists():
        raise RuntimeError("checkpoint final incorrect")
    try:
        peak = int(Path("/sys/fs/cgroup/memory.peak").read_text().strip())
    except (OSError, ValueError):
        peak = None
    print(json.dumps({"parts": PARTS, "seconds": SECONDS * PARTS, "samples": count // 2,
                      "resume_seconds": round(elapsed, 3), "output_bytes": result["size"],
                      "reserved_bytes": reserved, "source_unique_bytes": len(data),
                      "cgroup_peak_bytes": peak, "sigkill_recovered": True, "pcm_identical": True,
                      "video_encoded": False}))
