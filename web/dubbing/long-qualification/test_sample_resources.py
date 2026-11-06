import pathlib
import tempfile
import unittest
from unittest.mock import patch
import sample_resources as sample

class SampleTests(unittest.TestCase):
    def test_read_only_cgroup_and_escape_rejection(self):
        with tempfile.TemporaryDirectory() as d:
            root = pathlib.Path(d); cg = root / "worker"; cg.mkdir()
            (cg/"cpu.stat").write_text("usage_usec 123\nuser_usec 100\nsystem_usec 23\n")
            (cg/"memory.current").write_text("4096\n")
            with patch.object(sample, "CGROUP_ROOT", root):
                label, path = sample.target("worker="+str(cg))
                self.assertEqual(label, "worker")
                self.assertEqual(sample.sample(path)["cpu"]["usage_usec"], 123)
                self.assertIsNone(sample.sample(path)["memory_peak_bytes"])
                with self.assertRaises(ValueError): sample.target("worker=/tmp")

if __name__ == "__main__": unittest.main()
