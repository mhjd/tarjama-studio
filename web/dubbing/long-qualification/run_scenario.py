#!/usr/bin/env python3
"""Drive one fenced synthetic long project in an isolated qualification pod."""
import argparse
import hashlib
import json
import os
import pathlib
import re
import signal
import stat
import time
import urllib.parse
import urllib.request
import stream_check

def audit_prior_cancellation(path, original, dubbing, segments_sha):
    fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    with os.fdopen(fd, "rb") as stream:
        before = os.fstat(stream.fileno())
        if not stat.S_ISREG(before.st_mode): raise ValueError("prior journal is not a regular file")
        raw = stream.read(2*1024*1024+1)
        after = os.fstat(stream.fileno())
    if len(raw) > 2*1024*1024 or (before.st_ino, before.st_size, before.st_mtime_ns, before.st_ctime_ns) != (after.st_ino, after.st_size, after.st_mtime_ns, after.st_ctime_ns):
        raise ValueError("prior journal changed or too large")
    events = [json.loads(line) for line in raw.splitlines()]
    starts = [e for e in events if e.get("event") == "start_intent"]
    if len(starts) != 1 or type(starts[0].get("deadline_unix")) is not int or starts[0].get("deadline_unix") != 1794025546 or starts[0].get("segments_sha256") != segments_sha or starts[0]["deadline_unix"] >= int(time.time()):
        raise ValueError("prior deadline or snapshot differs")
    stops = [(i, e) for i, e in enumerate(events) if e.get("event") == "stopped"]
    if len(stops) != 1 or stops[0][1].get("original_id") != original or stops[0][1].get("dubbing_id") != dubbing:
        raise ValueError("prior stop identity differs")
    after_stop = events[stops[0][0]+1:]
    if not any(e.get("event") == "dubbing_cancel_requested" for e in after_stop) or not any(e.get("event") == "original_cancel_unconfirmed" for e in after_stop):
        raise ValueError("prior cancellation evidence missing")
    if any(e.get("event") in ("recovery_intent", "existing_job_intent") for e in events):
        raise ValueError("prior journal already has a recovery intent")
    return {"legacy_journal_sha256": hashlib.sha256(raw).hexdigest(), "legacy_deadline_unix": starts[0]["deadline_unix"], "original_cancel": "unconfirmed_isolated_copy", "dubbing_cancel": "acknowledged_then_recovered", "interrupted_remote_id": "91eef9208ec9d3bcff1bd011f49694c1", "interrupted_remote_state": "acknowledged"}

def audit_prior_memory_interruption(path, original, dubbing, segments_sha):
    fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    with os.fdopen(fd, "rb") as stream:
        before = os.fstat(stream.fileno())
        if not stat.S_ISREG(before.st_mode): raise ValueError("prior memory journal is not regular")
        raw = stream.read(2*1024*1024+1)
        after = os.fstat(stream.fileno())
    if len(raw) > 2*1024*1024 or (before.st_ino,before.st_size,before.st_mtime_ns,before.st_ctime_ns) != (after.st_ino,after.st_size,after.st_mtime_ns,after.st_ctime_ns): raise ValueError("prior memory journal changed")
    events = [json.loads(line) for line in raw.splitlines()]
    intents = [event for event in events if event.get("event") == "existing_job_intent"]
    stops = [(index,event) for index,event in enumerate(events) if event.get("event") == "stopped"]
    if len(intents) != 1 or len(stops) != 1 or any(intents[0].get(k) != v for k,v in {"original_id":original,"dubbing_id":dubbing,"segments_sha256":segments_sha}.items()) or stops[0][1].get("original_id") != original or stops[0][1].get("dubbing_id") != dubbing: raise ValueError("prior memory history differs")
    if not all(any(event.get("event") == name for event in events[stops[0][0]+1:]) for name in ("dubbing_cancel_unconfirmed","original_cancel_unconfirmed")): raise ValueError("prior memory cancellation evidence missing")
    return {"memory_journal_sha256":hashlib.sha256(raw).hexdigest(),"memory_cancellation":"requires_independent_reconciliation"}

