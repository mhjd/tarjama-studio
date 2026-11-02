import hashlib
import json
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest
from unittest.mock import patch
from assemble_units import assemble
from timing import CLIError

@unittest.skipUnless(shutil.which('ffmpeg') and shutil.which('ffprobe'), 'FFmpeg requis')
class AssembleUnitsTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory(); self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        for i in range(3):
            subprocess.run(['ffmpeg','-nostdin','-v','error','-f','lavfi','-i','color=c=black:s=160x90:r=24:d=1',
              '-f','lavfi','-i','sine=frequency=440:sample_rate=48000:duration=1', '-c:v','libx264',
              '-threads','1','-pix_fmt','yuv420p','-c:a','aac','-shortest',str(self.root/f'unit-{i:04d}.mp4')], check=True)
        self.fingerprints=[]
        for i in range(3):
            p=self.root/f'unit-{i:04d}.mp4'; self.fingerprints.append({'size':p.stat().st_size,'sha256':hashlib.sha256(p.read_bytes()).hexdigest()})
    def test_real_assembly_and_decoding(self):
        result=assemble(self.root,self.fingerprints,max_output_bytes=1024*1024)
        self.assertEqual(result['units'],3)
        self.assertAlmostEqual(result['duration_seconds'],3,delta=.2)
        self.assertTrue((self.root/'assembled.mp4').is_file())
        metadata = subprocess.check_output(['ffprobe','-v','error','-show_entries','format_tags=comment','-of','json',str(self.root/'assembled.mp4')])
        self.assertIn('4482_3103_000063-0001_enhanced.wav', json.loads(metadata)['format']['tags']['comment'])
        self.assertFalse((self.root/'units.concat').exists())
    def test_tampering_and_full_output_leave_no_publication(self):
        self.fingerprints[1]['sha256']='0'*64
        with self.assertRaises(CLIError): assemble(self.root,self.fingerprints,max_output_bytes=1024*1024)
        self.assertFalse((self.root/'assembled.mp4').exists())
    def test_interruption_cleans_partial(self):
        def fail(*args, **kwargs):
            (self.root/'assembled.partial.mp4').write_bytes(b'partial')
            raise CLIError('interruption')
        with patch('assemble_units.bounded_run',fail), self.assertRaises(CLIError):
            assemble(self.root,self.fingerprints,max_output_bytes=1024*1024)
        self.assertFalse((self.root/'assembled.mp4').exists())
        self.assertFalse((self.root/'assembled.partial.mp4').exists())
        self.assertFalse((self.root/'units.concat').exists())

    def test_output_limit_never_publishes_truncated_file(self):
        with self.assertRaises(CLIError):
            assemble(self.root, self.fingerprints, max_output_bytes=500)
        self.assertFalse((self.root/'assembled.mp4').exists())
        self.assertFalse((self.root/'assembled.partial.mp4').exists())

    def test_incompatible_media_is_rejected(self):
        path = self.root/'unit-0001.mp4'; path.unlink()
        subprocess.run(['ffmpeg','-nostdin','-v','error','-f','lavfi','-i','color=c=black:s=320x180:r=24:d=1',
          '-f','lavfi','-i','sine=frequency=440:sample_rate=48000:duration=1','-c:v','libx264','-threads','1',
          '-pix_fmt','yuv420p','-c:a','aac','-shortest',str(path)],check=True)
        self.fingerprints[1]={'size':path.stat().st_size,'sha256':hashlib.sha256(path.read_bytes()).hexdigest()}
        with self.assertRaises(CLIError): assemble(self.root,self.fingerprints,max_output_bytes=1024*1024)
        self.assertFalse((self.root/'assembled.mp4').exists())
