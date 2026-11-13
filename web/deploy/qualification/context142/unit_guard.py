"""Runs inside the idle private pod. No work occurs without an explicit action."""
import argparse
import fcntl
import hashlib
import json
import os
from pathlib import Path
import re
import ssl
import subprocess
import sys
import tempfile
import urllib.request

import contract as c
sys.path.append(str(Path(__file__).resolve().parent.parent / 'long-sirat'))
import resume_checkpoint_check

ROOT = Path('/journal')
BINARY = '/usr/local/bin/tarjama'


def check_files(snapshot, root=ROOT):
    # Reuse the same Go-compatible operation key reconstruction as the old
    # recovery harness, including retry precedence, without modifying it.
    path = root / 'context142-control' / 'file-check.json'
    data = json.dumps(snapshot['checkpoints']).encode()
    atomic(path, data, replace=True)
    resume_checkpoint_check.verify(path, root / 'checkpoints', len(snapshot['checkpoints']['units']))


def atomic(path, data, replace=False):
    path.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
    fd, filename = tempfile.mkstemp(prefix=path.name + '.', dir=path.parent)
    temp = Path(filename)
    try:
        with os.fdopen(fd, 'wb') as out:
            out.write(data)
            out.flush()
            os.fsync(out.fileno())
        if replace:
            os.replace(temp, path)
        else:
            try:
                os.link(temp, path)  # no overwrite after a lost response
            except FileExistsError:
                if path.is_symlink() or path.read_bytes() != data:
                    raise ValueError('different durable intention') from None
            temp.unlink()
        directory = os.open(path.parent, os.O_DIRECTORY)
        try:
            os.fsync(directory)
        finally:
            os.close(directory)
    finally:
        if temp.exists():
            temp.unlink()


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None


def remote_get(path):
    if not re.fullmatch(r'/v1/(pins|jobs)/[a-f0-9]{32}', path):
        raise ValueError('unexpected private endpoint')
    tls = ssl.create_default_context(cafile='/mtls/server.crt')
    tls.load_cert_chain('/mtls/client.crt', '/mtls/client.key')
    token = Path('/mtls/token').read_text().strip()
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect(), urllib.request.HTTPSHandler(context=tls))
    request = urllib.request.Request('https://10.42.0.1:40007' + path, headers={'Authorization': 'Bearer ' + token})
    with opener.open(request, timeout=30) as response:
        data = response.read(4 * 1024 * 1024 + 1)
    if len(data) > 4 * 1024 * 1024:
        raise ValueError('receipt too large')
    return json.loads(data)


def check_remote(snapshot, get=remote_get):
    old = snapshot['protected'][0]
    receipt = get('/v1/jobs/' + old['remote_id'])
    if receipt.get('id') != old['remote_id'] or receipt.get('state') != 'failed' or receipt.get('error') != 'operation failed' or receipt.get('outputs'):
        raise ValueError('unknown failed diagnostic must remain unacknowledged')
    pins = snapshot['pins']
    if len(pins) > 1 or (snapshot['state'] == 'queued' and len(pins) != 1):
        raise ValueError('current committed pin not unique')
    for pin in pins:
        expected = {'id': pin['id'], 'owner': c.OWNER, 'project': c.PROJECT, 'media': c.MEDIA,
                    'generation': 1, 'size': c.SOURCE_SIZE, 'sha256': c.SOURCE_SHA}
        if pin != dict(expected, version=1, state='committed'):
            raise ValueError('database pin identity differs')
        receipt = get('/v1/pins/' + pin['id'])
        if any(receipt.get(k) != v for k, v in dict(expected, stage='committed').items()):
            raise ValueError('live pin identity differs')


def seal(snapshot, root=ROOT, require_context=True):
    prefix = c.validate(snapshot, require_context=require_context)
    check_files(snapshot, root)
    path = root / 'context142-control' / 'baseline.json'
    value = {'version': 1, 'prefix_sha256': prefix, 'source_sha256': c.SOURCE_SHA, 'job': c.JOB, 'namespace': c.NAMESPACE}
    if path.exists():
        if path.is_symlink() or json.loads(path.read_text()) != value:
            raise ValueError('baseline changed; preserve evidence')
    else:
        if len(snapshot['checkpoints']['units']) != 142:
            raise ValueError('first seal requires exactly 142 units')
        atomic(path, json.dumps(value, sort_keys=True).encode())
    return value


