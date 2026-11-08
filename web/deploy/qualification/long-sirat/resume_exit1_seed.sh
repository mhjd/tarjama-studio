#!/bin/sh
# Read-only qualification of an explicitly recovered 142-checkpoint database.
# Unlike seed.sh this never creates schemas, rows, migrations or markers.
set -eu
schema='test_0854aafda71fef1cbda41f5ae1221908'
sql_sha='a98693f6f359ce28bac433f3d53cb11b10d5c3eebc0e11dd1873d66e5fbdfb52'
identity_sha='68964e263e2e09f31f550bde1fab56fd23b52c8c0dfa05b04b5522ba86edb5f0'
umask 077
i=0
until pg_isready -h 127.0.0.1 -U qualification -d qualification >/dev/null; do
  i=$((i+1)); [ "$i" -lt 120 ] || exit 1; sleep 1
done
echo "$sql_sha  /fixture/fixture.sql" | sha256sum -c -
echo "$identity_sha  /fixture/identity.json" | sha256sum -c -
touch /coord/schema
i=0
until [ -f /coord/migrated ]; do
  i=$((i+1)); [ "$i" -lt 180 ] || exit 1; sleep 1
done
exit1=${TARJAMA_QUALIFICATION_EXIT1:-0}
case "$exit1" in 0|1) ;; *) exit 1 ;; esac
session_table=$(PGOPTIONS="-c search_path=$schema -c default_transaction_read_only=on" psql -X -At -v ON_ERROR_STOP=1 -h 127.0.0.1 -U qualification -d qualification -c "SELECT CASE WHEN '$exit1'='1' AND to_regclass('qualification_exit1_session_renewals') IS NOT NULL THEN 'qualification_exit1_session_renewals' WHEN to_regclass('qualification_memory_session_renewals') IS NOT NULL THEN 'qualification_memory_session_renewals' ELSE 'qualification_session_renewals' END")
[ "$exit1" = 1 ] && [ "$session_table" = qualification_exit1_session_renewals ] || exit 1
check=$(PGOPTIONS="-c search_path=$schema -c default_transaction_read_only=on" psql -X -At -v ON_ERROR_STOP=1 -v "session_table=$session_table" -v "exit1=$exit1" -h 127.0.0.1 -U qualification -d qualification <<'SQL'
WITH fixture AS (
 SELECT convert_from(decode(split_part(split_part(pg_read_file('/fixture/fixture.sql'), 'decode(''', 2), ''',''base64'')', 1),'base64'),'UTF8')::jsonb AS doc,
        pg_read_file('/pin-receipt/receipt.json')::jsonb AS pin,
        pg_read_file('/job-pin-receipt/receipt.json')::jsonb AS jobpin,
        encode(sha256(convert_to(substring(btrim(pg_read_file('/fixture/cookie.txt'), E' \t\n\r') from 17),'UTF8')),'hex') AS old_token,
        encode(sha256(convert_to(substring(btrim(pg_read_file('/resume-session/cookie.txt'), E' \t\n\r') from 17),'UTF8')),'hex') AS token,
        btrim(pg_read_file('/resume-session/csrf.txt'), E' \t\n\r') AS csrf
), job AS (
 SELECT d.* FROM dubbing_jobs d WHERE d.id='955d0ec1fa2ba59703cd6d166046e6af'
)
SELECT CASE WHEN current_database()='qualification' AND current_schema()='test_0854aafda71fef1cbda41f5ae1221908'
 AND NOT EXISTS(SELECT 1 FROM information_schema.tables WHERE table_schema NOT IN ('pg_catalog','information_schema','test_0854aafda71fef1cbda41f5ae1221908') AND table_schema NOT LIKE 'pg_%')
 AND EXISTS(SELECT 1 FROM schema_migrations WHERE name='018_dubbing_recovery.sql')
 AND EXISTS(SELECT 1 FROM schema_migrations WHERE name='019_dubbing_memory_retries.sql')
 AND EXISTS(SELECT 1 FROM schema_migrations WHERE name='020_dubbing_memory_wait.sql')
 AND EXISTS(SELECT 1 FROM schema_migrations WHERE name='021_dubbing_capacity_wait.sql')
 AND (:exit1=0 OR (SELECT count(*) FROM schema_migrations WHERE name IN ('022_dubbing_qwen_failure_diagnostics.sql','023_dubbing_exit1_private_retry.sql'))=2)
 AND (SELECT count(*) FROM users)=1 AND (SELECT count(*) FROM projects)=1
 AND EXISTS(SELECT 1 FROM projects p, fixture f WHERE p.id='9576d4fbe4eb7521b2c1f8644d79b944' AND p.owner_id='b8c904f88e9ee1ae6d21bdd19a688368' AND p.document->'segments'=f.doc->'segments' AND p.document->>'version'='1' AND p.document->>'generation'='1' AND p.document->>'media'='137c057111f14904aba9086d91713665.mp4' AND p.document->'media_identity'->>'sha256'='81eb39de20e5bd422be10f984a70e620f6b59fa12a65191c8243f9f35b8d54fa')
 AND EXISTS(SELECT 1 FROM sessions s, fixture f WHERE s.token_hash=f.old_token AND s.user_id='b8c904f88e9ee1ae6d21bdd19a688368')
 AND EXISTS(SELECT 1 FROM sessions s JOIN :session_table r ON r.session_hash=s.token_hash, fixture f WHERE r.job_id='955d0ec1fa2ba59703cd6d166046e6af' AND r.owner_id='b8c904f88e9ee1ae6d21bdd19a688368' AND r.source_pin_id=f.pin->>'id' AND r.job_pin_id=f.jobpin->>'id' AND r.prior_hash=f.old_token AND r.csrf_hash=encode(sha256(convert_to(f.csrf,'UTF8')),'hex') AND s.token_hash=f.token AND s.csrf=f.csrf AND s.user_id=r.owner_id AND s.expires_at=r.expires_at AND s.expires_at>now()+interval '11 hours')
 AND (SELECT count(*) FROM jobs)=1 AND (SELECT count(*) FROM dubbing_jobs)=1
 AND EXISTS(SELECT 1 FROM job d JOIN jobs o ON o.id=d.original_job WHERE d.project_id='9576d4fbe4eb7521b2c1f8644d79b944' AND d.owner_id='b8c904f88e9ee1ae6d21bdd19a688368' AND d.source_version=1 AND d.generation=1 AND ((d.state='queued' AND d.lease='' AND d.lease_until IS NULL) OR (d.state='running' AND d.lease<>'' AND d.lease_until<now())) AND d.voice_id='4482' AND jsonb_typeof(d.input->'paragraphs')='array' AND jsonb_array_length(d.input->'paragraphs') BETWEEN 35 AND 1000 AND o.state='succeeded' AND o.kind='export_fr_low' AND o.owner_id=d.owner_id AND o.project_id=d.project_id AND o.source_version=d.source_version AND o.generation=d.generation)
 AND EXISTS(SELECT 1 FROM dubbing_recoveries r JOIN job d ON r.job_id=d.id JOIN source_pin_operations old ON old.key=r.original_pin WHERE r.owner_id=d.owner_id AND r.project_id=d.project_id AND r.source_version=d.source_version AND r.generation=d.generation AND r.source_sha256='81eb39de20e5bd422be10f984a70e620f6b59fa12a65191c8243f9f35b8d54fa' AND r.retry_ordinal=34 AND r.retry_phase='synthesize' AND old.state='retired' AND old.job_id=r.job_id AND old.owner_id=r.owner_id AND old.project_id=r.project_id AND old.source_version=r.source_version AND old.generation=r.generation AND old.media='137c057111f14904aba9086d91713665.mp4' AND old.size=315186658 AND old.sha256=r.source_sha256)
 AND EXISTS(SELECT 1 FROM dubbing_operations o JOIN job d ON o.job_id=d.id WHERE o.owner_id=d.owner_id AND o.project_id=d.project_id AND o.ordinal=34 AND o.phase='synthesize' AND o.remote_id='91eef9208ec9d3bcff1bd011f49694c1' AND o.retired=true)
 AND EXISTS(SELECT 1 FROM source_pin_operations p, fixture f, job d WHERE p.key=f.jobpin->>'id' AND f.jobpin->>'id'<>f.pin->>'id' AND f.pin->>'stage'='retired' AND f.jobpin->>'stage'='committed' AND f.jobpin->>'owner'=f.pin->>'owner' AND f.jobpin->>'project'=f.pin->>'project' AND f.jobpin->>'media'=f.pin->>'media' AND f.jobpin->>'generation'=f.pin->>'generation' AND f.jobpin->>'size'=f.pin->>'size' AND f.jobpin->>'sha256'=f.pin->>'sha256' AND f.jobpin->>'owner'=d.owner_id AND f.jobpin->>'project'=d.project_id AND f.jobpin->>'media'=p.media AND f.jobpin->>'generation'=p.generation::text AND f.jobpin->>'size'=p.size::text AND f.jobpin->>'sha256'=p.sha256 AND p.state='committed' AND p.owner_id=d.owner_id AND p.project_id=d.project_id AND p.job_id=d.id AND p.generation=d.generation AND p.source_version=d.source_version AND p.media='137c057111f14904aba9086d91713665.mp4' AND p.size=315186658 AND p.sha256='81eb39de20e5bd422be10f984a70e620f6b59fa12a65191c8243f9f35b8d54fa')
 AND (SELECT count(*) FROM dubbing_units WHERE job_id='955d0ec1fa2ba59703cd6d166046e6af') BETWEEN 70 AND 2*(SELECT jsonb_array_length(input->'paragraphs') FROM job)
 AND NOT EXISTS(SELECT 1 FROM dubbing_units WHERE job_id='955d0ec1fa2ba59703cd6d166046e6af' AND checkpoint->>'acknowledged' IS DISTINCT FROM 'true')
 AND ((:exit1=1 AND (SELECT count(*) FROM dubbing_units WHERE job_id='955d0ec1fa2ba59703cd6d166046e6af')=142 AND (SELECT count(*) FROM dubbing_exit1_private_retries WHERE job_id='955d0ec1fa2ba59703cd6d166046e6af')=1 AND EXISTS(SELECT 1 FROM dubbing_exit1_private_retries er JOIN fixture f ON er.pin_id=f.jobpin->>'id' WHERE er.job_id='955d0ec1fa2ba59703cd6d166046e6af' AND er.ordinal=71 AND er.phase='synthesize' AND er.reason='exit_code_1_operator_attested') AND EXISTS(SELECT 1 FROM dubbing_memory_retries mr JOIN source_pin_operations old ON old.key=mr.pin_id WHERE mr.job_id='955d0ec1fa2ba59703cd6d166046e6af' AND mr.ordinal=39 AND mr.phase='synthesize' AND mr.reason='memory_below_threshold' AND old.state='retired' AND old.job_id=mr.job_id AND old.owner_id='b8c904f88e9ee1ae6d21bdd19a688368' AND old.project_id='9576d4fbe4eb7521b2c1f8644d79b944' AND old.media='137c057111f14904aba9086d91713665.mp4' AND old.sha256='81eb39de20e5bd422be10f984a70e620f6b59fa12a65191c8243f9f35b8d54fa' AND old.generation=1 AND old.source_version=1 AND old.size=315186658)) OR (:exit1=0 AND ((SELECT count(*) FROM dubbing_units WHERE job_id='955d0ec1fa2ba59703cd6d166046e6af')<78 OR EXISTS(SELECT 1 FROM dubbing_memory_retries mr JOIN fixture f ON mr.pin_id=f.jobpin->>'id' WHERE mr.job_id='955d0ec1fa2ba59703cd6d166046e6af' AND mr.ordinal=39 AND mr.phase='synthesize' AND mr.reason='memory_below_threshold'))))
 AND NOT EXISTS(SELECT 1 FROM dubbing_memory_retries mr JOIN job d ON d.id=mr.job_id LEFT JOIN source_pin_operations p ON p.key=mr.pin_id WHERE mr.ordinal<0 OR mr.ordinal>=jsonb_array_length(d.input->'paragraphs') OR mr.phase NOT IN ('synthesize','align') OR mr.retry_token !~ '^[a-f0-9]{32}$' OR mr.reason NOT IN ('memory_below_threshold','capacity_wait_timeout') OR p.key IS NULL OR p.job_id<>d.id OR p.owner_id<>d.owner_id OR p.project_id<>d.project_id OR p.source_version<>d.source_version OR p.generation<>d.generation OR p.media IS DISTINCT FROM '137c057111f14904aba9086d91713665.mp4' OR p.size<>315186658 OR p.sha256<>'81eb39de20e5bd422be10f984a70e620f6b59fa12a65191c8243f9f35b8d54fa' OR p.state NOT IN ('committed','retired'))
 AND NOT EXISTS(SELECT 1 FROM generate_series(0,34) n CROSS JOIN (VALUES('synthesize'),('align')) f(phase) WHERE NOT EXISTS(SELECT 1 FROM dubbing_units u WHERE u.job_id='955d0ec1fa2ba59703cd6d166046e6af' AND u.ordinal=n AND u.phase=f.phase AND u.checkpoint->>'acknowledged'='true'))
 THEN 1 ELSE 0 END;
SQL
)
[ "$check" = 1 ] || { echo 'restored snapshot validation failed' >&2; exit 1; }
PGOPTIONS="-c search_path=$schema -c default_transaction_read_only=on" psql -X -At -v ON_ERROR_STOP=1 -h 127.0.0.1 -U qualification -d qualification > /coord/restore-checkpoints.json <<'SQL'
SELECT json_build_object('job',json_build_object('id',d.id,'owner',d.owner_id,'project',d.project_id,'voice',d.voice_id,'quality',d.quality,'recipe',d.recipe,'version',d.source_version,'generation',d.generation,'paragraph_count',jsonb_array_length(d.input->'paragraphs')),
 'recovery',json_build_object('ordinal',r.retry_ordinal,'phase',r.retry_phase,'token',r.retry_token,'original_pin',r.original_pin),
 'pin',p.key,
 'historical_pins',(SELECT json_agg(sp.key ORDER BY sp.key) FROM source_pin_operations sp WHERE sp.job_id=d.id AND sp.owner_id=d.owner_id AND sp.project_id=d.project_id AND sp.source_version=d.source_version AND sp.generation=d.generation AND sp.media='137c057111f14904aba9086d91713665.mp4' AND sp.size=315186658 AND sp.sha256='81eb39de20e5bd422be10f984a70e620f6b59fa12a65191c8243f9f35b8d54fa' AND sp.state IN ('committed','retired')),
 'memory_retries',(SELECT COALESCE(json_agg(json_build_object('ordinal',m.ordinal,'phase',m.phase,'token',m.retry_token)),'[]'::json) FROM (SELECT DISTINCT ON (ordinal,phase) ordinal,phase,retry_token FROM dubbing_memory_retries WHERE job_id=d.id ORDER BY ordinal,phase,attempt DESC) m),
 'exit1_remote',(SELECT r.remote_id FROM dubbing_exit1_private_retries r WHERE r.job_id=d.id AND r.ordinal=71 AND r.phase='synthesize' AND r.pin_id=p.key AND r.reason='exit_code_1_operator_attested'),
 'memory_remote',(SELECT m.remote_id FROM dubbing_memory_retries m WHERE m.job_id=d.id AND m.ordinal=39 AND m.phase='synthesize' ORDER BY m.attempt DESC LIMIT 1),
 'units',(SELECT json_agg(json_build_object('ordinal',u.ordinal,'phase',u.phase,'checkpoint',u.checkpoint) ORDER BY u.ordinal,CASE WHEN u.phase='synthesize' THEN 0 ELSE 1 END) FROM dubbing_units u WHERE u.job_id=d.id))
FROM dubbing_jobs d JOIN dubbing_recoveries r ON r.job_id=d.id JOIN source_pin_operations p ON p.job_id=d.id AND p.state='committed' WHERE d.id='955d0ec1fa2ba59703cd6d166046e6af';
SQL
touch /coord/seeded
echo 'PASS_EXIT1_142_DB_SESSION_PIN; no rows or markers created'
