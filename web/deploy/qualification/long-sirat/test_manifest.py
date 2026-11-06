import json
import unittest
import boot
import manifest

class LongManifestTests(unittest.TestCase):
    def test_receipt_requires_every_identity_and_committed_state(self):
        r = {"id": "a"*32, "owner": boot.OWNER, "project": boot.PROJECT, "media": boot.MEDIA, "generation": 1, "size": boot.SIZE, "sha256": boot.SHA, "state": "committed"}
        boot.validate_receipt(r)
        for key, bad in (("owner", "b"*32), ("project", "b"*32), ("media", "other.mp4"), ("generation", 2), ("size", 1), ("sha256", "f"*64), ("state", "ready"), ("id", "bad")):
            wrong = dict(r); wrong[key] = bad
            with self.assertRaises(ValueError): boot.validate_receipt(wrong)

    def test_private_inactive_mounts_and_images(self):
        config, policy, pod = manifest.render("tts-long-abcd1234")["items"]
        self.assertTrue(config["immutable"])
        self.assertEqual(policy["spec"]["ingress"], [])
        self.assertEqual(policy["spec"]["egress"][0]["ports"][0]["port"], 40007)
        self.assertFalse(pod["spec"]["automountServiceAccountToken"])
        self.assertNotIn("hostNetwork", pod["spec"])
        self.assertEqual(len(pod["spec"]["containers"]), 9)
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
        json.dumps([config, policy, pod])

    def test_rejects_nonqualification_namespace(self):
        with self.assertRaises(ValueError): manifest.render("atelier")

if __name__ == "__main__": unittest.main()
