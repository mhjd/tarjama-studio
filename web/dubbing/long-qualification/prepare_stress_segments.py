#!/usr/bin/env python3
"""Create bounded, non-user synthetic texts for the private two-hour stress test."""
import argparse
import json
import os

def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", required=True, help="new private JSON file")
    args = parser.parse_args()
    texts = [
        ("هذا نص اصطناعي لا يحتوي على بيانات المستخدمين.", "Ce texte est artificiel et ne contient aucune donnée personnelle."),
        ("هذا اختبار للتوقيت والصمت واستمرار العمل.", "Nous vérifions le temps, les pauses et la reprise du traitement."),
        ("تستمر المحاضرة التجريبية بعد فترة من الصمت.", "La conférence de test reprend après une courte période de silence."),
    ]
    segments = []
    for ordinal in range(240):
        arabic, french = texts[ordinal % len(texts)]
        start = ordinal * 30000
        segments.append({"id": f"stress_{ordinal:04d}", "version": 1, "start_ms": start, "end_ms": start + 20000, "arabic": arabic, "french": french})
    fd = os.open(args.output, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
    with os.fdopen(fd, "w", encoding="utf-8") as output:
        json.dump({"segments": segments}, output, ensure_ascii=False)
        output.write("\n")
    print("PASS_SYNTHETIC_SEGMENTS: 240 segments, 7200 s timeline; media not created")

if __name__ == "__main__":
    main()
