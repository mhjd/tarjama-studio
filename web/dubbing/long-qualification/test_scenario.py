import http.server
import hashlib
import json
import pathlib
import subprocess
import sys
import tempfile
import threading
import time
import unittest

SCRIPT = pathlib.Path(__file__).with_name("run_scenario.py")
PID, ORIGINAL, DUB = "a"*32, "b"*32, "c"*32

class Handler(http.server.BaseHTTPRequestHandler):
    dub_id = DUB
    expected_cookie = None
    started = False
    polls = 0
    posts = 0
    fail = False
    block_completion = False
    mutate_segments = False
    recovery_prepared = False
    def log_message(self, *args): pass
    def send_json(self, value):
        data = json.dumps(value).encode(); self.send_response(200); self.send_header("Content-Type", "application/json"); self.end_headers(); self.wfile.write(data)
    def do_POST(self):
        type(self).started = True; type(self).posts += 1; self.send_json({})
    def do_GET(self):
        if type(self).expected_cookie and self.headers.get("Cookie") != type(self).expected_cookie:
            self.send_error(401); return
        project = "/api/projects/" + PID
        if self.path == project:
            jobs = [{"id": ORIGINAL, "kind": "export_fr_low", "state": "succeeded"}] if type(self).started else []
            media = "d"*32+".mp4"
            segment = "changed" if type(self).started and type(self).mutate_segments else "x"
            return self.send_json({"project": {"id": PID, "version": 1, "generation": 1, "media": media, "duration_ms": 1000, "segments": [{"id":segment}], "media_identity": {"name":media,"size":100,"generation":1,"sha256":"e"*64}}, "jobs": jobs})
        if self.path == project + "/doublages":
            if not type(self).started: return self.send_json([])
            type(self).polls += 1
            state = "failed" if type(self).fail else ("running" if type(self).block_completion or type(self).polls == 1 else "succeeded")
            return self.send_json([{"id": type(self).dub_id, "source_version": 1, "generation": 1, "state": state, "recovery_prepared": type(self).recovery_prepared}])
        if self.path in (project + "/exports/" + ORIGINAL, project + "/doublages/" + type(self).dub_id):
            self.send_response(200); self.send_header("Content-Type", "video/mp4"); self.end_headers(); self.wfile.write(b"x"); return
        self.send_error(404)

