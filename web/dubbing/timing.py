"""Derived from 3a57a42 local experiments; pure timing, no source-project writes."""
RATE = 48000
import math
from dataclasses import dataclass

class CLIError(ValueError):
    pass

@dataclass
class Paragraph:
    ids: list[str]
    start_ms: int
    end_ms: int
    text: str

def voice_slot(p: Paragraph) -> tuple[int, int]:
    duration = p.end_ms - p.start_ms
    lead, tail = min(350, duration // 10), min(200, duration // 10)
    return p.start_ms + lead, p.end_ms - tail


def atempo(rate: float) -> str:
    if not math.isfinite(rate) or rate <= 0:
        raise CLIError("Vitesse audio invalide")
    factors = []
    while rate > 2:
        factors.append(2.0)
        rate /= 2
    while rate < 0.5:
        factors.append(0.5)
        rate /= 0.5
    factors.append(rate)
    return ",".join(f"atempo={factor:.12g}" for factor in factors)


def timeline(groups, natural_seconds, source_ms, fps, *, intro_ends=None):
    if not groups or len(groups) != len(natural_seconds) or not 1 <= fps <= 120:
        raise CLIError("Paragraphes ou cadence invalides.")
    pieces, remapped = [], []
    source_cursor, output_frames = 0, 0
    def append(start, end, seconds, index=None):
        nonlocal output_frames
        if end <= start or not math.isfinite(seconds) or seconds <= 0:
            raise CLIError("Intervalle de recalage invalide.")
        frames = max(1, math.ceil(seconds * fps))
        a, b = round(output_frames / fps * 1000), round((output_frames + frames) / fps * 1000)
        piece = {"source_start_ms": start, "source_end_ms": end, "output_start_ms": a,
                 "output_end_ms": b, "frames": frames, "paragraph": index,
                 "source_speed": (end - start) / 1000 / (frames / fps)}
        pieces.append(piece)
        output_frames += frames
        return a, b
    for index, (group, natural) in enumerate(zip(groups, natural_seconds)):
        if group.start_ms < source_cursor or group.end_ms > source_ms or natural <= 0:
            raise CLIError("Paragraphes source chevauchants ou hors du média.")
        if group.start_ms > source_cursor:
            append(source_cursor, group.start_ms, (group.start_ms - source_cursor) / 1000)
        source_start = group.start_ms
        if intro_ends and index in intro_ends:
            intro_end = intro_ends[index]
            if not source_start < intro_end < group.end_ms:
                raise CLIError("Introduction hors du paragraphe source.")
            append(source_start, intro_end, (intro_end - source_start) / 1000)
            pieces[-1]["kind"] = "speech_intro"
            source_start = intro_end
        # Reserve 350 ms before and at least 200 ms after the unretimed take.
        a, b = append(source_start, group.end_ms, natural + .550, index)
        remapped.append(Paragraph(group.ids, a, b, group.text))
        source_cursor = group.end_ms
    if source_cursor < source_ms:
        append(source_cursor, source_ms, (source_ms - source_cursor) / 1000)
    return pieces, remapped, round(output_frames / fps * 1000)
