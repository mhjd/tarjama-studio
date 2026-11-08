import copy
import base64
import json
from pathlib import Path
import unittest
from unittest.mock import patch
import exit1_recovery_manifest as candidate
import manifest
import prepare_exit1_admin as admin

class FakeKube:
    def __init__(self):
        self.objects={}; self.state='before_retired'; self.events=[]; self.migrations=0
        self.objects['namespace',candidate.NAMESPACE]={'metadata':{'labels':{'pod-security.kubernetes.io/enforce':'restricted'}}}
        for n in ('db','journal'):
            name='long-'+n; pv='pv-'+n
            self.objects['pvc',name]={'metadata':{'name':name,'namespace':candidate.NAMESPACE,'uid':n},'status':{'phase':'Bound'},'spec':{'volumeName':pv}}
            self.objects['pv',pv]={'metadata':{'name':pv},'spec':{'claimRef':{'namespace':candidate.NAMESPACE,'name':name,'uid':n},'local':{'path':str(admin.COPY_ROOT/n)}}}
        self.objects['secret','long-app']={'immutable':True,'data':{'postgres-password':base64.b64encode(b'pw').decode(),'database-url':base64.b64encode(('postgres://qualification:pw@127.0.0.1/qualification?search_path='+manifest.SCHEMA).encode()).decode(),'encryption-key':base64.b64encode(base64.b64encode(b'x'*32)).decode()}}
        self.objects['secret','long-mtls']={'data':dict.fromkeys(('token','server.crt','client.crt','client.key'),'')}
    def get(self,kind,name,namespace=True): return copy.deepcopy(self.objects.get((kind,name)))
    def create(self,obj):
        obj=copy.deepcopy(obj); kind=obj['kind'].lower(); name=obj['metadata']['name']
        if (kind,name) in self.objects: raise AssertionError('overwrite')
        if kind=='pod': obj['status']={'containerStatuses':[{'name':c['name'],'state':{'running':{'startedAt':'t'}},'imageID':c['image']} for c in obj['spec']['containers']]}
        self.objects[kind,name]=obj;self.events.append(('create',kind,name))
    def names(self,kind):
        kind={'pods':'pod','services':'service','networkpolicies':'networkpolicy'}[kind]
        return {n for (k,n) in self.objects if k==kind}
    def exec_pg(self,sql): self.migrations+=1;self.events.append(('migrate',));return ''
    def gate(self,action,context):
        self.events.append(('gate',action))
        if action=='repin': self.state='before_pinned'
        if action=='recover': self.state='prepared'
        return 'PASS_PRIVATE_EXIT1_PRECHECK '+self.state

class PrepareTests(unittest.TestCase):
    def run_prepare(self,k):
        def cri(cmd,**kwargs):
            ref=cmd[-1]
            config=admin.exit1_gate.WORKER_CONFIG if ref==candidate.WORKER else 'sha256:'+'f'*64
            return json.dumps({'status':{'id':config,'repoDigests':[ref]}})
        with patch.object(admin.subprocess,'check_output',side_effect=cri):
            return admin.prepare(k,'private',str(admin.COPY_ROOT),wait_seconds=0)
    def test_idempotent_after_all_steps(self):
        k=FakeKube();self.assertEqual(self.run_prepare(k),'PASS_PRIVATE_EXIT1_PREPARED_NO_WORKER')
        secret=copy.deepcopy(k.objects['secret','long-exit1-recovery'])
        self.assertEqual(self.run_prepare(k),'PASS_PRIVATE_EXIT1_PREPARED_NO_WORKER')
        self.assertEqual(k.objects['secret','long-exit1-recovery'],secret)
        self.assertEqual(k.events.count(('gate','repin')),1);self.assertEqual(k.events.count(('gate','recover')),1)
        self.assertNotIn('worker',str(k.events));self.assertEqual(k.migrations,2)
    def test_lost_response_reuses_identity(self):
        k=FakeKube(); old=k.gate
        def fail(action,ctx):
            result=old(action,ctx)
            if action=='repin': raise RuntimeError('lost response')
            return result
        k.gate=fail
        with self.assertRaises(RuntimeError): self.run_prepare(k)
        secret=copy.deepcopy(k.objects['secret','long-exit1-recovery']);k.gate=old
        self.assertEqual(self.run_prepare(k),'PASS_PRIVATE_EXIT1_PREPARED_NO_WORKER')
        self.assertEqual(k.objects['secret','long-exit1-recovery'],secret)
        self.assertEqual(k.events.count(('gate','repin')),1)
    def test_lost_recovery_response_does_not_create_second_retry(self):
        k=FakeKube(); original=k.gate
        def fail(action,ctx):
            result=original(action,ctx)
            if action=='recover': raise RuntimeError('lost response')
            return result
        k.gate=fail
        with self.assertRaises(RuntimeError): self.run_prepare(k)
        k.gate=original
        self.assertEqual(self.run_prepare(k),'PASS_PRIVATE_EXIT1_PREPARED_NO_WORKER')
        self.assertEqual(k.events.count(('gate','repin')),1)
        self.assertEqual(k.events.count(('gate','recover')),1)

    def test_wrong_volume_and_unrelated_pod_rejected_before_writes(self):
        for mode in ('volume','pod','claim','namespace','dsn','policy'):
            k=FakeKube()
            if mode=='volume': k.objects['pv','pv-db']['spec']['local']['path']='/srv/vps-storage/applications/atelier/library'
            elif mode=='pod': k.objects['pod','unrelated']={}
            elif mode=='claim': k.objects['pv','pv-db']['spec']['claimRef']['uid']='wrong'
            elif mode=='namespace': k.objects['namespace',candidate.NAMESPACE]['metadata']['labels']={}
            elif mode=='dsn': k.objects['secret','long-app']['data']['database-url']=base64.b64encode(b'postgres://u:p@production/production').decode()
            else:
                policy=copy.deepcopy(candidate.render(candidate.NAMESPACE)['items'][1]);policy['spec']['podSelector']={'matchLabels':{'irrelevant':'yes'}};k.objects['networkpolicy','long-exit1-only']=policy
            with self.subTest(mode=mode),self.assertRaises(ValueError): self.run_prepare(k)
            self.assertEqual(k.events,[])
    def test_low_disk_stops_before_writes(self):
        k=FakeKube()
        with patch.object(admin.shutil,'disk_usage') as usage:
            usage.return_value.free=11*1024**3
            with self.assertRaisesRegex(ValueError,'reserve'): self.run_prepare(k)
        self.assertEqual(k.events,[])

    def test_migration_inventory_and_no_credentials_in_output(self):
        sql=admin.migration_sql()
        self.assertIn('pg_advisory_xact_lock(91372610)',sql)
        self.assertIn('BEGIN;',sql); self.assertIn('COMMIT;',sql)
        self.assertEqual(sql.count('INSERT INTO schema_migrations(name)'),2)
        payload=admin.secret_payload();admin.validate_secret(payload)
        self.assertNotIn(payload['data']['retry-token'],repr(FakeKube().events))
        payload['immutable']=False
        with self.assertRaises(ValueError):admin.validate_secret(payload)

if __name__=='__main__': unittest.main()
