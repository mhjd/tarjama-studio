import hashlib
import io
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
import unittest

import onepass_tar_fifo_profile as profile


class TarFIFOTests(unittest.TestCase):
    def test_pcm_interruption_and_untrusted_archives(self):
        with tempfile.TemporaryDirectory() as tmp:
            root=Path(tmp); inputs=root/'inputs';outputs=root/'outputs';inputs.mkdir();outputs.mkdir()
            profile.INPUTS,profile.OUTPUTS=inputs,outputs
            sounds=[]
            for hz in (220,440):
                name=root/f'{hz}.flac'
                subprocess.run(['ffmpeg','-nostdin','-v','error','-f','lavfi','-i',f'sine=frequency={hz}:sample_rate=48000:duration=1','-ac','1','-c:a','flac',str(name)],check=True,timeout=20)
                sounds.append(name.read_bytes())
            parts=[{'kind':'audio','name':'part-0000.flac','size':len(sounds[0]),'sha256':hashlib.sha256(sounds[0]).hexdigest(),'samples':48000},
                   {'kind':'silence','samples':24000},
                   {'kind':'audio','name':'part-0002.flac','size':len(sounds[1]),'sha256':hashlib.sha256(sounds[1]).hexdigest(),'samples':48000}]
            raw=json.dumps({'version':2,'sample_rate':48000,'output_samples':120000,'parts':parts}).encode();(inputs/'manifest.json').write_bytes(raw)
            profile.INPUTS=inputs
            (inputs/'manifest.json').write_text(json.dumps({'version':2,'sample_rate':48000,'output_samples':28800*48000+1,'parts':[{'kind':'silence','samples':1}]}))
            with self.assertRaises(ValueError):profile.manifest()
            (inputs/'manifest.json').write_bytes(raw)
            data=io.BytesIO()
            with tarfile.open(fileobj=data,mode='w',format=tarfile.USTAR_FORMAT) as tar:
                for p, sound in ((parts[0],sounds[0]),(parts[2],sounds[1])):
                    info=tarfile.TarInfo(p['name']);info.size=len(sound);tar.addfile(info,io.BytesIO(sound))
            second=512+((len(sounds[0])+511)//512)*512
            expected=second+512+((len(sounds[1])+511)//512)*512+1024
            valid=data.getvalue()[:expected]
            voice,receipt=outputs/'voice.flac',outputs/'result.json';os.mkfifo(voice,0o600);os.mkfifo(receipt,0o600)
            helper=("import sys;sys.path.insert(0,sys.argv[3]);from pathlib import Path;import onepass_tar_fifo_profile as p;"
                    "p.INPUTS=Path(sys.argv[1]);p.OUTPUTS=Path(sys.argv[2]);p.main()")
            def run(blob,kill=False,cap=None):
                (inputs/'parts.tar').write_bytes(blob)
                v=os.open(voice,os.O_RDONLY|os.O_NONBLOCK);r=os.open(receipt,os.O_RDONLY|os.O_NONBLOCK)
                code = helper if cap is None else helper.replace('p.main()', f'p.MAX_OUTPUT={cap};p.main()')
                child=subprocess.Popen([sys.executable,'-B','-c',code,str(inputs),str(outputs),str(Path(profile.__file__).parent)],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL,start_new_session=True)
                audio,result=bytearray(),bytearray();deadline=time.monotonic()+30
                try:
                    while time.monotonic()<deadline:
                        for fd in select.select([v,r],[],[],.1)[0]:
                            chunk=os.read(fd,65536)
                            if not chunk:continue
                            if fd==r:result.extend(chunk)
                            else:
                                audio.extend(chunk)
                                if kill:
                                    os.killpg(child.pid,signal.SIGKILL);self.assertEqual(child.wait(timeout=10),-signal.SIGKILL)
                                    return -1,bytes(audio),bytes(result)
                        if child.poll() is not None:
                            for fd,target in ((v,audio),(r,result)):
                                while True:
                                    try:chunk=os.read(fd,65536)
                                    except BlockingIOError:break
                                    if not chunk:break
                                    target.extend(chunk)
                            break
                    return child.wait(timeout=10),bytes(audio),bytes(result)
                finally:
                    if child.poll() is None:os.killpg(child.pid,signal.SIGKILL);child.wait(timeout=10)
                    os.close(v);os.close(r)
            def edit_header(blob, offset, *, name=None, typ=None, hidden=False):
                h=bytearray(blob[offset:offset+512])
                if name is not None:h[:100]=name.encode().ljust(100,b'\0')
                if typ is not None:h[156:157]=typ
                if hidden:h[90]=ord('x')
                h[148:156]=b' '*8; h[148:156]=f'{sum(h):06o}\0 '.encode()
                return blob[:offset]+bytes(h)+blob[offset+512:]
            cases={'truncated':valid[:-1],
                   'extra':valid[:-1024]+valid[:512]+bytes(1024),
                   'duplicate':edit_header(valid,second,name='part-0000.flac'),
                   'order':edit_header(valid,0,name='part-0002.flac'),
                   'path':edit_header(valid,0,name='../part-0000.flac'),
                   'symlink':edit_header(valid,0,typ=b'2'),
                   'pax':edit_header(valid,0,typ=b'x'),
                   'hidden-name':edit_header(valid,0,hidden=True),
                   'header-checksum':valid[:10]+bytes([valid[10]^1])+valid[11:],
                   'identity':valid[:520]+bytes([valid[520]^1])+valid[521:]}
            for label, blob in cases.items():
                code,_,result=run(blob)
                self.assertNotEqual(code,0,label);self.assertFalse(result,label)
            code,_,result=run(valid,cap=64);self.assertNotEqual(code,0);self.assertFalse(result)
            code,partial,result=run(valid,kill=True);self.assertEqual(code,-1);self.assertTrue(partial);self.assertFalse(result)
            code,finished,result=run(valid);self.assertEqual(code,0)
            meta=json.loads(result);self.assertEqual(meta['manifest_sha256'],hashlib.sha256(raw).hexdigest());self.assertEqual(meta['sha256'],hashlib.sha256(finished).hexdigest());self.assertEqual(meta['samples'],120000)
            saved=root/'received.flac';saved.write_bytes(finished)
            def pcm(path):return subprocess.check_output(['ffmpeg','-nostdin','-v','error','-i',str(path),'-f','s16le','-ac','1','-ar','48000','pipe:1'],timeout=20)
            self.assertEqual(pcm(saved),pcm(root/'220.flac')+bytes(24000*2)+pcm(root/'440.flac'))
            # Exercise more than 128 actual FLAC members under the caller's
            # descriptor limit, rather than only counting silence entries.
            many_parts=[];many_tar=io.BytesIO()
            with tarfile.open(fileobj=many_tar,mode='w',format=tarfile.USTAR_FORMAT) as tar:
                for i in range(130):
                    name=f'part-{i:04d}.flac';sound=sounds[0]
                    many_parts.append({'kind':'audio','name':name,'size':len(sound),'sha256':hashlib.sha256(sound).hexdigest(),'samples':48000})
                    info=tarfile.TarInfo(name);info.size=len(sound);tar.addfile(info,io.BytesIO(sound))
            length=130*(512+((len(sounds[0])+511)//512)*512)+1024
            (inputs/'manifest.json').write_text(json.dumps({'version':2,'sample_rate':48000,'output_samples':130*48000,'parts':many_parts}))
            code,finished,result=run(many_tar.getvalue()[:length]);self.assertEqual(code,0)
            self.assertEqual(json.loads(result)['samples'],130*48000)
            saved.write_bytes(finished)
            self.assertEqual(pcm(saved),pcm(root/'220.flac')*130)


if __name__=='__main__':unittest.main()
