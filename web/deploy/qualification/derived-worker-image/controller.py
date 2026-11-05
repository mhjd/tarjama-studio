#!/usr/bin/env python3
"""Private test-only controller for one real dubbing-worker process.

The worker executes in this container's image. Only fixed loopback operations
are exposed; wrapper death causes a confirmed SIGKILL before the next start.
"""
import hashlib
import http.server
import json
import os
import pathlib
import re
import signal
import subprocess
import threading
import time
import urllib.parse

EXPECTED = "ee58819e2b2eff175d43fdae07d63704e9e38e71df1e864a84e9e21b6b50a1dc"
lock = threading.Lock()
worker = None
wrapper_pid = None
events = []

def live(pid):
    try:
        # Parent Go test can briefly leave a reaped/terminating zombie.
        return pathlib.Path(f"/proc/{pid}/stat").read_text().rsplit(")", 1)[1].split()[0] != "Z"
    except (FileNotFoundError, ProcessLookupError):
        return False

def persist(event):
    events.append(event)
    with open("/journal/worker-image-control.jsonl", "a", encoding="utf-8") as f:
        f.write(json.dumps(event, sort_keys=True) + "\n")
        f.flush()
        os.fsync(f.fileno())

def stop_worker(reason):
    global worker, wrapper_pid
    if worker is not None:
        if worker.poll() is None:
            worker.send_signal(signal.SIGKILL)
        code = worker.wait(timeout=10)
        persist({"event": "worker_stopped", "pid": worker.pid, "returncode": code, "reason": reason})
        worker = None
    wrapper_pid = None

def monitor():
    while True:
        time.sleep(.1)
        with lock:
            if worker is not None and wrapper_pid is not None and not live(wrapper_pid):
                stop_worker("wrapper_dead")

class Handler(http.server.BaseHTTPRequestHandler):
    def log_message(self, *args): pass
    def reply(self, status, body):
        data = json.dumps(body).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)
    def do_GET(self):
        if self.path != "/status": return self.reply(404, {})
        with lock:
            return self.reply(200, {"running": worker is not None and worker.poll() is None, "events": events})
    def do_POST(self):
        global worker, wrapper_pid
        if self.path != "/start": return self.reply(404, {})
        try:
            length = int(self.headers.get("Content-Length", "0"))
            if not 0 < length <= 128: raise ValueError()
            data = json.loads(self.rfile.read(length))
            pid = data["wrapper_pid"]
            if type(pid) is not int or pid < 2 or not live(pid): raise ValueError()
        except (ValueError, KeyError, TypeError, json.JSONDecodeError):
            return self.reply(400, {})
        with lock:
            if worker is not None:
                if wrapper_pid is not None and live(wrapper_pid): return self.reply(409, {})
                stop_worker("wrapper_dead_before_restart")
            # No user-provided executable, arguments, path, or environment.
            log = open("/journal/worker-image.log", "ab", buffering=0)
            try:
                worker = subprocess.Popen(["/usr/local/bin/tarjama", "dubbing-worker"], stdout=log, stderr=log)
            finally:
                log.close()
            wrapper_pid = pid
            persist({"event": "worker_started", "pid": worker.pid, "wrapper_pid": pid})
            return self.reply(200, {"pid": worker.pid})

def main():
    if hashlib.sha256(pathlib.Path("/usr/local/bin/tarjama").read_bytes()).hexdigest() != EXPECTED:
        raise SystemExit("worker binary mismatch")
    schema = os.environ.get("TARJAMA_INTEGRATED_FIXED_SCHEMA", "")
    if not re.fullmatch(r"test_[0-9a-f]{32}", schema): raise SystemExit("unsafe schema")
    dsn = urllib.parse.urlsplit(pathlib.Path("/app-secrets/database-url").read_text().strip())
    if dsn.scheme not in ("postgres", "postgresql") or dsn.hostname != "127.0.0.1" or dsn.path != "/qualification" or urllib.parse.parse_qs(dsn.query).get("search_path") != [schema]:
        raise SystemExit("unsafe database")
    if os.environ.get("TARJAMA_DUBBING_BROKER_URL") != "https://10.42.0.1:40007": raise SystemExit("unsafe broker")
    mounts = pathlib.Path("/proc/self/mountinfo").read_text().splitlines()
    if not any(line.split()[4] == "/delivery" and "ro" in line.split()[5].split(",") for line in mounts): raise SystemExit("delivery not read-only")
    threading.Thread(target=monitor, daemon=True).start()
    http.server.HTTPServer(("127.0.0.1", 18102), Handler).serve_forever()

if __name__ == "__main__": main()
