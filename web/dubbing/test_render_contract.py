import copy
import hashlib
import json
from pathlib import Path
import tempfile
import unittest

from render_contract import validate_inputs
from timing import CLIError

class RenderContractTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        files = {"source.mp4": b"source", "audio.wav": b"voice", "alignment.json": json.dumps({"words": [{"word": "Bonjour", "start": 0.1, "end": 0.4}, {"word": "monde", "start": 0.4, "end": 0.8}]}).encode()}
        self.inputs = {}
        for name, data in files.items():
            (self.root / name).write_bytes(data)
            self.inputs[name] = {"size": len(data), "sha256": hashlib.sha256(data).hexdigest()}
        self.manifest = {"version": 1, "source_ms": 2000, "voice_seconds": 1.0, "inputs": self.inputs, "segments": [{"id": "a", "start_ms": 0, "end_ms": 1000, "french": "Bonjour"}, {"id": "b", "start_ms": 1000, "end_ms": 2000, "french": "monde"}]}

    def test_valid_and_tampered(self):
        self.assertTrue(validate_inputs(self.root, self.manifest))
        (self.root / "audio.wav").write_bytes(b"other")
        with self.assertRaises(CLIError): validate_inputs(self.root, self.manifest)

    def test_invalid_segments(self):
        for mutate in (lambda x: x["segments"][1].update(id="a"), lambda x: x["segments"][1].update(start_ms=999), lambda x: x["segments"][1].update(end_ms=2001), lambda x: x.update(source_ms=True), lambda x: x.update(voice_seconds=float("nan")), lambda x: x["segments"][0].update(french="autre")):
            value = copy.deepcopy(self.manifest); mutate(value)
            with self.subTest(value=value), self.assertRaises(CLIError): validate_inputs(self.root, value)

    def test_reject_symlink(self):
        target = self.root / "audio.wav"
        target.unlink()
        target.symlink_to(self.root / "source.mp4")
        with self.assertRaises(CLIError): validate_inputs(self.root, self.manifest)

if __name__ == "__main__": unittest.main()
