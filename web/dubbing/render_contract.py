"""Validation du contrat candidat d'une prise, sans ouvrir de chemin utilisateur.

Les plafonds sont des limites de qualification, pas une capacité garantie en
production. Ce module ne soumet aucune opération et ne publie aucun fichier.
"""
import hashlib
import json
import math
import re
from pathlib import Path

from alignment import tokens
from timing import CLIError

MAX_CLIP = 64 * 1024 * 1024
MAX_AUDIO = 16 * 1024 * 1024
MAX_JSON = 1024 * 1024
MAX_SOURCE_MS = 60_000
MAX_VOICE_SECONDS = 90
_HASH = re.compile(r"[0-9a-f]{64}\Z")


def _sha(path, limit):
    # The caller supplies private, fixed-name files, not user-provided paths.
    size = path.stat().st_size
    if not 0 < size <= limit:
        raise CLIError("Taille d'entrée hors limites")
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        while block := handle.read(1024 * 1024):
            digest.update(block)
    return size, digest.hexdigest()


def validate_inputs(directory, manifest):
    """Vérifie les identités, les segments et l'alignement avant tout rendu.

    Les durées et empreintes devront aussi être vérifiées sur les flux décodés
    par le profil isolé. La taille de sortie et l'espace libre sont distincts.
    """
    directory = Path(directory)
    if not isinstance(manifest, dict) or set(manifest) != {"version", "source_ms", "voice_seconds", "inputs", "segments"} or type(manifest["version"]) is not int or manifest["version"] != 1:
        raise CLIError("Manifeste de rendu invalide")
    source_ms, duration = manifest["source_ms"], manifest["voice_seconds"]
    if type(source_ms) is not int or not 0 < source_ms <= MAX_SOURCE_MS:
        raise CLIError("Durée source hors limites")
    if type(duration) not in (int, float) or not math.isfinite(duration) or not 0 < duration <= MAX_VOICE_SECONDS:
        raise CLIError("Durée vocale hors limites")
    specs = {"source.mp4": MAX_CLIP, "audio.wav": MAX_AUDIO, "alignment.json": MAX_JSON}
    inputs = manifest["inputs"]
    if not isinstance(inputs, dict) or set(inputs) != set(specs):
        raise CLIError("Entrées de rendu invalides")
    for name, limit in specs.items():
        item = inputs[name]
        if not isinstance(item, dict) or set(item) != {"size", "sha256"} or type(item["size"]) is not int or not isinstance(item["sha256"], str) or not _HASH.fullmatch(item["sha256"]):
            raise CLIError("Identité de fichier invalide")
        path = directory / name
        if path.is_symlink() or not path.is_file():
            raise CLIError("Entrée de rendu indisponible")
        size, digest = _sha(path, limit)
        if (size, digest) != (item["size"], item["sha256"]):
            raise CLIError("Empreinte ou taille différente")
    rows = manifest["segments"]
    if not isinstance(rows, list) or not 1 <= len(rows) <= 1000:
        raise CLIError("Segments invalides")
    expected, seen, previous = [], set(), 0
    for row in rows:
        if not isinstance(row, dict) or set(row) != {"id", "start_ms", "end_ms", "french"}:
            raise CLIError("Segment invalide")
        sid, start, end, french = row["id"], row["start_ms"], row["end_ms"], row["french"]
        if not isinstance(sid, str) or not 1 <= len(sid) <= 128 or sid in seen or type(start) is not int or type(end) is not int or not previous <= start < end <= source_ms or not isinstance(french, str) or not tokens(french):
            raise CLIError("Segment ou horodatage invalide")
        seen.add(sid)
        previous = end
        expected.extend(tokens(french))
    try:
        payload = json.loads((directory / "alignment.json").read_bytes())
        words = payload["words"]
        if not isinstance(words, list) or not words:
            raise ValueError()
        actual, last = [], 0.0
        for word in words:
            text, start, end = word["word"], word["start"], word["end"]
            if not isinstance(text, str) or type(start) not in (int, float) or type(end) not in (int, float) or not math.isfinite(start) or not math.isfinite(end) or not 0 <= start <= end <= duration + .1 or start < last - .001:
                raise ValueError()
            actual.extend(tokens(text))
            last = start
    except (ValueError, TypeError, KeyError, json.JSONDecodeError):
        raise CLIError("Alignement invalide") from None
    if actual != expected:
        raise CLIError("Le texte aligné diffère du texte du projet")
    return True
