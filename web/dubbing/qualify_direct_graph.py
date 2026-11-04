"""Exercise 500 direct-render pieces with tiny synthetic media, offline only."""
from pathlib import Path
import subprocess
import tempfile
import time
from direct_render_candidate import build_graph

with tempfile.TemporaryDirectory() as d:
    root=Path(d)
    def run(args):
        subprocess.run(args, cwd=root, stdin=subprocess.DEVNULL, check=True, timeout=150)
    run(['ffmpeg','-nostdin','-v','error','-f','lavfi','-i','color=c=black:s=160x90:r=24:d=100',
         '-f','lavfi','-i','sine=frequency=440:sample_rate=48000:duration=100',
         '-c:v','libx264','-preset','ultrafast','-threads','2','-c:a','aac','-shortest','source.mp4'])
    run(['ffmpeg','-nostdin','-v','error','-f','lavfi','-i','anullsrc=r=48000:cl=mono',
         '-t','100','-c:a','pcm_s16le','voice.wav'])
    (root/'subtitles.ass').write_text('[Script Info]\nScriptType: v4.00+\nPlayResX: 160\nPlayResY: 90\n'
        '[V4+ Styles]\nFormat: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\n'
        'Style: Default,Arial,12,&H00FFFFFF,&H00FFFFFF,&H00000000,&H00000000,0,0,0,0,100,100,0,0,1,1,0,2,10,10,10,1\n'
        '[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n')
    pieces=[]
    output=0
    for i in range(500):
        duration=160 if i % 2 == 0 else 240
        pieces.append({'source_start_ms':i*200,'source_end_ms':(i+1)*200,
                       'output_start_ms':output,'output_end_ms':output+duration})
        output += duration
    (root/'graph.txt').write_text(build_graph(pieces,'24',[]))
    t=time.monotonic()
    run(['ffmpeg','-nostdin','-v','error','-threads','2','-i','source.mp4','-i','voice.wav',
         '-filter_complex_threads','1','-filter_complex_script','graph.txt','-map','[v]','-map','[a]',
         '-c:v','libx264','-preset','ultrafast','-threads','2','-c:a','aac','result.mp4'])
    print(f'500 pieces in {time.monotonic()-t:.2f}s',flush=True)
    run(['ffmpeg','-nostdin','-v','error','-threads','2','-i','result.mp4','-f','null','-'])
    audio=subprocess.run(['ffmpeg','-nostdin','-v','info','-i','result.mp4','-af','silencedetect=n=-50dB:d=0.05',
        '-f','null','-'],cwd=root,stdin=subprocess.DEVNULL,stdout=subprocess.DEVNULL,stderr=subprocess.PIPE,check=True)
    print(f"silence intervals over 50 ms: {audio.stderr.count(b'silence_start:')}",flush=True)
