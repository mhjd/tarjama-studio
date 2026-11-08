#!/usr/bin/env python3
"""Validate the private long fixture and wait: never enqueue a job."""
import hashlib
import json
import os
import pathlib
import re
import stat
import ssl
import time
import urllib.request
import urllib.error
import resume_checkpoint_check

MEDIA = "137c057111f14904aba9086d91713665.mp4"
SHA = "81eb39de20e5bd422be10f984a70e620f6b59fa12a65191c8243f9f35b8d54fa"
OWNER = "b8c904f88e9ee1ae6d21bdd19a688368"
PROJECT = "9576d4fbe4eb7521b2c1f8644d79b944"
SCHEMA = "test_0854aafda71fef1cbda41f5ae1221908"
SIZE = 315186658
# Stop early enough to leave a 1 GiB buffer above Tarjama's 10 GiB floor.
RESERVE_STOP_BYTES = 11 * 1024**3

class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        raise urllib.error.HTTPError(args[0].full_url, args[1], "redirect refused", args[3], args[4])

def validate_receipt(receipt, stage="committed"):
    expected = {"owner": OWNER, "project": PROJECT, "media": MEDIA, "generation": 1, "size": SIZE, "sha256": SHA}
    if not all(receipt.get(k) == v for k, v in expected.items()): raise ValueError("pin receipt identity mismatch")
    if not re.fullmatch(r"[a-f0-9]{32}", receipt.get("id", "")): raise ValueError("invalid pin id")
    if receipt.get("stage") != stage: raise ValueError("unexpected pin stage")

def validate_pin_pair(source, job):
    validate_receipt(source, "retired")
    validate_receipt(job, "committed")
    if source["id"] == job["id"]: raise ValueError("source and job pins must differ")

def verify_live_pin(path="/pin-receipt/receipt.json", stage="committed"):
    receipt = json.loads(pathlib.Path(path).read_text())
    validate_receipt(receipt, stage)
    client = ssl.create_default_context(cafile="/run/vps-tts-test-client/server.crt")
    client.load_cert_chain("/run/vps-tts-test-client/client.crt", "/run/vps-tts-test-client/client.key")
    token = pathlib.Path("/run/vps-tts-test-client/token").read_text().strip()
    if not token or "\n" in token or "\r" in token: raise SystemExit("invalid broker credential")
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect(), urllib.request.HTTPSHandler(context=client))
    request = urllib.request.Request("https://10.42.0.1:40007/v1/pins/" + receipt["id"], headers={"Authorization": "Bearer " + token})
    with opener.open(request, timeout=15) as response:
        data = response.read(16385)
        if len(data) > 16384: raise SystemExit("pin receipt too large")
        live = json.loads(data)
    validate_receipt(live, stage)
    if live["id"] != receipt["id"]: raise SystemExit("live pin mismatch")

def verify_resume_pins():
    source_path, job_path = "/pin-receipt/receipt.json", "/job-pin-receipt/receipt.json"
    source, job = json.loads(pathlib.Path(source_path).read_text()), json.loads(pathlib.Path(job_path).read_text())
    validate_pin_pair(source, job)
    verify_live_pin(source_path, "retired")
    verify_live_pin(job_path, "committed")

def validate_interrupted_receipt(receipt):
    if receipt.get("id") != "91eef9208ec9d3bcff1bd011f49694c1" or receipt.get("state") != "acknowledged": raise ValueError("interrupted operation not reconciled")

def validate_memory_interrupted_receipt(receipt, remote):
    if not re.fullmatch(r"[a-f0-9]{32}", remote or "") or receipt.get("id") != remote or receipt.get("state") != "acknowledged" or receipt.get("final_state") != "cancelled" or receipt.get("error") != "memory_below_threshold" or receipt.get("outputs") not in (None, {}):
        raise ValueError("memory interruption not reconciled")

