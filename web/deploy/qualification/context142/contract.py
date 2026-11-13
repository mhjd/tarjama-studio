"""Fixed, private two-unit qualification. No cluster or model calls on import."""
import hashlib
import json
import re

NAMESPACE = 'tts-long-13806e73'
POD = 'context142'
SCHEMA = 'test_0854aafda71fef1cbda41f5ae1221908'
JOB = '955d0ec1fa2ba59703cd6d166046e6af'
OWNER = 'b8c904f88e9ee1ae6d21bdd19a688368'
PROJECT = '9576d4fbe4eb7521b2c1f8644d79b944'
MEDIA = '137c057111f14904aba9086d91713665.mp4'
SOURCE_SHA = '81eb39de20e5bd422be10f984a70e620f6b59fa12a65191c8243f9f35b8d54fa'
SOURCE_SIZE = 315186658
WORKER_REF = 'preview.local/atelier/dubbing-worker-context@sha256:961186a7eb01c626f7f130169524204f784f16774b65f43204bb3fe68f845c0d'
IMAGE_CONFIG = 'sha256:a63cf23337a019204c16d718a8753e2988cdabf4aa1df809c462679b848337f4'
IMAGE_INDEX = 'sha256:8253f663b6805947320042df60017c880f63708d0210309649891b13b25f244c'
BINARY_SHA = '77df31659d37834740824f2520adec3855e68b254ea63e7885007ca803fa0cc8'
RUNNER_SHA = '5cb8ecab6cea1e3c849868de4108629739da81693721a0d4d322d8f93c3ffea5'
COPY_ROOT = '/srv/vps-storage/tts-release-build-20261105/tts-long-13806e73'
POSTGRES = 'docker.io/library/postgres@sha256:18cfe3ef5e6815560c98237d6216d1e5119702fb0f3894c8785dd58b8bbe5d73'
POSTGRES_CONFIG = 'sha256:1bea307dfb3ee30541a7acf7de14b58bcd6948da98e5d31a04c627c4d35ec64b'
MIGRATIONS = '''001_initial.sql 002_isolated_media.sql 003_openrouter.sql 004_text_attempts.sql 005_oidc_sessions.sql 006_personalization.sql 007_dubbing.sql 008_dubbing_windows.sql 009_dubbing_operations.sql 010_source_pins.sql 011_dubbing_vad.sql 012_dubbing_publications.sql 013_direct_submissions.sql 014_dubbing_source_audio.sql 015_dubbing_composed_audio.sql 016_dubbing_audio_batches.sql 017_dubbing_audio_handoffs.sql 018_dubbing_recovery.sql 019_dubbing_memory_retries.sql 020_dubbing_memory_wait.sql 021_dubbing_capacity_wait.sql 022_dubbing_qwen_failure_diagnostics.sql 023_dubbing_exit1_private_retry.sql 024_dubbing_second_private_retry.sql 025_dubbing_context_trees.sql 026_dubbing_context_failures.sql'''.split()


def digest(value):
    return hashlib.sha256(json.dumps(value, sort_keys=True, separators=(',', ':'), ensure_ascii=False).encode()).hexdigest()


def worker_ref(value):
    # The administrator proved the imported OCI reference AND its CRI config.
    # Docker's reported 8253 index must never be compared as a CRI config.
    if value != WORKER_REF:
        raise ValueError('immutable private OCI reference required')
    return value


