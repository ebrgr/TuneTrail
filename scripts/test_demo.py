#!/usr/bin/env python3
"""Check the demo seed and the safety rules of `make demo` without starting a server (ISSUE-363)."""

import sqlite3
import tempfile
import unittest
from contextlib import closing
from pathlib import Path
from unittest import mock

import demo


class DemoTest(unittest.TestCase):
    def test_seed_is_fictional_complete_and_valid(self):
        """Profiles, catalogue, covers and listens exist; integrity and the current schema hold."""
        with closing(sqlite3.connect(":memory:")) as conn:
            covers, counts = demo.seed(conn, now=1_800_000_000, total=300)
            self.assertEqual(set(counts), {"ana", "bruno", "carla"})
            self.assertTrue(all(counts.values()))
            self.assertGreater(len(set(covers)), 10)
            self.assertEqual(conn.execute("SELECT username,role FROM users WHERE status='active'").fetchall(), [(demo.USERNAME, "admin")])
            self.assertEqual(conn.execute("PRAGMA integrity_check").fetchall(), [("ok",)])
            self.assertEqual(conn.execute("PRAGMA foreign_key_check").fetchall(), [])
            # Nothing may be in the future of the reference clock: Home would show impossible dates.
            self.assertLessEqual(conn.execute("SELECT max(listened_at) FROM listens").fetchone()[0], 1_800_000_000)

    def test_seed_is_deterministic(self):
        """Two runs with the same clock produce the same listens, so reviews are reproducible."""
        rows = []
        for _ in range(2):
            with closing(sqlite3.connect(":memory:")) as conn:
                demo.seed(conn, now=1_800_000_000, total=200)
                rows.append(conn.execute("SELECT profile_id,track_id,listened_at FROM listens ORDER BY 1,3,2").fetchall())
        self.assertEqual(rows[0], rows[1])

    def test_stop_refuses_a_folder_without_the_marker(self):
        """A stray folder at the demo location is never deleted."""
        with tempfile.TemporaryDirectory() as tmp, mock.patch.object(demo, "demo_dir", return_value=Path(tmp) / "tunetrail-demo"):
            victim = demo.demo_dir()
            victim.mkdir()
            (victim / "keep.txt").write_text("x")
            with self.assertRaises(SystemExit):
                demo.stop()
            self.assertTrue((victim / "keep.txt").exists())

    def test_stop_deletes_a_marked_folder(self):
        with tempfile.TemporaryDirectory() as tmp, mock.patch.object(demo, "demo_dir", return_value=Path(tmp) / "tunetrail-demo"):
            root = demo.demo_dir()
            root.mkdir()
            (root / demo.MARKER).write_text("")
            demo.stop(quiet=True)
            self.assertFalse(root.exists())

    def test_port_is_never_the_real_server_port(self):
        self.assertNotIn(demo.DEFAULT_PORT, (4110, 14111))
        self.assertNotEqual(demo.free_port(demo.DEFAULT_PORT), 4110)


if __name__ == "__main__":
    unittest.main()
