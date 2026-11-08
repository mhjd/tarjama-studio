#!/usr/bin/env python3
"""Private preflight/create/run; creation never starts a long job."""
import argparse
import base64
import hashlib
import json
import re
import subprocess
import sys
import urllib.parse
import boot
import manifest
import exit1_recovery_manifest as exit1

def quantity_bytes(value):
    match = re.fullmatch(r"([0-9]+)(Ki|Mi|Gi|Ti|K|M|G|T)?", value or "")
    if not match: raise ValueError("unsupported PVC capacity")
    units = {None: 1, "Ki": 1024, "Mi": 1024**2, "Gi": 1024**3, "Ti": 1024**4, "K": 1000, "M": 1000**2, "G": 1000**3, "T": 1000**4}
    return int(match.group(1)) * units[match.group(2)]

def verify_migration_db_pod(pod, name):
    if not re.fullmatch(r"[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?", name): raise RuntimeError("invalid migration inspection pod")
    if pod.get("metadata", {}).get("name") != name: raise RuntimeError("migration inspection pod identity differs")
    spec = pod.get("spec", {})
    if spec.get("hostNetwork", False) or spec.get("hostPID", False) or spec.get("hostIPC", False) or spec.get("initContainers", []) or spec.get("ephemeralContainers", []): raise RuntimeError("unsafe migration inspection pod")
    security = spec.get("securityContext", {})
    if security.get("runAsUser") != 10001 or security.get("runAsNonRoot") is not True or security.get("seccompProfile", {}).get("type") != "RuntimeDefault": raise RuntimeError("unsafe migration inspection identity")
    containers = spec.get("containers", [])
    if len(containers) != 1 or containers[0].get("name") != "postgres" or containers[0].get("image") != manifest.POSTGRES or containers[0].get("imagePullPolicy") != "Never": raise RuntimeError("unexpected migration inspection container")
    c = containers[0]; cs = c.get("securityContext", {})
    if cs.get("allowPrivilegeEscalation") is not False or cs.get("readOnlyRootFilesystem") is not True or cs.get("capabilities", {}).get("drop") != ["ALL"]: raise RuntimeError("unsafe migration inspection container")
    if c.get("command") != ["docker-entrypoint.sh", "postgres", "-c", "listen_addresses=127.0.0.1"]: raise RuntimeError("unexpected migration database command")
    env = {x.get("name"): x for x in c.get("env", [])}
    if env.get("POSTGRES_USER", {}).get("value") != "qualification" or env.get("POSTGRES_DB", {}).get("value") != "qualification" or env.get("PGDATA", {}).get("value") != "/pg/data" or env.get("POSTGRES_PASSWORD", {}).get("valueFrom", {}).get("secretKeyRef") != {"name":"long-app","key":"postgres-password"}: raise RuntimeError("unexpected migration database settings")
    volumes = {v.get("name"): v for v in spec.get("volumes", [])}
    if set(volumes) != {"db", "pgsocket", "tmp"} or volumes.get("db", {}).get("persistentVolumeClaim", {}).get("claimName") != "long-db" or "emptyDir" not in volumes.get("pgsocket", {}) or "emptyDir" not in volumes.get("tmp", {}): raise RuntimeError("migration inspection database volume differs")
    mounts = c.get("volumeMounts", [])
    if len(mounts) != 3 or {m.get("name") for m in mounts} != set(volumes) or not any(m.get("name") == "db" and m.get("mountPath") == "/pg" for m in mounts): raise RuntimeError("migration database mounts differ")
    statuses = pod.get("status", {}).get("containerStatuses", [])
    if len(statuses) != 1 or statuses[0].get("name") != "postgres" or not statuses[0].get("state", {}).get("running"): raise RuntimeError("migration inspection database is not running")

