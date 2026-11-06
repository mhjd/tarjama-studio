import http.server
import importlib.util
import os
import pathlib
import tempfile
import threading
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
                for name, output in (("ffmpeg", ""), ("ffprobe", '{"streams":[{"codec_type":"video"},{"codec_type":"audio"}]}')):
                    path = pathlib.Path(directory, name)
                    path.write_text("#!/usr/bin/python3\nimport sys\nsys.stdin.buffer.read()\nsys.stdout.write(" + repr(output) + ")\n")
                    path.chmod(0o700)
                with patch.dict(os.environ, {"PATH": directory}):
                    self.assertTrue(check.available(url, "tarjama_session=" + "a"*32)["available"])
                    result = check.check_video(url, "tarjama_session=" + "a"*32, directory, 1024*1024)
                    self.assertEqual(result["bytes"], len(b"synthetic-test-data")*4096)
                    with self.assertRaises(ValueError): check.check_video(url, "tarjama_session=" + "a"*32, directory, 1024)
        finally:
            server.shutdown(); server.server_close(); thread.join()

if __name__ == "__main__": unittest.main()
