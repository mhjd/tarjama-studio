import http.server
import json
import os
import signal
import subprocess
import threading
import unittest
import urllib.error
import urllib.request
from unittest.mock import patch

import controller
import manifest

class ControllerTests(unittest.TestCase):
    def test_real_process_kill_before_restart(self):
        controller.worker = None
        controller.wrapper_pid = None
        controller.events.clear()
        real_popen = subprocess.Popen
        wrapper1 = real_popen(["sleep", "60"])
        wrapper2 = real_popen(["sleep", "60"])
        events = []
        server = http.server.HTTPServer(("127.0.0.1", 0), controller.Handler)
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        url = "http://127.0.0.1:%d" % server.server_port
        def start(pid):
            req = urllib.request.Request(url + "/start", data=json.dumps({"wrapper_pid": pid}).encode(), method="POST")
            with urllib.request.urlopen(req, timeout=2) as res: return json.load(res)["pid"]
        def spawn(*args, **kwargs):
            return real_popen(["sleep", "60"], stdout=kwargs["stdout"], stderr=kwargs["stderr"])
        try:
            with patch.object(controller, "persist", side_effect=lambda e: events.append(e)), patch.object(controller, "open", side_effect=lambda *a, **k: open(os.devnull, "ab"), create=True), patch.object(controller.subprocess, "Popen", side_effect=spawn):
                first = start(wrapper1.pid)
                with self.assertRaises(urllib.error.HTTPError) as conflict: start(wrapper2.pid)
                self.assertEqual(conflict.exception.code, 409)
                wrapper1.kill()
                wrapper1.wait()
                second = start(wrapper2.pid)
                self.assertNotEqual(first, second)
                self.assertEqual(events[1]["returncode"], -signal.SIGKILL)
                self.assertEqual(events[1]["pid"], first)
                controller.stop_worker("test_cleanup")
                self.assertEqual(events[3]["returncode"], -signal.SIGKILL)
        finally:
            if controller.worker is not None:
                controller.worker.kill(); controller.worker.wait(); controller.worker = None
            for w in (wrapper1, wrapper2):
                if w.poll() is None: w.kill(); w.wait()
            server.shutdown(); server.server_close(); thread.join()

    def test_manifest_preserves_private_network_and_real_image(self):
        objects = manifest.render("tts-derived-abcd1234", "test_" + "a" * 32, "postgres@sha256:" + "b" * 64)["items"]
        config, policy, pod = objects
        compile(config["data"]["runner.py"], "runner.py", "exec")
        self.assertIn("PASS_PRIVATE_ACTUAL_WORKER_IMAGE_SIGKILL", config["data"]["runner.py"])
        self.assertEqual(policy["spec"]["egress"][0]["ports"][0]["port"], 40007)
        self.assertTrue(pod["spec"]["shareProcessNamespace"])
        worker = next(c for c in pod["spec"]["containers"] if c["name"] == "worker-image")
        self.assertEqual(worker["image"], manifest.WORKER)
        self.assertTrue(worker["securityContext"]["readOnlyRootFilesystem"])
        self.assertTrue(any(m["mountPath"] == "/delivery" and m["readOnly"] for m in worker["volumeMounts"]))

if __name__ == "__main__": unittest.main()
