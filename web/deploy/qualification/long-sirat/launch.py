#!/usr/bin/env python3
"""Explicit coordinated start/resume; never used by pod startup."""
import fcntl
import json
import os
import pathlib
import re
import signal
import stat
import subprocess
import sys
import boot
import resume_checkpoint_check

PROJECT = "9576d4fbe4eb7521b2c1f8644d79b944"
SCHEMA = "test_0854aafda71fef1cbda41f5ae1221908"

def qualification_deadline(value):
    if not re.fullmatch(r"[0-9]{1,6}", value) or not 0 < int(value) <= 172800:
        raise SystemExit("qualification deadline must be 1–172800 seconds")
    return value

def run_checked(command, lock, monitor_path=None):
    if monitor_path is not None:
        boot.verify_reserve(monitor_path)
    child = subprocess.Popen(command, pass_fds=(lock,))
    previous = {sig: signal.getsignal(sig) for sig in (signal.SIGTERM, signal.SIGINT)}
    def forward(_sig, _frame):
        if child.poll() is None: child.send_signal(signal.SIGTERM)
    try:
        for sig in previous: signal.signal(sig, forward)
        while True:
            try:
                code = child.wait(timeout=2 if monitor_path is not None else None)
                break
            except subprocess.TimeoutExpired:
                try:
                    boot.verify_reserve(monitor_path)
                except (OSError, SystemExit):
                    print("DISK_RESERVE_STOP: requesting graceful cancellation; reconcile remote jobs", file=sys.stderr, flush=True)
                    child.send_signal(signal.SIGTERM)
                    try:
                        child.wait(timeout=60)
                    except subprocess.TimeoutExpired:
                        child.kill(); child.wait()
                    raise SystemExit("qualification stopped: disk reserve unavailable or below threshold")
    finally:
        for sig, handler in previous.items(): signal.signal(sig, handler)
    if code: raise subprocess.CalledProcessError(code, command)

