"""Bounded 2 h FLAC seek experiment; mostly silence, not real speech."""
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tempfile
import time

import voice_window_profile as profile


def main():
    with tempfile.TemporaryDirectory(prefix='voice-window-2h-') as tmp:
        source=Path(tmp)/'voice.flac'
        noise=subprocess.check_output(['ffmpeg','-nostdin','-v','error','-f','lavfi','-i',
                                       'anoisesrc=color=white:sample_rate=48000:duration=2:seed=42',
                                       '-f','s16le','-ac','1','-ar','48000','pipe:1'],timeout=20)
        assert len(noise)==2*48000*2
        silence=bytes(48000*2)
        with source.open('wb') as out:
            proc=subprocess.Popen(['ffmpeg','-nostdin','-v','error','-f','s16le','-ac','1','-ar','48000','-i','pipe:0',
                                   '-c:a','flac','-f','flac','pipe:1'],stdin=subprocess.PIPE,stdout=out,stderr=subprocess.DEVNULL)
            for sec in range(7200):
                if sec in (0,3600,7198):proc.stdin.write(noise[:len(silence)])
                elif sec in (1,3601,7199):proc.stdin.write(noise[len(silence):])
                else:proc.stdin.write(silence)
            proc.stdin.close();assert proc.wait(timeout=120)==0
        inputs=Path(tmp)/'inputs';inputs.mkdir();os.link(source,inputs/'voice.flac');profile.INPUTS=inputs
        identity={'size':source.stat().st_size,'sha256':hashlib.sha256(source.read_bytes()).hexdigest()}
        observations=[]
        for index,start in enumerate((0,3600,7198)):
            outputs=Path(tmp)/f'outputs-{index}';outputs.mkdir();profile.OUTPUTS=outputs
            (inputs/'manifest.json').write_text(json.dumps({'version':1,'source':identity,'source_samples':7200*48000,'start_sample':start*48000,'window_samples':2*48000}))
            begin=time.monotonic()
            profile.main()
            receipt=json.loads((outputs/'window-info.json').read_text());assert receipt['start_sample']==start*48000 and receipt['samples']==96000
            window=subprocess.check_output(['ffmpeg','-nostdin','-v','error','-i',str(outputs/'window.flac'),'-f','s16le','-ac','1','-ar','48000','pipe:1'],timeout=90)
            observations.append({'start_s':start,'samples':len(window)//2,'identical':window==noise,
                                 'first_divergent_sample':next((i//2 for i in range(0,min(len(window),len(noise)),2) if window[i:i+2]!=noise[i:i+2]),None),
                                 'seconds':round(time.monotonic()-begin,3)})
        print(json.dumps({'duration_s':7200,'flac_bytes':source.stat().st_size,'sha256':hashlib.sha256(source.read_bytes()).hexdigest(),
                          'fixture':'mostly silence with short noise markers','windows':observations}))


if __name__=='__main__':main()
