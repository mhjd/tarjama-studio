#!/usr/bin/env python3
"""Prepare the fixed private 142-checkpoint copy; never start a worker."""
import argparse
import base64
import hashlib
import json
import os
from pathlib import Path
import re
import secrets
import shutil
import subprocess
import sys
import time
import urllib.parse

import exit1_gate
import execute
import exit1_recovery_manifest as candidate
import manifest

NAMESPACE = candidate.NAMESPACE
COPY_ROOT = Path('/srv/vps-storage/tts-release-build-20261105/tts-long-71a00d81')
MIGRATIONS = Path(__file__).resolve().parents[3] / 'backend/internal/studio/migrations'
HASHES = {'022_dubbing_qwen_failure_diagnostics.sql':'7ad837f63f3d1fe8751a8494b293dba99c99eeff658cca4efae9cd4c3fadda8d', '023_dubbing_exit1_private_retry.sql':'f23addd9a8340e049fc83941018621ab0d3132ebb20425d55df79b6ea0c677ac'}


def migration_sql():
    texts = {}
    for name, digest in HASHES.items():
        data = (MIGRATIONS/name).read_bytes()
        if hashlib.sha256(data).hexdigest() != digest: raise ValueError('migration source differs')
        texts[name] = data.decode('utf-8')
    names = sorted(p.name for p in MIGRATIONS.iterdir() if re.fullmatch(r'0(?:0[1-9]|1[0-9]|2[01])_[a-z0-9_]+\.sql',p.name))
    if len(names) != 21 or len({n[:3] for n in names}) != 21: raise ValueError('migration inventory differs')
    inventory = ','.join("'"+n+"'" for n in names)
    a,b = HASHES
    # The only writes are the two known DDLs and their migration records,
    # atomically under the same advisory lock as the application's migrator.
    return f"""BEGIN;
SELECT pg_advisory_xact_lock(91372610);
DO $guard$
DECLARE a boolean; b boolean;
BEGIN
 IF current_database()<>'qualification' OR current_schema()<>'{manifest.SCHEMA}' THEN RAISE EXCEPTION 'wrong database'; END IF;
 IF EXISTS(SELECT 1 FROM information_schema.tables WHERE table_schema NOT IN ('pg_catalog','information_schema','{manifest.SCHEMA}') AND table_schema NOT LIKE 'pg_%') THEN RAISE EXCEPTION 'unexpected schema'; END IF;
 IF (SELECT count(*) FROM schema_migrations WHERE name IN ({inventory}))<>21 OR EXISTS(SELECT 1 FROM schema_migrations WHERE name NOT IN ({inventory},'{a}','{b}')) THEN RAISE EXCEPTION 'migration inventory differs'; END IF;
 IF (SELECT count(*) FROM users)<>1 OR (SELECT count(*) FROM projects)<>1 OR (SELECT count(*) FROM jobs)<>1 OR (SELECT count(*) FROM dubbing_jobs)<>1 THEN RAISE EXCEPTION 'copy is not isolated'; END IF;
 IF NOT EXISTS(SELECT 1 FROM dubbing_jobs d JOIN projects p ON p.id=d.project_id AND p.owner_id=d.owner_id JOIN jobs o ON o.id=d.original_job WHERE d.id='{candidate.JOB}' AND d.owner_id='b8c904f88e9ee1ae6d21bdd19a688368' AND d.project_id='9576d4fbe4eb7521b2c1f8644d79b944' AND d.source_version=1 AND d.generation=1 AND d.state IN ('failed','queued') AND d.lease='' AND d.lease_until IS NULL AND p.document->>'version'='1' AND p.document->>'generation'='1' AND p.document->>'media'='137c057111f14904aba9086d91713665.mp4' AND p.document->'media_identity'->>'size'='315186658' AND p.document->'media_identity'->>'sha256'='81eb39de20e5bd422be10f984a70e620f6b59fa12a65191c8243f9f35b8d54fa' AND o.state='succeeded' AND o.owner_id=d.owner_id AND o.project_id=d.project_id AND o.source_version=1 AND o.generation=1) THEN RAISE EXCEPTION 'copy identity differs'; END IF;
 IF (SELECT count(*) FROM dubbing_units WHERE job_id='{candidate.JOB}')<>142 OR EXISTS(SELECT 1 FROM generate_series(0,70) n CROSS JOIN (VALUES('synthesize'),('align')) p(phase) WHERE NOT EXISTS(SELECT 1 FROM dubbing_units u WHERE u.job_id='{candidate.JOB}' AND u.ordinal=n AND u.phase=p.phase AND u.checkpoint->>'acknowledged'='true')) THEN RAISE EXCEPTION 'checkpoints differ'; END IF;
 SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE name='{a}'), EXISTS(SELECT 1 FROM schema_migrations WHERE name='{b}') INTO a,b;
 IF (b AND NOT a) OR (a <> (to_regclass('dubbing_qwen_failure_diagnostics') IS NOT NULL)) OR (b <> (to_regclass('dubbing_exit1_private_retries') IS NOT NULL)) THEN RAISE EXCEPTION 'partial migration state'; END IF;
 IF NOT a THEN EXECUTE $m22${texts[a]}$m22$; INSERT INTO schema_migrations(name) VALUES('{a}'); END IF;
 IF NOT b THEN EXECUTE $m23${texts[b]}$m23$; INSERT INTO schema_migrations(name) VALUES('{b}'); END IF;
END $guard$;
COMMIT;
"""


