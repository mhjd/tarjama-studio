#!/usr/bin/env python3
"""Render a private derived-pod variant with the actual worker image."""
import argparse
import hashlib
import importlib.util
import json
import pathlib

HERE = pathlib.Path(__file__).resolve().parent
spec = importlib.util.spec_from_file_location("derived_manifest", HERE.parent / "derived-pod" / "manifest.py")
base = importlib.util.module_from_spec(spec)
spec.loader.exec_module(base)
WORKER = "preview.local/atelier/dubbing-worker@sha256:3b40127480a90c7c93a8fbc12595970d66673f81e2ec5ad55da77b811f53009e"

def render(namespace, schema, postgres):
    objects = base.render(namespace, schema, postgres)
    config, _, pod = objects["items"]
    wrapper = (HERE / "wrapper.py").read_text()
    config["data"]["controller.py"] = (HERE / "controller.py").read_text()
    config["data"]["tarjama-wrapper"] = wrapper
    sha = hashlib.sha256(wrapper.encode()).hexdigest()
    runner = config["data"]["runner.py"]
    if runner.count("import hashlib\n") != 1: raise ValueError("unexpected runner imports")
    runner = runner.replace("import hashlib\n", "import hashlib\nimport json\n", 1)
    needle = '("/worker/tarjama", "ee58819e2b2eff175d43fdae07d63704e9e38e71df1e864a84e9e21b6b50a1dc")'
    if runner.count(needle) != 1: raise ValueError("unexpected derived runner")
    runner = runner.replace(needle, '("/worker/tarjama", "' + sha + '")')
    old = 'os.execv("/test", ["/test", "-test.run", "^TestLiveAPIWorkerRealModelsSIGKILL$", "-test.count=1", "-test.timeout=30m", "-test.v"])'
    if runner.count(old) != 1: raise ValueError("unexpected test launcher")
    new = '''deadline = time.monotonic() + 90
while True:
    try:
        with urllib.request.urlopen("http://127.0.0.1:18102/status", timeout=2) as response:
            json.load(response)
        break
    except OSError:
        if time.monotonic() > deadline: raise SystemExit("worker image controller did not start")
        time.sleep(1)
result = subprocess.run(["/test", "-test.run", "^TestLiveAPIWorkerRealModelsSIGKILL$", "-test.count=1", "-test.timeout=30m", "-test.v"], timeout=1805)
if result.returncode != 0:
    raise SystemExit(result.returncode)
deadline = time.monotonic() + 15
while True:
    with urllib.request.urlopen("http://127.0.0.1:18102/status", timeout=2) as response:
        state = json.load(response)
    started = [e for e in state["events"] if e.get("event") == "worker_started"]
    stopped = [e for e in state["events"] if e.get("event") == "worker_stopped"]
    if len(started) == 2 and len(stopped) == 2 and not state["running"]:
        require(started[0]["pid"] != started[1]["pid"] and [e["pid"] for e in stopped] == [e["pid"] for e in started] and all(e["returncode"] == -9 for e in stopped), "worker image SIGKILL/restart unconfirmed")
        print("PASS_PRIVATE_ACTUAL_WORKER_IMAGE_SIGKILL", flush=True)
        break
    if time.monotonic() > deadline:
        raise SystemExit("worker image lifecycle evidence incomplete")
    time.sleep(.1)'''
    config["data"]["runner.py"] = runner.replace(old, new)
    pod["spec"]["shareProcessNamespace"] = True
    pod["spec"]["volumes"].append({"name": "worker-wrapper", "configMap": {"name": "derived-pod-code", "defaultMode": 0o555}})
    test = next(c for c in pod["spec"]["containers"] if c["name"] == "runner")
    test["volumeMounts"].append({"name": "worker-wrapper", "mountPath": "/worker/tarjama", "subPath": "tarjama-wrapper", "readOnly": True})
    env = [e for e in test["env"] if e["name"].startswith("TARJAMA_DUBBING_")]
    env.extend(base.env(k, v) for k, v in {"TARJAMA_INTEGRATED_FIXED_SCHEMA": schema, "APP_MODE": "test", "PUBLIC_ORIGIN": "http://127.0.0.1:8090", "DATABASE_URL_FILE": "/app-secrets/database-url", "ENCRYPTION_KEY_FILE": "/app-secrets/encryption-key", "STORAGE_DIR": "/shared/storage"}.items())
    sidecar = {"name": "worker-image", "image": WORKER, "imagePullPolicy": "Never", "securityContext": base.SEC, "command": ["python3", "/code/controller.py"], "env": env, "volumeMounts": [base.mount("code", "/code", True), base.mount("app", "/app-secrets", True), base.mount("mtls", "/run/vps-tts-test-client", True), base.mount("delivery", "/delivery", True), base.mount("storage", "/shared/storage"), base.mount("journal", "/journal"), base.mount("tmp", "/tmp")], "resources": base.resources("2", "1Gi")}
    pod["spec"]["containers"].append(sidecar)
    return objects

def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--namespace", required=True)
    p.add_argument("--schema", required=True)
    p.add_argument("--postgres-image", required=True)
    a = p.parse_args()
    try: print(json.dumps(render(a.namespace, a.schema, a.postgres_image), indent=2))
    except ValueError as exc: p.error(str(exc))

if __name__ == "__main__": main()
