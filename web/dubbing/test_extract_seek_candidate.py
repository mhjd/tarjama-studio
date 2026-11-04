import hashlib
import json
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest
from unittest.mock import patch

from extract_seek_candidate import run, validate
from timing import CLIError


@unittest.skipUnless(shutil.which('ffmpeg') and shutil.which('ffprobe'), 'FFmpeg requis')
class SeekCandidateTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.inputs = self.root / 'inputs'; self.inputs.mkdir()
        self.authority = self.root / 'authority'; self.authority.mkdir()
        self.source = self.inputs / 'source.mp4'
        subprocess.run(['ffmpeg', '-nostdin', '-v', 'error', '-f', 'lavfi', '-i',
                        "color=c=red:s=320x180:r=24:d=4,drawbox=x=0:y=0:w=iw:h=ih:color=blue:t=fill:enable='gte(t,2)'",
                        '-f', 'lavfi', '-i', "aevalsrc='0.1*sin(2*PI*if(lt(t,2),440*t,880*t))':s=48000:d=4",
                        '-c:v', 'libx264', '-threads', '1', '-g', '48', '-pix_fmt', 'yuv420p',
                        '-c:a', 'aac', '-shortest', str(self.source)], check=True)
        self.identity = {'size': self.source.stat().st_size,
                         'sha256': hashlib.sha256(self.source.read_bytes()).hexdigest()}
        self.proof = {'version': 1, 'source': self.identity.copy()}
        self.request = {'version': 2, 'source': self.identity.copy(), 'start_ms': 0, 'end_ms': 1000}
        self.write()

    def write(self):
        (self.inputs / 'manifest.json').write_text(json.dumps(self.request))
        (self.authority / 'source.json').write_text(json.dumps(self.proof))

    def test_attestation_and_request_are_strict(self):
        for change in ('proof', 'size', 'path', 'bool', 'duration', 'hash'):
            with self.subTest(change=change):
                before_request = json.loads(json.dumps(self.request)); before_proof = json.loads(json.dumps(self.proof))
                if change == 'proof': self.proof['source']['sha256'] = 'a' * 64
                if change == 'size': self.request['source']['size'] += 1
                if change == 'path': self.request['path'] = '/etc/passwd'
                if change == 'bool': self.request['start_ms'] = False
                if change == 'duration': self.request['end_ms'] = 7200001
                if change == 'hash': self.request['source']['sha256'] = 'x' * 64
                self.write()
                with self.assertRaises(CLIError): validate(self.inputs, self.authority)
                self.request, self.proof = before_request, before_proof
        self.write()
        (self.authority / 'source.json').unlink()
        with self.assertRaises(CLIError): validate(self.inputs, self.authority)

    def test_accurate_non_keyframe_boundaries_and_audio(self):
        self.request.update(start_ms=1250, end_ms=2750); self.write()
        with patch('extract_seek_candidate.digest', wraps=__import__('extract_seek_candidate').digest) as hashed:
            info = run(self.inputs, self.authority, self.root / 'out')
        self.assertEqual(hashed.call_count, 1)  # output only; admission hashes the pinned source
        self.assertEqual(info['source'], self.identity)
        self.assertAlmostEqual(info['duration_ms'], 1500, delta=100)
        movie = self.root / 'out' / 'result.mp4'
        def color(t):
            return tuple(subprocess.check_output(['ffmpeg', '-nostdin', '-v', 'error', '-ss', str(t),
                '-i', str(movie), '-frames:v', '1', '-vf', 'scale=1:1', '-f', 'rawvideo', '-pix_fmt', 'rgb24', '-']))
        red, blue = color(.5), color(1.0)
        self.assertGreater(red[0], red[2] + 80); self.assertGreater(blue[2], blue[0] + 80)
        data = subprocess.check_output(['ffmpeg', '-nostdin', '-v', 'error', '-ss', '0.65', '-t', '0.2',
            '-i', str(movie), '-map', '0:a:0', '-ac', '1', '-ar', '48000', '-f', 's16le', '-'])
        import array
        samples = array.array('h', data)
        self.assertGreater(len(samples), 9000)
        self.assertTrue(all(sum(x*x for x in samples[i:i+1200]) / 1200 > 10000 for i in range(0, 8400, 1200)))
        def crossings(x): return sum(1 for a,b in zip(x,x[1:]) if a <= 0 < b)
        self.assertLess(crossings(samples[:2400]), 30)
        self.assertGreater(crossings(samples[7200:9600]), 38)

    def test_source_replacement_during_execution_is_not_published(self):
        import extract_seek_candidate as candidate
        original = candidate.bounded_run
        calls = 0
        def replace_source(*args, **kwargs):
            nonlocal calls
            original(*args, **kwargs)
            calls += 1
            if calls == 1:
                replacement = self.inputs / 'replacement.mp4'
                shutil.copyfile(self.source, replacement)
                replacement.replace(self.source)
        with patch.object(candidate, 'bounded_run', side_effect=replace_source), self.assertRaises(CLIError):
            run(self.inputs, self.authority, self.root / 'out')
        self.assertFalse((self.root / 'out' / 'result.mp4').exists())
        self.assertFalse((self.root / 'out' / 'result.json').exists())

    def test_truncated_result_is_not_published(self):
        with patch('extract_seek_candidate.MAX_RESULT', 1000), self.assertRaises(CLIError):
            run(self.inputs, self.authority, self.root / 'out')
        self.assertFalse((self.root / 'out' / 'result.mp4').exists())
