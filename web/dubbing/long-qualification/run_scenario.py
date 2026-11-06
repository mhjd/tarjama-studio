#!/usr/bin/env python3
"""Drive one fenced synthetic long project in an isolated qualification pod."""
import argparse
import json
import os
import pathlib
import re
import signal
import time
import urllib.parse
import urllib.request
import stream_check

def main():
    def terminate(_signal, _frame):
        raise KeyboardInterrupt("qualification terminated")
    signal.signal(signal.SIGTERM, terminate)
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--api-base", required=True)
    p.add_argument("--fixture-dir", required=True)
    p.add_argument("--events", required=True, help="new private JSONL evidence file")
    p.add_argument("--deadline-seconds", type=int, required=True)
    p.add_argument("--execute", action="store_true", help="enqueue the synthetic export and dubbing")
    a = p.parse_args()
    api = urllib.parse.urlsplit(a.api_base)
    if api.scheme != "http" or api.hostname != "127.0.0.1" or api.port is None or api.path not in ("", "/") or api.query or api.fragment or api.username or api.password: p.error("loopback API required")
    if not 0 < a.deadline_seconds <= 43200: p.error("deadline must be at most 12 hours")
    root = pathlib.Path(a.fixture_dir)
    identity = json.loads((root / "identity.json").read_text())
    pid = identity.get("project", "")
    if not re.fullmatch(r"[a-f0-9]{32}", pid) or not re.fullmatch(r"test_[a-f0-9]{32}", identity.get("schema", "")) or identity.get("version") != 1: p.error("invalid private fixture identity")
    cookie = stream_check.cookie_from_file(root / "cookie.txt")
    csrf = (root / "csrf.txt").read_text().strip()
    if not re.fullmatch(r"[a-f0-9]{32}", csrf): p.error("invalid synthetic CSRF")
    base = a.api_base.rstrip("/")
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), stream_check.NoRedirect())
    def request(method, path, body=None):
        if not path.startswith("/api/projects/" + pid): raise ValueError("unexpected route")
        headers = {"Cookie": cookie, "Origin": "https://tarjama.test", "X-CSRF-Token": csrf}
        data = None
        if body is not None:
            headers["Content-Type"] = "application/json"
            data = json.dumps(body).encode()
        with opener.open(urllib.request.Request(base + path, data=data, headers=headers, method=method), timeout=30) as res:
            raw = res.read(2*1024*1024+1)
            if len(raw) > 2*1024*1024: raise ValueError("API response too large")
            return json.loads(raw) if raw else None
    path = "/api/projects/" + pid
    project = request("GET", path)
    doc, jobs = project["project"], project["jobs"] or []
    dub = request("GET", path + "/doublages") or []
    if doc.get("id") != pid or doc.get("version") != 1 or doc.get("generation") != 1 or doc.get("media") != identity.get("media") or (doc.get("media_identity") or {}).get("sha256") != identity.get("source_sha256") or jobs or dub:
        raise ValueError("fixture changed or already has jobs")
    print("PASS_SYNTHETIC_PROJECT_PREFLIGHT; no job launched", flush=True)
    if not a.execute: return
    fd = os.open(a.events, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    start = time.monotonic()
    with os.fdopen(fd, "w") as events:
        def record(name, **fields):
            events.write(json.dumps({"event": name, "elapsed_seconds": round(time.monotonic()-start, 3), **fields}) + "\n")
            events.flush(); os.fsync(events.fileno())
        original_id = dub_id = None
        available_before = available_during = False
        try:
            request("POST", path + "/exports", {"version": 1, "track": "fr", "quality": "low", "dub": True})
            record("queued")
            while time.monotonic() - start < a.deadline_seconds:
                project = request("GET", path)
                if project["project"].get("version") != 1 or project["project"].get("generation") != 1: raise ValueError("fixture became stale")
                # Public Job JSON omits source_version and generation; the
                # empty initial job list and project version fence are checked.
                originals = [j for j in (project["jobs"] or []) if j.get("kind") == "export_fr_low"]
                dubbings = [j for j in (request("GET", path + "/doublages") or []) if j.get("source_version") == 1 and j.get("generation") == 1]
                if len(originals) > 1 or len(dubbings) > 1: raise ValueError("ambiguous jobs")
                if originals: original_id = originals[0]["id"]
                if dubbings: dub_id = dubbings[0]["id"]
                for ident in (original_id, dub_id):
                    if ident is not None and not re.fullmatch(r"[a-f0-9]{32}", ident): raise ValueError("invalid job id")
                if originals and originals[0]["state"] in ("failed", "cancelled", "expired"): raise ValueError("original export failed")
                if dubbings and dubbings[0]["state"] in ("failed", "cancelled", "stale"): raise ValueError("dubbing failed")
                if originals and originals[0]["state"] == "succeeded" and dubbings:
                    url = base + path + "/exports/" + original_id
                    status = dubbings[0]["state"]
                    if not available_before and status != "succeeded":
                        stream_check.available(url, cookie); record("original_available_before_completion", original_id=original_id, dubbing_id=dub_id, dubbing_state=status); available_before = True
                    if status == "running" and not available_during:
                        stream_check.available(url, cookie); record("original_available_during_dubbing", original_id=original_id, dubbing_id=dub_id); available_during = True
                    if status == "succeeded":
                        stream_check.available(url, cookie)
                        if not (available_before and available_during): raise ValueError("availability before/during not observed")
                        stream_check.available(base + path + "/doublages/" + dub_id, cookie)
                        record("both_available", original_id=original_id, dubbing_id=dub_id)
                        print("PASS_LONG_AVAILABILITY; run stream_check after for both MP4s", flush=True)
                        return
                time.sleep(2)
            raise TimeoutError("qualification deadline exceeded")
        except BaseException as e:
            record("stopped", error=type(e).__name__, original_id=original_id, dubbing_id=dub_id)
            # Never silently leave an active model running after a bounded test.
            if not original_id or not dub_id:
                try:
                    remaining = request("GET", path)
                    originals = [j for j in (remaining["jobs"] or []) if j.get("kind") == "export_fr_low"]
                    dubbings = request("GET", path + "/doublages") or []
                    if not original_id and len(originals) == 1 and re.fullmatch(r"[a-f0-9]{32}", originals[0].get("id", "")): original_id = originals[0]["id"]
                    if not dub_id and len(dubbings) == 1 and re.fullmatch(r"[a-f0-9]{32}", dubbings[0].get("id", "")): dub_id = dubbings[0]["id"]
                except Exception: record("job_discovery_unconfirmed")
            if dub_id:
                try: request("POST", path + "/doublages/" + dub_id + "/cancel", {}); record("dubbing_cancel_requested")
                except Exception: record("dubbing_cancel_unconfirmed")
            if original_id:
                try: request("POST", path + "/jobs/" + original_id + "/cancel", {}); record("original_cancel_requested")
                except Exception: record("original_cancel_unconfirmed")
            raise

if __name__ == "__main__": main()