def migration_check_sql(exit1_mode=False):
    if exit1_mode:
        return "SELECT CASE WHEN current_database()='qualification' AND current_schema()='" + manifest.SCHEMA + "' AND (SELECT count(*) FROM schema_migrations WHERE name IN ('019_dubbing_memory_retries.sql','020_dubbing_memory_wait.sql','021_dubbing_capacity_wait.sql','022_dubbing_qwen_failure_diagnostics.sql','023_dubbing_exit1_private_retry.sql'))=5 THEN '1' ELSE '0' END"
    return "SELECT CASE WHEN current_database()='qualification' AND current_schema()='" + manifest.SCHEMA + "' AND (SELECT count(*) FROM schema_migrations WHERE name IN ('019_dubbing_memory_retries.sql','020_dubbing_memory_wait.sql','021_dubbing_capacity_wait.sql'))=3 THEN '1' ELSE '0' END"

def verify_runtime_image(entry, reference, expected_config, image_status, inspect_container):
    if image_status.get("id") != expected_config:
        raise RuntimeError("CRI image configuration mismatch: " + reference)
    observed = entry.get("imageID", "")
    if observed.startswith("containerd://"): observed = observed.removeprefix("containerd://")
    if observed in (reference, reference.split("@", 1)[1]):
        return
    aliases = image_status.get("repoDigests")
    if not isinstance(aliases, list) or observed not in aliases:
        raise RuntimeError("candidate image runtime identity unconfirmed: " + reference)
    container = entry.get("containerID", "")
    if not re.fullmatch(r"containerd://[a-f0-9]{64}", container):
        raise RuntimeError("candidate container identity missing: " + reference)
    container_id = container.removeprefix("containerd://")
    inspection = inspect_container(container_id)
    try:
        image = inspection["info"]["config"]["image"]
        if inspection["status"]["id"] != container_id or image["image"] != expected_config or image["user_specified_image"] != reference:
            raise ValueError()
    except (KeyError, TypeError, ValueError):
        raise RuntimeError("candidate container image proof mismatch: " + reference) from None

def validate_secret_values(secrets, resume_existing=False):
    try:
        def value(name, key): return base64.b64decode(secrets[name][key], validate=True)
        sql, identity = value("long-fixture", "fixture.sql"), value("long-fixture", "identity.json")
        if hashlib.sha256(sql).hexdigest() != manifest.SQL_SHA or hashlib.sha256(identity).hexdigest() != manifest.IDENTITY_SHA: raise ValueError()
        cookie = value("long-fixture", "cookie.txt").decode().strip()
        csrf = value("long-fixture", "csrf.txt").decode().strip()
        if not re.fullmatch(r"tarjama_session=[a-f0-9]{64}", cookie) or not re.fullmatch(r"[a-f0-9]{32}", csrf): raise ValueError()
        if hashlib.sha256(cookie.split("=", 1)[1].encode()).hexdigest().encode() not in sql or csrf.encode() not in sql: raise ValueError()
        if resume_existing:
            new_cookie = value("long-resume-session", "cookie.txt").decode().strip()
            new_csrf = value("long-resume-session", "csrf.txt").decode().strip()
            if not re.fullmatch(r"tarjama_session=[a-f0-9]{64}", new_cookie) or not re.fullmatch(r"[a-f0-9]{32}", new_csrf) or new_cookie == cookie or new_csrf == csrf: raise ValueError()
        initial_pin = json.loads(value("long-pin-receipt", "receipt.json"))
        if resume_existing:
            boot.validate_pin_pair(initial_pin, json.loads(value("long-job-pin-receipt", "receipt.json")))
        else:
            boot.validate_receipt(initial_pin)
        if len(value("long-media-token", "token").strip()) < 32: raise ValueError()
        dsn = urllib.parse.urlsplit(value("long-app", "database-url").decode().strip())
        password = value("long-app", "postgres-password").decode().strip()
        if dsn.scheme not in ("postgres", "postgresql") or dsn.hostname != "127.0.0.1" or dsn.username != "qualification" or dsn.path != "/qualification" or urllib.parse.parse_qs(dsn.query).get("search_path") != [manifest.SCHEMA] or urllib.parse.unquote(dsn.password or "") != password or not password: raise ValueError()
        if len(base64.b64decode(value("long-app", "encryption-key").strip(), validate=True)) != 32 or not value("long-app", "oidc-client-secret").strip(): raise ValueError()
    except (KeyError, UnicodeError, ValueError, TypeError, json.JSONDecodeError) as exc:
        raise ValueError("qualification secret contents are inconsistent") from None

