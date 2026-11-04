"""Candidat de qualification : assembler des FLAC en un seul encodage.

Entrées/sorties à noms fixes et répertoires privés par travail. Le superviseur
doit fournir les limites cgroup, des entrées immuables et une réservation
admissible ; ce module ne s'active pas dans le worker public.
"""
import fcntl
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import threading

INPUTS = Path("/inputs")
OUTPUTS = Path("/outputs")
CAP = 256 * 1024 * 1024
MAX_PART = 16 * 1024 * 1024
MAX_SAMPLES = 48_000 * 28_800


def read_regular(path, limit):
    fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW)
    try:
        st = os.fstat(fd)
        if not os.path.isfile(path) or st.st_size <= 0 or st.st_size > limit:
            raise ValueError("entrée invalide")
        digest = hashlib.sha256()
        while data := os.read(fd, 65536):
            digest.update(data)
        return st.st_size, digest.hexdigest()
    finally:
        os.close(fd)


def unique(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError("clé dupliquée")
        result[key] = value
    return result


def load_manifest():
    path = INPUTS / "manifest.json"
    size, manifest_sha = read_regular(path, 256 * 1024)
    raw = path.read_bytes()
    if len(raw) != size or hashlib.sha256(raw).hexdigest() != manifest_sha:
        raise ValueError("manifeste modifié")
    m = json.loads(raw, object_pairs_hook=unique)
    if set(m) != {"version", "sample_rate", "output_samples", "parts"} or type(m["version"]) is not int or m["version"] != 1 or type(m["sample_rate"]) is not int or m["sample_rate"] != 48000:
        raise ValueError("manifeste invalide")
    if type(m["output_samples"]) is not int or not 0 < m["output_samples"] <= MAX_SAMPLES or not isinstance(m["parts"], list) or not 1 <= len(m["parts"]) <= 1000:
        raise ValueError("bornes invalides")
    samples = 0
    for index, part in enumerate(m["parts"]):
        if not isinstance(part, dict) or set(part) != {"name", "size", "sha256", "samples"}:
            raise ValueError("partie invalide")
        if part["name"] != f"part-{index:04d}.flac" or type(part["size"]) is not int or type(part["samples"]) is not int or not 0 < part["samples"] <= 60 * 48000 or not isinstance(part["sha256"], str) or not re.fullmatch(r"[a-f0-9]{64}", part["sha256"]):
            raise ValueError("identité de partie invalide")
        if read_regular(INPUTS / part["name"], MAX_PART) != (part["size"], part["sha256"]):
            raise ValueError("empreinte de partie différente")
        # A correct total alone can hide a short part followed by a long one.
        # That would shift the later speech relative to its video timestamps.
        if count_decoded_samples(INPUTS / part["name"]) != part["samples"]:
            raise ValueError("durée de partie différente")
        samples += part["samples"]
    if samples != m["output_samples"]:
        raise ValueError("échantillons incohérents")
    return m, manifest_sha


def fsync_dir(path):
    fd = os.open(path, os.O_RDONLY | os.O_DIRECTORY)
    try:
        os.fsync(fd)
    finally:
        os.close(fd)


def count_decoded_samples(path):
    proc = subprocess.Popen(["ffmpeg", "-nostdin", "-v", "error", "-threads", "1", "-i", str(path), "-map", "0:a:0",
                             "-ac", "1", "-ar", "48000", "-sample_fmt", "s16", "-f", "s16le", "pipe:1"],
                            stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL)
    count = 0
    try:
        while block := proc.stdout.read(65536):
            count += len(block)
            if count > MAX_SAMPLES * 2:
                raise ValueError("sortie audio trop longue")
        if proc.wait(timeout=60) != 0 or count % 2:
            raise ValueError("décodage final invalide")
        return count // 2
    finally:
        if proc.poll() is None:
            proc.kill()
            proc.wait(timeout=10)
        proc.stdout.close()


def main():
    m, manifest_sha = load_manifest()
    lock = os.open(OUTPUTS / ".lock", os.O_CREAT | os.O_RDWR | os.O_NOFOLLOW, 0o600)
    try:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        result, final, partial = OUTPUTS / "result.json", OUTPUTS / "voice.flac", OUTPUTS / "voice.partial"
        if result.is_symlink():
            raise ValueError("checkpoint final invalide")
        if result.exists():
            read_regular(result, 2048)
            data = json.loads(result.read_bytes(), object_pairs_hook=unique)
            if set(data) != {"version", "manifest_sha256", "size", "sha256", "samples"} or data["version"] != 1 or data["manifest_sha256"] != manifest_sha or data["samples"] != m["output_samples"] or read_regular(final, CAP) != (data["size"], data["sha256"]):
                raise ValueError("checkpoint final incohérent")
            return
        # Dedicated private job directory and lock are required. Only files
        # with these fixed names may be removed after an interrupted attempt.
        for stale in (partial, final, OUTPUTS / "result.partial", OUTPUTS / "parts.txt"):
            if stale.exists() or stale.is_symlink():
                if stale.is_symlink() or not stale.is_file():
                    raise ValueError("fichier temporaire invalide")
                stale.unlink()
        listing = "".join(f"file '{INPUTS}/{part['name']}'\n" for part in m["parts"])
        listing_path = OUTPUTS / "parts.txt"
        fd = os.open(listing_path, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
        with os.fdopen(fd, "w", encoding="ascii") as stream:
            stream.write(listing)
            stream.flush()
            os.fsync(stream.fileno())
        fd = os.open(partial, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
        proc = None
        try:
            os.posix_fallocate(fd, 0, CAP)
            if os.fstat(fd).st_blocks * 512 < CAP:
                raise ValueError("réservation insuffisante")
            proc = subprocess.Popen(["ffmpeg", "-nostdin", "-v", "error", "-threads", "1", "-f", "concat", "-safe", "0",
                                     "-protocol_whitelist", "file,pipe", "-i", str(listing_path), "-map", "0:a:0",
                                     "-ac", "1", "-ar", "48000", "-sample_fmt", "s16", "-c:a", "flac", "-f", "flac", "pipe:1"],
                                    stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL)
            # The image also runs under an administrator-enforced job timeout.
            timer = threading.Timer(4 * 3600, proc.kill)
            timer.start()
            digest, count = hashlib.sha256(), 0
            while block := proc.stdout.read(65536):
                count += len(block)
                if count > CAP:
                    raise ValueError("quota FLAC dépassé")
                digest.update(block)
                view = memoryview(block)
                while view:
                    n = os.write(fd, view)
                    if n <= 0:
                        raise OSError("écriture interrompue")
                    view = view[n:]
            if proc.wait(timeout=60) != 0 or not count:
                raise ValueError("encodage interrompu")
            timer.cancel()
            os.ftruncate(fd, count)
            os.fsync(fd)
            os.close(fd)
            fd = -1
            if count_decoded_samples(partial) != m["output_samples"]:
                raise ValueError("nombre d'échantillons invalide")
            for part in m["parts"]:
                if read_regular(INPUTS / part["name"], MAX_PART) != (part["size"], part["sha256"]):
                    raise ValueError("entrée modifiée pendant l'encodage")
            os.replace(partial, final)
            fsync_dir(OUTPUTS)
            metadata = {"version": 1, "manifest_sha256": manifest_sha, "size": count, "sha256": digest.hexdigest(), "samples": m["output_samples"]}
            out = os.open(OUTPUTS / "result.partial", os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
            with os.fdopen(out, "wb") as stream:
                stream.write(json.dumps(metadata, separators=(",", ":")).encode())
                stream.flush()
                os.fsync(stream.fileno())
            os.replace(OUTPUTS / "result.partial", result)
            fsync_dir(OUTPUTS)
        finally:
            if proc is not None and proc.poll() is None:
                proc.kill()
                proc.wait(timeout=10)
            if proc is not None:
                proc.stdout.close()
            if 'timer' in locals():
                timer.cancel()
            if fd >= 0:
                os.close(fd)
    finally:
        os.close(lock)


if __name__ == "__main__":
    main()
