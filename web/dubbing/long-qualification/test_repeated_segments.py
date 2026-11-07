import hashlib
import json
import pathlib
import subprocess
import sys
import tempfile
import unittest

SCRIPT = pathlib.Path(__file__).with_name("prepare_repeated_segments.py")

class RepeatSegmentsTests(unittest.TestCase):
    def test_offset_cutoff_and_fencing(self):
        with tempfile.TemporaryDirectory() as directory:
            root = pathlib.Path(directory)
            original = root / "segments.json"
            original.write_text(json.dumps({"segments": [
                {"start_ms": 0, "end_ms": 2000, "arabic": "نص", "french": "bonjour"},
                {"start_ms": 3610000, "end_ms": 3612000, "arabic": "نص", "french": "fin"},
            ]}))
            output = root / "repeated.json"
            args = [sys.executable, str(SCRIPT), "--segments", str(original), "--segments-sha256", hashlib.sha256(original.read_bytes()).hexdigest(), "--repeat-offset-ms", "3612829", "--output", str(output)]
            subprocess.run(args, check=True, capture_output=True)
            rows = json.loads(output.read_text())["segments"]
            self.assertEqual(len(rows), 3)
            self.assertEqual(rows[-1]["start_ms"], 3612829)
            self.assertEqual(len({row["id"] for row in rows}), 3)
            self.assertEqual(output.stat().st_mode & 0o777, 0o600)
            self.assertNotEqual(subprocess.run(args, capture_output=True).returncode, 0)
            args[args.index("--segments-sha256") + 1] = "a" * 64
            args[-1] = str(root / "bad.json")
            self.assertNotEqual(subprocess.run(args, capture_output=True).returncode, 0)
            self.assertFalse((root / "bad.json").exists())

if __name__ == "__main__":
    unittest.main()
