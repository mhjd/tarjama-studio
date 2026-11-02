"""Candidat hors production : rendu borné d'une prise par profil isolé.

Le point d'entrée public du profil ne reçoit qu'une voix énumérée et utilise
/inputs et /outputs. Le courtier doit imposer les quotas et l'isolation.
"""
import hashlib
import json
import math
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import wave

from alignment import aligned_rows, readable_ends
from media import final_mux, render_natural_documentary
from render_contract import validate_inputs
from speech import analyze_wav
from timing import CLIError, Paragraph, voice_slot

MAX_MANIFEST = 64 * 1024
MAX_SOURCE = 8 * 1024 * 1024
MAX_AUDIO = 8 * 1024 * 1024
MAX_ALIGNMENT = 1024 * 1024
MAX_OUTPUT = 16 * 1024 * 1024
S1_BINARY = '/app/bin/dubbing-s1'
S1_LAYOUT = '/app/subtitlelayout/main.py'


def command(args, *, data=None, timeout=90, env=None):
    result = subprocess.run(args, input=data, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL,
                            timeout=timeout, check=True, env=env or {'PATH':'/usr/bin:/bin','LANG':'C.UTF-8'})
    if len(result.stdout) > 1024 * 1024:
        raise CLIError('Sortie de commande trop volumineuse')
    return result.stdout


