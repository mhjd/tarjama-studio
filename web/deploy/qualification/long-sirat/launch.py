#!/usr/bin/env python3
"""Explicit coordinated launch; never used by pod startup."""
import json
import os
import pathlib
import re
import subprocess
import sys
import boot

if sys.argv != ["/code/launch.py", "--confirmed-window"]:
    raise SystemExit("explicit --confirmed-window required")
if not pathlib.Path("/coord/ready").is_file(): raise SystemExit("pod preflight missing")
boot.verify_live_pin()
boot.verify_source()
boot.verify_resources()
lock = os.open("/journal/long-launch.once", os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
os.close(lock)
base = "http://127.0.0.1:18100"
scenario = ["python3", "/code/run_scenario.py", "--api-base", base, "--fixture-dir", "/fixture", "--events", "/journal/scenario.jsonl", "--deadline-seconds", "36000"]
subprocess.run(scenario, check=True)
subprocess.run(scenario + ["--execute"], check=True)
events = [json.loads(line) for line in pathlib.Path("/journal/scenario.jsonl").read_text().splitlines()]
last = [e for e in events if e.get("event") == "both_available"]
if len(last) != 1: raise SystemExit("missing final event")
original, dubbed = last[0]["original_id"], last[0]["dubbing_id"]
if not all(re.fullmatch(r"[a-f0-9]{32}", x) for x in (original, dubbed)): raise SystemExit("invalid export IDs")
project = "9576d4fbe4eb7521b2c1f8644d79b944"
subprocess.run(["python3", "/code/stream_check.py", "--phase", "after", "--original-url", f"{base}/api/projects/{project}/exports/{original}", "--dubbed-url", f"{base}/api/projects/{project}/doublages/{dubbed}", "--cookie-file", "/fixture/cookie.txt", "--disk-path", "/scratch", "--output", "/journal/streams-after.json", "--deadline-seconds", "14400"], check=True)
print("PASS_PRIVATE_LONG_STREAMS; compare SHA to broker receipts and review quality", flush=True)
