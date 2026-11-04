"""Strict USTAR input to one FLAC FIFO. Qualification only; no extraction."""
import hashlib
import json
import os
from pathlib import Path
import re
import select
import stat
import subprocess
import threading

import onepass_final_profile as common

INPUTS = Path('/inputs')
OUTPUTS = Path('/outputs')
MAX_TAR = 1024 * 1024 * 1024
MAX_OUTPUT = 768 * 1024 * 1024
MAX_SAMPLES = 7200 * 48000
MAX_PARTS = 1000


def manifest():
    path = INPUTS / 'manifest.json'
    size, digest = common.read_regular(path, 256 * 1024)
    raw = path.read_bytes()
    if len(raw) != size or hashlib.sha256(raw).hexdigest() != digest:
        raise ValueError('manifeste modifié')
    m = json.loads(raw, object_pairs_hook=common.unique)
    if not isinstance(m, dict) or set(m) != {'version', 'sample_rate', 'output_samples', 'parts'} or type(m['version']) is not int or m['version'] != 2 or type(m['sample_rate']) is not int or m['sample_rate'] != 48000:
        raise ValueError('manifeste invalide')
    if type(m['output_samples']) is not int or not 0 < m['output_samples'] <= MAX_SAMPLES or not isinstance(m['parts'], list) or not 1 <= len(m['parts']) <= MAX_PARTS:
        raise ValueError('bornes invalides')
    total, tar_size = 0, 1024
    for i, part in enumerate(m['parts']):
        if not isinstance(part, dict) or part.get('kind') not in ('audio', 'silence'):
            raise ValueError('partie invalide')
        samples = part.get('samples')
        if type(samples) is not int or not 0 < samples <= 60 * 48000:
            raise ValueError('durée invalide')
        if part['kind'] == 'silence':
            if set(part) != {'kind', 'samples'}: raise ValueError('silence invalide')
        else:
            if set(part) != {'kind', 'name', 'size', 'sha256', 'samples'} or part['name'] != f'part-{i:04d}.flac': raise ValueError('nom invalide')
            if type(part['size']) is not int or not 0 < part['size'] <= 16 * 1024 * 1024 or not isinstance(part['sha256'], str) or not re.fullmatch(r'[a-f0-9]{64}', part['sha256']): raise ValueError('identité invalide')
            tar_size += 512 + ((part['size'] + 511) // 512) * 512
        total += samples
    if total != m['output_samples'] or tar_size > MAX_TAR: raise ValueError('total invalide')
    return m, digest, size, tar_size


def exact(stream, n):
    data = bytearray()
    while len(data) < n:
        chunk = stream.read(n - len(data))
        if not chunk: raise ValueError('archive tronquée')
        data.extend(chunk)
    return bytes(data)


def octal(field):
    value = field.strip(b' \0')
    if not value or not re.fullmatch(b'[0-7]+', value): raise ValueError('nombre TAR invalide')
    return int(value, 8)


def header(stream, part):
    h = exact(stream, 512)
    if h[257:263] != b'ustar\0' or h[263:265] != b'00' or h[156:157] not in (b'0', b'\0'):
        raise ValueError('type TAR interdit')
    if h[345:500].strip(b'\0') or h[157:257].strip(b'\0'):
        raise ValueError('chemin ou lien interdit')
    if h[:100] != part['name'].encode('ascii').ljust(100, b'\0') or octal(h[124:136]) != part['size']:
        raise ValueError('membre inattendu')
    if octal(h[148:156]) != sum(h[:148]) + 8 * 32 + sum(h[156:]):
        raise ValueError('checksum TAR invalide')


def fifo_writer(path):
    if not stat.S_ISFIFO(os.lstat(path).st_mode): raise ValueError('FIFO invalide')
    fd = os.open(path, os.O_WRONLY | os.O_NONBLOCK | os.O_NOFOLLOW)
    if not stat.S_ISFIFO(os.fstat(fd).st_mode): os.close(fd); raise ValueError('FIFO invalide')
    return fd


def write_fifo(fd, data):
    view = memoryview(data)
    while view:
        if not select.select([], [fd], [], 30)[1]: raise TimeoutError('FIFO bloquée')
        try: n = os.write(fd, view)
        except BlockingIOError: continue
        if n <= 0: raise OSError('FIFO interrompue')
        view = view[n:]


def main():
    m, manifest_sha, manifest_size, tar_size = manifest()
    archive_fd = os.open(INPUTS / 'parts.tar', os.O_RDONLY | os.O_NOFOLLOW)
    voice_fd = -1; encoder = None; feeder = None; children = []; failures = []
    try:
        st = os.fstat(archive_fd)
        if not stat.S_ISREG(st.st_mode) or st.st_size != tar_size: raise ValueError('taille TAR invalide')
        voice_fd = fifo_writer(OUTPUTS / 'voice.flac')
        # Confirm the result FIFO exists, without opening it before audio EOF.
        if not stat.S_ISFIFO(os.lstat(OUTPUTS / 'result.json').st_mode): raise ValueError('FIFO résultat invalide')
        encoder = subprocess.Popen(['ffmpeg','-nostdin','-v','error','-threads','1','-f','s16le','-ar','48000','-ac','1','-i','pipe:0','-c:a','flac','-f','flac','pipe:1'],stdin=subprocess.PIPE,stdout=subprocess.PIPE,stderr=subprocess.DEVNULL)
        children.append(encoder)
        def feed():
            try:
                with os.fdopen(os.dup(archive_fd), 'rb') as archive:
                    for part in m['parts']:
                        if part['kind'] == 'silence':
                            remaining = part['samples'] * 2
                            zeros = bytes(65536)
                            while remaining:
                                n = min(remaining, len(zeros)); encoder.stdin.write(zeros[:n]); remaining -= n
                            continue
                        header(archive, part)
                        decoder = subprocess.Popen(['ffmpeg','-nostdin','-v','error','-threads','1','-i','pipe:0','-f','s16le','-ac','1','-ar','48000','pipe:1'],stdin=subprocess.PIPE,stdout=subprocess.PIPE,stderr=subprocess.DEVNULL)
                        children.append(decoder); err = []; digest = hashlib.sha256()
                        def pump():
                            try:
                                remaining = part['size']
                                while remaining:
                                    block = exact(archive, min(remaining, 65536)); digest.update(block); decoder.stdin.write(block); remaining -= len(block)
                                decoder.stdin.close()
                            except Exception as e:
                                err.append(e)
                                try: decoder.stdin.close()
                                except Exception: pass
                        incoming = threading.Thread(target=pump, daemon=True); incoming.start()
                        decoded = 0
                        while block := decoder.stdout.read(65536):
                            decoded += len(block)
                            if decoded > part['samples'] * 2: raise ValueError('audio trop long')
                            encoder.stdin.write(block)
                        decoder.stdout.close()
                        incoming.join(timeout=30)
                        if incoming.is_alive() or err or decoder.wait(timeout=30) != 0 or decoded != part['samples'] * 2 or digest.hexdigest() != part['sha256']:
                            raise ValueError('partie audio invalide')
                        children.remove(decoder)
                        pad = (-part['size']) % 512
                        if pad and any(exact(archive, pad)): raise ValueError('padding TAR invalide')
                    if any(exact(archive, 1024)) or archive.read(1): raise ValueError('fin TAR invalide')
                encoder.stdin.close()
            except Exception as e:
                failures.append(e)
                if encoder.poll() is None: encoder.kill()
        feeder = threading.Thread(target=feed, daemon=True); feeder.start()
        digest = hashlib.sha256(); count = 0
        while block := encoder.stdout.read(65536):
            count += len(block)
            if count > MAX_OUTPUT: raise ValueError('quota FLAC dépassé')
            digest.update(block); write_fifo(voice_fd, block)
        if encoder.wait(timeout=60) != 0: raise ValueError('encodeur interrompu')
        feeder.join(timeout=60)
        if feeder.is_alive() or failures or count == 0: raise ValueError('flux incomplet')
        if common.read_regular(INPUTS / 'manifest.json', 256 * 1024) != (manifest_size, manifest_sha): raise ValueError('manifeste modifié')
        os.close(voice_fd); voice_fd = -1
        receipt = json.dumps({'version':1,'manifest_sha256':manifest_sha,'size':count,'sha256':digest.hexdigest(),'samples':m['output_samples']},separators=(',',':')).encode()
        out = fifo_writer(OUTPUTS / 'result.json')
        try: write_fifo(out, receipt)
        finally: os.close(out)
    finally:
        if voice_fd >= 0: os.close(voice_fd)
        for child in children:
            if child.poll() is None: child.kill()
        for child in children:
            try: child.wait(timeout=10)
            except subprocess.TimeoutExpired: pass
        if encoder is not None and encoder.stdout is not None: encoder.stdout.close()
        if feeder is not None: feeder.join(timeout=10)
        os.close(archive_fd)


if __name__ == '__main__': main()
