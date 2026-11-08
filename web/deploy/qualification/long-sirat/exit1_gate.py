#!/usr/bin/env python3
"""Validate the fixed private preparation pod and explicitly repin or requeue."""
import argparse
import json
import re
import subprocess
import exit1_recovery_manifest as candidate
import execute

WORKER_CONFIG = "sha256:e3aecaf09d2c4cd1693a123342e9d91c6bf79eb484dda8786a1c34bed5542291"

# This query never returns tokens, pins, transcript content or credentials.
def db_check_sql():
    return """WITH job AS (SELECT * FROM dubbing_jobs WHERE id='955d0ec1fa2ba59703cd6d166046e6af'), ids AS (SELECT btrim(pg_read_file('/exit1/retry-token'), E' \\t\\n\\r') AS token,btrim(pg_read_file('/exit1/pin-id'), E' \\t\\n\\r') AS pin), ok AS (
 SELECT current_database()='qualification' AND current_schema()='test_0854aafda71fef1cbda41f5ae1221908'
 AND (SELECT count(*) FROM schema_migrations WHERE name IN ('019_dubbing_memory_retries.sql','020_dubbing_memory_wait.sql','021_dubbing_capacity_wait.sql','022_dubbing_qwen_failure_diagnostics.sql','023_dubbing_exit1_private_retry.sql'))=5
 AND (SELECT count(*) FROM users)=1 AND (SELECT count(*) FROM projects)=1 AND (SELECT count(*) FROM dubbing_jobs)=1
 AND EXISTS(SELECT 1 FROM job d JOIN projects p ON p.id=d.project_id AND p.owner_id=d.owner_id JOIN jobs o ON o.id=d.original_job WHERE d.owner_id='b8c904f88e9ee1ae6d21bdd19a688368' AND d.project_id='9576d4fbe4eb7521b2c1f8644d79b944' AND d.source_version=1 AND d.generation=1 AND p.document->>'version'='1' AND p.document->>'generation'='1' AND p.document->>'media'='137c057111f14904aba9086d91713665.mp4' AND p.document->'media_identity'->>'sha256'='81eb39de20e5bd422be10f984a70e620f6b59fa12a65191c8243f9f35b8d54fa' AND p.document->'media_identity'->>'size'='315186658' AND o.state='succeeded' AND o.owner_id=d.owner_id AND o.project_id=d.project_id AND o.source_version=d.source_version AND o.generation=d.generation)
 AND (SELECT count(*) FROM dubbing_units WHERE job_id=(SELECT id FROM job))=142
 AND NOT EXISTS(SELECT 1 FROM generate_series(0,70) n CROSS JOIN (VALUES('synthesize'),('align')) p(phase) WHERE NOT EXISTS(SELECT 1 FROM dubbing_units u WHERE u.job_id=(SELECT id FROM job) AND u.ordinal=n AND u.phase=p.phase AND u.checkpoint->>'acknowledged'='true'))
 AND NOT EXISTS(SELECT 1 FROM dubbing_units WHERE job_id=(SELECT id FROM job) AND checkpoint->>'acknowledged' IS DISTINCT FROM 'true')
 AND EXISTS(SELECT 1 FROM ids WHERE token ~ '^[a-f0-9]{32}$' AND pin ~ '^[a-f0-9]{32}$')
 AND EXISTS(SELECT 1 FROM source_pin_operations s JOIN job d ON d.id=s.job_id WHERE s.owner_id=d.owner_id AND s.project_id=d.project_id AND s.source_version=d.source_version AND s.generation=d.generation AND s.media='137c057111f14904aba9086d91713665.mp4' AND s.size=315186658 AND s.sha256='81eb39de20e5bd422be10f984a70e620f6b59fa12a65191c8243f9f35b8d54fa' AND s.state IN ('retired','committed')) AS value)
 SELECT CASE WHEN NOT (SELECT value FROM ok) THEN 'reject'
 WHEN EXISTS(SELECT 1 FROM job d WHERE d.state='failed' AND d.lease='' AND d.lease_until IS NULL) AND (SELECT count(*) FROM dubbing_exit1_private_retries)=0 AND NOT EXISTS(SELECT 1 FROM source_pin_operations WHERE job_id=(SELECT id FROM job) AND state='committed') THEN 'before_retired'
 WHEN EXISTS(SELECT 1 FROM job d WHERE d.state='failed' AND d.lease='' AND d.lease_until IS NULL) AND (SELECT count(*) FROM dubbing_exit1_private_retries)=0 AND (SELECT count(*) FROM source_pin_operations WHERE job_id=(SELECT id FROM job) AND state='committed')=1 AND EXISTS(SELECT 1 FROM source_pin_operations s,ids WHERE s.job_id=(SELECT id FROM job) AND s.key=ids.pin AND s.state='committed' AND s.sha256='81eb39de20e5bd422be10f984a70e620f6b59fa12a65191c8243f9f35b8d54fa' AND s.size=315186658 AND s.generation=1 AND s.owner_id=(SELECT owner_id FROM job) AND s.project_id=(SELECT project_id FROM job) AND s.source_version=1 AND s.media='137c057111f14904aba9086d91713665.mp4') THEN 'before_pinned'
 WHEN EXISTS(SELECT 1 FROM job d WHERE d.state='queued' AND d.lease='' AND d.lease_until IS NULL) AND (SELECT count(*) FROM dubbing_exit1_private_retries)=1 AND (SELECT count(*) FROM source_pin_operations WHERE job_id=(SELECT id FROM job) AND state='committed')=1 AND EXISTS(SELECT 1 FROM dubbing_exit1_private_retries r JOIN source_pin_operations s ON s.key=r.pin_id,ids WHERE r.job_id=(SELECT id FROM job) AND r.ordinal=71 AND r.phase='synthesize' AND r.retry_token=ids.token AND r.pin_id=ids.pin AND r.reason='exit_code_1_operator_attested' AND s.state='committed' AND s.job_id=r.job_id AND s.sha256='81eb39de20e5bd422be10f984a70e620f6b59fa12a65191c8243f9f35b8d54fa' AND s.size=315186658 AND s.generation=1 AND s.owner_id=(SELECT owner_id FROM job) AND s.project_id=(SELECT project_id FROM job) AND s.source_version=1 AND s.media='137c057111f14904aba9086d91713665.mp4') THEN 'prepared' ELSE 'reject' END"""

