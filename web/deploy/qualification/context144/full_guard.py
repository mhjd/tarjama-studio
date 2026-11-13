"""One guarded invocation inside the existing pod; installed separately."""
import copy
import fcntl
import hashlib
import json
import os
from pathlib import Path
import re
import signal
import stat
import subprocess
import sys
import time

sys.path.append('/context-code')
sys.path.append(str(Path(__file__).resolve().parent.parent / 'context142'))
import contract as c
import unit_guard as short
import resume_checkpoint_check
import state

CONTROL = Path('/journal/context144-control')
CHECKPOINT_ROOT = '/journal/checkpoints'


def measures():
    def free(path):
        v = os.statvfs(path)
        return v.f_bavail * v.f_frsize
    with open('/proc/meminfo') as stream:
        memory = next(int(line.split()[1]) * 1024 for line in stream if line.startswith('MemAvailable:'))
    return {'root': free('/'), 'annex': free('/journal'), 'memory': memory}


def baseline(s, extra, create=False):
    prefix = state.validate(s, extra)
    path = CONTROL / 'prefix144.json'
    value = {'version': 1, 'namespace': c.NAMESPACE, 'job': c.JOB, 'sha256': prefix}
    if path.exists():
        if path.is_symlink() or json.loads(path.read_text()) != value:
            raise ValueError('144 baseline changed')
    elif create and len(s['checkpoints']['units']) == 144 and s['state'] == 'queued' and s['idle']:
        short.atomic(path, json.dumps(value, sort_keys=True).encode())
    else:
        raise ValueError('explicit seal at idle144 required')
    # Physical hash verification is distinct from remote ACK. Pending ACKs of
    # NEW units may be reconciled by Once; original144 must remain ACKed.
    files = copy.deepcopy(s['checkpoints'])
    files['units'] = files['units'][:182]
    for cp in files['units'][144:]:
        cp['checkpoint']['acknowledged'] = True
    check = CONTROL / 'files.json'
    short.atomic(check, json.dumps(files).encode(), replace=True)
    resume_checkpoint_check.verify(check, CHECKPOINT_ROOT, len(files['units']))
    remote_view = copy.deepcopy(s)
    if s['memory_wait'] and not s['pins']:
        # A memory recovery may need to repin through the existing worker;
        # still verify the protected unknown job, not a fictitious active pin.
        remote_view['state'] = 'failed'
    short.check_remote(remote_view)
    return prefix