def validate_volume(pvc, pv, copy_root):
    if pvc.get('status',{}).get('phase') != 'Bound': raise ValueError('private PVC is not bound')
    meta=pvc.get('metadata',{}); spec=pv.get('spec',{}); claim=spec.get('claimRef',{})
    if meta.get('namespace')!=NAMESPACE or claim.get('namespace')!=NAMESPACE or claim.get('name')!=meta.get('name') or pvc.get('spec',{}).get('volumeName')!=pv.get('metadata',{}).get('name') or claim.get('uid')!=meta.get('uid'): raise ValueError('PVC/PV identity differs')
    path=spec.get('local',{}).get('path') or spec.get('hostPath',{}).get('path')
    if not isinstance(path,str) or not Path(path).is_absolute(): raise ValueError('private local volume required')
    root=os.path.realpath(copy_root); actual=os.path.realpath(path)
    if actual==root or os.path.commonpath((root,actual))!=root: raise ValueError('volume outside the private copy')
    return actual


def secret_payload():
    values = {key:base64.b64encode((secrets.token_hex(16)+'\n').encode()).decode() for key in ('retry-token','pin-id')}
    return {'apiVersion':'v1','kind':'Secret','metadata':{'name':'long-exit1-recovery','namespace':NAMESPACE},'immutable':True,'type':'Opaque','data':values}


def validate_secret(secret):
    if secret.get('immutable') is not True or secret.get('type','Opaque')!='Opaque' or set(secret.get('data',{}))!={'retry-token','pin-id'}: raise ValueError('existing recovery secret differs')
    try: values=[base64.b64decode(secret['data'][key],validate=True).decode().strip() for key in ('retry-token','pin-id')]
    except (ValueError,UnicodeError,TypeError): raise ValueError('invalid recovery secret') from None
    if values[0]==values[1] or any(not re.fullmatch('[a-f0-9]{32}',x) for x in values): raise ValueError('invalid recovery identity')


