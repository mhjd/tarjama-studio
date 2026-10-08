"""Read-only aggregation of immutable evidence, including invalid responses."""
import hashlib
import json
from pathlib import Path
import sys

base = Path(sys.argv[1])
rows = []
for directory in sorted(p for p in base.iterdir() if p.is_dir()):
    requests = sorted(directory.glob('request-*.json'))
    responses = sorted(directory.glob('response-*.raw.json'))
    first = json.loads(requests[0].read_text())
    segments = json.loads(first['messages'][1]['content'])['segments']
    source = {s['id']: s for s in json.loads((directory / 'input.json').read_text())}
    selected = [source[s['id']] for s in segments]
    duration = selected[-1]['end_ms'] - selected[0]['start_ms']
    usages = [json.loads(p.read_text()).get('usage') or {} for p in responses]
    complete = len(requests) == len(responses) and all('cost' in u for u in usages)
    cost = sum(u.get('cost', 0) or 0 for u in usages)
    inference = sum((u.get('cost_details') or {}).get('upstream_inference_cost', 0) or 0 for u in usages)
    last = json.loads(responses[-1].read_text()) if responses else {}
    content = (last.get('choices') or [{}])[0].get('message', {}).get('content') or ''
    diagnostic = None
    try:
        diagnostic = json.loads(content[content.index('{'):content.rindex('}') + 1])['segments']
    except (ValueError, KeyError, TypeError):
        pass
    rows.append({
        'run': directory.name, 'model_requested': first['model'],
        'model_returned': last.get('model'), 'reasoning_requested': first.get('reasoning'),
        'reasoning_tokens': sum((u.get('completion_tokens_details') or {}).get('reasoning_tokens', 0) or 0 for u in usages),
        'prompt_sha256': hashlib.sha256(first['messages'][0]['content'].encode()).hexdigest(),
        'source_sha256': hashlib.sha256((directory / 'input.json').read_bytes()).hexdigest(),
        'segments': len(segments), 'duration_ms': duration,
        'validated': (directory / 'translation.json').exists(),
        'diagnostic_segments': len(diagnostic) if diagnostic is not None else None,
        'diagnostic_ids_match': [s.get('id') for s in diagnostic] == [s['id'] for s in segments] if diagnostic is not None else None,
        'requests': len(requests), 'cost_usd': cost, 'cost_complete': complete,
        'inference_usd': inference, 'other_billed_usd': cost-inference,
        'cost_per_hour_usd': cost * 3600000 / duration if complete else None,
        # Same timing convention for successes and failures: first sent body to last received body.
        'elapsed_seconds': responses[-1].stat().st_mtime - requests[0].stat().st_mtime if complete else None,
    })
print(json.dumps(rows, indent=2, ensure_ascii=False))
