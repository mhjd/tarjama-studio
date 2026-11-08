-- Run only on a restored private qualification copy, never on the source dump.
-- Both credential files are mounted privately; their contents are never printed.
BEGIN;
SELECT pg_advisory_xact_lock(91372619);
DO $$
DECLARE
  old_cookie text := btrim(pg_read_file('/fixture/cookie.txt'), E' \t\n\r');
  old_csrf text := btrim(pg_read_file('/fixture/csrf.txt'), E' \t\n\r');
  new_cookie text := btrim(pg_read_file('/resume-session/cookie.txt'), E' \t\n\r');
  new_csrf text := btrim(pg_read_file('/resume-session/csrf.txt'), E' \t\n\r');
  pin jsonb := pg_read_file('/pin-receipt/receipt.json')::jsonb;
  jobpin jsonb := pg_read_file('/job-pin-receipt/receipt.json')::jsonb;
  old_hash text;
  new_hash text;
  csrf_hash text;
  existing record;
BEGIN
  IF (SELECT count(*) FROM schema_migrations WHERE name IN ('019_dubbing_memory_retries.sql','020_dubbing_memory_wait.sql','021_dubbing_capacity_wait.sql','022_dubbing_qwen_failure_diagnostics.sql','023_dubbing_exit1_private_retry.sql'))<>5 THEN RAISE EXCEPTION 'migration preflight failed'; END IF;
  IF current_database()<>'qualification' OR current_schema()<>'test_0854aafda71fef1cbda41f5ae1221908' THEN RAISE EXCEPTION 'unsafe qualification database'; END IF;
  IF EXISTS(SELECT 1 FROM information_schema.tables WHERE table_schema NOT IN ('pg_catalog','information_schema','test_0854aafda71fef1cbda41f5ae1221908') AND table_schema NOT LIKE 'pg_%') OR (SELECT count(*) FROM users)<>1 OR (SELECT count(*) FROM projects)<>1 OR (SELECT count(*) FROM jobs)<>1 OR (SELECT count(*) FROM dubbing_jobs)<>1 THEN RAISE EXCEPTION 'qualification database contains unexpected data'; END IF;
  IF encode(sha256(convert_to(pg_read_file('/fixture/fixture.sql'),'UTF8')),'hex')<>'a98693f6f359ce28bac433f3d53cb11b10d5c3eebc0e11dd1873d66e5fbdfb52' OR encode(sha256(convert_to(pg_read_file('/fixture/identity.json'),'UTF8')),'hex')<>'68964e263e2e09f31f550bde1fab56fd23b52c8c0dfa05b04b5522ba86edb5f0' THEN RAISE EXCEPTION 'qualification fixture differs'; END IF;
  IF old_cookie !~ '^tarjama_session=[a-f0-9]{64}$' OR old_csrf !~ '^[a-f0-9]{32}$' OR new_cookie !~ '^tarjama_session=[a-f0-9]{64}$' OR new_csrf !~ '^[a-f0-9]{32}$' OR new_cookie=old_cookie OR new_csrf=old_csrf THEN RAISE EXCEPTION 'invalid private credentials'; END IF;
  IF COALESCE(pin->>'id','') !~ '^[a-f0-9]{32}$' OR COALESCE(pin->>'stage','')<>'retired' OR COALESCE(pin->>'owner','')<>'b8c904f88e9ee1ae6d21bdd19a688368' OR COALESCE(pin->>'project','')<>'9576d4fbe4eb7521b2c1f8644d79b944' OR COALESCE(pin->>'media','')<>'137c057111f14904aba9086d91713665.mp4' OR COALESCE(pin->>'generation','')<>'1' OR COALESCE(pin->>'size','')<>'315186658' OR COALESCE(pin->>'sha256','')<>'81eb39de20e5bd422be10f984a70e620f6b59fa12a65191c8243f9f35b8d54fa' THEN RAISE EXCEPTION 'historical pin receipt differs'; END IF;
  IF COALESCE(jobpin->>'id','') !~ '^[a-f0-9]{32}$' OR jobpin->>'id'=pin->>'id' OR COALESCE(jobpin->>'stage','')<>'committed' OR COALESCE(jobpin->>'owner','')<>pin->>'owner' OR COALESCE(jobpin->>'project','')<>pin->>'project' OR COALESCE(jobpin->>'media','')<>pin->>'media' OR COALESCE(jobpin->>'generation','')<>pin->>'generation' OR COALESCE(jobpin->>'size','')<>pin->>'size' OR COALESCE(jobpin->>'sha256','')<>pin->>'sha256' THEN RAISE EXCEPTION 'job pin receipt differs'; END IF;
  old_hash := encode(sha256(convert_to(substring(old_cookie from 17),'UTF8')),'hex');
  new_hash := encode(sha256(convert_to(substring(new_cookie from 17),'UTF8')),'hex');
  csrf_hash := encode(sha256(convert_to(new_csrf,'UTF8')),'hex');
  PERFORM 1 FROM projects WHERE id='9576d4fbe4eb7521b2c1f8644d79b944' AND owner_id='b8c904f88e9ee1ae6d21bdd19a688368' AND document->>'version'='1' AND document->>'generation'='1' AND document->'media_identity'->>'sha256'='81eb39de20e5bd422be10f984a70e620f6b59fa12a65191c8243f9f35b8d54fa' FOR UPDATE;
  IF NOT FOUND THEN RAISE EXCEPTION 'qualification project differs'; END IF;
  PERFORM 1 FROM dubbing_jobs WHERE id='955d0ec1fa2ba59703cd6d166046e6af' AND project_id='9576d4fbe4eb7521b2c1f8644d79b944' AND owner_id='b8c904f88e9ee1ae6d21bdd19a688368' AND state='queued' AND lease='' AND lease_until IS NULL AND source_version=1 AND generation=1 FOR UPDATE;
  IF NOT FOUND THEN RAISE EXCEPTION 'qualification job differs'; END IF;
  IF NOT EXISTS(SELECT 1 FROM sessions WHERE token_hash=old_hash AND csrf=old_csrf AND user_id='b8c904f88e9ee1ae6d21bdd19a688368') THEN RAISE EXCEPTION 'original session identity missing'; END IF;
  IF (SELECT count(*) FROM dubbing_units WHERE job_id='955d0ec1fa2ba59703cd6d166046e6af')<>142 OR EXISTS(SELECT 1 FROM generate_series(0,70) n CROSS JOIN (VALUES('synthesize'),('align')) f(phase) WHERE NOT EXISTS(SELECT 1 FROM dubbing_units u WHERE u.job_id='955d0ec1fa2ba59703cd6d166046e6af' AND u.ordinal=n AND u.phase=f.phase AND u.checkpoint->>'acknowledged'='true')) THEN RAISE EXCEPTION 'checkpoint snapshot differs'; END IF;
  IF NOT EXISTS(SELECT 1 FROM dubbing_recoveries r JOIN source_pin_operations old ON old.key=r.original_pin WHERE r.job_id='955d0ec1fa2ba59703cd6d166046e6af' AND r.owner_id='b8c904f88e9ee1ae6d21bdd19a688368' AND r.project_id='9576d4fbe4eb7521b2c1f8644d79b944' AND r.source_version=1 AND r.generation=1 AND r.source_sha256='81eb39de20e5bd422be10f984a70e620f6b59fa12a65191c8243f9f35b8d54fa' AND r.retry_ordinal=34 AND r.retry_phase='synthesize' AND old.state='retired' AND old.job_id=r.job_id AND old.owner_id=r.owner_id AND old.project_id=r.project_id AND old.source_version=r.source_version AND old.generation=r.generation AND old.media='137c057111f14904aba9086d91713665.mp4' AND old.size=315186658 AND old.sha256=r.source_sha256) THEN RAISE EXCEPTION 'recovery identity missing'; END IF;
  IF NOT EXISTS(SELECT 1 FROM dubbing_operations WHERE job_id='955d0ec1fa2ba59703cd6d166046e6af' AND ordinal=34 AND phase='synthesize' AND remote_id='91eef9208ec9d3bcff1bd011f49694c1' AND retired) OR NOT EXISTS(SELECT 1 FROM source_pin_operations WHERE key=COALESCE(jobpin->>'id','') AND job_id='955d0ec1fa2ba59703cd6d166046e6af' AND state='committed' AND owner_id='b8c904f88e9ee1ae6d21bdd19a688368' AND project_id='9576d4fbe4eb7521b2c1f8644d79b944' AND media='137c057111f14904aba9086d91713665.mp4' AND generation=1 AND source_version=1 AND sha256='81eb39de20e5bd422be10f984a70e620f6b59fa12a65191c8243f9f35b8d54fa' AND size=315186658) OR NOT EXISTS(SELECT 1 FROM dubbing_jobs d JOIN jobs o ON o.id=d.original_job WHERE d.id='955d0ec1fa2ba59703cd6d166046e6af' AND o.state='succeeded' AND o.kind='export_fr_low' AND o.owner_id=d.owner_id AND o.project_id=d.project_id AND o.source_version=d.source_version AND o.generation=d.generation) THEN RAISE EXCEPTION 'media operation identity differs'; END IF;
  IF NOT EXISTS(SELECT 1 FROM dubbing_memory_retries mr JOIN source_pin_operations old ON old.key=mr.pin_id WHERE mr.job_id='955d0ec1fa2ba59703cd6d166046e6af' AND mr.ordinal=39 AND mr.phase='synthesize' AND mr.reason='memory_below_threshold' AND old.state='retired' AND old.job_id=mr.job_id AND old.owner_id=pin->>'owner' AND old.project_id=pin->>'project' AND old.media=pin->>'media' AND old.size=315186658 AND old.generation=1 AND old.source_version=1 AND old.sha256=pin->>'sha256') OR (SELECT count(*) FROM dubbing_exit1_private_retries WHERE job_id='955d0ec1fa2ba59703cd6d166046e6af')<>1 OR NOT EXISTS(SELECT 1 FROM dubbing_exit1_private_retries WHERE job_id='955d0ec1fa2ba59703cd6d166046e6af' AND ordinal=71 AND phase='synthesize' AND reason='exit_code_1_operator_attested' AND pin_id=jobpin->>'id') OR EXISTS(SELECT 1 FROM media_operations mo JOIN dubbing_jobs d ON d.original_job=mo.job_id WHERE d.id='955d0ec1fa2ba59703cd6d166046e6af' AND NOT mo.retired) THEN RAISE EXCEPTION 'memory recovery or original cancellation unresolved'; END IF;
  CREATE TABLE IF NOT EXISTS qualification_exit1_session_renewals (job_id text PRIMARY KEY, owner_id text NOT NULL, source_pin_id text NOT NULL, job_pin_id text NOT NULL, prior_hash text NOT NULL, session_hash text NOT NULL, csrf_hash text NOT NULL, created_at timestamptz NOT NULL, expires_at timestamptz NOT NULL);
  SELECT * INTO existing FROM qualification_exit1_session_renewals WHERE job_id='955d0ec1fa2ba59703cd6d166046e6af';
  IF FOUND THEN
    IF existing.owner_id<>'b8c904f88e9ee1ae6d21bdd19a688368' OR existing.source_pin_id<>pin->>'id' OR existing.job_pin_id<>jobpin->>'id' OR existing.prior_hash<>old_hash OR existing.session_hash<>new_hash OR existing.csrf_hash<>csrf_hash OR existing.expires_at<=now()+interval '11 hours' OR NOT EXISTS(SELECT 1 FROM sessions WHERE token_hash=new_hash AND user_id=existing.owner_id AND csrf=new_csrf AND expires_at=existing.expires_at) THEN RAISE EXCEPTION 'renewal conflicts or expires too soon'; END IF;
  ELSE
    IF EXISTS(SELECT 1 FROM sessions WHERE token_hash=new_hash) THEN RAISE EXCEPTION 'new session already exists'; END IF;
    INSERT INTO qualification_exit1_session_renewals(job_id,owner_id,source_pin_id,job_pin_id,prior_hash,session_hash,csrf_hash,created_at,expires_at) VALUES('955d0ec1fa2ba59703cd6d166046e6af','b8c904f88e9ee1ae6d21bdd19a688368',pin->>'id',jobpin->>'id',old_hash,new_hash,csrf_hash,now(),now()+interval '24 hours');
    INSERT INTO sessions(token_hash,user_id,csrf,expires_at) SELECT session_hash,owner_id,new_csrf,expires_at FROM qualification_exit1_session_renewals WHERE job_id='955d0ec1fa2ba59703cd6d166046e6af';
  END IF;
END $$;
COMMIT;
