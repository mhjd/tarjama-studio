#!/usr/bin/env python3
"""Render the isolated qualification pod and its deny-by-default network policy.

This command prints JSON only. It never contacts a cluster or creates secrets.
"""
import argparse
import json
import pathlib
import re

HERE = pathlib.Path(__file__).resolve().parent
WEB = "docker.io/library/tarjama-web:dubbing-candidate-aec6a29"
TEST = "docker.io/library/tarjama-dubbing-tests:derived-api-worker-dc597d2"
SEC = {"runAsNonRoot": True, "runAsUser": 10001, "runAsGroup": 10001, "allowPrivilegeEscalation": False, "readOnlyRootFilesystem": True, "capabilities": {"drop": ["ALL"]}, "seccompProfile": {"type": "RuntimeDefault"}}

def env(name, value): return {"name": name, "value": value}
def mount(name, path, ro=False): return {"name": name, "mountPath": path, "readOnly": ro}
def resources(cpu, memory): return {"requests": {"cpu": "100m", "memory": "128Mi"}, "limits": {"cpu": cpu, "memory": memory}}
def secret(name, path): return {"name": name, "secret": {"secretName": path, "defaultMode": 0o440}}

def render(namespace, schema, postgres):
    if not re.fullmatch(r"tts-derived-[a-z0-9]{8,20}", namespace): raise ValueError("namespace must be a fresh tts-derived-<8..20 lowercase alphanumeric> namespace")
    if not re.fullmatch(r"test_[0-9a-f]{32}", schema): raise ValueError("invalid isolated schema")
    if not re.fullmatch(r"[a-z0-9][a-z0-9./:_-]*@sha256:[0-9a-f]{64}", postgres): raise ValueError("PostgreSQL image must be an immutable digest")
    config = {"apiVersion": "v1", "kind": "ConfigMap", "metadata": {"name": "derived-pod-code", "namespace": namespace}, "data": {name: (HERE / name).read_text() for name in ("issuer.py", "runner.py")}}
    policy = {"apiVersion": "networking.k8s.io/v1", "kind": "NetworkPolicy", "metadata": {"name": "qualification-only", "namespace": namespace}, "spec": {"podSelector": {}, "policyTypes": ["Ingress", "Egress"], "ingress": [], "egress": [{"to": [{"ipBlock": {"cidr": "10.42.0.1/32"}}], "ports": [{"protocol": "TCP", "port": 40007}]}]}}
    vols = [{"name": "code", "configMap": {"name": "derived-pod-code"}}, secret("oidc", "derived-oidc"), secret("app", "derived-app"), secret("mtls", "derived-mtls"), secret("fixture", "derived-fixture"), {"name": "delivery", "persistentVolumeClaim": {"claimName": "derived-delivery", "readOnly": True}}, {"name": "journal", "persistentVolumeClaim": {"claimName": "derived-journal"}}, {"name": "storage", "persistentVolumeClaim": {"claimName": "derived-storage"}}, {"name": "pgdata", "emptyDir": {"sizeLimit": "1Gi"}}, {"name": "pgsocket", "emptyDir": {"sizeLimit": "16Mi"}}, {"name": "tmp", "emptyDir": {"sizeLimit": "256Mi"}}]
    common = {"securityContext": SEC, "imagePullPolicy": "Never"}
    def container(name, image, command, envs, mounts, cpu, mem): return dict(common, name=name, image=image, command=command, env=envs, volumeMounts=mounts, resources=resources(cpu, mem))
    issuer = container("issuer", TEST, ["python3", "/code/issuer.py"], [], [mount("code", "/code", True), mount("oidc", "/oidc", True)], "250m", "128Mi")
    pg = container("postgres", postgres, ["docker-entrypoint.sh", "postgres", "-c", "listen_addresses=127.0.0.1"], [env("POSTGRES_USER", "qualification"), env("POSTGRES_DB", "qualification"), {"name": "POSTGRES_PASSWORD", "valueFrom": {"secretKeyRef": {"name": "derived-app", "key": "postgres-password"}}}, env("PGDATA", "/pg/data")], [mount("pgdata", "/pg"), mount("pgsocket", "/var/run/postgresql"), mount("tmp", "/tmp")], "1", "512Mi")
    webenv = [env(k, v) for k, v in {"APP_MODE": "production", "LISTEN_ADDR": "127.0.0.1:18100", "PUBLIC_ORIGIN": "https://tarjama.test", "OIDC_ISSUER": "https://127.0.0.1:18443", "OIDC_CLIENT_ID": "qualification", "OIDC_CLIENT_SECRET_FILE": "/app-secrets/oidc-client-secret", "DATABASE_URL_FILE": "/app-secrets/database-url", "ENCRYPTION_KEY_FILE": "/app-secrets/encryption-key", "STORAGE_DIR": "/shared/storage", "TARJAMA_DUBBING_RELEASE_ENABLED": "1", "TARJAMA_DUBBING_VIDEO_DELIVERY_ROOT": "/delivery", "SSL_CERT_FILE": "/oidc/tls.crt"}.items()]
    # Local services need time to start; never connect this pod to production.
    web = container("web", WEB, ["/bin/sh", "-c", "echo 'ee58819e2b2eff175d43fdae07d63704e9e38e71df1e864a84e9e21b6b50a1dc  /usr/local/bin/tarjama' | sha256sum -c - || exit 1; i=0; while [ $i -lt 90 ]; do /usr/local/bin/tarjama api; i=$((i+1)); sleep 2; done; exit 1"], webenv, [mount("app", "/app-secrets", True), mount("oidc", "/oidc", True), mount("delivery", "/delivery", True), mount("storage", "/shared/storage"), mount("tmp", "/tmp")], "1", "512Mi")
    vals = {"TARJAMA_INTEGRATED_EXTERNAL_API": "http://127.0.0.1:18100", "TARJAMA_INTEGRATED_FIXED_SCHEMA": schema, "TARJAMA_INTEGRATED_SHARED_STORAGE": "/shared/storage", "TARJAMA_INTEGRATED_LIVE": "1", "TARJAMA_INTEGRATED_REAL_COMMAND": "1", "TARJAMA_INTEGRATED_WORKER_BIN": "/worker/tarjama", "TARJAMA_INTEGRATED_CANCEL": "1", "TARJAMA_INTEGRATED_JOURNAL": "/journal", "TARJAMA_INTEGRATED_FIXTURE": "/fixture/source.mp4", "TARJAMA_DUBBING_WORKER_EXPLICIT": "1", "TARJAMA_DUBBING_SAFE_PIN_RETIREMENT": "1", "TARJAMA_DUBBING_BROKER_URL": "https://10.42.0.1:40007", "TARJAMA_DUBBING_TOKEN_FILE": "/run/vps-tts-test-client/token", "TARJAMA_DUBBING_CA_FILE": "/run/vps-tts-test-client/server.crt", "TARJAMA_DUBBING_CERT_FILE": "/run/vps-tts-test-client/client.crt", "TARJAMA_DUBBING_KEY_FILE": "/run/vps-tts-test-client/client.key", "TARJAMA_DUBBING_VIDEO_DELIVERY_ROOT": "/delivery", "TARJAMA_DUBBING_AUDIO_DELIVERY_ROOT": "/delivery", "SUBTITLE_LAYOUT_SCRIPT": "/layout/main.py"}
    for key in ("CHECKPOINT", "SOURCE", "COMPOSE", "VAD", "RENDER"): vals["TARJAMA_DUBBING_" + key + "_ROOT"] = "/journal/" + ("checkpoints" if key == "CHECKPOINT" else key.lower())
    testenv = [env(k, v) for k, v in vals.items()] + [{"name": "TEST_DATABASE_URL", "valueFrom": {"secretKeyRef": {"name": "derived-app", "key": "test-database-url"}}}]
    runner = container("runner", TEST, ["python3", "/code/runner.py"], testenv, [mount("code", "/code", True), mount("oidc", "/oidc", True), mount("app", "/app-secrets", True), mount("mtls", "/run/vps-tts-test-client", True), mount("fixture", "/fixture", True), mount("delivery", "/delivery", True), mount("storage", "/shared/storage"), mount("journal", "/journal"), mount("tmp", "/tmp")], "2", "1Gi")
    pod = {"apiVersion": "v1", "kind": "Pod", "metadata": {"name": "derived-api-worker", "namespace": namespace, "labels": {"app": "derived-qualification"}}, "spec": {"automountServiceAccountToken": False, "restartPolicy": "Never", "activeDeadlineSeconds": 2100, "securityContext": {"runAsNonRoot": True, "runAsUser": 10001, "runAsGroup": 10001, "fsGroup": 10001, "seccompProfile": {"type": "RuntimeDefault"}}, "volumes": vols, "containers": [issuer, pg, web, runner]}}
    return {"apiVersion": "v1", "kind": "List", "items": [config, policy, pod]}

def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--namespace", required=True)
    p.add_argument("--schema", required=True)
    p.add_argument("--postgres-image", required=True)
    a = p.parse_args()
    try: print(json.dumps(render(a.namespace, a.schema, a.postgres_image), indent=2))
    except ValueError as exc: p.error(str(exc))

if __name__ == "__main__": main()