def verify_output(s, extra):
    state.validate(s, extra)
    pub = extra['publications'][0]
    remote = pub['remote']
    if len(remote) != 32 or any(ch not in '0123456789abcdef' for ch in remote):
        raise ValueError('unsafe delivery ID')
    fd = os.open('/delivery/' + remote + '.mp4', os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    with os.fdopen(fd, 'rb') as stream:
        before = os.fstat(stream.fileno())
        if not stat.S_ISREG(before.st_mode):
            raise ValueError('regular delivery required')
        digest = hashlib.sha256()
        for chunk in iter(lambda: stream.read(1024 * 1024), b''):
            digest.update(chunk)
        after = os.fstat(stream.fileno())
    fingerprint = lambda st: (st.st_dev, st.st_ino, st.st_size, st.st_mtime_ns, st.st_ctime_ns)
    if fingerprint(before) != fingerprint(after) or before.st_size != pub['size'] or digest.hexdigest() != pub['sha256']:
        raise ValueError('published MP4 changed')
    return {'remote': remote, 'size': before.st_size, 'sha256': digest.hexdigest()}


def run_unit(payload, prefix):
    s, extra = payload['snapshot'], payload['extra']
    n = len(s['checkpoints']['units'])
    action = state.decision(s, extra)
    if action not in ('synthesize', 'align', 'assemble', 'reconcile', 'reconcile_memory') or n != payload['before']:
        raise ValueError('unit state changed')
    if not state.admitted(measures(), payload.get('required_annex'), action):
        return {'state': 'wait_resources'}
    if action == 'assemble':
        request = state.render_request(s, extra, prefix)
        if not state.approved(payload.get('render_approval', {}), request, int(time.time())):
            return {'state': 'wait_render_approval'}
    timeout = payload['timeout']
    token = payload.get('watchdog_token', '')
    if not re.fullmatch('[a-z0-9-]{1,64}', token):
        raise ValueError('invalid watchdog identity')
    if type(timeout) is not int or not 60 <= timeout <= 7200 or payload['deadline'] < time.time() + timeout + 30:
        raise ValueError('unit does not fit durable deadline')
    intent = {'job': c.JOB, 'namespace': c.NAMESPACE, 'prefix': prefix, 'before': n, 'action': action}
    intent_path = CONTROL / f'unit-{n}-{action}.json'
    short.atomic(intent_path, json.dumps(intent, sort_keys=True).encode())
    for attempt in range(4):
        log = CONTROL / f'unit-{n}-{action}-{attempt}.log'
        try:
            fd = os.open(log, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
            break
        except FileExistsError:
            pass
    else:
        raise ValueError('per-unit attempt bound reached')
    with os.fdopen(fd, 'wb') as output:
        process = subprocess.Popen(['/usr/local/bin/tarjama', 'dubbing-worker', '--qualification-one-unit'], stdout=output, stderr=output, start_new_session=True)
        start = time.monotonic()
        stopped = None
        while process.poll() is None:
            if state.critical(measures(), action):
                stopped = 'resource_guard'
            try:
                beat = json.loads((CONTROL / 'heartbeat.json').read_text())
                if beat['token'] != token or not time.time() - 30 <= beat['utc'] <= time.time() + 2:
                    stopped = 'watchdog_stale'
                if (CONTROL / ('abort-' + token + '.json')).exists(): stopped = 'watchdog_anomaly'
            except (OSError, ValueError, KeyError, TypeError):
                stopped = 'watchdog_stale'
            if time.monotonic() - start >= timeout:
                stopped = 'unit_timeout'
            if stopped:
                # Emergency only: SIGTERM to the process, never user-cancel API
                # or SQL. Preserve progress and stop for reconciliation/review.
                os.killpg(process.pid, signal.SIGTERM)
                try:
                    process.wait(timeout=30)
                except subprocess.TimeoutExpired:
                    os.killpg(process.pid, signal.SIGKILL)
                break
            time.sleep(2)
        code = process.wait()
        output.flush()
        os.fsync(output.fileno())
    result = {'state': stopped or 'returned', 'exit_code': code, 'before': n, 'action': action}
    short.atomic(log.with_suffix('.json'), json.dumps(result).encode())
    return result


def main():
    if os.environ.get('QUALIFICATION_NAMESPACE') != c.NAMESPACE or os.environ.get('APP_MODE') != 'test':
        raise ValueError('wrong private environment')
    if hashlib.sha256(Path('/usr/local/bin/tarjama').read_bytes()).hexdigest() != c.BINARY_SHA:
        raise ValueError('binary changed')
    CONTROL.mkdir(mode=0o700, exist_ok=True)
    # Share the actual trial lock; never overlap the running alignment/helper.
    with open('/journal/context142-control/operation.lock', 'a') as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        raw = sys.stdin.buffer.read(4 * 1024**2 + 1)
        if len(raw) > 4 * 1024**2:
            raise ValueError('payload too large')
        p = json.loads(raw)
        prefix = baseline(p['snapshot'], p['extra'], p['action'] == 'seal')
        if p['action'] == 'unit':
            result = run_unit(p, prefix)
        elif p['action'] in ('seal', 'verify'):
            result = {'state': 'verified', 'prefix': prefix}
        elif p['action'] == 'finish' and state.decision(p['snapshot'], p['extra']) == 'done':
            result = {'state': 'published', 'output': verify_output(p['snapshot'], p['extra']), 'prefix': prefix}
        else:
            raise ValueError('invalid explicit action')
        print(json.dumps(result), flush=True)


if __name__ == '__main__':
    try:
        main()
    except (ValueError, KeyError, TypeError, OSError, subprocess.SubprocessError):
        raise SystemExit('private144 guard refused; preserve all evidence') from None
