#!/usr/bin/env python3
"""Render only the isolated, inactive Sirat qualification pod."""
import argparse
import importlib.util
import json
import pathlib
import re

HERE = pathlib.Path(__file__).resolve().parent
spec = importlib.util.spec_from_file_location("derived_manifest", HERE.parent / "derived-pod" / "manifest.py")
base = importlib.util.module_from_spec(spec); spec.loader.exec_module(base)
MEDIA = "137c057111f14904aba9086d91713665.mp4"
SCHEMA = "test_0854aafda71fef1cbda41f5ae1221908"
WEB = "docker.io/library/tarjama-web@sha256:a5b08f000e3f6f18a583a82ef4a23dca43f3e7d9351462c19d85f360eaeee3b8"
WORKER = "docker.io/library/tarjama-worker@sha256:ff8be1cd728b47cd2d3467983450e443acf50674196b3938adff35669b0a8407"
TEST = "preview.local/atelier/dubbing-qualifier@sha256:9e5f9068efe6ea73e71e00b32467a9e8300affccb9e731a92c12c1058d8ff98d"
POSTGRES = "docker.io/library/postgres:17-alpine@sha256:18cfe3ef5e6815560c98237d6216d1e5119702fb0f3894c8785dd58b8bbe5d73"
APP_BINARY_SHA = "d881931921473ba3a005a127ac5b05509940413afc29ff00f76aa525fbbabdf5"
SQL_SHA = "a98693f6f359ce28bac433f3d53cb11b10d5c3eebc0e11dd1873d66e5fbdfb52"
IDENTITY_SHA = "68964e263e2e09f31f550bde1fab56fd23b52c8c0dfa05b04b5522ba86edb5f0"

