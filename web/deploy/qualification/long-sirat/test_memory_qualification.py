import importlib.util
import json
import pathlib
import tempfile
import unittest

import boot

HERE = pathlib.Path(__file__).resolve().parent
spec = importlib.util.spec_from_file_location("memory_scenario", HERE.parents[2] / "dubbing" / "long-qualification" / "run_scenario.py")
import sys
sys.path.insert(0, str(HERE.parents[2] / "dubbing" / "long-qualification"))
scenario = importlib.util.module_from_spec(spec)
spec.loader.exec_module(scenario)

class MemoryQualificationTests(unittest.TestCase):
    def test_broker_receipt_requires_exact_identity_cause_and_no_output(self):
        remote = "a" * 32
        receipt = {"id":remote,"state":"acknowledged","final_state":"cancelled","error":"memory_below_threshold","outputs":{}}
        boot.validate_memory_interrupted_receipt(receipt,remote)
        for key,value in (("id","b"*32),("state","cancelled"),("final_state",None),("error","client_request"),("outputs",{"audio.wav":{}})):
            bad=dict(receipt);bad[key]=value
            with self.subTest(key=key), self.assertRaises(ValueError): boot.validate_memory_interrupted_receipt(bad,remote)

    def test_old_memory_journal_is_audited_without_being_changed(self):
        original,dubbing,segments="a"*32,"b"*32,"c"*64
        events=[{"event":"existing_job_intent","original_id":original,"dubbing_id":dubbing,"segments_sha256":segments},{"event":"stopped","original_id":original,"dubbing_id":dubbing},{"event":"dubbing_cancel_unconfirmed"},{"event":"original_cancel_unconfirmed"}]
        with tempfile.TemporaryDirectory() as directory:
            path=pathlib.Path(directory)/"old.jsonl";raw="".join(json.dumps(e)+"\n" for e in events).encode();path.write_bytes(raw)
            result=scenario.audit_prior_memory_interruption(path,original,dubbing,segments)
            self.assertEqual(result["memory_cancellation"],"requires_independent_reconciliation")
            self.assertEqual(path.read_bytes(),raw)
            with self.assertRaises(ValueError): scenario.audit_prior_memory_interruption(path,"d"*32,dubbing,segments)
            path.write_text("".join(json.dumps(e)+"\n" for e in events[:-1]))
            with self.assertRaises(ValueError): scenario.audit_prior_memory_interruption(path,original,dubbing,segments)

if __name__ == "__main__": unittest.main()
