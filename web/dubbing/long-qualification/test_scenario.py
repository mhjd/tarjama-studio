import http.server
import json
import pathlib
import subprocess
import sys
import tempfile
import threading
import unittest

SCRIPT = pathlib.Path(__file__).with_name("run_scenario.py")
PID, ORIGINAL, DUB = "a"*32, "b"*32, "c"*32

class Handler(http.server.BaseHTTPRequestHandler):
    started = False
    polls = 0
    posts = 0
    fail = False
    def log_message(self, *args): pass
    def send_json(self, value):
        data = json.dumps(value).encode(); self.send_response(200); self.send_header("Content-Type", "application/json"); self.end_headers(); self.wfile.write(data)
    def do_POST(self):
        type(self).started = True; type(self).posts += 1; self.send_json({})
    def do_GET(self):
        project = "/api/projects/" + PID
        if self.path == project:
            jobs = [{"id": ORIGINAL, "kind": "export_fr_low", "state": "succeeded"}] if type(self).started else []
            return self.send_json({"project": {"id": PID, "version": 1, "generation": 1, "media": "d"*32+".mp4", "media_identity": {"sha256": "e"*64}}, "jobs": jobs})
        if self.path == project + "/doublages":
            if not type(self).started: return self.send_json([])
            type(self).polls += 1
            state = "failed" if type(self).fail else ("running" if type(self).polls == 1 else "succeeded")
            return self.send_json([{"id": DUB, "source_version": 1, "generation": 1, "state": state}])
        if self.path in (project + "/exports/" + ORIGINAL, project + "/doublages/" + DUB):
            self.send_response(200); self.send_header("Content-Type", "video/mp4"); self.end_headers(); self.wfile.write(b"x"); return
        self.send_error(404)

class ScenarioTests(unittest.TestCase):
    def test_preflight_and_synthetic_lifecycle(self):
        Handler.started = False; Handler.polls = 0; Handler.posts = 0; Handler.fail = False
        server = http.server.HTTPServer(("127.0.0.1", 0), Handler)
        thread = threading.Thread(target=server.serve_forever, daemon=True); thread.start()
        try:
            with tempfile.TemporaryDirectory() as d:
                root = pathlib.Path(d)
                (root/"identity.json").write_text(json.dumps({"project": PID, "schema": "test_"+"f"*32, "version": 1, "media": "d"*32+".mp4", "source_sha256": "e"*64}))
                (root/"cookie.txt").write_text("tarjama_session=" + "a"*32)
                (root/"csrf.txt").write_text("f"*32)
                args = [sys.executable, str(SCRIPT), "--api-base", f"http://127.0.0.1:{server.server_port}", "--fixture-dir", d, "--events", str(root/"events.jsonl"), "--deadline-seconds", "15"]
                subprocess.run(args, check=True, capture_output=True)
                self.assertEqual(Handler.posts, 0)
                result = subprocess.run(args+["--execute"], check=True, capture_output=True, text=True, timeout=15)
                self.assertIn("PASS_LONG_AVAILABILITY", result.stdout)
                events = [json.loads(line)["event"] for line in (root/"events.jsonl").read_text().splitlines()]
                self.assertEqual(events, ["queued", "original_available_before_completion", "original_available_during_dubbing", "both_available"])
                Handler.started = False; Handler.polls = 0; Handler.posts = 0; Handler.fail = True
                failed = list(args); failed[failed.index(str(root/"events.jsonl"))] = str(root/"failure.jsonl")
                result = subprocess.run(failed+["--execute"], capture_output=True, text=True, timeout=15)
                self.assertNotEqual(result.returncode, 0)
                failed_events = [json.loads(line)["event"] for line in (root/"failure.jsonl").read_text().splitlines()]
                self.assertIn("dubbing_cancel_requested", failed_events)
                self.assertIn("original_cancel_requested", failed_events)
        finally:
            server.shutdown(); server.server_close(); thread.join()

if __name__ == "__main__": unittest.main()
