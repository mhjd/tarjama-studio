import hashlib
import json
import pathlib
import subprocess
import sys
import tempfile
import unittest

SCRIPT = pathlib.Path(__file__).with_name("prepare_fixture.py")

class FixtureTests(unittest.TestCase):
    def test_rejects_oversized_source_report(self):
        with tempfile.TemporaryDirectory() as d:
            root = pathlib.Path(d)
            segments = root / "segments.json"
            segments.write_text(json.dumps({"segments": [{"id":"a", "version":1, "start_ms":0, "end_ms":1000, "arabic":"x", "french":"y"}]}))
            report = root / "validation.json"
            report.write_text(json.dumps({"segments_sha256": hashlib.sha256(segments.read_bytes()).hexdigest(), "segments_count":1, "source_sha256":"a"*64, "source_bytes":1024**3+1, "declared_duration_ms":7200000}))
            output = root / "fixture"
            result = subprocess.run([sys.executable, str(SCRIPT), "--validation-report", str(report), "--segments", str(segments), "--schema", "test_"+"a"*32, "--media", "b"*32+".mp4", "--output-dir", str(output)], capture_output=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertFalse(output.exists())

    def test_seed_is_private_and_fenced(self):
        with tempfile.TemporaryDirectory() as d:
            root = pathlib.Path(d)
            segments = root / "segments.json"
            segments.write_text(json.dumps({"segments": [{"id":"a", "version":1, "start_ms":0, "end_ms":1000, "arabic":"x", "french":"y"}]}))
            report = root / "validation.json"
            report.write_text(json.dumps({"segments_sha256": hashlib.sha256(segments.read_bytes()).hexdigest(), "segments_count":1, "source_sha256":"a"*64, "source_bytes":100, "declared_duration_ms":1000}))
            output = root / "fixture"
            args = [sys.executable, str(SCRIPT), "--validation-report", str(report), "--segments", str(segments), "--schema", "test_"+"a"*32, "--media", "b"*32+".mp4", "--output-dir", str(output)]
            subprocess.run(args, check=True, capture_output=True)
            sql = (output/"fixture.sql").read_text()
            self.assertIn("current_database() <> 'qualification'", sql)
            self.assertIn("schema must be empty", sql)
            self.assertNotIn((output/"cookie.txt").read_text().strip().split("=",1)[1], sql)
            self.assertTrue(all(p.stat().st_mode & 0o777 == 0o600 for p in output.iterdir()))
            self.assertNotEqual(subprocess.run(args, capture_output=True).returncode, 0)

if __name__ == "__main__": unittest.main()