def validate(snapshot, count=None, require_context=True):
    if snapshot['database'] != 'qualification' or snapshot['schema'] != SCHEMA or snapshot['counts'] != [1, 1, 1, 1] or not snapshot['only_schema']:
        raise ValueError('not the isolated private copy')
    migrations = snapshot['migrations']
    if sorted(migrations) != MIGRATIONS[:len(migrations)] or len(migrations) not in ({26} if require_context else {23, 24, 25, 26}):
        raise ValueError('migration inventory differs')
    if snapshot['context_tables'] != [len(migrations) >= 25, len(migrations) >= 26]:
        raise ValueError('migration tables differ from inventory')
    if snapshot['second_table'] != (len(migrations) >= 24):
        raise ValueError('second retry table differs from inventory')
    j = snapshot['checkpoints']['job']
    if (j['id'], j['owner'], j['project'], j['version'], j['generation'], j['voice']) != (JOB, OWNER, PROJECT, 1, 1, '4482'):
        raise ValueError('job identity differs')
    if snapshot['media'] != {'name': MEDIA, 'generation': 1, 'size': SOURCE_SIZE, 'sha256': SOURCE_SHA} or not snapshot['identity_matches'] or not snapshot['original_ready']:
        raise ValueError('source or original export differs')
    if snapshot['state'] not in ('failed', 'queued') or not snapshot['idle'] or snapshot['pending_media'] or snapshot['memory_wait']:
        raise ValueError('job not safely idle')
    units = snapshot['checkpoints']['units']
    if len(units) not in (142, 143, 144) or (count is not None and len(units) != count):
        raise ValueError('checkpoint count differs')
    for i, u in enumerate(units):
        if (u['ordinal'], u['phase'], u['checkpoint'].get('acknowledged')) != (i // 2, ('synthesize', 'align')[i % 2], True):
            raise ValueError('checkpoint order or ACK differs')
    if len(snapshot['protected']) != 1:
        raise ValueError('unacknowledged failed operation not uniquely identified')
    old = snapshot['protected'][0]
    if old['retired'] or old['ack'] or not old['diagnostic_matches'] or old['category'] not in ('unknown', 'unavailable') or not re.fullmatch('[a-f0-9]{32}', old['remote_id']):
        raise ValueError('unknown diagnostic not preserved')
    if snapshot['state'] == 'queued' and (not snapshot['second_prepared'] or not snapshot['due']):
        raise ValueError('queued job lacks auditable recovery')
    return digest({'job': j, 'input': snapshot['input_sha'], 'original': snapshot['original_id'], 'units': units[:142], 'protected': old})


def inventory_sql():
    return "SELECT json_build_object('database',current_database(),'schema',current_schema(),'migrations',(SELECT json_agg(name ORDER BY name) FROM schema_migrations),'second_table',to_regclass('dubbing_second_private_retries') IS NOT NULL,'context_tables',json_build_array(to_regclass('dubbing_context_trees') IS NOT NULL,to_regclass('dubbing_context_failures') IS NOT NULL));"


def validate_inventory(value):
    names = value['migrations']
    if value['database'] != 'qualification' or value['schema'] != SCHEMA or len(names) not in (23, 24, 25, 26) or sorted(names) != MIGRATIONS[:len(names)]:
        raise ValueError('unsupported private migration inventory')
    if value['second_table'] != (len(names) >= 24) or value['context_tables'] != [len(names) >= 25, len(names) >= 26]:
        raise ValueError('partial private migration state')
    return value['second_table']


def snapshot_sql(has_second=True):
    # No session, CSRF, transcript or encryption material is selected. Retry
    # identities are passed privately to the file checker, never printed.
    second_prepared = "EXISTS(SELECT 1 FROM dubbing_second_private_retries r JOIN source_pin_operations sp ON sp.key=r.pin_id WHERE r.job_id=d.id AND r.ordinal=71 AND r.phase='synthesize' AND r.reason='operator_review_unacknowledged' AND sp.state='committed' AND r.retry_token=btrim(pg_read_file('/intent/retry-token'),E' \\t\\n\\r') AND r.pin_id=btrim(pg_read_file('/intent/pin-id'),E' \\t\\n\\r'))" if has_second else 'false'
    protected = "(o.key IN (SELECT old_key FROM dubbing_second_private_retries WHERE job_id=d.id) OR (NOT EXISTS(SELECT 1 FROM dubbing_second_private_retries WHERE job_id=d.id) AND NOT o.retired))" if has_second else 'NOT o.retired'
    second_retries = 'UNION ALL SELECT ordinal,phase,retry_token,created_at,2 priority FROM dubbing_second_private_retries WHERE job_id=d.id' if has_second else ''
    return f"""SELECT json_build_object(
 'database',current_database(),'schema',current_schema(),
 'only_schema',NOT EXISTS(SELECT 1 FROM information_schema.tables WHERE table_schema NOT IN ('pg_catalog','information_schema','{SCHEMA}') AND table_schema NOT LIKE 'pg_%'),
 'counts',json_build_array((SELECT count(*) FROM users),(SELECT count(*) FROM projects),(SELECT count(*) FROM jobs),(SELECT count(*) FROM dubbing_jobs)),
 'migrations',(SELECT json_agg(name ORDER BY name) FROM schema_migrations),
 'context_tables',json_build_array(to_regclass('dubbing_context_trees') IS NOT NULL,to_regclass('dubbing_context_failures') IS NOT NULL),
 'second_table',to_regclass('dubbing_second_private_retries') IS NOT NULL,
 'state',d.state,'idle',d.lease='' AND d.lease_until IS NULL,'due',d.next_attempt_at<=now(),
 'input_sha',md5(d.input::text),'original_id',d.original_job,
 'original_ready',EXISTS(SELECT 1 FROM jobs o WHERE o.id=d.original_job AND o.owner_id=d.owner_id AND o.project_id=d.project_id AND o.source_version=1 AND o.generation=1 AND o.state='succeeded'),
 'pending_media',EXISTS(SELECT 1 FROM media_operations mo WHERE mo.job_id=d.original_job AND NOT mo.retired),
 'memory_wait',EXISTS(SELECT 1 FROM dubbing_memory_waits mw WHERE mw.job_id=d.id),
 'media',p.document->'media_identity',
 'identity_matches',p.document->>'media'='{MEDIA}' AND p.document->>'version'='1' AND p.document->>'generation'='1' AND p.document->'media_identity'=d.input#>'{{project,media_identity}}',
 'second_prepared',{second_prepared},
 'protected',COALESCE((SELECT json_agg(json_build_object('remote_id',o.remote_id,'key',o.key,'retired',o.retired,'category',COALESCE(q.category,'unavailable'),'ack',COALESCE(q.ack_confirmed,false),'diagnostic_matches',q.remote_id IS NULL OR q.remote_id=o.remote_id)) FROM dubbing_operations o LEFT JOIN dubbing_qwen_failure_diagnostics q ON q.operation_key=o.key WHERE o.job_id=d.id AND o.ordinal=71 AND o.phase='synthesize' AND {protected}), '[]'::json),
 'pins',COALESCE((SELECT json_agg(json_build_object('id',sp.key,'state',sp.state,'owner',sp.owner_id,'project',sp.project_id,'media',sp.media,'generation',sp.generation,'version',sp.source_version,'size',sp.size,'sha256',sp.sha256)) FROM source_pin_operations sp WHERE sp.job_id=d.id AND sp.state='committed'),'[]'::json),
 'checkpoints',json_build_object(
  'job',json_build_object('id',d.id,'owner',d.owner_id,'project',d.project_id,'voice',d.voice_id,'quality',d.quality,'recipe',d.recipe,'version',d.source_version,'generation',d.generation,'paragraph_count',jsonb_array_length(d.input->'paragraphs')),
  'recovery',json_build_object('ordinal',r.retry_ordinal,'phase',r.retry_phase,'token',r.retry_token,'original_pin',r.original_pin),
  'pin',COALESCE((SELECT key FROM source_pin_operations WHERE job_id=d.id AND state='committed' LIMIT 1),r.original_pin),
  'historical_pins',(SELECT json_agg(key ORDER BY key) FROM source_pin_operations WHERE job_id=d.id AND owner_id=d.owner_id AND project_id=d.project_id AND source_version=1 AND generation=1 AND media='{MEDIA}' AND size={SOURCE_SIZE} AND sha256='{SOURCE_SHA}' AND state IN ('retired','committed')),
  'memory_retries',COALESCE((SELECT json_agg(json_build_object('ordinal',ordinal,'phase',phase,'token',retry_token)) FROM (SELECT DISTINCT ON(ordinal,phase) ordinal,phase,retry_token FROM (
    SELECT ordinal,phase,retry_token,created_at,1 priority FROM dubbing_memory_retries WHERE job_id=d.id
    UNION ALL SELECT ordinal,phase,retry_token,created_at,0 priority FROM dubbing_exit1_private_retries WHERE job_id=d.id
    {second_retries}
  ) a ORDER BY ordinal,phase,priority DESC,created_at DESC) b),'[]'::json),
  'units',(SELECT json_agg(json_build_object('ordinal',ordinal,'phase',phase,'checkpoint',checkpoint) ORDER BY ordinal,CASE phase WHEN 'synthesize' THEN 0 ELSE 1 END) FROM dubbing_units WHERE job_id=d.id)))
 FROM dubbing_jobs d JOIN projects p ON p.id=d.project_id AND p.owner_id=d.owner_id JOIN dubbing_recoveries r ON r.job_id=d.id WHERE d.id='{JOB}';"""
