#!/usr/bin/env python3
"""Exercise the legacy shell entrypoint against real CC-01 fixture files."""

from __future__ import annotations

import pathlib
import shutil
import subprocess
import tempfile
import unittest

ROOT = pathlib.Path(__file__).resolve().parents[1]


class EntrypointTests(unittest.TestCase):
    def setUp(self) -> None:
        self.temp = tempfile.TemporaryDirectory(prefix="goroutine-entrypoint-")
        self.addCleanup(self.temp.cleanup)
        self.root = pathlib.Path(self.temp.name)
        self.entry = self.root / "user-server/scripts/check_naked_goroutine.sh"
        self.checker = self.root / "scripts/check-naked-goroutine.py"
        self.entry.parent.mkdir(parents=True)
        self.checker.parent.mkdir(parents=True)
        shutil.copyfile(ROOT / "user-server/scripts/check_naked_goroutine.sh", self.entry)
        shutil.copyfile(ROOT / "scripts/check-naked-goroutine.py", self.checker)
        self.fixture = self.root / "user-server/internal/service/probe.go"
        self.fixture.parent.mkdir(parents=True)

    def run_entry(self, *args: str) -> subprocess.CompletedProcess[str]:
        return subprocess.run(
            ["bash", str(self.entry), *args],
            cwd=self.root.parent,
            capture_output=True,
            text=True,
            check=False,
        )

    def test_protected_closure_from_unrelated_directory(self) -> None:
        self.fixture.write_text(
            "package service\nfunc probe() {\n"
            " go func() { defer func() { _ = recover() }(); work() }()\n}\n"
        )
        result = self.run_entry()
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_unprotected_closure_is_rejected(self) -> None:
        self.fixture.write_text("package service\nfunc probe() {\n go func() { work() }()\n}\n")
        result = self.run_entry()
        self.assertNotEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertIn("probe.go", result.stdout + result.stderr)

    def test_outer_recover_does_not_protect_nested_spawn(self) -> None:
        self.fixture.write_text(
            "package service\nfunc probe() {\n go func() {\n"
            " defer func() { _ = recover() }()\n"
            " go func() { work() }()\n }()\n}\n"
        )
        result = self.run_entry()
        self.assertNotEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertIn("probe.go", result.stdout + result.stderr)

    def test_waiting_helper_requires_its_existing_marker(self) -> None:
        self.fixture.write_text(
            "package service\nfunc probe() {\n"
            " // gospawn-ok: wait for workers before closing the completion channel\n"
            " go func() { wg.Wait(); close(done) }()\n}\n"
        )
        result = self.run_entry()
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.fixture.write_text(self.fixture.read_text().replace("gospawn-ok:", "waiting:"))
        result = self.run_entry()
        self.assertNotEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_forwards_self_test_option(self) -> None:
        result = self.run_entry("--self-test")
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertIn("check-naked-goroutine --self-test", result.stdout + result.stderr)

    def test_missing_checker_fails_closed(self) -> None:
        self.checker.unlink()
        result = self.run_entry()
        self.assertNotEqual(result.returncode, 0, result.stdout + result.stderr)


if __name__ == "__main__":
    unittest.main(verbosity=2)
