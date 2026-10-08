"""Nine bounded evaluations of real production chunks, never the application DB."""
import json
import os
from pathlib import Path
import subprocess
import time

ROOT = Path(__file__).resolve().parents[3]
BASE = Path(os.environ.get('COMPARISON_OUTPUT') or str(ROOT / 'data/model_outputs/haiku-production-luna-20261008'))
BASE.mkdir(parents=True, exist_ok=False)
ENV = os.environ.copy()
ENV.setdefault('OPENROUTER_API_KEY_FILE', '/etc/vps-agent-secrets/openrouter.api_key')
ENV.setdefault('REFERENCE_CORPUS_DIR', str(ROOT / 'data/reference_corpus/20260925-v2'))
INPUTS = {
    'corpus': ROOT / 'data/model_outputs/luna-comparison-20260924-01/corpus-gpt-6-luna/input.json',
    'sirat': ROOT / 'data/model_outputs/inline-reference-20260930-sirat-chunk0-01/input.json',
}
MODELS = [('luna', 'openai/gpt-6-luna', ''),
          ('haiku', 'anthropic/claude-haiku-4.5', ''),
          ('haiku-medium', 'anthropic/claude-haiku-4.5', 'medium')]
records = []
# USD 0.75 is a stop threshold between runs, not a hard provider spending limit.
# At most nine generations; each uses the production six-request/five-minute bounds.
for fixture, index in [('corpus', 0), ('corpus', 1), ('sirat', 0)]:
    for label, model, effort in MODELS:
        cost = sum((json.loads(p.read_text()).get('usage') or {}).get('cost', 0) or 0
                   for p in BASE.glob('*/response-*.raw.json'))
        if cost >= .75:
            raise SystemExit('Observed cost stop: no further generation')
        output = BASE / f'{fixture}-{index}-{label}'
        print('START', output.name, flush=True)
        start = time.monotonic()
        with (BASE / f'{output.name}.log').open('x') as log:
            try:
                process = subprocess.run([
                    str(ROOT / 'web/.cache/haiku-benchmark'), '--model', model,
                    '--input', str(INPUTS[fixture]), '--chunk-index', str(index),
                    '--output', str(output),
                ] + (['--reasoning', effort] if effort else []), env=ENV, stdout=log, stderr=log, timeout=390)
            except subprocess.TimeoutExpired:
                raise SystemExit('Timed out: no automatic retry or further generation')
        records.append({'run': output.name, 'exit_code': process.returncode,
                        'wall_seconds': time.monotonic() - start})
        with (BASE / 'execution.json').open('w') as file:
            json.dump(records, file, indent=2)
        print('DONE', process.returncode, flush=True)
        if process.returncode and 'Réponse IA' not in (BASE / f'{output.name}.log').read_text():
            raise SystemExit('Transport/configuration failure: no further generation')
        # An invalid output remains failed. Next fixture is an independent test,
        # never a repair or a quota-spending retry of the failed chunk.
print('FINISHED', flush=True)