class ScenarioTests(unittest.TestCase):
    def test_memory_resume_creates_distinct_intent_and_preserves_old_journals(self):
        Handler.started=True; Handler.polls=0; Handler.posts=0; Handler.fail=False; Handler.block_completion=True; Handler.mutate_segments=False; Handler.recovery_prepared=True
        Handler.dub_id="955d0ec1fa2ba59703cd6d166046e6af"
        server=http.server.HTTPServer(("127.0.0.1",0),Handler)
        thread=threading.Thread(target=server.serve_forever,daemon=True);thread.start()
        try:
            with tempfile.TemporaryDirectory() as d:
                root=pathlib.Path(d)
                (root/"identity.json").write_text(json.dumps({"project":PID,"schema":"test_"+"f"*32,"version":1,"media":"d"*32+".mp4","source_sha256":"e"*64,"source_size":100,"duration_ms":1000,"segments_count":1}))
                (root/"cookie.txt").write_text("tarjama_session="+"a"*32);(root/"csrf.txt").write_text("f"*32)
                sha=hashlib.sha256(json.dumps([{"id":"x"}],sort_keys=True,separators=(",",":")).encode()).hexdigest()
                legacy=[{"event":"start_intent","deadline_unix":1794025546,"segments_sha256":sha},{"event":"stopped","original_id":ORIGINAL,"dubbing_id":Handler.dub_id},{"event":"dubbing_cancel_requested"},{"event":"original_cancel_unconfirmed"}]
                earlier=[{"event":"existing_job_intent","original_id":ORIGINAL,"dubbing_id":Handler.dub_id,"segments_sha256":sha},{"event":"stopped","original_id":ORIGINAL,"dubbing_id":Handler.dub_id},{"event":"dubbing_cancel_unconfirmed"},{"event":"original_cancel_unconfirmed"}]
                old=root/"scenario.jsonl";mid=root/"resume-existing-v2.jsonl";events=root/"resume-memory-v1.jsonl"
                old.write_text("".join(json.dumps(e)+"\n" for e in legacy));mid.write_text("".join(json.dumps(e)+"\n" for e in earlier));old_bytes=old.read_bytes();mid_bytes=mid.read_bytes()
                args=[sys.executable,str(SCRIPT),"--api-base",f"http://127.0.0.1:{server.server_port}","--fixture-dir",d,"--events",str(events),"--deadline-seconds","30","--poll-seconds","1","--resume-existing-job","--resume-memory-78"]
                subprocess.run(args+["--prepare-existing"],check=True,capture_output=True)
                intent=json.loads(events.read_text());self.assertEqual(intent["memory_journal_sha256"],hashlib.sha256(mid_bytes).hexdigest())
                subprocess.run(args+["--prepare-existing"],check=True,capture_output=True)
                self.assertEqual(old.read_bytes(),old_bytes);self.assertEqual(mid.read_bytes(),mid_bytes);self.assertEqual(Handler.posts,0)
                mid.write_bytes(mid_bytes+b" ")
                self.assertNotEqual(subprocess.run(args+["--prepare-existing"],capture_output=True).returncode,0)
        finally:
            Handler.dub_id=DUB;Handler.recovery_prepared=False;Handler.block_completion=False
            server.shutdown();server.server_close();thread.join()

    def test_exit1_resume_creates_new_intent_without_create(self):
        Handler.started=True; Handler.polls=0; Handler.posts=0; Handler.fail=False; Handler.block_completion=True; Handler.mutate_segments=False; Handler.recovery_prepared=True
        Handler.dub_id="955d0ec1fa2ba59703cd6d166046e6af"
        server=http.server.HTTPServer(("127.0.0.1",0),Handler)
        thread=threading.Thread(target=server.serve_forever,daemon=True);thread.start()
        try:
            with tempfile.TemporaryDirectory() as d:
                root=pathlib.Path(d)
                (root/"identity.json").write_text(json.dumps({"project":PID,"schema":"test_"+"f"*32,"version":1,"media":"d"*32+".mp4","source_sha256":"e"*64,"source_size":100,"duration_ms":1000,"segments_count":1}))
                (root/"cookie.txt").write_text("tarjama_session="+"a"*32);(root/"csrf.txt").write_text("f"*32)
                sha=hashlib.sha256(json.dumps([{"id":"x"}],sort_keys=True,separators=(",",":")).encode()).hexdigest()
                legacy=[{"event":"start_intent","deadline_unix":1794025546,"segments_sha256":sha},{"event":"stopped","original_id":ORIGINAL,"dubbing_id":Handler.dub_id},{"event":"dubbing_cancel_requested"},{"event":"original_cancel_unconfirmed"}]
                earlier=[{"event":"existing_job_intent","original_id":ORIGINAL,"dubbing_id":Handler.dub_id,"segments_sha256":sha},{"event":"stopped","original_id":ORIGINAL,"dubbing_id":Handler.dub_id},{"event":"dubbing_cancel_unconfirmed"},{"event":"original_cancel_unconfirmed"}]
                old=root/"scenario.jsonl";mid=root/"resume-existing-v2.jsonl";memory=root/"resume-memory-v1.jsonl";events=root/"resume-exit1-v1.jsonl"
                old.write_text("".join(json.dumps(e)+"\n" for e in legacy));mid.write_text("".join(json.dumps(e)+"\n" for e in earlier));old_bytes=old.read_bytes();mid_bytes=mid.read_bytes();memory.write_text("".join(json.dumps(e)+"\n" for e in earlier));memory_bytes=memory.read_bytes()
                args=[sys.executable,str(SCRIPT),"--api-base",f"http://127.0.0.1:{server.server_port}","--fixture-dir",d,"--events",str(events),"--deadline-seconds","30","--poll-seconds","1","--resume-existing-job","--resume-exit1-142"]
                result=subprocess.run(args+["--prepare-existing"],capture_output=True,text=True); self.assertEqual(result.returncode,0,result.stderr)
                intent=json.loads(events.read_text());self.assertEqual(intent["memory_journal_sha256"],hashlib.sha256(mid_bytes).hexdigest());self.assertEqual(intent["exit1_journal_sha256"],hashlib.sha256(memory_bytes).hexdigest())
                result=subprocess.run(args+["--prepare-existing"],capture_output=True,text=True); self.assertEqual(result.returncode,0,result.stderr)
                self.assertEqual(old.read_bytes(),old_bytes);self.assertEqual(mid.read_bytes(),mid_bytes);self.assertEqual(memory.read_bytes(),memory_bytes);self.assertEqual(Handler.posts,0)
                memory.write_bytes(memory_bytes+b" ")
                self.assertNotEqual(subprocess.run(args+["--prepare-existing"],capture_output=True).returncode,0)
        finally:
            Handler.dub_id=DUB;Handler.recovery_prepared=False;Handler.block_completion=False
            server.shutdown();server.server_close();thread.join()

    def test_existing_job_sigkill_reuses_intent_without_new_export(self):
        Handler.started = True; Handler.polls = 0; Handler.posts = 0; Handler.fail = False; Handler.block_completion = True; Handler.mutate_segments = False; Handler.recovery_prepared = True
        Handler.dub_id = "955d0ec1fa2ba59703cd6d166046e6af"
        server = http.server.HTTPServer(("127.0.0.1", 0), Handler)
        thread = threading.Thread(target=server.serve_forever, daemon=True); thread.start()
        try:
            with tempfile.TemporaryDirectory() as d:
                root=pathlib.Path(d)
                (root/"identity.json").write_text(json.dumps({"project":PID,"schema":"test_"+"f"*32,"version":1,"media":"d"*32+".mp4","source_sha256":"e"*64,"source_size":100,"duration_ms":1000,"segments_count":1}))
                (root/"cookie.txt").write_text("tarjama_session="+"a"*32); (root/"csrf.txt").write_text("f"*32)
                segment_sha=hashlib.sha256(json.dumps([{"id":"x"}],sort_keys=True,separators=(",",":")).encode()).hexdigest()
                legacy=[{"event":"start_intent","deadline_unix":1794025546,"segments_sha256":segment_sha},{"event":"stopped","original_id":ORIGINAL,"dubbing_id":Handler.dub_id},{"event":"dubbing_cancel_requested"},{"event":"original_cancel_unconfirmed"}]
                (root/"scenario.jsonl").write_text("".join(json.dumps(e)+"\n" for e in legacy))
                events=root/"resume-existing-v2.jsonl"
                args=[sys.executable,str(SCRIPT),"--api-base",f"http://127.0.0.1:{server.server_port}","--fixture-dir",d,"--events",str(events),"--deadline-seconds","30","--poll-seconds","1","--resume-existing-job"]
                subprocess.run(args+["--prepare-existing"],check=True,capture_output=True)
                intent=json.loads(events.read_text().splitlines()[0]); process=subprocess.Popen(args+["--execute"],stdout=subprocess.PIPE,stderr=subprocess.PIPE)
                try:
                    until=time.monotonic()+5
                    while time.monotonic()<until:
                        if '"resumed_existing_job"' in events.read_text(): break
                        if process.poll() is not None: self.fail("existing runner exited before kill")
                        time.sleep(.05)
                    else: self.fail("existing runner did not start")
                    process.kill(); process.communicate(timeout=3)
                finally:
                    if process.poll() is None: process.kill(); process.communicate()
                Handler.polls=0
                timer=threading.Timer(1.5,lambda:setattr(Handler,"block_completion",False)); timer.start()
                try: resumed=subprocess.run(args+["--execute"],capture_output=True,text=True,timeout=10)
                finally: timer.cancel()
                self.assertEqual(resumed.returncode,0,resumed.stderr)
                records=[json.loads(line) for line in events.read_text().splitlines()]
                self.assertEqual([r for r in records if r["event"]=="existing_job_intent"],[intent])
                self.assertEqual(Handler.posts,0)
        finally:
            Handler.dub_id=DUB; Handler.recovery_prepared=False; Handler.block_completion=False
            server.shutdown(); server.server_close(); thread.join()

    def test_existing_job_prepares_intent_without_create_and_resumes(self):
        Handler.started = True; Handler.polls = 0; Handler.posts = 0; Handler.fail = False; Handler.block_completion = True; Handler.mutate_segments = False; Handler.recovery_prepared = True
        Handler.dub_id = "955d0ec1fa2ba59703cd6d166046e6af"
        Handler.expected_cookie = "tarjama_session="+"d"*64
        server = http.server.HTTPServer(("127.0.0.1", 0), Handler)
        thread = threading.Thread(target=server.serve_forever, daemon=True); thread.start()
        try:
            with tempfile.TemporaryDirectory() as d:
                root = pathlib.Path(d)
                (root/"identity.json").write_text(json.dumps({"project": PID, "schema": "test_"+"f"*32, "version": 1, "media": "d"*32+".mp4", "source_sha256": "e"*64,"source_size":100,"duration_ms":1000,"segments_count":1}))
                (root/"cookie.txt").write_text("tarjama_session="+"a"*32); (root/"csrf.txt").write_text("f"*32)
                session = root/"new-session"; session.mkdir(); (session/"cookie.txt").write_text(Handler.expected_cookie); (session/"csrf.txt").write_text("e"*32)
                events = root/"resume-existing.jsonl"
                old = root/"scenario.jsonl"
                segment_sha = hashlib.sha256(json.dumps([{"id":"x"}],sort_keys=True,ensure_ascii=False,separators=(",",":")).encode()).hexdigest()
                legacy = [{"event":"start_intent","deadline_unix":1794025546,"segments_sha256":segment_sha},{"event":"stopped","original_id":ORIGINAL,"dubbing_id":Handler.dub_id},{"event":"dubbing_cancel_requested"},{"event":"original_cancel_unconfirmed"}]
                old.write_text("".join(json.dumps(item)+"\n" for item in legacy)); old_bytes=old.read_bytes()
                args = [sys.executable, str(SCRIPT), "--api-base", f"http://127.0.0.1:{server.server_port}", "--fixture-dir", d, "--session-dir", str(session), "--events", str(events), "--deadline-seconds", "30", "--poll-seconds", "1", "--resume-existing-job"]
                self.assertNotEqual(subprocess.run(args+["--execute"], capture_output=True).returncode, 0)
                self.assertFalse(events.exists())
                subprocess.run(args+["--prepare-existing"], check=True, capture_output=True)
                first = events.read_bytes()
                self.assertEqual(old.read_bytes(), old_bytes)
                intent = json.loads(first)
                self.assertEqual(intent["legacy_journal_sha256"], hashlib.sha256(old_bytes).hexdigest())
                self.assertEqual(intent["original_cancel"], "unconfirmed_isolated_copy")
                subprocess.run(args+["--prepare-existing"], check=True, capture_output=True)
                self.assertEqual(events.read_bytes(), first)
                Handler.dub_id = DUB
                self.assertNotEqual(subprocess.run(args+["--prepare-existing"], capture_output=True).returncode, 0)
                self.assertEqual(events.read_bytes(), first)
                Handler.dub_id = "955d0ec1fa2ba59703cd6d166046e6af"
                old.write_bytes(old_bytes+b" ")
                self.assertNotEqual(subprocess.run(args+["--prepare-existing"], capture_output=True).returncode, 0)
                old.write_bytes(old_bytes)
                Handler.polls = 0
                timer = threading.Timer(1.5, lambda: setattr(Handler, "block_completion", False)); timer.start()
                try: result = subprocess.run(args+["--execute"], capture_output=True, text=True, timeout=10)
                finally: timer.cancel()
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertEqual(Handler.posts, 0)
                records = [json.loads(line) for line in events.read_text().splitlines()]
                self.assertEqual(sum(e["event"] == "existing_job_intent" for e in records), 1)
                self.assertIn("both_available", [e["event"] for e in records])
        finally:
            Handler.dub_id = DUB; Handler.expected_cookie = None; Handler.recovery_prepared = False; Handler.block_completion = False
            server.shutdown(); server.server_close(); thread.join()

    def test_explicit_recovered_resume_never_enqueues(self):
        Handler.started = True; Handler.polls = 0; Handler.posts = 0; Handler.fail = False; Handler.block_completion = False; Handler.mutate_segments = False; Handler.recovery_prepared = False
        server = http.server.HTTPServer(("127.0.0.1", 0), Handler)
        thread = threading.Thread(target=server.serve_forever, daemon=True); thread.start()
        try:
            with tempfile.TemporaryDirectory() as d:
                root = pathlib.Path(d)
                (root/"identity.json").write_text(json.dumps({"project": PID, "schema": "test_"+"f"*32, "version": 1, "media": "d"*32+".mp4", "source_sha256": "e"*64,"source_size":100,"duration_ms":1000,"segments_count":1}))
                (root/"cookie.txt").write_text("tarjama_session=" + "a"*32); (root/"csrf.txt").write_text("f"*32)
                segment_sha = hashlib.sha256(json.dumps([{"id":"x"}],sort_keys=True,ensure_ascii=False,separators=(",",":")).encode()).hexdigest()
                events = root/"events.jsonl"
                history = [{"event":"start_intent","deadline_unix":int(time.time())-1,"segments_sha256":segment_sha}, {"event":"original_available_before_completion","original_id":ORIGINAL,"dubbing_id":DUB}, {"event":"original_available_during_dubbing","original_id":ORIGINAL,"dubbing_id":DUB}, {"event":"stopped","original_id":ORIGINAL,"dubbing_id":DUB}]
                events.write_text("".join(json.dumps(e)+"\n" for e in history))
                args = [sys.executable, str(SCRIPT), "--api-base", f"http://127.0.0.1:{server.server_port}", "--fixture-dir", d, "--events", str(events), "--deadline-seconds", "30", "--poll-seconds", "1", "--execute", "--resume", "--resume-recovered"]
                self.assertNotEqual(subprocess.run(args,capture_output=True,text=True,timeout=10).returncode, 0)
                self.assertEqual(Handler.posts, 0)
                Handler.recovery_prepared = True; Handler.polls = 0
                result = subprocess.run(args,capture_output=True,text=True,timeout=10)
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertEqual(Handler.posts, 0)
                records = [json.loads(line) for line in events.read_text().splitlines()]
                self.assertEqual(sum(e["event"] == "recovery_intent" for e in records), 1)
                self.assertIn("both_available", [e["event"] for e in records])
                first_deadline = next(e["deadline_unix"] for e in records if e["event"] == "recovery_intent")
                again = subprocess.run(args,capture_output=True,text=True,timeout=10)
                self.assertEqual(again.returncode, 0, again.stderr)
                records = [json.loads(line) for line in events.read_text().splitlines()]
                self.assertEqual([e["deadline_unix"] for e in records if e["event"] == "recovery_intent"], [first_deadline])
                self.assertEqual(Handler.posts, 0)
        finally:
            Handler.recovery_prepared = False
            server.shutdown(); server.server_close(); thread.join()

    def test_preflight_and_synthetic_lifecycle(self):
        Handler.started = False; Handler.polls = 0; Handler.posts = 0; Handler.fail = False; Handler.block_completion = False; Handler.mutate_segments = False
        server = http.server.HTTPServer(("127.0.0.1", 0), Handler)
        thread = threading.Thread(target=server.serve_forever, daemon=True); thread.start()
        try:
            with tempfile.TemporaryDirectory() as d:
                root = pathlib.Path(d)
                (root/"identity.json").write_text(json.dumps({"project": PID, "schema": "test_"+"f"*32, "version": 1, "media": "d"*32+".mp4", "source_sha256": "e"*64,"source_size":100,"duration_ms":1000,"segments_count":1}))
                (root/"cookie.txt").write_text("tarjama_session=" + "a"*32)
                (root/"csrf.txt").write_text("f"*32)
                args = [sys.executable, str(SCRIPT), "--api-base", f"http://127.0.0.1:{server.server_port}", "--fixture-dir", d, "--events", str(root/"events.jsonl"), "--deadline-seconds", "15", "--poll-seconds", "1"]
                subprocess.run(args, check=True, capture_output=True)
                self.assertEqual(Handler.posts, 0)
                result = subprocess.run(args+["--execute"], check=True, capture_output=True, text=True, timeout=15)
                self.assertIn("PASS_LONG_AVAILABILITY", result.stdout)
                events = [json.loads(line)["event"] for line in (root/"events.jsonl").read_text().splitlines()]
                self.assertEqual(events, ["start_intent", "queued", "original_available_before_completion", "original_available_during_dubbing", "both_available"])
                post_count = Handler.posts
                resumed = subprocess.run(args+["--execute", "--resume"], check=True, capture_output=True, text=True, timeout=15)
                self.assertIn("PASS_LONG_AVAILABILITY", resumed.stdout)
                self.assertEqual(Handler.posts, post_count)
                events = [json.loads(line)["event"] for line in (root/"events.jsonl").read_text().splitlines()]
                self.assertEqual(events[-2:], ["resumed", "both_available_revalidated"])
                Handler.started = False; Handler.polls = 0; Handler.posts = 0; Handler.fail = True
                failed = list(args); failed[failed.index(str(root/"events.jsonl"))] = str(root/"failure.jsonl")
                result = subprocess.run(failed+["--execute"], capture_output=True, text=True, timeout=15)
                self.assertNotEqual(result.returncode, 0)
                failed_events = [json.loads(line)["event"] for line in (root/"failure.jsonl").read_text().splitlines()]
                self.assertIn("dubbing_cancel_requested", failed_events)
                self.assertIn("original_cancel_requested", failed_events)
                Handler.started = False; Handler.polls = 0; Handler.posts = 0; Handler.fail = False; Handler.mutate_segments = True
                changed = list(args); changed[changed.index(str(root/"events.jsonl"))] = str(root/"changed.jsonl")
                result = subprocess.run(changed+["--execute"], capture_output=True, text=True, timeout=15)
                self.assertNotEqual(result.returncode, 0)
                self.assertIn("fixture became stale", result.stderr)
                changed_events = [json.loads(line)["event"] for line in (root/"changed.jsonl").read_text().splitlines()]
                self.assertIn("dubbing_cancel_requested", changed_events)
        finally:
            server.shutdown(); server.server_close(); thread.join()

    def test_sigkill_then_resume_without_new_job(self):
        Handler.started = False; Handler.polls = 0; Handler.posts = 0; Handler.fail = False; Handler.block_completion = True; Handler.mutate_segments = False
        server = http.server.HTTPServer(("127.0.0.1", 0), Handler)
        thread = threading.Thread(target=server.serve_forever, daemon=True); thread.start()
        try:
            with tempfile.TemporaryDirectory() as d:
                root = pathlib.Path(d)
                (root/"identity.json").write_text(json.dumps({"project": PID, "schema": "test_"+"f"*32, "version": 1, "media": "d"*32+".mp4", "source_sha256": "e"*64,"source_size":100,"duration_ms":1000,"segments_count":1}))
                (root/"cookie.txt").write_text("tarjama_session=" + "a"*32)
                (root/"csrf.txt").write_text("f"*32)
                path = root/"events.jsonl"
                args = [sys.executable, str(SCRIPT), "--api-base", f"http://127.0.0.1:{server.server_port}", "--fixture-dir", d, "--events", str(path), "--deadline-seconds", "30", "--poll-seconds", "1", "--execute"]
                process = subprocess.Popen(args, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
                try:
                    deadline = time.monotonic()+10
                    while time.monotonic() < deadline:
                        if path.exists() and '"original_available_during_dubbing"' in path.read_text(): break
                        if process.poll() is not None: self.fail("pilot ended before crash")
                        time.sleep(.05)
                    else: self.fail("availability not observed")
                    process.kill(); process.wait(timeout=3)
                finally:
                    if process.poll() is None: process.kill(); process.wait()
                    process.communicate()
                previous_posts = Handler.posts
                Handler.block_completion = False
                resumed = subprocess.run(args+["--resume"], check=True, capture_output=True, text=True, timeout=10)
                self.assertIn("PASS_LONG_AVAILABILITY", resumed.stdout)
                self.assertEqual(Handler.posts, previous_posts)
                events = [json.loads(line)["event"] for line in path.read_text().splitlines()]
                self.assertIn("resumed", events); self.assertIn("both_available", events)
        finally:
            server.shutdown(); server.server_close(); thread.join()

    def test_resume_does_not_extend_deadline(self):
        Handler.started = True; Handler.polls = 0; Handler.posts = 0; Handler.fail = False; Handler.block_completion = True; Handler.mutate_segments = False
        server = http.server.HTTPServer(("127.0.0.1", 0), Handler)
        thread = threading.Thread(target=server.serve_forever, daemon=True); thread.start()
        try:
            with tempfile.TemporaryDirectory() as d:
                root = pathlib.Path(d)
                (root/"identity.json").write_text(json.dumps({"project": PID, "schema": "test_"+"f"*32, "version": 1, "media": "d"*32+".mp4", "source_sha256": "e"*64,"source_size":100,"duration_ms":1000,"segments_count":1}))
                (root/"cookie.txt").write_text("tarjama_session=" + "a"*32); (root/"csrf.txt").write_text("f"*32)
                segment_sha=hashlib.sha256(json.dumps([{"id":"x"}],sort_keys=True,ensure_ascii=False,separators=(",",":")).encode()).hexdigest()
                events = root/"events.jsonl"; events.write_text(json.dumps({"event":"start_intent","deadline_unix":int(time.time())-1,"segments_sha256":segment_sha})+"\n")
                args = [sys.executable, str(SCRIPT), "--api-base", f"http://127.0.0.1:{server.server_port}", "--fixture-dir", d, "--events", str(events), "--deadline-seconds", "300", "--execute", "--resume"]
                result = subprocess.run(args, capture_output=True, text=True, timeout=10)
                self.assertNotEqual(result.returncode, 0)
                kinds = [json.loads(line)["event"] for line in events.read_text().splitlines()]
                self.assertIn("stopped", kinds); self.assertIn("dubbing_cancel_requested", kinds)
                self.assertNotIn("queued", kinds)
        finally:
            server.shutdown(); server.server_close(); thread.join()

    def test_completed_job_can_be_revalidated_after_deadline(self):
        Handler.started = True; Handler.polls = 10; Handler.posts = 0; Handler.fail = False; Handler.block_completion = False; Handler.mutate_segments = False
        server = http.server.HTTPServer(("127.0.0.1", 0), Handler)
        thread = threading.Thread(target=server.serve_forever, daemon=True); thread.start()
        try:
            with tempfile.TemporaryDirectory() as d:
                root = pathlib.Path(d)
                (root/"identity.json").write_text(json.dumps({"project": PID, "schema": "test_"+"f"*32, "version": 1, "media": "d"*32+".mp4", "source_sha256": "e"*64,"source_size":100,"duration_ms":1000,"segments_count":1}))
                (root/"cookie.txt").write_text("tarjama_session=" + "a"*32); (root/"csrf.txt").write_text("f"*32)
                segment_sha=hashlib.sha256(json.dumps([{"id":"x"}],sort_keys=True,ensure_ascii=False,separators=(",",":")).encode()).hexdigest()
                events = root/"events.jsonl"
                history = [{"event":"start_intent","deadline_unix":int(time.time())-1,"segments_sha256":segment_sha}, {"event":"original_available_before_completion","original_id":ORIGINAL,"dubbing_id":DUB}, {"event":"original_available_during_dubbing","original_id":ORIGINAL,"dubbing_id":DUB}, {"event":"both_available","original_id":ORIGINAL,"dubbing_id":DUB}]
                events.write_text("".join(json.dumps(event)+"\n" for event in history))
                args = [sys.executable, str(SCRIPT), "--api-base", f"http://127.0.0.1:{server.server_port}", "--fixture-dir", d, "--events", str(events), "--deadline-seconds", "300", "--execute", "--resume"]
                result = subprocess.run(args, check=True, capture_output=True, text=True, timeout=10)
                self.assertIn("PASS_LONG_AVAILABILITY", result.stdout)
                self.assertEqual(Handler.posts, 0)
        finally:
            server.shutdown(); server.server_close(); thread.join()

if __name__ == "__main__": unittest.main()