def contains(actual,expected):
    if isinstance(expected,dict): return isinstance(actual,dict) and all((k=='readOnly' and v is False and k not in actual) or (k in actual and contains(actual[k],v)) for k,v in expected.items())
    if isinstance(expected,list): return isinstance(actual,list) and len(actual)==len(expected) and all(contains(a,b) for a,b in zip(actual,expected))
    return actual==expected

def verify_policy(actual, expected):
    if actual.get('podSelector') != {} or set(actual.get('policyTypes', [])) != {'Ingress','Egress'} or actual.get('ingress', []) != [] or actual.get('egress', []) != expected['egress']:
        raise ValueError('recovery network policy differs')

def verify_pod(pod,expected):
    actual=pod.get('spec',{}); exp=expected['spec']
    if any(actual.get(k,False) for k in ('hostNetwork','hostPID','hostIPC','shareProcessNamespace')) or actual.get('automountServiceAccountToken') is not False or actual.get('initContainers',[]) or actual.get('ephemeralContainers',[]): raise ValueError('unsafe recovery pod')
    if not contains(actual.get('securityContext',{}),exp['securityContext']): raise ValueError('recovery pod security differs')
    volumes={v['name']:v for v in actual.get('volumes',[])}
    if set(volumes)!={v['name'] for v in exp['volumes']} or not all(contains(volumes[v['name']],v) for v in exp['volumes']): raise ValueError('recovery volumes differ')
    found={c['name']:c for c in actual.get('containers',[])}
    if len(actual.get('containers',[])) != 2 or set(found)!={'postgres','recovery'}: raise ValueError('unexpected recovery containers')
    for want in exp['containers']:
        got=found[want['name']]
        for field in ('image','imagePullPolicy','command','env','volumeMounts','securityContext','resources'):
            if not contains(got.get(field),want.get(field)): raise ValueError('recovery container differs: '+want['name']+'/'+field)
    statuses={s['name']:s for s in pod.get('status',{}).get('containerStatuses',[])}
    if set(statuses)!={'postgres','recovery'} or any(not statuses[n].get('state',{}).get('running') for n in statuses): raise ValueError('recovery containers are not running')
    return statuses

