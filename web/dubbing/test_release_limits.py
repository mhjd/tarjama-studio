"""Size boundaries without FFmpeg or a large physical allocation."""
from pathlib import Path
import tempfile
import unittest

import direct_stream_profile as direct
import direct_render_candidate as render
import onepass_tar_fifo_profile as tar
from timing import CLIError


class ReleaseLimitTests(unittest.TestCase):
    def test_render_accepts_half_speed_and_rejects_slower(self):
        piece = {'source_start_ms': 0, 'source_end_ms': 1000,
                 'output_start_ms': 0, 'output_end_ms': 2000}
        render.build_graph([piece], '24', [])
        piece['output_end_ms'] = 2001
        with self.assertRaises(CLIError):
            render.build_graph([piece], '24', [])

    def test_voice_file_at_broker_limit_and_one_byte_over(self):
        self.assertEqual(direct.MAX_VOICE, 768 * 1024**2)
        self.assertEqual(tar.MAX_OUTPUT, direct.MAX_VOICE)
        self.assertEqual(tar.MAX_TAR, 1024**3)
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / 'voice.flac'
            with path.open('wb') as output:
                output.truncate(direct.MAX_VOICE)
            self.assertEqual(direct._regular(path, direct.MAX_VOICE).st_size, direct.MAX_VOICE)
            with path.open('ab') as output:
                output.write(b'x')
            with self.assertRaises(CLIError):
                direct._regular(path, direct.MAX_VOICE)


if __name__ == '__main__':
    unittest.main()
