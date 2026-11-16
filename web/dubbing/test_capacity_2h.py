import copy
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch
import capacity_2h as c

ASS='[Script Info]\n[V4+ Styles]\n[Events]\nDialogue: 0,0:00:00.50,0:00:01.00,D,,0,0,0,,Bonjour (ra).\nDialogue: 0,0:00:04.00,0:00:05.00,D,,0,0,0,,Suite.\n'

class CapacityTests(unittest.TestCase):
    def setUp(self):
        self.m={'width':1920,'height':1080,'source_ms':6000,'output_ms':6000,'fps':'24168000/1008263','windows':[[500,1000],[4000,5000]],'pieces':[{'source_start_ms':0,'source_end_ms':3000,'output_start_ms':0,'output_end_ms':3000},{'source_start_ms':3000,'source_end_ms':6000,'output_start_ms':3000,'output_end_ms':6000}]}
        self.a={'version':1,'timeline_compatible':True,'repeat_offset_ms':6000,'safe_cuts':[{'source_ms':3000,'output_ms':3000,'complete_take':True,'alignment_sha256':'a'*64}]}
    def prepare(self,m=None,proof=None,ass=ASS):
        with patch.object(c,'SOURCE_MS',10000):return c.prepare(m or self.m,ass,proof or self.a)
    def test_continuity_complete_prefix_silence_and_exact_fps(self):
        m,ass,graph,d=self.prepare()
        self.assertEqual(m['source_ms'],10000);self.assertEqual(m['output_ms'],10000)
        self.assertEqual(d['tail_silence_ms'],1000);self.assertEqual(d['output_samples'],480000)
        self.assertEqual(m['fps'],'24168000/1008263')
        self.assertIn('end_sample=144000',graph)
        self.assertIn('0:00:06.50,0:00:07.00',ass)
        self.assertEqual(ass.count('Bonjour (ra).'),2)
        self.assertEqual(ass.count('Suite.'),1) # Never duplicates a half sentence/take.
    def test_uncertified_or_mismatched_cut_refused(self):
        for key,value in [('complete_take',False),('source_ms',2999),('alignment_sha256','bad')]:
            a=copy.deepcopy(self.a);a['safe_cuts'][0][key]=value
            with self.subTest(key=key),self.assertRaises(ValueError):self.prepare(proof=a)
    def test_caption_crossing_cut_refused(self):
        with self.assertRaises(ValueError):self.prepare(ass=ASS.replace('0:00:01.00','0:00:03.50'))
    def test_missing_compatible_timeline_and_geometry(self):
        a=copy.deepcopy(self.a);a['timeline_compatible']=False
        with self.assertRaises(ValueError):self.prepare(proof=a)
        a=copy.deepcopy(self.a);a['repeat_offset_ms']=6101
        with self.assertRaises(ValueError):self.prepare(proof=a)
        m=copy.deepcopy(self.m);m['width']=1280
        with self.assertRaises(ValueError):self.prepare(m=m)
    def test_missing_safe_prefix_and_plan_gap(self):
        a=copy.deepcopy(self.a);a['safe_cuts']=[]
        with self.assertRaises(ValueError):self.prepare(proof=a)
        m=copy.deepcopy(self.m);m['pieces'][1]['source_start_ms']=3001
        with self.assertRaises(Exception):self.prepare(m=m)
    def test_normalizes_only_explicit_sub_100ms_source_offset(self):
        a=copy.deepcopy(self.a);a['repeat_offset_ms']=6001
        m,_,_,d=self.prepare(proof=a)
        self.assertEqual(d['source_scale'],'6001/6000')
        self.assertEqual(m['pieces'][-1]['source_end_ms'],10000)
    def test_duplicate_json_immutable_output_and_symlink(self):
        with tempfile.TemporaryDirectory() as tmp:
            p=Path(tmp)/'a.json';p.write_text('{"x":1,"x":2}')
            with self.assertRaises(ValueError):c.load(p)
            p.unlink();c.save(p,{'x':1});c.save(p,{'x':1})
            with self.assertRaises(ValueError):c.save(p,{'x':2})
            q=Path(tmp)/'link';q.symlink_to(p)
            with self.assertRaises(ValueError):c.load(q)
    def test_existing_direct_profile_rejects_speed_and_total_bounds(self):
        m=copy.deepcopy(self.m);m['pieces'][0]['output_end_ms']=7000
        with self.assertRaises(Exception):self.prepare(m=m)

    def test_failed_r2_or_unverified_outputs_never_admitted(self):
        p={'fresh_run_id':'a'*32}
        r={'run_id':'a'*32,'status':'passed','translation_prompt':'translation-v7-short-respect-marks','artifacts':{k:{'fully_decoded':True} for k in ('original_subtitled','french_dubbed')}}
        c.verified_fresh(r,p)
        for state in ['failed','running','ready_for_external_verification']:
            bad=copy.deepcopy(r);bad['status']=state
            with self.subTest(state=state),self.assertRaises(ValueError):c.verified_fresh(bad,p)
        bad=copy.deepcopy(r);bad['artifacts']['french_dubbed']['fully_decoded']=False
        with self.assertRaises(ValueError):c.verified_fresh(bad,p)
        bad=copy.deepcopy(r);bad['run_id']='b'*32
        with self.assertRaises(ValueError):c.verified_fresh(bad,p)
    def test_exact_composed_samples_required_no_silent_fs_truncation(self):
        stream={'codec_name':'flac','sample_rate':'48000','channels':1,'time_base':'1/48000','duration_ts':480000}
        c.verified_voice([stream],480000)
        for count in [None,479999,480001]:
            bad=stream.copy();bad.pop('duration_ts')
            if count is not None:bad['duration_ts']=count
            with self.subTest(count=count),self.assertRaises(ValueError):c.verified_voice([bad],480000)

    def test_result_probe_resolution_frames_duration_and_sync(self):
        m={'fps':'24','output_ms':10000}
        info={'streams':[{'codec_type':'video','codec_name':'h264','width':1920,'height':1080,'r_frame_rate':'24/1','nb_read_frames':'240','start_time':'0'},{'codec_type':'audio','codec_name':'aac','start_time':'0'}],'format':{'duration':'10.02'}}
        c.verified_probe(info,m)
        for field,value in [('width',1280),('height',720),('nb_read_frames','239'),('start_time','0.083'),('r_frame_rate','25')]:
            bad=copy.deepcopy(info);bad['streams'][0][field]=value
            with self.subTest(field=field),self.assertRaises(ValueError):c.verified_probe(bad,m)
        bad=copy.deepcopy(info);bad['format']['duration']='9'
        with self.assertRaises(ValueError):c.verified_probe(bad,m)

if __name__=='__main__':unittest.main()
