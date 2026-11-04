"""Offline TAR-member streaming and 2 h FLAC quota experiment on /scratch.

This is a measurement, not a trusted TAR parser or a broker implementation.
"""
import hashlib
import io
import json
import os
from pathlib import Path
import subprocess
import sys
import tarfile
import tempfile
import threading
import time


def main():
    with tempfile.TemporaryDirectory(prefix='tar-qualification-', dir='/scratch') as tmp:
        root=Path(tmp); audio=root/'part-0000.flac'; archive=root/'parts.tar'
        subprocess.run(['ffmpeg','-nostdin','-v','error','-f','lavfi','-i','anoisesrc=color=white:sample_rate=48000:duration=60:seed=42','-ac','1','-sample_fmt','s16','-c:a','flac',str(audio)],check=True,timeout=30)
        with tarfile.open(archive,'w',format=tarfile.USTAR_FORMAT) as tar:tar.add(audio,arcname='part-0000.flac',recursive=False)
        reference=subprocess.check_output(['ffmpeg','-nostdin','-v','error','-i',str(audio),'-f','s16le','-ac','1','-ar','48000','pipe:1'],timeout=30)
        tar_start=time.monotonic()
        with archive.open('rb') as stream, tarfile.open(fileobj=stream,mode='r|') as tar:
            member=tar.next(); assert member.isfile() and member.name=='part-0000.flac'
            source=tar.extractfile(member); proc=subprocess.Popen(['ffmpeg','-nostdin','-v','error','-i','pipe:0','-f','s16le','-ac','1','-ar','48000','pipe:1'],stdin=subprocess.PIPE,stdout=subprocess.PIPE,stderr=subprocess.DEVNULL)
            failures=[]
            def feed():
                try:
                    while chunk:=source.read(65536):proc.stdin.write(chunk)
                    proc.stdin.close()
                except Exception as exc:failures.append(str(exc))
            thread=threading.Thread(target=feed);thread.start(); pcm=proc.stdout.read(); thread.join(timeout=30)
            assert not thread.is_alive() and not failures and proc.wait(timeout=30)==0 and pcm==reference and tar.next() is None
        tar_size=archive.stat().st_size;member_size=audio.stat().st_size
        tar_elapsed=time.monotonic()-tar_start
        if '--tar-only' in sys.argv:
            peak=Path('/sys/fs/cgroup/memory.peak')
            print(json.dumps({'tar_bytes':tar_size,'member_bytes':member_size,'member_seconds':60,'pcm_bytes':len(reference),'tar_member_pcm_identical':True,'member_extracted_to_disk':False,'elapsed_seconds':round(tar_elapsed,3),'memory_peak_bytes':int(peak.read_text()) if peak.exists() else None}))
            return
        audio.unlink();archive.unlink()

        # Near-incompressible synthetic noise, streamed to a preallocated ext4
        # file. This measures an encoder setting, not a FLAC specification bound.
        output=root/'noise-2h.flac'; cap=768*1024*1024
        fd=os.open(output,os.O_CREAT|os.O_EXCL|os.O_RDWR,0o600);os.posix_fallocate(fd,0,cap)
        assert os.fstat(fd).st_blocks*512>=cap
        start=time.monotonic();size=0
        proc=subprocess.Popen(['ffmpeg','-nostdin','-v','error','-threads','2','-f','lavfi','-i','anoisesrc=color=white:sample_rate=48000:duration=7200:seed=42','-ac','1','-ar','48000','-sample_fmt','s16','-c:a','flac','-f','flac','pipe:1'],stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.DEVNULL)
        try:
            while chunk:=proc.stdout.read(65536):
                size+=len(chunk)
                if size>cap:raise ValueError('output quota exceeded')
                view=memoryview(chunk)
                while view:view=view[os.write(fd,view):]
            assert proc.wait(timeout=60)==0
            os.ftruncate(fd,size);os.fsync(fd)
        finally:
            if proc.poll() is None:proc.kill();proc.wait(timeout=10)
            os.close(fd)
        encoded=time.monotonic()-start
        proc=subprocess.Popen(['ffmpeg','-nostdin','-v','error','-i',str(output),'-f','s16le','-ac','1','-ar','48000','pipe:1'],stdout=subprocess.PIPE,stderr=subprocess.DEVNULL)
        total=0;digest=hashlib.sha256()
        while chunk:=proc.stdout.read(65536):total+=len(chunk);digest.update(chunk)
        assert proc.wait(timeout=60)==0 and total==7200*48000*2
        peak=Path('/sys/fs/cgroup/memory.peak')
        print(json.dumps({'tar_bytes':tar_size,'member_bytes':member_size,'tar_member_pcm_identical':True,'member_extracted_to_disk':False,'pcm_bytes_2h':total,'noise_flac_bytes':size,'reserved_bytes':cap,'encode_seconds':round(encoded,3),'memory_peak_bytes':int(peak.read_text()) if peak.exists() else None,'decoded_samples':total//2}))


if __name__=='__main__':main()