def verify_interrupted_remote():
    # The interrupted operation was reconciled by the original recovery;
    # require the same terminal receipt before a new worker can start.
    remote = "91eef9208ec9d3bcff1bd011f49694c1"
    client = ssl.create_default_context(cafile="/run/vps-tts-test-client/server.crt")
    client.load_cert_chain("/run/vps-tts-test-client/client.crt", "/run/vps-tts-test-client/client.key")
    token = pathlib.Path("/run/vps-tts-test-client/token").read_text().strip()
    if not token or "\n" in token or "\r" in token: raise SystemExit("invalid broker credential")
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect(), urllib.request.HTTPSHandler(context=client))
    request = urllib.request.Request("https://10.42.0.1:40007/v1/jobs/" + remote, headers={"Authorization": "Bearer " + token})
    with opener.open(request, timeout=15) as response:
        raw = response.read(16385)
        if len(raw) > 16384: raise SystemExit("remote receipt too large")
        receipt = json.loads(raw)
    validate_interrupted_receipt(receipt)

def verify_memory_interrupted_remote():
    data = json.loads(pathlib.Path("/coord/restore-checkpoints.json").read_text())
    remote = data.get("memory_remote")
    if not isinstance(remote,str) or not re.fullmatch(r"[a-f0-9]{32}",remote): raise ValueError("missing memory operation identity")
    client = ssl.create_default_context(cafile="/run/vps-tts-test-client/server.crt")
    client.load_cert_chain("/run/vps-tts-test-client/client.crt", "/run/vps-tts-test-client/client.key")
    token = pathlib.Path("/run/vps-tts-test-client/token").read_text().strip()
    if not token or "\n" in token or "\r" in token: raise SystemExit("invalid broker credential")
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect(), urllib.request.HTTPSHandler(context=client))
    request = urllib.request.Request("https://10.42.0.1:40007/v1/jobs/"+remote, headers={"Authorization":"Bearer "+token})
    with opener.open(request, timeout=15) as response:
        raw = response.read(16385)
        if len(raw)>16384: raise SystemExit("remote receipt too large")
    validate_memory_interrupted_receipt(json.loads(raw),remote)

def verify_exit1_interrupted_remote():
    data = json.loads(pathlib.Path("/coord/restore-checkpoints.json").read_text())
    remote = data.get("exit1_remote")
    if not isinstance(remote, str) or not re.fullmatch(r"[a-f0-9]{32}", remote): raise ValueError("missing exit1 operation identity")
    client = ssl.create_default_context(cafile="/run/vps-tts-test-client/server.crt")
    client.load_cert_chain("/run/vps-tts-test-client/client.crt", "/run/vps-tts-test-client/client.key")
    token = pathlib.Path("/run/vps-tts-test-client/token").read_text().strip()
    if not token or "\n" in token or "\r" in token: raise ValueError("invalid broker credential")
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect(), urllib.request.HTTPSHandler(context=client))
    request = urllib.request.Request("https://10.42.0.1:40007/v1/jobs/"+remote, headers={"Authorization":"Bearer "+token})
    with opener.open(request, timeout=15) as response:
        raw = response.read(16385)
        if len(raw)>16384: raise ValueError("remote receipt too large")
    receipt = json.loads(raw)
    if receipt.get("id") != remote or receipt.get("state") != "acknowledged" or receipt.get("final_state") != "failed" or receipt.get("error") != "operation failed" or receipt.get("outputs") not in (None, {}): raise ValueError("exit1 receipt not reconciled")

def verify_source(source=None, target=None, mountinfo=None):
    source = source or pathlib.Path("/source") / MEDIA
    target = target or pathlib.Path("/shared/storage") / MEDIA
    mounts = (mountinfo or pathlib.Path("/proc/self/mountinfo")).read_text().splitlines()
    if not any(line.split()[4] == str(target) and "ro" in line.split()[5].split(",") for line in mounts): raise SystemExit("application source is not a read-only mount")
    fd = os.open(source, os.O_RDONLY | os.O_NOFOLLOW)
    try:
        before, mounted = os.fstat(fd), target.lstat()
        if not stat.S_ISREG(before.st_mode) or not stat.S_ISREG(mounted.st_mode) or before.st_size != SIZE or mounted.st_size != SIZE: raise SystemExit("source size or type mismatch")
        if (before.st_dev, before.st_ino) != (mounted.st_dev, mounted.st_ino): raise SystemExit("storage source is not the pinned source inode")
        digest = hashlib.sha256()
        with os.fdopen(fd, "rb", closefd=False) as stream:
            for chunk in iter(lambda: stream.read(1024*1024), b""): digest.update(chunk)
        after, source_name, target_name = os.fstat(fd), source.lstat(), target.lstat()
        identity = lambda v: (v.st_dev, v.st_ino, v.st_size, v.st_mtime_ns, v.st_ctime_ns)
        if digest.hexdigest() != SHA or any(identity(v) != identity(before) for v in (after, source_name, target_name)): raise SystemExit("source mismatch or changed")
    finally:
        os.close(fd)

