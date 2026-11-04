"""Variable-lot, explicit-silence FIFO candidate. Qualification only."""
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile

import onepass_final_profile as common
import onepass_fifo_profile as fifo

INPUTS = Path('/inputs')
OUTPUTS = Path('/outputs')
MAX_PARTS = 1000
MAX_SAMPLES = 48_000 * 7_200
MAX_MANIFEST = 256 * 1024
MAX_SILENCE_TEMP = 32 * 1024 * 1024
MAX_SILENCE_FILE = 64 * 1024
MAX_OUTPUT = 768 * 1024 * 1024


def load_manifest():
    path = INPUTS / 'manifest.json'
    size, digest = common.read_regular(path, MAX_MANIFEST)
    raw = path.read_bytes()
    if len(raw) != size or hashlib.sha256(raw).hexdigest() != digest:
        raise ValueError('manifeste modifié')
    m = json.loads(raw, object_pairs_hook=common.unique)
    if not isinstance(m, dict) or set(m) != {'version', 'sample_rate', 'output_samples', 'parts'}:
        raise ValueError('manifeste invalide')
    if type(m['version']) is not int or m['version'] != 2 or type(m['sample_rate']) is not int or m['sample_rate'] != 48000:
        raise ValueError('version invalide')
    if type(m['output_samples']) is not int or not 0 < m['output_samples'] <= MAX_SAMPLES or not isinstance(m['parts'], list) or not 1 <= len(m['parts']) <= MAX_PARTS:
        raise ValueError('bornes invalides')
    samples = 0
    for i, part in enumerate(m['parts']):
        if not isinstance(part, dict) or part.get('kind') not in ('audio', 'silence'):
            raise ValueError('partie invalide')
        n = part.get('samples')
        if type(n) is not int or not 0 < n <= 60 * 48000:
            raise ValueError('durée invalide')
        if part['kind'] == 'silence':
            if set(part) != {'kind', 'samples'}:
                raise ValueError('silence invalide')
        else:
            if set(part) != {'kind', 'name', 'size', 'sha256', 'samples'} or part['name'] != f'part-{i:04d}.flac':
                raise ValueError('nom invalide')
            if type(part['size']) is not int or not 0 < part['size'] <= common.MAX_PART or not isinstance(part['sha256'], str) or not re.fullmatch(r'[a-f0-9]{64}', part['sha256']):
                raise ValueError('identité invalide')
            audio = INPUTS / part['name']
            if common.read_regular(audio, common.MAX_PART) != (part['size'], part['sha256']) or common.count_decoded_samples(audio) != n:
                raise ValueError('partie audio incohérente')
        samples += n
    if samples != m['output_samples']:
        raise ValueError('total incohérent')
    return m, digest


def main():
    manifest, digest = load_manifest()
    fifo.INPUTS, fifo.OUTPUTS = INPUTS, OUTPUTS
    fifo.CAP = MAX_OUTPUT
    with tempfile.TemporaryDirectory(prefix='tarjama-silences-') as tmp:
        silence_paths = {}
        total = 0
        for part in manifest['parts']:
            if part['kind'] != 'silence' or part['samples'] in silence_paths:
                continue
            n = part['samples']
            path = Path(tmp) / f'silence-{n}.flac'
            subprocess.run(['ffmpeg', '-nostdin', '-v', 'error', '-threads', '1', '-f', 'lavfi', '-i',
                            'anullsrc=r=48000:cl=mono', '-af', f'atrim=end_sample={n},asetpts=N/SR/TB',
                            '-ac', '1', '-ar', '48000', '-sample_fmt', 's16', '-c:a', 'flac', str(path)],
                           stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
                           check=True, timeout=120)
            size = path.stat().st_size
            total += size
            if size <= 0 or size > MAX_SILENCE_FILE or total > MAX_SILENCE_TEMP or common.count_decoded_samples(path) != n:
                raise ValueError('silence temporaire hors limites')
            silence_paths[n] = path

        def location(_index, part):
            return silence_paths[part['samples']] if part['kind'] == 'silence' else INPUTS / part['name']

        def verify(saved):
            if common.read_regular(INPUTS / 'manifest.json', MAX_MANIFEST) != (len(json_bytes), digest):
                raise ValueError('manifeste modifié pendant encodage')
            for part in saved['parts']:
                if part['kind'] == 'audio' and common.read_regular(INPUTS / part['name'], common.MAX_PART) != (part['size'], part['sha256']):
                    raise ValueError('partie modifiée pendant encodage')

        json_bytes = (INPUTS / 'manifest.json').read_bytes()
        if hashlib.sha256(json_bytes).hexdigest() != digest:
            raise ValueError('manifeste modifié')
        fifo.main(load_manifest=lambda: (manifest, digest), part_path=location, verify_inputs=verify, result_fifo=True)


if __name__ == '__main__':
    main()
