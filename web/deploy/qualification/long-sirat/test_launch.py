import fcntl
import contextlib
import io
import json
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
import launch

class LaunchTests(unittest.TestCase):
    def test_memory_resume_refuses_before_opening_gate_when_receipt_missing(self):
        with tempfile.TemporaryDirectory() as d:
            root=pathlib.Path(d);journal=root/"journal";journal.mkdir();coord=root/"coord";coord.mkdir();(coord/"ready").touch()
            with patch.object(launch.boot,"verify_resume_pins"), patch.object(launch.boot,"verify_source"), patch.object(launch.boot,"verify_resources"), patch.object(launch.boot,"verify_interrupted_remote"), patch.object(launch.boot,"verify_memory_interrupted_remote",side_effect=ValueError("missing receipt")), patch.object(launch,"run_checked") as run:
                with self.assertRaisesRegex(ValueError,"missing receipt"):
                    launch.main(["--confirmed-window","--resume-memory-78"],journal,coord)
            self.assertFalse((coord/"workers-enabled").exists())
            self.assertFalse(any("--execute" in call.args[0] for call in run.call_args_list))

    def test_existing_job_intent_precedes_worker_gate_and_creates_no_legacy_marker(self):
        with tempfile.TemporaryDirectory() as d:
            root=pathlib.Path(d); journal=root/"journal"; journal.mkdir(); coord=root/"coord"; coord.mkdir(); (coord/"ready").touch()
            calls=[]
            def fake_run(cmd, lock, monitor_path=None):
                calls.append(cmd)
                if "--prepare-existing" in cmd:
                    self.assertFalse((coord/"workers-enabled").exists())
                    (journal/"resume-existing-v2.jsonl").write_text(json.dumps({"event":"existing_job_intent"})+"\n")
                if "--execute" in cmd:
                    self.assertTrue((coord/"workers-enabled").is_file())
                    with (journal/"resume-existing-v2.jsonl").open("a") as f: f.write(json.dumps({"event":"both_available","original_id":"a"*32,"dubbing_id":"b"*32})+"\n")
            with patch.object(launch.boot,"verify_resume_pins"), patch.object(launch.boot,"verify_source"), patch.object(launch.boot,"verify_resources"), patch.object(launch.boot,"verify_interrupted_remote"), patch.object(launch.resume_checkpoint_check,"verify"), patch.object(launch,"run_checked",side_effect=fake_run):
                launch.main(["--confirmed-window", "--resume-existing-job"], journal, coord)
            self.assertFalse((journal/"long-launch.once").exists())
            self.assertTrue(any("--prepare-existing" in cmd for cmd in calls))
            self.assertTrue(all("--resume-existing-job" in cmd for cmd in calls if "/code/run_scenario.py" in cmd))

    def test_existing_job_never_opens_gate_if_checkpoint_audit_fails(self):
        with tempfile.TemporaryDirectory() as d:
            root=pathlib.Path(d); journal=root/"journal"; journal.mkdir(); coord=root/"coord"; coord.mkdir(); (coord/"ready").touch()
            calls=[]
            with patch.object(launch.boot,"verify_resume_pins"), patch.object(launch.boot,"verify_source"), patch.object(launch.boot,"verify_resources"), patch.object(launch.boot,"verify_interrupted_remote"), patch.object(launch.resume_checkpoint_check,"verify",side_effect=ValueError("tampered")), patch.object(launch,"run_checked",side_effect=lambda cmd, lock, monitor_path=None: calls.append(cmd)):
                with self.assertRaisesRegex(ValueError,"tampered"):
                    launch.main(["--confirmed-window", "--resume-existing-job"], journal, coord)
            self.assertFalse((coord/"workers-enabled").exists())
            self.assertFalse(any("--execute" in cmd for cmd in calls))

    def test_qualification_deadline_is_bounded(self):
        self.assertEqual(launch.qualification_deadline("172800"), "172800")
        for value in ("0", "172801", "-1", "garbage", "1.5"):
            with self.assertRaises(SystemExit): launch.qualification_deadline(value)

    def test_lock_is_held_by_child_after_parent_closes_descriptor(self):
        with tempfile.TemporaryDirectory() as d:
            path = pathlib.Path(d)/"lock"
            fd = os.open(path, os.O_RDWR|os.O_CREAT, 0o600)
            fcntl.flock(fd, fcntl.LOCK_EX|fcntl.LOCK_NB)
            child = subprocess.Popen([sys.executable, "-c", "import time; time.sleep(60)"], pass_fds=(fd,))
            os.close(fd)
            second = os.open(path, os.O_RDWR)
            try:
                with self.assertRaises(BlockingIOError): fcntl.flock(second, fcntl.LOCK_EX|fcntl.LOCK_NB)
                child.kill(); child.wait(timeout=3)
                fcntl.flock(second, fcntl.LOCK_EX|fcntl.LOCK_NB)
            finally:
                if child.poll() is None: child.kill(); child.wait()
                os.close(second)

    def test_lock_resume_and_reuse_of_completed_report(self):
        with tempfile.TemporaryDirectory() as d:
            root = pathlib.Path(d); journal = root/"journal"; journal.mkdir(); coord = root/"coord"; coord.mkdir(); (coord/"ready").touch()
            calls = []
            original, dubbed = "a"*32, "b"*32
            def fake_run(cmd, lock, monitor_path=None):
                self.assertGreaterEqual(lock, 0)
                calls.append(cmd)
                if "/code/run_scenario.py" in cmd and "--execute" in cmd:
                    (journal/"scenario.jsonl").write_text(json.dumps({"event":"both_available","original_id":original,"dubbing_id":dubbed})+"\n")
                if "/code/stream_check.py" in cmd:
                    (journal/"streams-after.json").write_text(json.dumps({"phase":"after","project_id":launch.PROJECT,"original_export_id":original,"dubbed_export_id":dubbed,"original":{"sha256":"c"*64,"bytes":1},"dubbed":{"sha256":"d"*64,"bytes":1}}))
            with patch.object(launch.boot, "verify_live_pin"), patch.object(launch.boot, "verify_source"), patch.object(launch.boot, "verify_resources"), patch.object(launch, "run_checked", side_effect=fake_run):
                lock = os.open(journal/"long-active.lock", os.O_RDWR|os.O_CREAT, 0o600)
                fcntl.flock(lock, fcntl.LOCK_EX|fcntl.LOCK_NB)
                try:
                    with self.assertRaises(SystemExit): launch.main(["--confirmed-window"], journal, coord)
                    self.assertEqual(calls, [])
                    self.assertFalse((coord/"workers-enabled").exists())
                finally: os.close(lock)
                launch.main(["--confirmed-window"], journal, coord)
                self.assertTrue((coord/"workers-enabled").is_file())
                self.assertEqual(sum("/code/stream_check.py" in c for c in calls), 1)
                calls.clear()
                output = io.StringIO()
                with contextlib.redirect_stdout(output):
                    launch.main(["--confirmed-window", "--resume"], journal, coord)
                self.assertIn("media bytes not rechecked", output.getvalue())
                self.assertNotIn("PASS_PRIVATE_LONG_STREAMS", output.getvalue())
                self.assertTrue(all("--resume" in c for c in calls))
                self.assertFalse(any("/code/stream_check.py" in c for c in calls))
                calls.clear()
                launch.main(["--confirmed-window", "--resume", "--resume-recovered"], journal, coord)
                self.assertTrue(all("--resume-recovered" in c for c in calls))

    def test_sigterm_is_forwarded_to_pilot(self):
        with tempfile.TemporaryDirectory() as d:
            root = pathlib.Path(d); ready = root/"ready"; stopped = root/"stopped"
            code = "import pathlib,signal,time,sys; signal.signal(signal.SIGTERM,lambda a,b:(pathlib.Path(sys.argv[2]).touch(),sys.exit(7))); pathlib.Path(sys.argv[1]).touch(); time.sleep(60)"
            fd = os.open(root/"lock", os.O_RDWR|os.O_CREAT, 0o600)
            def interrupt_when_ready():
                limit = time.monotonic()+5
                while time.monotonic()<limit and not ready.exists(): time.sleep(.01)
                if ready.exists(): os.kill(os.getpid(), signal.SIGTERM)
            timer = threading.Thread(target=interrupt_when_ready, daemon=True); timer.start()
            try:
                with self.assertRaises(subprocess.CalledProcessError): launch.run_checked([sys.executable,"-c",code,str(ready),str(stopped)], fd)
                self.assertTrue(stopped.exists())
            finally:
                os.close(fd); timer.join(timeout=1)

    def test_reserve_drop_stops_child_and_requests_cancellation(self):
        with tempfile.TemporaryDirectory() as d:
            root = pathlib.Path(d); stopped = root/"stopped"
            code = "import pathlib,signal,time,sys; signal.signal(signal.SIGTERM,lambda a,b:(pathlib.Path(sys.argv[1]).touch(),sys.exit(7))); time.sleep(60)"
            fd = os.open(root/"lock", os.O_RDWR|os.O_CREAT, 0o600)
            try:
                with patch.object(launch.boot, "verify_reserve", side_effect=[None, SystemExit("low disk")]):
                    with self.assertRaises(SystemExit):
                        launch.run_checked([sys.executable, "-c", code, str(stopped)], fd, "/delivery")
                self.assertTrue(stopped.exists())
            finally:
                os.close(fd)

if __name__ == "__main__": unittest.main()
