"""Qualification-only one-pass audio producer with a broker-owned FIFO.

The broker must create and read /outputs/voice.flac before starting this
producer, bound and reserve its own output, verify the stream and decode it
before publication or ACK. No production worker invokes this module.
"""
import hashlib
import json
import os
from pathlib import Path
import select
import stat
import subprocess
import tempfile
import threading

import onepass_final_profile as common

INPUTS = Path('/inputs')
OUTPUTS = Path('/outputs')
CAP = 256 * 1024 * 1024


def main(load_manifest=None, part_path=None, verify_inputs=None, result_fifo=False):
    common.INPUTS = INPUTS
    manifest, manifest_sha = (load_manifest or common.load_manifest)()
    fifo = OUTPUTS / 'voice.flac'
    result = OUTPUTS / 'result.json'
    if not stat.S_ISFIFO(os.lstat(fifo).st_mode):
        raise ValueError('sortie FIFO invalide')
    if result_fifo:
        if not stat.S_ISFIFO(os.lstat(result).st_mode):
            raise ValueError('FIFO résultat invalide')
    elif result.exists() or result.is_symlink():
        raise ValueError('sortie résultat invalide')
    # Nonblocking open fails closed if the broker has not started its reader.
    fd = os.open(fifo, os.O_WRONLY | os.O_NONBLOCK | os.O_NOFOLLOW)
    proc = None
    timer = None
    listing_path = None
    try:
        if not stat.S_ISFIFO(os.fstat(fd).st_mode):
            raise ValueError('sortie FIFO invalide')
        with tempfile.NamedTemporaryFile(mode='w', encoding='ascii', prefix='tarjama-audio-', suffix='.txt', delete=False) as listing:
            listing_path = listing.name
            for index, part in enumerate(manifest['parts']):
                path = part_path(index, part) if part_path else INPUTS / part['name']
                listing.write(f"file '{path}'\n")
        proc = subprocess.Popen(['ffmpeg', '-nostdin', '-v', 'error', '-threads', '1', '-f', 'concat', '-safe', '0',
                                 '-protocol_whitelist', 'file,pipe', '-i', listing_path, '-map', '0:a:0',
                                 '-ac', '1', '-ar', '48000', '-sample_fmt', 's16', '-c:a', 'flac', '-f', 'flac', 'pipe:1'],
                                stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL)
        timer = threading.Timer(4 * 3600, proc.kill)
        timer.start()
        digest, count = hashlib.sha256(), 0
        while block := proc.stdout.read(65536):
            count += len(block)
            if count > CAP:
                raise ValueError('quota FLAC dépassé')
            digest.update(block)
            view = memoryview(block)
            while view:
                if not select.select([], [fd], [], 30)[1]:
                    raise TimeoutError('lecteur FIFO indisponible')
                try:
                    n = os.write(fd, view)
                except BlockingIOError:
                    continue
                if n <= 0:
                    raise OSError('écriture interrompue')
                view = view[n:]
        if proc.wait(timeout=60) != 0 or count == 0:
            raise ValueError('encodage interrompu')
        # EOF informs the broker; only its verified reserved copy is usable.
        os.close(fd)
        fd = -1
        if verify_inputs:
            verify_inputs(manifest)
        else:
            for part in manifest['parts']:
                if common.read_regular(INPUTS / part['name'], common.MAX_PART) != (part['size'], part['sha256']):
                    raise ValueError('entrée modifiée pendant encodage')
        metadata = {'version': 1, 'manifest_sha256': manifest_sha, 'size': count,
                    'sha256': digest.hexdigest(), 'samples': manifest['output_samples']}
        encoded = json.dumps(metadata, separators=(',', ':')).encode()
        if result_fifo:
            out = os.open(result, os.O_WRONLY | os.O_NONBLOCK | os.O_NOFOLLOW)
            try:
                if not stat.S_ISFIFO(os.fstat(out).st_mode) or not select.select([], [out], [], 30)[1]:
                    raise ValueError('lecteur résultat indisponible')
                if os.write(out, encoded) != len(encoded):
                    raise OSError('résultat partiel')
            finally:
                os.close(out)
        else:
            tmp = OUTPUTS / 'result.partial'
            out = os.open(tmp, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
            with os.fdopen(out, 'wb') as stream:
                stream.write(encoded)
                stream.flush()
                os.fsync(stream.fileno())
            os.replace(tmp, result)
            common.fsync_dir(OUTPUTS)
    finally:
        if fd >= 0:
            os.close(fd)
        if proc is not None and proc.poll() is None:
            proc.kill()
            proc.wait(timeout=10)
        if proc is not None:
            proc.stdout.close()
        if timer is not None:
            timer.cancel()
        if listing_path is not None:
            os.unlink(listing_path)


if __name__ == '__main__':
    main()
