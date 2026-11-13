import copy
import hashlib
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import contract as c
import execute
import manifest
import unit_guard as guard

IMAGE = c.WORKER_REF


def snapshot(count=142, state='queued'):
    pin = 'c' * 32
    units = [{'ordinal': i // 2, 'phase': ('synthesize', 'align')[i % 2], 'checkpoint': {
        'acknowledged': True, 'source_pin_id': pin, 'artifact_sha256': hashlib.sha256(b'synthetic').hexdigest()}} for i in range(count)]
    return {'database': 'qualification', 'schema': c.SCHEMA, 'counts': [1, 1, 1, 1], 'only_schema': True,
            'migrations': c.MIGRATIONS.copy(), 'second_table': True, 'context_tables': [True, True], 'state': state, 'idle': True, 'due': True, 'pending_media': False, 'memory_wait': False,
            'media': {'name': c.MEDIA, 'generation': 1, 'size': c.SOURCE_SIZE, 'sha256': c.SOURCE_SHA},
            'identity_matches': True, 'original_ready': True, 'original_id': 'original', 'input_sha': 'plan-hash', 'second_prepared': state == 'queued',
            'protected': [{'remote_id': 'b' * 32, 'key': 'old-key', 'retired': False, 'category': 'unknown', 'ack': False, 'diagnostic_matches': True}],
            'pins': [{'id': pin, 'state': 'committed', 'owner': c.OWNER, 'project': c.PROJECT, 'media': c.MEDIA, 'version': 1, 'generation': 1, 'size': c.SOURCE_SIZE, 'sha256': c.SOURCE_SHA}],
            'checkpoints': {'job': {'id': c.JOB, 'owner': c.OWNER, 'project': c.PROJECT, 'version': 1, 'generation': 1,
                                    'voice': '4482', 'quality': 'high', 'recipe': 'direct-v1', 'paragraph_count': 91},
                            'recovery': {'ordinal': 34, 'phase': 'synthesize', 'token': 'd' * 32, 'original_pin': pin},
                            'pin': pin, 'historical_pins': [pin], 'memory_retries': [], 'units': units}}


def files(root, data):
    cp = data['checkpoints']
    for i, unit in enumerate(cp['units']):
        j, phase, ordinal = cp['job'], unit['phase'], unit['ordinal']
        domain = 'tarjama-dubbing-v1'
        if (ordinal, phase) == (34, 'synthesize'):
            domain += '/recovery/' + cp['recovery']['token']
        identity = {'Domain': domain, 'Job': j['id'], 'Owner': j['owner'], 'Project': j['project'], 'Voice': j['voice'], 'Quality': j['quality'], 'Recipe': j['recipe'], 'Phase': phase, 'Version': 1, 'Generation': 1, 'Ordinal': ordinal}
        key = 'dub-' + hashlib.sha256(json.dumps(identity, separators=(',', ':')).encode()).hexdigest()
        directory = root / 'checkpoints' / key
        directory.mkdir(parents=True, exist_ok=True)
        path = directory / ('audio.wav' if phase == 'synthesize' else 'alignment.json')
        path.write_bytes(b'synthetic')
    return path


