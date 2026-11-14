"""One root service, bounded24h, no agent and no repair of an attempted run."""
import argparse, fcntl, hashlib, json, os, re, shlex, subprocess, time
from pathlib import Path
from verify_external import verify

def atomic(p,data):
    t=p.with_suffix('.partial');t.write_text(json.dumps(data,indent=2)+'\n');t.chmod(0o600);t.replace(p)
def main():
    a=argparse.ArgumentParser()
    for x in ('namespace','pod','run-id','journal','library','delivery','control','config','binary','binary-sha','worker-image','decoder-image'):a.add_argument('--'+x,required=True)
    a.add_argument('--kubectl',default='k3s kubectl');o=a.parse_args()
    if os.geteuid()!=0 or o.namespace!='tts-fresh-'+o.run_id[:8] or not re.fullmatch('[a-f0-9]{32}',o.run_id) or '@sha256:' not in o.worker_image:raise ValueError('driver_scope')
    lock=open('/run/lock/tarjama-fresh-pipeline.lock','a');fcntl.flock(lock,fcntl.LOCK_EX|fcntl.LOCK_NB)
    k=shlex.split(o.kubectl);j=Path(o.journal).resolve();deadline=time.monotonic()+86400
    result={'version':1,'run_id':o.run_id,'status':'failed','repair_attempted':False}
    def kubectl(*args,**kw):return subprocess.run(k+list(args),check=True,timeout=30,**kw)
    def pod():return json.loads(kubectl('-n',o.namespace,'get','pod',o.pod,'-o','json',stdout=subprocess.PIPE).stdout)
    try:
        if Path('/usr/local/libexec/vps-fresh-pipeline-20261114/verification/attestation.json').exists():raise ValueError('old_attestation_present')
        p=pod();uid=p['metadata']['uid'];runner=[c for c in p['spec']['containers'] if c['name']=='runner'][0]
        if runner['image']!=o.worker_image or runner.get('imagePullPolicy')!='Never':raise ValueError('worker_image')
        sha=kubectl('-n',o.namespace,'exec',o.pod,'-c','runner','--','sha256sum','/usr/local/bin/tarjama',stdout=subprocess.PIPE).stdout.decode().split()[0]
        if sha!=o.binary_sha:raise ValueError('worker_binary')
        kubectl('-n',o.namespace,'exec',o.pod,'-c','runner','--','tarjama','fresh-pipeline-qualification','preflight','--config-file','/identity/fresh.json',stdout=subprocess.PIPE)
        gate=Path(o.control)/'go'
        if gate.exists():raise ValueError('gate_already_open')
        gate.write_text(o.run_id+'\n');gate.chmod(0o444)
        while True:
            if (j/'report.json').exists():
                current=json.loads((j/'report.json').read_text())
                if current.get('status')=='failed':raise ValueError('native_campaign_failed')
                if current.get('status')=='ready_for_external_verification':break
            if time.monotonic()>deadline:raise TimeoutError('driver_deadline')
            p=pod()
            if p['metadata']['uid']!=uid:raise ValueError('pod_uid_changed')
            statuses=p.get('status',{}).get('containerStatuses',[])
            state=next((c['state'] for c in statuses if c['name']=='runner'),{})
            if 'terminated' in state:
                result['native_exit_code']=state['terminated']['exitCode']
                if result['native_exit_code']!=0:raise ValueError('native_campaign_failed')
                break
            time.sleep(5)
        native=json.loads((j/'report.json').read_text())
        if native.get('status')!='ready_for_external_verification' or native['run_id']!=o.run_id:raise ValueError('native_not_ready')
        proof=verify(json.loads((j/'verification-request.json').read_text()),o.library,o.delivery,o.decoder_image,deadline)
        receipt=Path('/usr/local/libexec/vps-fresh-pipeline-20261114/verification/attestation.json')
        if receipt.exists():raise ValueError('attestation_already_exists')
        atomic(receipt,proof);receipt.chmod(0o444)
        kubectl('-n',o.namespace,'exec',o.pod,'-c','runner','--','tarjama','fresh-pipeline-qualification','attest','--config-file','/identity/fresh.json','--verification-file','/verification/attestation.json',stdout=subprocess.PIPE)
        result['status']='passed'
    except Exception as e:
        # Cause/type are private; never replay a POST/model or reset its budget.
        result['error_type']=type(e).__name__;result['cause']=str(e)[:2048]
        if isinstance(e,subprocess.CalledProcessError):
            result['exit_code']=e.returncode
            result['stderr']=(e.stderr or b'').decode('utf-8','replace')[:8192]
        try:kubectl('-n',o.namespace,'exec',o.pod,'-c','runner','--','tarjama','fresh-pipeline-qualification','finalize','--config-file','/identity/fresh.json',stdout=subprocess.PIPE)
        except Exception:pass
    finally:
        atomic(j/'admin-result.json',result)
    return 0 if result['status']=='passed' else 1
if __name__=='__main__':raise SystemExit(main())
