import json
import hashlib
import os
import pathlib
import subprocess
import tempfile
import time
import unittest
from unittest.mock import patch
import boot
import manifest

class LongManifestTests(unittest.TestCase):
    def test_resume_pin_pair_requires_retired_source_and_distinct_committed_job(self):
        source = {"id":"a"*32,"owner":boot.OWNER,"project":boot.PROJECT,"media":boot.MEDIA,"generation":1,"size":boot.SIZE,"sha256":boot.SHA,"stage":"retired"}
        job = dict(source,id="b"*32,stage="committed")
        boot.validate_pin_pair(source, job)
        for changed in (dict(job,id=source["id"]),dict(job,stage="retired"),dict(job,owner="c"*32),dict(job,sha256="f"*64),dict(job,size=1),dict(job,generation=2)):
            with self.assertRaises(ValueError): boot.validate_pin_pair(source, changed)
        with self.assertRaises(ValueError): boot.validate_pin_pair(dict(source,stage="committed"),job)

    def test_resume_pin_pair_is_checked_live_independently(self):
        source = {"id":"a"*32,"owner":boot.OWNER,"project":boot.PROJECT,"media":boot.MEDIA,"generation":1,"size":boot.SIZE,"sha256":boot.SHA,"stage":"retired"}
        job = dict(source,id="b"*32,stage="committed")
        with patch.object(boot.pathlib.Path, "read_text", side_effect=[json.dumps(source),json.dumps(job)]), patch.object(boot,"verify_live_pin") as check:
            boot.verify_resume_pins()
        self.assertEqual(check.call_args_list, [unittest.mock.call("/pin-receipt/receipt.json","retired"),unittest.mock.call("/job-pin-receipt/receipt.json","committed")])

    def test_interrupted_operation_requires_exact_acknowledged_receipt(self):
        receipt = {"id":"91eef9208ec9d3bcff1bd011f49694c1", "state":"acknowledged"}
        boot.validate_interrupted_receipt(receipt)
        for wrong in ({"id":"a"*32,"state":"acknowledged"}, {"id":receipt["id"],"state":"running"}, {"id":receipt["id"],"state":"cancelled"}):
            with self.assertRaises(ValueError): boot.validate_interrupted_receipt(wrong)

    def test_existing_job_manifest_never_seeds_or_migrates(self):
        config, policy, pod = manifest.render("tts-long-abcd1234", resume_existing=True)["items"]
        containers = {c["name"]: c for c in pod["spec"]["containers"]}
        self.assertEqual(containers["seed"]["command"], ["/bin/sh", "/code/resume_seed.sh"])
        self.assertNotIn("tarjama migrate", " ".join(containers["migrate"]["command"]))
        self.assertTrue(any(m["mountPath"] == "/pin-receipt" and m["readOnly"] for m in containers["seed"]["volumeMounts"]))
        for name in ("postgres", "seed", "runner"):
            self.assertTrue(any(m["mountPath"] == "/resume-session" and m["readOnly"] for m in containers[name]["volumeMounts"]))
        for path in ("/fixture", "/pin-receipt", "/job-pin-receipt"):
            self.assertTrue(any(m["mountPath"] == path and m["readOnly"] for m in containers["postgres"]["volumeMounts"]))
        self.assertIn("resume_checkpoint_check.py", config["data"])

    def test_receipt_requires_every_identity_and_committed_stage(self):
        r = {"id": "a"*32, "owner": boot.OWNER, "project": boot.PROJECT, "media": boot.MEDIA, "generation": 1, "size": boot.SIZE, "sha256": boot.SHA, "stage": "committed"}
        boot.validate_receipt(r)
        for key, bad in (("owner", "b"*32), ("project", "b"*32), ("media", "other.mp4"), ("generation", 2), ("size", 1), ("sha256", "f"*64), ("stage", "ready"), ("id", "bad")):
            wrong = dict(r); wrong[key] = bad
            with self.assertRaises(ValueError): boot.validate_receipt(wrong)
        old = dict(r); del old["stage"]; old["state"] = "committed"
        with self.assertRaises(ValueError): boot.validate_receipt(old)

    def test_private_inactive_mounts_and_images(self):
        config, policy, pod = manifest.render("tts-long-abcd1234")["items"]
        self.assertTrue(config["immutable"])
        self.assertEqual(policy["spec"]["ingress"], [])
        self.assertEqual(policy["spec"]["egress"][0]["ports"][0]["port"], 40007)
        self.assertFalse(pod["spec"]["automountServiceAccountToken"])
        self.assertNotIn("hostNetwork", pod["spec"])
        self.assertEqual(len(pod["spec"]["containers"]), 9)
        containers = {c["name"]: c for c in pod["spec"]["containers"]}
        dub_env = {item["name"]: item.get("value") for item in containers["dubbing-worker"]["env"]}
        self.assertEqual(dub_env["TARJAMA_DUBBING_QWEN_PROFILE"], "tarjama-tts-qwen-4cpu-v1")
        self.assertEqual(dub_env["TARJAMA_DUBBING_CANCEL_BY_KEY"], "1")
        self.assertEqual(containers["web"]["image"], "docker.io/library/tarjama-web@sha256:a5b08f000e3f6f18a583a82ef4a23dca43f3e7d9351462c19d85f360eaeee3b8")
        for name in ("worker", "dubbing-worker"):
            self.assertEqual(containers[name]["image"], "docker.io/library/tarjama-worker@sha256:ff8be1cd728b47cd2d3467983450e443acf50674196b3938adff35669b0a8407")
        for name in ("web", "worker", "dubbing-worker", "migrate"):
            self.assertIn("d881931921473ba3a005a127ac5b05509940413afc29ff00f76aa525fbbabdf5", " ".join(containers[name]["command"]))
        self.assertIn("ee58819e2b2eff175d43fdae07d63704e9e38e71df1e864a84e9e21b6b50a1dc", " ".join(containers["media"]["command"]))
        for c in pod["spec"]["containers"]:
            self.assertTrue(c["securityContext"]["readOnlyRootFilesystem"])
            self.assertEqual(c["imagePullPolicy"], "Never")
            self.assertIn("@sha256:", c["image"])
            for m in c["volumeMounts"]:
                if m["name"] in ("source", "delivery", "fixture", "mtls", "pin"):
                    self.assertTrue(m["readOnly"])
        for name in ("web", "worker", "dubbing-worker", "runner"):
            container = next(c for c in pod["spec"]["containers"] if c["name"] == name)
            self.assertTrue(any(m.get("subPath") == manifest.MEDIA and m["readOnly"] for m in container["volumeMounts"]))
        self.assertIn("PASS_LONG_PREPARED_NO_JOB", config["data"]["boot.py"])
        self.assertIn("--confirmed-window", config["data"]["launch.py"])
        self.assertNotIn("launch.py", next(c for c in pod["spec"]["containers"] if c["name"] == "runner")["command"])
        for name in ("worker", "dubbing-worker"):
            container = next(c for c in pod["spec"]["containers"] if c["name"] == name)
            self.assertIn("/coord/workers-enabled", " ".join(container["command"]))
        json.dumps([config, policy, pod])

    def test_rejects_nonqualification_namespace(self):
        with self.assertRaises(ValueError): manifest.render("atelier")

    def test_readonly_mount_same_inode_and_sha_are_required(self):
        with tempfile.TemporaryDirectory() as d:
            root = pathlib.Path(d); source = root/"source"; target = root/"target"; mounts = root/"mountinfo"
            source.write_bytes(b"synthetic source"); os.link(source, target)
            mounts.write_text("1 0 0:1 / " + str(target) + " ro - ext4 /dev/sda ro\n")
            with patch.object(boot, "SIZE", source.stat().st_size), patch.object(boot, "SHA", hashlib.sha256(source.read_bytes()).hexdigest()):
                boot.verify_source(source, target, mounts)
                mounts.write_text("1 0 0:1 / " + str(target) + " rw - ext4 /dev/sda rw\n")
                with self.assertRaises(SystemExit): boot.verify_source(source, target, mounts)
                mounts.write_text("1 0 0:1 / " + str(target) + " ro - ext4 /dev/sda ro\n")
                target.unlink(); target.write_bytes(source.read_bytes())
                with self.assertRaises(SystemExit): boot.verify_source(source, target, mounts)

    def test_retained_jobs_do_not_start_before_window_gate(self):
        pod = manifest.render("tts-long-abcd1234")["items"][2]
        with tempfile.TemporaryDirectory() as d:
            root = pathlib.Path(d); gate = root/"workers-enabled"; started = root/"started"
            worker = next(c for c in pod["spec"]["containers"] if c["name"] == "worker")
            wait = worker["command"][2].split("echo '", 1)[0].replace("/coord/workers-enabled", str(gate))
            process = subprocess.Popen(["/bin/sh", "-c", wait + "printf started > " + str(started)])
            try:
                time.sleep(.2); self.assertFalse(started.exists()); self.assertIsNone(process.poll())
                gate.touch(); self.assertEqual(process.wait(timeout=3), 0); self.assertTrue(started.is_file())
            finally:
                if process.poll() is None: process.kill(); process.wait()

    def test_reserve_threshold_requires_margin_above_ten_gib(self):
        from types import SimpleNamespace
        with patch.object(boot.os, "statvfs", return_value=SimpleNamespace(f_bavail=11, f_frsize=1024**3)):
            with self.assertRaises(SystemExit): boot.verify_reserve("/synthetic")
        with patch.object(boot.os, "statvfs", return_value=SimpleNamespace(f_bavail=12, f_frsize=1024**3)):
            boot.verify_reserve("/synthetic")

if __name__ == "__main__": unittest.main()
