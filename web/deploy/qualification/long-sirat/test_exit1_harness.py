import copy
import unittest
import exit1_command
import exit1_gate
import exit1_session_manifest
import execute
import subprocess
import sys
import exit1_recovery_manifest as candidate

class Exit1HarnessTests(unittest.TestCase):
    def setUp(self):
        self.items = candidate.render(candidate.NAMESPACE)['items']
        self.expected_pod = self.items[2]
        self.pod = copy.deepcopy(self.expected_pod)
        self.pod['status'] = {'containerStatuses': [{'name': n, 'state': {'running': {'startedAt': '2026-11-08T00:00:00Z'}}} for n in ('postgres', 'recovery')]}

    def test_namespace_and_idle_manifest(self):
        with self.assertRaises(ValueError): candidate.render('tts-long-other123')
        self.assertEqual([x['kind'] for x in self.items], ['ConfigMap', 'NetworkPolicy', 'Pod'])
        containers = {x['name']: x for x in self.pod['spec']['containers']}
        self.assertEqual(set(containers), {'postgres', 'recovery'})
        self.assertEqual(containers['recovery']['image'], candidate.WORKER)
        self.assertTrue(containers['recovery']['command'][-1].endswith('exec sleep 7200'))
        self.assertTrue(next(m for m in containers['recovery']['volumeMounts'] if m['name'] == 'journal')['readOnly'])
        exit1_gate.verify_pod(self.pod, self.expected_pod)

    def test_reject_bad_image_and_open_journal(self):
        for mutation in ('image', 'journal', 'extra_container'):
            pod = copy.deepcopy(self.pod)
            recovery = next(c for c in pod['spec']['containers'] if c['name'] == 'recovery')
            if mutation == 'image': recovery['image'] += 'x'
            elif mutation == 'journal': next(m for m in recovery['volumeMounts'] if m['name'] == 'journal')['readOnly'] = False
            else:
                pod['spec']['containers'].append(copy.deepcopy(recovery))
                pod['spec']['containers'][-1]['name'] = 'worker'
            with self.subTest(mutation=mutation), self.assertRaises(ValueError): exit1_gate.verify_pod(pod, self.expected_pod)

    def test_fixed_command_no_worker(self):
        for action in ('repin', 'recover'):
            cmd = exit1_command.command_for(action, 'a'*32, 'b'*32)
            self.assertEqual(cmd[2:5], ['--confirmed-private-copy', '--attest-exit-code-1', candidate.JOB])
            self.assertNotIn('dubbing-worker', cmd)
        for token, pin in (('a'*31, 'b'*32), ('a'*32, '../invalid')):
            with self.assertRaises(ValueError): exit1_command.command_for('repin', token, pin)

    def test_session_pod_is_deny_all_and_read_only_mounts(self):
        objects = exit1_session_manifest.render(candidate.NAMESPACE)['items']
        self.assertEqual([o['kind'] for o in objects], ['ConfigMap','NetworkPolicy','Pod'])
        self.assertEqual(objects[1]['spec']['ingress'], [])
        self.assertEqual(objects[1]['spec']['egress'], [])
        containers = objects[2]['spec']['containers']
        self.assertEqual(len(containers),1)
        self.assertEqual(containers[0]['name'],'postgres')
        mounts = {m['name']: m for m in containers[0]['volumeMounts']}
        for name in ('fixture','pin','job-pin','session','session-code'):
            self.assertTrue(mounts[name]['readOnly'])
        with self.assertRaises(ValueError): exit1_session_manifest.render('tts-long-other123')

    def test_manifest_exit1_images_and_gate(self):
        import manifest
        with self.assertRaises(ValueError): manifest.render('tts-long-other123',resume_existing=True,resume_exit1=True)
        pod=manifest.render(candidate.NAMESPACE,resume_existing=True,resume_exit1=True)['items'][2]
        containers={c['name']:c for c in pod['spec']['containers']}
        self.assertEqual(containers['web']['image'], candidate.WEB)
        self.assertEqual(containers['dubbing-worker']['image'], candidate.WORKER)
        self.assertIn('/coord/workers-enabled',containers['dubbing-worker']['command'][-1])
        self.assertIn(candidate.BINARY_SHA,containers['dubbing-worker']['command'][-1])
        volumes={v['name']:v for v in pod['spec']['volumes']}
        self.assertEqual(volumes['job-pin']['secret']['secretName'],'long-exit1-job-pin-receipt')
        self.assertEqual(volumes['resume-session']['secret']['secretName'],'long-exit1-session')

    def test_preflight_requires_fixed_namespace_and_all_migrations(self):
        for missing in ('019_dubbing_memory_retries.sql', '020_dubbing_memory_wait.sql', '021_dubbing_capacity_wait.sql', '022_dubbing_qwen_failure_diagnostics.sql', '023_dubbing_exit1_private_retry.sql'):
            self.assertIn(missing, execute.migration_check_sql(True))
        self.assertIn('=5',execute.migration_check_sql(True))
        cmd=[sys.executable,'execute.py','--context','unused','--namespace','tts-long-wrong123','--action','preflight','--resume-existing-job','--resume-exit1-142','--migration-db-pod','long-db-preflight']
        result=subprocess.run(cmd,capture_output=True,text=True)
        self.assertNotEqual(result.returncode,0)
        self.assertIn('fixed namespace',result.stderr)
        cmd=[sys.executable,'execute.py','--context','unused','--namespace',candidate.NAMESPACE,'--action','prepare-existing','--resume-existing-job']
        result=subprocess.run(cmd,capture_output=True,text=True)
        self.assertNotEqual(result.returncode,0)
        self.assertIn('requires exit1 mode',result.stderr)

    def test_sql_is_explicit_about_checkpoint_and_pin(self):
        sql = exit1_gate.db_check_sql()
        for clause in ("=142", 'generate_series(0,70)', "'022_dubbing_qwen_failure_diagnostics.sql'", "'023_dubbing_exit1_private_retry.sql'", "s.key=ids.pin", "r.retry_token=ids.token", "s.owner_id=(SELECT owner_id FROM job)", "s.source_version=1", "(SELECT count(*) FROM dubbing_exit1_private_retries)=0", "(SELECT count(*) FROM dubbing_exit1_private_retries)=1"):
            self.assertIn(clause, sql)

if __name__ == '__main__': unittest.main()
