"""Measure rendering with existing speech; this does not qualify TTS or ASR.

Run only in a resource-limited, offline container with a private output directory.
The provided takes can be unrelated to the video. They must never be presented
as a faithful translation; the rendered text is an explicit test watermark.
"""
import argparse
import json
import os
from pathlib import Path
import re
import resource
import subprocess
import tempfile
import time
import wave

from media import final_mux, render_natural_documentary
from timing import CLIError, Paragraph, voice_slot


def command(arguments, *, timeout=120):
    return subprocess.run(arguments, check=True, stdout=subprocess.PIPE,
                          stderr=subprocess.PIPE, timeout=timeout)


def active_energy(path, duration):
    # Energy-based measurement only. This is deliberately not a WebRTC VAD and
    # its intervals must never be used to claim speech detection is qualified.
    run = command(['ffmpeg', '-nostdin', '-hide_banner', '-i', str(path),
                   '-af', 'silencedetect=noise=-35dB:d=0.25', '-f', 'null', '-'])
    events = re.findall(r'silence_(start|end):\s*([0-9.]+)', run.stderr.decode('utf-8', 'replace'))
    spans, start = [], 0
    for kind, value in events:
        point = min(duration, max(0, round(float(value) * 1000)))
        if kind == 'start':
            if point > start:
                spans.append((start, point))
        else:
            start = point
    if start < duration and (not events or events[-1][0] != 'start'):
        spans.append((start, duration))
    return [(a, b) for a, b in spans if b - a >= 120]


def directory_bytes(path):
    return sum(p.stat().st_size for p in path.rglob('*') if p.is_file())


