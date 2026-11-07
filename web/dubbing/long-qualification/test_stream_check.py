import http.server
import importlib.util
import os
import pathlib
import signal
import subprocess
import sys
import tempfile
import threading
import time
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location("stream_check", pathlib.Path(__file__).with_name("stream_check.py"))
check = importlib.util.module_from_spec(spec)
spec.loader.exec_module(check)

class Handler(http.server.BaseHTTPRequestHandler):
    def log_message(self, *args): pass
    def do_GET(self):
        if self.headers.get("Cookie") != "tarjama_session=" + "a" * 32:
            self.send_error(401); return
        self.send_response(200)
        self.send_header("Content-Type", "video/mp4")
        self.end_headers()
        self.wfile.write(b"synthetic-test-data" * 4096)

class StreamTests(unittest.TestCase):
    def test_empty_video_is_not_available(self):
        from io import BytesIO
        empty = BytesIO(b""); empty.status = 200
        with patch.object(check, "open_url", return_value=empty):
            with self.assertRaisesRegex(ValueError, "empty"): check.available("unused", "unused")

    def test_stream_timing_reports_start_duration_and_end_without_inventing_missing_values(self):
        timing = check.stream_timing({"video": {"start_time": "0.083438", "duration": "7200.25"}, "audio": {"start_time": "0", "duration": "7200.0"}})
        self.assertEqual(timing["video_minus_audio_start_seconds"], 0.083438)
        self.assertEqual(timing["video_minus_audio_duration_seconds"], 0.25)
        self.assertEqual(timing["video_minus_audio_end_seconds"], 0.333438)
        missing = check.stream_timing({"video": {"start_time": "nan", "duration": "N/A"}, "audio": {"start_time": "0", "duration": "2"}})
        self.assertTrue(all(value is None for value in missing.values()))

    def test_restrict_url_and_cookie(self):
        with self.assertRaises(ValueError): check.checked_url("http://example.com/api/projects/" + "a"*32 + "/exports/" + "b"*32)
        with self.assertRaises(ValueError): check.checked_url("http://127.0.0.1:80/anything")
        with tempfile.NamedTemporaryFile(mode="w") as f:
            f.write("tarjama_session=short\n"); f.flush()
            with self.assertRaises(ValueError): check.cookie_from_file(f.name)

    def test_stream_digest_and_limits_without_real_media(self):
        server = http.server.HTTPServer(("127.0.0.1", 0), Handler)
        thread = threading.Thread(target=server.serve_forever, daemon=True); thread.start()
        url = f"http://127.0.0.1:{server.server_port}/api/projects/" + "a"*32 + "/exports/" + "b"*32
        try:
            with tempfile.TemporaryDirectory() as directory:
                for name, output in (("ffmpeg", ""), ("ffprobe", '{"streams":[{"codec_type":"video","nb_frames":"172800"},{"codec_type":"audio"}]}')):
                    path = pathlib.Path(directory, name)
                    path.write_text("#!/usr/bin/python3\nimport sys\nsys.stdin.buffer.read()\nsys.stdout.write(" + repr(output) + ")\n")
                    path.chmod(0o700)
                with patch.dict(os.environ, {"PATH": directory}):
                    self.assertTrue(check.available(url, "tarjama_session=" + "a"*32)["available"])
                    result = check.check_video(url, "tarjama_session=" + "a"*32, directory, 1024*1024)
                    self.assertEqual(result["bytes"], len(b"synthetic-test-data")*4096)
                    self.assertEqual(result["metadata"]["streams"][0]["nb_frames"], "172800")
                    with self.assertRaises(ValueError): check.check_video(url, "tarjama_session=" + "a"*32, directory, 1024)
        finally:
            server.shutdown(); server.server_close(); thread.join()

    def test_sigterm_stops_decoder_processes(self):
        server = http.server.HTTPServer(("127.0.0.1", 0), Handler)
        thread = threading.Thread(target=server.serve_forever, daemon=True); thread.start()
        try:
            with tempfile.TemporaryDirectory() as directory:
                root = pathlib.Path(directory)
                for name in ("ffmpeg", "ffprobe"):
                    path = root/name
                    path.write_text("#!/usr/bin/python3\nimport os,time,pathlib\npathlib.Path(os.environ['TEST_PID_DIR']," + repr(name+".pid") + ").write_text(str(os.getpid()))\ntime.sleep(60)\n")
                    path.chmod(0o700)
                cookie = root/"cookie"; cookie.write_text("tarjama_session="+"a"*32)
                base = f"http://127.0.0.1:{server.server_port}/api/projects/"+"a"*32
                args = [sys.executable, str(pathlib.Path(__file__).with_name("stream_check.py")), "--phase", "after", "--original-url", base+"/exports/"+"b"*32, "--dubbed-url", base+"/doublages/"+"c"*32, "--cookie-file", str(cookie), "--disk-path", directory, "--output", str(root/"result.json"), "--deadline-seconds", "30"]
                process = subprocess.Popen(args, env=dict(os.environ, PATH=directory, TEST_PID_DIR=directory), stdout=subprocess.PIPE, stderr=subprocess.PIPE)
                try:
                    until = time.monotonic()+8
                    while time.monotonic()<until:
                        if all((root/(name+".pid")).is_file() for name in ("ffmpeg", "ffprobe")): break
                        if process.poll() is not None: self.fail("checker exited before signal")
                        time.sleep(.05)
                    else: self.fail("decoder processes did not start")
                    pids = [int((root/(name+".pid")).read_text()) for name in ("ffmpeg", "ffprobe")]
                    process.send_signal(signal.SIGTERM); process.communicate(timeout=8)
                    self.assertFalse((root/"result.json").exists())
                    for pid in pids:
                        with self.assertRaises(ProcessLookupError): os.kill(pid, 0)
                finally:
                    if process.poll() is None: process.kill(); process.communicate()
        finally:
            server.shutdown(); server.server_close(); thread.join()

if __name__ == "__main__": unittest.main()
