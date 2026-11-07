#!/usr/bin/env python3
"""Validate a private source and timecoded texts without copying either."""
import argparse
import hashlib
import json
import os
import re

def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--source", required=True)
    p.add_argument("--segments", required=True)
    p.add_argument("--expected-sha256", required=True)
    p.add_argument("--duration-ms", required=True, type=int)
    p.add_argument("--output", required=True, help="new private JSON file")
    a = p.parse_args()
    if not re.fullmatch(r"[0-9a-f]{64}", a.expected_sha256): p.error("invalid SHA256")
    if not 0 < a.duration_ms <= 7200000: p.error("source must be at most two hours")
    if os.path.lexists(a.output): p.error("output exists")
    fd = os.open(a.source, os.O_RDONLY | os.O_NOFOLLOW)
    try:
        before = os.fstat(fd)
        # The application and the original-export service accept at most 1 GiB.
        if not 0 < before.st_size <= 1024**3: raise ValueError("source exceeds application limit of 1 GiB")
        h = hashlib.sha256()
        with os.fdopen(fd, "rb", closefd=False) as stream:
            for chunk in iter(lambda: stream.read(1024*1024), b""): h.update(chunk)
        after = os.fstat(fd)
        if (before.st_dev, before.st_ino, before.st_size, before.st_mtime_ns, before.st_ctime_ns) != (after.st_dev, after.st_ino, after.st_size, after.st_mtime_ns, after.st_ctime_ns): raise ValueError("source changed during read")
        if h.hexdigest() != a.expected_sha256: raise ValueError("source SHA256 mismatch")
    finally:
        os.close(fd)
    segment_fd = os.open(a.segments, os.O_RDONLY | os.O_NOFOLLOW)
    with os.fdopen(segment_fd, "rb") as source:
        data = source.read(8 * 1024**2 + 1)
    if len(data) > 8 * 1024**2: raise ValueError("segment file too large")
    document = json.loads(data)
    items = document.get("segments") if isinstance(document, dict) else None
    if not isinstance(items, list) or not 0 < len(items) <= 50000: raise ValueError("invalid segment list")
    ids, last_end = set(), 0
    for row in items:
        if not isinstance(row, dict): raise ValueError("invalid segment")
        ident, start, end = row.get("id"), row.get("start_ms"), row.get("end_ms")
        if not isinstance(ident, str) or not re.fullmatch(r"[a-zA-Z0-9_-]{1,160}", ident) or ident in ids: raise ValueError("invalid or duplicate segment id")
        if type(start) is not int or type(end) is not int or start < last_end or end <= start or end > a.duration_ms: raise ValueError("invalid or overlapping timing")
        if not all(isinstance(row.get(k), str) and row[k].strip() for k in ("arabic", "french")): raise ValueError("missing source or translated text")
        if type(row.get("version")) is not int or len(row["arabic"].encode()) > 16000 or len(row["french"].encode()) > 16000 or end-start > 60000 or len(" ".join(row["french"].split())) > 4000:
            raise ValueError("segment exceeds candidate limits")
        ids.add(ident); last_end = end
    result = {"source_bytes": before.st_size, "source_sha256": h.hexdigest(), "segments_bytes": len(data), "segments_sha256": hashlib.sha256(data).hexdigest(), "segments_count": len(items), "first_start_ms": items[0]["start_ms"], "last_end_ms": last_end, "declared_duration_ms": a.duration_ms, "pin_verified": False}
    out = os.open(a.output, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    with os.fdopen(out, "w") as f: json.dump(result, f, indent=2); f.write("\n")
    print("PASS_SOURCE_TIME_STRUCTURE; pin identity and linguistic accuracy not verified")

if __name__ == "__main__": main()
