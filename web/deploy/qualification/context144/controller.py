"""Private autonomous continuation, invoked only by the administrator."""
import argparse
import datetime
import fcntl
import hashlib
import json
import os
from pathlib import Path
import re
import signal
import subprocess
import sys
import tempfile
import threading
import time

HERE = Path(__file__).resolve().parent
sys.path.append(str(HERE.parent / 'context142'))
import contract as c
import execute as gate
import state

HOST = Path(c.COPY_ROOT) / 'context144-controller'
POD_CODE = '/journal/context144-control/code'
STOP_REQUESTED = False


class PrivateKubernetes(gate.Kubernetes):
    def call(self, args, data=None, timeout=60):
        # A boundary-stop signal to the controller does not kill kubectl or
        # the in-flight worker. The remote guard owns its emergency deadline.
        p = subprocess.run(self.base + args, input=data, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                           text=True, timeout=timeout, start_new_session=True)
        if p.returncode: raise ValueError('private call refused; preserve pod logs')
        return p.stdout


def write_json(path, value):
    fd, temp = tempfile.mkstemp(dir=path.parent, prefix=path.name + '.')
    try:
        with os.fdopen(fd, 'w') as out:
            json.dump(value, out, sort_keys=True)
            out.flush()
            os.fsync(out.fileno())
        os.replace(temp, path)
        directory = os.open(path.parent, os.O_DIRECTORY)
        try: os.fsync(directory)
        finally: os.close(directory)
    finally:
        if os.path.exists(temp): os.unlink(temp)


def snapshot(k):
    s = gate.read_snapshot(k)
    extra = json.loads(k.pg(state.extra_sql()))
    state.validate(s, extra)
    return s, extra


def install(k):
    files = {name: (HERE / name).read_text() for name in ('state.py', 'full_guard.py')}
    packet = {name: {'sha256': hashlib.sha256(text.encode()).hexdigest(), 'text': text} for name, text in files.items()}
    # Fixed filenames and destination. No arbitrary path/command from JSON.
    program = """import hashlib,json,os,pathlib,sys
p=json.load(sys.stdin)
assert set(p)=={'state.py','full_guard.py'}
root=pathlib.Path('/journal/context144-control/code');root.mkdir(parents=True,exist_ok=True,mode=0o700)
for name,value in p.items():
 data=value['text'].encode();assert hashlib.sha256(data).hexdigest()==value['sha256']
 target=root/name
 if target.exists():
  assert not target.is_symlink() and target.read_bytes()==data
 else:
  fd=os.open(target,os.O_WRONLY|os.O_CREAT|os.O_EXCL,0o400)
  with os.fdopen(fd,'wb') as f:f.write(data);f.flush();os.fsync(f.fileno())
print('PASS_PRIVATE144_CODE_INSTALLED')
"""
    result = k.call(['-n', c.NAMESPACE, 'exec', '-i', c.POD, '-c', 'recovery', '--', 'python3', '-B', '-c', program], json.dumps(packet))
    if result.strip() != 'PASS_PRIVATE144_CODE_INSTALLED': raise ValueError('installation refused')


def inside(k, action, s, extra, **kw):
    packet = dict(action=action, snapshot=s, extra=extra, **kw)
    hashes = {name: hashlib.sha256((HERE / name).read_bytes()).hexdigest() for name in ('state.py', 'full_guard.py')}
    program = "import hashlib,pathlib,runpy,sys; root=pathlib.Path('/journal/context144-control/code'); expected=" + repr(hashes) + "; assert all(not (root/n).is_symlink() and hashlib.sha256((root/n).read_bytes()).hexdigest()==v for n,v in expected.items()); sys.path.insert(0,str(root)); runpy.run_path(str(root/'full_guard.py'),run_name='__main__')"
    args = ['-n', c.NAMESPACE, 'exec', '-i', c.POD, '-c', 'recovery', '--', 'python3', '-B', '-c', program]
    if action == 'unit':
        result = watched_call(k, args, packet)
    else:
        result = k.call(args, json.dumps(packet), timeout=180)
    return json.loads(result)


def disk_pressure_false(k):
    name = k.get('pod', c.POD)['spec']['nodeName']
    if not re.fullmatch('[a-z0-9.-]{1,253}', name): raise ValueError('invalid node identity')
    node = json.loads(k.call(['get', 'node', name, '-o', 'json'], timeout=10))
    conditions = [x['status'] for x in node['status']['conditions'] if x['type'] == 'DiskPressure']
    return conditions == ['False']


def heartbeat(k, token, abort=False):
    if not re.fullmatch('[a-z0-9-]{1,64}', token): raise ValueError('invalid watchdog token')
    value = {'token': token, 'utc': time.time()}
    program = "import json,os,pathlib,sys,tempfile; p=json.load(sys.stdin); root=pathlib.Path('/journal/context144-control'); name=" + repr('abort-' + token + '.json' if abort else 'heartbeat.json') + "; fd,tmp=tempfile.mkstemp(dir=root); f=os.fdopen(fd,'w'); json.dump(p,f); f.flush(); os.fsync(f.fileno()); f.close(); os.replace(tmp,root/name)"
    k.call(['-n', c.NAMESPACE, 'exec', '-i', c.POD, '-c', 'recovery', '--', 'python3', '-B', '-c', program], json.dumps(value), timeout=10)


