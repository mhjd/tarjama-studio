import hashlib
import json
from pathlib import Path
import tempfile
import unittest
from render_profile import run
from timing import CLIError

class RenderProfileTests(unittest.TestCase):
    def setUp(self):
        self.tmp=tempfile.TemporaryDirectory();self.addCleanup(self.tmp.cleanup)
        self.root=Path(self.tmp.name);self.inputs=self.root/'in';self.outputs=self.root/'out';self.inputs.mkdir()
    def test_reject_unknown_voice_and_missing_manifest(self):
        for voice in ('anything','4482'):
            with self.assertRaises(CLIError):run(self.inputs,self.outputs,voice)
        self.assertFalse((self.outputs/'result.mp4').exists())
    def test_reject_changed_or_oversized_input_before_media_execution(self):
        inputs={}
        for name in ('source.mp4','audio.wav','alignment.json'):
            data=b'fake';(self.inputs/name).write_bytes(data)
            inputs[name]={'size':len(data),'sha256':hashlib.sha256(data).hexdigest()}
        manifest={'version':1,'source_ms':1000,'voice_seconds':1,'inputs':inputs,
                  'segments':[{'id':'segment','start_ms':0,'end_ms':1000,'french':'Bonjour'}]}
        path=self.inputs/'manifest.json';path.write_text(json.dumps(manifest))
        (self.inputs/'audio.wav').write_bytes(b'tampered')
        with self.assertRaises(CLIError):run(self.inputs,self.outputs,'4482')
        self.assertFalse((self.outputs/'result.mp4').exists())
        manifest['inputs']['audio.wav']['size']=8*1024*1024+1
        path.write_text(json.dumps(manifest))
        with self.assertRaises(CLIError):run(self.inputs,self.outputs,'4482')
        self.assertFalse((self.outputs/'result.mp4').exists())