def main(argv=None, journal=pathlib.Path("/journal"), coord=pathlib.Path("/coord")):
    argv = sys.argv[1:] if argv is None else argv
    if argv not in (["--confirmed-window"], ["--confirmed-window", "--resume"], ["--confirmed-window", "--resume", "--resume-recovered"], ["--confirmed-window", "--resume-existing-job"], ["--confirmed-window", "--resume-memory-78"], ["--confirmed-window", "--resume-exit1-142"]):
        raise SystemExit("explicit --confirmed-window required")
    exit1_configured = os.getenv("TARJAMA_QUALIFICATION_EXIT1") == "1"
    if exit1_configured != (argv == ["--confirmed-window", "--resume-exit1-142"]): raise SystemExit("exit1 launch mode does not match the private pod")
    resume = "--resume" in argv
    exit1 = "--resume-exit1-142" in argv
    memory = "--resume-memory-78" in argv or exit1
    existing = "--resume-existing-job" in argv or memory
    if not (coord / "ready").is_file(): raise SystemExit("pod preflight missing")
    if existing: boot.verify_resume_pins()
    else: boot.verify_live_pin()
    boot.verify_source(); boot.verify_resources()
    lock = os.open(journal / "long-active.lock", os.O_RDWR | os.O_CREAT | os.O_NOFOLLOW, 0o600)
    try:
        try: fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError: raise SystemExit("another long pilot is active")
        marker = journal / "long-launch.once"
        expected = {"version": 1, "project": PROJECT, "schema": SCHEMA}
        if resume:
            fd = os.open(marker, os.O_RDONLY | os.O_NOFOLLOW)
            with os.fdopen(fd) as src:
                if json.load(src) != expected: raise SystemExit("launch marker differs")
        base = "http://127.0.0.1:18100"
        deadline = qualification_deadline(os.environ.get("TARJAMA_QUALIFICATION_DEADLINE_SECONDS", "36000"))
        event_name = "resume-exit1-v1.jsonl" if exit1 else ("resume-memory-v1.jsonl" if memory else ("resume-existing-v2.jsonl" if existing else "scenario.jsonl"))
        scenario = ["python3", "/code/run_scenario.py", "--api-base", base, "--fixture-dir", "/fixture", "--events", str(journal / event_name), "--deadline-seconds", deadline]
        if resume: scenario.append("--resume")
        if "--resume-recovered" in argv: scenario.append("--resume-recovered")
        if existing: scenario.extend(["--resume-existing-job", "--session-dir", "/resume-session"])
        if exit1: scenario.append("--resume-exit1-142")
        elif memory: scenario.append("--resume-memory-78")
        run_checked(scenario, lock)
        if existing:
            boot.verify_interrupted_remote()
            if memory: boot.verify_memory_interrupted_remote()
            if exit1: boot.verify_exit1_interrupted_remote()
            run_checked(scenario + ["--prepare-existing"], lock)
            # Revalidate after preparing the intent and immediately before the
            # barrier. Private volumes still require exclusion of other writers.
            resume_checkpoint_check.verify("/coord/restore-checkpoints.json", "/journal/checkpoints", expected_count=142 if exit1 else None)
            boot.verify_resume_pins()
            boot.verify_interrupted_remote()
            if memory: boot.verify_memory_interrupted_remote()
            if exit1: boot.verify_exit1_interrupted_remote()
        elif not resume:
            fd = os.open(marker, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
            with os.fdopen(fd, "w") as out:
                json.dump(expected, out); out.write("\n"); out.flush(); os.fsync(out.fileno())
        # This ephemeral gate is absent after pod creation/recreation, even if
        # retained PostgreSQL contains queued jobs. It is opened only here.
        gate = coord / "workers-enabled"
        try:
            fd = os.open(gate, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
        except FileExistsError:
            fd = os.open(gate, os.O_RDONLY | os.O_NOFOLLOW)
        try:
            if not stat.S_ISREG(os.fstat(fd).st_mode): raise SystemExit("invalid worker gate")
        finally: os.close(fd)
        run_checked(scenario + ["--execute"], lock, "/delivery")
        events = [json.loads(line) for line in (journal / event_name).read_text().splitlines()]
        last = [e for e in events if e.get("event") == "both_available"]
        if len(last) != 1: raise SystemExit("missing or duplicated final event")
        original, dubbed = last[0]["original_id"], last[0]["dubbing_id"]
        if not all(re.fullmatch(r"[a-f0-9]{32}", x) for x in (original, dubbed)): raise SystemExit("invalid export IDs")
        report = journal / "streams-after.json"
        if report.exists():
            fd = os.open(report, os.O_RDONLY | os.O_NOFOLLOW)
            with os.fdopen(fd) as src: saved = json.load(src)
            if saved.get("phase") != "after" or saved.get("project_id") != PROJECT or saved.get("original_export_id") != original or saved.get("dubbed_export_id") != dubbed or not all(re.fullmatch(r"[a-f0-9]{64}", saved.get(k, {}).get("sha256", "")) and saved[k].get("bytes", 0) > 0 for k in ("original", "dubbed")):
                raise SystemExit("existing stream report invalid; preserve for review")
            # This checks the saved report's shape and IDs, not the bytes now
            # served by the API. Do not describe it as a fresh media check.
            print("PREVIOUS_STREAM_REPORT_IDENTITIES_MATCH; media bytes not rechecked", flush=True)
        else:
            cookie_file = "/resume-session/cookie.txt" if existing else "/fixture/cookie.txt"
            run_checked(["python3", "/code/stream_check.py", "--phase", "after", "--original-url", f"{base}/api/projects/{PROJECT}/exports/{original}", "--dubbed-url", f"{base}/api/projects/{PROJECT}/doublages/{dubbed}", "--cookie-file", cookie_file, "--disk-path", "/scratch", "--output", str(report), "--deadline-seconds", "14400"], lock, "/delivery")
            print("PASS_PRIVATE_LONG_STREAMS; compare SHA to broker receipts and review quality", flush=True)
    finally:
        os.close(lock)

if __name__ == "__main__": main()
