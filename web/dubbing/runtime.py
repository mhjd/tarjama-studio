"""Offline adapters for a future administratively isolated dubbing profile.

No downloads, service activation, host quota changes or user workspace access.
The caller owns a per-operation directory and a prevalidated immutable manifest.
Not wired to the public API until the deployment gates in README are satisfied.
"""
from pathlib import Path
import hashlib
import json
import math
import os
import signal
import subprocess
import wave

from timing import CLIError, atempo


def verify_asset(path, expected_sha256):
    path = Path(path)
    if not path.is_file() or path.is_symlink() or len(expected_sha256) != 64:
        raise CLIError("Actif local non qualifié")
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for block in iter(lambda: handle.read(1024 * 1024), b""):
            digest.update(block)
    if digest.hexdigest() != expected_sha256:
        raise CLIError("Empreinte d'actif différente")
    return path


def bounded_run(command, *, cwd, timeout=900):
    # Broker still enforces CPU/memory/process/disk limits. Do not inherit keys,
    # proxies, Python paths or automatic model-download credentials.
    process = subprocess.Popen(command, cwd=cwd, stdin=subprocess.DEVNULL,
                               stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
                               start_new_session=True,
                               env={"PATH": "/usr/bin:/bin", "LANG": "C.UTF-8",
                                    "HOME": "/tmp", "HF_HUB_OFFLINE": "1",
                                    "OMP_NUM_THREADS": "2"})
    try:
        status = process.wait(timeout=timeout)
    except BaseException:
        os.killpg(process.pid, signal.SIGTERM)
        try:
            process.wait(timeout=5)
        except subprocess.TimeoutExpired:
            os.killpg(process.pid, signal.SIGKILL)
            process.wait()
        raise CLIError("Opération interrompue ; aucun résultat publié") from None
    if status:
        raise CLIError("Opération locale échouée ; diagnostic privé requis")


def synthesize(text, output, *, binary, model, projection, reference, hashes,
               seed, threads=2, max_frames=768):
    if not text.strip() or len(text) > 4000 or threads not in (1, 2, 3, 4):
        raise CLIError("Prise vocale hors limites")
    for name, path in (("binary", binary), ("model", model),
                       ("projection", projection), ("reference", reference)):
        verify_asset(path, hashes[name])
    target = Path(output)
    if target.exists() or target.with_suffix(".partial.wav").exists():
        raise CLIError("Une prise existe déjà ; vérifier son checkpoint")
    partial = target.with_suffix(".partial.wav")
    text_file=target.with_suffix(".text.txt")
    with text_file.open("x",encoding="utf-8") as handle:
        os.chmod(text_file,0o600)
        handle.write(text)
    try:
        # Exact CLI compatibility (including reference conditioning) must be qualified
        # against the administrator's pinned build; this is not an MLX equivalence.
        bounded_run([str(binary), "-m", str(model), "-mm", str(projection),
                     "--tts-speaker-file", str(reference), "--tts-lang", "fr",
                     "--temp", "0.3", "--top-k", "50", "--top-p", "1",
                     "--repeat-penalty", "1.5", "--seed", str(seed),
                     "--threads", str(threads), "-n", str(max_frames),
                     "-f", str(text_file), "--output", str(partial)], cwd=target.parent)
        with wave.open(str(partial), "rb") as audio:
            seconds = audio.getnframes() / audio.getframerate()
            if not 0 < seconds < (max_frames - 2) / 12:
                raise CLIError("Prise vide ou possiblement tronquée")
        partial.replace(target)
    except BaseException:
        partial.unlink(missing_ok=True)
        raise
    finally:
        text_file.unlink(missing_ok=True)
    return {"audio_seconds": seconds, "temperature": 0.3, "threads": threads,
            "max_frames": max_frames, "seed": seed}


class WhisperBaseAligner:
    """Linux CPU counterpart of the prototype's MLX known-text alignment."""
    def __init__(self, model_path, model_sha256):
        verify_asset(model_path, model_sha256)
        import torch
        import whisper
        torch.set_num_threads(2)
        self.torch = torch
        self.model = whisper.load_model(str(model_path), device="cpu")
        if self.model.dims.n_audio_state != 512 or self.model.dims.n_text_state != 512:
            raise CLIError("Whisper Base multilingue requis")
        self.model.set_alignment_heads(b"ABzY8KQ!870{>%RzyTQH3`Q^yNP!>##QT-<FaQ7m")
        from whisper.tokenizer import get_tokenizer
        self.tokenizer = get_tokenizer(True, language="fr", task="transcribe")

    def align(self, audio, text, analysis, duration):
        from whisper.audio import load_audio, log_mel_spectrogram, pad_or_trim, N_FRAMES, N_SAMPLES
        from whisper.timing import find_alignment, merge_punctuations
        if not math.isfinite(duration) or duration <= 0:
            raise CLIError("Durée de prise invalide")
        speed = max(1, duration / 28)
        bounded_run(["ffmpeg", "-nostdin", "-v", "error", "-i", str(audio),
                     "-af", atempo(speed), "-ar", "16000", "-ac", "1",
                     "-c:a", "pcm_s16le", str(analysis)], cwd=Path(analysis).parent, timeout=120)
        samples = load_audio(str(analysis))
        seconds = len(samples) / 16000
        if not 0 < seconds < 30:
            raise CLIError("Analyse hors fenêtre Whisper")
        encoded = self.tokenizer.encode(" " + text.strip())
        if len(encoded) + len(self.tokenizer.sot_sequence) + 2 > self.model.dims.n_text_ctx:
            raise CLIError("Texte trop long pour l'alignement")
        # PyTorch Whisper returns (mel bins, time frames), unlike the MLX
        # prototype's layout. Pad the time axis, never the feature axis.
        mel = pad_or_trim(log_mel_spectrogram(samples, padding=N_SAMPLES), N_FRAMES, axis=-1)
        if tuple(mel.shape) != (self.model.dims.n_mels, N_FRAMES):
            raise CLIError("Dimensions du spectrogramme Whisper invalides")
        with self.torch.inference_mode():
            words = find_alignment(self.model, self.tokenizer, encoded, mel, round(seconds * 100))
        merge_punctuations(words, "\"'“¿([{-", "\"'.。,，!！?？:：”)]}、")
        scale = duration / seconds
        return [{"word": w.word, "start": float(w.start) * scale,
                 "end": float(w.end) * scale, "probability": float(w.probability)}
                for w in words if w.word.strip()]


def cooperative_threads(*, ceiling, other_work, available_memory_bytes, load, required_memory_bytes=4*1024**3):
    """Per-take thread count only; never changes the administered CPU quota.

    Four is a hypothesis to benchmark, not a proven speedup. No automatic
    escalation exists in the worker; deployment must explicitly approve ceiling.
    """
    if ceiling not in (1, 2, 3, 4):
        raise CLIError("Plafond CPU non qualifié")
    if required_memory_bytes <= 0 or available_memory_bytes < required_memory_bytes:
        return 0  # Pause between units; do not try to solve a memory shortage with fewer threads.
    if other_work or load >= 2:
        return min(ceiling, 2)
    return ceiling
