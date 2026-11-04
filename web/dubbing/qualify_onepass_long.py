#!/usr/bin/env python3
"""Isolated synthetic qualification, not an application worker.

One hour of repeated synthetic audio, one final FLAC encoding. The parent
SIGKILLs the private child and its encoder after output starts, discards its
partial, then retries from the unchanged lot list. No network or user data.
"""
import hashlib
import json
import os
from pathlib import Path
import resource
import signal
import subprocess
import sys
import tempfile
import time

CAP = 256 * 1024 * 1024
PARTS = 120
RATE = 48000
SECONDS = 30


def decode_digest(path, cwd):
    proc = subprocess.Popen(["ffmpeg", "-nostdin", "-v", "error", "-threads", "1", "-i", str(path),
                             "-f", "s16le", "-ac", "1", "-ar", str(RATE), "pipe:1"], cwd=cwd,
                            stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL)
    digest, count = hashlib.sha256(), 0
    while block := proc.stdout.read(65536):
        digest.update(block)
        count += len(block)
    if proc.wait(timeout=60) != 0:
        raise RuntimeError("décodage interrompu")
    return digest.digest(), count


def child(root):
    partial = root / "voice.partial"
    fd = os.open(partial, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600)
    proc = None
    try:
        os.posix_fallocate(fd, 0, CAP)
        if os.fstat(fd).st_blocks * 512 < CAP:
            raise RuntimeError("réservation insuffisante")
        proc = subprocess.Popen(["ffmpeg", "-nostdin", "-v", "error", "-threads", "1", "-f", "concat", "-safe", "1",
                                 "-i", "parts.txt", "-map", "0:a:0", "-ac", "1", "-ar", str(RATE), "-c:a", "flac",
                                 "-f", "flac", "pipe:1"], cwd=root, stdin=subprocess.DEVNULL,
                                stdout=subprocess.PIPE, stderr=subprocess.DEVNULL)
        count = 0
        while block := proc.stdout.read(65536):
            count += len(block)
            if count > CAP:
                raise RuntimeError("limite de sortie")
            view = memoryview(block)
            while view:
                view = view[os.write(fd, view):]
            if count and not (root / "started").exists():
                marker = os.open(root / "started", os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
                os.write(marker, b"output-started\n")
                os.fsync(marker)
                os.close(marker)
        if proc.wait(timeout=60) != 0 or count == 0:
            raise RuntimeError("échec encodeur")
        os.ftruncate(fd, count)
        os.fsync(fd)
        os.close(fd)
        fd = -1
        os.replace(partial, root / "voice.flac")
        d = os.open(root, os.O_RDONLY | os.O_DIRECTORY)
        os.fsync(d)
        os.close(d)
    finally:
        if proc is not None and proc.poll() is None:
            proc.kill()
            proc.wait(timeout=10)
        if fd >= 0:
            os.close(fd)


if len(sys.argv) == 3 and sys.argv[1] == "--child":
    child(Path(sys.argv[2]))
    raise SystemExit(0)

scratch = Path("/scratch")
stat = os.statvfs(scratch)
if stat.f_bavail * stat.f_frsize < CAP + 5 * 1024**3:
    raise SystemExit("marge disque insuffisante pour l'essai")
with tempfile.TemporaryDirectory(prefix="onepass-long-", dir=scratch) as tmp:
    root = Path(tmp)
    subprocess.run(["ffmpeg", "-nostdin", "-v", "error", "-threads", "1", "-f", "lavfi", "-i",
                    f"sine=frequency=330:sample_rate={RATE}:duration={SECONDS}", "-ac", "1", "-c:a", "flac", "part-0000.flac"],
                   cwd=root, stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, check=True, timeout=60)
    for i in range(1, PARTS):
        os.link(root / "part-0000.flac", root / f"part-{i:04d}.flac")
    (root / "parts.txt").write_text("".join(f"file 'part-{i:04d}.flac'\n" for i in range(PARTS)), encoding="ascii")
    expected = hashlib.sha256()
    single = subprocess.run(["ffmpeg", "-nostdin", "-v", "error", "-threads", "1", "-i", "part-0000.flac", "-f", "s16le",
                             "-ac", "1", "-ar", str(RATE), "pipe:1"], cwd=root, stdin=subprocess.DEVNULL,
                            stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, check=True, timeout=60).stdout
    if len(single) != RATE * SECONDS * 2:
        raise SystemExit("fixture audio invalide")
    for _ in range(PARTS):
        expected.update(single)
    proc = subprocess.Popen([sys.executable, "-B", __file__, "--child", str(root)], start_new_session=True,
                            stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    deadline = time.monotonic() + 30
    while not (root / "started").exists() and proc.poll() is None and time.monotonic() < deadline:
        time.sleep(.05)
    if not (root / "started").exists():
        if proc.poll() is None:
            os.killpg(proc.pid, signal.SIGKILL)
        proc.wait(timeout=10)
        raise RuntimeError("la première écriture n'a pas été observée")
    os.killpg(proc.pid, signal.SIGKILL)
    proc.wait(timeout=10)
    if (root / "voice.flac").exists():
        raise RuntimeError("sortie finale visible avant validation")
    partial = root / "voice.partial"
    if not partial.is_file():
        raise RuntimeError("sortie interrompue absente")
    reserved = partial.stat().st_blocks * 512
    partial.unlink()
    (root / "started").unlink()
    before = resource.getrusage(resource.RUSAGE_CHILDREN)
    started = time.monotonic()
    subprocess.run([sys.executable, "-B", __file__, "--child", str(root)], stdin=subprocess.DEVNULL,
                   stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, check=True, timeout=300)
    elapsed = time.monotonic() - started
    after = resource.getrusage(resource.RUSAGE_CHILDREN)
    actual, size = decode_digest("voice.flac", root)
    if size != RATE * SECONDS * PARTS * 2 or actual != expected.digest():
        raise RuntimeError("échantillons de la piste finale différents")
    try:
        peak = int(Path("/sys/fs/cgroup/memory.peak").read_text().strip())
    except (OSError, ValueError):
        peak = None
    print(json.dumps({"parts": PARTS, "audio_seconds": PARTS * SECONDS, "samples": size // 2,
                      "onepass_seconds": round(elapsed, 3), "output_bytes": (root / "voice.flac").stat().st_size,
                      "source_unique_bytes": (root / "part-0000.flac").stat().st_size,
                      "reserved_bytes": reserved, "cgroup_peak_bytes": peak,
                      "max_child_rss_kib": after.ru_maxrss,
                      "worker_cpu_seconds": round((after.ru_utime + after.ru_stime) - (before.ru_utime + before.ru_stime), 3),
                      "sigkill_partial_removed": True, "identical_pcm": True, "user_video_encoded": False}))
