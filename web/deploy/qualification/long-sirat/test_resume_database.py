"""Explicit offline integration test with synthetic rows on disposable PostgreSQL."""
import json
import pathlib
import shutil
import subprocess
import time
import unittest
import uuid
import os
import execute
import exit1_gate
import prepare_exit1_admin

HERE = pathlib.Path(__file__).resolve().parent
FIXTURE = pathlib.Path("/srv/vps-storage/tts-release-build-20261105/voice-review-20261105/long-sirat-fixture-v2-20261106")
PG = "sha256:18cfe3ef5e6815560c98237d6216d1e5119702fb0f3894c8785dd58b8bbe5d73"
WEB = "tarjama-web:integrated-abda5b1-v2"
SCHEMA = "test_0854aafda71fef1cbda41f5ae1221908"

@unittest.skipUnless(os.getenv("TARJAMA_RUN_RESUME_DB_TEST") == "1", "explicit isolated PostgreSQL test required")
class ResumeDatabaseTests(unittest.TestCase):
    def test_restored_snapshot_is_read_only_and_rejects_missing_ack(self):
        if shutil.disk_usage("/").free < 10*1024**3 + 256*1024**2: self.fail("root disk margin insufficient")
        name = "tarjama-existing-db-"+uuid.uuid4().hex[:12]
        def run(*args, **kwargs): return subprocess.run(["docker", *args], check=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE, **kwargs)
        def copy(path, data): run("exec", "-i", name, "/bin/sh", "-c", "cat > "+path, input=data)
        def sql(statement): return run("exec", "-e", "PGPASSWORD=synthetic-only", "-e", "PGOPTIONS=-c search_path="+SCHEMA, name, "psql", "-X", "-At", "-v", "ON_ERROR_STOP=1", "-h", "127.0.0.1", "-U", "qualification", "-d", "qualification", "-c", statement).stdout
        def seed():
            process = subprocess.Popen(["docker", "exec", "-e", "PGPASSWORD=synthetic-only", name, "/bin/sh", "/tmp/resume_seed.sh"], stdout=subprocess.PIPE, stderr=subprocess.PIPE)
            for _ in range(100):
                if subprocess.run(["docker", "exec", name, "test", "-f", "/coord/schema"], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL).returncode == 0: break
                if process.poll() is not None: return process.communicate()+(process.returncode,)
                time.sleep(.05)
            run("exec", name, "touch", "/coord/migrated")
            out, err = process.communicate(timeout=20)
            return out, err, process.returncode
        try:
            run("run", "-d", "--name", name, "--pull=never", "--network=none", "--read-only", "--user=10001:10001", "--memory=512m", "--cpus=1", "--pids-limit=128", "--tmpfs=/pg:rw,uid=10001,gid=10001,size=128m", "--tmpfs=/tmp:rw,uid=10001,gid=10001,size=16m", "--tmpfs=/fixture:rw,uid=10001,gid=10001,size=8m", "--tmpfs=/resume-session:rw,uid=10001,gid=10001,size=1m", "--tmpfs=/coord:rw,uid=10001,gid=10001,size=4m", "--tmpfs=/exit1:rw,uid=10001,gid=10001,size=1m", "--tmpfs=/pin-receipt:rw,uid=10001,gid=10001,size=1m", "--tmpfs=/job-pin-receipt:rw,uid=10001,gid=10001,size=1m", "--tmpfs=/var/run/postgresql:rw,uid=10001,gid=10001,size=16m", "-e", "POSTGRES_USER=qualification", "-e", "POSTGRES_DB=qualification", "-e", "POSTGRES_PASSWORD=synthetic-only", "-e", "PGDATA=/pg/data", PG, "postgres", "-c", "listen_addresses=127.0.0.1")
            for _ in range(100):
                if subprocess.run(["docker", "exec", name, "pg_isready", "-h", "127.0.0.1", "-U", "qualification", "-d", "qualification"], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL).returncode == 0: break
                time.sleep(.1)
            else: self.fail("database not ready")
            for filename in ("fixture.sql", "identity.json", "cookie.txt", "csrf.txt"): copy("/fixture/"+filename, (FIXTURE/filename).read_bytes())
            copy("/tmp/resume_seed.sh", (HERE/"resume_seed.sh").read_bytes())
            copy("/tmp/renew_private_session.sql", (HERE/"renew_private_session.sql").read_bytes())
            copy("/resume-session/cookie.txt", ("tarjama_session="+"9"*64+"\n").encode())
            copy("/resume-session/csrf.txt", ("8"*32+"\n").encode())
            pin = "f"*32
            source_receipt = {"id":"e"*32,"stage":"retired","owner":"b8c904f88e9ee1ae6d21bdd19a688368","project":"9576d4fbe4eb7521b2c1f8644d79b944","media":"137c057111f14904aba9086d91713665.mp4","generation":1,"size":315186658,"sha256":"81eb39de20e5bd422be10f984a70e620f6b59fa12a65191c8243f9f35b8d54fa"}
            job_receipt = dict(source_receipt,id=pin,stage="committed")
            copy("/pin-receipt/receipt.json", json.dumps(source_receipt).encode())
            copy("/job-pin-receipt/receipt.json", json.dumps(job_receipt).encode())
            sql("CREATE SCHEMA "+SCHEMA)
            dsn="postgres://qualification:synthetic-only@127.0.0.1:5432/qualification?sslmode=disable&search_path="+SCHEMA
            run("run", "--rm", "--pull=never", "--network=container:"+name, "--read-only", "--memory=256m", "--cpus=1", "-e", "DATABASE_URL="+dsn, WEB, "migrate")
            # The preserved v2 image ends at 019; add only the reviewed
            # subsequent migrations in this throwaway synthetic schema.
            migrations=HERE.parents[2]/"backend/internal/studio/migrations"
            for filename in ("020_dubbing_memory_wait.sql","021_dubbing_capacity_wait.sql"):
                sql((migrations/filename).read_text())
                sql("INSERT INTO schema_migrations(name) VALUES('"+filename+"')")
            run("exec", "-e", "PGPASSWORD=synthetic-only", "-e", "PGOPTIONS=-c search_path="+SCHEMA, name, "psql", "-v", "ON_ERROR_STOP=1", "-h", "127.0.0.1", "-U", "qualification", "-d", "qualification", "-f", "/fixture/fixture.sql")
            job="955d0ec1fa2ba59703cd6d166046e6af"; original="b"*32; owner="b8c904f88e9ee1ae6d21bdd19a688368"; project="9576d4fbe4eb7521b2c1f8644d79b944"; source="81eb39de20e5bd422be10f984a70e620f6b59fa12a65191c8243f9f35b8d54fa"
            sql(f"INSERT INTO jobs(id,owner_id,project_id,kind,source_version,generation,input,state) VALUES('{original}','{owner}','{project}','export_fr_low',1,1,'{{}}','succeeded'); INSERT INTO dubbing_jobs(id,owner_id,project_id,original_job,source_version,generation,voice_id,quality,recipe,input,state) VALUES('{job}','{owner}','{project}','{original}',1,1,'4482','low','direct-v1','{{}}','queued'); INSERT INTO dubbing_recoveries(job_id,owner_id,project_id,source_version,generation,original_pin,source_sha256,retry_ordinal,retry_phase,retry_token) VALUES('{job}','{owner}','{project}',1,1,'{'d'*32}','{source}',34,'synthesize','{'c'*32}'); INSERT INTO source_pin_operations(key,owner_id,project_id,media,generation,source_version,job_id,state,size,sha256) VALUES('{pin}','{owner}','{project}','137c057111f14904aba9086d91713665.mp4',1,1,'{job}','committed',315186658,'{source}'); INSERT INTO dubbing_units(job_id,ordinal,phase,checkpoint,elapsed_ms,audio_ms,text_chars,source_ms) SELECT '{job}',n,p,'{{\"acknowledged\":true}}',0,1,1,1 FROM generate_series(0,34) n CROSS JOIN (VALUES('synthesize'),('align')) x(p)")
            sql(f"INSERT INTO dubbing_operations(key,job_id,owner_id,project_id,ordinal,phase,profile,voice_id,remote_id,retired) VALUES('synthetic','{job}','{owner}','{project}',34,'synthesize','tarjama-tts-qwen-v1','4482','91eef9208ec9d3bcff1bd011f49694c1',true)")
            sql(f"INSERT INTO source_pin_operations(key,owner_id,project_id,media,generation,source_version,job_id,state,size,sha256) VALUES('{'d'*32}','{owner}','{project}','137c057111f14904aba9086d91713665.mp4',1,1,'{job}','retired',315186658,'{source}')")
            sql("UPDATE dubbing_jobs SET input=jsonb_build_object('paragraphs',(SELECT jsonb_agg('{}'::jsonb) FROM generate_series(1,36)))")
            before=sql("SELECT md5(string_agg(ordinal::text||phase||checkpoint::text,',' ORDER BY ordinal,phase)) FROM dubbing_units")
            # Restore an independent synthetic dump, never the administrator's source.
            run("exec", "-e", "PGPASSWORD=synthetic-only", name, "pg_dump", "-h", "127.0.0.1", "-U", "qualification", "-d", "qualification", "-Fc", "-n", SCHEMA, "-f", "/tmp/copy.dump")
            sql("DROP SCHEMA "+SCHEMA+" CASCADE")
            run("exec", "-e", "PGPASSWORD=synthetic-only", name, "pg_restore", "-h", "127.0.0.1", "-U", "qualification", "-d", "qualification", "--no-owner", "/tmp/copy.dump")
            self.assertEqual(before,sql("SELECT md5(string_agg(ordinal::text||phase||checkpoint::text,',' ORDER BY ordinal,phase)) FROM dubbing_units"))
            sql("UPDATE sessions SET expires_at=now()+interval '6 hours'")
            original_expiry = sql("SELECT expires_at::text FROM sessions")
            def renew(): return subprocess.run(["docker","exec","-e","PGPASSWORD=synthetic-only","-e","PGOPTIONS=-c search_path="+SCHEMA,name,"psql","-X","-v","ON_ERROR_STOP=1","-h","127.0.0.1","-U","qualification","-d","qualification","-f","/tmp/renew_private_session.sql"],capture_output=True)
            sql("UPDATE projects SET document=jsonb_set(document,'{version}','2'::jsonb)")
            self.assertNotEqual(renew().returncode,0)
            self.assertEqual(sql("SELECT to_regclass('qualification_session_renewals') IS NULL").strip(), b"t")
            sql("UPDATE projects SET document=jsonb_set(document,'{version}','1'::jsonb)")
            for wrong in (dict(source_receipt,stage="committed"),dict(source_receipt,project="a"*32)):
                copy("/pin-receipt/receipt.json",json.dumps(wrong).encode())
                self.assertNotEqual(renew().returncode,0)
                self.assertEqual(sql("SELECT to_regclass('qualification_session_renewals') IS NULL").strip(), b"t")
            copy("/pin-receipt/receipt.json",json.dumps(source_receipt).encode())
            for wrong in (dict(job_receipt,id=source_receipt["id"]),dict(job_receipt,stage="retired"),dict(job_receipt,owner="a"*32),dict(job_receipt,generation=2),dict(job_receipt,size=1),dict(job_receipt,sha256="a"*64)):
                copy("/job-pin-receipt/receipt.json",json.dumps(wrong).encode())
                self.assertNotEqual(renew().returncode,0)
                self.assertEqual(sql("SELECT to_regclass('qualification_session_renewals') IS NULL").strip(), b"t")
            copy("/job-pin-receipt/receipt.json",json.dumps(job_receipt).encode())
            first = renew(); self.assertEqual(first.returncode,0,first.stderr.decode())
            self.assertNotIn(b"9"*64, first.stdout+first.stderr)
            self.assertEqual(renew().returncode,0)
            self.assertEqual(sql("SELECT count(*) FROM qualification_session_renewals").strip(), b"1")
            self.assertEqual(sql("SELECT count(*) FROM sessions").strip(), b"2")
            self.assertEqual(sql("SELECT s.expires_at::text FROM sessions s JOIN qualification_session_renewals r ON s.token_hash=r.prior_hash"), original_expiry)
            sql("UPDATE qualification_session_renewals SET expires_at=now()+interval '10 hours'; UPDATE sessions SET expires_at=(SELECT expires_at FROM qualification_session_renewals) WHERE token_hash=(SELECT session_hash FROM qualification_session_renewals)")
            short_expiry = sql("SELECT expires_at::text FROM qualification_session_renewals")
            self.assertNotEqual(renew().returncode,0)
            self.assertEqual(sql("SELECT expires_at::text FROM qualification_session_renewals"), short_expiry)
            sql("UPDATE qualification_session_renewals SET expires_at=now()+interval '24 hours'; UPDATE sessions SET expires_at=(SELECT expires_at FROM qualification_session_renewals) WHERE token_hash=(SELECT session_hash FROM qualification_session_renewals)")
            copy("/resume-session/cookie.txt", ("tarjama_session="+"7"*64+"\n").encode())
            self.assertNotEqual(renew().returncode,0)
            self.assertEqual(sql("SELECT count(*) FROM sessions").strip(), b"2")
            copy("/resume-session/cookie.txt", ("tarjama_session="+"9"*64+"\n").encode())
            out, err, code=seed()
            if code:
                self.fail("seed failed: "+err.decode()+" checks="+sql("SELECT (SELECT count(*) FROM users), (SELECT count(*) FROM projects), (SELECT count(*) FROM jobs), (SELECT count(*) FROM dubbing_jobs), (SELECT count(*) FROM dubbing_units WHERE checkpoint->>'acknowledged'='true'), EXISTS(SELECT 1 FROM schema_migrations WHERE name='018_dubbing_recovery.sql'), (SELECT count(*) FROM sessions WHERE expires_at>now()+interval '1 hour'), (SELECT count(*) FROM source_pin_operations WHERE state='committed'), EXISTS(SELECT 1 FROM sessions WHERE token_hash=encode(sha256(convert_to(substring(btrim(pg_read_file('/fixture/cookie.txt')) from 17),'UTF8')),'hex') AND csrf=btrim(pg_read_file('/fixture/csrf.txt'))), EXISTS(SELECT 1 FROM projects p WHERE p.document->'segments'=(convert_from(decode(split_part(split_part(pg_read_file('/fixture/fixture.sql'), 'decode(''', 2), ''',''base64'')', 1),'base64'),'UTF8')::jsonb)->'segments'), EXISTS(SELECT 1 FROM dubbing_jobs d JOIN jobs o ON o.id=d.original_job WHERE d.state='queued' AND d.lease='' AND o.state='succeeded')").decode())
            self.assertEqual(code,0,err.decode()); self.assertIn(b"PASS_EXISTING_70_DB_SESSION_PIN",out)
            self.assertEqual(before,sql("SELECT md5(string_agg(ordinal::text||phase||checkpoint::text,',' ORDER BY ordinal,phase)) FROM dubbing_units"))
            self.assertNotEqual(subprocess.run(["docker","exec",name,"test","-e","/pg/long-fixture.marker"]).returncode,0)
            sql(f"INSERT INTO dubbing_units(job_id,ordinal,phase,checkpoint,elapsed_ms,audio_ms,text_chars,source_ms) VALUES('{job}',35,'synthesize','{{\"acknowledged\":true}}',0,1,1,1); UPDATE dubbing_jobs SET state='running',lease='expired-synthetic',lease_until=now()-interval '1 second' WHERE id='{job}'")
            run("exec",name,"rm","-f","/coord/schema","/coord/migrated","/coord/seeded","/coord/restore-checkpoints.json")
            out, err, code=seed(); self.assertEqual(code,0,err.decode()); self.assertIn(b"PASS_EXISTING_70_DB_SESSION_PIN",out)
            sql("UPDATE dubbing_jobs SET lease_until=now()+interval '1 hour'")
            run("exec",name,"rm","-f","/coord/schema","/coord/migrated","/coord/seeded","/coord/restore-checkpoints.json")
            _, err, code=seed(); self.assertNotEqual(code,0); self.assertIn(b"restored snapshot validation failed",err)
            sql("UPDATE dubbing_jobs SET state='queued',lease='',lease_until=NULL; UPDATE dubbing_units SET checkpoint='{}'::jsonb WHERE ordinal=35")
            run("exec",name,"rm","-f","/coord/schema","/coord/migrated","/coord/seeded","/coord/restore-checkpoints.json")
            _, err, code=seed(); self.assertNotEqual(code,0); self.assertIn(b"restored snapshot validation failed",err)
            sql("DELETE FROM dubbing_units WHERE ordinal=35")
            run("exec",name,"rm","-f","/coord/schema","/coord/migrated","/coord/seeded","/coord/restore-checkpoints.json")
            copy("/resume-session/csrf.txt", ("6"*32+"\n").encode())
            _, err, code=seed(); self.assertNotEqual(code,0); self.assertIn(b"restored snapshot validation failed",err)
            copy("/resume-session/csrf.txt", ("8"*32+"\n").encode())
            sql("UPDATE dubbing_units SET checkpoint='{}'::jsonb WHERE ordinal=34 AND phase='align'")
            run("exec",name,"rm","-f","/coord/schema","/coord/migrated","/coord/seeded","/coord/restore-checkpoints.json")
            _, err, code=seed(); self.assertNotEqual(code,0); self.assertIn(b"restored snapshot validation failed",err)
            self.assertNotEqual(subprocess.run(["docker","exec",name,"test","-e","/coord/seeded"]).returncode,0)
            run("exec",name,"rm","-f","/coord/schema","/coord/migrated","/coord/seeded","/coord/restore-checkpoints.json")
            sql("UPDATE dubbing_units SET checkpoint='{\"acknowledged\":true}'::jsonb WHERE ordinal=34 AND phase='align'")
            copy("/pin-receipt/receipt.json", json.dumps(source_receipt).encode())
            sql("UPDATE dubbing_operations SET retired=false WHERE remote_id='91eef9208ec9d3bcff1bd011f49694c1'")
            _, err, code=seed(); self.assertNotEqual(code,0); self.assertIn(b"restored snapshot validation failed",err)
            self.assertNotEqual(subprocess.run(["docker","exec",name,"test","-e","/coord/seeded"]).returncode,0)
            sql("UPDATE dubbing_operations SET retired=true WHERE remote_id='91eef9208ec9d3bcff1bd011f49694c1'")
            run("exec",name,"rm","-f","/coord/schema","/coord/migrated","/coord/seeded","/coord/restore-checkpoints.json")
            copy("/job-pin-receipt/receipt.json", json.dumps(dict(job_receipt,id="a"*32)).encode())
            _, err, code=seed(); self.assertNotEqual(code,0); self.assertIn(b"restored snapshot validation failed",err)
            self.assertNotEqual(subprocess.run(["docker","exec",name,"test","-e","/coord/seeded"]).returncode,0)

            # A second recovery retains the original audit and 78 checkpoints,
            # but has a distinct committed pin and a new private session.
            new_pin = "a"*32
            memory_receipt = dict(job_receipt, id=new_pin)
            copy("/job-pin-receipt/receipt.json", json.dumps(memory_receipt).encode())
            copy("/tmp/renew_memory_session.sql", (HERE/"renew_memory_session.sql").read_bytes())
            copy("/resume-session/cookie.txt", ("tarjama_session="+"7"*64+"\n").encode())
            copy("/resume-session/csrf.txt", ("6"*32+"\n").encode())
            sql(f"UPDATE source_pin_operations SET state='retired' WHERE key='{pin}'; INSERT INTO source_pin_operations(key,owner_id,project_id,media,generation,source_version,job_id,state,size,sha256) VALUES('{new_pin}','{owner}','{project}','137c057111f14904aba9086d91713665.mp4',1,1,'{job}','committed',315186658,'{source}'); INSERT INTO dubbing_units(job_id,ordinal,phase,checkpoint,elapsed_ms,audio_ms,text_chars,source_ms) SELECT '{job}',n,p,'{{\"acknowledged\":true}}',0,1,1,1 FROM generate_series(35,38) n CROSS JOIN (VALUES('synthesize'),('align')) x(p); UPDATE dubbing_jobs SET input=jsonb_build_object('paragraphs',(SELECT jsonb_agg('{{}}'::jsonb) FROM generate_series(1,40))) WHERE id='{job}'; INSERT INTO dubbing_memory_retries(job_id,ordinal,phase,attempt,retry_token,old_key,remote_id,pin_id,reason) VALUES('{job}',39,'synthesize',1,'{'b'*32}','old-key','{'c'*32}','{new_pin}','memory_below_threshold')")
            before78 = sql("SELECT md5(string_agg(ordinal::text||phase||checkpoint::text,',' ORDER BY ordinal,phase)) FROM dubbing_units")
            def renew_memory(): return subprocess.run(["docker","exec","-e","PGPASSWORD=synthetic-only","-e","PGOPTIONS=-c search_path="+SCHEMA,name,"psql","-X","-v","ON_ERROR_STOP=1","-h","127.0.0.1","-U","qualification","-d","qualification","-f","/tmp/renew_memory_session.sql"],capture_output=True)
            copy("/job-pin-receipt/receipt.json", json.dumps(dict(memory_receipt,sha256="a"*64)).encode())
            self.assertNotEqual(renew_memory().returncode,0)
            copy("/job-pin-receipt/receipt.json", json.dumps(memory_receipt).encode())
            result=renew_memory(); self.assertEqual(result.returncode,0,result.stderr.decode())
            def continuation_fingerprint():
                return sql("SELECT (SELECT count(*) FROM source_pin_operations), (SELECT count(*) FROM dubbing_memory_retries), (SELECT count(*) FROM qualification_memory_session_renewals), (SELECT count(*) FROM sessions), (SELECT md5(string_agg(key||state||sha256,',' ORDER BY key)) FROM source_pin_operations), (SELECT md5(string_agg(ordinal::text||phase||checkpoint::text,',' ORDER BY ordinal,phase)) FROM dubbing_units)")
            before_continuation = continuation_fingerprint()
            self.assertEqual(renew_memory().returncode,0)
            self.assertEqual(continuation_fingerprint(), before_continuation)
            # A different credential must fail closed rather than replace an
            # existing private renewal or silently create another session.
            copy("/resume-session/csrf.txt", ("5"*32+"\n").encode())
            self.assertNotEqual(renew_memory().returncode,0)
            self.assertEqual(continuation_fingerprint(), before_continuation)
            copy("/resume-session/csrf.txt", ("6"*32+"\n").encode())
            run("exec",name,"rm","-f","/coord/schema","/coord/migrated","/coord/seeded","/coord/restore-checkpoints.json")
            out, err, code=seed(); self.assertEqual(code,0,err.decode())
            restored=json.loads(run("exec",name,"cat","/coord/restore-checkpoints.json").stdout)
            self.assertEqual(len(restored["units"]),78)
            self.assertEqual(restored["memory_retries"][0]["ordinal"],39)
            self.assertEqual(before78,sql("SELECT md5(string_agg(ordinal::text||phase||checkpoint::text,',' ORDER BY ordinal,phase)) FROM dubbing_units"))
            run("exec",name,"rm","-f","/coord/schema","/coord/migrated","/coord/seeded","/coord/restore-checkpoints.json")
            _, err, code=seed(); self.assertEqual(code,0,err.decode())
            restored_again=json.loads(run("exec",name,"cat","/coord/restore-checkpoints.json").stdout)
            self.assertEqual(restored_again,restored)
            self.assertEqual(continuation_fingerprint(), before_continuation)
            self.assertEqual(sql(execute.migration_check_sql()).strip(), b"1")
            for missing in ("019_dubbing_memory_retries.sql", "020_dubbing_memory_wait.sql", "021_dubbing_capacity_wait.sql"):
                sql("DELETE FROM schema_migrations WHERE name='"+missing+"'")
                self.assertEqual(sql(execute.migration_check_sql()).strip(), b"0", missing)
                run("exec",name,"rm","-f","/coord/schema","/coord/migrated","/coord/seeded","/coord/restore-checkpoints.json")
                _, err, code=seed()
                self.assertNotEqual(code,0,missing)
                self.assertIn(b"restored snapshot validation failed",err)
                self.assertNotEqual(subprocess.run(["docker","exec",name,"test","-e","/coord/seeded"]).returncode,0)
                sql("INSERT INTO schema_migrations(name) VALUES('"+missing+"')")
            # Apply only reviewed migrations on this disposable copy.
            with self.assertRaises(subprocess.CalledProcessError): sql(prepare_exit1_admin.migration_sql())
            self.assertEqual(sql("SELECT to_regclass('dubbing_qwen_failure_diagnostics') IS NULL").strip(),b"t")
            sql(f"INSERT INTO dubbing_units(job_id,ordinal,phase,checkpoint,elapsed_ms,audio_ms,text_chars,source_ms) SELECT '{job}',n,p,'{{\"acknowledged\":true}}',0,1,1,1 FROM generate_series(39,70) n CROSS JOIN (VALUES('synthesize'),('align')) x(p); UPDATE dubbing_jobs SET input=jsonb_build_object('paragraphs',(SELECT jsonb_agg('{{}}'::jsonb) FROM generate_series(1,91))) WHERE id='{job}'")
            checkpoint_hash=sql("SELECT md5(string_agg(ordinal::text||phase||checkpoint::text,',' ORDER BY ordinal,phase)) FROM dubbing_units")
            try: sql(prepare_exit1_admin.migration_sql()); sql(prepare_exit1_admin.migration_sql())
            except subprocess.CalledProcessError as exc: self.fail(exc.stderr.decode())
            self.assertEqual(checkpoint_hash,sql("SELECT md5(string_agg(ordinal::text||phase||checkpoint::text,',' ORDER BY ordinal,phase)) FROM dubbing_units"))
            for missing in ("022_dubbing_qwen_failure_diagnostics.sql", "023_dubbing_exit1_private_retry.sql"):
                sql("DELETE FROM schema_migrations WHERE name='"+missing+"'")
                with self.assertRaises(subprocess.CalledProcessError): sql(prepare_exit1_admin.migration_sql())
                sql("INSERT INTO schema_migrations(name) VALUES('"+missing+"')")
            final_pin = "1"*32
            sql(f"UPDATE source_pin_operations SET state='retired' WHERE key='{new_pin}'; INSERT INTO source_pin_operations(key,owner_id,project_id,media,generation,source_version,job_id,state,size,sha256) VALUES('{final_pin}','{owner}','{project}','137c057111f14904aba9086d91713665.mp4',1,1,'{job}','committed',315186658,'{source}'); INSERT INTO dubbing_exit1_private_retries(job_id,ordinal,phase,retry_token,old_key,remote_id,pin_id,reason) VALUES('{job}',71,'synthesize','{'2'*32}','old-exit1','{'3'*32}','{final_pin}','exit_code_1_operator_attested')")
            copy("/exit1/retry-token",("2"*32+"\n").encode())
            copy("/exit1/pin-id",(final_pin+"\n").encode())
            self.assertEqual(sql(exit1_gate.db_check_sql()).strip(),b"prepared", sql("SELECT (SELECT count(*) FROM dubbing_units), (SELECT count(*) FROM dubbing_units WHERE checkpoint->>'acknowledged'='true'), (SELECT state||':'||lease||':'||(lease_until IS NULL)::text FROM dubbing_jobs), (SELECT count(*) FROM source_pin_operations WHERE state='committed'), (SELECT count(*) FROM dubbing_exit1_private_retries), (SELECT count(*) FROM schema_migrations WHERE name LIKE '02%'), (SELECT count(*) FROM users), (SELECT count(*) FROM projects), (SELECT count(*) FROM dubbing_jobs)").decode())
            staged = "BEGIN; DELETE FROM dubbing_exit1_private_retries; UPDATE dubbing_jobs SET state='failed'; "
            self.assertIn(b"before_pinned",sql(staged+exit1_gate.db_check_sql()+"; ROLLBACK;"))
            self.assertIn(b"before_retired",sql(staged+f"UPDATE source_pin_operations SET state='retired' WHERE key='{final_pin}'; "+exit1_gate.db_check_sql()+"; ROLLBACK;"))
            copy("/exit1/retry-token",("4"*32+"\n").encode())
            self.assertEqual(sql(exit1_gate.db_check_sql()).strip(),b"reject")
            copy("/exit1/retry-token",("2"*32+"\n").encode())
            copy("/exit1/pin-id",("0"*32+"\n").encode())
            self.assertEqual(sql(exit1_gate.db_check_sql()).strip(),b"reject")
            copy("/exit1/pin-id",(final_pin+"\n").encode())
            duplicate = subprocess.run(["docker","exec","-e","PGPASSWORD=synthetic-only","-e","PGOPTIONS=-c search_path="+SCHEMA,name,"psql","-X","-v","ON_ERROR_STOP=1","-h","127.0.0.1","-U","qualification","-d","qualification","-c",f"INSERT INTO dubbing_exit1_private_retries SELECT * FROM dubbing_exit1_private_retries WHERE job_id='{job}'"],capture_output=True)
            self.assertNotEqual(duplicate.returncode,0)
            copy("/job-pin-receipt/receipt.json", json.dumps(dict(job_receipt,id=final_pin)).encode())
            copy("/resume-session/cookie.txt", ("tarjama_session="+"4"*64+"\n").encode())
            copy("/resume-session/csrf.txt", ("3"*32+"\n").encode())
            copy("/tmp/renew_exit1_session.sql", (HERE/"renew_exit1_session.sql").read_bytes())
            def renew_exit1(): return subprocess.run(["docker","exec","-e","PGPASSWORD=synthetic-only","-e","PGOPTIONS=-c search_path="+SCHEMA,name,"psql","-X","-v","ON_ERROR_STOP=1","-h","127.0.0.1","-U","qualification","-d","qualification","-f","/tmp/renew_exit1_session.sql"],capture_output=True)
            copy("/job-pin-receipt/receipt.json",json.dumps(dict(job_receipt,id=final_pin,sha256="a"*64)).encode())
            self.assertNotEqual(renew_exit1().returncode,0)
            copy("/job-pin-receipt/receipt.json",json.dumps(dict(job_receipt,id=final_pin)).encode())
            result=renew_exit1(); self.assertEqual(result.returncode,0,result.stderr.decode())
            self.assertEqual(renew_exit1().returncode,0)
            self.assertEqual(sql("SELECT count(*) FROM qualification_exit1_session_renewals").strip(),b"1")
            copy("/tmp/resume_seed.sh", (HERE/"resume_exit1_seed.sh").read_bytes())
            def exit1_seed():
                process=subprocess.Popen(["docker","exec","-e","PGPASSWORD=synthetic-only","-e","TARJAMA_QUALIFICATION_EXIT1=1",name,"/bin/sh","/tmp/resume_seed.sh"],stdout=subprocess.PIPE,stderr=subprocess.PIPE)
                for _ in range(100):
                    if subprocess.run(["docker","exec",name,"test","-f","/coord/schema"],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL).returncode == 0: break
                    if process.poll() is not None: return process.communicate()+(process.returncode,)
                    time.sleep(.05)
                run("exec",name,"touch","/coord/migrated")
                out,err=process.communicate(timeout=20)
                return out,err,process.returncode
            def clear_coord(): run("exec",name,"rm","-f","/coord/schema","/coord/migrated","/coord/seeded","/coord/restore-checkpoints.json")
            clear_coord(); out,err,code=exit1_seed(); self.assertEqual(code,0,err.decode())
            data=json.loads(run("exec",name,"cat","/coord/restore-checkpoints.json").stdout)
            self.assertEqual(len(data["units"]),142); self.assertEqual(data["exit1_remote"],"3"*32)
            for change,restore in (("DELETE FROM dubbing_units WHERE ordinal=70 AND phase='align'", f"INSERT INTO dubbing_units(job_id,ordinal,phase,checkpoint,elapsed_ms,audio_ms,text_chars,source_ms) VALUES('{job}',70,'align','{{\"acknowledged\":true}}',0,1,1,1)"), (f"UPDATE source_pin_operations SET state='retired' WHERE key='{final_pin}'",f"UPDATE source_pin_operations SET state='committed' WHERE key='{final_pin}'"), ("UPDATE dubbing_exit1_private_retries SET ordinal=71,reason='exit_code_1_operator_attested',pin_id='"+"0"*32+"'",f"UPDATE dubbing_exit1_private_retries SET pin_id='{final_pin}'")):
                sql(change);clear_coord();_,err,code=exit1_seed();self.assertNotEqual(code,0,change);sql(restore)
            self.assertEqual(sql(execute.migration_check_sql(True)).strip(), b"1")
            for missing in ("022_dubbing_qwen_failure_diagnostics.sql", "023_dubbing_exit1_private_retry.sql"):
                sql("DELETE FROM schema_migrations WHERE name='"+missing+"'");clear_coord();_,err,code=exit1_seed();self.assertNotEqual(code,0,missing);self.assertEqual(sql(execute.migration_check_sql(True)).strip(), b"0");sql("INSERT INTO schema_migrations(name) VALUES('"+missing+"')")
            clear_coord();_,err,code=exit1_seed();self.assertEqual(code,0,err.decode())
        finally:
            subprocess.run(["docker","rm","-f",name],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)

if __name__ == "__main__": unittest.main()
