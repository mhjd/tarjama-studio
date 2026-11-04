"""Offline seek/PCM experiment on a streamed-FLAC-style synthetic track."""
import hashlib
import json
from pathlib import Path
import subprocess
import tempfile
import time


def main():
    with tempfile.TemporaryDirectory(prefix='flac-seek-') as tmp:
        track=Path(tmp)/'voice.flac'
        # A FLAC written to stdout has no seek table or final-duration rewrite.
        with track.open('wb') as out:
            subprocess.run(['ffmpeg','-nostdin','-v','error','-f','lavfi','-i',
                            'anoisesrc=color=white:sample_rate=48000:duration=130:seed=42',
                            '-ac','1','-sample_fmt','s16','-c:a','flac','-f','flac','pipe:1'],stdout=out,check=True,timeout=60)
        full=subprocess.check_output(['ffmpeg','-nostdin','-v','error','-i',str(track),'-f','s16le','-ac','1','-ar','48000','pipe:1'],timeout=60)
        assert len(full)==130*48000*2
        observations=[]
        for start in (0,64,128):
            begin=time.monotonic()
            window=subprocess.check_output(['ffmpeg','-nostdin','-v','error','-ss',str(start),'-i',str(track),'-t','2',
                                             '-f','s16le','-ac','1','-ar','48000','pipe:1'],timeout=60)
            expected=full[start*48000*2:(start+2)*48000*2]
            mismatch=next((i//2 for i in range(0,min(len(window),len(expected)),2) if window[i:i+2]!=expected[i:i+2]),None)
            observations.append({'start_s':start,'samples':len(window)//2,'identical':window==expected,
                                 'first_divergent_sample':mismatch,'seconds':round(time.monotonic()-begin,3)})
        print(json.dumps({'duration_s':130,'flac_bytes':track.stat().st_size,'sha256':hashlib.sha256(track.read_bytes()).hexdigest(),'windows':observations}))


if __name__=='__main__':main()
