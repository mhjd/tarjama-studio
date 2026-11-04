import hashlib
import json
import os
from pathlib import Path
import signal
import subprocess
import sys
import tempfile
import time
import unittest

import onepass_final_profile as profile


class OnePassFinalTests(unittest.TestCase):
    def test_two_parts_idempotent_and_tamper_rejected(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            profile.INPUTS = root / "inputs"
            profile.OUTPUTS = root / "outputs"
            profile.CAP = 16 * 1024 * 1024
            profile.INPUTS.mkdir()
            profile.OUTPUTS.mkdir()
            parts = []
            for i, frequency in enumerate((220, 440)):
                name = f"part-{i:04d}.flac"
                path = profile.INPUTS / name
                subprocess.run(["ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i",
                                f"sine=frequency={frequency}:sample_rate=48000:duration=1", "-ac", "1", "-c:a", "flac", str(path)],
                               check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=20)
                data = path.read_bytes()
                parts.append({"name": name, "size": len(data), "sha256": hashlib.sha256(data).hexdigest(), "samples": 48000})
            manifest = {"version": 1, "sample_rate": 48000, "output_samples": 96000, "parts": parts}
            (profile.INPUTS / "manifest.json").write_text(json.dumps(manifest), encoding="utf-8")
            # A matching total must not conceal a boundary shifted by 0.5 s.
            parts[0]["samples"], parts[1]["samples"] = 24000, 72000
            (profile.INPUTS / "manifest.json").write_text(json.dumps(manifest), encoding="utf-8")
            with self.assertRaisesRegex(ValueError, "durée de partie différente"):
                profile.main()
            parts[0]["samples"], parts[1]["samples"] = 48000, 48000
            (profile.INPUTS / "manifest.json").write_text(json.dumps(manifest), encoding="utf-8")
            # Kill the real qualification process after its private partial is
            # created. A fresh invocation must discard it and use the same lots.
            helper = ("import sys; sys.path.insert(0,sys.argv[3]); from pathlib import Path; import onepass_final_profile as p; "
                      "p.INPUTS=Path(__import__('sys').argv[1]); p.OUTPUTS=Path(__import__('sys').argv[2]); "
                      "p.CAP=16*1024*1024; p.main()")
            child = subprocess.Popen([sys.executable, "-B", "-c", helper, str(profile.INPUTS), str(profile.OUTPUTS), str(Path(profile.__file__).parent)],
                                     stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, start_new_session=True)
            deadline = time.monotonic() + 10
            try:
                while not (profile.OUTPUTS / "voice.partial").exists() and child.poll() is None and time.monotonic() < deadline:
                    time.sleep(.002)
                self.assertTrue((profile.OUTPUTS / "voice.partial").exists(), "partial output not observed")
                os.killpg(child.pid, signal.SIGKILL)
                self.assertEqual(child.wait(timeout=10), -signal.SIGKILL)
            finally:
                if child.poll() is None:
                    os.killpg(child.pid, signal.SIGKILL)
                    child.wait(timeout=10)
            self.assertFalse((profile.OUTPUTS / "result.json").exists())
            profile.main()
            before = (profile.OUTPUTS / "voice.flac").read_bytes()
            metadata = json.loads((profile.OUTPUTS / "result.json").read_text())
            self.assertEqual(metadata["samples"], 96000)
            def pcm(path):
                return subprocess.run(["ffmpeg", "-nostdin", "-v", "error", "-i", str(path), "-ac", "1", "-ar", "48000", "-f", "s16le", "pipe:1"],
                                      check=True, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, timeout=20).stdout
            self.assertEqual(pcm(profile.INPUTS / parts[0]["name"]) + pcm(profile.INPUTS / parts[1]["name"]), pcm(profile.OUTPUTS / "voice.flac"))
            profile.main()
            self.assertEqual(before, (profile.OUTPUTS / "voice.flac").read_bytes())
            (profile.INPUTS / parts[0]["name"]).write_bytes(b"tampered")
            with self.assertRaises(ValueError):
                profile.main()
            self.assertEqual(before, (profile.OUTPUTS / "voice.flac").read_bytes())


if __name__ == "__main__":
    unittest.main()
