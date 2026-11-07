#!/usr/bin/env python3
"""Render a private, deny-all PostgreSQL-only inspection pod; never start it."""
import argparse
import json
import manifest


def render(namespace):
    full = manifest.render(namespace, resume_existing=True)["items"][2]["spec"]
    postgres = next(c for c in full["containers"] if c["name"] == "postgres")
    volumes = [v for v in full["volumes"] if v["name"] in ("db", "pgsocket", "tmp")]
    postgres["volumeMounts"] = [m for m in postgres["volumeMounts"] if m["name"] in ("db", "pgsocket", "tmp")]
    policy = {"apiVersion":"networking.k8s.io/v1", "kind":"NetworkPolicy", "metadata":{"name":"long-db-preflight-only", "namespace":namespace}, "spec":{"podSelector":{}, "policyTypes":["Ingress","Egress"], "ingress":[], "egress":[]}}
    pod = {"apiVersion":"v1", "kind":"Pod", "metadata":{"name":"long-db-preflight", "namespace":namespace}, "spec":{"automountServiceAccountToken":False, "restartPolicy":"Never", "securityContext":full["securityContext"], "volumes":volumes, "containers":[postgres]}}
    return {"apiVersion":"v1", "kind":"List", "items":[policy, pod]}


def main():
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--namespace",required=True)
    args=parser.parse_args()
    print(json.dumps(render(args.namespace),indent=2))


if __name__ == "__main__":
    main()
