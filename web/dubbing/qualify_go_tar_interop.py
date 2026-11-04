"""Verify the Go worker's generated TAR against the FIFO candidate offline."""
import hashlib
import json
import os
from pathlib import Path
import select
import subprocess
import sys
import time


def main():
    root=Path('/scratch'); inputs=root/'inputs';outputs=root/'outputs';outputs.mkdir()
    for name in ('voice.flac','result.json'):os.mkfifo(outputs/name,0o600)
    v=os.open(outputs/'voice.flac',os.O_RDONLY|os.O_NONBLOCK);r=os.open(outputs/'result.json',os.O_RDONLY|os.O_NONBLOCK)
    helper=("import sys;sys.path.insert(0,'/code');from pathlib import Path;import onepass_tar_fifo_profile as p;"
            "p.INPUTS=Path(sys.argv[1]);p.OUTPUTS=Path(sys.argv[2]);p.main()")
    child=subprocess.Popen([sys.executable,'-B','-c',helper,str(inputs),str(outputs)],stdout=subprocess.DEVNULL,stderr=subprocess.PIPE)
    audio,result=bytearray(),bytearray();deadline=time.monotonic()+30
    try:
        while time.monotonic()<deadline:
            for fd in select.select([v,r],[],[],.1)[0]:
                block=os.read(fd,65536)
                if block:(audio if fd==v else result).extend(block)
            if child.poll() is not None:
                for fd,dest in ((v,audio),(r,result)):
                    while True:
                        try:block=os.read(fd,65536)
                        except BlockingIOError:break
                        if not block:break
                        dest.extend(block)
                break
        error=child.communicate(timeout=10)[1]
        if child.returncode:raise RuntimeError(error.decode()[-1000:])
    finally:
        if child.poll() is None:child.kill();child.wait()
        os.close(v);os.close(r)
    m=json.loads(result);raw=(inputs/'manifest.json').read_bytes()
    assert m['samples']==72000 and m['manifest_sha256']==hashlib.sha256(raw).hexdigest() and m['sha256']==hashlib.sha256(audio).hexdigest()
    target=root/'received.flac';target.write_bytes(audio)
    def pcm(path):return subprocess.check_output(['ffmpeg','-nostdin','-v','error','-i',str(path),'-f','s16le','-ac','1','-ar','48000','pipe:1'])
    assert pcm(target)==pcm(root/'reference.flac')+bytes(24000*2)
    print('TAR Go vers producteur FIFO : reçu et PCM exacts, PASS')


if __name__=='__main__':main()
