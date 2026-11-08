"""Verify DB-bound checkpoint files before opening the private worker gate."""
import hashlib
import json
import os
import pathlib
import re
import stat

def verify(path, root, expected_count=None):
    data = json.loads(pathlib.Path(path).read_text())
    job, recovery, units = data["job"], data["recovery"], data["units"]
    if expected_count is not None and len(units) != expected_count: raise ValueError("checkpoint count differs")
    if job["id"] != "955d0ec1fa2ba59703cd6d166046e6af" or type(job.get("paragraph_count")) is not int or not 35 <= job["paragraph_count"] <= 1000 or not 70 <= len(units) <= 2*job["paragraph_count"]:
        raise ValueError("checkpoint job or count differs")
    if not all(re.fullmatch(r"[a-f0-9]{32}", str(value)) for value in (data["pin"], recovery["original_pin"], recovery["token"])):
        raise ValueError("invalid pin or recovery identity")
    pins = data.get("historical_pins", [data["pin"], recovery["original_pin"]])
    if not isinstance(pins, list) or len(pins) != len(set(pins)) or any(not isinstance(pin, str) or not re.fullmatch(r"[a-f0-9]{32}", pin) for pin in pins) or data["pin"] not in pins or recovery["original_pin"] not in pins:
        raise ValueError("invalid verified pin set")
    retries = {}
    for retry in data.get("memory_retries", []):
        if not isinstance(retry, dict) or set(retry) != {"ordinal", "phase", "token"} or type(retry["ordinal"]) is not int or not 0 <= retry["ordinal"] < job["paragraph_count"] or retry["phase"] not in ("synthesize", "align") or not isinstance(retry["token"], str) or not re.fullmatch(r"[a-f0-9]{32}", retry["token"]):
            raise ValueError("invalid retry identity")
        key = (retry["ordinal"], retry["phase"])
        if key in retries: raise ValueError("duplicate retry identity")
        retries[key] = retry["token"]
    rootfd = os.open(root, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
    try:
        for index, unit in enumerate(units):
            ordinal, phase = index // 2, ("synthesize" if index % 2 == 0 else "align")
            cp = unit["checkpoint"]
            if unit["ordinal"] != ordinal or unit["phase"] != phase or cp.get("acknowledged") is not True or cp.get("source_pin_id") not in pins or not re.fullmatch(r"[a-f0-9]{64}", cp.get("artifact_sha256", "")):
                raise ValueError("checkpoint identity differs")
            domain = "tarjama-dubbing-v1"
            token = retries.get((ordinal, phase))
            if token is None and ordinal == recovery["ordinal"] and phase == recovery["phase"]: token = recovery["token"]
            if token is not None: domain += "/recovery/" + token
            key = {"Domain":domain, "Job":job["id"], "Owner":job["owner"], "Project":job["project"], "Voice":job["voice"], "Quality":job["quality"], "Recipe":job["recipe"], "Phase":phase, "Version":job["version"], "Generation":job["generation"], "Ordinal":ordinal}
            name = "dub-" + hashlib.sha256(json.dumps(key, ensure_ascii=False, separators=(",", ":")).encode()).hexdigest()
            directory = os.open(name, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW, dir_fd=rootfd)
            try:
                filename, limit = ("audio.wav", 16 << 20) if phase == "synthesize" else ("alignment.json", 1 << 20)
                fd = os.open(filename, os.O_RDONLY | os.O_NOFOLLOW, dir_fd=directory)
                with os.fdopen(fd, "rb") as stream:
                    before = os.fstat(stream.fileno())
                    if not stat.S_ISREG(before.st_mode) or not 0 < before.st_size <= limit: raise ValueError("invalid checkpoint file")
                    digest = hashlib.sha256()
                    for chunk in iter(lambda: stream.read(65536), b""): digest.update(chunk)
                    after = os.fstat(stream.fileno())
                    if (before.st_ino, before.st_size, before.st_mtime_ns, before.st_ctime_ns) != (after.st_ino, after.st_size, after.st_mtime_ns, after.st_ctime_ns) or digest.hexdigest() != cp["artifact_sha256"]:
                        raise ValueError("checkpoint bytes changed")
            finally: os.close(directory)
    finally: os.close(rootfd)