def render(namespace, resume_existing=False, resume_exit1=False):
    if resume_exit1 and (namespace != "tts-long-71a00d81" or not resume_existing): raise ValueError("exit1 requires the fixed restored namespace")
    if not re.fullmatch(r"tts-long-[a-z0-9]{8,20}", namespace): raise ValueError("fresh tts-long- namespace required")
    scripts = {name: (HERE / name).read_text() for name in ("boot.py", "launch.py", "seed.sh", "resume_seed.sh", "resume_exit1_seed.sh", "resume_checkpoint_check.py")}
    scripts["issuer.py"] = (HERE.parent / "derived-pod" / "issuer.py").read_text()
    for name in ("run_scenario.py", "stream_check.py", "sample_resources.py"):
        scripts[name] = (HERE.parents[2] / "dubbing" / "long-qualification" / name).read_text()
    guard = '''import pathlib,urllib.parse
u=urllib.parse.urlsplit(pathlib.Path('/app-secrets/database-url').read_text().strip())
assert u.scheme in ('postgres','postgresql') and u.hostname=='127.0.0.1' and u.username=='qualification' and u.path=='/qualification' and urllib.parse.parse_qs(u.query).get('search_path')==[''' + repr(SCHEMA) + ''']
'''
    scripts["dsn_guard.py"] = guard
    config = {"apiVersion": "v1", "kind": "ConfigMap", "metadata": {"name": "long-sirat-code", "namespace": namespace}, "immutable": True, "data": scripts}
    policy = {"apiVersion": "networking.k8s.io/v1", "kind": "NetworkPolicy", "metadata": {"name": "long-sirat-only", "namespace": namespace}, "spec": {"podSelector": {}, "policyTypes": ["Ingress", "Egress"], "ingress": [], "egress": [{"to": [{"ipBlock": {"cidr": "10.42.0.1/32"}}], "ports": [{"protocol": "TCP", "port": 40007}]}]}}
    vols = [{"name": "code", "configMap": {"name": "long-sirat-code"}}, base.secret("oidc", "long-oidc"), base.secret("app", "long-app"), base.secret("mtls", "long-mtls"), base.secret("fixture", "long-fixture"), base.secret("pin", "long-pin-receipt"), base.secret("media-token", "long-media-token"), {"name": "source", "persistentVolumeClaim": {"claimName": "long-source", "readOnly": True}}, *[{"name": n, "persistentVolumeClaim": {"claimName": "long-"+n, **({"readOnly": True} if n == "delivery" else {})}} for n in ("delivery", "journal", "storage", "scratch", "db")], {"name": "coord", "emptyDir": {"sizeLimit": "4Mi"}}, {"name": "pgsocket", "emptyDir": {"sizeLimit": "16Mi"}}, {"name": "tmp", "emptyDir": {"sizeLimit": "128Mi"}}]
    source_file = {"name": "source", "mountPath": "/shared/storage/"+MEDIA, "subPath": MEDIA, "readOnly": True}
    def c(name, image, command, env, mounts, cpu, memory):
        return {"name": name, "image": image, "imagePullPolicy": "Never", "securityContext": base.SEC, "command": command, "env": env, "volumeMounts": mounts, "resources": base.resources(cpu, memory)}
    m, e = base.mount, base.env
    code = m("code", "/code", True); app = m("app", "/app-secrets", True); coord = m("coord", "/coord"); tmp = m("tmp", "/tmp")
    pg = c("postgres", POSTGRES, ["docker-entrypoint.sh", "postgres", "-c", "listen_addresses=127.0.0.1"], [e("POSTGRES_USER", "qualification"), e("POSTGRES_DB", "qualification"), {"name":"POSTGRES_PASSWORD","valueFrom":{"secretKeyRef":{"name":"long-app","key":"postgres-password"}}}, e("PGDATA", "/pg/data")], [m("db", "/pg"), m("pgsocket", "/var/run/postgresql"), tmp], "1", "512Mi")
    issuer = c("issuer", TEST, ["python3", "/code/issuer.py"], [], [code, m("oidc", "/oidc", True)], "250m", "128Mi")
    seed = c("seed", POSTGRES, ["/bin/sh", "/code/seed.sh"], [{"name":"PGPASSWORD","valueFrom":{"secretKeyRef":{"name":"long-app","key":"postgres-password"}}}], [coord, code, m("db", "/pg"), m("fixture", "/fixture", True), tmp], "500m", "256Mi")
    wait_schema = "i=0; until [ -f /coord/schema ]; do i=$((i+1)); [ $i -lt 180 ] || exit 1; sleep 1; done; "
    migrate = c("migrate", WEB, ["/bin/sh", "-c", "set -eu; echo '"+APP_BINARY_SHA+"  /usr/local/bin/tarjama' | sha256sum -c -; "+wait_schema+"python3 /code/dsn_guard.py; /usr/local/bin/tarjama migrate; touch /coord/migrated"], [e("DATABASE_URL_FILE", "/app-secrets/database-url")], [coord, code, app, tmp], "1", "512Mi")
    if resume_existing:
        vols.append(base.secret("resume-session", "long-resume-session"))
        vols.append(base.secret("job-pin", "long-job-pin-receipt"))
        seed["command"] = ["/bin/sh", "/code/resume_seed.sh"]
        seed["volumeMounts"].append(m("pin", "/pin-receipt", True))
        seed["volumeMounts"].append(m("resume-session", "/resume-session", True))
        seed["volumeMounts"].append(m("job-pin", "/job-pin-receipt", True))
        # pg_read_file runs inside PostgreSQL, not the seed container.
        pg["volumeMounts"].extend([m("fixture", "/fixture", True), m("pin", "/pin-receipt", True), m("job-pin", "/job-pin-receipt", True), m("resume-session", "/resume-session", True)])
        migrate["command"] = ["/bin/sh", "-c", "set -eu; echo '"+APP_BINARY_SHA+"  /usr/local/bin/tarjama' | sha256sum -c -; "+wait_schema+"python3 /code/dsn_guard.py; touch /coord/migrated"]
    if resume_exit1:
        for v in vols:
            if v["name"] == "resume-session": v["secret"]["secretName"] = "long-exit1-session"
            if v["name"] == "job-pin": v["secret"]["secretName"] = "long-exit1-job-pin-receipt"
        seed["env"].append(e("TARJAMA_QUALIFICATION_EXIT1", "1"))
        seed["command"] = ["/bin/sh", "/code/resume_exit1_seed.sh"]
    # Even a retained DB can contain queued work. A recreated pod must remain
    # idle until the operator explicitly opens the coordinated window.
    wait_ready = "until [ -f /coord/workers-enabled ]; do sleep 1; done; "
    web_values = {"APP_MODE":"production", "LISTEN_ADDR":"127.0.0.1:18100", "PUBLIC_ORIGIN":"https://tarjama.test", "OIDC_ISSUER":"https://127.0.0.1:18443", "OIDC_CLIENT_ID":"qualification", "OIDC_CLIENT_SECRET_FILE":"/app-secrets/oidc-client-secret", "DATABASE_URL_FILE":"/app-secrets/database-url", "ENCRYPTION_KEY_FILE":"/app-secrets/encryption-key", "STORAGE_DIR":"/shared/storage", "TARJAMA_DUBBING_RELEASE_ENABLED":"1", "TARJAMA_DUBBING_VIDEO_DELIVERY_ROOT":"/delivery", "SSL_CERT_FILE":"/oidc/tls.crt"}
    web_script = "echo '"+APP_BINARY_SHA+"  /usr/local/bin/tarjama' | sha256sum -c - || exit 1; i=0; while [ $i -lt 180 ]; do /usr/local/bin/tarjama api; i=$((i+1)); sleep 2; done; exit 1"
    common_storage = [m("storage", "/shared/storage"), source_file]
    web = c("web", WEB, ["/bin/sh", "-c", web_script], [e(k,v) for k,v in web_values.items()], [app, m("oidc", "/oidc", True), m("delivery", "/delivery", True), *common_storage, tmp], "1", "512Mi")
    worker_values = {"APP_MODE":"test", "PUBLIC_ORIGIN":"http://127.0.0.1:8090", "DATABASE_URL_FILE":"/app-secrets/database-url", "ENCRYPTION_KEY_FILE":"/app-secrets/encryption-key", "STORAGE_DIR":"/shared/storage", "MEDIA_URL":"http://127.0.0.1:18103", "MEDIA_TOKEN_FILE":"/media-secret/token"}
    ordinary = c("worker", WORKER, ["/bin/sh", "-c", wait_ready+"echo '"+APP_BINARY_SHA+"  /usr/local/bin/tarjama' | sha256sum -c - || exit 1; exec /usr/local/bin/tarjama worker"], [e(k,v) for k,v in worker_values.items()], [coord, app, m("media-token", "/media-secret", True), *common_storage, tmp], "1", "512Mi")
    dub_values = {"APP_MODE":"test", "PUBLIC_ORIGIN":"http://127.0.0.1:8090", "DATABASE_URL_FILE":"/app-secrets/database-url", "ENCRYPTION_KEY_FILE":"/app-secrets/encryption-key", "STORAGE_DIR":"/shared/storage", "TARJAMA_DUBBING_WORKER_EXPLICIT":"1", "TARJAMA_DUBBING_SAFE_PIN_RETIREMENT":"1", "TARJAMA_DUBBING_CANCEL_BY_KEY":"1", "TARJAMA_DUBBING_BROKER_URL":"https://10.42.0.1:40007", "TARJAMA_DUBBING_TOKEN_FILE":"/run/vps-tts-test-client/token", "TARJAMA_DUBBING_CA_FILE":"/run/vps-tts-test-client/server.crt", "TARJAMA_DUBBING_CERT_FILE":"/run/vps-tts-test-client/client.crt", "TARJAMA_DUBBING_KEY_FILE":"/run/vps-tts-test-client/client.key", "TARJAMA_DUBBING_VIDEO_DELIVERY_ROOT":"/delivery", "TARJAMA_DUBBING_AUDIO_DELIVERY_ROOT":"/delivery"}
    dub_values["TARJAMA_DUBBING_QWEN_PROFILE"] = "tarjama-tts-qwen-4cpu-v1"
    for k in ("CHECKPOINT", "SOURCE", "COMPOSE", "VAD", "RENDER"): dub_values["TARJAMA_DUBBING_"+k+"_ROOT"]="/journal/"+("checkpoints" if k=="CHECKPOINT" else k.lower())
    dubbing = c("dubbing-worker", WORKER, ["/bin/sh", "-c", wait_ready+"echo '"+APP_BINARY_SHA+"  /usr/local/bin/tarjama' | sha256sum -c - || exit 1; exec /usr/local/bin/tarjama dubbing-worker"], [e(k,v) for k,v in dub_values.items()], [coord, app, m("mtls", "/run/vps-tts-test-client", True), m("delivery", "/delivery", True), m("journal", "/journal"), *common_storage, tmp], "2", "1Gi")
    media_script = "echo 'ee58819e2b2eff175d43fdae07d63704e9e38e71df1e864a84e9e21b6b50a1dc  /worker/tarjama' | sha256sum -c - || exit 1; exec /worker/tarjama media"
    media = c("media", TEST, ["/bin/sh", "-c", media_script], [e("APP_MODE", "test"), e("LISTEN_ADDR", "127.0.0.1:18103"), e("MEDIA_TOKEN_FILE", "/media-secret/token"), e("TMPDIR", "/scratch"), e("SUBTITLE_LAYOUT_SCRIPT", "/layout/main.py")], [m("media-token", "/media-secret", True), m("scratch", "/scratch"), tmp], "2", "1Gi")
    runner = c("runner", TEST, ["python3", "/code/boot.py"], [], [code, coord, app, m("oidc", "/oidc", True), m("mtls", "/run/vps-tts-test-client", True), m("media-token", "/media-secret", True), m("pin", "/pin-receipt", True), m("fixture", "/fixture", True), m("source", "/source", True), m("delivery", "/delivery", True), m("journal", "/journal"), m("scratch", "/scratch"), *common_storage, tmp], "1", "512Mi")
    if resume_existing: runner["volumeMounts"].extend([m("resume-session", "/resume-session", True), m("job-pin", "/job-pin-receipt", True)])
    if resume_exit1:
        web_image = "docker.io/library/tarjama-web@sha256:7bb69c39c7a79e97d6e5fd4b761ec9742d93c555d96eb266e9ab75523a38f31f"
        worker_image = "docker.io/library/tarjama-worker@sha256:5618030288cefd70b3483e18e62f91acde8df6a2e70c528706958f65ff3bf0b5"
        binary_sha = "4a77d98e557aa62f99a6e820af60e17b2827aaa4517b4091079f8a1ae3be133e"
        for container in (web, migrate, ordinary, dubbing):
            container["image"] = web_image if container["name"] in ("web", "migrate") else worker_image
            container["command"] = [arg.replace(APP_BINARY_SHA, binary_sha) for arg in container["command"]]
        runner["env"].append(e("TARJAMA_QUALIFICATION_EXIT1", "1"))
    pod = {"apiVersion":"v1", "kind":"Pod", "metadata":{"name":"long-sirat", "namespace":namespace}, "spec":{"automountServiceAccountToken":False, "restartPolicy":"Never", "activeDeadlineSeconds":72000, "securityContext":{"runAsNonRoot":True,"runAsUser":10001,"runAsGroup":10001,"fsGroup":10001,"seccompProfile":{"type":"RuntimeDefault"}}, "volumes":vols, "containers":[pg, issuer, seed, migrate, web, ordinary, dubbing, media, runner]}}
    return {"apiVersion":"v1", "kind":"List", "items":[config, policy, pod]}

def main():
    parser = argparse.ArgumentParser(description=__doc__); parser.add_argument("--namespace", required=True); args=parser.parse_args()
    try: print(json.dumps(render(args.namespace), indent=2))
    except ValueError as exc: parser.error(str(exc))

if __name__ == "__main__": main()
