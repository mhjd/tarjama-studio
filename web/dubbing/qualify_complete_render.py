"""Offline end-to-end media qualification from actual broker outputs.

The source is read-only. Each WAV and word-alignment JSON must already have
been verified by the qualification broker client. Runs are private and bounded
by the caller's isolated container; this script is not an application worker.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import resource
import shutil
import subprocess
import tempfile
import time
import wave

from alignment import aligned_rows, readable_ends, tokens
from media import final_mux, render_natural_documentary
from speech import analyze_wav
from timing import CLIError, Paragraph, voice_slot


def run(arguments, *, timeout=180, input_data=None, env=None):
    return subprocess.run(arguments, input=input_data, check=True, stdout=subprocess.PIPE,
                          stderr=subprocess.PIPE, timeout=timeout, env=env)


def write_private(path, data):
    if path.exists():
        raise CLIError('Une sortie de qualification existe déjà')
    with path.open('xb') as handle:
        os.chmod(path, 0o600)
        handle.write(data)
        handle.flush()
        os.fsync(handle.fileno())


def speech_regions(audio, output, detector):
    run(['ffmpeg','-nostdin','-v','error','-i',str(audio),'-ar','16000','-ac','1',
         '-c:a','pcm_s16le',str(output)])
    return analyze_wav(output, detector)


def main():
    parser=argparse.ArgumentParser()
    parser.add_argument('--source', type=Path, required=True)
    parser.add_argument('--campaign', type=Path, required=True)
    parser.add_argument('--output', type=Path, required=True)
    parser.add_argument('--s1', type=Path, required=True)
    parser.add_argument('--layout-script', type=Path, required=True)
    parser.add_argument('--voice', action='append', choices=['4482','1770','6318'])
    args=parser.parse_args()
    import webrtcvad
    raw_segments=(args.campaign/'segments.json').read_bytes()
    rows=json.loads(raw_segments)
    segment_sha=hashlib.sha256(raw_segments).hexdigest()
    with args.source.open('rb') as source_handle:
        source_sha=hashlib.file_digest(source_handle, 'sha256').hexdigest()
    state=json.loads((args.campaign/'state.json').read_text())
    if not rows or any(not r.get('french','').strip() for r in rows):
        raise CLIError('Transcription française incomplète')
    start, end=rows[0]['start_ms'], rows[-1]['end_ms']
    if not 0 < end-start <= 60000:
        raise CLIError('Extrait hors limites')
    local_rows=[dict(row, start_ms=row['start_ms']-start, end_ms=row['end_ms']-start) for row in rows]
    source_text=' '.join(r['french'].strip() for r in local_rows)
    if hashlib.sha256((source_text+'\n').encode()).hexdigest()!=state['input_hashes']['text']:
        raise CLIError('Le texte ne correspond pas à la synthèse')
    args.output.mkdir(mode=0o700, parents=True, exist_ok=True)
    voices=args.voice or ['4482','1770','6318']
    if len(set(voices))!=len(voices):raise CLIError('Voix répétée')
    final_report=args.output/'report.json'
    if final_report.exists():
        previous=json.loads(final_report.read_text())
        if [row['voice'] for row in previous['voices']] != voices:
            raise CLIError('Rapport existant pour une autre sélection')
        for row in previous['voices']:
            name=row['voice']; q=state['tasks'][name+'-qwen']; a=state['tasks'][name+'-whisper']
            expected={'source_sha256':source_sha,'segments_sha256':segment_sha,
                      'voice_sha256':q['outputs']['audio.wav']['sha256'],
                      'alignment_sha256':a['outputs']['alignment.json']['sha256']}
            output=args.output/(name+'-dubbed.mp4')
            if row['inputs']!=expected or hashlib.sha256(output.read_bytes()).hexdigest()!=row['mp4_sha256']:
                raise CLIError('Résultat final existant ne correspond pas aux entrées')
        print('REPRISE campagne déjà terminée et vérifiée',flush=True)
        return
    results=[]
    with tempfile.TemporaryDirectory(prefix='tarjama-real-voice-') as temp:
        temp=Path(temp); source=temp/'source.mp4'
        tick=time.monotonic()
        run(['ffmpeg','-nostdin','-v','error','-ss',str(start/1000),'-t',str((end-start)/1000),
             '-i',str(args.source),'-vf','scale=640:-2,fps=24','-c:v','libx264',
             '-preset','ultrafast','-threads','2','-c:a','aac',str(source)])
        extract_seconds=round(time.monotonic()-tick,3)
        tick=time.monotonic()
        source_regions=speech_regions(source,temp/'source-vad.wav',webrtcvad.Vad(2))
        if not source_regions:raise CLIError('Aucune parole détectée dans la source')
        source_vad_seconds=round(time.monotonic()-tick,3)
        probe=json.loads(run(['ffprobe','-v','error','-select_streams','v:0',
                              '-show_entries','stream=width,height','-of','json',str(source)]).stdout)
        width,height=probe['streams'][0]['width'],probe['streams'][0]['height']
        for voice in voices:
            q=state['tasks'].get(voice+'-qwen',{})
            a=state['tasks'].get(voice+'-whisper',{})
            if not q.get('complete') or not a.get('complete'):
                raise CLIError('La synthèse ou son alignement manque : '+voice)
            wav=args.campaign/(voice+'-qwen-audio.wav')
            alignment=args.campaign/(voice+'-whisper-alignment.json')
            for task, filename, path in ((q,'audio.wav',wav),(a,'alignment.json',alignment)):
                if hashlib.sha256(path.read_bytes()).hexdigest()!=task['outputs'][filename]['sha256']:
                    raise CLIError('Empreinte du résultat différente')
            with wave.open(str(wav),'rb') as handle:
                voice_seconds=handle.getnframes()/handle.getframerate()
            if not 0 < voice_seconds < (768-2)/12:
                raise CLIError('Prise vide ou potentiellement tronquée')
            output_mp4=args.output/(voice+'-dubbed.mp4')
            output_report=args.output/(voice+'-results.json')
            expected_input={'source_sha256':source_sha,'segments_sha256':segment_sha,
                            'voice_sha256':q['outputs']['audio.wav']['sha256'],
                            'alignment_sha256':a['outputs']['alignment.json']['sha256']}
            if output_mp4.exists() and output_report.exists():
                previous=json.loads(output_report.read_text())
                if previous.get('inputs')!=expected_input or hashlib.sha256(output_mp4.read_bytes()).hexdigest()!=previous.get('mp4_sha256'):
                    raise CLIError('Un résultat antérieur ne correspond plus aux entrées')
                results.append(previous)
                print('REPRISE',voice,'résultat déjà vérifié',flush=True)
                continue
            if output_mp4.exists() or output_report.exists():
                raise CLIError('Sortie incomplète : conserver et examiner avant reprise')
            cpu_before=resource.getrusage(resource.RUSAGE_CHILDREN)
            words=json.loads(alignment.read_text())['words']
            recognized=[t for word in words for t in tokens(word['word'])]
            expected=[t for row in local_rows for t in tokens(row['french'])]
            if recognized!=expected:
                raise CLIError('Le texte aligné diffère du texte demandé')
            tick=time.monotonic()
            french_regions=speech_regions(wav,temp/(voice+'-vad.wav'),webrtcvad.Vad(2))
            if not french_regions:raise CLIError('Aucune parole française détectée : '+voice)
            vad_seconds=round(time.monotonic()-tick,3)
            group=Paragraph([r['id'] for r in local_rows],0,end-start,source_text)
            work=temp/('work-'+voice)
            tick=time.monotonic()
            manifest=render_natural_documentary(source,[wav],[group],[voice_seconds],end-start,
                                               '24',source_regions,[french_regions],work)
            retime_seconds=round(time.monotonic()-tick,3)
            placement=Paragraph(**manifest['placements'][0])
            slot=voice_slot(placement)
            if not voice_seconds <= (slot[1]-slot[0])/1000 <= voice_seconds+.1:
                raise CLIError('Durée de prise altérée')
            aligned=aligned_rows(local_rows,group,placement,words,voice_seconds)
            aligned=readable_ends(aligned,[group],[placement],[french_regions])
            # This calls the production Go renderer, which invokes the current
            # web S1 helper; it never calls the old experimental CLI grouping.
            payload=json.dumps({'segments':aligned,'width':width,'height':height},ensure_ascii=False).encode()
            env={'PATH':'/usr/bin:/bin','LANG':'C.UTF-8','XDG_CACHE_HOME':'/tmp',
                 'SUBTITLE_LAYOUT_SCRIPT':str(args.layout_script)}
            tick=time.monotonic()
            ass=run([str(args.s1)],timeout=75,input_data=payload,env=env).stdout
            if not ass.startswith(b'[Script Info]') or b'Dialogue:' not in ass:
                raise CLIError('Sous-titres S1 invalides')
            write_private(work/'subtitles.ass',ass)
            s1_seconds=round(time.monotonic()-tick,3)
            tick=time.monotonic()
            final_mux(work,manifest['duck_windows'],voice_id=voice)
            mux_seconds=round(time.monotonic()-tick,3)
            tick=time.monotonic()
            run(['ffmpeg','-nostdin','-v','error','-i',str(work/'dubbed.mp4'),'-f','null','-'])
            decode_seconds=round(time.monotonic()-tick,3)
            if not 0 < (work/'dubbed.mp4').stat().st_size <= 64*1024*1024:
                raise CLIError('Rendu de qualification vide ou trop volumineux')
            destination=output_mp4
            partial=destination.with_suffix('.mp4.partial')
            if partial.exists():raise CLIError('Fichier partiel à examiner avant reprise')
            with partial.open('xb') as out, (work/'dubbed.mp4').open('rb') as source_file:
                os.chmod(partial,0o600);shutil.copyfileobj(source_file,out);out.flush();os.fsync(out.fileno())
            partial.replace(destination)
            # Timings only, without source text or user identities in logs.
            confidence=[float(w['probability']) for w in words if 'probability' in w]
            cpu_after=resource.getrusage(resource.RUSAGE_CHILDREN)
            temporary_bytes=sum(path.stat().st_size for path in temp.rglob('*') if path.is_file())
            results.append({'voice':voice,'inputs':expected_input,
                'cpu_seconds_render':round(cpu_after.ru_utime+cpu_after.ru_stime-cpu_before.ru_utime-cpu_before.ru_stime,3),
                'temporary_bytes_observed':temporary_bytes,
                'source_seconds':(end-start)/1000,'voice_seconds':round(voice_seconds,3),
                'dubbed_seconds':manifest['duration_ms']/1000,'synthesis_seconds':q['elapsed_seconds'],
                'alignment_seconds':a['elapsed_seconds'],'source_vad_seconds':source_vad_seconds,
                'french_vad_seconds':vad_seconds,'retime_seconds':retime_seconds,'s1_seconds':s1_seconds,
                'mux_seconds':mux_seconds,'decode_seconds':decode_seconds,'extract_seconds':extract_seconds,
                'source_speeds':[round(p['source_speed'],3) for p in manifest['pieces']],
                'intro_cues':manifest['intro_cues'], 'voice_slot_ms':list(slot),
                'duck_windows_ms':manifest['duck_windows'],
                'aligned_boundaries':[{'id':r['id'],'start_ms':r['start_ms'],'end_ms':r['end_ms']} for r in aligned],
                's1_cues':ass.count(b'Dialogue:'),'aligned_segments':len(aligned),'aligned_words':len(words),
                'whisper_mean_confidence':round(sum(confidence)/len(confidence),3) if confidence else None,
                'mp4_sha256':hashlib.sha256(destination.read_bytes()).hexdigest(),
                'mp4_bytes':destination.stat().st_size})
            write_private(output_report,json.dumps(results[-1],ensure_ascii=False,indent=2).encode())
            print('RENDU',voice,'seconds',results[-1]['dubbed_seconds'],flush=True)
    peak=Path('/sys/fs/cgroup/memory.peak')
    report={'method':'Same source excerpt and text; separate Qwen reference WAV per voice',
            'notes':['The broker uses audio reference only; it is not MLX text-conditioned cloning',
                     'Whisper aligns known text; confidence does not prove intelligibility or fidelity',
                     'No subjective human listening evaluation is implied'], 'voices':results}
    if peak.is_file():report['container_memory_peak_bytes']=int(peak.read_text().strip())
    write_private(args.output/'report.json',(json.dumps(report,ensure_ascii=False,indent=2)+'\n').encode())

if __name__=='__main__':
    main()
