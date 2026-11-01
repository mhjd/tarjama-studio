import copy
import math
from pathlib import Path
import tempfile
import unittest
import wave
from unittest.mock import patch
from timing import Paragraph, CLIError, timeline, voice_slot
from speech import introductions, duck_windows, regions
from alignment import aligned_rows, readable_ends
from runtime import cooperative_threads, verify_asset, synthesize

class DubbingTests(unittest.TestCase):
    def test_timeline_preserves_every_source_interval_and_natural_voice(self):
        paragraphs=[Paragraph(['a'],1000,5000,'Un.'),Paragraph(['b'],6500,8000,'Deux.')]
        pieces,mapped,end=timeline(paragraphs,[2.8,3.6],9000,24,intro_ends={0:2500})
        self.assertEqual(pieces[0]['source_start_ms'],0)
        self.assertEqual(pieces[-1]['source_end_ms'],9000)
        self.assertTrue(all(a['source_end_ms']==b['source_start_ms'] for a,b in zip(pieces,pieces[1:])))
        for p,duration in zip(mapped,[2.8,3.6]):
            a,b=voice_slot(p)
            self.assertGreaterEqual(b-a,round(duration*1000))
        self.assertEqual(end,pieces[-1]['output_end_ms'])
        self.assertEqual(paragraphs[0].end_ms,5000)
        self.assertEqual([p['source_speed'] for p in pieces if p['paragraph'] is None],[1,1,1,1])

    def test_speech_budget_excludes_initial_silence_and_inner_pauses(self):
        groups=[Paragraph(['a'],0,6000,'Un.'),Paragraph(['b'],7000,10000,'Deux.')]
        ends,cues=introductions(groups,[(1000,1600),(2600,4300),(7200,9500)])
        self.assertEqual(ends[0],3500)
        self.assertNotIn(1,ends)
        self.assertEqual(cues[0]['voiced_listen_ms'],1500)
        with self.assertRaises(CLIError): introductions(groups,[])

    def test_take_alignment_covers_known_words_and_preserves_ids(self):
        rows=[{'id':'a','french':"L'été commence.",'start_ms':0,'end_ms':1000},
              {'id':'b','french':'Nous écoutons.','start_ms':1000,'end_ms':2000}]
        before=copy.deepcopy(rows)
        group=Paragraph(['a','b'],0,2000,'')
        placement=Paragraph(['a','b'],5000,10000,'')
        words=[{'word':" L'été",'start':.1,'end':.5},{'word':' commence.','start':.5,'end':1.1},
               {'word':' Nous','start':1.5,'end':1.9},{'word':' écoutons.','start':2,'end':2.9}]
        result=aligned_rows(rows,group,placement,words,3.2)
        self.assertEqual(result[0]['start_ms'],5450)
        self.assertEqual(result[1]['end_ms'],8250)
        self.assertEqual([r['id'] for r in result],['a','b'])
        self.assertEqual(rows,before)
        words[-1]['word']='inventons.'
        with self.assertRaises(CLIError): aligned_rows(rows,group,placement,words,3.2)

    def test_audio_ends_stay_within_independent_take(self):
        rows=[{'id':'a','french':'Un.','start_ms':500,'end_ms':900},
              {'id':'b','french':'Deux.','start_ms':1100,'end_ms':1800}]
        p=Paragraph(['a','b'],0,2200,'')
        result=readable_ends(rows,[p],[p])
        self.assertEqual(result[0]['end_ms'],1100)
        self.assertEqual(result[0]['start_ms'],500)
        self.assertLessEqual(result[-1]['end_ms'],voice_slot(p)[1])

    def test_cpu_policy_never_exceeds_admin_ceiling(self):
        for ceiling in (1,2,3,4):
            self.assertLessEqual(cooperative_threads(ceiling=ceiling,other_work=True,available_memory_bytes=8*1024**3,load=0),min(2,ceiling))
        self.assertEqual(cooperative_threads(ceiling=4,other_work=False,available_memory_bytes=2*1024**3,load=0),0)
        with self.assertRaises(CLIError): cooperative_threads(ceiling=6,other_work=False,available_memory_bytes=8*1024**3,load=0)

    def test_missing_or_unverified_models_never_download_or_generate(self):
        with tempfile.TemporaryDirectory() as d:
            with self.assertRaises(CLIError):verify_asset(Path(d)/'missing','0'*64)
            with patch('runtime.bounded_run') as run:
                with self.assertRaises(CLIError):synthesize('Bonjour.',Path(d)/'take.wav',binary=Path(d)/'missing',model='missing',projection='missing',reference='missing',hashes={'binary':'0'*64},seed=1)
                run.assert_not_called()