def audit_prior_exit1_interruption(path, original, dubbing, segments_sha):
    fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    with os.fdopen(fd, "rb") as stream:
        before = os.fstat(stream.fileno())
        if not stat.S_ISREG(before.st_mode): raise ValueError("prior exit1 journal is not regular")
        raw = stream.read(2*1024*1024+1)
        after = os.fstat(stream.fileno())
    if len(raw) > 2*1024*1024 or (before.st_ino,before.st_size,before.st_mtime_ns,before.st_ctime_ns) != (after.st_ino,after.st_size,after.st_mtime_ns,after.st_ctime_ns): raise ValueError("prior exit1 journal changed")
    events = [json.loads(line) for line in raw.splitlines()]
    intents = [event for event in events if event.get("event") == "existing_job_intent"]
    stops = [(index,event) for index,event in enumerate(events) if event.get("event") == "stopped"]
    if len(intents) != 1 or len(stops) != 1 or any(intents[0].get(k) != v for k,v in {"original_id":original,"dubbing_id":dubbing,"segments_sha256":segments_sha}.items()) or stops[0][1].get("original_id") != original or stops[0][1].get("dubbing_id") != dubbing:
        raise ValueError("prior exit1 history differs")
    after_stop = events[stops[0][0]+1:]
    for kind in ("dubbing", "original"):
        if sum(e.get("event") in (kind+"_cancel_requested", kind+"_cancel_unconfirmed") for e in after_stop) != 1:
            raise ValueError("prior cancellation evidence missing or ambiguous")
    return {"exit1_journal_sha256":hashlib.sha256(raw).hexdigest(),"exit1_cancellation":"requires_independent_reconciliation"}