def verify_resources():
    for path, minimum in (("/shared/storage", 3*1024**3), ("/scratch", 3*1024**3), ("/journal", 512*1024**2)):
        stat = os.statvfs(path)
        if stat.f_bavail * stat.f_frsize < minimum: raise SystemExit("insufficient qualification filesystem headroom: " + path)
    verify_reserve()

def verify_reserve(path="/delivery"):
    fs = os.statvfs(path)
    if fs.f_bavail * fs.f_frsize <= RESERVE_STOP_BYTES:
        raise SystemExit("qualification disk reserve threshold reached")

def main():
    end = time.monotonic() + 300
    while not pathlib.Path("/coord/seeded").is_file():
        if time.monotonic() > end: raise SystemExit("seed did not complete")
        time.sleep(1)
    identity = json.loads(pathlib.Path("/fixture/identity.json").read_text())
    if any(identity.get(k) != v for k, v in {"owner": OWNER, "project": PROJECT, "media": MEDIA, "schema": SCHEMA, "source_sha256": SHA, "source_size": SIZE, "generation": 1, "segments_count": 966}.items()): raise SystemExit("synthetic identity mismatch")
    binary_hash = hashlib.sha256(pathlib.Path("/worker/tarjama").read_bytes()).hexdigest()
    if binary_hash != "ee58819e2b2eff175d43fdae07d63704e9e38e71df1e864a84e9e21b6b50a1dc": raise SystemExit("qualification media binary mismatch")
    if len(pathlib.Path("/media-secret/token").read_text().strip()) < 32: raise SystemExit("qualification media token too short")
    if pathlib.Path("/coord/restore-checkpoints.json").exists(): verify_resume_pins()
    else: verify_live_pin()
    verify_source()
    verify_resources()
    for name in ("checkpoints", "source", "compose", "vad", "render"):
        pathlib.Path("/journal", name).mkdir(mode=0o700, exist_ok=True)
    if pathlib.Path("/coord/restore-checkpoints.json").exists():
        resume_checkpoint_check.verify("/coord/restore-checkpoints.json", "/journal/checkpoints", expected_count=142 if os.getenv("TARJAMA_QUALIFICATION_EXIT1") == "1" else None)
        verify_interrupted_remote()
        if os.getenv("TARJAMA_QUALIFICATION_EXIT1") == "1":
            verify_memory_interrupted_remote()
            verify_exit1_interrupted_remote()
        print("PASS_EXIT1_142_CHECKPOINT_FILES" if os.getenv("TARJAMA_QUALIFICATION_EXIT1") == "1" else "PASS_EXISTING_70_CHECKPOINT_FILES", flush=True)
    context = ssl.create_default_context(cafile="/oidc/tls.crt")
    end = time.monotonic() + 180
    while True:
        try:
            with urllib.request.urlopen("https://127.0.0.1:18443/.well-known/openid-configuration", context=context, timeout=2) as response:
                if json.load(response)["issuer"] != "https://127.0.0.1:18443": raise ValueError("wrong synthetic issuer")
            with urllib.request.urlopen("http://127.0.0.1:18100/readyz", timeout=2) as response:
                if response.status != 204: raise ValueError("API unavailable")
            break
        except OSError:
            if time.monotonic() > end: raise SystemExit("private API did not start")
            time.sleep(1)
    pathlib.Path("/coord/ready").touch(exist_ok=False)
    print("PASS_LONG_PREPARED_NO_JOB", flush=True)
    while True: time.sleep(60)

if __name__ == "__main__": main()
