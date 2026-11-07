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

import onepass_fifo_variable_profile as profile


class VariableFIFOTests(unittest.TestCase):
    def test_many_parts_silence_interruption_and_retry(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            inputs, outputs = root / 'inputs', root / 'outputs'
            inputs.mkdir(); outputs.mkdir()
            profile.INPUTS, profile.OUTPUTS = inputs, outputs
            audio = inputs / 'part-0000.flac'
            subprocess.run(['ffmpeg', '-nostdin', '-v', 'error', '-f', 'lavfi', '-i',
                            'sine=frequency=440:sample_rate=48000:duration=1', '-ac', '1', '-c:a', 'flac', str(audio)],
                           check=True, timeout=20)
            data = audio.read_bytes()
            parts = [{'kind': 'audio', 'name': audio.name, 'size': len(data), 'sha256': hashlib.sha256(data).hexdigest(), 'samples': 48000}]
            # More than 128 entries: a fixed 128-lot contract is insufficient.
            parts += [{'kind': 'silence', 'samples': 4800} for _ in range(129)]
            manifest = {'version': 2, 'sample_rate': 48000, 'output_samples': 48000 + 129*4800, 'parts': parts}
            raw = json.dumps(manifest).encode()
            (inputs / 'manifest.json').write_bytes(raw)
            loaded, _ = profile.load_manifest()
            self.assertEqual(len(loaded['parts']), 130)
            bad = dict(manifest); bad['parts'] = list(parts) + [{'kind': 'silence', 'samples': 0}]
            (inputs / 'manifest.json').write_text(json.dumps(bad))
            with self.assertRaises(ValueError): profile.load_manifest()
            too_many = dict(manifest); too_many['parts'] = [{'kind': 'silence', 'samples': 1} for _ in range(1001)]; too_many['output_samples'] = 1001
            (inputs / 'manifest.json').write_text(json.dumps(too_many))
            with self.assertRaises(ValueError): profile.load_manifest()
            too_long = dict(manifest); too_long['parts'] = [{'kind': 'silence', 'samples': 60*48000} for _ in range(240)] + [{'kind': 'silence', 'samples': 1}]; too_long['output_samples'] = 14400*48000 + 1
            (inputs / 'manifest.json').write_text(json.dumps(too_long))
            with self.assertRaises(ValueError): profile.load_manifest()
            wrong_hash = dict(manifest); wrong_hash['parts'] = [dict(parts[0], sha256='a'*64)] + parts[1:]
            (inputs / 'manifest.json').write_text(json.dumps(wrong_hash))
            with self.assertRaises(ValueError): profile.load_manifest()
            (inputs / 'manifest.json').write_bytes(raw)
            voice_fifo, result_fifo = outputs / 'voice.flac', outputs / 'result.json'
            os.mkfifo(voice_fifo, 0o600); os.mkfifo(result_fifo, 0o600)
            helper = ("import sys; sys.path.insert(0,sys.argv[3]); from pathlib import Path; import onepass_fifo_variable_profile as p; "
                      "p.INPUTS=Path(sys.argv[1]); p.OUTPUTS=Path(sys.argv[2]); p.main()")

            def run(interrupt):
                voice_fd = os.open(voice_fifo, os.O_RDONLY | os.O_NONBLOCK)
                result_fd = os.open(result_fifo, os.O_RDONLY | os.O_NONBLOCK)
                child = subprocess.Popen([sys.executable, '-B', '-c', helper, str(inputs), str(outputs), str(Path(profile.__file__).parent)],
                                         stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, start_new_session=True)
                audio_bytes, result_bytes = bytearray(), bytearray()
                deadline = time.monotonic() + 90
                try:
                    while time.monotonic() < deadline:
                        readable = select.select([voice_fd, result_fd], [], [], .1)[0]
                        for fd in readable:
                            block = os.read(fd, 65536)
                            if block and fd == voice_fd:
                                audio_bytes.extend(block)
                                if interrupt:
                                    os.killpg(child.pid, signal.SIGKILL)
                                    self.assertEqual(child.wait(timeout=10), -signal.SIGKILL)
                                    return bytes(audio_bytes), bytes(result_bytes)
                            elif block:
                                result_bytes.extend(block)
                        if child.poll() is not None:
                            for fd, out in ((voice_fd, audio_bytes), (result_fd, result_bytes)):
                                while True:
                                    try: b = os.read(fd, 65536)
                                    except BlockingIOError: break
                                    if not b: break
                                    out.extend(b)
                            break
                    self.assertEqual(child.wait(timeout=10), 0)
                    return bytes(audio_bytes), bytes(result_bytes)
                finally:
                    if child.poll() is None: os.killpg(child.pid, signal.SIGKILL); child.wait(timeout=10)
                    os.close(voice_fd); os.close(result_fd)

            partial, result = run(True)
            self.assertTrue(partial); self.assertFalse(result)
            complete, result = run(False)
            receipt = json.loads(result)
            self.assertEqual(receipt['manifest_sha256'], hashlib.sha256(raw).hexdigest())
            self.assertEqual(receipt['sha256'], hashlib.sha256(complete).hexdigest())
            self.assertEqual(receipt['samples'], manifest['output_samples'])
            saved = root / 'received.flac'; saved.write_bytes(complete)
            def pcm(p): return subprocess.check_output(['ffmpeg','-nostdin','-v','error','-i',str(p),'-ac','1','-ar','48000','-f','s16le','pipe:1'], timeout=30)
            self.assertEqual(pcm(saved), pcm(audio) + bytes(129*4800*2))
            # A quota exceeded during encoding must never emit a final receipt.
            voice_fd = os.open(voice_fifo, os.O_RDONLY | os.O_NONBLOCK)
            result_fd = os.open(result_fifo, os.O_RDONLY | os.O_NONBLOCK)
            capped = helper.replace('p.main()', 'p.MAX_OUTPUT=64; p.main()')
            try:
                child = subprocess.run([sys.executable, '-B', '-c', capped, str(inputs), str(outputs), str(Path(profile.__file__).parent)],
                                       stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=30)
                self.assertNotEqual(child.returncode, 0)
                self.assertEqual(os.read(result_fd, 2048), b'')
            finally:
                os.close(voice_fd); os.close(result_fd)


if __name__ == '__main__': unittest.main()
