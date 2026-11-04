import hashlib
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

import voice_window_profile as profile


class VoiceWindowTests(unittest.TestCase):
    def test_seek_pcm_and_invalid_requests(self):
        with tempfile.TemporaryDirectory() as tmp:
            root=Path(tmp);inputs=root/'inputs';inputs.mkdir();source=inputs/'voice.flac'
            with source.open('wb') as out:
                subprocess.run(['ffmpeg','-nostdin','-v','error','-f','lavfi','-i','anoisesrc=color=white:sample_rate=48000:duration=130:seed=42',
                                '-ac','1','-sample_fmt','s16','-c:a','flac','-f','flac','pipe:1'],stdout=out,check=True,timeout=60)
            data=source.read_bytes();fp={'size':len(data),'sha256':hashlib.sha256(data).hexdigest()}
            def pcm(path):return subprocess.check_output(['ffmpeg','-nostdin','-v','error','-i',str(path),'-f','s16le','-ac','1','-ar','48000','pipe:1'],timeout=60)
            full=pcm(source);self.assertEqual(len(full),130*48000*2)
            profile.INPUTS=inputs
            for index,start in enumerate((0,64,128)):
                outputs=root/f'output-{index}';outputs.mkdir();profile.OUTPUTS=outputs
                m={'version':1,'source':fp,'source_samples':130*48000,'start_sample':start*48000,'window_samples':2*48000}
                (inputs/'manifest.json').write_text(json.dumps(m));profile.main()
                result=json.loads((outputs/'window-info.json').read_text());window=outputs/'window.flac'
                self.assertEqual(result['source_sha256'],fp['sha256']);self.assertEqual(result['start_sample'],start*48000)
                self.assertEqual(result['window_sha256'],hashlib.sha256(window.read_bytes()).hexdigest())
                self.assertEqual(pcm(window),full[start*48000*2:(start+2)*48000*2])
            bad=root/'bad';bad.mkdir();profile.OUTPUTS=bad
            m['start_sample']=129*48000
            (inputs/'manifest.json').write_text(json.dumps(m))
            with self.assertRaises(ValueError):profile.main()
            self.assertFalse((bad/'window-info.json').exists())
            m['start_sample']=1
            (inputs/'manifest.json').write_text(json.dumps(m))
            with self.assertRaises(ValueError):profile.main()
            source.unlink();source.symlink_to(root/'other')
            m['start_sample']=0;(inputs/'manifest.json').write_text(json.dumps(m))
            with self.assertRaises(OSError):profile.main()


if __name__=='__main__':unittest.main()
