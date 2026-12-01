#!/usr/bin/env python3

import json
import pathlib
import subprocess
import sys
import tempfile
import unittest


GATE = pathlib.Path(__file__).with_name("check-error-leak.py")
CALL = 'response.Error(c,400,"读取失败："+err.Error())'


class ErrorLeakGateTest(unittest.TestCase):
    def run_gate(self, source, entries=(), extra_files=None):
        with tempfile.TemporaryDirectory(prefix="error-leak-") as directory:
            root = pathlib.Path(directory)
            controller = root / "internal/controller"
            controller.mkdir(parents=True)
            (controller / "fixture.go").write_text(source, encoding="utf-8")
            for name, content in (extra_files or {}).items():
                path = root / name
                path.parent.mkdir(parents=True, exist_ok=True)
                path.write_text(content, encoding="utf-8")
            baseline = root / "reviewed.baseline"
            baseline.write_text("".join(
                f"{path}\t{count}\t{json.dumps(call, ensure_ascii=False)}\n"
                for path, count, call in entries
            ), encoding="utf-8")
            return subprocess.run(
                [sys.executable, str(GATE), str(root), "--baseline", str(baseline)],
                capture_output=True, text=True, check=False,
            )

    def test_fixed_message_comments_and_string_literals_are_safe(self):
        result = self.run_gate('''package controller
// response.Error(c, 500, err.Error())
/* response.Success(c, err.Error()) */
func f() {
    response.Error(c, 400, "err.Error(), response.Error(c, err.Error())")
    response.ErrorFromDB(c, err, "保存失败")
    response.ErrorWithBusinessCode(c, bizerr.CodeInvalidParam, "参数错误")
    logger.Errorf("private: %v", err)
}
''')
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_new_multiline_raw_error_is_rejected(self):
        result = self.run_gate('''package controller
func f() { response . Error (
    c, 400, fmt.Sprintf("失败, (%s)", err . Error ()),
) }
''')
        self.assertEqual(result.returncode, 1, result.stdout + result.stderr)
        self.assertIn("新增", result.stdout)

    def test_reviewed_call_allows_whitespace_and_comment_changes(self):
        result = self.run_gate('''package controller
func f() { response.Error(c, 400, /* why */ "读取失败：" + err.Error()) }
''', [("internal/controller/fixture.go", 1, CALL)])
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertIn("存量 1", result.stdout)

    def test_same_total_cannot_replace_a_reviewed_leak(self):
        result = self.run_gate('''package controller
func f() { response.Error(c,400,"新增入口："+err.Error()) }
''', [("internal/controller/fixture.go", 1, CALL)])
        self.assertEqual(result.returncode, 1, result.stdout + result.stderr)
        self.assertIn("新增", result.stdout)

    def test_duplicate_call_cannot_increase_count(self):
        result = self.run_gate(f"package controller\nfunc f() {{ {CALL}; {CALL} }}",
                               [("internal/controller/fixture.go", 1, CALL)])
        self.assertEqual(result.returncode, 1, result.stdout + result.stderr)
        self.assertIn("新增", result.stdout)

    def test_fixed_leak_requires_baseline_shrink(self):
        result = self.run_gate("package controller\n", [("internal/controller/fixture.go", 1, CALL)])
        self.assertEqual(result.returncode, 1, result.stdout + result.stderr)
        self.assertIn("陈旧", result.stdout)

    def test_reviewed_call_cannot_move_to_another_file(self):
        result = self.run_gate("package controller\n", [("internal/controller/fixture.go", 1, CALL)], {
            "internal/controller/another.go": f"package controller\nfunc f() {{ {CALL} }}",
        })
        self.assertEqual(result.returncode, 1, result.stdout + result.stderr)
        self.assertIn("新增", result.stdout)

    def test_string_literal_whitespace_is_part_of_reviewed_identity(self):
        result = self.run_gate('package controller\nfunc f() { response.Error(c,400,"读取 失败："+err.Error()) }',
                               [("internal/controller/fixture.go", 1, CALL)])
        self.assertEqual(result.returncode, 1, result.stdout + result.stderr)
        self.assertIn("新增", result.stdout)

    def test_duplicate_or_invalid_baseline_is_rejected(self):
        for entries in (
            [("internal/controller/fixture.go", 1, CALL)] * 2,
            [("internal/controller/fixture.go", 0, CALL)],
        ):
            with self.subTest(entries=entries):
                result = self.run_gate("package controller\n", entries)
                self.assertEqual(result.returncode, 2, result.stdout + result.stderr)
                self.assertIn("基线格式错误", result.stdout)

    def test_missing_source_directory_is_not_a_green_scan(self):
        with tempfile.TemporaryDirectory(prefix="error-leak-missing-") as directory:
            result = subprocess.run([sys.executable, str(GATE), directory],
                                    capture_output=True, text=True, check=False)
        self.assertEqual(result.returncode, 2, result.stdout + result.stderr)
        self.assertIn("源码目录不存在", result.stdout)

    def test_test_files_and_response_implementation_are_excluded(self):
        result = self.run_gate("package controller\n", extra_files={
            "internal/controller/fixture_test.go": f"package controller\nfunc f() {{ {CALL} }}",
            "internal/pkg/utils/response/response.go": f"package response\nfunc f() {{ {CALL} }}",
        })
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_strict_rules_cannot_be_silenced_with_baseline(self):
        for call in (
            'response.ErrorFromDB(c,err,"写入失败"+err.Error())',
            'response.ErrorWithBusinessCode(c,bizerr.CodeInternal,"失败"+err.Error())',
        ):
            with self.subTest(call=call):
                result = self.run_gate(f"package controller\nfunc f() {{ {call} }}",
                                       [("internal/controller/fixture.go", 1, call)])
                self.assertEqual(result.returncode, 1, result.stdout + result.stderr)
                self.assertIn("S-36", result.stdout)

    def test_response_success_data_and_non_internal_business_errors_are_scanned(self):
        for call in (
            'response.Success(c,gin.H{"error":err.Error()},"ok")',
            'response.ErrorWithBusinessCode(c,bizerr.CodeInvalidParam,err.Error())',
        ):
            with self.subTest(call=call):
                result = self.run_gate(f"package controller\nfunc f() {{ {call} }}")
                self.assertEqual(result.returncode, 1, result.stdout + result.stderr)
                self.assertIn("新增", result.stdout)


if __name__ == "__main__":
    unittest.main()