def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--context", required=True)
    parser.add_argument("--namespace", required=True)
    parser.add_argument("--kubectl-backend", choices=("k3s", "kubectl"), default="k3s")
    parser.add_argument("--action", choices=("preflight", "create", "prepare-existing", "recreate", "verify-existing", "run"), default="preflight")
    parser.add_argument("--confirmed-window", action="store_true")
    parser.add_argument("--resume", action="store_true", help="follow existing jobs without creating new ones")
    parser.add_argument("--resume-recovered", action="store_true", help="follow an explicitly recovered cancelled job")
    parser.add_argument("--resume-existing-job", action="store_true", help="use only the verified restored 70-checkpoint job")
    parser.add_argument("--resume-memory-78", action="store_true", help="prepare the independently reconciled memory recovery")
    parser.add_argument("--resume-exit1-142", action="store_true", help="explicitly prepared exit1 snapshot only")
    parser.add_argument("--migration-db-pod", help="running private PostgreSQL inspection pod for memory preflight")
    a = parser.parse_args()
    if a.namespace == exit1.NAMESPACE and not a.resume_exit1_142: parser.error("this namespace requires exit1 mode")
    if a.resume_exit1_142 and (a.namespace != exit1.NAMESPACE or not a.resume_existing_job or a.resume_memory_78): parser.error("exit1 requires the fixed namespace and existing-job mode")
    if a.resume and a.action != "run": parser.error("--resume is valid only for run")
    if a.resume_recovered and not a.resume: parser.error("--resume-recovered requires --resume")
    if a.resume_memory_78 and (not a.resume_existing_job or a.action not in ("preflight", "prepare-existing", "verify-existing", "run")): parser.error("memory resume requires existing-job mode")
    if a.resume_existing_job and (a.resume or a.resume_recovered or a.action not in ("preflight", "prepare-existing", "verify-existing", "run")): parser.error("invalid existing-job mode")
    if a.action == "prepare-existing" and not a.resume_existing_job: parser.error("prepare-existing requires --resume-existing-job")
    if a.migration_db_pod and not (a.action == "preflight" and (a.resume_memory_78 or a.resume_exit1_142)): parser.error("migration DB pod is only valid for memory preflight")
    if a.action == "preflight" and (a.resume_memory_78 or a.resume_exit1_142) and not a.migration_db_pod: parser.error("memory preflight requires --migration-db-pod")
    objects = manifest.render(a.namespace, resume_existing=a.resume_existing_job, resume_exit1=a.resume_exit1_142)["items"]
    cmd = ["k3s", "kubectl"] if a.kubectl_backend == "k3s" else ["kubectl"]
    def call(args, input=None, capture=True):
        result = subprocess.run([*cmd, "--context", a.context, *args], input=input, text=True, stdout=subprocess.PIPE if capture else None, stderr=subprocess.PIPE if capture else None)
        if result.returncode: raise RuntimeError("kubectl failed: " + " ".join(args[:4]) + (": " + result.stderr.strip() if capture else ""))
        return result.stdout if capture else ""
    def get(kind, name): return json.loads(call(["-n", a.namespace, "get", kind, name, "-o", "json"]))
    ns = json.loads(call(["get", "namespace", a.namespace, "-o", "json"]))
    if ns.get("metadata", {}).get("labels", {}).get("pod-security.kubernetes.io/enforce") != "restricted": raise RuntimeError("namespace must enforce restricted")
    required = {"long-app": {"postgres-password", "database-url", "encryption-key", "oidc-client-secret"}, "long-oidc": {"tls.crt", "tls.key"}, "long-mtls": {"token", "server.crt", "client.crt", "client.key"}, "long-media-token": {"token"}, "long-pin-receipt": {"receipt.json"}, "long-fixture": {"fixture.sql", "identity.json", "cookie.txt", "csrf.txt"}}
    if a.resume_existing_job:
        required["long-exit1-session" if a.resume_exit1_142 else "long-resume-session"] = {"cookie.txt", "csrf.txt"}
        required["long-exit1-job-pin-receipt" if a.resume_exit1_142 else "long-job-pin-receipt"] = {"receipt.json"}
    secrets = {}
    for name, keys in required.items():
        secret = get("secret", name)
        if name != "long-mtls" and secret.get("immutable") is not True: raise RuntimeError("qualification secret must be immutable: " + name)
        secrets[name] = secret.get("data", {})
        if not keys.issubset(secrets[name]): raise RuntimeError("missing secret keys: " + name)
    if a.resume_exit1_142:
        secrets["long-resume-session"] = secrets["long-exit1-session"]
        secrets["long-job-pin-receipt"] = secrets["long-exit1-job-pin-receipt"]
    validate_secret_values(secrets, resume_existing=a.resume_existing_job)
    capacities = {"long-source": 315186658, "long-delivery": 8*1024**3, "long-storage": 4*1024**3, "long-scratch": 4*1024**3, "long-journal": 2*1024**3, "long-db": 1*1024**3}
    for name, minimum in capacities.items():
        pvc = get("pvc", name)
        if pvc.get("status", {}).get("phase") != "Bound": raise RuntimeError("PVC not bound: " + name)
        if quantity_bytes(pvc.get("status", {}).get("capacity", {}).get("storage")) < minimum: raise RuntimeError("PVC capacity too small: " + name)
    for kind in ("pods", "services", "networkpolicies"):
        items = json.loads(call(["-n", a.namespace, "get", kind, "-o", "json"])).get("items", [])
        if a.action in ("run", "verify-existing"): allowed = {"pods": {"long-sirat"}, "services": set(), "networkpolicies": {"long-sirat-only"}}[kind]
        elif a.action == "recreate": allowed = {"pods": set(), "services": set(), "networkpolicies": {"long-sirat-only"}}[kind]
        elif a.action == "preflight" and (a.resume_memory_78 or a.resume_exit1_142): allowed = {a.migration_db_pod} if kind == "pods" else ({"long-db-preflight-only"} if kind == "networkpolicies" else set())
        else: allowed = set()
        if {x["metadata"]["name"] for x in items} != allowed: raise RuntimeError("namespace has unexpected " + kind)
    if a.action in ("preflight", "create", "prepare-existing") and call(["-n", a.namespace, "get", "configmap", "long-sirat-code", "--ignore-not-found", "-o", "name"]).strip():
        raise RuntimeError("qualification configmap already exists")
    if a.action == "preflight" and (a.resume_memory_78 or a.resume_exit1_142):
        policy = get("networkpolicy", "long-db-preflight-only").get("spec", {})
        if policy.get("podSelector") != {} or set(policy.get("policyTypes", [])) != {"Ingress", "Egress"} or policy.get("ingress", []) != [] or policy.get("egress", []) != []: raise RuntimeError("migration preflight requires deny-all network policy")
        verify_migration_db_pod(get("pod", a.migration_db_pod), a.migration_db_pod)
        sql = migration_check_sql(a.resume_exit1_142)
        cmdline = "export PGPASSWORD=\"$POSTGRES_PASSWORD\"; export PGOPTIONS='-c search_path="+manifest.SCHEMA+" -c default_transaction_read_only=on'; exec psql -X -At -v ON_ERROR_STOP=1 -h 127.0.0.1 -U qualification -d qualification -c \""+sql+"\""
        observed = call(["-n", a.namespace, "exec", a.migration_db_pod, "-c", "postgres", "--", "/bin/sh", "-c", cmdline]).strip()
        if observed != "1": raise RuntimeError("private database migrations 019, 020 and 021" + (", 022 and 023" if a.resume_exit1_142 else "") + " are required")
        print("PASS_PRIVATE_MIGRATIONS_019_020_021_022_023_READ_ONLY" if a.resume_exit1_142 else "PASS_PRIVATE_MIGRATIONS_019_020_021_READ_ONLY", flush=True)
    print("PASS_ADMIN_PRECHECK: isolated namespace, synthetic fixture/DSN consistency and PVC capacities; verify provenance, physical reserves, image IDs and CNI separately.", flush=True)
    if a.action == "preflight": return
    if a.action in ("create", "prepare-existing"):
        for obj in objects: call(["create", "-f", "-"], input=json.dumps(obj))
        print("Private pod created; restored DB is verified read-only, no job or marker created. Check seed and runner logs." if a.resume_existing_job else "Private pod created; it seeds the synthetic DB and validates the pin, but enqueues no job. Check runner logs for PASS_LONG_PREPARED_NO_JOB.", flush=True)
        return
    def verify_config_policy():
        configmap = get("configmap", "long-sirat-code")
        if configmap.get("immutable") is not True or configmap.get("data") != objects[0]["data"]: raise RuntimeError("qualification code differs")
        policy = get("networkpolicy", "long-sirat-only")
        actual_policy, expected_policy = policy.get("spec", {}), objects[1]["spec"]
        if actual_policy.get("podSelector", {}) != expected_policy["podSelector"] or actual_policy.get("ingress", []) != [] or actual_policy.get("egress", []) != expected_policy["egress"] or set(actual_policy.get("policyTypes", [])) != {"Ingress", "Egress"}:
            raise RuntimeError("qualification network policy differs")
    if a.action == "recreate":
        verify_config_policy()
        call(["create", "-f", "-"], input=json.dumps(objects[2]))
        print("Private pod recreated; persistent database and journal are retained, no job is enqueued. Review runner logs before resume.", flush=True)
        return
    if a.action == "run" and not a.confirmed_window: raise RuntimeError("--confirmed-window required for long processing")
    pod = get("pod", "long-sirat")
    actual = pod.get("spec", {})
    expected = objects[2]["spec"]
    if any(actual.get(k, False) for k in ("hostNetwork", "hostPID", "hostIPC", "shareProcessNamespace")) or actual.get("automountServiceAccountToken") is not False: raise RuntimeError("unsafe pod network or identity")
    def contains(actual_value, expected_value):
        if isinstance(expected_value, dict):
            if not isinstance(actual_value, dict): return False
            return all((k == "readOnly" and v is False and k not in actual_value) or (k in actual_value and contains(actual_value[k], v)) for k, v in expected_value.items())
        if isinstance(expected_value, list):
            return isinstance(actual_value, list) and len(actual_value) == len(expected_value) and all(contains(a, b) for a, b in zip(actual_value, expected_value))
        return actual_value == expected_value
    if not contains(actual.get("securityContext", {}), expected["securityContext"]): raise RuntimeError("pod security differs")
    volumes = {v["name"]: v for v in actual.get("volumes", [])}
    if set(volumes) != {v["name"] for v in expected["volumes"]} or not all(contains(volumes[v["name"]], v) for v in expected["volumes"]):
        raise RuntimeError("pod volume bindings differ")
    observed = {c["name"]: c for c in actual.get("containers", [])}
    if set(observed) != {c["name"] for c in expected["containers"]}: raise RuntimeError("unexpected pod containers")
    for wanted in expected["containers"]:
        found = observed[wanted["name"]]
        security = found.get("securityContext", {})
        if security.get("privileged", False) or security.get("capabilities", {}).get("add") or security.get("procMount", "Default") != "Default": raise RuntimeError("unsafe container security: " + wanted["name"])
        for field in ("image", "imagePullPolicy", "command", "env", "volumeMounts", "securityContext", "resources"):
            actual_field = found.get(field, [] if field == "env" and wanted.get(field) == [] else None)
            if not contains(actual_field, wanted.get(field)): raise RuntimeError("pod differs from qualified manifest: " + wanted["name"] + "/" + field)
    verify_config_policy()
    status = {s["name"]: s for s in pod.get("status", {}).get("containerStatuses", [])}
    for name in ("postgres", "issuer", "web", "worker", "dubbing-worker", "media", "runner"):
        if not status.get(name, {}).get("state", {}).get("running"):
            raise RuntimeError("qualification service not running: " + name)
    for name in ("seed", "migrate"):
        if status.get(name, {}).get("state", {}).get("terminated", {}).get("exitCode") != 0:
            raise RuntimeError("qualification initialization not completed: " + name)
    # crictl queries the local K3s node; run this script on the node hosting
    # the pod, and verify its actual placement as part of the preflight.
    image_statuses = {}
    web_ref, worker_ref = (exit1.WEB, exit1.WORKER) if a.resume_exit1_142 else (manifest.WEB, manifest.WORKER)
    expected_images = ((web_ref, "sha256:a72cfa3881835e63e29ba3555b2641ea5e141ab36add68398bab54d9c774275f"), (worker_ref, "sha256:e3aecaf09d2c4cd1693a123342e9d91c6bf79eb484dda8786a1c34bed5542291")) if a.resume_exit1_142 else ((web_ref, "sha256:c54c4e7960ce21d3c5206639f0d4bd05c390f94e711d3fd43b5a57099c32cf9c"), (worker_ref, "sha256:8fd9e246769d6490831a7eaa68a44a1530084762c2eb756805d17bd269ad73b9"))
    for reference, expected_config in expected_images:
        result = subprocess.run(["k3s", "crictl", "inspecti", reference], text=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        if result.returncode: raise RuntimeError("CRI image inspection failed: " + reference)
        try:
            image_status = json.loads(result.stdout)["status"]
            config_id = image_status["id"]
        except (ValueError, KeyError, TypeError):
            raise RuntimeError("invalid CRI image inspection: " + reference) from None
        if config_id != expected_config: raise RuntimeError("CRI image configuration mismatch: " + reference)
        image_statuses[reference] = (image_status, expected_config)
    def inspect_container(container_id):
        result = subprocess.run(["k3s", "crictl", "inspect", container_id], text=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        if result.returncode: raise RuntimeError("CRI container inspection failed")
        try: return json.loads(result.stdout)
        except ValueError: raise RuntimeError("invalid CRI container inspection") from None
    for name, reference in (("web", web_ref), ("migrate", web_ref), ("worker", worker_ref), ("dubbing-worker", worker_ref)):
        if name != "migrate" and not status.get(name, {}).get("state", {}).get("running"):
            raise RuntimeError("candidate container not running: " + name)
        image_status, expected_config = image_statuses[reference]
        verify_runtime_image(status.get(name, {}), reference, expected_config, image_status, inspect_container)
    call(["-n", a.namespace, "exec", "long-sirat", "-c", "runner", "--", "test", "-f", "/coord/ready"])
    if a.action == "verify-existing":
        print("PASS_PRIVATE_POD_VERIFIED: no job started", flush=True)
        return
    print("Starting coordinated private long test; preserve journal and broker state on any failure.", flush=True)
    launch = ["-n", a.namespace, "exec", "-i", "long-sirat", "-c", "runner", "--", "python3", "/code/launch.py", "--confirmed-window"]
    if a.resume: launch.append("--resume")
    if a.resume_recovered: launch.append("--resume-recovered")
    if a.resume_exit1_142: launch.append("--resume-exit1-142")
    elif a.resume_memory_78: launch.append("--resume-memory-78")
    elif a.resume_existing_job: launch.append("--resume-existing-job")
    call(launch, capture=False)

if __name__ == "__main__":
    try: main()
    except (ValueError, RuntimeError, OSError) as exc:
        print("Qualification stopped:", exc, file=sys.stderr)
        sys.exit(1)
