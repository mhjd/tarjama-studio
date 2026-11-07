"""Size boundaries without FFmpeg or a large physical allocation."""
from pathlib import Path
import tempfile
import unittest

import direct_stream_profile as direct
import onepass_tar_fifo_profile as tar
from timing import CLIError


class ReleaseLimitTests(unittest.TestCase):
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
