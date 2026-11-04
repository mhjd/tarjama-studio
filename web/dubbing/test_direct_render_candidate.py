import array
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

from direct_render_candidate import build_graph
from timing import CLIError


def piece(a,b,c,d):
    return dict(source_start_ms=a, source_end_ms=b, output_start_ms=c, output_end_ms=d)


class DirectGraphTests(unittest.TestCase):
    def test_strict_continuity_limits_and_500_piece_graph(self):
        pieces = [piece(i*1000,(i+1)*1000,i*1000,(i+1)*1000) for i in range(500)]
        graph = build_graph(pieces, '24', [])
        self.assertIn('asplit=500', graph)
        self.assertNotIn('piece-0000', graph)
        for bad in ([piece(0,1000,0,1000),piece(1200,2000,1000,2000)],
                    [piece(0,7200001,0,7200001)], [piece(0,1000,0,1)]):
            with self.subTest(bad=bad), self.assertRaises(CLIError): build_graph(bad, '24', [])
        with self.assertRaises(CLIError): build_graph([piece(0,1000,0,1000)], '24', [[0,1001]])

    @unittest.skipUnless(shutil.which('ffmpeg') and shutil.which('ffprobe'), 'FFmpeg requis')
    def test_single_render_preserves_three_sections_and_audio(self):
        pieces = [piece(0,2000,0,2000), piece(2000,4000,2000,6000), piece(4000,6000,6000,7000)]
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            source, voice = root/'source.mp4', root/'voice.wav'
            subprocess.run(['ffmpeg','-nostdin','-v','error','-f','lavfi','-i',
                "color=c=red:s=320x180:r=24:d=6,drawbox=x=0:y=0:w=iw:h=ih:color=green:t=fill:enable='between(t,2,4)',drawbox=x=0:y=0:w=iw:h=ih:color=blue:t=fill:enable='gte(t,4)'",
                '-f','lavfi','-i','sine=frequency=440:sample_rate=48000:duration=6',
                '-c:v','libx264','-threads','2','-pix_fmt','yuv420p','-c:a','aac','-shortest',str(source)], check=True)
            subprocess.run(['ffmpeg','-nostdin','-v','error','-f','lavfi','-i',"aevalsrc='0.1*sin(2*PI*880*t)*between(t,0.5,1.5)':s=48000:d=7",
                            '-t','7','-c:a','pcm_s16le',str(voice)], check=True)
            (root/'subtitles.ass').write_text('[Script Info]\nScriptType: v4.00+\nPlayResX: 320\nPlayResY: 180\n'
                '[V4+ Styles]\nFormat: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\n'
                'Style: Default,Arial,20,&H00FFFFFF,&H00FFFFFF,&H00000000,&H00000000,0,0,0,0,100,100,0,0,1,1,0,2,10,10,10,1\n'
                '[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n'
                'Dialogue: 0,0:00:00.50,0:00:01.50,Default,,0,0,0,,Bonjour\n')
            (root/'graph.txt').write_text(build_graph(pieces,'24',[[500,1500]]))
            subprocess.run(['ffmpeg','-nostdin','-v','error','-i',str(source),'-i',str(voice),
                '-filter_complex_threads','1','-filter_complex_script','graph.txt','-map','[v]','-map','[a]',
                '-c:v','libx264','-threads','2','-c:a','aac','result.mp4'],cwd=root,check=True)
            video = root/'result.mp4'
            def color(t):
                return tuple(subprocess.check_output(['ffmpeg','-nostdin','-v','error','-ss',str(t),'-i',str(video),
                    '-frames:v','1','-vf','scale=1:1','-f','rawvideo','-pix_fmt','rgb24','-']))
            red,green,blue = color(1),color(4),color(6.5)
            self.assertGreater(red[0], max(red[1],red[2])+50)
            self.assertGreater(green[1], max(green[0],green[2])+50)
            self.assertGreater(blue[2], max(blue[0],blue[1])+50)
            samples = array.array('h', subprocess.check_output(['ffmpeg','-nostdin','-v','error','-i',str(video),
                '-map','0:a:0','-ac','1','-ar','48000','-f','s16le','-']))
            self.assertGreater(len(samples), 6.9*48000)
            voice_block = samples[38400:40800]
            crossings = sum(1 for a,b in zip(voice_block,voice_block[1:]) if a <= 0 < b)
            self.assertGreater(crossings, 38)
            self.assertLess(crossings, 50)
            for t in (1.9,2.0,2.1,5.9,6.0,6.1):
                block = samples[int(t*48000):int(t*48000)+2400]
                self.assertGreater(sum(x*x for x in block)/len(block),100)
