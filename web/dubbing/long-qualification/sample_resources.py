#!/usr/bin/env python3
"""Sample qualification cgroup v2 counters and filesystem headroom read-only."""
import argparse
import json
import os
import pathlib
import re
import time

CGROUP_ROOT = pathlib.Path("/sys/fs/cgroup")

def target(value):
    label, sep, path = value.partition("=")
    if not sep or not re.fullmatch(r"[a-z][a-z0-9_-]{0,31}", label): raise ValueError("invalid target label")
    root = CGROUP_ROOT.resolve(strict=True)
    directory = pathlib.Path(path).resolve(strict=True)
    if not directory.is_relative_to(root): raise ValueError("target must be inside cgroup v2")
    if not all((directory / key).is_file() for key in ("cpu.stat", "memory.current")): raise ValueError("missing cgroup v2 counters")
    return label, directory

def sample(directory):
    cpu = {}
    for line in (directory / "cpu.stat").read_text().splitlines():
        parts = line.split()
        if len(parts) == 2 and parts[0] in ("usage_usec", "user_usec", "system_usec", "nr_throttled", "throttled_usec"):
            cpu[parts[0]] = int(parts[1])
    current = int((directory / "memory.current").read_text().strip())
    peak_file = directory / "memory.peak"
    io_file = directory / "io.stat"
    io_totals = None
    if io_file.is_file():
        io_totals = {"rbytes": 0, "wbytes": 0}
        for line in io_file.read_text().splitlines():
            for field in line.split()[1:]:
                key, sep, value = field.partition("=")
                if sep and key in io_totals: io_totals[key] += int(value)
    return {"cpu": cpu, "memory_current_bytes": current, "memory_peak_bytes": int(peak_file.read_text().strip()) if peak_file.is_file() else None, "io_bytes_cumulative": io_totals}

def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--target", action="append", required=True, help="label=/sys/fs/cgroup/... mounted read-only")
    p.add_argument("--disk", required=True, help="qualification filesystem to sample")
    p.add_argument("--output", required=True, help="new private JSONL file")
    p.add_argument("--duration-seconds", type=int, required=True)
    p.add_argument("--interval-seconds", type=int, default=5)
    a = p.parse_args()
    if not 0 < a.duration_seconds <= 172800 or not 1 <= a.interval_seconds <= 60: p.error("invalid sampling interval or duration")
    try: targets = [target(value) for value in a.target]
    except (ValueError, OSError) as e: p.error(str(e))
    if len({name for name, _ in targets}) != len(targets): p.error("duplicate target label")
    os.statvfs(a.disk)
    fd = os.open(a.output, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    begin = time.monotonic()
    with os.fdopen(fd, "w") as out:
        while True:
            fs = os.statvfs(a.disk)
            data = {"elapsed_seconds": round(time.monotonic()-begin, 3), "disk_free_bytes": fs.f_bavail * fs.f_frsize, "targets": {name: sample(path) for name, path in targets}}
            out.write(json.dumps(data) + "\n"); out.flush()
            remaining = a.duration_seconds - (time.monotonic() - begin)
            if remaining <= 0: break
            time.sleep(min(remaining, a.interval_seconds))

if __name__ == "__main__": main()
