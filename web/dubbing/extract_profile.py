"""Candidat hors production : fenêtre source bornée aux chemins fixes du profil.

La réservation physique, l'isolation et le nettoyage après crash sont assurés
par le courtier administré, pas par ce programme.
"""
import hashlib
import json
import math
import os
from pathlib import Path
import subprocess
import sys
import tempfile

from runtime import bounded_run
from timing import CLIError

MAX_SOURCE = 32 * 1024 * 1024
MAX_MANIFEST = 64 * 1024
MAX_RESULT = 8 * 1024 * 1024
MAX_WINDOW_MS = 60_000
MAX_MEDIA_MS = 10_800_000


def digest(path):
    h = hashlib.sha256()
    with path.open('rb') as handle:
        while block := handle.read(1024 * 1024): h.update(block)
    return h.hexdigest()


def probe(path):
    try:
        p = subprocess.run(['ffprobe','-v','error','-protocol_whitelist','file,pipe','-show_entries',
            'stream=codec_type,codec_name,width,height,r_frame_rate:format=duration',
            '-of','json',str(path)],stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,
            stderr=subprocess.DEVNULL,check=True,timeout=30,
            env={'PATH':'/usr/bin:/bin','LANG':'C.UTF-8'})
        if len(p.stdout)>32768: raise ValueError()
        data=json.loads(p.stdout)
        video=[s for s in data['streams'] if s.get('codec_type')=='video']
        audio=[s for s in data['streams'] if s.get('codec_type')=='audio']
        seconds=float(data['format']['duration'])
        if len(video)!=1 or len(audio)!=1 or not math.isfinite(seconds) or seconds<=0: raise ValueError()
        return video[0],audio[0],seconds
    except (subprocess.SubprocessError,OSError,KeyError,TypeError,ValueError):
        raise CLIError('Média source invalide') from None


def run(inputs,outputs):
    inputs,outputs=Path(inputs),Path(outputs)
    source,manifest=inputs/'source.mp4',inputs/'manifest.json'
    if any(p.is_symlink() or not p.is_file() for p in (source,manifest)):
        raise CLIError('Entrée indisponible')
    if not 0<manifest.stat().st_size<=MAX_MANIFEST or not 0<source.stat().st_size<=MAX_SOURCE:
        raise CLIError('Taille hors limites')
    try: data=json.loads(manifest.read_bytes())
    except (ValueError,UnicodeError): raise CLIError('Manifeste invalide') from None
    if not isinstance(data,dict) or set(data)!={'version','start_ms','end_ms','source'} or type(data['version']) is not int or data['version']!=1:
        raise CLIError('Manifeste invalide')
    start,end,identity=data['start_ms'],data['end_ms'],data['source']
    if type(start) is not int or type(end) is not int or not 0<=start<end<=MAX_MEDIA_MS or end-start>MAX_WINDOW_MS:
        raise CLIError('Fenêtre invalide')
    if not isinstance(identity,dict) or set(identity)!={'size','sha256'} or type(identity['size']) is not int or identity['size']!=source.stat().st_size or not isinstance(identity['sha256'],str) or digest(source)!=identity['sha256']:
        raise CLIError('Identité source invalide')
    _,_,source_seconds=probe(source)
    if end>round(source_seconds*1000)+50: raise CLIError('Fenêtre au-delà de la source')
    outputs.mkdir(mode=0o700,parents=True,exist_ok=True)
    result,metadata=outputs/'result.mp4',outputs/'result.json'
    if any(p.exists() or p.is_symlink() for p in (result,metadata)): raise CLIError('Sortie existante')
    with tempfile.TemporaryDirectory(prefix='extract-',dir=outputs) as tmp:
        tmp=Path(tmp);partial=tmp/'clip.mp4'
        # Accurate output seeking decodes up to the desired point; input-seeking
        # is deliberately not used without keyframe and timestamp qualification.
        bounded_run(['ffmpeg','-nostdin','-v','error','-protocol_whitelist','file,pipe','-i',str(source),'-ss',f'{start/1000:.3f}',
            '-t',f'{(end-start)/1000:.3f}','-map','0:v:0','-map','0:a:0','-vf',
            'scale=640:360:force_original_aspect_ratio=decrease,pad=640:360:(ow-iw)/2:(oh-ih)/2,fps=24,setsar=1',
            '-c:v','libx264','-preset','fast','-crf','20','-threads','2','-pix_fmt','yuv420p',
            '-c:a','aac','-ar','48000','-ac','2','-map_metadata','-1','-movflags','+faststart',
            '-fs',str(MAX_RESULT),str(partial)],cwd=tmp)
        if not partial.is_file() or not 0<partial.stat().st_size<MAX_RESULT-min(65536,MAX_RESULT//4): raise CLIError('Résultat hors limites')
        video,audio,duration=probe(partial)
        if video.get('codec_name')!='h264' or video.get('width')!=640 or video.get('height')!=360 or video.get('r_frame_rate')!='24/1' or audio.get('codec_name')!='aac' or abs(duration-(end-start)/1000)>.15:
            raise CLIError('Résultat incohérent ou tronqué')
        bounded_run(['ffmpeg','-nostdin','-v','error','-i',str(partial),'-f','null','-'],cwd=tmp)
        result_data={'version':1,'start_ms':start,'end_ms':end,'duration_ms':round(duration*1000),
                     'size':partial.stat().st_size,'sha256':digest(partial)}
        meta=tmp/'result.json';meta.write_text(json.dumps(result_data,separators=(',',':')))
        for p in (partial,meta):
            with p.open('rb') as f: os.fsync(f.fileno())
        published=[]
        try:
            partial.replace(result);published.append(result)
            meta.replace(metadata);published.append(metadata)
            fd=os.open(outputs,os.O_RDONLY)
            try: os.fsync(fd)
            finally: os.close(fd)
        except BaseException:
            for p in published: p.unlink(missing_ok=True)
            raise
    return result_data

if __name__=='__main__':
    try:
        if len(sys.argv)!=1: raise CLIError('Paramètres interdits')
        run('/inputs','/outputs')
    except Exception:
        print('Extraction isolée impossible',file=sys.stderr)
        raise SystemExit(1)