def run(inputs, outputs, voice, *, s1=S1_BINARY, layout=S1_LAYOUT):
    if voice not in ('4482','1770','6318'):
        raise CLIError('Voix invalide')
    inputs, outputs = Path(inputs), Path(outputs)
    path = inputs/'manifest.json'
    if path.is_symlink() or not path.is_file() or not 0 < path.stat().st_size <= MAX_MANIFEST:
        raise CLIError('Manifeste invalide')
    try:
        manifest = json.loads(path.read_bytes())
    except (ValueError, UnicodeError):
        raise CLIError('Manifeste invalide') from None
    if not isinstance(manifest, dict):
        raise CLIError('Manifeste invalide')
    sizes = {'source.mp4':MAX_SOURCE, 'audio.wav':MAX_AUDIO, 'alignment.json':MAX_ALIGNMENT}
    for name, limit in sizes.items():
        entry = manifest.get('inputs', {}).get(name, {}) if isinstance(manifest.get('inputs'),dict) else {}
        if not isinstance(entry,dict) or type(entry.get('size')) is not int or not 0 < entry['size'] <= limit:
            raise CLIError('Entrée hors limites')
    validate_inputs(inputs, manifest)
    rows = manifest['segments']
    if any(not re.fullmatch(r'[A-Za-z0-9_-]{1,128}',r['id']) for r in rows):
        raise CLIError('Identifiant invalide')
    source, audio = inputs/'source.mp4', inputs/'audio.wav'
    probe = json.loads(command(['ffprobe','-v','error','-show_entries',
        'stream=codec_type,codec_name,width,height,r_frame_rate:format=duration','-of','json',str(source)]))
    streams = probe.get('streams',[])
    video = [s for s in streams if s.get('codec_type')=='video']
    audios = [s for s in streams if s.get('codec_type')=='audio']
    if len(streams)!=2 or len(video)!=1 or len(audios)!=1 or video[0].get('codec_name')!='h264' or audios[0].get('codec_name')!='aac' or video[0].get('width')!=640 or video[0].get('height')!=360 or video[0].get('r_frame_rate')!='24/1':
        raise CLIError('Format source non pris en charge')
    try:
        source_seconds=float(probe['format']['duration'])
        with wave.open(str(audio),'rb') as wav:
            voice_seconds=wav.getnframes()/wav.getframerate()
            if wav.getnchannels()!=1 or wav.getsampwidth()!=2 or wav.getframerate()!=24000:
                raise CLIError('Audio vocal non pris en charge')
    except (KeyError,ValueError,ZeroDivisionError,wave.Error):
        raise CLIError('Durée audio ou vidéo invalide') from None
    if not math.isfinite(source_seconds) or not math.isfinite(voice_seconds) or abs(source_seconds-manifest['source_ms']/1000)>.15 or abs(voice_seconds-manifest['voice_seconds'])>.01:
        raise CLIError('Durée déclarée incohérente')
    outputs.mkdir(mode=0o700,parents=True,exist_ok=True)
    result, result_manifest = outputs/'result.mp4', outputs/'result.json'
    if result.exists() or result_manifest.exists():
        raise CLIError('Sortie existante')
    import webrtcvad
    with tempfile.TemporaryDirectory(prefix='render-',dir=outputs) as tmp:
        tmp=Path(tmp)
        def speech(path, name):
            wav=tmp/name
            command(['ffmpeg','-nostdin','-v','error','-i',str(path),'-ar','16000','-ac','1','-c:a','pcm_s16le',str(wav)])
            return analyze_wav(wav,webrtcvad.Vad(2))
        source_speech=speech(source,'source-vad.wav')
        french_speech=speech(audio,'voice-vad.wav')
        if not source_speech or not french_speech:
            raise CLIError('Parole non détectée')
        group=Paragraph([r['id'] for r in rows],0,manifest['source_ms'],' '.join(r['french'] for r in rows))
        work=tmp/'work'
        timeline=render_natural_documentary(source,[audio],[group],[voice_seconds],manifest['source_ms'],'24',source_speech,[french_speech],work)
        placement=Paragraph(**timeline['placements'][0])
        words=json.loads((inputs/'alignment.json').read_bytes())['words']
        aligned=aligned_rows(rows,group,placement,words,voice_seconds)
        aligned=readable_ends(aligned,[group],[placement],[french_speech])
        # The S1 adapter validates Arabic even for French-only rendering. Supply
        # a private placeholder; Arabic is not rendered or persisted in outputs.
        s1_rows=[dict(r,arabic='—') for r in aligned]
        payload=json.dumps({'segments':s1_rows,'width':640,'height':360},ensure_ascii=False).encode()
        env={'PATH':'/usr/bin:/bin','LANG':'C.UTF-8','XDG_CACHE_HOME':'/tmp','SUBTITLE_LAYOUT_SCRIPT':layout}
        ass=command([s1],data=payload,timeout=75,env=env)
        if not ass.startswith(b'[Script Info]') or b'Dialogue:' not in ass:
            raise CLIError('Sous-titres S1 invalides')
        (work/'subtitles.ass').write_bytes(ass)
        final_mux(work,timeline['duck_windows'],voice_id=voice)
        output=work/'dubbed.mp4'
        if not 0 < output.stat().st_size < MAX_OUTPUT:
            raise CLIError('Résultat hors limites')
        command(['ffmpeg','-nostdin','-v','error','-i',str(output),'-f','null','-'])
        digest=hashlib.sha256(output.read_bytes()).hexdigest()
        metadata={'version':1,'size':output.stat().st_size,'sha256':digest,
                  'duration_ms':timeline['duration_ms'],'voice_id':voice,
                  'segments':[{'id':r['id'],'start_ms':r['start_ms'],'end_ms':r['end_ms']} for r in aligned]}
        raw=json.dumps(metadata,separators=(',',':')).encode()
        if len(raw)>MAX_MANIFEST: raise CLIError('Résultat trop volumineux')
        (work/'result.json').write_bytes(raw)
        published=[]
        try:
            output.replace(result); published.append(result)
            (work/'result.json').replace(result_manifest); published.append(result_manifest)
            fd=os.open(outputs,os.O_RDONLY)
            try: os.fsync(fd)
            finally: os.close(fd)
        except BaseException:
            for item in published: item.unlink(missing_ok=True)
            raise
    return metadata


if __name__=='__main__':
    try:
        if len(sys.argv)!=2: raise CLIError('Paramètres invalides')
        run('/inputs','/outputs',sys.argv[1])
    except Exception:
        print('Rendu isolé impossible',file=sys.stderr)
        raise SystemExit(1)
