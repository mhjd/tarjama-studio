#!/usr/bin/env python3
"""Offline smoke checks for two already-built, immutable candidate images.

Usage: python3 web/scripts/qualify-derived-images.py WEB_ID WORKER_ID CONTEXT
The context is read only. No application services or database are started.
"""
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import sys

BASES = {
    'web': 'sha256:6c10eaae8915fb4eb56c5f892aa3d39331d304b2374c5236b9c8d5bb520acb0e',
    'worker': 'sha256:04ebb99ade53f09d3c11ad190707fb4bb2a1ac49d8133bc2235516d72ba5d88a',
}
CORPUS = '3e2b16a3a03deab5fe747137fa990220f2a1bbb53fe3b22fc5fc4bc4d8e43070'
REFERENCES = '212176a8b256d223eb0684307e869c811bd685fd592927eab5fd8e45f2eff3bb'


def run(args, *, data=None):
    result = subprocess.run(args, input=data, stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=60, check=False)
    if result.returncode:
        raise RuntimeError('isolated image command failed: ' + args[0] + ' (details withheld)')
    return result.stdout.decode('utf-8')


def inspect(image):
    doc = json.loads(run(['docker', 'image', 'inspect', image]))[0]
    return doc['Id'], doc.get('Config', {})


def container(image, command, data=None):
    return run(['docker', 'run', '--rm', '-i', '--network', 'none', '--read-only', '--cap-drop', 'ALL',
                '--security-opt', 'no-new-privileges', '--cpus', '1', '--memory', '512m',
                '--tmpfs', '/tmp:rw,size=64m,mode=1777', '-e', 'XDG_CACHE_HOME=/tmp',
                '--entrypoint', command[0], image, *command[1:]], data=data)


def main():
    if len(sys.argv) != 4:
        raise RuntimeError(__doc__)
    web, worker, raw_context = sys.argv[1:]
    if any(not re.fullmatch(r'sha256:[0-9a-f]{64}', image) for image in (web, worker)):
        raise RuntimeError('provide immutable local image IDs, not tags')
    context = Path(raw_context)
    if not context.is_absolute() or context.is_symlink() or not context.is_dir():
        raise RuntimeError('invalid context')
    for role, image in [('web', web), ('worker', worker)]:
        image_id, config = inspect(image)
        if image_id != image or image_id in BASES.values():
            raise RuntimeError(role + ': candidate identity invalid')
        _, base_config = inspect(BASES[role])
        for key in ('User', 'Entrypoint', 'Cmd', 'WorkingDir', 'Env', 'StopSignal', 'Healthcheck'):
            if config.get(key) != base_config.get(key):
                raise RuntimeError(role + ': image configuration changed: ' + key)
        files = {'tarjama': '/usr/local/bin/tarjama'}
        for artifact in (context / 'frontend').rglob('*'):
            if artifact.is_symlink():
                raise RuntimeError(role + ': symbolic link in source frontend')
            if artifact.is_file():
                files[str(artifact.relative_to(context))] = '/app/' + str(artifact.relative_to(context))
        files.update({'subtitle-layout/' + n: '/app/subtitle-layout/' + n for n in ('main.py', 'layout.py', 'sentences.py', 'candidate.py')})
        for local, remote in files.items():
            path = context / local
            if path.is_symlink() or not path.is_file():
                raise RuntimeError(role + ': missing source artifact')
            expected = hashlib.sha256(path.read_bytes()).hexdigest()
            actual = container(image, ['sha256sum', remote]).split()[0]
            if expected != actual:
                raise RuntimeError(role + ': artifact mismatch: ' + local)
        for local, remote in [('frontend', '/app/frontend'), ('subtitle-layout', '/app/subtitle-layout')]:
            expected_names = sorted(str(p.relative_to(context / local)) for p in (context / local).rglob('*') if p.is_file())
            # Constant script and directories: no external paths are interpolated.
            output = container(image, ['find', remote, '-type', 'f', '-print']).splitlines()
            names = sorted(p.removeprefix(remote + '/') for p in output)
            if names != expected_names:
                raise RuntimeError(role + ': missing or stale files in ' + remote)
            if container(image, ['find', remote, '-type', 'l', '-print']).strip():
                raise RuntimeError(role + ': symbolic link in ' + remote)
        payload = b'{"width":1920,"height":1080,"segments":[{"start_ms":0,"end_ms":3000,"french":"Bonjour."}]}'
        output = json.loads(container(image, ['python3', '-B', '/app/subtitle-layout/main.py'], payload))
        if len(output) != 1 or output[0].get('text') != 'Bonjour.':
            raise RuntimeError(role + ': subtitle layout smoke failed')
        print(role + ': configuration, assets and S1 OK')
    output = container(worker, ['/usr/local/bin/references', '--corpus', '/app/references', '--tools'])
    tools = json.loads(output)
    if [x.get('function', {}).get('name') for x in tools] != ['quran_fr']:
        raise RuntimeError('worker: unexpected reference tools')
    if container(worker, ['sha256sum', '/usr/local/bin/references']).split()[0] != REFERENCES:
        raise RuntimeError('worker: reference executable changed')
    # Fixed, repository-controlled command; source contains no user input.
    corpus = container(worker, ['sh', '-c', "find /app/references -type f -exec sha256sum {} + | LC_ALL=C sort | sha256sum"]).split()[0]
    if corpus != CORPUS:
        raise RuntimeError('worker: reference corpus changed')
    print('worker: local Quran corpus and tool unchanged')


if __name__ == '__main__':
    try:
        main()
    except (RuntimeError, OSError, ValueError, KeyError, IndexError, subprocess.TimeoutExpired) as exc:
        print('qualification failed:', str(exc), file=sys.stderr)
        sys.exit(1)
