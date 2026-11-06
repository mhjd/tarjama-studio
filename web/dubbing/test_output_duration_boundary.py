"""Boundary checks only: no long audio is generated or decoded."""
import json
from pathlib import Path
import sys
import tempfile
import types
import unittest
import onepass_tar_fifo_profile as tar_profile
import onepass_fifo_variable_profile as variable_profile
sys.modules.setdefault('webrtcvad', types.ModuleType('webrtcvad'))
import vad_long_candidate as vad

class OutputDurationBoundaryTests(unittest.TestCase):
    def test_tar_manifest_eight_hours_and_one_sample_over(self):
        old = tar_profile.INPUTS
        with tempfile.TemporaryDirectory() as directory:
            try:
                tar_profile.INPUTS = Path(directory)
                parts = [{'kind': 'silence', 'samples': 60 * 48000} for _ in range(480)]
                manifest = {'version': 2, 'sample_rate': 48000, 'output_samples': 28800 * 48000, 'parts': parts}
                path = tar_profile.INPUTS / 'manifest.json'
                path.write_text(json.dumps(manifest))
                self.assertEqual(tar_profile.manifest()[0]['output_samples'], 28800 * 48000)
                manifest['parts'].append({'kind': 'silence', 'samples': 1})
                manifest['output_samples'] += 1
                path.write_text(json.dumps(manifest))
                with self.assertRaises(ValueError): tar_profile.manifest()
            finally:
                tar_profile.INPUTS = old

    def test_vad_duration_and_frame_bounds(self):
        self.assertTrue(vad.valid_duration(7200.001))
        self.assertTrue(vad.valid_duration(28800))
        self.assertFalse(vad.valid_duration(28800.001))
        self.assertFalse(vad.valid_duration(float('nan')))
        self.assertEqual(vad.MAX_FRAMES, 960000)
        self.assertEqual(variable_profile.MAX_SAMPLES, 28800 * 48000)
        self.assertEqual(tar_profile.MAX_TAR, 4 * 1024**3)
        self.assertEqual(tar_profile.MAX_OUTPUT, 3 * 1024**3)

if __name__ == '__main__': unittest.main()