class Context142Tests(unittest.TestCase):
    def test_idle_manifest_and_fixed_environment(self):
        objects = manifest.render(c.NAMESPACE, IMAGE)['items']
        saved = json.loads(Path(__file__).with_name('context142-13806e73.json').read_text())
        self.assertEqual(saved['items'], objects)
        self.assertEqual([o['kind'] for o in objects], ['ConfigMap', 'NetworkPolicy', 'Pod'])
        pod = objects[2]
        recovery, pg = pod['spec']['containers'][1], pod['spec']['containers'][0]
        env = {e['name']: e.get('value') for e in recovery['env']}
        for name, value in {'APP_MODE': 'test', 'TARJAMA_DUBBING_CONTEXT_SPLIT': '1', 'TARJAMA_DUBBING_CONTEXT_RUNNER_SHA256': c.RUNNER_SHA,
                            'TARJAMA_DUBBING_QWEN_PROFILE': 'tarjama-tts-qwen-4cpu-v1', 'TARJAMA_DUBBING_SAFE_PIN_RETIREMENT': '1',
                            'TARJAMA_DUBBING_CANCEL_BY_KEY': '1', 'TARJAMA_DUBBING_RELEASE_ENABLED': '0'}.items():
            self.assertEqual(env[name], value)
        self.assertIn('sleep 21600', recovery['command'][-1])
        self.assertNotIn('dubbing-worker', recovery['command'][-1])
        self.assertIn('unix_socket_directories=/tmp', pg['command'])
        self.assertEqual(next(e['value'] for e in pg['env'] if e['name'] == 'PGHOST'), '/tmp')
        self.assertTrue(next(v for v in recovery['volumeMounts'] if v['name'] == 'delivery')['readOnly'])
        self.assertEqual(objects[1]['spec']['egress'][0]['ports'], [{'protocol': 'TCP', 'port': 40007}])
        for ns in ('atelier', 'tts-long-71a00d81', 'tts-context-other'):
            with self.assertRaises(ValueError): manifest.render(ns, IMAGE)
        with self.assertRaises(ValueError): manifest.render(c.NAMESPACE, 'tarjama-private-context-worker:806e73d')

    def test_pod_rejects_extra_mount_process_and_flags(self):
        original = manifest.render(c.NAMESPACE, IMAGE)['items'][2]
        original['status'] = {'containerStatuses': [{'name': n, 'state': {'running': {}}} for n in ('postgres', 'recovery')]}
        # Kubernetes running timestamps are nonempty in the real receipt.
        for s in original['status']['containerStatuses']: s['state']['running']['startedAt'] = '2026-11-13T00:00:00Z'
        execute.verify_pod(original, original)
        for what in ('flag', 'mount', 'extra', 'command', 'host', 'privileged', 'hook', 'envFrom'):
            pod = copy.deepcopy(original)
            worker = pod['spec']['containers'][1]
            if what == 'flag': worker['env'][1]['value'] = 'production'
            elif what == 'mount': worker['volumeMounts'].append({'name': 'db', 'mountPath': '/host'})
            elif what == 'extra': pod['spec']['containers'].append(copy.deepcopy(worker))
            elif what == 'command': worker['command'] = ['/usr/local/bin/tarjama', 'dubbing-worker']
            elif what == 'privileged': worker['securityContext']['privileged'] = True
            elif what == 'hook': worker['lifecycle'] = {'postStart': {'exec': {'command': ['unreviewed']}}}
            elif what == 'envFrom': worker['envFrom'] = [{'secretRef': {'name': 'unreviewed'}}]
            else: pod['spec']['hostNetwork'] = True
            with self.subTest(what=what), self.assertRaises(ValueError): execute.verify_pod(pod, original)

    def test_config_and_runtime_container_proof(self):
        alias = 'docker.io/library/import@sha256:' + 'd' * 64
        status = {'imageID': alias, 'containerID': 'containerd://' + 'f' * 64}
        image = {'id': c.IMAGE_CONFIG, 'repoDigests': [IMAGE, alias]}
        runtime = {'status': {'id': 'f' * 64}, 'info': {'config': {'image': {'image': c.IMAGE_CONFIG, 'user_specified_image': IMAGE}}}}
        execute.verify_image(status, IMAGE, c.IMAGE_CONFIG, image, runtime)
        for mutation in ('config', 'alias', 'container', 'ref'):
            a, b = copy.deepcopy(image), copy.deepcopy(runtime)
            if mutation == 'config': a['id'] = 'wrong'
            elif mutation == 'alias': a['repoDigests'].remove(alias)
            elif mutation == 'container': b['info']['config']['image']['image'] = 'wrong'
            else: b['info']['config']['image']['user_specified_image'] = 'wrong'
            with self.subTest(mutation=mutation), self.assertRaises(ValueError): execute.verify_image(status, IMAGE, c.IMAGE_CONFIG, a, b)

    def test_refusals_on_database_snapshot(self):
        for field, value in [('database', 'atelier'), ('schema', 'public'), ('counts', [1, 2, 1, 1]), ('state', 'cancelled'), ('idle', False),
                             ('identity_matches', False), ('original_ready', False), ('pending_media', True), ('second_prepared', False)]:
            data = snapshot()
            data[field] = value
            with self.subTest(field=field), self.assertRaises(ValueError): c.validate(data)
        for missing in (18, 19, 20, 21, 22, 23, 24, 25):
            data = snapshot(); data['migrations'].pop(missing)
            with self.assertRaises(ValueError): c.validate(data)
        data = snapshot(); data['migrations'][-1] = '026_wrong.sql'
        with self.assertRaises(ValueError): c.validate(data)
        data = snapshot(); data['context_tables'] = [True, False]
        with self.assertRaises(ValueError): c.validate(data)
        for count in (140, 141, 145, 182):
            with self.assertRaises(ValueError): c.validate(snapshot(count))
        for field, value in [('ack', True), ('retired', True), ('category', 'memory_below_threshold'), ('diagnostic_matches', False)]:
            data = snapshot(); data['protected'][0][field] = value
            with self.assertRaises(ValueError): c.validate(data)

    def test_exactly_one_synthesis_then_one_alignment_and_replay(self):
        self.assertEqual(guard.unit_decision('synth', snapshot()), 'execute')
        self.assertEqual(guard.unit_decision('synth', snapshot(143)), 'already_committed')
        self.assertEqual(guard.unit_decision('align', snapshot(143)), 'execute')
        self.assertEqual(guard.unit_decision('align', snapshot(144)), 'already_committed')
        for action, data in [('synth', snapshot(144)), ('align', snapshot()), ('synth', snapshot(state='failed'))]:
            with self.assertRaises(ValueError): guard.unit_decision(action, data)
        self.assertEqual(guard.command('synth'), ['/usr/local/bin/tarjama', 'dubbing-worker', '--qualification-one-unit'])
        self.assertEqual(guard.command('align'), guard.command('synth'))

    def test_live_receipt_refusals_without_any_POST_or_ACK(self):
        data = snapshot()
        def get(path):
            if '/jobs/' in path: return {'id': 'b' * 32, 'state': 'failed', 'error': 'operation failed', 'outputs': {}}
            return dict(id='c' * 32, owner=c.OWNER, project=c.PROJECT, media=c.MEDIA, generation=1, size=c.SOURCE_SIZE, sha256=c.SOURCE_SHA, stage='committed')
        guard.check_remote(data, get)
        for field, value in [('state', 'acknowledged'), ('outputs', {'audio.wav': {}}), ('id', 'e' * 32)]:
            def wrong(path):
                result = get(path)
                if '/jobs/' in path: result[field] = value
                return result
            with self.assertRaises(ValueError): guard.check_remote(data, wrong)
        def bad_pin(path):
            result = get(path)
            if '/pins/' in path: result['sha256'] = '0' * 64
            return result
        with self.assertRaises(ValueError): guard.check_remote(data, bad_pin)

    def test_142_files_durable_baseline_lost_response_and_tamper(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory); data = snapshot()
            last = files(root, data)
            baseline = guard.seal(data, root)
            self.assertEqual(guard.seal(data, root), baseline)  # replay, no rebaseline
            guard.atomic(root / 'context142-control/synth-intent.json', b'fixed')
            guard.atomic(root / 'context142-control/synth-intent.json', b'fixed')
            with self.assertRaises(ValueError): guard.atomic(root / 'context142-control/synth-intent.json', b'new')
            more = snapshot(143); files(root, more)
            self.assertEqual(guard.seal(more, root), baseline)
            changed = copy.deepcopy(more); changed['input_sha'] = 'new-plan'
            with self.assertRaises(ValueError): guard.seal(changed, root)
            last.write_bytes(b'changed')
            with self.assertRaises(ValueError): guard.seal(data, root)

    def test_migration_inventory_matches_embedded_source(self):
        root = Path(__file__).resolve().parents[3] / 'backend/internal/studio/migrations'
        self.assertEqual(sorted(p.name for p in root.glob('*.sql')), c.MIGRATIONS)
        sql = c.snapshot_sql()
        for secret in ('csrf', 'cookie', 'sessions', 'CREATE', 'UPDATE', 'DELETE'):
            self.assertNotIn(secret, sql)
        self.assertIn("pg_read_file('/intent/retry-token')", sql)
        self.assertIn('priority DESC', sql)

    def test_preflight_migrate_unit_orchestration_and_lost_response(self):
        class FakeK:
            def __init__(self):
                self.data = snapshot(); self.actions = []
            def pg(self, sql):
                if sql == c.inventory_sql():
                    return json.dumps({key: self.data[key] for key in ('database', 'schema', 'migrations', 'second_table', 'context_tables')})
                return json.dumps(self.data)
            def inside(self, action, data):
                self.actions.append(action)
                if action == 'migrate':
                    self.data['migrations'] = c.MIGRATIONS.copy()
                    self.data['second_table'] = True
                    self.data['context_tables'] = [True, True]
                if action == 'synth' and len(self.data['checkpoints']['units']) == 142: self.data = snapshot(143)
                if action == 'align' and len(self.data['checkpoints']['units']) == 143: self.data = snapshot(144)
        with patch.object(execute, 'verify_cluster'), patch.object(execute, 'resources') as resources:
            k = FakeK(); k.data['migrations'] = c.MIGRATIONS[:24]; k.data['context_tables'] = [False, False]
            execute.run(k, 'preflight', IMAGE)
            self.assertEqual(k.actions, ['verify-before-migrate'])
            resources.assert_not_called()
            execute.run(k, 'migrate', IMAGE)
            self.assertEqual(k.actions[-3:], ['verify-before-migrate', 'migrate', 'verify'])
            execute.run(k, 'migrate', IMAGE)
            self.assertEqual(k.actions.count('migrate'), 1)
            with self.assertRaises(ValueError): execute.run(k, 'synth', IMAGE)
            self.assertNotIn('synth', k.actions)
            execute.run(k, 'synth', IMAGE, True)
            self.assertEqual(len(k.data['checkpoints']['units']), 143)
            execute.run(k, 'synth', IMAGE, True)  # DB already committed; guard replays no worker
            self.assertEqual(len(k.data['checkpoints']['units']), 143)
            execute.run(k, 'align', IMAGE, True)
            self.assertEqual(len(k.data['checkpoints']['units']), 144)
            resources.assert_called()
            older = FakeK(); older.data = snapshot(state='failed')
            older.data.update(migrations=c.MIGRATIONS[:23], second_table=False, context_tables=[False, False])
            execute.run(older, 'preflight', IMAGE)
            self.assertEqual(older.actions, ['verify-before-migrate'])
            execute.run(older, 'migrate', IMAGE)
            self.assertEqual(older.data['migrations'], c.MIGRATIONS)
            self.assertNotIn('synth', older.actions)

    def test_recovery_uses_existing_bounded_command_not_SQL_state_edit(self):
        def read(path): return ('a' if path.name == 'retry-token' else 'b') * 32
        with patch.object(Path, 'read_text', read):
            repin, recover = guard.command('repin'), guard.command('recover')
        self.assertEqual(repin[1], 'dubbing-second-repin-qualification')
        self.assertEqual(recover[1], 'dubbing-second-recovery-qualification')
        self.assertEqual(repin[2:5], ['--confirmed-private-copy', '--reviewed-diagnostic-preserved', c.JOB])
        self.assertEqual(repin[-1], 'b' * 32)
        self.assertNotIn('dubbing-worker', repin + recover)
        self.assertEqual(guard.command('migrate'), ['/usr/local/bin/tarjama', 'migrate'])
        with patch.object(Path, 'read_text', lambda _: 'a' * 32):
            with self.assertRaises(ValueError): guard.command('repin')

    def test_migration_023_preflight_does_not_reference_missing_024(self):
        data = snapshot(state='failed')
        data.update(migrations=c.MIGRATIONS[:23], second_table=False, context_tables=[False, False])
        c.validate(data, require_context=False)
        self.assertFalse(c.validate_inventory(data))
        sql = c.snapshot_sql(False)
        self.assertNotIn('FROM dubbing_second_private_retries', sql)
        self.assertNotIn('pg_read_file', sql)
        self.assertIn("'second_prepared',false", sql)
        self.assertIn('FROM dubbing_exit1_private_retries', sql)
        with self.assertRaises(ValueError): c.validate(data)
        data['second_table'] = True
        with self.assertRaises(ValueError): c.validate_inventory(data)

    def test_imported_oci_index_is_not_cri_config(self):
        alias = c.WORKER_REF
        entry = {'imageID': alias, 'containerID': 'containerd://' + 'f' * 64}
        image = {'id': c.IMAGE_CONFIG, 'repoDigests': [alias]}
        container = {'status': {'id': 'f' * 64}, 'info': {'config': {'image': {'image': c.IMAGE_CONFIG, 'user_specified_image': alias}}}}
        execute.verify_image(entry, alias, c.IMAGE_CONFIG, image, container)
        with self.assertRaises(ValueError): execute.verify_image(entry, alias, c.IMAGE_INDEX, image, container)
        with self.assertRaises(ValueError): c.worker_ref('preview.local/atelier/dubbing-worker-context@' + c.IMAGE_INDEX)

    def test_delivery_accepts_only_exact_administrator_qualified_path(self):
        execute.verify_volume_path('delivery', '/srv/vps-storage/tts-dubbing/delivery')
        execute.verify_volume_path('db', c.COPY_ROOT + '/db')
        execute.verify_volume_path('journal', c.COPY_ROOT + '/journal')
        for path in ('/var/lib/vps-tts/test-qualification/delivery', '/srv/vps-storage/tts-dubbing',
                     '/srv/vps-storage/tts-dubbing/state', '/srv/vps-storage/tts-dubbing/delivery/child',
                     '/srv/vps-storage/tts-dubbing-other/delivery', '/srv/vps-storage/applications/atelier/library'):
            with self.subTest(path=path), self.assertRaises(ValueError): execute.verify_volume_path('delivery', path)
        with self.assertRaises(ValueError): execute.verify_volume_path('db', c.COPY_ROOT + '-other/db')

    def test_postgres_uses_proven_canonical_reference_and_config(self):
        self.assertNotIn(':17-alpine', c.POSTGRES)
        pg = manifest.render(c.NAMESPACE, IMAGE)['items'][2]['spec']['containers'][0]
        self.assertEqual(pg['image'], c.POSTGRES)
        entry = {'imageID': c.POSTGRES, 'containerID': 'containerd://' + 'e' * 64}
        image = {'id': c.POSTGRES_CONFIG, 'repoDigests': [c.POSTGRES]}
        container = {'status': {'id': 'e' * 64}, 'info': {'config': {'image': {'image': c.POSTGRES_CONFIG, 'user_specified_image': c.POSTGRES}}}}
        execute.verify_image(entry, c.POSTGRES, c.POSTGRES_CONFIG, image, container)
        bad = copy.deepcopy(image); bad['id'] = 'sha256:' + '0' * 64
        with self.assertRaises(ValueError): execute.verify_image(entry, c.POSTGRES, c.POSTGRES_CONFIG, bad, container)


if __name__ == '__main__': unittest.main()