def command(action):
    if action == 'migrate':
        return [BINARY, 'migrate']
    if action in ('synth', 'align'):
        return [BINARY, 'dubbing-worker', '--qualification-one-unit']
    if action not in ('repin', 'recover'):
        raise ValueError('no such command')
    token = Path('/intent/retry-token').read_text().strip()
    pin = Path('/intent/pin-id').read_text().strip()
    if token == pin or any(not re.fullmatch('[a-f0-9]{32}', x) for x in (token, pin)):
        raise ValueError('recovery intent identity invalid')
    result = [BINARY, 'dubbing-second-' + ('repin' if action == 'repin' else 'recovery') + '-qualification',
              '--confirmed-private-copy', '--reviewed-diagnostic-preserved', c.JOB, token, '/journal/checkpoints']
    if action == 'repin':
        result.append(pin)
    return result


def unit_decision(action, snapshot):
    if action not in ('synth', 'align') or snapshot['state'] != 'queued':
        raise ValueError('worker requires prepared queued copy')
    count = len(snapshot['checkpoints']['units'])
    before, after = (142, 143) if action == 'synth' else (143, 144)
    if count == after:
        return 'already_committed'
    if count != before:
        raise ValueError('unit would advance outside ordinal 71')
    return 'execute'


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('action', choices=('verify', 'verify-before-migrate', 'migrate', 'repin', 'recover', 'synth', 'align'))
    args = parser.parse_args()
    if os.getenv('QUALIFICATION_NAMESPACE') != c.NAMESPACE or os.getenv('APP_MODE') != 'test':
        raise ValueError('wrong private runtime')
    if hashlib.sha256(Path(BINARY).read_bytes()).hexdigest() != c.BINARY_SHA:
        raise ValueError('binary identity differs')
    control = ROOT / 'context142-control'
    control.mkdir(mode=0o700, exist_ok=True)
    with (control / 'operation.lock').open('a') as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        raw = sys.stdin.buffer.read(4 * 1024 * 1024 + 1)
        if len(raw) > 4 * 1024 * 1024:
            raise ValueError('snapshot too large')
        snapshot = json.loads(raw)
        baseline = seal(snapshot, require_context=args.action not in ('verify-before-migrate', 'migrate'))
        check_remote(snapshot)
        if args.action in ('verify', 'verify-before-migrate'):
            print('PASS_PRIVATE_CONTEXT142_FILES_PIN_UNKNOWN_PRESERVED')
            return
        if args.action in ('synth', 'align'):
            if unit_decision(args.action, snapshot) == 'already_committed':
                print('PASS_PRIVATE_CONTEXT142_UNIT_ALREADY_COMMITTED')
                return
            intention = control / (args.action + '-intent.json')
            value = dict(baseline, action=args.action, ordinal=71)
            if intention.exists():
                if json.loads(intention.read_text()) != value:
                    raise ValueError('different unit intention')
            else:
                atomic(intention, json.dumps(value, sort_keys=True).encode())
        elif len(snapshot['checkpoints']['units']) != 142 or (args.action == 'repin' and snapshot['state'] != 'failed'):
            raise ValueError('recovery requires failed copy at 142')
        # A fresh invocation is bounded. The process is never a permanent worker.
        # Preserve each attempt's private output rather than replacing old logs.
        for attempt in range(3):
            output = control / f'{args.action}-{attempt}.log'
            try:
                fd = os.open(output, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
                break
            except FileExistsError:
                pass
        else:
            raise ValueError('attempt bound reached; review preserved logs')
        with os.fdopen(fd, 'wb') as log:
            result = subprocess.run(command(args.action), stdout=log, stderr=log, timeout=1800)
            log.flush()
            os.fsync(log.fileno())
        if result.returncode:
            raise ValueError('command refused; preserve private log, no automatic retry or ACK')
        print('PASS_PRIVATE_CONTEXT142_COMMAND_RETURNED_VERIFY_DB_REQUIRED')


if __name__ == '__main__':
    try:
        main()
    except (ValueError, KeyError, TypeError, OSError, subprocess.SubprocessError):
        raise SystemExit('private context142 action refused; preserve journal and receipts') from None
