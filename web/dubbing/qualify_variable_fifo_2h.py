"""Offline synthetic 2 h FIFO qualification; /scratch must be bounded ext4."""
import hashlib
import json
import os
from pathlib import Path
import select
import signal
import subprocess
import sys
import tarfile
import tempfile
import time


def main():
    with tempfile.TemporaryDirectory(prefix='variable-2h-', dir='/scratch') as tmp:
        root = Path(tmp); inputs = root/'inputs'; outputs = root/'outputs'
        inputs.mkdir(); outputs.mkdir()
        audio = inputs/'part-0000.flac'
        subprocess.run(['ffmpeg','-nostdin','-v','error','-f','lavfi','-i',
                        'sine=frequency=440:sample_rate=48000:duration=1','-ac','1','-c:a','flac',str(audio)],check=True,timeout=20)
        raw_audio=audio.read_bytes()
        parts=[{'kind':'audio','name':audio.name,'size':len(raw_audio),'sha256':hashlib.sha256(raw_audio).hexdigest(),'samples':48000}]
        parts += [{'kind':'silence','samples':55*48000} for _ in range(130)]
        parts += [{'kind':'silence','samples':49*48000}]
        manifest={'version':2,'sample_rate':48000,'output_samples':7200*48000,'parts':parts}
        raw=json.dumps(manifest).encode(); (inputs/'manifest.json').write_bytes(raw)
        use_tar = '--tar' in sys.argv
        if use_tar:
            with tarfile.open(inputs/'parts.tar','w',format=tarfile.USTAR_FORMAT) as tar:
                tar.add(audio,arcname='part-0000.flac',recursive=False)
            expected = 512 + ((len(raw_audio)+511)//512)*512 + 1024
            with (inputs/'parts.tar').open('r+b') as stream: stream.truncate(expected)
            audio.unlink()
        voice, receipt=outputs/'voice.flac',outputs/'result.json'; os.mkfifo(voice,0o600);os.mkfifo(receipt,0o600)
        helper=("import sys;sys.path.insert(0,'/code');from pathlib import Path;import " + ('onepass_tar_fifo_profile' if use_tar else 'onepass_fifo_variable_profile') + " as p;"
                "p.INPUTS=Path(sys.argv[1]);p.OUTPUTS=Path(sys.argv[2]);p.main()")
        cap=768*1024*1024

        def run(interrupt):
            target=root/('interrupted.flac' if interrupt else 'verified.flac')
            fd=os.open(target,os.O_RDWR|os.O_CREAT|os.O_EXCL,0o600)
            os.posix_fallocate(fd,0,cap)
            assert os.fstat(fd).st_blocks*512 >= cap
            v=os.open(voice,os.O_RDONLY|os.O_NONBLOCK); r=os.open(receipt,os.O_RDONLY|os.O_NONBLOCK)
            proc=subprocess.Popen([sys.executable,'-B','-c',helper,str(inputs),str(outputs)],stdin=subprocess.DEVNULL,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL,start_new_session=True)
            digest=hashlib.sha256(); size=0; result=bytearray(); start=time.monotonic();deadline=start+300
            try:
                while time.monotonic()<deadline:
                    for ready in select.select([v,r],[],[],.1)[0]:
                        chunk=os.read(ready,65536)
                        if not chunk: continue
                        if ready==r: result.extend(chunk); continue
                        size+=len(chunk)
                        if size>cap: raise ValueError('quota')
                        digest.update(chunk); view=memoryview(chunk)
                        while view: view=view[os.write(fd,view):]
                        if interrupt:
                            os.killpg(proc.pid,signal.SIGKILL)
                            assert proc.wait(timeout=10)==-signal.SIGKILL and not result
                            return None
                    if proc.poll() is not None:
                        for readfd in (v,r):
                            while True:
                                try: chunk=os.read(readfd,65536)
                                except BlockingIOError: break
                                if not chunk:break
                                if readfd==r:result.extend(chunk)
                                else:
                                    size+=len(chunk)
                                    if size>cap: raise ValueError('quota')
                                    digest.update(chunk);view=memoryview(chunk)
                                    while view: view=view[os.write(fd,view):]
                        break
                if proc.wait(timeout=10)!=0: raise RuntimeError('producer failed')
                metadata=json.loads(result)
                assert metadata['manifest_sha256']==hashlib.sha256(raw).hexdigest()
                assert metadata['sha256']==digest.hexdigest() and metadata['size']==size and metadata['samples']==7200*48000
                os.ftruncate(fd,size);os.fsync(fd)
                return target,size,time.monotonic()-start
            finally:
                if proc.poll() is None:os.killpg(proc.pid,signal.SIGKILL);proc.wait(timeout=10)
                os.close(fd);os.close(v);os.close(r)
                if interrupt:target.unlink()

        run(True)
        target,size,elapsed=run(False)
        reference_audio=root/'reference.flac';reference_audio.write_bytes(raw_audio)
        reference=hashlib.sha256(subprocess.check_output(['ffmpeg','-nostdin','-v','error','-i',str(reference_audio),'-f','s16le','-ac','1','-ar','48000','pipe:1'],timeout=20))
        zeros=bytes(65536); remaining=7199*48000*2
        while remaining:
            n=min(remaining,len(zeros)); reference.update(zeros[:n]);remaining-=n
        proc=subprocess.Popen(['ffmpeg','-nostdin','-v','error','-i',str(target),'-f','s16le','-ac','1','-ar','48000','pipe:1'],stdout=subprocess.PIPE,stderr=subprocess.DEVNULL)
        actual=hashlib.sha256();count=0
        while chunk:=proc.stdout.read(65536):actual.update(chunk);count+=len(chunk)
        assert proc.wait(timeout=60)==0 and count==7200*48000*2 and actual.digest()==reference.digest()
        peak=Path('/sys/fs/cgroup/memory.peak')
        print(json.dumps({'parts':len(parts),'seconds':7200,'samples':count//2,'flac_bytes':size,'reservation_bytes':cap,'restart_seconds':round(elapsed,3),'memory_peak_bytes':int(peak.read_text()) if peak.exists() else None,'sigkill_recovered':True,'pcm_identical':True,'video_encoded':False}))


if __name__=='__main__':main()
