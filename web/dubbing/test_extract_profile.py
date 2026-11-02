import hashlib
import json
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

from assemble_profile import run as assemble
from extract_profile import run as extract
from timing import CLIError

@unittest.skipUnless(shutil.which('ffmpeg') and shutil.which('ffprobe'), 'FFmpeg requis')
class ExtractProfileTests(unittest.TestCase):
    def setUp(self):
        self.temp=tempfile.TemporaryDirectory();self.addCleanup(self.temp.cleanup)
        self.root=Path(self.temp.name);self.inputs=self.root/'in';self.inputs.mkdir()
        self.source=self.inputs/'source.mp4'
        subprocess.run(['ffmpeg','-nostdin','-v','error','-f','lavfi','-i',
            "color=c=red:s=320x180:r=24:d=4,drawbox=x=0:y=0:w=iw:h=ih:color=blue:t=fill:enable='gte(t,2)'",
            '-f','lavfi','-i',"aevalsrc='0.1*sin(2*PI*if(lt(t,2),440*t,880*t))':s=48000:d=4",
            '-c:v','libx264','-threads','1','-pix_fmt','yuv420p','-c:a','aac','-shortest',str(self.source)],check=True)
        self.identity={'size':self.source.stat().st_size,'sha256':hashlib.sha256(self.source.read_bytes()).hexdigest()}
    def manifest(self,start,end):
        (self.inputs/'manifest.json').write_text(json.dumps({'version':1,'start_ms':start,'end_ms':end,'source':self.identity}))
    def test_refuse_invalid_window_and_modified_source(self):
        for start,end in ((0,0),(-1,100),(0,60001),(3900,4500)):
            self.manifest(start,end)
            with self.subTest(start=start,end=end), self.assertRaises(CLIError):extract(self.inputs,self.root/'out')
            self.assertFalse((self.root/'out'/'result.mp4').exists())
        self.manifest(0,1000)
        path=self.inputs/'manifest.json'; unsafe=json.loads(path.read_text());unsafe['path']='/etc/passwd';path.write_text(json.dumps(unsafe))
        with self.assertRaises(CLIError):extract(self.inputs,self.root/'out')
        self.manifest(0,1000);self.source.write_bytes(b'modified')
        with self.assertRaises(CLIError):extract(self.inputs,self.root/'out')
    def test_adjacent_windows_reassemble_with_picture_and_sound(self):
        assembly=self.root/'assembly';assembly.mkdir();units=[]
        for i,(start,end) in enumerate(((0,2000),(2000,4000))):
            self.manifest(start,end);out=self.root/f'out{i}';meta=extract(self.inputs,out)
            data=(out/'result.mp4').read_bytes();(assembly/f'unit-{i:04d}.mp4').write_bytes(data)
            units.append({'size':len(data),'sha256':hashlib.sha256(data).hexdigest()})
            self.assertAlmostEqual(meta['duration_ms'],2000,delta=150)
        (assembly/'manifest.json').write_text(json.dumps({'version':1,'units':units}))
        out=self.root/'assembled';info=assemble(assembly,out,'4482')
        self.assertEqual(info['units'],2);self.assertAlmostEqual(info['duration_seconds'],4,delta=.15)
        movie=out/'result.mp4'
        def color(seconds):
            frame=subprocess.check_output(['ffmpeg','-nostdin','-v','error','-ss',str(seconds),'-i',str(movie),'-frames:v','1','-vf','scale=1:1','-f','rawvideo','-pix_fmt','rgb24','-'])
            return tuple(frame)
        first,second=color(1.75),color(2.25)
        self.assertGreater(first[0],first[2]+80);self.assertGreater(second[2],second[0]+80)
        audio=subprocess.check_output(['ffmpeg','-nostdin','-v','error','-ss','1.8','-t','0.4','-i',str(movie),'-map','0:a:0','-ac','1','-ar','48000','-f','s16le','-'])
        import array
        samples=array.array('h',audio)
        self.assertGreater(len(samples),18000)
        for offset in range(0, min(len(samples),18000),2400):
            window=samples[offset:offset+2400]
            self.assertGreater(sum(x*x for x in window)/len(window),10000)
        # The first tone is 440 Hz and the second 880 Hz. Check both sides
        # of the boundary independently, in addition to excluding silence.
        def crossings(window): return sum(1 for a,b in zip(window,window[1:]) if a<=0<b)
        before=crossings(samples[2400:7200]);after=crossings(samples[12000:16800])
        self.assertGreater(before,38);self.assertLess(before,50)
        self.assertGreater(after,80);self.assertLess(after,96)

    def test_small_output_limit_does_not_publish_truncated_media(self):
        from unittest.mock import patch
        self.manifest(0,2000)
        with patch('extract_profile.MAX_RESULT',1000), self.assertRaises(CLIError):
            extract(self.inputs,self.root/'limited')
        self.assertFalse((self.root/'limited'/'result.mp4').exists())
        self.assertFalse((self.root/'limited'/'result.json').exists())