def watched_call(k, args, packet):
    token = packet['watchdog_token']
    if not disk_pressure_false(k): raise ValueError('DiskPressure not False')
    heartbeat(k, token)
    process = subprocess.Popen(k.base + args, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, start_new_session=True)
    captured = []
    def communicate(): captured.append(process.communicate(json.dumps(packet)))
    reader = threading.Thread(target=communicate, daemon=True); reader.start()
    start = time.monotonic(); anomaly = False
    while process.poll() is None:
        if time.monotonic() - start > packet['timeout'] + 100:
            process.kill(); process.wait(); raise ValueError('transport deadline; inspect remote guard')
        try:
            resources = host_resources()
            pressure_ok = disk_pressure_false(k)
            healthy = pressure_ok and not state.critical(resources, packet['phase'])
            event({'state': 'watchdog', 'resources': resources, 'disk_pressure_false': pressure_ok})
            if not healthy: anomaly = True
            heartbeat(k, token, abort=anomaly)
        except (ValueError, OSError, subprocess.SubprocessError, KeyError) as exc:
            anomaly = True  # cease refreshing; remote guard stops within 30s
            event({'state': 'watchdog_unavailable', 'exception_type': type(exc).__name__})
        time.sleep(5)
    reader.join(timeout=10)
    if reader.is_alive() or not captured or process.returncode or anomaly:
        raise ValueError('watchdog/transport anomaly; preserve receipts')
    output, error = captured[0]
    if len(output) > 1024**2 or len(error) > 1024**2: raise ValueError('oversized private transport')
    return output


def pod_deadline(k, declared):
    pod = k.get('pod', c.POD)
    limit = pod['spec'].get('activeDeadlineSeconds')
    if limit:
        started = datetime.datetime.fromisoformat(pod['status']['startTime'].replace('Z', '+00:00')).timestamp()
        return int(started + limit) if declared is None else min(declared, int(started + limit))
    if declared is None: raise ValueError('actual pod deadline required')
    return declared


def approval(path):
    if not path.exists(): return None
    st = path.lstat()
    if path.is_symlink() or st.st_uid != 0 or st.st_mode & 0o077 or st.st_size > 16384:
        raise ValueError('administrator approval must be root-owned 0600 and bounded')
    return json.loads(path.read_text())


def event(value):
    value = dict(utc=int(time.time()), **value)
    with (HOST / 'events.jsonl').open('a') as stream:
        stream.write(json.dumps(value, sort_keys=True) + '\n'); stream.flush(); os.fsync(stream.fileno())


def host_resources():
    def free(path):
        v = os.statvfs(path); return v.f_bavail * v.f_frsize
    with open('/proc/meminfo') as stream:
        memory = next(int(line.split()[1]) * 1024 for line in stream if line.startswith('MemAvailable:'))
    return {'root': free('/'), 'annex': free('/srv/vps-storage'), 'memory': memory}


def code_identity():
    return c.digest({name: hashlib.sha256((HERE / name).read_bytes()).hexdigest() for name in ('state.py', 'full_guard.py', 'controller.py')})


