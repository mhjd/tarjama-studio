#!/usr/bin/env python3
"""Run the exact seed script twice on disposable PostgreSQL, without models."""
import pathlib
import shutil
import subprocess
import time
import uuid

HERE = pathlib.Path(__file__).resolve().parent
FIXTURE = pathlib.Path("/srv/vps-storage/tts-release-build-20261105/voice-review-20261105/long-sirat-fixture-v2-20261106")
PG = "sha256:18cfe3ef5e6815560c98237d6216d1e5119702fb0f3894c8785dd58b8bbe5d73"
WEB = "sha256:aa72ecbf6f82f889fae06b9216c5d340fc16a6ea2565ea5769d9b7964de991d4"
SCHEMA = "test_0854aafda71fef1cbda41f5ae1221908"

def main():
    name = "tarjama-long-db-smoke-" + uuid.uuid4().hex[:12]
    volume = name + "-data"
    seed = None
    def run(*args, **kwargs): return subprocess.run(["docker", *args], check=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE, **kwargs)
    def wait_file(path):
        for _ in range(120):
            if subprocess.run(["docker", "exec", name, "test", "-f", path], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL).returncode == 0: return
            if seed.poll() is not None: raise RuntimeError("seed exited before marker: " + path)
            time.sleep(.2)
        raise RuntimeError("seed marker timeout")
    def copy_stdin(path, data): run("exec", "-i", name, "/bin/sh", "-c", "cat > " + path, input=data)
    def start_db():
        run("run", "-d", "--name", name, "--pull=never", "--network=none", "--read-only", "--user=10001:10001", "--memory=512m", "--cpus=1", "--pids-limit=128", "--mount", "type=volume,src="+volume+",dst=/pg", "--tmpfs=/tmp:rw,uid=10001,gid=10001,size=16m", "--tmpfs=/fixture:rw,uid=10001,gid=10001,size=8m", "--tmpfs=/coord:rw,uid=10001,gid=10001,size=4m", "--tmpfs=/var/run/postgresql:rw,uid=10001,gid=10001,size=16m", "-e", "POSTGRES_USER=qualification", "-e", "POSTGRES_DB=qualification", "-e", "POSTGRES_PASSWORD=synthetic-only", "-e", "PGDATA=/pg/data", PG, "postgres", "-c", "listen_addresses=127.0.0.1")
        for _ in range(90):
            if subprocess.run(["docker", "exec", name, "pg_isready", "-h", "/var/run/postgresql", "-U", "qualification", "-d", "qualification"], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL).returncode == 0: break
            time.sleep(.2)
        else: raise RuntimeError("synthetic PostgreSQL not ready")
        for filename in ("fixture.sql", "identity.json"):
            copy_stdin("/fixture/"+filename, (FIXTURE/filename).read_bytes())
        copy_stdin("/tmp/seed.sh", (HERE/"seed.sh").read_bytes())
    try:
        if shutil.disk_usage("/").free < 10*1024**3 + 256*1024**2: raise RuntimeError("insufficient root disk margin")
        run("volume", "create", volume)
        # The helper can change ownership only within its newly created volume.
        run("run", "--rm", "--pull=never", "--network=none", "--user=0", "--cap-drop=ALL", "--cap-add=CHOWN", "--security-opt=no-new-privileges", "--mount", "type=volume,src="+volume+",dst=/pg", "--entrypoint=chown", PG, "10001:10001", "/pg")
        start_db()
        for cycle in ("fresh", "resume"):
            if cycle == "resume":
                run("rm", "-f", name)
                start_db()
            seed = subprocess.Popen(["docker", "exec", "-e", "PGPASSWORD=synthetic-only", name, "/bin/sh", "/tmp/seed.sh"], stdout=subprocess.PIPE, stderr=subprocess.PIPE)
            wait_file("/coord/schema")
            dsn = "postgres://qualification:synthetic-only@127.0.0.1:5432/qualification?sslmode=disable&search_path="+SCHEMA
            run("run", "--rm", "--pull=never", "--network=container:"+name, "--read-only", "--memory=256m", "--cpus=1", "--pids-limit=128", "-e", "DATABASE_URL="+dsn, WEB, "migrate", timeout=90)
            run("exec", name, "touch", "/coord/migrated")
            stdout, stderr = seed.communicate(timeout=30)
            if seed.returncode or ("qualification database "+cycle+" validated").encode() not in stdout: raise RuntimeError("seed cycle failed: "+cycle+" "+stderr.decode(errors="replace")[-500:])
            for path in ("/coord/schema", "/coord/migrated", "/coord/seeded"):
                run("exec", name, "rm", path)
        # A changed project must not pass the retained-database identity gate.
        sql = "UPDATE "+SCHEMA+".projects SET document=jsonb_set(document,'{version}','2'::jsonb)"
        run("exec", name, "psql", "-v", "ON_ERROR_STOP=1", "-h", "/var/run/postgresql", "-U", "qualification", "-d", "qualification", "-c", sql)
        seed = subprocess.Popen(["docker", "exec", "-e", "PGPASSWORD=synthetic-only", name, "/bin/sh", "/tmp/seed.sh"], stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        wait_file("/coord/schema")
        run("exec", name, "touch", "/coord/migrated")
        _, stderr = seed.communicate(timeout=30)
        if seed.returncode == 0 or b"synthetic database identity mismatch" not in stderr: raise RuntimeError("changed project was not refused")
        for path in ("/coord/schema", "/coord/migrated"):
            run("exec", name, "rm", path)
        run("exec", name, "psql", "-v", "ON_ERROR_STOP=1", "-h", "/var/run/postgresql", "-U", "qualification", "-d", "qualification", "-c", "UPDATE "+SCHEMA+".projects SET document=jsonb_set(jsonb_set(document,'{version}','1'::jsonb),'{segments,0,french}',to_jsonb('tampered'::text))")
        seed = subprocess.Popen(["docker", "exec", "-e", "PGPASSWORD=synthetic-only", name, "/bin/sh", "/tmp/seed.sh"], stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        wait_file("/coord/schema")
        run("exec", name, "touch", "/coord/migrated")
        _, stderr = seed.communicate(timeout=30)
        if seed.returncode == 0 or b"synthetic segments changed" not in stderr: raise RuntimeError("changed segments were not refused")
        for path in ("/coord/schema", "/coord/migrated"):
            run("exec", name, "rm", path)
        # An unmarked nonempty database must never be treated as a fresh fixture.
        run("exec", name, "mv", "/pg/long-fixture.marker", "/pg/long-fixture.marker.saved")
        refused = subprocess.run(["docker", "exec", "-e", "PGPASSWORD=synthetic-only", name, "/bin/sh", "/tmp/seed.sh"], stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=30)
        if refused.returncode == 0 or b"unmarked nonempty database" not in refused.stderr: raise RuntimeError("unmarked database was not refused")
        print("PASS_SYNTHETIC_DB_RESTART_RESUME_STALE_SEGMENTS_AND_UNMARKED_REFUSAL")
    finally:
        if seed is not None and seed.poll() is None: seed.kill(); seed.wait()
        subprocess.run(["docker", "rm", "-f", name], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        subprocess.run(["docker", "volume", "rm", volume], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)

if __name__ == "__main__": main()
