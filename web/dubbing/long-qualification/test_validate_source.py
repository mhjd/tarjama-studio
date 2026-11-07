import hashlib
import json
import pathlib
import subprocess
import sys
import tempfile
import unittest

SCRIPT = pathlib.Path(__file__).with_name("validate_source.py")

class SourceTests(unittest.TestCase):
    def test_rejects_over_limit_before_reading_sparse_source(self):
        with tempfile.TemporaryDirectory() as d:
            root = pathlib.Path(d)
            source = root / "source.mp4"
            with source.open("wb") as f: f.truncate(1024**3 + 1)
            segments = root / "segments.json"; segments.write_text("{}")
            result = subprocess.run([sys.executable, str(SCRIPT), "--source", str(source), "--segments", str(segments), "--expected-sha256", "a"*64, "--duration-ms", "7200000", "--output", str(root/"report.json")], capture_output=True, timeout=5)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn(b"1 GiB", result.stderr)
            self.assertFalse((root/"report.json").exists())

    def test_valid_copy_and_overlapping_segments_rejected(self):
        with tempfile.TemporaryDirectory() as d:
            root = pathlib.Path(d)
            source = root / "source.mp4"; source.write_bytes(b"synthetic source")
            segments = root / "segments.json"
            rows = [{"id": "one", "version": 1, "start_ms": 0, "end_ms": 1000, "arabic": "x", "french": "y"}, {"id": "two", "version": 1, "start_ms": 1000, "end_ms": 1500, "arabic": "x", "french": "y"}]
            segments.write_text(json.dumps({"segments": rows}))
            report = root / "report.json"
            args = [sys.executable, str(SCRIPT), "--source", str(source), "--segments", str(segments), "--expected-sha256", hashlib.sha256(source.read_bytes()).hexdigest(), "--duration-ms", "2000", "--output", str(report)]
            subprocess.run(args, check=True, capture_output=True)
            self.assertEqual(json.loads(report.read_text())["segments_count"], 2)
            self.assertEqual(report.stat().st_mode & 0o777, 0o600)
            self.assertNotEqual(subprocess.run(args, capture_output=True).returncode, 0)
            rows[1]["start_ms"] = 999; segments.write_text(json.dumps({"segments": rows}))
            args[-1] = str(root / "bad.json")
            self.assertNotEqual(subprocess.run(args, capture_output=True).returncode, 0)
            self.assertFalse((root / "bad.json").exists())

if __name__ == "__main__": unittest.main()
