#!/usr/bin/env python3
"""Copy a private qualification transcript twice with a measured media offset."""
import argparse
import hashlib
import json
import os
import re

def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--segments", required=True)
    parser.add_argument("--segments-sha256", required=True)
    parser.add_argument("--repeat-offset-ms", required=True, type=int, help="actual second-copy start measured in the concatenated source")
    parser.add_argument("--output", required=True, help="new private file; never overwrite")
    args = parser.parse_args()
    if not re.fullmatch(r"[a-f0-9]{64}", args.segments_sha256) or not 0 < args.repeat_offset_ms < 7200000:
        parser.error("invalid identity or measured offset")
    fd = os.open(args.segments, os.O_RDONLY | os.O_NOFOLLOW)
    with os.fdopen(fd, "rb") as stream:
        raw = stream.read(8 * 1024**2 + 1)
    if len(raw) > 8 * 1024**2 or hashlib.sha256(raw).hexdigest() != args.segments_sha256:
        raise ValueError("segments differ from verified source")
    original = json.loads(raw).get("segments")
    if not isinstance(original, list) or not original:
        raise ValueError("empty source segments")
    rows, omitted = [], 0
    for copy, offset in enumerate((0, args.repeat_offset_ms)):
        for index, segment in enumerate(original):
            start, end = segment.get("start_ms"), segment.get("end_ms")
            if type(start) is not int or type(end) is not int or start < 0 or end <= start or end > args.repeat_offset_ms:
                raise ValueError("segment outside first copy")
            if end + offset > 7200000:
                omitted += 1
                continue  # Do not assign full text to a truncated spoken segment.
            if not all(isinstance(segment.get(k), str) and segment[k].strip() for k in ("arabic", "french")):
                raise ValueError("missing text")
            rows.append({"id": f"repeat_{copy}_{index:05d}", "version": 1, "start_ms": start+offset, "end_ms": end+offset, "arabic": segment["arabic"], "french": segment["french"]})
    if not rows or any(a["end_ms"] > b["start_ms"] for a, b in zip(rows, rows[1:])):
        raise ValueError("overlapping segments")
    out = os.open(args.output, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
    with os.fdopen(out, "w", encoding="utf-8") as stream:
        json.dump({"segments": rows}, stream, ensure_ascii=False)
        stream.write("\n")
    print(f"PASS_REPEATED_SEGMENTS count={len(rows)} omitted_at_end={omitted}; verify measured seam and audio alignment")

if __name__ == "__main__":
    main()
