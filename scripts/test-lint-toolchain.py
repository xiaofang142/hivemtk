#!/usr/bin/env python3
"""Verify lint installation and build-toolchain guards without network or Go builds."""
import os
from pathlib import Path
import re
import shutil
import subprocess
import tempfile
import unittest


ROOT = Path(__file__).resolve().parents[1]


class LintToolchainTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        (self.root / 'user-server').mkdir()
        (self.root / '.github/workflows').mkdir(parents=True)
        shutil.copy(ROOT / 'Makefile', self.root / 'Makefile')
        (self.root / 'user-server/go.mod').write_text('module synthetic\n\ngo 1.26.0\n\ntoolchain go1.27.4\n')
        (self.root / '.github/workflows/user-server-ci.yml').write_text('steps:\n  - with:\n      version: v2.14.0\n')
        self.bin = self.root / 'bin'
        self.bin.mkdir()
        self.record = self.root / 'go-call'
        self.tool('go', '#!/bin/sh\nprintf "%s\\n" "$GOTOOLCHAIN" "$*" > "$LINT_TEST_RECORD"\n')
        self.env = {**os.environ, 'PATH': str(self.bin) + ':/usr/bin:/bin', 'GOTOOLCHAIN': 'auto', 'LINT_TEST_RECORD': str(self.record)}

    def tool(self, name, text):
        target = self.bin / name
        target.write_text(text)
        target.chmod(0o755)

    def run_make(self, target):
        return subprocess.run(['make', '--no-print-directory', target], cwd=self.root, env=self.env, capture_output=True, text=True)

    def assert_install(self, target):
        result = self.run_make(target)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertEqual(self.record.read_text().splitlines(), ['go1.27.4', 'install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.14.0'])

    def test_missing_tool_install_uses_project_toolchain(self):
        self.assert_install('lint-install')

    def test_forced_install_uses_project_toolchain(self):
        self.assert_install('lint-install-force')

    def test_existing_tool_is_not_overwritten(self):
        self.tool('golangci-lint', '#!/bin/sh\nexit 0\n')
        result = self.run_make('lint-install')
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertFalse(self.record.exists())

    def test_matching_tool_version_but_old_compiler_is_rejected(self):
        self.tool('golangci-lint', '#!/bin/sh\necho "golangci-lint has version 2.14.0 built with go1.26.0 from synthetic"\n')
        result = self.run_make('lint-version-check')
        self.assertNotEqual(result.returncode, 0, result.stdout)
        self.assertIn('构建工具链不匹配', result.stdout)
        self.assertIn('lint-install-force', result.stdout)

    def test_matching_version_and_compiler_are_accepted(self):
        self.tool('golangci-lint', '#!/bin/sh\necho "golangci-lint has version 2.14.0 built with go1.27.4 from synthetic"\n')
        result = self.run_make('lint-version-check')
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_wrong_tool_version_is_rejected(self):
        self.tool('golangci-lint', '#!/bin/sh\necho "golangci-lint has version 2.9.0 built with go1.27.4 from synthetic"\n')
        result = self.run_make('lint-version-check')
        self.assertNotEqual(result.returncode, 0, result.stdout)

    def test_previous_parser_version_with_current_compiler_is_rejected(self):
        self.tool('golangci-lint', '#!/bin/sh\necho "golangci-lint has version 2.10.0 built with go1.27.4 from synthetic"\n')
        result = self.run_make('lint-version-check')
        self.assertNotEqual(result.returncode, 0, result.stdout)
        self.assertIn('版本漂移', result.stdout)

    def test_makefile_install_pin_drift_is_rejected(self):
        makefile = self.root / 'Makefile'
        text = re.sub(r'^GOLANGCI_LINT_VERSION := v[0-9.]+$', 'GOLANGCI_LINT_VERSION := v2.13.2', makefile.read_text(), flags=re.M)
        makefile.write_text(text)
        self.tool('golangci-lint', '#!/bin/sh\necho "golangci-lint has version 2.14.0 built with go1.27.4 from synthetic"\n')
        result = self.run_make('lint-version-check')
        self.assertNotEqual(result.returncode, 0, result.stdout)
        self.assertIn('Makefile', result.stdout)

    def test_repository_pins_use_v5_capable_official_release(self):
        makefile = (ROOT / 'Makefile').read_text()
        workflow = (ROOT / '.github/workflows/user-server-ci.yml').read_text()
        self.assertEqual(re.findall(r'^GOLANGCI_LINT_VERSION := (v[0-9.]+)$', makefile, re.M), ['v2.14.0'])
        self.assertEqual(re.findall(r'^ +version: (v[0-9]+\.[0-9]+\.[0-9]+)\s*$', workflow, re.M), ['v2.14.0'])

    def test_ci_builds_pinned_linter_with_selected_toolchain(self):
        workflow = (ROOT / '.github/workflows/user-server-ci.yml').read_text()
        steps = re.split(r'^      - name:', workflow, flags=re.M)
        install = next(step for step in steps if re.search(r'^ +version: v[0-9]+\.[0-9]+\.[0-9]+\s*$', step, re.M))
        self.assertRegex(install, r'(?m)^ +install-mode: goinstall\s*$')
        self.assertRegex(install, r'(?m)^ +GOTOOLCHAIN: local\s*$')
        self.assertRegex(install, r'(?m)^ +install-only: true\s*$')
        toolchain = re.search(r'^toolchain go([0-9.]+)$', (ROOT / 'user-server/go.mod').read_text(), re.M).group(1)
        static_gates = re.split(r'^  [a-zA-Z0-9_-]+:\s*$', workflow.split('\n  static-gates:', 1)[1], maxsplit=1, flags=re.M)[0]
        self.assertEqual(re.findall(r"^ +go-version: '([0-9.]+)'$", static_gates, re.M), [toolchain])
        self.assertEqual(workflow.count("- 'scripts/test-lint-toolchain.py'"), 2)
        self.assertIn('run: python3 scripts/test-lint-toolchain.py -v', workflow)


if __name__ == '__main__':
    unittest.main()
