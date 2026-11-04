import hashlib
import json
import os
from pathlib import Path
import select
import signal
import subprocess
import sys
import tempfile
import time
import unittest

import onepass_fifo_profile as profile


class OnePassFIFOTests(unittest.TestCase):
    def test_stream_interruption_and_retry(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            inputs, outputs = root / 'inputs', root / 'outputs'
            inputs.mkdir()
            outputs.mkdir()
            profile.INPUTS, profile.OUTPUTS = inputs, outputs
            parts = []
            for i, hz in enumerate((220, 440)):
                path = inputs / f'part-{i:04d}.flac'
                subprocess.run(['ffmpeg', '-nostdin', '-v', 'error', '-f', 'lavfi', '-i',
                                f'sine=frequency={hz}:sample_rate=48000:duration=3', '-ac', '1', '-c:a', 'flac', str(path)],
                               check=True, timeout=20)
                raw = path.read_bytes()
                parts.append({'name': path.name, 'size': len(raw), 'sha256': hashlib.sha256(raw).hexdigest(), 'samples': 144000})
            manifest = {'version': 1, 'sample_rate': 48000, 'output_samples': 288000, 'parts': parts}
            raw_manifest = json.dumps(manifest).encode()
            (inputs / 'manifest.json').write_bytes(raw_manifest)
            fifo = outputs / 'voice.flac'
            os.mkfifo(fifo, 0o600)
            with self.assertRaises(OSError):
                profile.main()  # no broker reader
            self.assertFalse((outputs / 'result.json').exists())

            helper = ("import sys; sys.path.insert(0,sys.argv[3]); from pathlib import Path; import onepass_fifo_profile as p; "
                      "p.INPUTS=Path(sys.argv[1]); p.OUTPUTS=Path(sys.argv[2]); p.main()")

            def run_stream(interrupt):
                reader = os.open(fifo, os.O_RDONLY | os.O_NONBLOCK)
                child = subprocess.Popen([sys.executable, '-B', '-c', helper, str(inputs), str(outputs), str(Path(profile.__file__).parent)],
                                         stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, start_new_session=True)
                data = bytearray()
                deadline = time.monotonic() + 30
                try:
                    while time.monotonic() < deadline:
                        if select.select([reader], [], [], .1)[0]:
                            block = os.read(reader, 65536)
                            if block:
                                data.extend(block)
                                if interrupt:
                                    os.killpg(child.pid, signal.SIGKILL)
                                    self.assertEqual(child.wait(timeout=10), -signal.SIGKILL)
                                    return bytes(data)
                            elif child.poll() is not None:
                                break
                        if child.poll() is not None and not select.select([reader], [], [], 0)[0]:
                            break
                    self.assertEqual(child.wait(timeout=10), 0)
                    return bytes(data)
                finally:
                    if child.poll() is None:
                        os.killpg(child.pid, signal.SIGKILL)
                        child.wait(timeout=10)
                    os.close(reader)

            self.assertTrue(run_stream(True))
            self.assertFalse((outputs / 'result.json').exists())
            self.assertTrue(os.path.exists(fifo))
            data = run_stream(False)
            meta = json.loads((outputs / 'result.json').read_bytes())
            self.assertEqual(meta['manifest_sha256'], hashlib.sha256(raw_manifest).hexdigest())
            self.assertEqual(meta['sha256'], hashlib.sha256(data).hexdigest())
            self.assertEqual(meta['size'], len(data))
            self.assertEqual(meta['samples'], 288000)
            stream_file = root / 'received.flac'
            stream_file.write_bytes(data)

            def pcm(path):
                return subprocess.check_output(['ffmpeg', '-nostdin', '-v', 'error', '-i', str(path), '-ac', '1', '-ar', '48000', '-f', 's16le', 'pipe:1'], timeout=20)
            self.assertEqual(pcm(inputs / parts[0]['name']) + pcm(inputs / parts[1]['name']), pcm(stream_file))


if __name__ == '__main__':
    unittest.main()
