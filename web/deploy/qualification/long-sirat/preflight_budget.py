#!/usr/bin/env python3
"""Read-only Sirat sizing; estimates are not a physical reservation."""
import hashlib
import json
import os
from pathlib import Path

SOURCE = Path('/home/codex/.tarjama-sirat-grouping-input/source.mp4')
SEGMENTS = Path('/home/codex/.tarjama-sirat-grouping-input/segments.json')
DISK = Path('/srv/vps-storage')
SHA = '81eb39de20e5bd422be10f984a70e620f6b59fa12a65191c8243f9f35b8d54fa'
SIZE = 315186658
FLOOR = 10 * 1024**3
STOP = 11 * 1024**3
BROKER_LIMIT = 20 * 1024**3


def inspect(source=SOURCE, segments=SEGMENTS, disk=DISK):
    with source.open('rb') as stream:
        digest = hashlib.file_digest(stream, 'sha256').hexdigest()
        st = os.fstat(stream.fileno())
    if st.st_size != SIZE or digest != SHA: raise ValueError('source identity mismatch')
    doc = json.loads(segments.read_text())
    rows = doc.get('segments')
    if not isinstance(rows, list) or len(rows) != 966: raise ValueError('segment count mismatch')
    stat = os.statvfs(disk); available = stat.f_bavail * stat.f_frsize
    words = sum(len((row.get('french') or '').split()) for row in rows)
    latest = max(row.get('end_ms', 0) for row in rows)
    # Historical first-hour rendered-video ratio, not an estimate guarantee.
    old_input, old_output = 315186658, 511751461
    return {'source_bytes': st.st_size, 'source_sha256': digest, 'segments': len(rows),
            'french_words': words, 'last_segment_end_ms': latest, 'annex_free_bytes': available,
            'floor_bytes': FLOOR, 'watchdog_stop_bytes': STOP, 'broker_reservation_limit_bytes': BROKER_LIMIT,
            'headroom_above_floor_bytes': max(0, available - FLOOR),
            'historical_video_ratio': round(old_output / old_input, 3),
            'historical_ratio_projection_bytes': (st.st_size * old_output) // old_input,
            'status': 'requires_admin_pin_profiles_phase_reservation_and_live_monitor',
            'output_duration_flac_size_and_real_peak': 'unknown_until_synthesis_and_real_plan'}

if __name__ == '__main__':
    print(json.dumps(inspect(), indent=2))
