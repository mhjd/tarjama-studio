#!/usr/bin/env python3
"""Render the fixed private 142-checkpoint recovery pod; never execute it."""
import argparse
import json
import manifest
from pathlib import Path

NAMESPACE = "tts-long-71a00d81"
WEB = "docker.io/library/tarjama-web@sha256:7bb69c39c7a79e97d6e5fd4b761ec9742d93c555d96eb266e9ab75523a38f31f"
WORKER = "docker.io/library/tarjama-worker@sha256:5618030288cefd70b3483e18e62f91acde8df6a2e70c528706958f65ff3bf0b5"
BINARY_SHA = "4a77d98e557aa62f99a6e820af60e17b2827aaa4517b4091079f8a1ae3be133e"
JOB = "955d0ec1fa2ba59703cd6d166046e6af"

def render(namespace):
    if namespace != NAMESPACE: raise ValueError("exit1 recovery requires the designated private namespace")
    full = manifest.render(namespace, resume_existing=True)["items"][2]["spec"]
    pg = next(c for c in full["containers"] if c["name"] == "postgres")
    pg["volumeMounts"] = [m for m in pg["volumeMounts"] if m["name"] in ("db","pgsocket","tmp")]
    volumes = [v for v in full["volumes"] if v["name"] in ("db","pgsocket","tmp","journal","app","mtls")]
    volumes.append({"name":"exit1","secret":{"secretName":"long-exit1-recovery"}})
    pg["volumeMounts"].append({"name":"exit1","mountPath":"/exit1","readOnly":True})
    volumes.append({"name":"exit1-code","configMap":{"name":"long-exit1-code"}})
    env = {"QUALIFICATION_NAMESPACE":NAMESPACE, "APP_MODE":"test", "PUBLIC_ORIGIN":"http://127.0.0.1:8090", "ENCRYPTION_KEY_FILE":"/app-secrets/encryption-key", "TARJAMA_DUBBING_WORKER_EXPLICIT":"1", "DATABASE_URL_FILE":"/app-secrets/database-url", "TARJAMA_DUBBING_BROKER_URL":"https://10.42.0.1:40007", "TARJAMA_DUBBING_TOKEN_FILE":"/mtls/token", "TARJAMA_DUBBING_CA_FILE":"/mtls/server.crt", "TARJAMA_DUBBING_CERT_FILE":"/mtls/client.crt", "TARJAMA_DUBBING_KEY_FILE":"/mtls/client.key", "TARJAMA_DUBBING_CHECKPOINT_ROOT":"/journal/checkpoints", "TARJAMA_DUBBING_SOURCE_ROOT":"/journal", "TARJAMA_DUBBING_COMPOSE_ROOT":"/journal", "TARJAMA_DUBBING_VAD_ROOT":"/journal", "TARJAMA_DUBBING_RENDER_ROOT":"/journal", "TARJAMA_DUBBING_VIDEO_DELIVERY_ROOT":"/journal", "TARJAMA_DUBBING_AUDIO_DELIVERY_ROOT":"/journal"}
    recovery = {"name":"recovery", "image":WORKER, "imagePullPolicy":"Never", "securityContext":manifest.base.SEC, "command":["/bin/sh","-c","set -eu; echo '"+BINARY_SHA+"  /usr/local/bin/tarjama' | sha256sum -c -; exec sleep 7200"], "env":[{"name":k,"value":v} for k,v in env.items()], "volumeMounts":[{"name":"journal","mountPath":"/journal","readOnly":True},{"name":"app","mountPath":"/app-secrets","readOnly":True},{"name":"mtls","mountPath":"/mtls","readOnly":True},{"name":"exit1","mountPath":"/exit1","readOnly":True},{"name":"exit1-code","mountPath":"/exit1-code","readOnly":True},{"name":"tmp","mountPath":"/tmp"}], "resources":manifest.base.resources("1","512Mi")}
    policy={"apiVersion":"networking.k8s.io/v1","kind":"NetworkPolicy","metadata":{"name":"long-exit1-only","namespace":namespace},"spec":{"podSelector":{},"policyTypes":["Ingress","Egress"],"ingress":[],"egress":[{"to":[{"ipBlock":{"cidr":"10.42.0.1/32"}}],"ports":[{"protocol":"TCP","port":40007}]}]}}
    pod={"apiVersion":"v1","kind":"Pod","metadata":{"name":"long-exit1-recovery","namespace":namespace},"spec":{"automountServiceAccountToken":False,"restartPolicy":"Never","securityContext":full["securityContext"],"volumes":volumes,"containers":[pg,recovery]}}
    code={"apiVersion":"v1","kind":"ConfigMap","metadata":{"name":"long-exit1-code","namespace":namespace},"immutable":True,"data":{"exit1_command.py":Path(__file__).with_name("exit1_command.py").read_text()}}
    return {"apiVersion":"v1","kind":"List","items":[code,policy,pod]}

def main():
    parser=argparse.ArgumentParser(description=__doc__);parser.add_argument("--namespace",required=True);args=parser.parse_args()
    print(json.dumps(render(args.namespace),indent=2))

if __name__ == "__main__": main()