class WhisperAdapterContractTests(unittest.TestCase):
    def test_alignment_keeps_mel_bins_and_trims_time_axis(self):
        # The actual model is unavailable here. This reproduces the documented
        # (n_mels, n_frames) interface and catches an MLX/PyTorch axis mixup.
        import contextlib
        import sys
        import types
        from runtime import WhisperBaseAligner

        audio = types.ModuleType("whisper.audio")
        audio.N_FRAMES, audio.N_SAMPLES = 3000, 480000
        audio.load_audio = lambda path: [0] * 16000
        audio.log_mel_spectrogram = lambda samples, padding: types.SimpleNamespace(shape=(80, 3100))
        def pad(mel, length, axis):
            shape = list(mel.shape)
            shape[axis] = length
            return types.SimpleNamespace(shape=tuple(shape))
        audio.pad_or_trim = pad
        timing = types.ModuleType("whisper.timing")
        def align(model, tokenizer, tokens, mel, frames):
            self.assertEqual(mel.shape, (80, 3000))
            self.assertEqual(frames, 100)
            return [types.SimpleNamespace(word=" Bonjour", start=.1, end=.8, probability=.9)]
        timing.find_alignment = align
        timing.merge_punctuations = lambda *args: None
        parent = types.ModuleType("whisper")
        parent.__path__ = []
        adapter = WhisperBaseAligner.__new__(WhisperBaseAligner)
        adapter.model = types.SimpleNamespace(dims=types.SimpleNamespace(n_mels=80, n_text_ctx=448))
        adapter.tokenizer = types.SimpleNamespace(encode=lambda text: [1], sot_sequence=[1, 2, 3])
        adapter.torch = types.SimpleNamespace(inference_mode=contextlib.nullcontext)
        with patch.dict(sys.modules, {"whisper": parent, "whisper.audio": audio, "whisper.timing": timing}), patch("runtime.bounded_run"):
            words = adapter.align("take.wav", "Bonjour", "analysis.wav", 1)
        self.assertEqual(words[0]["word"], " Bonjour")
        self.assertEqual(words[0]["end"], .8)


class MediaTests(unittest.TestCase):
    @unittest.skipUnless(__import__('shutil').which('ffmpeg'), 'FFmpeg required for synthetic media qualification')
    def test_real_media_changes_picture_duration_not_french_take(self):
        import hashlib
        import subprocess
        from media import render_natural_documentary, final_mux
        with tempfile.TemporaryDirectory() as root:
            root=Path(root); source=root/'source.mp4'; take=root/'take.wav'
            subprocess.run(['ffmpeg','-nostdin','-v','error','-f','lavfi','-i','testsrc2=size=160x90:rate=12:duration=3','-f','lavfi','-i','sine=frequency=220:duration=3','-c:v','libx264','-threads','1','-c:a','aac','-shortest',str(source)],check=True)
            subprocess.run(['ffmpeg','-nostdin','-v','error','-f','lavfi','-i','sine=frequency=440:duration=4','-ar','48000','-ac','1','-c:a','pcm_s16le',str(take)],check=True)
            before=hashlib.sha256(take.read_bytes()).hexdigest()
            group=Paragraph(['a'],0,3000,'Bonjour.')
            # Synthetic speech intervals, not a claim of VAD/Whisper/TTS quality.
            manifest=render_natural_documentary(source,[take],[group],[4.0],3000,'12',[(0,3000)],[[(0,4000)]],root/'work')
            self.assertEqual(manifest['french_speed'],1)
            self.assertGreater(manifest['duration_ms'],6000)
            self.assertEqual(before,hashlib.sha256(take.read_bytes()).hexdigest())
            (root/'work/subtitles.ass').write_text('[Script Info]\nScriptType: v4.00+\nPlayResX: 160\nPlayResY: 90\n[V4+ Styles]\nFormat: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\nStyle: Default,DejaVu Sans,12,&HFFFFFF,&HFFFFFF,&H000000,&H000000,0,0,0,0,100,100,0,0,3,1,0,2,5,5,5,1\n[Events]\nFormat: Layer, Start, End, Style, Text\nDialogue: 0,0:00:00.00,0:00:06.00,Default,Bonjour.\n')
            final_mux(root/'work',manifest['duck_windows'])
            subprocess.run(['ffmpeg','-nostdin','-v','error','-i',str(root/'work/dubbed.mp4'),'-f','null','-'],check=True)
            self.assertFalse((root/'work/mix.wav').exists())
            import os, shutil, json
            if os.environ.get('DUBBING_TEST_ARTIFACTS'):
                out=Path(os.environ['DUBBING_TEST_ARTIFACTS']);out.mkdir(parents=True,exist_ok=False)
                shutil.copyfile(root/'work/dubbed.mp4',out/'synthetic-dubbed.mp4')
                (out/'timing.json').write_text(json.dumps(manifest,ensure_ascii=False,indent=2))

class CancellationTests(unittest.TestCase):
    def test_timeout_stops_the_owned_process_group_and_keeps_no_published_output(self):
        import sys
        from runtime import bounded_run
        with tempfile.TemporaryDirectory() as d:
            with self.assertRaises(CLIError):
                bounded_run([sys.executable,'-c','import time; time.sleep(30)'],cwd=d,timeout=.02)
            self.assertEqual(list(Path(d).iterdir()),[])

    def test_failed_take_removes_partial_audio_and_private_text(self):
        import hashlib
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            asset = root / "asset"
            asset.write_bytes(b"offline-test-asset")
            names = ("binary", "model", "projection", "reference")
            hashes = {name: hashlib.sha256(asset.read_bytes()).hexdigest() for name in names}
            def fail(*args, **kwargs):
                (root / "take.partial.wav").write_bytes(b"incomplete")
                raise CLIError("simulated engine interruption")
            with patch("runtime.bounded_run", side_effect=fail):
                with self.assertRaises(CLIError):
                    synthesize("Texte de test.", root / "take.wav", seed=1,
                               hashes=hashes, **{name: asset for name in names})
            self.assertEqual(sorted(p.name for p in root.iterdir()), ["asset"])

if __name__ == "__main__":
    unittest.main()
