#!/usr/bin/python3
"""Fixed test adapter: the actual worker runs in its image's sidecar."""
import json
import os
import sys
import time
import urllib.request

if sys.argv != ["/worker/tarjama", "dubbing-worker"]:
    raise SystemExit("unexpected command")
request = urllib.request.Request("http://127.0.0.1:18102/start", data=json.dumps({"wrapper_pid": os.getpid()}).encode(), headers={"Content-Type": "application/json"}, method="POST")
with urllib.request.urlopen(request, timeout=15) as response:
    worker_pid = json.load(response)["pid"]
while True:
    time.sleep(.25)
    with urllib.request.urlopen("http://127.0.0.1:18102/status", timeout=5) as response:
        state = json.load(response)
    if not state["running"] or not any(e.get("event") == "worker_started" and e.get("pid") == worker_pid for e in state["events"]):
        raise SystemExit("worker exited unexpectedly")
