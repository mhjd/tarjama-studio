"""Render an idle, restricted pod on pre-provisioned PRIVATE copied volumes."""
import argparse
import json
from pathlib import Path

import contract as c

HERE = Path(__file__).resolve().parent
SEC = {'runAsNonRoot': True, 'runAsUser': 10001, 'runAsGroup': 10001,
       'allowPrivilegeEscalation': False, 'readOnlyRootFilesystem': True,
       'capabilities': {'drop': ['ALL']}, 'seccompProfile': {'type': 'RuntimeDefault'}}


def render(namespace, image):
    if namespace != c.NAMESPACE:
        raise ValueError('wrong new private namespace')
    c.worker_ref(image)
    scripts = {name: (HERE / name).read_text() for name in ('contract.py', 'unit_guard.py')}
    scripts['resume_checkpoint_check.py'] = (HERE.parent / 'long-sirat/resume_checkpoint_check.py').read_text()
    config = {'apiVersion': 'v1', 'kind': 'ConfigMap', 'metadata': {'name': 'context142-code', 'namespace': namespace}, 'immutable': True, 'data': scripts}
    policy = {'apiVersion': 'networking.k8s.io/v1', 'kind': 'NetworkPolicy', 'metadata': {'name': 'context142-only', 'namespace': namespace},
              'spec': {'podSelector': {}, 'policyTypes': ['Ingress', 'Egress'], 'ingress': [], 'egress': [
                  {'to': [{'ipBlock': {'cidr': '10.42.0.1/32'}}], 'ports': [{'protocol': 'TCP', 'port': 40007}]}]}}
    volumes = [{'name': 'code', 'configMap': {'name': 'context142-code'}}]
    for name in ('app', 'mtls', 'intent'):
        volumes.append({'name': name, 'secret': {'secretName': 'context142-' + name, 'defaultMode': 0o440}})
    for name in ('db', 'journal', 'delivery'):
        volumes.append({'name': name, 'persistentVolumeClaim': {'claimName': 'context142-' + name, **({'readOnly': True} if name == 'delivery' else {})}})
    volumes += [{'name': 'tmp', 'emptyDir': {'sizeLimit': '128Mi'}}, {'name': 'pgsocket', 'emptyDir': {'sizeLimit': '16Mi'}}]
    def mount(name, path, ro=False):
        return {'name': name, 'mountPath': path, 'readOnly': ro}
    def container(name, ref, command, env, mounts, memory):
        return {'name': name, 'image': ref, 'imagePullPolicy': 'Never', 'securityContext': SEC,
                'command': command, 'env': env, 'volumeMounts': mounts,
                'resources': {'requests': {'cpu': '100m', 'memory': '128Mi'}, 'limits': {'cpu': '1', 'memory': memory}}}
    pg = container('postgres', c.POSTGRES, ['docker-entrypoint.sh', 'postgres', '-c', 'listen_addresses=127.0.0.1', '-c', 'unix_socket_directories=/tmp'],
                   [{'name': k, 'value': v} for k, v in {'POSTGRES_USER': 'qualification', 'POSTGRES_DB': 'qualification', 'PGHOST': '/tmp', 'PGDATA': '/pg/data'}.items()] +
                   [{'name': 'POSTGRES_PASSWORD', 'valueFrom': {'secretKeyRef': {'name': 'context142-app', 'key': 'postgres-password'}}}],
                   [mount('db', '/pg'), mount('pgsocket', '/var/run/postgresql'), mount('tmp', '/tmp'), mount('intent', '/intent', True)], '384Mi')
    env = {
        'QUALIFICATION_NAMESPACE': namespace, 'APP_MODE': 'test', 'PUBLIC_ORIGIN': 'http://127.0.0.1:8090',
        'DATABASE_URL_FILE': '/app-secrets/database-url', 'ENCRYPTION_KEY_FILE': '/app-secrets/encryption-key',
        'TARJAMA_DUBBING_RELEASE_ENABLED': '0', 'TARJAMA_DUBBING_WORKER_EXPLICIT': '1',
        'TARJAMA_DUBBING_BROKER_URL': 'https://10.42.0.1:40007',
        'TARJAMA_DUBBING_TOKEN_FILE': '/mtls/token', 'TARJAMA_DUBBING_CA_FILE': '/mtls/server.crt',
        'TARJAMA_DUBBING_CERT_FILE': '/mtls/client.crt', 'TARJAMA_DUBBING_KEY_FILE': '/mtls/client.key',
        'TARJAMA_DUBBING_SAFE_PIN_RETIREMENT': '1', 'TARJAMA_DUBBING_CANCEL_BY_KEY': '1',
        'TARJAMA_DUBBING_QWEN_PROFILE': 'tarjama-tts-qwen-4cpu-v1', 'TARJAMA_DUBBING_CONTEXT_SPLIT': '1',
        'TARJAMA_DUBBING_CONTEXT_RUNNER_SHA256': c.RUNNER_SHA, 'TARJAMA_DUBBING_CONTEXT_ROOT': '/journal/context-counter',
        'TARJAMA_DUBBING_CHECKPOINT_ROOT': '/journal/checkpoints',
        'TARJAMA_DUBBING_VIDEO_DELIVERY_ROOT': '/delivery', 'TARJAMA_DUBBING_AUDIO_DELIVERY_ROOT': '/delivery',
        **{'TARJAMA_DUBBING_' + key + '_ROOT': '/journal/' + key.lower() for key in ('SOURCE', 'COMPOSE', 'VAD', 'RENDER')},
    }
    recovery = container('recovery', image, ['/bin/sh', '-c', "set -eu; echo '" + c.BINARY_SHA + "  /usr/local/bin/tarjama' | sha256sum -c -; exec sleep 21600"],
                         [{'name': k, 'value': v} for k, v in env.items()],
                         [mount('code', '/context-code', True), mount('journal', '/journal'), mount('delivery', '/delivery', True),
                          mount('app', '/app-secrets', True), mount('mtls', '/mtls', True), mount('intent', '/intent', True), mount('tmp', '/tmp')], '768Mi')
    pod = {'apiVersion': 'v1', 'kind': 'Pod', 'metadata': {'name': c.POD, 'namespace': namespace},
           'spec': {'automountServiceAccountToken': False, 'restartPolicy': 'Never',
                    'securityContext': {'runAsNonRoot': True, 'runAsUser': 10001, 'runAsGroup': 10001, 'fsGroup': 10001, 'fsGroupChangePolicy': 'OnRootMismatch'},
                    'volumes': volumes, 'containers': [pg, recovery]}}
    return {'apiVersion': 'v1', 'kind': 'List', 'items': [config, policy, pod]}


if __name__ == '__main__':
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--namespace', required=True)
    p.add_argument('--worker-ref', required=True)
    a = p.parse_args()
    print(json.dumps(render(a.namespace, a.worker_ref), indent=2))
