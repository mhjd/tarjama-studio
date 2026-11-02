import hashlib
import json
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest
from unittest.mock import patch
from assemble_profile import run
from timing import CLIError

@unittest.skipUnless(shutil.which('ffmpeg') and shutil.which('ffprobe'), 'FFmpeg requis')
class AssembleProfileTests(unittest.TestCase):
    def setUp(self):
        self.temp=tempfile.TemporaryDirectory(); self.addCleanup(self.temp.cleanup)
        self.root=Path(self.temp.name); self.inputs=self.root/'in'; self.out=self.root/'out'; self.inputs.mkdir(); self.out.mkdir()
        units=[]
        for i in range(3):
            p=self.inputs/f'unit-{i:04d}.mp4'
            subprocess.run(['ffmpeg','-nostdin','-v','error','-f','lavfi','-i','color=c=black:s=160x90:r=24:d=0.5','-f','lavfi','-i','sine=frequency=440:sample_rate=48000:duration=0.5','-c:v','libx264','-threads','1','-pix_fmt','yuv420p','-c:a','aac','-shortest',str(p)],check=True)
            b=p.read_bytes(); units.append({'size':len(b),'sha256':hashlib.sha256(b).hexdigest()})
        (self.inputs/'manifest.json').write_text(json.dumps({'version':1,'units':units}))
    def test_three_fixed_inputs(self):
        result=run(self.inputs,self.out,'4482'); self.assertEqual(result['units'],3)
        self.assertTrue((self.out/'result.mp4').is_file()); self.assertEqual(json.loads((self.out/'manifest.json').read_text())['sha256'], result['sha256'])
    def test_bad_manifest_does_not_publish(self):
        (self.inputs/'manifest.json').write_text(json.dumps({'version':1,'units':[],'path':'/etc/passwd'}))
        with self.assertRaises(CLIError): run(self.inputs,self.out,'4482')
        self.assertFalse((self.out/'result.mp4').exists())

    def test_second_publication_failure_removes_first(self):
        original = Path.replace
        def fail_manifest(path, destination):
            if path.name == 'manifest.json': raise OSError('simulated failure')
            return original(path, destination)
        with patch.object(Path, 'replace', fail_manifest), self.assertRaises(OSError):
            run(self.inputs, self.out, '4482')
        self.assertFalse((self.out/'result.mp4').exists())
        self.assertFalse((self.out/'manifest.json').exists())

    def test_one_two_and_three_units(self):
        original=json.loads((self.inputs/'manifest.json').read_text())['units']
        for n in (1,2,3):
            (self.inputs/'manifest.json').write_text(json.dumps({'version':1,'units':original[:n]}))
            target=self.root/f'out-{n}'
            result=run(self.inputs,target,'4482')
            self.assertEqual(result['units'],n)
            self.assertLess(result['size'],8*1024*1024)

    def test_result_can_be_reused_as_input(self):
        original=json.loads((self.inputs/'manifest.json').read_text())['units']
        (self.inputs/'manifest.json').write_text(json.dumps({'version':1,'units':original[:2]}))
        first=self.root/'first'; a=run(self.inputs,first,'4482')
        second=self.root/'second-input';second.mkdir()
        (first/'result.mp4').rename(second/'unit-0000.mp4')
        (self.inputs/'unit-0002.mp4').rename(second/'unit-0001.mp4')
        (second/'manifest.json').write_text(json.dumps({'version':1,'units':[{'size':a['size'],'sha256':a['sha256']},original[2]]}))
        b=run(second,self.root/'second-out','4482')
        self.assertAlmostEqual(b['duration_seconds'],1.5,delta=.2)
        self.assertLess(b['size'],8*1024*1024)
