#!/usr/bin/env python3
"""Preflight or create only the isolated derived qualification resources."""
import argparse
import json
import subprocess
import sys
import time
import manifest

KUBECTL_COMMAND = ("kubectl",)

def call(context, args, data=None):
    p = subprocess.run([*KUBECTL_COMMAND, "--context", context, *args], input=data, text=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    if p.returncode:
        raise RuntimeError("kubectl operation failed: " + " ".join(args[:3]) + ": " + p.stderr.strip())
    return p.stdout

def get(context, namespace, kind, name):
    return json.loads(call(context, ["-n", namespace, "get", kind, name, "-o", "json"]))

def main():
    global KUBECTL_COMMAND
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--context", required=True)
    p.add_argument("--kubectl-backend", choices=("kubectl", "k3s"), default="kubectl", help="use standalone kubectl or k3s kubectl")
    p.add_argument("--namespace", required=True)
    p.add_argument("--schema", required=True)
    p.add_argument("--postgres-image", required=True)
    p.add_argument("--run", action="store_true", help="create the private pod after preflight")
    a = p.parse_args()
    KUBECTL_COMMAND = ("k3s", "kubectl") if a.kubectl_backend == "k3s" else ("kubectl",)
    objects = manifest.render(a.namespace, a.schema, a.postgres_image)["items"]
    ns = json.loads(call(a.context, ["get", "namespace", a.namespace, "-o", "json"]))
    if ns.get("metadata", {}).get("labels", {}).get("pod-security.kubernetes.io/enforce") != "restricted":
        raise RuntimeError("namespace must enforce restricted pod security")
    for kind in ("pods", "networkpolicies", "services"):
        existing = json.loads(call(a.context, ["-n", a.namespace, "get", kind, "-o", "json"]))
        if existing.get("items"):
            raise RuntimeError("qualification namespace must have no existing " + kind)
    required = {"derived-app": {"postgres-password", "database-url", "test-database-url", "encryption-key", "oidc-client-secret"}, "derived-oidc": {"tls.crt", "tls.key"}, "derived-mtls": {"token", "server.crt", "client.crt", "client.key"}, "derived-fixture": {"source.mp4"}}
    for name, keys in required.items():
        if not keys.issubset(get(a.context, a.namespace, "secret", name).get("data", {})):
            raise RuntimeError("missing keys in secret " + name)
    for name in ("derived-delivery", "derived-journal", "derived-storage"):
        if get(a.context, a.namespace, "pvc", name).get("status", {}).get("phase") != "Bound":
            raise RuntimeError("PVC not bound: " + name)
    for kind, name in (("configmap", "derived-pod-code"), ("networkpolicy", "qualification-only"), ("pod", "derived-api-worker")):
        output = call(a.context, ["-n", a.namespace, "get", kind, name, "--ignore-not-found", "-o", "name"])
        if output.strip(): raise RuntimeError("resource already exists: " + kind + "/" + name)
    print("Preflight passed: restricted namespace, expected secret keys, bound PVCs and no existing qualification resources.", flush=True)
    print("Admin must independently verify PVC provenance/read-only delivery, fixture pin, broker isolation, CNI enforcement and imported images.", flush=True)
    if not a.run: return
    for obj in objects:
        call(a.context, ["create", "-f", "-"], json.dumps(obj))
    print("Private pod created; preserving resources and diagnostics. Waiting for runner...", flush=True)
    deadline = time.monotonic() + 2160
    while time.monotonic() < deadline:
        pod = get(a.context, a.namespace, "pod", "derived-api-worker")
        statuses = pod.get("status", {}).get("containerStatuses", [])
        runner = next((s for s in statuses if s.get("name") == "runner"), None)
        terminated = (runner or {}).get("state", {}).get("terminated")
        if terminated:
            logs = call(a.context, ["-n", a.namespace, "logs", "derived-api-worker", "-c", "runner"])
            print(logs, end="")
            if terminated.get("exitCode") != 0: raise RuntimeError("runner failed; preserve pod and broker diagnostics")
            markers = ("PASS_PRIVATE_API_REAL_MODELS_WORKER_SIGKILL", "PASS_PRIVATE_REAL_WORKER_CANCEL_AND_PIN_RETIREMENT", "PASS_PRIVATE_ACTUAL_WORKER_IMAGE_SIGKILL")
            if not all(marker in logs for marker in markers): raise RuntimeError("runner exited without both required markers; preserve evidence")
            return
        if pod.get("status", {}).get("phase") == "Failed": raise RuntimeError("pod failed before runner completed; preserve evidence")
        time.sleep(5)
    raise RuntimeError("timeout; preserve pod and broker diagnostics")

if __name__ == "__main__":
    try: main()
    except (ValueError, RuntimeError) as e:
        print("Qualification stopped:", e, file=sys.stderr)
        sys.exit(1)
