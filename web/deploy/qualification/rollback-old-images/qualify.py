#!/usr/bin/env python3
"""Old web/worker against a migrated synthetic DB copy; no external network."""
import argparse
import pathlib
import subprocess
import sys
import time
import uuid

ROOT = pathlib.Path(__file__).resolve().parent
IMAGES = {
    "web": "preview.local/atelier/web@sha256:6c10eaae8915fb4eb56c5f892aa3d39331d304b2374c5236b9c8d5bb520acb0e",
    "worker": "preview.local/atelier/web@sha256:04ebb99ade53f09d3c11ad190707fb4bb2a1ac49d8133bc2235516d72ba5d88a",
    "candidate": "sha256:aa72ecbf6f82f889fae06b9216c5d340fc16a6ea2565ea5769d9b7964de991d4",
    "test": "sha256:9e5f9068efe6ea73e71e00b32467a9e8300affccb9e731a92c12c1058d8ff98d",
    "postgres": "sha256:18cfe3ef5e6815560c98237d6216d1e5119702fb0f3894c8785dd58b8bbe5d73",
}
BINARIES = {"web": "64b9a64f8db04fa44639dfabfe89bb05f3c256350167ea844caa2a7e367c51d4", "worker": "202141bb96cbc09d0c111fe76fc90a751800d908be0f3f46b1d5f27a876ee718", "candidate": "ee58819e2b2eff175d43fdae07d63704e9e38e71df1e864a84e9e21b6b50a1dc"}

def command(args, *, timeout=60, check=True):
    p = subprocess.run(args, text=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=timeout)
    if check and p.returncode:
        raise RuntimeError("operation failed: " + args[0] + " " + args[1] + "\n" + p.stderr[-2000:])
    return p

def docker(*args, timeout=60, check=True): return command(["docker", *args], timeout=timeout, check=check)

