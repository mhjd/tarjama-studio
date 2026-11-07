import hashlib
import json
import os
import pathlib
import tempfile
import unittest
import resume_checkpoint_check as checker

class ResumeCheckpointTests(unittest.TestCase):
    def test_valid_70_and_refusal_of_tamper_and_symlink(self):
        with tempfile.TemporaryDirectory() as directory:
            root = pathlib.Path(directory)
            job = {"id":"955d0ec1fa2ba59703cd6d166046e6af", "owner":"a"*32, "project":"b"*32, "voice":"4482", "quality":"low", "recipe":"direct-v1", "version":1, "generation":1, "paragraph_count":36}
            recovery = {"ordinal":34, "phase":"synthesize", "token":"c"*32, "original_pin":"d"*32}
            pin = "e"*32
            units = []
            paths = []
            for ordinal in range(35):
                for phase in ("synthesize", "align"):
                    domain = "tarjama-dubbing-v1" + ("/recovery/"+recovery["token"] if ordinal == 34 and phase == "synthesize" else "")
                    identity = {"Domain":domain, "Job":job["id"], "Owner":job["owner"], "Project":job["project"], "Voice":job["voice"], "Quality":job["quality"], "Recipe":job["recipe"], "Phase":phase, "Version":1, "Generation":1, "Ordinal":ordinal}
                    name = "dub-"+hashlib.sha256(json.dumps(identity,separators=(",", ":")).encode()).hexdigest()
                    target = root/name; target.mkdir()
                    path = target/("audio.wav" if phase == "synthesize" else "alignment.json"); path.write_bytes(b"synthetic")
                    paths.append(path)
                    units.append({"ordinal":ordinal,"phase":phase,"checkpoint":{"acknowledged":True,"source_pin_id":pin if ordinal == 34 else recovery["original_pin"],"artifact_sha256":hashlib.sha256(b"synthetic").hexdigest()}})
            snapshot = root/"snapshot.json"; snapshot.write_text(json.dumps({"job":job,"recovery":recovery,"pin":pin,"units":units}))
            checker.verify(snapshot, root)
            identity = {"Domain":"tarjama-dubbing-v1", "Job":job["id"], "Owner":job["owner"], "Project":job["project"], "Voice":job["voice"], "Quality":job["quality"], "Recipe":job["recipe"], "Phase":"synthesize", "Version":1, "Generation":1, "Ordinal":35}
            next_dir = root/("dub-"+hashlib.sha256(json.dumps(identity,separators=(",", ":")).encode()).hexdigest()); next_dir.mkdir(); (next_dir/"audio.wav").write_bytes(b"synthetic")
            units.append({"ordinal":35,"phase":"synthesize","checkpoint":{"acknowledged":True,"source_pin_id":pin,"artifact_sha256":hashlib.sha256(b"synthetic").hexdigest()}})
            snapshot.write_text(json.dumps({"job":job,"recovery":recovery,"pin":pin,"units":units})); checker.verify(snapshot, root)
            old_pin = "f"*32
            retry = {"ordinal":35,"phase":"synthesize","token":"1"*32}
            retried = dict(identity, Domain="tarjama-dubbing-v1/recovery/"+retry["token"])
            retried_dir = root/("dub-"+hashlib.sha256(json.dumps(retried,separators=(",", ":")).encode()).hexdigest()); retried_dir.mkdir(); (retried_dir/"audio.wav").write_bytes(b"synthetic")
            units[-1]["checkpoint"]["source_pin_id"] = old_pin
            extended = {"job":job,"recovery":recovery,"pin":pin,"historical_pins":[pin,recovery["original_pin"],old_pin],"memory_retries":[retry],"units":units}
            snapshot.write_text(json.dumps(extended)); checker.verify(snapshot, root)
            extended["historical_pins"].remove(old_pin); snapshot.write_text(json.dumps(extended))
            with self.assertRaises(ValueError): checker.verify(snapshot, root)
            extended["historical_pins"].append(old_pin); extended["memory_retries"].append(retry); snapshot.write_text(json.dumps(extended))
            with self.assertRaises(ValueError): checker.verify(snapshot, root)
            units[-1]["checkpoint"]["source_pin_id"] = pin
            units[-1]["ordinal"] = 36; snapshot.write_text(json.dumps({"job":job,"recovery":recovery,"pin":pin,"units":units}))
            with self.assertRaises(ValueError): checker.verify(snapshot, root)
            units[-1]["ordinal"] = 35; snapshot.write_text(json.dumps({"job":job,"recovery":recovery,"pin":pin,"units":units}))
            paths[-1].write_bytes(b"tampered")
            with self.assertRaises(ValueError): checker.verify(snapshot, root)
            paths[-1].unlink(); paths[-1].symlink_to(paths[0])
            with self.assertRaises(OSError): checker.verify(snapshot, root)

if __name__ == "__main__": unittest.main()
