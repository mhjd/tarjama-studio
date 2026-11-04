#!/usr/bin/env python3
"""Offline synthetic evaluation: one sequential FLAC encoding, no broker.

Run only in a separately bounded qualification container. The experiment
does not reserve durable storage and is not an application worker profile.
"""
import hashlib
import json
import os
from pathlib import Path
import resource
import subprocess
import tempfile
import time


def run(args, cwd, timeout=60):
    return subprocess.run(args, cwd=cwd, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                          stderr=subprocess.PIPE, check=True, timeout=timeout)


def pcm(path, cwd):
    result = run(["ffmpeg", "-nostdin", "-v", "error", "-threads", "1", "-i", path,
                  "-f", "s16le", "-ac", "1", "-ar", "48000", "pipe:1"], cwd)
    return result.stdout


with tempfile.TemporaryDirectory(prefix="onepass-audio-", dir="/tmp") as tmp:
    root = Path(tmp)
    parts = []
    for i, freq in enumerate((220, 330, 440, 550, 660)):
        name = f"part-{i:04d}.flac"
        run(["ffmpeg", "-nostdin", "-v", "error", "-threads", "1", "-f", "lavfi", "-i",
             f"sine=frequency={freq}:sample_rate=48000:duration=2", "-ac", "1", "-c:a", "flac", name], root)
        parts.append(name)
    (root / "parts.txt").write_text("".join(f"file '{part}'\n" for part in parts), encoding="ascii")
    input_allocated = sum(p.stat().st_blocks * 512 for p in root.iterdir() if p.is_file())
    expected = hashlib.sha256()
    samples = 0
    for part in parts:
        data = pcm(part, root)
        expected.update(data)
        samples += len(data) // 2
    # The producer writes only to stdout. The controller owns a preallocated
    # file descriptor, enforces its byte ceiling, and discards interrupted
    # output. The worker does not pass a free path or command to a broker.
    cap = 16 * 1024 * 1024
    def one_pass(interrupt=False):
        partial = root / "voice.partial"
        fd = os.open(partial, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600)
        proc = None
        try:
            os.posix_fallocate(fd, 0, cap)
            allocated = os.fstat(fd).st_blocks * 512
            if allocated < cap:
                raise RuntimeError("réservation physique insuffisante")
            proc = subprocess.Popen(["ffmpeg", "-nostdin", "-v", "error", "-threads", "1", "-f", "concat",
                                     "-safe", "1", "-i", "parts.txt", "-map", "0:a:0", "-ac", "1", "-ar", "48000",
                                     "-c:a", "flac", "-f", "flac", "pipe:1"], cwd=root,
                                    stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL)
            count = 0
            while block := proc.stdout.read(65536):
                count += len(block)
                if count > cap:
                    raise RuntimeError("quota de sortie dépassé")
                view = memoryview(block)
                while view:
                    view = view[os.write(fd, view):]
                if interrupt:
                    raise InterruptedError("panne synthétique")
            if proc.wait(timeout=60) != 0 or count == 0:
                raise RuntimeError("encodage interrompu")
            os.ftruncate(fd, count)
            os.fsync(fd)
            os.close(fd)
            fd = -1
            partial.rename(root / "voice.flac")
            return allocated
        finally:
            if proc is not None and proc.poll() is None:
                proc.kill()
                proc.wait(timeout=10)
            if fd >= 0:
                os.close(fd)
            if partial.exists():
                partial.unlink()

    try:
        one_pass(interrupt=True)
        raise RuntimeError("panne non simulée")
    except InterruptedError:
        if (root / "voice.partial").exists() or (root / "voice.flac").exists():
            raise RuntimeError("sortie partielle conservée")
    before = resource.getrusage(resource.RUSAGE_CHILDREN)
    started = time.monotonic()
    allocated = one_pass()
    elapsed = time.monotonic() - started
    after = resource.getrusage(resource.RUSAGE_CHILDREN)
    result = pcm("voice.flac", root)
    if len(result) != samples * 2 or hashlib.sha256(result).digest() != expected.digest():
        raise SystemExit("échantillons différents")
    output = (root / "voice.flac").stat().st_size
    used = sum(p.stat().st_size for p in root.iterdir() if p.is_file())
    try:
        cgroup_peak = int(Path("/sys/fs/cgroup/memory.peak").read_text().strip())
    except (OSError, ValueError):
        cgroup_peak = None
    print(json.dumps({"parts": len(parts), "samples": samples, "audio_seconds": samples / 48000,
                      "join_seconds": round(elapsed, 3), "output_bytes": output,
                      "all_files_bytes": used, "max_child_rss_kib": after.ru_maxrss,
                      "peak_reserved_plus_inputs_bytes": allocated + input_allocated,
                      "cgroup_memory_peak_bytes": cgroup_peak,
                      "join_cpu_seconds": round((after.ru_utime + after.ru_stime) - (before.ru_utime + before.ru_stime), 3),
                      "identical_pcm": True, "reserved_bytes": allocated,
                      "interrupted_partial_removed": True, "production_reservation_qualified": False}))