def run(k, window_id, seconds, declared_pod_deadline):
    global STOP_REQUESTED
    if not re.fullmatch('[a-z0-9-]{1,40}', window_id) or not 1800 <= seconds <= 28800:
        raise ValueError('bounded explicit window required')
    global_path = HOST / 'global-deadline.json'
    if not global_path.exists(): write_json(global_path, {'deadline': int(time.time()) + seconds, 'code': code_identity()})
    global_window = json.loads(global_path.read_text())
    if global_window['code'] != code_identity(): raise ValueError('global campaign code changed')
    window_path = HOST / ('window-' + window_id + '.json')
    if window_path.exists():
        window = json.loads(window_path.read_text())
        if window['code'] != code_identity() or window['seconds'] != seconds:
            raise ValueError('window changed; preserve old intent')
        if window['pod_deadline'] != declared_pod_deadline:
            event({'state': 'pod_deadline_reobserved', 'new_deadline': declared_pod_deadline})
    else:
        window = {'code': code_identity(), 'seconds': seconds, 'deadline': int(time.time()) + seconds, 'pod_deadline': declared_pod_deadline}
        write_json(window_path, window)
    calls_path = HOST / 'calls.json'
    calls = json.loads(calls_path.read_text()) if calls_path.exists() else 0
    expected_prefix = json.loads((HOST / 'prefix144.json').read_text())['prefix']
    while True:
        if STOP_REQUESTED or (HOST / 'STOP').exists():
            event({'state': 'paused_between_units'}); return 'PAUSED_BOUNDARY'
        s, extra = snapshot(k)
        prefix = state.validate(s, extra)
        if prefix != expected_prefix: raise ValueError('144 baseline or original export changed')
        phase = state.decision(s, extra)
        count = len(s['checkpoints']['units'])
        event({'state': phase, 'units': count, 'prefix144': prefix})
        if phase == 'done':
            finished = inside(k, 'finish', s, extra)
            write_json(HOST / 'finished.json', finished)
            return 'PASS_PRIVATE144_JOB_PUBLISHED'
        timeout = 3600 if phase == 'assemble' else (600 if phase in ('align', 'reconcile') else 1200)
        deadline = min(global_window['deadline'], window['deadline'], pod_deadline(k, declared_pod_deadline))
        if time.time() + timeout + 60 >= deadline:
            event({'state': 'paused_wall_budget', 'units': count}); return 'PAUSED_WALL_BUDGET'
        if phase in ('wait_lease', 'wait_backoff'):
            time.sleep(30); continue
        approved = None
        required_annex = state.required_free(phase)
        if phase == 'assemble':
            request = state.render_request(s, extra, prefix)
            write_json(HOST / 'render-request.json', request)
            approved = approval(Path(c.COPY_ROOT) / 'context144-render-approval.json')
            if not approved or not state.approved(approved, request, int(time.time())):
                event({'state': 'waiting_render_reservation', 'units': count}); time.sleep(30); continue
            required_annex = state.required_free('assemble', approved['peak_additional_bytes'])
        if not state.admitted(host_resources(), required_annex, phase):
            event({'state': 'waiting_resources', 'units': count}); time.sleep(30); continue
        gate.verify_cluster(k, c.WORKER_REF)
        if not disk_pressure_false(k): raise ValueError('DiskPressure not False')
        if calls >= 64: raise ValueError('global invocation bound reached')
        calls += 1
        write_json(calls_path, calls)  # conservative count BEFORE exec; lost response consumes a slot
        before = count
        result = inside(k, 'unit', s, extra, before=count, timeout=timeout, deadline=deadline,
                        required_annex=required_annex, render_approval=approved, phase=phase, watchdog_token='call-' + str(calls))
        event({'state': 'unit_result', 'result': result})
        if result['state'] in ('wait_resources', 'wait_render_approval'):
            # The verified guard returned BEFORE Popen(worker). Only this
            # confirmed no-start response refunds the conservative slot.
            # Exceptions/lost responses above leave the slot consumed.
            calls -= 1
            write_json(calls_path, calls)
            event({'state': 'confirmed_no_worker_slot_returned', 'calls': calls, 'reason': result['state']})
            time.sleep(30)
            continue
        if result['state'] in ('resource_guard', 'unit_timeout', 'watchdog_stale', 'watchdog_anomaly'):
            raise ValueError('emergency stop; inspect preserved remote/DB receipts')
        after, after_extra = snapshot(k)
        inside(k, 'verify', after, after_extra)
        n = len(after['checkpoints']['units'])
        if n not in (before, before + 1): raise ValueError('more than one unit advanced')
        if n == before and result['state'] == 'returned' and not (after['memory_wait'] or not after['due'] or after['state'] == 'running' or phase == 'reconcile'):
            raise ValueError('no progress without authenticated deferred state')


def main():
    global STOP_REQUESTED
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--context', required=True)
    p.add_argument('--namespace', required=True)
    p.add_argument('--action', choices=('prepare', 'run'), required=True)
    p.add_argument('--window-id')
    p.add_argument('--wall-seconds', type=int, default=18000)
    p.add_argument('--pod-deadline-unix', type=int)
    a = p.parse_args()
    if a.namespace != c.NAMESPACE: raise ValueError('wrong private namespace')
    k = PrivateKubernetes(a.context)
    gate.verify_cluster(k, c.WORKER_REF)
    HOST.mkdir(mode=0o700, exist_ok=True)
    with (HOST / 'controller.lock').open('a') as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        if a.action == 'prepare':
            s, extra = snapshot(k)
            if len(s['checkpoints']['units']) != 144 or s['state'] != 'queued' or not s['idle'] or not s['second_prepared']:
                raise ValueError('wait for completed trial and idle144 before preparation')
            install(k)
            result = inside(k, 'seal', s, extra)
            write_json(HOST / 'prefix144.json', result)
            print('PASS_PRIVATE144_PREPARED_NO_WORKER')
        else:
            if not a.window_id: raise ValueError('explicit window required')
            deadline = pod_deadline(k, a.pod_deadline_unix)
            def stop(*_):
                global STOP_REQUESTED
                STOP_REQUESTED = True
            signal.signal(signal.SIGTERM, stop); signal.signal(signal.SIGINT, stop)
            signal.signal(signal.SIGHUP, signal.SIG_IGN)
            print(run(k, a.window_id, a.wall_seconds, deadline))


if __name__ == '__main__':
    try:
        main()
    except (ValueError, KeyError, TypeError, OSError, subprocess.SubprocessError):
        raise SystemExit('private144 controller stopped; preserve evidence, no user cancellation issued') from None
