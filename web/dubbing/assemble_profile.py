"""Entrypoint candidat, à exécuter uniquement dans un profil administré isolé.

Aucun chemin ou nom de fichier libre n'est lu depuis le manifeste. Le courtier
reste responsable de la réservation, du tmpfs, des quotas et de l'annulation.
"""
import json
import os
from pathlib import Path
import shutil
import sys
import tempfile

from assemble_units import assemble
from timing import CLIError

MAX_UNIT = 8 * 1024 * 1024
MAX_MANIFEST = 64 * 1024
MAX_OUTPUT = 24 * 1024 * 1024


def run(inputs, outputs, voice):
    inputs, outputs = Path(inputs), Path(outputs)
    if voice not in ('4482', '1770', '6318'):
        raise CLIError('Voix inconnue')
    manifest = inputs/'manifest.json'
    if manifest.is_symlink() or not manifest.is_file() or manifest.stat().st_size > MAX_MANIFEST:
        raise CLIError('Manifeste invalide')
    try:
        data = json.loads(manifest.read_bytes())
    except (ValueError, UnicodeError):
        raise CLIError('Manifeste invalide') from None
    if not isinstance(data, dict) or set(data) != {'version','units'} or type(data['version']) is not int or data['version'] != 1 or not isinstance(data['units'], list) or len(data['units']) != 3:
        raise CLIError('Manifeste invalide')
    target = outputs/'result.mp4'
    result_manifest = outputs/'manifest.json'
    if target.exists() or result_manifest.exists():
        raise CLIError('Sortie existante')
    outputs.mkdir(mode=0o700, parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix='assemble-', dir=outputs) as tmp:
        work = Path(tmp)
        for i, spec in enumerate(data['units']):
            src = inputs/f'unit-{i:04d}.mp4'
            if src.is_symlink() or not src.is_file() or not isinstance(spec, dict) or set(spec) != {'size','sha256'} or type(spec['size']) is not int or not 0 < spec['size'] <= MAX_UNIT or src.stat().st_size != spec['size']:
                raise CLIError('Entrée invalide')
            with src.open('rb') as source, (work/src.name).open('xb') as dest:
                shutil.copyfileobj(source, dest, 1024*1024)
        result = assemble(work, data['units'], max_output_bytes=MAX_OUTPUT, voice_id=voice)
        with (work/'manifest.json').open('x', encoding='utf8') as handle:
            json.dump(result, handle, separators=(',', ':'))
            handle.flush(); os.fsync(handle.fileno())
        # Publication belongs to the broker's private output mount, not a user
        # project. The worker must validate and atomically publish before ACK.
        # The two files do not form an atomic transaction. On a normal error,
        # remove any member already published; a broker must treat a crashed
        # container as failed and clean its entire private output mount.
        video_published = False
        manifest_published = False
        try:
            (work/'assembled.mp4').replace(target)
            video_published = True
            (work/'manifest.json').replace(result_manifest)
            manifest_published = True
            fd = os.open(outputs, os.O_RDONLY)
            try: os.fsync(fd)
            finally: os.close(fd)
        except BaseException:
            if manifest_published: result_manifest.unlink(missing_ok=True)
            if video_published: target.unlink(missing_ok=True)
            raise
    return result


if __name__ == '__main__':
    try:
        if len(sys.argv) != 2:
            raise CLIError('Paramètre de voix invalide')
        run('/inputs', '/outputs', sys.argv[1])
    except Exception:
        print('Assemblage isolé impossible', file=sys.stderr)
        raise SystemExit(1)
