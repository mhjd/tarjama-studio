"""Candidat local : assembler des unités MP4 privées déjà validées.

Les plafonds disque/CPU, la réservation et l'isolation sont la responsabilité
obligatoire du profil administré. Ne constitue pas un exécuteur de production.
"""
import hashlib
from fractions import Fraction
import json
import math
import os
from pathlib import Path
import subprocess

from media import voice_credit
from runtime import bounded_run
from timing import CLIError

MAX_UNITS = 512
MAX_UNIT_BYTES = 64 * 1024 * 1024
MAX_TOTAL_BYTES = 512 * 1024 * 1024


def _digest(path):
    h = hashlib.sha256()
    with path.open('rb') as f:
        while data := f.read(1024 * 1024):
            h.update(data)
    return h.hexdigest()


def _probe(path):
    try:
        result = subprocess.run(['ffprobe', '-v', 'error', '-show_entries',
            'stream=codec_type,codec_name,width,height,pix_fmt,r_frame_rate,sample_rate,channels,channel_layout:format=duration',
            '-of', 'json', str(path)], stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
            stderr=subprocess.DEVNULL, timeout=30, check=True,
            env={'PATH':'/usr/bin:/bin','LANG':'C.UTF-8'})
        if len(result.stdout) > 32768:
            raise ValueError()
        payload = json.loads(result.stdout)
        streams = payload['streams']
        video = [s for s in streams if s.get('codec_type') == 'video']
        audio = [s for s in streams if s.get('codec_type') == 'audio']
        if len(streams) != 2 or len(video) != 1 or len(audio) != 1:
            raise ValueError()
        v, a = video[0], audio[0]
        if v['codec_name'] != 'h264' or a['codec_name'] != 'aac':
            raise ValueError()
        duration = float(payload['format']['duration'])
        if not math.isfinite(duration) or not 0 < duration <= 14400:
            raise ValueError()
        signature = (v['codec_name'], v['width'], v['height'], v['pix_fmt'], v['r_frame_rate'],
                     a['codec_name'], a['sample_rate'], a['channels'], a.get('channel_layout'))
        return signature, duration
    except (subprocess.SubprocessError, OSError, KeyError, TypeError, ValueError):
        raise CLIError('Unité vidéo invalide ou illisible') from None


def assemble(directory, fingerprints, *, max_output_bytes, voice_id="4482", input_directory=None):
    """Assemble les seuls noms générés par le serveur unit-NNNN.mp4.

    Les limites ici ne remplacent pas un quota physique et une réservation. Les
    fichiers source et destination doivent se trouver sur le stockage privé du
    travail. N'accepte ni nom ni option FFmpeg fournis par un utilisateur.
    """
    directory = Path(directory)
    input_directory = Path(input_directory) if input_directory is not None else directory
    if any(c in str(input_directory.resolve()) for c in ("\n", "\r", "'", "\\")):
        raise CLIError("Répertoire d’entrée invalide")
    if not isinstance(fingerprints, list) or not 1 <= len(fingerprints) <= MAX_UNITS:
        raise CLIError('Nombre d’unités invalide')
    if type(max_output_bytes) is not int or not 0 < max_output_bytes <= MAX_TOTAL_BYTES:
        raise CLIError('Limite de sortie invalide')
    credits = voice_credit(voice_id)
    signature, total, durations = None, 0, []
    for index, expected in enumerate(fingerprints):
        path = input_directory / f'unit-{index:04d}.mp4'
        if path.is_symlink() or not path.is_file() or not isinstance(expected, dict) or set(expected) != {'size', 'sha256'}:
            raise CLIError('Identité d’unité invalide')
        size = path.stat().st_size
        if type(expected['size']) is not int or size != expected['size'] or not 0 < size <= MAX_UNIT_BYTES or _digest(path) != expected['sha256']:
            raise CLIError('Empreinte ou taille d’unité différente')
        total += size
        if total > MAX_TOTAL_BYTES:
            raise CLIError('Unités trop volumineuses')
        fmt, duration = _probe(path)
        if signature is not None and signature != fmt:
            raise CLIError('Formats d’unités incompatibles')
        signature = fmt
        durations.append(duration)
    target, partial, listing = directory/'assembled.mp4', directory/'assembled.partial.mp4', directory/'units.concat'
    if any(path.exists() or path.is_symlink() for path in (target, partial, listing)):
        raise CLIError('Sortie existante : reprise explicite requise')
    try:
        with listing.open('x', encoding='ascii') as handle:
            os.chmod(listing, 0o600)
            for i in range(len(fingerprints)):
                path = (input_directory / f"unit-{i:04d}.mp4").resolve()
                handle.write(f"file '{path}'\n")
        # Re-encode at the input frame rate: repeated stream-copy concatenation
        # can alter timestamp cadence, making its own outputs incompatible.
        rate = Fraction(signature[4])
        if not 1 <= rate <= 120:
            raise CLIError('Cadence invalide')
        bounded_run(['ffmpeg','-nostdin','-v','error','-f','concat','-safe','0','-protocol_whitelist','file,pipe','-i',str(listing),
                     '-map','0:v:0','-map','0:a:0','-vf',f'fps={rate.numerator}/{rate.denominator}',
                     '-c:v','libx264','-preset','fast','-crf','18','-threads','2','-pix_fmt','yuv420p',
                     '-c:a','aac','-ar',signature[6],'-movflags','+faststart',
                     '-metadata','comment='+credits,'-fs',str(max_output_bytes),str(partial)], cwd=directory)
        if not partial.is_file() or not 0 < partial.stat().st_size < max_output_bytes - min(65536, max_output_bytes // 4):
            raise CLIError('Sortie vide ou plafond atteint')
        out_signature, actual = _probe(partial)
        expected_duration = sum(durations)
        if out_signature != signature or abs(actual-expected_duration) > max(.15, .06*len(durations)):
            raise CLIError('Durée ou format assemblé incohérent')
        bounded_run(['ffmpeg','-nostdin','-v','error','-i',str(partial),'-f','null','-'],cwd=directory)
        with partial.open('rb') as handle:
            os.fsync(handle.fileno())
        sha, size = _digest(partial), partial.stat().st_size
        partial.replace(target)
        fd = os.open(directory, os.O_RDONLY)
        try: os.fsync(fd)
        finally: os.close(fd)
        return {'size':size, 'sha256':sha, 'duration_seconds':actual, 'units':len(durations)}
    finally:
        partial.unlink(missing_ok=True)
        listing.unlink(missing_ok=True)
