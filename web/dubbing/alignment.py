"""Known French text aligned per take, with exact lexical coverage checks."""
import copy
import math
import re
import unicodedata
from timing import CLIError, voice_slot

def tokens(text):
    text = unicodedata.normalize("NFKD", text.casefold())
    return re.findall(r"[a-z0-9]+", "".join(c for c in text if not unicodedata.combining(c)))



def aligned_rows(rows, group, placement, words, duration):
    """Exact text identity, no fuzzy substitution; reject bad local alignments."""
    result = copy.deepcopy(rows)
    expected = [t for row in result for t in tokens(row["french"])]
    recognized, bounds = [], []
    previous = 0
    for word in words:
        a, b = word["start"], word["end"]
        if not math.isfinite(a) or not math.isfinite(b) or not 0 <= a <= b <= duration + .1 or a < previous - .001:
            raise CLIError("Repères d'alignement locaux invalides.")
        previous = a
        ts = tokens(word["word"])
        recognized.extend(ts)
        bounds.extend([(round(a * 1000), round(b * 1000))] * len(ts))
    if recognized != expected:
        raise CLIError("Le texte aligné ne correspond pas exactement au texte du projet.")
    origin, slot_end = voice_slot(placement)
    cursor = 0
    for row in result:
        count = len(tokens(row["french"]))
        if not count:
            raise CLIError("Sous-titre sans mot alignable.")
        a, b = bounds[cursor][0], bounds[cursor + count - 1][1]
        if b <= a:
            raise CLIError("Sous-titre sans durée fiable : vérifier cette prise.")
        row.update(start_ms=origin + a, end_ms=min(slot_end, origin + b))
        cursor += count
    if any(r["end_ms"] <= r["start_ms"] for r in result) or any(a["end_ms"] > b["start_ms"] for a, b in zip(result, result[1:])):
        raise CLIError("Sous-titres alignés chevauchants/non positifs : vérifier cette prise.")
    return result


def readable_ends(rows, groups, mapped, speech=None):
    """Keep accurate onsets; avoid a blank flash during very short pauses."""
    result = copy.deepcopy(rows)
    by_id = {r["id"]: r for r in result}
    for group_index, (group, placement) in enumerate(zip(groups, mapped)):
        selected = [by_id[sid] for sid in group.ids]
        origin, limit = voice_slot(placement)
        for index, row in enumerate(selected):
            word_end = row["end_ms"]
            next_start = selected[index + 1]["start_ms"] if index + 1 < len(selected) else limit
            gap = next_start - row["end_ms"]
            if index + 1 < len(selected) and 0 <= gap <= 300:
                row["end_ms"] = next_start
            else:
                row["end_ms"] = min(limit, next_start, row["end_ms"] + 120)
            if speech is not None:
                planned_end = row["end_ms"]
                for a, b in speech[group_index]:
                    a, b = origin + a, origin + b
                    if a <= planned_end + 80 and b >= word_end - 80 and b > word_end:
                        # A real spoken tail, not a guessed duration. Never
                        # cross the next caption or the independent take fence.
                        row["end_ms"] = max(row["end_ms"], min(b + 60, word_end + 700, next_start, limit))
    return result
