"""Administrator-only gate; no apply/create, permanent worker, HTTP POST or ACK."""
import argparse
import base64
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import urllib.parse

import contract as c
import manifest


def contains(actual, expected):
    if isinstance(expected, dict):
        return isinstance(actual, dict) and all((k == 'readOnly' and v is False and k not in actual) or (k in actual and contains(actual[k], v)) for k, v in expected.items())
    if isinstance(expected, list):
        return isinstance(actual, list) and len(actual) == len(expected) and all(contains(a, b) for a, b in zip(actual, expected))
    return actual == expected


def verify_volume_path(name, path):
    expected = '/srv/vps-storage/tts-dubbing/delivery' if name == 'delivery' else c.COPY_ROOT + '/' + name
    if name not in ('db', 'journal', 'delivery') or path != expected:
        raise ValueError('volume is not the exact qualified private path')


def verify_pod(pod, expected):
    spec, want = pod['spec'], expected['spec']
    if pod['metadata']['namespace'] != c.NAMESPACE or pod['metadata']['name'] != c.POD:
        raise ValueError('wrong pod')
    if any(spec.get(k) for k in ('hostNetwork', 'hostPID', 'hostIPC', 'shareProcessNamespace', 'initContainers', 'ephemeralContainers')):
        raise ValueError('unsafe private pod')
    for field in ('automountServiceAccountToken', 'restartPolicy', 'securityContext', 'volumes', 'containers'):
        if not contains(spec.get(field), want[field]):
            raise ValueError('pod contract differs')
    for container in spec['containers']:
        if container.get('securityContext', {}).get('privileged') or any(container.get(k) for k in ('args', 'envFrom', 'lifecycle', 'volumeDevices', 'livenessProbe', 'readinessProbe', 'startupProbe', 'stdin', 'tty')):
            raise ValueError('unexpected container hook or privilege')
    statuses = {s['name']: s for s in pod.get('status', {}).get('containerStatuses', [])}
    if set(statuses) != {'postgres', 'recovery'} or any(not s.get('state', {}).get('running') for s in statuses.values()):
        raise ValueError('private containers not running')
    return statuses


def verify_image(entry, ref, config, image, container):
    if image.get('id') != config or ref not in image.get('repoDigests', []):
        raise ValueError('pinned CRI config differs')
    observed = entry.get('imageID', '').removeprefix('containerd://')
    if observed not in (ref, ref.split('@')[1]) and observed not in image.get('repoDigests', []):
        raise ValueError('runtime image alias not proven')
    cid = entry.get('containerID', '').removeprefix('containerd://')
    runtime = container.get('info', {}).get('config', {}).get('image', {})
    if not re.fullmatch('[a-f0-9]{64}', cid) or container.get('status', {}).get('id') != cid or runtime.get('image') != config or runtime.get('user_specified_image') != ref:
        raise ValueError('actual container image differs')


class Kubernetes:
    def __init__(self, context):
        self.base = ['k3s', 'kubectl', '--context', context]

    def call(self, args, data=None, timeout=60):
        p = subprocess.run(self.base + args, input=data, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, timeout=timeout)
        if p.returncode:
            raise ValueError('private operation refused; preserve administrator logs')
        return p.stdout

    def get(self, kind, name):
        prefix = [] if kind in ('namespace', 'pv') else ['-n', c.NAMESPACE]
        return json.loads(self.call(prefix + ['get', kind, name, '-o', 'json']))

    def pg(self, sql):
        command = "export PGPASSWORD=\"$POSTGRES_PASSWORD\"; export PGOPTIONS='-c search_path=" + c.SCHEMA + " -c default_transaction_read_only=on'; exec psql -X -qAt -v ON_ERROR_STOP=1 -h 127.0.0.1 -U qualification -d qualification"
        return self.call(['-n', c.NAMESPACE, 'exec', '-i', c.POD, '-c', 'postgres', '--', '/bin/sh', '-c', command], sql)

    def inside(self, action, snapshot):
        result = self.call(['-n', c.NAMESPACE, 'exec', '-i', c.POD, '-c', 'recovery', '--', 'python3', '-B', '/context-code/unit_guard.py', action], json.dumps(snapshot), timeout=1900)
        if not result.strip().startswith('PASS_PRIVATE_CONTEXT142_'):
            raise ValueError('unit guard did not confirm')


