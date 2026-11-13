"""Read-only decisions for one 91-paragraph job. Never mutates the trial gate."""
import copy
from pathlib import Path
import re
import sys

sys.path.append(str(Path(__file__).resolve().parent.parent / 'context142'))
sys.path.append('/context-code')
import contract as c

ROOT_FLOOR = 10 * 1024**3
ANNEX_FLOOR = 12 * 1024**3
MEDIA_FLOOR = 43 * 1024**3 // 4
MEMORY_FLOOR = 7 * 1024**3 // 2
MEMORY_ADMISSION = 15 * 1024**3 // 2


def validate(s, extra):
    units = s['checkpoints']['units']
    n = len(units)
    if not 144 <= n <= 183 or s['checkpoints']['job']['paragraph_count'] != 91:
        raise ValueError('91 paragraphs and 144..183 units required')
    if s['checkpoints']['job']['recipe'] not in ('qwen-base17-q4-fr03-whisper-base-s1-direct-v1', 'qwen-base17-q4-fr03-whisper-base-s1-direct-v2'):
        raise ValueError('direct recipe required')
    # Reuse the fixed identity/migration/unknown-diagnostic checks, not the
    # short trial's count/state gate. Actual lifecycle is checked below.
    identity = copy.deepcopy(s)
    identity['checkpoints']['units'] = units[:144]
    identity.update(state='failed', idle=True, memory_wait=False)
    c.validate(identity)
    if s['state'] not in ('queued', 'running', 'succeeded'):
        raise ValueError('cancelled/failed/stale job: preserve evidence, no retry')
    if s['state'] in ('queued', 'succeeded') and not s['idle']:
        raise ValueError('unexpected lease')
    if n <= 182:
        if s['state'] == 'succeeded' or (len(s['pins']) != 1 and not (s['memory_wait'] and not s['pins'])):
            raise ValueError('source/recovery not ready')
    elif s['state'] != 'succeeded':
        raise ValueError('publication state differs')
    for i, unit in enumerate(units):
        expected = (i // 2, ('synthesize', 'align')[i % 2]) if i < 182 else (91, 'assemble')
        if (unit['ordinal'], unit['phase']) != expected:
            raise ValueError('unit order differs')
        cp = unit['checkpoint']
        if not re.fullmatch('[a-f0-9]{64}', cp.get('artifact_sha256', '')):
            raise ValueError('artifact identity missing')
        if i < 144 and cp.get('acknowledged') is not True:
            raise ValueError('baseline ACK changed')
    if n == 183:
        publications = extra['publications']
        cp = units[-1]['checkpoint']
        if len(publications) != 1:
            raise ValueError('one publication required')
        pub = publications[0]
        if pub['state'] != 'committed' or pub['remote'] != cp['remote_id'] or pub['sha256'] != cp['artifact_sha256'] or pub['version'] != 1 or pub['generation'] != 1 or pub['source_sha256'] != c.SOURCE_SHA or not 0 < pub['size'] <= 8 * 1024**3:
            raise ValueError('publication fence differs')
    if any(not re.fullmatch('[a-f0-9]{32}', extra.get(key, '')) for key in ('original_row_sha', 'prefix144_rows_sha')):
        raise ValueError('original/144-row fingerprint absent')
    return c.digest({'job': s['checkpoints']['job'], 'input': s['input_sha'], 'original': s['original_id'],
                     'units': units[:144], 'protected': s['protected'], 'source': c.SOURCE_SHA,
                     'original_row_sha': extra['original_row_sha'], 'prefix144_rows_sha': extra['prefix144_rows_sha']})


def decision(s, extra):
    validate(s, extra)
    n = len(s['checkpoints']['units'])
    if n == 183:
        if extra['publications'][0]['acknowledged'] and s['checkpoints']['units'][-1]['checkpoint'].get('acknowledged'):
            return 'done'
        return 'reconcile'
    if s['state'] == 'running' and not extra['lease_expired']:
        return 'wait_lease'
    if s['memory_wait'] or not s['due']:
        # Once must reconcile memory after its backoff; no raw DB writes.
        return 'reconcile_memory' if extra['memory_due'] else 'wait_backoff'
    return 'assemble' if n == 182 else ('synthesize' if n % 2 == 0 else 'align')


def phase_floor(phase):
    return MEDIA_FLOOR if phase in ('assemble', 'align', 'reconcile') else ANNEX_FLOOR


def critical(resources, phase='synthesize'):
    return resources['root'] < ROOT_FLOOR or resources['annex'] < phase_floor(phase) or resources['memory'] < MEMORY_FLOOR


def required_free(phase, peak_additional=0):
    # Small units cover bounded broker/local staging. Render peak is supplied
    # by the administrator after all takes, not guessed from the 1 GiB MP4 cap.
    peak = peak_additional if phase == 'assemble' else 128 * 1024**2
    return phase_floor(phase) + peak + 128 * 1024**2


def admitted(resources, required_annex=None, phase='synthesize'):
    need = required_free(phase) if required_annex is None else max(required_annex, required_free(phase))
    return not critical(resources, phase) and resources['root'] >= ROOT_FLOOR + 128 * 1024**2 and resources['memory'] >= MEMORY_ADMISSION and resources['annex'] >= need


def render_request(s, extra, prefix):
    validate(s, extra)
    claimable = (s['state'] == 'queued' and s['idle']) or (s['state'] == 'running' and extra['lease_expired'])
    if len(s['checkpoints']['units']) != 182 or not claimable:
        raise ValueError('render requires all 91 complete pairs')
    return {'version': 1, 'namespace': c.NAMESPACE, 'job': c.JOB, 'source_sha256': c.SOURCE_SHA,
            'prefix144_sha256': prefix, 'completed182_sha256': c.digest(s['checkpoints']['units']),
            'input_sha': s['input_sha'], 'worker_config': c.IMAGE_CONFIG,
            'audio_ms': sum(u['checkpoint'].get('audio_ms', 0) for u in s['checkpoints']['units'] if u['phase'] == 'synthesize'),
            'profiles': ['tarjama-source-window-test-v1', 'tarjama-onepass-tar-test-v1', 'tarjama-tts-vad-long-test-v1',
                         'tarjama-direct-stream-sync-v2' if s['checkpoints']['job']['recipe'].endswith('-v2') else 'tarjama-direct-stream-large-test-v1']}


def approved(approval, request, now):
    if type(approval.get('expires_unix')) is not int or type(approval.get('peak_additional_bytes')) is not int:
        return False
    if approval.get('request') != request or approval.get('version') != 1 or not now < approval['expires_unix'] <= now + 24 * 3600:
        return False
    return approval.get('profiles_reserved') is True and approval.get('output_reservation_bytes') == 1024**3 and approval['peak_additional_bytes'] >= 1024**3


def extra_sql():
    return f"""SELECT json_build_object('lease_expired',d.state='running' AND d.lease_until<now(),
 'original_row_sha',(SELECT md5(to_jsonb(o)::text) FROM jobs o WHERE o.id=d.original_job),
 'prefix144_rows_sha',(SELECT md5(string_agg(to_jsonb(u)::text,',' ORDER BY u.ordinal,CASE u.phase WHEN 'synthesize' THEN 0 ELSE 1 END)) FROM dubbing_units u WHERE u.job_id=d.id AND u.ordinal<72),
 'memory_due',d.next_attempt_at<=now() AND EXISTS(SELECT 1 FROM dubbing_memory_waits w WHERE w.job_id=d.id),
 'publications',COALESCE((SELECT json_agg(json_build_object('remote',p.remote_job_id,'sha256',p.output_sha256,'size',p.output_size,'state',p.state,'acknowledged',p.acknowledged,'version',p.source_version,'generation',p.generation,'source_sha256',p.source_sha256)) FROM dubbing_publications p WHERE p.dubbing_job_id=d.id AND p.owner_id=d.owner_id AND p.project_id=d.project_id),'[]'::json)) FROM dubbing_jobs d WHERE d.id='{c.JOB}';"""