class Kubernetes:
    def __init__(self,context): self.base=['k3s','kubectl','--context',context]
    def call(self,args, data=None):
        result=subprocess.run(self.base+args,input=data,text=True,stdout=subprocess.PIPE,stderr=subprocess.PIPE)
        if result.returncode: raise RuntimeError('Kubernetes operation failed: '+ ' '.join(args[:4]))
        return result.stdout
    def get(self,kind,name,namespace=True):
        args=(['-n',NAMESPACE] if namespace else [])+['get',kind,name,'--ignore-not-found','-o','json']
        out=self.call(args).strip(); return json.loads(out) if out else None
    def create(self,obj): self.call(['-n',NAMESPACE,'create','-f','-'],json.dumps(obj))
    def names(self,kind): return {i['metadata']['name'] for i in json.loads(self.call(['-n',NAMESPACE,'get',kind,'-o','json']))['items']}
    def exec_pg(self,sql):
        cmd="export PGPASSWORD=\"$POSTGRES_PASSWORD\"; export PGOPTIONS='-c search_path="+manifest.SCHEMA+"'; exec psql -X -At -v ON_ERROR_STOP=1 -h 127.0.0.1 -U qualification -d qualification"
        return self.call(['-n',NAMESPACE,'exec','-i','long-exit1-recovery','-c','postgres','--','/bin/sh','-c',cmd],sql)
    def gate(self,action,context):
        result=subprocess.run([sys.executable,'-B',str(Path(__file__).with_name('exit1_gate.py')),'--context',context,'--namespace',NAMESPACE,'--action',action],text=True,stdout=subprocess.PIPE,stderr=subprocess.PIPE)
        if result.returncode: raise RuntimeError('recovery gate refused '+action)
        return result.stdout


def ensure_objects(kube, objects):
    for obj in objects:
        kind=obj['kind'].lower(); name=obj['metadata']['name']; current=kube.get(kind,name)
        if current is None: kube.create(obj); continue
        if kind=='configmap' and (current.get('immutable') is not True or current.get('data')!=obj['data']): raise ValueError('existing code differs')
        if kind=='networkpolicy': exit1_gate.verify_policy(current.get('spec',{}),obj['spec'])
        if kind=='pod':
            # The complete pod and runtime image are checked after readiness.
            if current.get('metadata',{}).get('name')!=name: raise ValueError('existing pod differs')


