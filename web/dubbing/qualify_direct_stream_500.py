"""Offline bounded qualification of the actual FIFO profile with 500 rates."""
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import threading
import time

from direct_stream_profile import run


def execute(args, cwd):
    subprocess.run(args, cwd=cwd, stdin=subprocess.DEVNULL, check=True, timeout=180)

def fp(path):
    h=hashlib.sha256()
    with path.open('rb') as f:
        for data in iter(lambda:f.read(1024*1024),b''):h.update(data)
    return {'size':path.stat().st_size,'sha256':h.hexdigest()}

with tempfile.TemporaryDirectory(prefix='direct-500-') as d:
    root=Path(d);inputs=root/'inputs';inputs.mkdir();source=root/'source.mp4';voice=inputs/'voice.flac';ass=inputs/'subtitles.ass'
    execute(['ffmpeg','-nostdin','-v','error','-f','lavfi','-i','color=c=black:s=160x90:r=24:d=100',
        '-f','lavfi','-i','sine=frequency=440:sample_rate=48000:duration=100','-c:v','libx264',
        '-preset','ultrafast','-threads','2','-c:a','aac','-shortest',str(source)],root)
    execute(['ffmpeg','-nostdin','-v','error','-f','lavfi','-i','anullsrc=r=48000:cl=mono',
        '-t','100','-c:a','flac',str(voice)],root)
    ass.write_text('[Script Info]\nScriptType: v4.00+\nPlayResX: 160\nPlayResY: 90\n'
        '[V4+ Styles]\nFormat: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\n'
        'Style: Default,Arial,12,&H00FFFFFF,&H00FFFFFF,&H00000000,&H00000000,0,0,0,0,100,100,0,0,1,1,0,2,10,10,10,1\n'
        '[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n'
        'Dialogue: 0,0:00:00.50,0:00:01.50,Default,,0,0,0,,Bonjour\n')
    pieces=[];cursor=0
    for i in range(500):
        duration=160 if i%2==0 else 240
        pieces.append({'source_start_ms':i*200,'source_end_ms':(i+1)*200,'output_start_ms':cursor,'output_end_ms':cursor+duration});cursor+=duration
    manifest={'version':1,'source':fp(source),'voice':fp(voice),'subtitles':fp(ass),'source_ms':100000,'output_ms':100000,
              'fps':'24','width':160,'height':90,'pieces':pieces,'windows':[]}
    (inputs/'manifest.json').write_text(json.dumps(manifest))
    fifo=root/'result.fifo';os.mkfifo(fifo);result=root/'result.mp4';errors=[]
    def collect():
        try:
            with fifo.open('rb') as source_handle,result.open('wb') as output:shutil.copyfileobj(source_handle,output)
        except Exception as exc:errors.append(str(exc))
    thread=threading.Thread(target=collect,daemon=True);thread.start();started=time.monotonic()
    run(source,inputs,fifo);elapsed=time.monotonic()-started;thread.join(10)
    if thread.is_alive() or errors:raise RuntimeError('FIFO failed')
    execute(['ffmpeg','-nostdin','-v','error','-threads','2','-i',str(result),'-f','null','-'],root)
    probe=json.loads(subprocess.check_output(['ffprobe','-v','error','-count_frames','-show_entries','stream=codec_type,nb_read_frames:format=duration','-of','json',str(result)]))
    frames=int(next(x['nb_read_frames'] for x in probe['streams'] if x['codec_type']=='video'));duration=float(probe['format']['duration'])
    if frames!=2400 or abs(duration-100)>.15:raise RuntimeError('Truncated result')
    audio=subprocess.run(['ffmpeg','-nostdin','-v','info','-i',str(result),'-af','silencedetect=n=-50dB:d=0.05','-f','null','-'],cwd=root,stdin=subprocess.DEVNULL,stdout=subprocess.DEVNULL,stderr=subprocess.PIPE,check=True)
    silences=audio.stderr.count(b'silence_start:')
    if silences:raise RuntimeError('Audio gaps detected')
    print(json.dumps({'pieces':500,'source_seconds':100,'output_seconds':duration,'frames':frames,'wall_seconds':round(elapsed,2),'bytes':result.stat().st_size,'silences_over_50ms':silences}),flush=True)
