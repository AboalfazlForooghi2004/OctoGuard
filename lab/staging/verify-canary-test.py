#!/usr/bin/env python3
import datetime as dt
import importlib.util
import pathlib
import tempfile
import unittest

spec = importlib.util.spec_from_file_location("verify_canary", pathlib.Path(__file__).with_name("verify-canary.py"))
v = importlib.util.module_from_spec(spec)
spec.loader.exec_module(v)

class EvidenceTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = pathlib.Path(self.tmp.name)
        self.root.chmod(0o700)
        for i in range(1, 290):
            stamp = dt.datetime(2027, 1, 1, tzinfo=dt.timezone.utc) + dt.timedelta(seconds=(i - 1) * 300)
            self.write(f"sample-{i}.timestamp", stamp.strftime("%Y-%m-%dT%H:%M:%SZ\n"))
            self.write(f"sample-{i}.json", '{"backend":"ovn-read-only","observations":[]}')
        self.write("result.txt", "read_only_samples=289\ninterval_seconds=300\n")

    def write(self, name, text):
        p = self.root / name
        p.write_text(text, encoding="utf-8")
        p.chmod(0o600)

    def reject(self):
        with self.assertRaises((OSError, ValueError, TypeError)):
            v.verify(self.root)

    def test_complete(self):
        report = v.verify(self.root)
        self.assertEqual(report["elapsed_seconds"], 86400)
        self.assertEqual(report["samples"], 289)
        self.assertFalse(report["production_authorized"])
        self.assertEqual(report["evidence_sha256"], v.verify(self.root)["evidence_sha256"])

    def test_missing(self):
        (self.root / "sample-2.json").unlink()
        self.reject()

    def test_extra(self):
        self.write("sample-999.json", "{}")
        self.reject()

    def test_duplicate_key(self):
        self.write("sample-5.json", '{"backend":"ovn-read-only","backend":"ovn-read-only","observations":[]}')
        self.reject()

    def test_backend_drift(self):
        self.write("sample-10.json", '{"backend":"ovs-read-only","observations":[]}')
        self.reject()

    def test_gap(self):
        self.write("sample-2.timestamp", "2027-01-01T00:00:00Z\n")
        self.reject()

    def test_insecure_mode(self):
        (self.root / "sample-1.json").chmod(0o644)
        self.reject()

    def test_symlink(self):
        (self.root / "sample-1.json").unlink()
        (self.root / "sample-1.json").symlink_to(self.root / "sample-2.json")
        self.reject()

    def test_incomplete_marker(self):
        (self.root / "result.txt").unlink()
        self.reject()

    def test_under_24h(self):
        for ext in ("json", "timestamp"):
            (self.root / f"sample-289.{ext}").unlink()
        self.write("result.txt", "read_only_samples=288\ninterval_seconds=300\n")
        self.reject()

if __name__ == "__main__":
    unittest.main()