def prepare(kube, context, copy_root, wait_seconds=180):
    if os.path.realpath(copy_root)!=str(COPY_ROOT): raise ValueError('wrong private copy root')
    if shutil.disk_usage('/srv/vps-storage').free < 11*1024**3 + 315186658: raise ValueError('private disk reserve is insufficient for repin')
    ns=kube.get('namespace',NAMESPACE,False)
    if not ns or ns.get('metadata',{}).get('labels',{}).get('pod-security.kubernetes.io/enforce')!='restricted': raise ValueError('private namespace missing or unrestricted')
    for kind,allowed in (('pods',{'long-exit1-recovery'}),('services',set()),('networkpolicies',{'long-exit1-only'})):
        if not kube.names(kind).issubset(allowed): raise ValueError('unexpected private resources')
    paths=[]
    for name in ('long-db','long-journal'):
        pvc=kube.get('pvc',name)
        if not pvc: raise ValueError('private PVC missing')
        pv=kube.get('pv',pvc.get('spec',{}).get('volumeName',''),False)
        if not pv: raise ValueError('private PV missing')
        paths.append(validate_volume(pvc,pv,copy_root))
    if os.path.commonpath(paths) in paths: raise ValueError('private volume paths overlap')
    for name,keys in (('long-app',{'postgres-password','database-url','encryption-key'}),('long-mtls',{'token','server.crt','client.crt','client.key'})):
        obj=kube.get('secret',name)
        if not obj or not keys.issubset(obj.get('data',{})) or (name=='long-app' and obj.get('immutable') is not True): raise ValueError('private prerequisite secret missing')
    app = kube.get('secret','long-app')['data']
    try:
        dsn = urllib.parse.urlsplit(base64.b64decode(app['database-url'],validate=True).decode().strip())
        password = base64.b64decode(app['postgres-password'],validate=True).decode().strip()
        encryption = base64.b64decode(base64.b64decode(app['encryption-key'],validate=True).strip(),validate=True)
        if dsn.scheme not in ('postgres','postgresql') or dsn.hostname!='127.0.0.1' or dsn.username!='qualification' or dsn.path!='/qualification' or urllib.parse.parse_qs(dsn.query).get('search_path')!=[manifest.SCHEMA] or urllib.parse.unquote(dsn.password or '')!=password or not password or len(encryption)!=32: raise ValueError()
    except (ValueError,TypeError,UnicodeError,KeyError): raise ValueError('private database configuration differs') from None
    objects=candidate.render(NAMESPACE)['items']
    existing_policy=kube.get('networkpolicy','long-exit1-only')
    if existing_policy: exit1_gate.verify_policy(existing_policy.get('spec',{}),objects[1]['spec'])
    existing_config=kube.get('configmap','long-exit1-code')
    if existing_config and (existing_config.get('immutable') is not True or existing_config.get('data')!=objects[0]['data']): raise ValueError('existing code differs')
    secret=kube.get('secret','long-exit1-recovery')
    if secret is None:
        kube.create(secret_payload()); secret=kube.get('secret','long-exit1-recovery')
    validate_secret(secret)
    ensure_objects(kube,objects)
    end=time.monotonic()+wait_seconds
    while True:
        pod=kube.get('pod','long-exit1-recovery')
        try: statuses=exit1_gate.verify_pod(pod,objects[2]); break
        except ValueError:
            if time.monotonic()>=end: raise RuntimeError('private pod did not become ready') from None
            time.sleep(2)
    # No SQL write before the actual container image and immutable specs are checked.
    image_status=json.loads(subprocess.check_output(['k3s','crictl','inspecti',candidate.WORKER],text=True))['status']
    def inspect(cid): return json.loads(subprocess.check_output(['k3s','crictl','inspect',cid],text=True))
    execute.verify_runtime_image(statuses['recovery'],candidate.WORKER,exit1_gate.WORKER_CONFIG,image_status,inspect)
    postgres_status=json.loads(subprocess.check_output(['k3s','crictl','inspecti',manifest.POSTGRES],text=True))['status']
    if manifest.POSTGRES not in postgres_status.get('repoDigests',[]): raise ValueError('PostgreSQL image digest unavailable')
    execute.verify_runtime_image(statuses['postgres'],manifest.POSTGRES,postgres_status['id'],postgres_status,inspect)
    config=kube.get('configmap','long-exit1-code'); policy=kube.get('networkpolicy','long-exit1-only')
    if config.get('immutable') is not True or config.get('data')!=objects[0]['data']: raise ValueError('private pod protection differs')
    exit1_gate.verify_policy(policy.get('spec',{}),objects[1]['spec'])
    for kind,allowed in (('pods',{'long-exit1-recovery'}),('services',set()),('networkpolicies',{'long-exit1-only'})):
        if kube.names(kind)!=allowed: raise ValueError('private resources changed before migration')
    kube.exec_pg(migration_sql())
    print('PASS_PRIVATE_MIGRATIONS_001_023',flush=True)
    state=kube.gate('verify',context)
    print('PASS_PRIVATE_STATE_CHECK',flush=True)
    if 'before_retired' in state:
        kube.gate('repin',context); state=kube.gate('verify',context)
        print('PASS_PRIVATE_REPIN_CONFIRMED',flush=True)
    if 'before_pinned' in state:
        kube.gate('recover',context); state=kube.gate('verify',context)
        print('PASS_PRIVATE_RECOVERY_CONFIRMED',flush=True)
    if 'PASS_PRIVATE_EXIT1_PRECHECK prepared' not in state: raise RuntimeError('prepared state not confirmed')
    return 'PASS_PRIVATE_EXIT1_PREPARED_NO_WORKER'


def main():
    parser=argparse.ArgumentParser(description=__doc__);parser.add_argument('--context',required=True);parser.add_argument('--namespace',required=True);parser.add_argument('--copy-root',required=True);args=parser.parse_args()
    if args.namespace!=NAMESPACE: parser.error('wrong private namespace')
    print(prepare(Kubernetes(args.context),args.context,args.copy_root),flush=True)

if __name__=='__main__':
    try: main()
    except (ValueError,RuntimeError,OSError,KeyError,TypeError,json.JSONDecodeError,subprocess.CalledProcessError) as exc:
        print('Private preparation stopped:',str(exc),file=sys.stderr);sys.exit(1)