def run_case(source, take, offset, directory, *, leading_silence=False):
    result = {'source_offset_seconds': offset, 'reference_voice': 'unknown',
              'tts_and_asr_executed': False, 'audio_text_correspondence_verified': False,
              'activity_detector': 'ffmpeg silencedetect; not a voice activity detector',
              'source_seconds': 10, 'leading_silence_injected': leading_silence, 'phases_seconds': {}}
    started = time.monotonic()
    cpu_before = resource.getrusage(resource.RUSAGE_CHILDREN)
    clip = directory / 'source.mp4'
    tick = time.monotonic()
    source_command = ['ffmpeg', '-nostdin', '-v', 'error', '-ss', str(offset), '-t', '10',
                      '-i', str(source), '-vf', 'scale=640:-2,fps=24', '-c:v', 'libx264',
                      '-preset', 'ultrafast', '-threads', '2', '-c:a', 'aac']
    if leading_silence:
        source_command += ['-af', "volume=0:enable='between(t,0,2)'"]
    command([*source_command, str(clip)])
    result['phases_seconds']['extract'] = round(time.monotonic() - tick, 3)
    with wave.open(str(take), 'rb') as audio:
        take_seconds = audio.getnframes() / audio.getframerate()
    tick = time.monotonic()
    src_activity = active_energy(clip, 10000)
    fr_activity = active_energy(take, round(take_seconds * 1000))
    if not src_activity or not fr_activity:
        raise CLIError('Signal insuffisant pour cet essai technique')
    result['phases_seconds']['energy_detection'] = round(time.monotonic() - tick, 3)
    result['french_voice_seconds'] = round(take_seconds, 3)
    result['source_active_ms'] = sum(b-a for a,b in src_activity)
    result['french_active_ms'] = sum(b-a for a,b in fr_activity)
    tick = time.monotonic()
    group = Paragraph(['test'], 0, 10000, 'Texte non aligné pour essai technique')
    work = directory / 'work'
    manifest = render_natural_documentary(clip, [take], [group], [take_seconds],
                                         10000, '24', src_activity, [fr_activity], work)
    result['phases_seconds']['retime_and_assembly'] = round(time.monotonic() - tick, 3)
    result['output_seconds'] = manifest['duration_ms'] / 1000
    slot_start, slot_end = voice_slot(Paragraph(**manifest['placements'][0]))
    result['voice_slot_seconds'] = (slot_end-slot_start)/1000
    with wave.open(str(work/'voice.wav'), 'rb') as voice:
        prefix = voice.readframes(round(slot_start * voice.getframerate() / 1000))
        if any(prefix):
            raise CLIError('La voix française commence avant son créneau')
    result['french_silent_before_slot'] = True
    if result['voice_slot_seconds'] < take_seconds or result['voice_slot_seconds'] - take_seconds > .1:
        raise CLIError('La prise ne conserve pas sa durée naturelle')
    result['intro'] = manifest['intro_cues']
    if leading_silence and (not result['intro'] or result['intro'][0]['speech_start_ms'] < 1900
                            or result['intro'][0]['intro_end_ms'] < 3400):
        raise CLIError('Le silence initial a été compté comme de la parole')
    result['source_speeds'] = [round(p['source_speed'], 3) for p in manifest['pieces']]
    (work/'subtitles.ass').write_text('''[Script Info]\nScriptType: v4.00+\nPlayResX: 640\nPlayResY: 360\n[V4+ Styles]\nFormat: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\nStyle: Default,DejaVu Sans,18,&HFFFFFF,&HFFFFFF,&H000000,&H000000,0,0,0,0,100,100,0,0,3,1,0,2,5,5,5,1\n[Events]\nFormat: Layer, Start, End, Style, Text\nDialogue: 0,0:00:00.00,0:01:00.00,Default,ESSAI TECHNIQUE - AUDIO NON SYNCHRONISE\n''')
    tick = time.monotonic()
    final_mux(work, manifest['duck_windows'])
    result['phases_seconds']['mix_and_encode'] = round(time.monotonic() - tick, 3)
    result['peak_working_bytes_observed'] = directory_bytes(directory)
    tick = time.monotonic()
    check = command(['ffmpeg','-nostdin','-hide_banner','-i',str(work/'dubbed.mp4'),
                     '-af','volumedetect','-f','null','-'])
    peak = re.search(r'max_volume:\s*(-?[0-9.]+) dB', check.stderr.decode('utf-8', 'replace'))
    if not peak:
        raise CLIError('Niveau audio final non mesurable')
    result['decoded_sample_peak_db'] = float(peak.group(1))
    if result['decoded_sample_peak_db'] >= 0 or result['decoded_sample_peak_db'] < -50:
        raise CLIError('Niveau audio final saturé ou trop faible')
    result['phases_seconds']['decode_check'] = round(time.monotonic() - tick, 3)
    result['mp4_bytes'] = (work/'dubbed.mp4').stat().st_size
    after = resource.getrusage(resource.RUSAGE_CHILDREN)
    result['cpu_seconds_children'] = round(after.ru_utime + after.ru_stime - cpu_before.ru_utime - cpu_before.ru_stime, 3)
    result['elapsed_seconds'] = round(time.monotonic() - started, 3)
    result['max_child_rss_kib'] = after.ru_maxrss
    return result


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--source', type=Path, required=True)
    parser.add_argument('--takes', type=Path, nargs=3, required=True)
    parser.add_argument('--output', type=Path, required=True)
    parser.add_argument('--check-silence', action='store_true')
    args = parser.parse_args()
    if args.output.exists():
        raise CLIError('Le rapport existe déjà')
    report = {'method': 'Real pre-existing Qwen takes and real original audio; intentionally unrelated',
              'limits': ['No model inference', 'No known-text Whisper alignment',
                         'No linguistic or subjective quality evaluation', 'No VAD qualification'],
              'cases': []}
    for offset, take in zip([300, 900, 1800], args.takes):
        with tempfile.TemporaryDirectory(prefix='dubbing-media-') as temp:
            report['cases'].append(run_case(args.source, take, offset, Path(temp)))
    if args.check_silence:
        with tempfile.TemporaryDirectory(prefix='dubbing-silence-') as temp:
            report['cases'].append(run_case(args.source, args.takes[0], 300, Path(temp),
                                            leading_silence=True))
    peak = Path('/sys/fs/cgroup/memory.peak')
    if peak.is_file():
        report['container_memory_peak_bytes'] = int(peak.read_text().strip())
    args.output.write_text(json.dumps(report, indent=2, ensure_ascii=False)+'\n')
    os.chmod(args.output, 0o600)
    print(json.dumps(report, ensure_ascii=False))


if __name__ == '__main__':
    main()