def main():
    def terminate(_signal, _frame):
        raise KeyboardInterrupt("qualification terminated")
    signal.signal(signal.SIGTERM, terminate)
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--api-base", required=True)
    p.add_argument("--fixture-dir", required=True)
    p.add_argument("--session-dir", help="private renewed session directory; defaults to fixture")
    p.add_argument("--events", required=True, help="new private JSONL evidence file")
    p.add_argument("--deadline-seconds", type=int, required=True)
    p.add_argument("--poll-seconds", type=int, default=10)
    p.add_argument("--execute", action="store_true", help="enqueue the synthetic export and dubbing")
    p.add_argument("--resume", action="store_true", help="follow the same existing jobs without enqueuing")
    p.add_argument("--resume-recovered", action="store_true", help="follow an explicitly prepared cancelled job")
    p.add_argument("--resume-existing-job", action="store_true", help="follow the verified restored 70-checkpoint job without creating work")
    p.add_argument("--resume-memory-78", action="store_true", help="use a new intent after the separately reconciled 78-checkpoint interruption")
    p.add_argument("--resume-exit1-142", action="store_true", help="use separately reconciled exit1 retry")
    p.add_argument("--prepare-existing", action="store_true", help="persist a fenced intent before allowing workers to start")
    a = p.parse_args()
    if a.resume_recovered and not a.resume: p.error("--resume-recovered requires --resume")
    if a.resume_existing_job and (a.resume or a.resume_recovered): p.error("resume modes are exclusive")
    if a.resume_memory_78 and not a.resume_existing_job: p.error("memory resume requires existing job mode")
    if a.resume_exit1_142 and (not a.resume_existing_job or a.resume_memory_78): p.error("exit1 requires existing-job mode")
    if a.prepare_existing and (not a.resume_existing_job or a.execute): p.error("prepare-existing requires only resume-existing-job")
    api = urllib.parse.urlsplit(a.api_base)
    if api.scheme != "http" or api.hostname != "127.0.0.1" or api.port is None or api.path not in ("", "/") or api.query or api.fragment or api.username or api.password: p.error("loopback API required")
    if not 0 < a.deadline_seconds <= 172800: p.error("deadline must be at most 48 hours")
    if not 1 <= a.poll_seconds <= 60: p.error("poll interval must be 1–60 seconds")
    root = pathlib.Path(a.fixture_dir)
    identity = json.loads((root / "identity.json").read_text())
    pid = identity.get("project", "")
    if not re.fullmatch(r"[a-f0-9]{32}", pid) or not re.fullmatch(r"test_[a-f0-9]{32}", identity.get("schema", "")) or identity.get("version") != 1: p.error("invalid private fixture identity")
    session = pathlib.Path(a.session_dir) if a.session_dir else root
    cookie = stream_check.cookie_from_file(session / "cookie.txt")
    csrf = (session / "csrf.txt").read_text().strip()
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
    media_identity = doc.get("media_identity") or {}
    if doc.get("id") != pid or doc.get("version") != 1 or doc.get("generation") != 1 or doc.get("media") != identity.get("media") or media_identity.get("name") != identity.get("media") or media_identity.get("size") != identity.get("source_size") or media_identity.get("generation") != 1 or media_identity.get("sha256") != identity.get("source_sha256") or doc.get("duration_ms") != identity.get("duration_ms") or not isinstance(doc.get("segments"), list) or len(doc["segments"]) != identity.get("segments_count"):
        raise ValueError("fixture changed")
    def segment_sha(project):
        return hashlib.sha256(json.dumps(project.get("segments"), sort_keys=True, ensure_ascii=False, separators=(",", ":")).encode()).hexdigest()
    segment_identity = segment_sha(doc)
    history = []
    if a.resume_existing_job:
        if len(jobs) != 1 or jobs[0].get("kind") != "export_fr_low" or jobs[0].get("state") != "succeeded" or len(dub) != 1 or dub[0].get("id") != "955d0ec1fa2ba59703cd6d166046e6af" or dub[0].get("source_version") != 1 or dub[0].get("generation") != 1 or dub[0].get("recovery_prepared") is not True or dub[0].get("state") not in ("queued", "running", "succeeded"):
            raise ValueError("restored job identity or state differs")
        original, dubbing = jobs[0].get("id", ""), dub[0]["id"]
        if not re.fullmatch(r"[a-f0-9]{32}", original): raise ValueError("invalid original job")
        stream_check.available(base + path + "/exports/" + original, cookie)
        prior = audit_prior_cancellation(pathlib.Path(a.events).with_name("scenario.jsonl"), original, dubbing, segment_identity)
        if a.resume_memory_78 or a.resume_exit1_142:
            prior.update(audit_prior_memory_interruption(pathlib.Path(a.events).with_name("resume-existing-v2.jsonl"), original, dubbing, segment_identity))
        if a.resume_exit1_142:
            prior.update(audit_prior_exit1_interruption(pathlib.Path(a.events).with_name("resume-memory-v1.jsonl"), original, dubbing, segment_identity))
        if os.path.lexists(a.events):
            event_fd = os.open(a.events, os.O_RDONLY | os.O_NOFOLLOW)
            with os.fdopen(event_fd, "rb") as events: raw = events.read(2*1024*1024+1)
            if len(raw) > 2*1024*1024: raise ValueError("event history too large")
            history = [json.loads(line) for line in raw.splitlines()]
            intents = [event for event in history if event.get("event") == "existing_job_intent"]
            if len(intents) != 1 or any(event.get("event") == "stopped" for event in history): raise ValueError("existing job evidence requires review")
            intent = intents[0]
            if intent.get("original_id") != original or intent.get("dubbing_id") != dubbing or intent.get("segments_sha256") != segment_identity or type(intent.get("deadline_unix")) is not int: raise ValueError("existing job evidence differs")
            if any(intent.get(key) != value for key, value in prior.items()): raise ValueError("prior cancellation evidence changed")
            if type(intent.get("created_unix")) is not int or type(intent.get("budget_seconds")) is not int or not 0 < intent["budget_seconds"] <= 172800 or intent["created_unix"] <= prior["legacy_deadline_unix"] or intent["deadline_unix"] != intent["created_unix"] + intent["budget_seconds"]: raise ValueError("invalid new qualification deadline")
            if intent["deadline_unix"] <= int(time.time()): raise ValueError("existing job deadline expired")
        elif a.execute:
            raise ValueError("persist existing job intent before starting workers")
        if a.prepare_existing and not history:
            fd = os.open(a.events, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
            with os.fdopen(fd, "w") as evidence:
                created = int(time.time())
                evidence.write(json.dumps({"event":"existing_job_intent", "original_id":original, "dubbing_id":dubbing, "segments_sha256":segment_identity, "created_unix":created, "budget_seconds":a.deadline_seconds, "deadline_unix":created+a.deadline_seconds, **prior})+"\n")
                evidence.flush(); os.fsync(evidence.fileno())
            parent = os.open(str(pathlib.Path(a.events).parent), os.O_RDONLY)
            try: os.fsync(parent)
            finally: os.close(parent)
            print("PASS_EXISTING_JOB_INTENT; no job created", flush=True)
            return
    elif a.resume:
        if len(jobs) != 1 or jobs[0].get("kind") != "export_fr_low" or len(dub) != 1 or dub[0].get("source_version") != 1 or dub[0].get("generation") != 1:
            raise ValueError("resume requires exactly the original jobs")
        history_fd = os.open(a.events, os.O_RDONLY | os.O_NOFOLLOW)
        with os.fdopen(history_fd, "rb") as history_file: history_bytes = history_file.read(2*1024*1024+1)
        if len(history_bytes) > 2*1024*1024: raise ValueError("event history too large")
        history = [json.loads(line) for line in history_bytes.splitlines()]
        starts = [event for event in history if event.get("event") == "start_intent"]
        stopped = any(event.get("event") == "stopped" for event in history)
        if len(starts) != 1 or type(starts[0].get("deadline_unix")) is not int or starts[0].get("segments_sha256") != segment_identity or (stopped and not a.resume_recovered):
            raise ValueError("resume requires an uncancelled start intent")
        if a.resume_recovered and (not stopped or dub[0].get("recovery_prepared") is not True or dub[0].get("state") not in ("queued", "running", "succeeded")):
            raise ValueError("cancelled job has not been explicitly prepared for recovery")
        recoveries = [event for event in history if event.get("event") == "recovery_intent"]
        if len(recoveries) > 1 or any(type(event.get("deadline_unix")) is not int for event in recoveries):
            raise ValueError("invalid recovery history")
        for event in history:
            if event.get("original_id") not in (None, jobs[0].get("id")) or event.get("dubbing_id") not in (None, dub[0].get("id")):
                raise ValueError("event history job mismatch")
    elif jobs or dub:
        raise ValueError("fixture already has jobs")
    print("PASS_SYNTHETIC_PROJECT_PREFLIGHT; no job launched", flush=True)
    if not a.execute: return
    fd = os.open(a.events, os.O_WRONLY | os.O_NOFOLLOW | (os.O_APPEND if a.resume or a.resume_existing_job else os.O_CREAT | os.O_EXCL), 0o600)
    start = time.monotonic()
    with os.fdopen(fd, "a" if a.resume or a.resume_existing_job else "w") as events:
        def record(name, **fields):
            events.write(json.dumps({"event": name, "elapsed_seconds": round(time.monotonic()-start, 3), **fields}) + "\n")
            events.flush(); os.fsync(events.fileno())
        original_id = dub_id = None
        available_before = a.resume_existing_job or any(event.get("event") == "original_available_before_completion" for event in history)
        available_during = any(event.get("event") == "original_available_during_dubbing" for event in history)
        try:
            if a.resume_existing_job:
                deadline_unix = intent["deadline_unix"]
                original_id, dub_id = original, dubbing
                record("resumed_existing_job", original_id=original_id, dubbing_id=dub_id)
            elif a.resume:
                deadline_unix = starts[0]["deadline_unix"]
                if a.resume_recovered:
                    deadline_unix = recoveries[0]["deadline_unix"] if recoveries else int(time.time()) + a.deadline_seconds
                    if not recoveries: record("recovery_intent", deadline_unix=deadline_unix, original_id=jobs[0]["id"], dubbing_id=dub[0]["id"])
                record("resumed", original_id=jobs[0]["id"], dubbing_id=dub[0]["id"])
            else:
                deadline_unix = int(time.time()) + a.deadline_seconds
                record("start_intent", deadline_unix=deadline_unix, segments_sha256=segment_identity)
                request("POST", path + "/exports", {"version": 1, "track": "fr", "quality": "low", "dub": True})
                record("queued")
            completed_revalidation = bool(a.resume and any(event.get("event") == "both_available" for event in history) and jobs[0].get("state") == "succeeded" and dub[0].get("state") == "succeeded")
            while time.time() < deadline_unix or completed_revalidation:
                completed_revalidation = False
                project = request("GET", path)
                if project["project"].get("version") != 1 or project["project"].get("generation") != 1 or segment_sha(project["project"]) != segment_identity: raise ValueError("fixture became stale")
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
                        event = "both_available_revalidated" if any(e.get("event") == "both_available" for e in history) else "both_available"
                        record(event, original_id=original_id, dubbing_id=dub_id)
                        print("PASS_LONG_AVAILABILITY; run stream_check after for both MP4s", flush=True)
                        return
                time.sleep(a.poll_seconds)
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
