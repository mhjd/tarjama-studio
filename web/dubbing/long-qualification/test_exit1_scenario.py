import json
import pathlib
import tempfile
import unittest
import run_scenario

class Exit1JournalTests(unittest.TestCase):
    def test_prior_attempt_is_bound_and_unchanged(self):
        with tempfile.TemporaryDirectory() as tmp:
            path = pathlib.Path(tmp) / 'resume-memory-v1.jsonl'
            original, dubbing, segments = 'a'*32, 'b'*32, 'c'*64
            events = [
                {'event':'existing_job_intent','original_id':original,'dubbing_id':dubbing,'segments_sha256':segments},
                {'event':'stopped','original_id':original,'dubbing_id':dubbing,'error':'ValueError'},
                {'event':'dubbing_cancel_unconfirmed'}, {'event':'original_cancel_requested'},
            ]
            def save(): path.write_text(''.join(json.dumps(e)+'\n' for e in events))
            save(); raw = path.read_bytes()
            result = run_scenario.audit_prior_exit1_interruption(path,original,dubbing,segments)
            self.assertEqual(len(result['exit1_journal_sha256']),64)
            self.assertEqual(path.read_bytes(),raw)
            for change in ('id','duplicate','missing_cancel'):
                before = [dict(e) for e in events]
                if change == 'id': events[0]['dubbing_id'] = 'f'*32
                elif change == 'duplicate': events.append(dict(events[1]))
                else: events.pop()
                save()
                with self.subTest(change=change), self.assertRaises(ValueError): run_scenario.audit_prior_exit1_interruption(path,original,dubbing,segments)
                events = before

if __name__ == '__main__': unittest.main()