def verify_cluster(k, image):
    objects = manifest.render(c.NAMESPACE, image)['items']
    if k.get('namespace', c.NAMESPACE)['metadata'].get('labels', {}).get('pod-security.kubernetes.io/enforce') != 'restricted':
        raise ValueError('restricted namespace required')
    for kind, allowed in (('pods', {c.POD}), ('services', set()), ('networkpolicies', {'context142-only'})):
        found = json.loads(k.call(['-n', c.NAMESPACE, 'get', kind, '-o', 'json']))['items']
        if {i['metadata']['name'] for i in found} != allowed:
            raise ValueError('unexpected private resource')
    config = k.get('configmap', 'context142-code')
    if config.get('immutable') is not True or config.get('data') != objects[0]['data']:
        raise ValueError('immutable helper differs')
    policy = k.get('networkpolicy', 'context142-only')['spec']
    if policy.get('podSelector') != {} or policy.get('ingress', []) or set(policy.get('policyTypes', [])) != {'Ingress', 'Egress'} or policy.get('egress') != objects[1]['spec']['egress']:
        raise ValueError('network policy differs')
    statuses = verify_pod(k.get('pod', c.POD), objects[2])
    for name, ref, expected in (('recovery', image, c.IMAGE_CONFIG), ('postgres', c.POSTGRES, None)):
        info = json.loads(subprocess.check_output(['k3s', 'crictl', 'inspecti', ref], stderr=subprocess.PIPE, timeout=60))['status']
        cid = statuses[name].get('containerID', '').removeprefix('containerd://')
        if not re.fullmatch('[a-f0-9]{64}', cid):
            raise ValueError('invalid container ID')
        container = json.loads(subprocess.check_output(['k3s', 'crictl', 'inspect', cid], stderr=subprocess.PIPE, timeout=60))
        verify_image(statuses[name], ref, expected or info['id'], info, container)
    for name in ('db', 'journal', 'delivery'):
        pvc = k.get('pvc', 'context142-' + name)
        pv = k.get('pv', pvc['spec']['volumeName'])
        claim = pv['spec']['claimRef']
        if pvc.get('status', {}).get('phase') != 'Bound' or (claim.get('namespace'), claim.get('name'), claim.get('uid')) != (c.NAMESPACE, pvc['metadata']['name'], pvc['metadata']['uid']):
            raise ValueError('private PVC binding differs')
        path = os.path.realpath(pv['spec'].get('local', {}).get('path', ''))
        verify_volume_path(name, path)
    secrets = {}
    for name, keys in (('app', {'database-url', 'postgres-password', 'encryption-key'}), ('mtls', {'token', 'server.crt', 'client.crt', 'client.key'}), ('intent', {'retry-token', 'pin-id'})):
        obj = k.get('secret', 'context142-' + name)
        if obj.get('immutable') is not True or set(obj.get('data', {})) != keys:
            raise ValueError('immutable private identity differs')
        secrets[name] = {key: base64.b64decode(obj['data'][key], validate=True) for key in keys}
    dsn = urllib.parse.urlsplit(secrets['app']['database-url'].decode().strip())
    if dsn.scheme not in ('postgres', 'postgresql') or dsn.hostname != '127.0.0.1' or dsn.port not in (None, 5432) or dsn.username != 'qualification' or dsn.path != '/qualification' or urllib.parse.parse_qs(dsn.query) != {'search_path': [c.SCHEMA], 'sslmode': ['disable']} or urllib.parse.unquote(dsn.password or '') != secrets['app']['postgres-password'].decode().strip():
        raise ValueError('database must be the protected loopback copy')
    if len(base64.b64decode(secrets['app']['encryption-key'].strip(), validate=True)) != 32:
        raise ValueError('private encryption identity differs')
    token, pin = (secrets['intent'][key].decode().strip() for key in ('retry-token', 'pin-id'))
    if token == pin or any(not re.fullmatch('[a-f0-9]{32}', v) for v in (token, pin)):
        raise ValueError('private intent identity differs')


def resources(action):
    extra = c.SOURCE_SIZE if action == 'repin' else 0
    if shutil.disk_usage('/').free < 10 * 1024**3 or shutil.disk_usage('/srv/vps-storage').free < 11 * 1024**3 + 512 * 1024**2 + extra:
        raise ValueError('resource window lacks reserved disk margin')


def read_snapshot(k):
    inventory = json.loads(k.pg(c.inventory_sql()))
    has_second = c.validate_inventory(inventory)
    return json.loads(k.pg(c.snapshot_sql(has_second)))


def run(k, action, image, confirmed=False):
    verify_cluster(k, image)
    snapshot = read_snapshot(k)
    c.validate(snapshot, require_context=action not in ('preflight', 'migrate'))
    k.inside('verify-before-migrate' if action in ('preflight', 'migrate') else 'verify', snapshot)
    if action in ('verify', 'preflight'):
        return 'PASS_PRIVATE_CONTEXT142_PREFLIGHT_NO_WORKER'
    if action == 'migrate':
        # Validated 001..023 or 024, optionally already 025/026. The exact binary
        # contains only 001..026; this starts no worker and creates no job.
        if len(snapshot['migrations']) != 26:
            k.inside('migrate', snapshot)
    else:
        if not confirmed:
            raise ValueError('explicit administrator resource window required')
        resources(action)
        k.inside(action, snapshot)
    after = read_snapshot(k)
    c.validate(after)
    if action == 'synth' and len(after['checkpoints']['units']) != 143 or action == 'align' and len(after['checkpoints']['units']) != 144:
        raise ValueError('expected one unit not committed; preserve evidence')
    k.inside('verify', after)
    if action == 'recover' and after['state'] != 'queued':
        raise ValueError('recovery not committed')
    return 'PASS_PRIVATE_CONTEXT142_' + action.upper() + '_NO_PERMANENT_WORKER'


if __name__ == '__main__':
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--context', required=True)
    p.add_argument('--namespace', required=True)
    p.add_argument('--worker-ref', required=True)
    p.add_argument('--action', choices=('preflight', 'verify', 'migrate', 'repin', 'recover', 'synth', 'align'), required=True)
    p.add_argument('--confirmed-resource-window', action='store_true')
    a = p.parse_args()
    try:
        if a.namespace != c.NAMESPACE:
            raise ValueError('wrong new private namespace')
        c.worker_ref(a.worker_ref)
        print(run(Kubernetes(a.context), a.action, a.worker_ref, a.confirmed_resource_window))
    except (ValueError, KeyError, TypeError, OSError, subprocess.SubprocessError):
        raise SystemExit('private context142 gate refused; preserve all receipts; no automatic retry') from None
