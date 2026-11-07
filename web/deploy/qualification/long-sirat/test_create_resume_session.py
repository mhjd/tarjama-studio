import pathlib
import re
import subprocess
import sys
import tempfile
import unittest

SCRIPT = pathlib.Path(__file__).with_name("create_resume_session.py")

class SessionFilesTests(unittest.TestCase):
    def test_private_files_and_no_overwrite(self):
        with tempfile.TemporaryDirectory() as directory:
            root = pathlib.Path(directory)/"session"
            cmd = [sys.executable, str(SCRIPT), "--output-dir", str(root)]
            result = subprocess.run(cmd, capture_output=True, text=True, check=True)
            cookie = (root/"cookie.txt").read_text().strip(); csrf = (root/"csrf.txt").read_text().strip()
            self.assertRegex(cookie, r"^tarjama_session=[a-f0-9]{64}$"); self.assertRegex(csrf, r"^[a-f0-9]{32}$")
            self.assertEqual(root.stat().st_mode & 0o777, 0o700)
            self.assertTrue(all(p.stat().st_mode & 0o777 == 0o600 for p in root.iterdir()))
            self.assertNotIn(cookie, result.stdout+result.stderr); self.assertNotIn(csrf, result.stdout+result.stderr)
            self.assertNotEqual(subprocess.run(cmd,capture_output=True).returncode,0)
            self.assertEqual((root/"cookie.txt").read_text().strip(), cookie)

if __name__ == "__main__": unittest.main()