def main():
    parser=argparse.ArgumentParser(description=__doc__);parser.add_argument('--context',required=True);parser.add_argument('--namespace',required=True);parser.add_argument('--action',required=True,choices=('verify','repin','recover'));args=parser.parse_args()
    if args.namespace!=candidate.NAMESPACE: parser.error('wrong private namespace')
    objects=candidate.render(args.namespace)['items']; config,policy,pod=objects
    def call(argv):
        result=subprocess.run(['k3s','kubectl','--context',args.context,'-n',args.namespace,*argv],text=True,stdout=subprocess.PIPE,stderr=subprocess.PIPE)
        if result.returncode: raise RuntimeError('private kubectl check failed')
        return result.stdout
    def get(kind,name): return json.loads(call(['get',kind,name,'-o','json']))
    namespace=json.loads(subprocess.check_output(['k3s','kubectl','--context',args.context,'get','namespace',args.namespace,'-o','json'],text=True))
    if namespace.get('metadata',{}).get('labels',{}).get('pod-security.kubernetes.io/enforce')!='restricted': raise ValueError('namespace is not restricted')
    if get('configmap','long-exit1-code').get('immutable') is not True or get('configmap','long-exit1-code').get('data')!=config['data']: raise ValueError('recovery code differs')
    verify_policy(get('networkpolicy','long-exit1-only').get('spec',{}),policy['spec'])
    for name,keys in (('long-app',{'database-url','encryption-key','postgres-password'}),('long-mtls',{'token','server.crt','client.crt','client.key'}),('long-exit1-recovery',{'retry-token','pin-id'})):
        secret=get('secret',name)
        if name!='long-mtls' and secret.get('immutable') is not True: raise ValueError('recovery secret is mutable')
        if not keys.issubset(secret.get('data',{})): raise ValueError('recovery secret incomplete')
    for kind,allowed in (('pods',{'long-exit1-recovery'}),('services',set()),('networkpolicies',{'long-exit1-only'})):
        items=json.loads(call(['get',kind,'-o','json'])).get('items',[])
        if {x['metadata']['name'] for x in items}!=allowed: raise ValueError('unexpected private resources')
    for name in ('long-db','long-journal'):
        if get('pvc',name).get('status',{}).get('phase') != 'Bound': raise ValueError('private PVC not bound')
    statuses=verify_pod(get('pod','long-exit1-recovery'),pod)
    image_status=json.loads(subprocess.check_output(['k3s','crictl','inspecti',candidate.WORKER],text=True))['status']
    def inspect(cid): return json.loads(subprocess.check_output(['k3s','crictl','inspect',cid],text=True))
    execute.verify_runtime_image(statuses['recovery'],candidate.WORKER,WORKER_CONFIG,image_status,inspect)
    sql=db_check_sql();cmd="export PGPASSWORD=\"$POSTGRES_PASSWORD\"; export PGOPTIONS='-c search_path="+manifest_schema()+" -c default_transaction_read_only=on'; exec psql -X -At -v ON_ERROR_STOP=1 -h 127.0.0.1 -U qualification -d qualification -c \""+sql+"\""
    state=call(['exec','long-exit1-recovery','-c','postgres','--','/bin/sh','-c',cmd]).strip()
    if state not in ('before_retired','before_pinned','prepared'): raise ValueError('private copy or migration checks failed')
    if args.action=='repin' and state!='before_retired': raise ValueError('repin requires retired pin and no retry')
    if args.action=='recover' and state not in ('before_pinned','prepared'): raise ValueError('recovery requires the new committed pin')
    print('PASS_PRIVATE_EXIT1_PRECHECK '+state,flush=True)
    if args.action!='verify':
        result=call(['exec','long-exit1-recovery','-c','recovery','--','python3','-B','/exit1-code/exit1_command.py',args.action]).strip()
        if result!='PASS_PRIVATE_EXIT1_'+args.action.upper()+'_NO_WORKER': raise ValueError('private preparation not confirmed')
        print(result,flush=True)

def manifest_schema(): return 'test_0854aafda71fef1cbda41f5ae1221908'

if __name__=='__main__':
    try: main()
    except (ValueError,RuntimeError,subprocess.CalledProcessError,KeyError,TypeError,json.JSONDecodeError): raise SystemExit('private exit1 preflight refused; inspect preserved bank') from None
