"""Offline comparison of continuous and windowed VAD; not a quality rating."""
import json
import subprocess
import tempfile
from pathlib import Path
import wave

import webrtcvad
from speech import analyze_wav


def wav(path, data):
    with wave.open(str(path), 'wb') as out:
        out.setnchannels(1);out.setsampwidth(2);out.setframerate(16000);out.writeframes(data)


def main():
    with tempfile.TemporaryDirectory(prefix='vad-boundaries-') as temp:
        root=Path(temp)
        voice=subprocess.check_output(['ffmpeg','-nostdin','-v','error','-i','/fixture/voice.wav','-f','s16le','-ac','1','-ar','16000','pipe:1'],timeout=60)
        duration=120000;signal=bytearray(duration*32)
        # Repeated synthetic TTS speech crosses both 57 s core boundaries.
        for start in (20000,52000,109000):
            at=start*32;length=min(len(voice),len(signal)-at);signal[at:at+length]=voice[:length]
        full=root/'full.wav';wav(full,signal)
        continuous=analyze_wav(full,webrtcvad.Vad(2))
        merged=[];start=0;index=0
        while start<duration:
            end=min(start+57000,duration);a=max(0,start-1500);b=min(duration,end+1500)
            path=root/f'window-{index}.wav';wav(path,signal[a*32:b*32])
            for x,y in analyze_wav(path,webrtcvad.Vad(2)):
                left=max(start,a+x);right=min(end,a+y)
                if right<=left:continue
                if merged and left==merged[-1][1]:merged[-1][1]=right
                else:merged.append([left,right])
            start=end;index+=1
        # Compare at 30 ms steps; report differences, never hide them.
        def active(intervals,ms):return any(a<=ms<b for a,b in intervals)
        missed=extra=0
        for ms in range(0,duration,30):
            old=active(continuous,ms);new=active(merged,ms)
            if old and not new:missed+=30
            if new and not old:extra+=30
        print(json.dumps({'duration_ms':duration,'windows':index,'core_ms':57000,'overlap_ms':1500,
                          'continuous_regions':len(continuous),'windowed_regions':len(merged),
                          'missed_ms_approx':missed,'extra_ms_approx':extra,'fixture':'repeated synthetic TTS'}))


if __name__=='__main__':main()
