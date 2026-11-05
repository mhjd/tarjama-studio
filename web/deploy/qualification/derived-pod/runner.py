#!/usr/bin/env python3
"""Fail closed before running the bounded private integration test."""
import hashlib
import json
import os
import pathlib
import re
import ssl
import subprocess
import time
import urllib.parse
import urllib.request

def require(condition, message):
    if not condition:
        raise SystemExit(message)

env = os.environ
schema = env.get("TARJAMA_INTEGRATED_FIXED_SCHEMA", "")
require(re.fullmatch(r"test_[0-9a-f]{32}", schema) is not None, "Invalid isolated schema")
url = urllib.parse.urlsplit(env.get("TEST_DATABASE_URL", ""))
require(url.scheme in ("postgres", "postgresql") and url.hostname == "127.0.0.1" and url.path == "/qualification", "Database must be isolated loopback qualification")
api_url = urllib.parse.urlsplit(pathlib.Path("/app-secrets/database-url").read_text().strip())
require((api_url.scheme, api_url.hostname, api_url.port, api_url.path, api_url.username, api_url.password) == (url.scheme, url.hostname, url.port, url.path, url.username, url.password), "API and test database differ")
require(urllib.parse.parse_qs(api_url.query).get("search_path") == [schema], "API schema mismatch")
require(env.get("TARJAMA_DUBBING_BROKER_URL") == "https://10.42.0.1:40007", "Unexpected broker")
mounts = pathlib.Path("/proc/self/mountinfo").read_text().splitlines()
require(any(line.split()[4] == "/delivery" and "ro" in line.split()[5].split(",") for line in mounts), "Delivery must be a read-only mount")
fixture = pathlib.Path("/fixture/source.mp4")
require(fixture.stat().st_size == 228806 and hashlib.sha256(fixture.read_bytes()).hexdigest() == "e526c9dfae9551a6d4bb9a3544d8b2b3ae10baa9e9ffdac3c9a4bcfbf2d31701", "Fixture mismatch")
for path, digest in [("/worker/tarjama", "ee58819e2b2eff175d43fdae07d63704e9e38e71df1e864a84e9e21b6b50a1dc"), ("/test", "3f5bbd951a54e73d6b16c3e8909ba33e0b6f207e12bdd5446e2126c64cd6e23f")]:
    require(hashlib.sha256(pathlib.Path(path).read_bytes()).hexdigest() == digest, "Binary mismatch: " + path)
require(os.statvfs("/shared/storage").f_bavail * os.statvfs("/shared/storage").f_frsize >= 3 * 1024**3, "Insufficient synthetic storage")
for part in ("checkpoints", "source", "compose", "vad", "render"):
    pathlib.Path("/journal", part).mkdir(parents=True, exist_ok=True)
context = ssl.create_default_context(cafile="/oidc/tls.crt")
deadline = time.monotonic() + 180
while True:
    try:
        with urllib.request.urlopen("https://127.0.0.1:18443/.well-known/openid-configuration", context=context, timeout=2) as res:
            require(json.load(res)["issuer"] == "https://127.0.0.1:18443", "OIDC issuer mismatch")
        with urllib.request.urlopen("http://127.0.0.1:18100/", timeout=2) as res:
            require(res.status == 200, "API unavailable")
        break
    except (OSError, ValueError):
        if time.monotonic() > deadline:
            raise SystemExit("Local API or synthetic issuer did not start")
        time.sleep(1)
os.execv("/test", ["/test", "-test.run", "^TestLiveAPIWorkerRealModelsSIGKILL$", "-test.count=1", "-test.timeout=30m", "-test.v"])
