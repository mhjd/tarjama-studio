import array
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import threading
import unittest

from direct_stream_profile import MAX_VOICE, _regular, _voice_duration, run, validate
from timing import CLIError


def fingerprint(path):
    data = path.read_bytes()
    return {'size':len(data), 'sha256':hashlib.sha256(data).hexdigest()}


@unittest.skipUnless(shutil.which('ffmpeg') and shutil.which('ffprobe'), 'FFmpeg requis')
class DirectStreamTests(unittest.TestCase):
    def setUp(self):
        self.temp=tempfile.TemporaryDirectory();self.addCleanup(self.temp.cleanup)
        self.root=Path(self.temp.name);self.inputs=self.root/'inputs';self.inputs.mkdir()
        self.source=self.root/'source.mp4';self.voice=self.inputs/'voice.flac';self.ass=self.inputs/'subtitles.ass'
        subprocess.run(['ffmpeg','-nostdin','-v','error','-f','lavfi','-i',
            "color=c=red:s=320x180:r=24:d=6,drawbox=x=0:y=0:w=iw:h=ih:color=green:t=fill:enable='between(t,2,4)',drawbox=x=0:y=0:w=iw:h=ih:color=blue:t=fill:enable='gte(t,4)'",
            '-f','lavfi','-i','sine=frequency=440:sample_rate=48000:duration=6',
            '-c:v','libx264','-threads','2','-pix_fmt','yuv420p','-c:a','aac','-shortest',str(self.source)],check=True)
        subprocess.run(['ffmpeg','-nostdin','-v','error','-f','lavfi','-i',
            "aevalsrc='0.1*sin(2*PI*880*t)*between(t,0.5,1.5)':s=48000:d=7",'-c:a','flac',str(self.voice)],check=True)
        self.ass.write_text('[Script Info]\nScriptType: v4.00+\nPlayResX: 320\nPlayResY: 180\n'
            '[V4+ Styles]\nFormat: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\n'
            'Style: Default,Arial,20,&H00FFFFFF,&H00FFFFFF,&H00000000,&H00000000,0,0,0,0,100,100,0,0,1,1,0,2,10,10,10,1\n'
            '[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n'
            'Dialogue: 0,0:00:00.50,0:00:01.50,Default,,0,0,0,,Bonjour\n')
        if os.getenv('TARJAMA_TEST_REAL_S1'):
            self.ass.write_bytes(Path(os.environ['TARJAMA_TEST_REAL_S1']).read_bytes())
        def piece(a,b,c,d):return dict(source_start_ms=a,source_end_ms=b,output_start_ms=c,output_end_ms=d)
        self.manifest={'version':1,'source':fingerprint(self.source),'voice':fingerprint(self.voice),
            'subtitles':fingerprint(self.ass),'source_ms':6000,'output_ms':7000,'fps':'24',
            'width':320,'height':180,'pieces':[piece(0,2000,0,2000),piece(2000,4000,2000,6000),piece(4000,6000,6000,7000)],'windows':[[500,1500]]}
        self.write()
    def write(self): (self.inputs/'manifest.json').write_text(json.dumps(self.manifest))
    def test_voice_size_limit(self):
        self.assertEqual(MAX_VOICE, 768 * 1024**2)
        with self.voice.open('wb') as handle:
            handle.truncate(MAX_VOICE)
        self.assertEqual(_regular(self.voice, MAX_VOICE).st_size, MAX_VOICE)
        with self.voice.open('ab') as handle:
            handle.write(b'x')
        with self.assertRaises(CLIError):
            _regular(self.voice, MAX_VOICE)
    def test_streamed_flac_without_declared_duration(self):
        encoded = subprocess.check_output(['ffmpeg', '-nostdin', '-v', 'error', '-f', 'lavfi',
            '-i', 'sine=sample_rate=48000:duration=2', '-ac', '1', '-f', 'flac', 'pipe:1'])
        self.voice.write_bytes(encoded)
        self.assertAlmostEqual(_voice_duration(self.voice), 2.0, delta=.01)
        self.manifest['voice'] = fingerprint(self.voice)
        self.manifest['output_ms'] = 2000
        self.write()
        with self.assertRaises(CLIError):
            validate(self.source, self.inputs)
    def test_validate_rejects_modified_inputs_and_incomplete_plans(self):
        for key in ('path','source_ms','output_ms','sha','gap','voice_duration','ass_resolution'):
            with self.subTest(key=key):
                original=json.loads(json.dumps(self.manifest))
                if key=='path':self.manifest['path']='/etc/passwd'
                if key=='source_ms':self.manifest['source_ms']=7200001
                if key=='output_ms':self.manifest['output_ms']=28000001
                if key=='sha':self.manifest['source']['sha256']='a'*64
                if key=='gap':self.manifest['pieces'][1]['source_start_ms']+=1
                if key=='voice_duration':self.manifest['output_ms']=6800;self.manifest['pieces'][-1]['output_end_ms']=6800
                if key=='ass_resolution':self.manifest['width']=319
                self.write()
                with self.assertRaises(CLIError):validate(self.source,self.inputs)
                self.manifest=original
        self.write()
        original_ass=self.ass.read_text()
        for invalid in (original_ass.replace('0:00:01.50','0:00:09.00'), original_ass.split('Dialogue:')[0]):
            self.ass.write_text(invalid)
            self.manifest['subtitles']=fingerprint(self.ass);self.write()
            with self.assertRaises(CLIError):validate(self.source,self.inputs)
        self.ass.write_text(original_ass)
        self.manifest['subtitles']=fingerprint(self.ass);self.write()
        self.ass.write_text(self.ass.read_text()+'\n[Fonts]\n')
        self.manifest['subtitles']=fingerprint(self.ass);self.write()
        with self.assertRaises(CLIError):validate(self.source,self.inputs)
    def test_fragmented_stream_one_encode_and_sync(self):
        # The real Sirat clip reports this exact unreduced rational cadence.
        self.manifest['fps']='24168000/1008263';self.write()
        fifo=self.root/'result.fifo';os.mkfifo(fifo);out=self.root/'result.mp4'
        errors=[]
        def collect():
            try:
                with fifo.open('rb') as source, out.open('wb') as dest:
                    shutil.copyfileobj(source,dest)
            except Exception as exc:errors.append(exc)
        thread=threading.Thread(target=collect,daemon=True);thread.start()
        run(self.source,self.inputs,fifo);thread.join(timeout=10)
        self.assertFalse(thread.is_alive());self.assertFalse(errors)
        subprocess.run(['ffmpeg','-nostdin','-v','error','-i',str(out),'-f','null','-'],check=True)
        meta=json.loads(subprocess.check_output(['ffprobe','-v','error','-count_frames','-show_entries','stream=codec_type,nb_read_frames:format=duration','-of','json',str(out)]))
        self.assertAlmostEqual(float(meta['format']['duration']),7,delta=.15)
        self.assertEqual(int(next(s for s in meta['streams'] if s['codec_type']=='video')['nb_read_frames']),168)
        starts=json.loads(subprocess.check_output(['ffprobe','-v','error','-show_entries',
            'stream=codec_type,start_time','-of','json',str(out)]))['streams']
        start={s['codec_type']:float(s['start_time']) for s in starts}
        self.assertLessEqual(abs(start['video']-start['audio']),.022)
        tags=json.loads(subprocess.check_output(['ffprobe','-v','error','-show_entries',
            'format_tags=comment','-of','json',str(out)]))['format']['tags']
        self.assertIn('CML-TTS',tags.get('comment',''))
        self.assertIn('CC BY 4.0',tags.get('comment',''))
        def color(t):
            return tuple(subprocess.check_output(['ffmpeg','-nostdin','-v','error','-ss',str(t),'-i',str(out),'-frames:v','1','-vf','scale=1:1','-f','rawvideo','-pix_fmt','rgb24','-']))
        red,green,blue=color(1),color(4),color(6.5)
        self.assertGreater(red[0],max(red[1],red[2])+50);self.assertGreater(green[1],max(green[0],green[2])+50);self.assertGreater(blue[2],max(blue[0],blue[1])+50)
        def white_pixels(t):
            frame=subprocess.check_output(['ffmpeg','-nostdin','-v','error','-ss',str(t),'-i',str(out),'-frames:v','1','-f','rawvideo','-pix_fmt','rgb24','-'])
            return sum(1 for i in range(0,len(frame),3) if min(frame[i:i+3])>210)
        self.assertGreater(white_pixels(0.9),10)
        self.assertLess(white_pixels(1.8),10)
        audio=array.array('h',subprocess.check_output(['ffmpeg','-nostdin','-v','error','-i',str(out),'-map','0:a:0','-ac','1','-ar','48000','-f','s16le','-']))
        self.assertGreater(len(audio),6.9*48000)
        for t in (1.9,2.0,2.1,5.9,6.0,6.1):
            block=audio[int(t*48000):int(t*48000)+2400]
            self.assertGreater(sum(x*x for x in block)/len(block),100)
        block=audio[38400:40800]
        crossings=sum(1 for a,b in zip(block,block[1:]) if a<=0<b)
        self.assertGreater(crossings,38);self.assertLess(crossings,50)
