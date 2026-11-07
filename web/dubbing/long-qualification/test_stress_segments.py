import json
import pathlib
import subprocess
import sys
import tempfile
import unittest

SCRIPT = pathlib.Path(__file__).with_name("prepare_stress_segments.py")

class StressSegmentsTests(unittest.TestCase):
    def test_fixture_is_bounded_private_and_not_overwritten(self):
        with tempfile.TemporaryDirectory() as directory:
            path = pathlib.Path(directory) / "segments.json"
            args = [sys.executable, str(SCRIPT), "--output", str(path)]
            subprocess.run(args, check=True, capture_output=True)
            segments = json.loads(path.read_text())["segments"]
            self.assertEqual(len(segments), 240)
            self.assertEqual(segments[0]["start_ms"], 0)
            self.assertEqual(segments[-1]["end_ms"], 7190000)
            self.assertTrue(all(a["end_ms"] < b["start_ms"] for a, b in zip(segments, segments[1:])))
            self.assertEqual(path.stat().st_mode & 0o777, 0o600)
            self.assertNotEqual(subprocess.run(args, capture_output=True).returncode, 0)

if __name__ == "__main__":
    unittest.main()