def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--execute", action="store_true", help="launch short-lived isolated containers")
    p.add_argument("--keep-on-failure", action="store_true", help="retain stopped containers for admin inspection")
    args = p.parse_args()
    for name, image in IMAGES.items():
        docker("image", "inspect", image, "--format", "{{.Id}}")
    for name, digest in BINARIES.items():
        result = docker("run", "--rm", "--pull=never", "--network", "none", "--memory=128m", "--cpus=1", "--pids-limit=64", "--entrypoint", "sha256sum", IMAGES[name], "/usr/local/bin/tarjama")
        if result.stdout.split()[0] != digest: raise RuntimeError("wrong binary: " + name)
    print("Image and binary preflight PASS; no production access.", flush=True)
    if not args.execute: return
    prefix = "tarjama-rollback-" + uuid.uuid4().hex[:12]
    names = []
    failed = True
    def start(suffix, image, extra, cmd):
        name = prefix + "-" + suffix
        names.append(name)
        docker("run", "-d", "--name", name, "--pull=never", "--read-only", "--cap-drop=ALL", "--security-opt=no-new-privileges", "--pids-limit=128", "--memory=512m", "--cpus=1", *extra, image, *cmd)
        return name
    try:
        db = start("db", IMAGES["postgres"], ["--network=none", "--user=10001:10001", "--tmpfs=/pg:rw,uid=10001,gid=10001,size=256m", "--tmpfs=/tmp:rw,uid=10001,gid=10001,size=16m", "--tmpfs=/var/run/postgresql:rw,uid=10001,gid=10001,size=16m", "-e", "POSTGRES_USER=qualification", "-e", "POSTGRES_DB=seed", "-e", "POSTGRES_PASSWORD=synthetic-only", "-e", "PGDATA=/pg/data"], ["postgres", "-c", "listen_addresses=127.0.0.1"])
        for _ in range(45):
            if docker("exec", db, "pg_isready", "-h", "/var/run/postgresql", "-U", "qualification", "-d", "seed", check=False).returncode == 0: break
            time.sleep(1)
        else: raise RuntimeError("synthetic PostgreSQL did not start")
        net = "container:" + db
        base = "postgres://qualification:synthetic-only@127.0.0.1:5432/"
        # No SQL from any external source is read; migrate an empty synthetic DB.
        docker("run", "--rm", "--pull=never", "--network", net, "--read-only", "--cap-drop=ALL", "--memory=512m", "--cpus=1", "--pids-limit=128", "-e", "DATABASE_URL=" + base + "seed?sslmode=disable", IMAGES["candidate"], "migrate", timeout=90)
        # A synthetic pre-existing project must survive cloning and be read by
        # the old API, not merely created after the old images start.
        sql = "INSERT INTO users(id,issuer,subject) VALUES ('aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa','http://127.0.0.1:18101','alice'); INSERT INTO projects(id,owner_id,document) VALUES ('bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb','aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa','{\"id\":\"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\",\"title\":\"Projet existant synthetique\",\"stage\":\"ready\",\"version\":1,\"generation\":1,\"segments\":[{\"id\":\"segment1\",\"start_ms\":0,\"end_ms\":1000,\"arabic\":\"source\",\"french\":\"texte conserve\",\"version\":1}]}'::jsonb)"
        docker("exec", db, "psql", "-v", "ON_ERROR_STOP=1", "-h", "/var/run/postgresql", "-U", "qualification", "-d", "seed", "-c", sql)
        docker("exec", db, "createdb", "-h", "/var/run/postgresql", "-U", "qualification", "-T", "seed", "rollbackcopy")
        q = docker("exec", db, "psql", "-h", "/var/run/postgresql", "-U", "qualification", "-d", "rollbackcopy", "-tAc", "SELECT count(*) FROM schema_migrations WHERE name='017_dubbing_audio_handoffs.sql'")
        if q.stdout.strip() != "1": raise RuntimeError("candidate migration absent on synthetic copy")
        fixture = (ROOT / "oidc-fixture.cjs").read_text()
        driver = (ROOT / "driver.cjs").read_text()
        start("fixture", IMAGES["test"], ["--network=" + net, "--entrypoint=node", "--tmpfs=/tmp:rw,size=16m"], ["-e", fixture])
        probe = "(async()=>{for(let i=0;i<100;i++){try{if((await fetch('http://127.0.0.1:18101/.well-known/openid-configuration')).ok)return}catch{}await new Promise(r=>setTimeout(r,100))}process.exit(1)})()"
        docker("run", "--rm", "--pull=never", "--network", net, "--read-only", "--cap-drop=ALL", "--memory=128m", "--cpus=1", "--pids-limit=64", "--entrypoint=node", IMAGES["test"], "-e", probe, timeout=20)
        env = ["-e", "APP_MODE=test", "-e", "PUBLIC_ORIGIN=http://127.0.0.1:18100", "-e", "DATABASE_URL=" + base + "rollbackcopy?sslmode=disable", "-e", "ENCRYPTION_KEY=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=", "-e", "STORAGE_DIR=/storage", "-e", "MEDIA_URL=http://127.0.0.1:18101", "-e", "MEDIA_TOKEN=synthetic-only"]
        # The app reserves 1 GiB plus 2 GiB headroom via statfs; the tmpfs
        # limit does not preallocate 4 GiB, and the container remains capped.
        mounts = ["--network=" + net, "--tmpfs=/tmp:rw,uid=10001,gid=10001,size=16m", "--tmpfs=/storage:rw,uid=10001,gid=10001,size=4g"]
        start("web", IMAGES["web"], [*mounts, *env, "-e", "LISTEN_ADDR=127.0.0.1:18100", "-e", "OIDC_ISSUER=http://127.0.0.1:18101", "-e", "OIDC_CLIENT_ID=tarjama", "-e", "OIDC_CLIENT_SECRET=synthetic-only", "-e", "OIDC_PROVIDER=keycloak"], ["api"])
        start("worker", IMAGES["worker"], [*mounts, *env], ["worker"])
        result = docker("run", "--rm", "--pull=never", "--network", net, "--read-only", "--cap-drop=ALL", "--security-opt=no-new-privileges", "--pids-limit=128", "--memory=256m", "--cpus=1", "--entrypoint=node", IMAGES["test"], "-e", driver, timeout=120)
        print(result.stdout, end="")
        if "PASS_OLD_IMAGES_MIGRATED_COPY_SYNTHETIC_WORKER" not in result.stdout: raise RuntimeError("success marker missing")
        failed = False
    finally:
        if failed and args.keep_on_failure:
            for name in reversed(names): docker("stop", "--time", "2", name, check=False)
            print("Stopped synthetic containers retained for diagnosis:", " ".join(names), file=sys.stderr)
        else:
            for name in reversed(names): docker("rm", "-f", name, check=False)

if __name__ == "__main__":
    try: main()
    except (RuntimeError, subprocess.TimeoutExpired) as e:
        print("Qualification failed:", e, file=sys.stderr)
        sys.exit(1)
