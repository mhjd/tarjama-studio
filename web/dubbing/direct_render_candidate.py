"""Build an offline single-encode render graph from a trusted timing plan.

Not a broker profile or worker integration. Source, voice and ASS paths are
fixed by the isolated execution environment; no client-provided filters.
"""
import math
from fractions import Fraction

from media import duck_windows_expression
from timing import CLIError, RATE, atempo

MAX_SOURCE_MS = 7_200_000
MAX_PIECES = 1000
MAX_OUTPUT_MS = 28_800_000


def _expression(pieces):
    # Balanced condition tree avoids FFmpeg's deeply nested expression limit.
    def branch(lo, hi):
        if hi - lo == 1:
            p = pieces[lo]
            src = p['source_start_ms'] / 1000
            dst = p['output_start_ms'] / 1000
            speed = (p['source_end_ms'] - p['source_start_ms']) / (p['output_end_ms'] - p['output_start_ms'])
            return f'({dst:.6f}+(T-{src:.6f})/{speed:.12g})'
        mid = (lo + hi) // 2
        boundary = pieces[mid]['source_start_ms'] / 1000
        return f'if(lt(T,{boundary:.6f}),{branch(lo,mid)},{branch(mid,hi)})'
    return branch(0, len(pieces))


def build_graph(pieces, fps_text, windows, bed_db=-24):
    if not isinstance(pieces, list) or not 1 <= len(pieces) <= MAX_PIECES:
        raise CLIError('Plan trop grand ou vide')
    if not isinstance(fps_text, str) or not 1 <= len(fps_text) <= 32:
        raise CLIError('Cadence invalide')
    try:
        fps = Fraction(fps_text)
    except (ValueError, TypeError, ZeroDivisionError):
        raise CLIError('Cadence invalide') from None
    if not 1 <= fps <= 60 or not isinstance(windows, list) or len(windows) > MAX_PIECES or type(bed_db) not in (int, float) or not math.isfinite(bed_db) or not -60 <= bed_db <= 0:
        raise CLIError('Paramètres de rendu invalides')
    prev_src = prev_out = 0
    for p in pieces:
        required = ('source_start_ms', 'source_end_ms', 'output_start_ms', 'output_end_ms')
        if not isinstance(p, dict) or any(type(p.get(k)) is not int for k in required):
            raise CLIError('Plan invalide')
        a, b, c, d = (p[k] for k in required)
        if a != prev_src or c != prev_out or not a < b <= MAX_SOURCE_MS or not c < d <= MAX_OUTPUT_MS:
            raise CLIError('Plan discontinu ou hors limites')
        speed = (b-a)/(d-c)
        if not 0.25 <= speed <= 4:
            raise CLIError('Vitesse hors limites')
        prev_src, prev_out = b, d
    for window in windows:
        if not isinstance(window, (tuple, list)) or len(window) != 2 or any(type(x) is not int for x in window) or not 0 <= window[0] < window[1] <= prev_out:
            raise CLIError('Fenêtre de mixage invalide')
    labels = ''.join(f'[a{i}]' for i in range(len(pieces)))
    graph = [f'[0:a:0]asplit={len(pieces)}{labels}'] if len(pieces) > 1 else ['[0:a:0]anull[a0]']
    for i, p in enumerate(pieces):
        a, b = p['source_start_ms'], p['source_end_ms']
        duration = p['output_end_ms'] - p['output_start_ms']
        speed = (b-a)/duration
        samples = round(duration * RATE / 1000)
        graph.append(f'[a{i}]atrim=start={a/1000:.3f}:end={b/1000:.3f},asetpts=PTS-STARTPTS,'
                     f'aresample={RATE},{atempo(speed)},apad=whole_len={samples},'
                     f'atrim=end_sample={samples},asetpts=PTS-STARTPTS[part{i}]')
    parts = ''.join(f'[part{i}]' for i in range(len(pieces)))
    graph.append(f'{parts}concat=n={len(pieces)}:v=0:a=1[bed0]')
    duck = duck_windows_expression(windows, bed_db)
    graph.append(f"[bed0]loudnorm=I=-20:TP=-3:LRA=11,aresample={RATE},asetnsamples=n=480:p=0,volume='{duck}':eval=frame[bed]")
    graph.append('[1:a:0]aformat=channel_layouts=stereo[voice]')
    graph.append('[bed][voice]amix=inputs=2:duration=first:normalize=0,alimiter=limit=0.89:level=false:latency=true[a]')
    frame_count = round(prev_out * fps / 1000)
    if frame_count <= 0:
        raise CLIError('Durée trop courte')
    expr = _expression(pieces)
    graph.append(f"[0:v:0]setpts=PTS-STARTPTS,setpts='{expr}/TB',fps={fps.numerator}/{fps.denominator},"
                 f'tpad=stop_mode=clone:stop_duration=1,trim=end_frame={frame_count},'
                 'ass=subtitles.ass[v]')
    result = ';\n'.join(graph)
    if len(result.encode()) > 1024*1024 or not math.isfinite(float(fps)):
        raise CLIError('Graphe hors limites')
    return result
