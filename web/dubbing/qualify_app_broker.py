"""Private, resumable local broker qualification; no provider keys or cloud calls.

Each operation uses a stable idempotency key, has the broker's 15-minute cap,
records its id before uploading inputs, verifies all outputs before ACK, and
cancels a running operation on interruption. State and audio remain private.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import signal
import ssl
import sys
import time
import urllib.error
import urllib.request
import uuid
import wave

BASE = 'https://127.0.0.1:40004'


def sha(data):
    return hashlib.sha256(data).hexdigest()


def write_private(path, data):
    temp = path.with_name(path.name + '.partial')
    with temp.open('wb') as handle:
        os.chmod(temp, 0o600)
        handle.write(data)
        handle.flush()
        os.fsync(handle.fileno())
    temp.replace(path)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--directory', required=True, type=Path)
    parser.add_argument('--voice', action='append', choices=['4482','1770','6318'])
    args = parser.parse_args()
    base = args.directory.resolve()
    credential_dir = Path('/run/vps-tts-test-client')
    token = (credential_dir/'token').read_text().strip()
    tls = ssl.create_default_context(cafile=str(credential_dir/'server.crt'))
    tls.minimum_version = ssl.TLSVersion.TLSv1_3
    tls.load_cert_chain(str(credential_dir/'client.crt'), str(credential_dir/'client.key'))
    class NoRedirect(urllib.request.HTTPRedirectHandler):
        def redirect_request(self, req, fp, code, msg, headers, newurl):
            return None
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), urllib.request.HTTPSHandler(context=tls), NoRedirect())
    voice_files = {
        '4482': '4482_3103_000063-0001_enhanced.wav',
        '1770': '1770_1028_000036-0002_enhanced.wav',
        '6318': '6318_7016_000027-0002_enhanced.wav',
    }
    if args.voice:
        if len(set(args.voice)) != len(args.voice):
            raise ValueError('Voix répétée')
        voice_files = {name: voice_files[name] for name in args.voice}
    text = (base / 'text.txt').read_bytes()
    if not text or len(text)>16000 or len(text.decode('utf-8'))>4000:
        raise ValueError('Texte hors limites')
    input_hashes = {'text':sha(text), 'voices':list(voice_files)}
    state_path = base/'state.json'
    if state_path.exists():
        state = json.loads(state_path.read_text())
        if state['input_hashes'] != input_hashes:
            raise ValueError('Les entrées ont changé ; créer une nouvelle campagne')
    else:
        state = {'campaign':uuid.uuid4().hex, 'input_hashes':input_hashes, 'tasks':{}}
    def save():
        write_private(state_path, (json.dumps(state,ensure_ascii=False,indent=2)+'\n').encode())
    save()
    def call(method, path, data=None, headers=None):
        h = dict(headers or {})
        h['Authorization'] = 'Bearer ' + token
        req=urllib.request.Request(BASE+path, data=data, method=method, headers=h)
        with opener.open(req, timeout=30) as response:
            data = response.read(16*1024*1024+1)
            if len(data) > 16*1024*1024:
                raise ValueError('Réponse du courtier trop volumineuse')
            return data
    def obj(method,path,value=None):
        return json.loads(call(method,path,None if value is None else json.dumps(value).encode(),
                               {'Content-Type':'application/json'}))
    profiles=obj('GET','/v1/profiles')
    if not {'tarjama-tts-qwen-v1','tarjama-tts-whisper-v1'}.issubset(profiles):
        raise ValueError('Profils de qualification inattendus')
    active = None
    cancel_on_exit = False
    def interrupt(signum,frame):
        raise KeyboardInterrupt()
    signal.signal(signal.SIGTERM, interrupt)
    signal.signal(signal.SIGINT, interrupt)
    try:
        for voice in voice_files:
            for kind in ('qwen','whisper'):
                task_name=voice+'-'+kind
                task=state['tasks'].setdefault(task_name, {'key':'tarjama-'+state['campaign']+'-'+task_name})
                save()
                if task.get('complete'):
                    for name,meta in task['outputs'].items():
                        if sha((base/(task_name+'-'+name)).read_bytes()) != meta['sha256']:
                            raise ValueError('Empreinte locale différente : '+task_name)
                    print('REPRISE',task_name,'déjà terminé',flush=True)
                    continue
                if kind == 'qwen':
                    profile='tarjama-tts-qwen-v1'; inputs={'text.txt':text}
                else:
                    profile='tarjama-tts-whisper-v1'; inputs={'text.txt':text,'audio.wav':(base/(voice+'-qwen-audio.wav')).read_bytes()}
                if 'id' not in task:
                    job=obj('POST','/v1/jobs',{'key':task['key'],'profile':profile,'params':({'voice_id':voice} if kind=='qwen' else {})})
                    task['id']=job['id'];task['started_wall']=time.time();save()
                path='/v1/jobs/'+task['id'];active=path
                def verify_saved():
                    for output_name,meta in task['outputs'].items():
                        if sha((base/(task_name+'-'+output_name)).read_bytes()) != meta['sha256']:
                            raise ValueError('Résultat local non vérifié')
                try:
                    job=obj('GET',path)
                except urllib.error.HTTPError as e:
                    if e.code==404 and task.get('saved'):
                        verify_saved()
                        task['complete']=True;save();active=None;continue
                    raise
                if task.get('saved'):
                    verify_saved()
                    if job['state'] != 'acknowledged':
                        obj('POST',path+'/ack',{})
                    task['complete']=True;save();active=None;continue
                if job['state'] == 'staging':
                    existing=job.get('inputs') or {}
                    for name,data in inputs.items():
                        if name in existing:
                            if existing[name].get('sha256') != sha(data) or existing[name].get('size') != len(data):
                                raise ValueError('Entrée du courtier différente')
                            continue
                        call('PUT',path+'/inputs/'+name,data,{'Content-Length':str(len(data)),'X-Content-SHA256':sha(data)})
                    obj('POST',path+'/start',{})
                elif job['state'] not in ('queued','running','succeeded'):
                    raise RuntimeError('Opération arrêtée : '+job['state'])
                task['submitted']=True;save()
                print('DÉMARRÉ',task_name,flush=True)
                deadline=time.monotonic()+900
                while True:
                    job=obj('GET',path)
                    status=job['state']
                    if status in ('failed','cancelled','expired'):
                        try:write_private(base/(task_name+'-diagnostics.json'),call('GET',path+'/diagnostics'))
                        except Exception:pass
                        raise RuntimeError('Opération échouée : '+task_name+' '+status)
                    if status=='succeeded':break
                    if time.monotonic()>deadline:raise TimeoutError('Délai dépassé : '+task_name)
                    time.sleep(3)
                expected_outputs = {'stdout', 'audio.wav', 'manifest.json'} if kind == 'qwen' else {'stdout', 'alignment.json'}
                if set(job['outputs']) != expected_outputs:
                    raise ValueError('Sorties du courtier inattendues')
                task['broker_created']=job.get('created')
                task['broker_finished']=job.get('finished')
                task['outputs']=job['outputs']
                for name,meta in job['outputs'].items():
                    data=call('GET',path+'/outputs/'+name)
                    if len(data)!=meta['size'] or sha(data)!=meta['sha256']:
                        raise ValueError('Empreinte de sortie incorrecte')
                    write_private(base/(task_name+'-'+name),data)
                task['elapsed_seconds']=round(time.time()-task['started_wall'],2)
                if kind=='qwen':
                    with wave.open(str(base/(task_name+'-audio.wav')),'rb') as audio:
                        task['audio_seconds']=round(audio.getnframes()/audio.getframerate(),3)
                if kind=='qwen':
                    manifest=json.loads((base/(task_name+'-manifest.json')).read_text())
                    if manifest['voice_id'] != voice or manifest['audio_sha256'] != task['outputs']['audio.wav']['sha256']:
                        raise ValueError('Manifest de voix incorrect')
                task['saved']=True;save()
                obj('POST',path+'/ack',{});task['complete']=True
                save();active=None
                print('TERMINÉ',task_name,'secondes',task['elapsed_seconds'],flush=True)
    except (KeyboardInterrupt, TimeoutError):
        cancel_on_exit = True
        raise
    finally:
        # A network failure or a client crash must not silently cancel a
        # valid job. Only explicit interruption and the local deadline ask
        # the broker to cancel; other failures retain the id for recovery.
        if active and cancel_on_exit:
            try:
                job=obj('GET',active)
                if job['state'] in ('queued','running','staging'):
                    obj('POST',active+'/cancel',{})
                    until=time.monotonic()+30
                    while time.monotonic()<until:
                        if obj('GET',active)['state'] in ('cancelled','failed','succeeded','expired'):break
                        time.sleep(1)
                    print('ARRÊT',flush=True)
            except Exception:
                print('État du courtier à vérifier avant reprise',file=sys.stderr,flush=True)

if __name__=='__main__':
    main()
