import ast
import copy
import json
from pathlib import Path
import tempfile
import time
import unittest
from unittest.mock import patch

import state
import controller
import full_guard
from test_context142 import snapshot as short_snapshot, files

c = state.c


def sample(n=144):
    s = short_snapshot(min(n, 182))
    s['checkpoints']['job']['recipe'] = 'qwen-base17-q4-fr03-whisper-base-s1-direct-v2'
    for u in s['checkpoints']['units']: u['checkpoint']['audio_ms'] = 100
    extra = {'original_row_sha': 'a' * 32, 'prefix144_rows_sha': 'b' * 32, 'lease_expired': False, 'memory_due': False, 'publications': []}
    if n == 183:
        cp = {'artifact_sha256': 'c' * 64, 'remote_id': 'e' * 32, 'acknowledged': True}
        s['checkpoints']['units'].append({'ordinal': 91, 'phase': 'assemble', 'checkpoint': cp})
        s.update(state='succeeded', second_prepared=False, pins=[])
        extra['publications'] = [{'state': 'committed', 'remote': 'e' * 32, 'sha256': 'c' * 64, 'size': 123,
                                  'source_sha256': c.SOURCE_SHA, 'version': 1, 'generation': 1, 'acknowledged': True}]
    return s, extra


class Context144Tests(unittest.TestCase):
    def test_syntax_all_sources(self):
        for p in Path(__file__).parent.glob('*.py'): ast.parse(p.read_text(), filename=str(p))

    def test_91_paragraphs_and_144_baseline_not_182_paragraphs(self):
        s, e = sample(); first = state.validate(s, e)
        self.assertEqual(len(first), 64)
        self.assertEqual(len(e['prefix144_rows_sha']), 32)
        for n in (145, 146, 180, 182, 183):
            more, extra = sample(n)
            self.assertEqual(state.validate(more, extra), first)
        s['checkpoints']['job']['paragraph_count'] = 182
        with self.assertRaises(ValueError): state.validate(s, e)

    def test_no_wrong_job_generation_cancel_or_failed_restart(self):
        for mutation in ('job', 'generation', 'cancelled', 'failed', 'source', 'prefix_ack', 'sql_hash'):
            s, e = sample()
            if mutation == 'job': s['checkpoints']['job']['id'] = 'wrong'
            elif mutation == 'generation': s['checkpoints']['job']['generation'] = 2
            elif mutation in ('cancelled', 'failed'): s['state'] = mutation
            elif mutation == 'source': s['media']['sha256'] = '0' * 64
            elif mutation == 'prefix_ack': s['checkpoints']['units'][0]['checkpoint']['acknowledged'] = False
            else: e['prefix144_rows_sha'] = '0' * 64
            with self.subTest(mutation=mutation), self.assertRaises(ValueError): state.validate(s, e)

    def test_durable_seal_files_and_new_pod_uid(self):
        with tempfile.TemporaryDirectory() as path:
            root = Path(path); control = root / 'control'; control.mkdir()
            s, e = sample(); files(root, s)
            with patch.object(full_guard, 'CONTROL', control), patch.object(full_guard, 'CHECKPOINT_ROOT', root / 'checkpoints'), patch.object(full_guard.short, 'check_remote'):
                prefix = full_guard.baseline(s, e, True)
                e['pod_uid'] = 'new-pod-uid'
                self.assertEqual(full_guard.baseline(s, e), prefix)
                changed = copy.deepcopy(e); changed['original_row_sha'] = 'd' * 32
                with self.assertRaises(ValueError): full_guard.baseline(s, changed)
                s['checkpoints']['units'][0]['checkpoint']['audio_ms'] = 999
                with self.assertRaises(ValueError): full_guard.baseline(s, e)

    def test_replay_next_phase_and_expired_lease(self):
        for n, wanted in ((144, 'synthesize'), (145, 'align'), (182, 'assemble'), (183, 'done')):
            s, e = sample(n); self.assertEqual(state.decision(s, e), wanted)
        s, e = sample(182); s.update(state='running', idle=False)
        self.assertEqual(state.decision(s, e), 'wait_lease')
        e['lease_expired'] = True
        self.assertEqual(state.decision(s, e), 'assemble')
        self.assertEqual(state.render_request(s, e, state.validate(s, e))['job'], c.JOB)
        s, e = sample(); s.update(memory_wait=True, pins=[], second_prepared=False, due=False)
        self.assertEqual(state.decision(s, e), 'wait_backoff')
        e['memory_due'] = True
        self.assertEqual(state.decision(s, e), 'reconcile_memory')

    def test_exact_resource_thresholds_and_reservation_headroom(self):
        healthy = {'root': state.ROOT_FLOOR + 1024**3, 'annex': 13 * 1024**3, 'memory': state.MEMORY_ADMISSION}
        self.assertTrue(state.admitted(healthy))
        low = dict(healthy, annex=11 * 1024**3)
        self.assertTrue(state.critical(low, 'synthesize'))
        self.assertFalse(state.critical(low, 'assemble'))
        self.assertFalse(state.admitted(low, state.required_free('assemble', 1024**3), 'assemble'))
        self.assertEqual(state.MEDIA_FLOOR, int(10.75 * 1024**3))
        for key, value in (('root', state.ROOT_FLOOR - 1), ('memory', state.MEMORY_FLOOR - 1)):
            self.assertTrue(state.critical(dict(healthy, **{key: value})))

    def test_render_approval_exact_182_binding_and_1GiB_output(self):
        s, e = sample(182); prefix = state.validate(s, e)
        request = state.render_request(s, e, prefix)
        now = int(time.time())
        approval = {'version': 1, 'request': request, 'expires_unix': now + 600, 'profiles_reserved': True,
                    'output_reservation_bytes': 1024**3, 'peak_additional_bytes': 2 * 1024**3}
        self.assertTrue(state.approved(approval, request, now))
        for key, value in (('expires_unix', now - 1), ('profiles_reserved', False), ('output_reservation_bytes', 8 * 1024**3), ('peak_additional_bytes', 0)):
            self.assertFalse(state.approved(dict(approval, **{key: value}), request, now))
        changed = copy.deepcopy(request); changed['completed182_sha256'] = 'different'
        self.assertFalse(state.approved(approval, changed, now))
        self.assertIn('tarjama-direct-stream-sync-v2', request['profiles'])

    def test_publication_fence_and_ack_reconciliation(self):
        s, e = sample(183); e['publications'][0]['acknowledged'] = False
        s['checkpoints']['units'][-1]['checkpoint']['acknowledged'] = False
        self.assertEqual(state.decision(s, e), 'reconcile')
        e['publications'][0]['generation'] = 2
        with self.assertRaises(ValueError): state.validate(s, e)

    def test_new_pod_uid_does_not_pin_baseline(self):
        class K:
            def get(self, *_):
                return {'metadata': {'uid': 'new-uid'}, 'spec': {'activeDeadlineSeconds': 21600},
                        'status': {'startTime': '2026-11-13T12:00:00Z'}}
        expected = int(__import__('datetime').datetime.fromisoformat('2026-11-13T18:00:00+00:00').timestamp())
        self.assertEqual(controller.pod_deadline(K(), expected + 3600), expected)

    def host_case(self, start=144, allow_render=True, low=False, stop_after=None):
        temp = tempfile.TemporaryDirectory(); self.addCleanup(temp.cleanup)
        host = Path(temp.name)
        current = [sample(start)]
        prefix = state.validate(*sample())
        controller.write_json(host / 'prefix144.json', {'prefix': prefix})
        calls = []
        healthy = {'root': state.ROOT_FLOOR + 1024**3, 'annex': 20 * 1024**3, 'memory': state.MEMORY_ADMISSION}
        def inside(k, action, s, e, **kw):
            if action == 'unit':
                n = len(s['checkpoints']['units']); calls.append(n)
                current[0] = sample(n + 1)
                if stop_after == n: controller.STOP_REQUESTED = True
                return {'state': 'returned', 'exit_code': 0}
            if action == 'finish': return {'state': 'published', 'output': {'sha256': 'c' * 64}}
            return {'state': 'verified', 'prefix': prefix}
        def approval(_):
            if not allow_render: return None
            s, e = current[0]; r = state.render_request(s, e, prefix)
            return {'version': 1, 'request': r, 'expires_unix': int(time.time()) + 600, 'profiles_reserved': True,
                    'output_reservation_bytes': 1024**3, 'peak_additional_bytes': 2 * 1024**3}
        def sleep(_): controller.STOP_REQUESTED = True
        patches = [patch.object(controller, 'HOST', host), patch.object(controller, 'STOP_REQUESTED', False),
                   patch.object(controller, 'snapshot', lambda _: current[0]), patch.object(controller, 'inside', inside),
                   patch.object(controller.gate, 'verify_cluster'), patch.object(controller, 'disk_pressure_false', return_value=True),
                   patch.object(controller, 'pod_deadline', lambda k, declared: declared), patch.object(controller, 'approval', approval),
                   patch.object(controller, 'host_resources', return_value=dict(healthy, memory=1) if low else healthy), patch.object(controller.time, 'sleep', sleep)]
        for p in patches: p.start(); self.addCleanup(p.stop)
        return host, current, calls

    def test_simulated_39_single_calls_to_export(self):
        host, current, calls = self.host_case()
        result = controller.run(object(), 'test', 18000, int(time.time()) + 21600)
        self.assertEqual(result, 'PASS_PRIVATE144_JOB_PUBLISHED')
        self.assertEqual(calls, list(range(144, 183)))
        self.assertEqual(len(current[0][0]['checkpoints']['units']), 183)
        self.assertTrue((host / 'finished.json').exists())

    def test_no_render_before_reservation(self):
        host, current, calls = self.host_case(start=182, allow_render=False)
        self.assertEqual(controller.run(object(), 'test', 18000, int(time.time()) + 21600), 'PAUSED_BOUNDARY')
        self.assertEqual(calls, [])
        self.assertTrue((host / 'render-request.json').exists())

    def test_resource_wait_without_any_worker_or_cancel(self):
        host, current, calls = self.host_case(low=True)
        self.assertEqual(controller.run(object(), 'test', 18000, int(time.time()) + 21600), 'PAUSED_BOUNDARY')
        self.assertEqual(calls, [])
        self.assertEqual(len(current[0][0]['checkpoints']['units']), 144)

    def test_boundary_stop_after_current_unit(self):
        host, current, calls = self.host_case(stop_after=144)
        self.assertEqual(controller.run(object(), 'test', 18000, int(time.time()) + 21600), 'PAUSED_BOUNDARY')
        self.assertEqual(calls, [144])
        self.assertEqual(len(current[0][0]['checkpoints']['units']), 145)

    def test_global_deadline_cannot_be_reset_by_new_window(self):
        host, current, calls = self.host_case()
        deadline = int(time.time()) + 30
        controller.write_json(host / 'global-deadline.json', {'code': controller.code_identity(), 'deadline': deadline})
        self.assertEqual(controller.run(object(), 'another-window', 18000, int(time.time()) + 21600), 'PAUSED_WALL_BUDGET')
        self.assertEqual(json.loads((host / 'global-deadline.json').read_text())['deadline'], deadline)
        self.assertEqual(calls, [])
        with self.assertRaises(ValueError): controller.run(object(), 'too-long', 28801, int(time.time()) + 90000)

    def test_confirmed_guard_wait_returns_slot_and_waits30(self):
        for reason in ('wait_resources', 'wait_render_approval'):
            with self.subTest(reason=reason):
                host, current, calls = self.host_case()
                controller.write_json(host / 'calls.json', 6)
                def response(k, action, s, e, **kw):
                    self.assertEqual(action, 'unit')
                    return {'state': reason}
                def stop_after_wait(seconds):
                    self.assertEqual(seconds, 30)
                    controller.STOP_REQUESTED = True
                with patch.object(controller, 'inside', response), patch.object(controller.time, 'sleep', stop_after_wait):
                    self.assertEqual(controller.run(object(), 'wait-test', 18000, int(time.time()) + 21600), 'PAUSED_BOUNDARY')
                self.assertEqual(json.loads((host / 'calls.json').read_text()), 6)
                self.assertEqual(len(current[0][0]['checkpoints']['units']), 144)
                self.assertEqual(calls, [])

    def test_lost_guard_response_keeps_conservative_slot(self):
        host, current, calls = self.host_case()
        controller.write_json(host / 'calls.json', 6)
        with patch.object(controller, 'inside', side_effect=ValueError('response lost')):
            with self.assertRaises(ValueError): controller.run(object(), 'lost-test', 18000, int(time.time()) + 21600)
        self.assertEqual(json.loads((host / 'calls.json').read_text()), 7)
        self.assertEqual(len(current[0][0]['checkpoints']['units']), 144)
        self.assertEqual(calls, [])


if __name__ == '__main__': unittest.main()
