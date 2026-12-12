import importlib.util
import os
from pathlib import Path
import unittest
from unittest import mock


os.environ.setdefault("HIVEMTK_DB_PASSWORD", "unit-test-placeholder")
os.environ.setdefault("HIVEMTK_ADMIN_PASS", "unit-test-placeholder")
SPEC = importlib.util.spec_from_file_location(
    "api_verify_full_contract_test_target", Path(__file__).with_name("api_verify_full.py")
)
MOD = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(MOD)


class DedicatedCredentialContractTests(unittest.TestCase):
    routes = (
        ("/api/chat/public/agents/available", 401),
        ("/api/chat/public/channel/:app_key/info", 401),
        ("/api/chat/public/sessions/:session_id/messages", 401),
        ("/api/chat/public/sessions/:session_id/offline-messages", 401),
        ("/api/chat/public/sessions/active", 401),
        ("/api/chat/public/sessions/recent-closed", 401),
        ("/api/chat/public/upload-token", 401),
        ("/api/egolite/assets/pull", 1),
    )

    def test_admin_jwt_does_not_replace_dedicated_credentials(self):
        for path, code in self.routes:
            with self.subTest(path=path):
                response = (401, {"code": code, "message": "missing credential"},
                            "", "application/json", "")
                with mock.patch.object(MOD, "_http", return_value=response) as request:
                    passed, detail = MOD._probe_route("GET", path, "admin-jwt", [])
                self.assertTrue(passed, detail)
                self.assertEqual(request.call_count, 2)
                self.assertEqual(request.call_args_list[0].args[2], "admin-jwt")
                self.assertIsNone(request.call_args_list[1].args[2])

    def test_dedicated_routes_fail_when_credential_gate_is_bypassed(self):
        for path, _ in self.routes:
            for kind in ("get_admin", "get_anon"):
                with self.subTest(path=path, kind=kind):
                    passed, _ = MOD._judge(kind, path, 200, {"code": 0},
                                           "application/json", "", "")
                    self.assertFalse(passed)

    def test_wrong_dedicated_error_and_ordinary_admin_rejection_still_fail(self):
        for path, code in (("/api/chat/public/agents/available", "UNAUTHORIZED_2001"),
                           ("/api/egolite/assets/pull", 401),
                           ("/api/customers", "UNAUTHORIZED_2001")):
            with self.subTest(path=path):
                passed, _ = MOD._judge("get_admin", path, 401,
                                       {"code": code, "message": "denied"},
                                       "application/json", "", "")
                self.assertFalse(passed)

    def test_dedicated_server_and_transport_errors_still_fail(self):
        for path, code in self.routes:
            for status in (403, 500, 502, 503):
                with self.subTest(path=path, status=status):
                    passed, _ = MOD._judge("get_admin", path, status,
                                           {"code": code, "message": "unavailable"},
                                           "application/json", "", "")
                    self.assertFalse(passed)
            passed, _ = MOD._judge("get_admin", path, -1, None, "", "", "timeout")
            self.assertFalse(passed)


class ShortLinkContractTests(unittest.TestCase):
    def test_missing_short_code_returns_plain_text_404(self):
        response = (404, None, "短链不存在", "text/plain", "")
        with mock.patch.object(MOD, "_http", return_value=response):
            passed, detail = MOD._probe_route("POST", "/api/s/:code", "admin-jwt", [])
        self.assertTrue(passed, detail)

    def test_short_link_exception_does_not_accept_other_mutations(self):
        for path, status, text, content_type in (
            ("/api/customers", 404, "missing", "text/plain"),
            ("/api/s/:code", 200, "accepted", "text/plain"),
            ("/api/s/:code", 500, "failure", "text/plain"),
            ("/api/s/:code", 404, "", "text/plain"),
            ("/api/s/:code", 404, "missing", "text/html"),
        ):
            with self.subTest(path=path, status=status, text=text, content_type=content_type):
                passed, _ = MOD._judge("mut_anon", path, status, None, content_type, text, "")
                self.assertFalse(passed)


class RequiredFieldContractTests(unittest.TestCase):
    def setUp(self):
        self.assertTrue(callable(getattr(MOD, "_required_field_rejected", None)))

    def test_localized_validation_uses_stable_error_code(self):
        for message in ("请求参数错误：name 与 code 均为必填", "Name and code are required"):
            with self.subTest(message=message):
                self.assertTrue(MOD._required_field_rejected(
                    True, {"code": "INVALID_PARAM_1001", "message": message}
                ))

    def test_failed_http_or_other_error_cannot_pass_required_field_check(self):
        for http_ok, body in (
            (False, {"code": "INVALID_PARAM_1001", "message": "required"}),
            (True, {"code": 0, "message": "required"}),
            (True, {"code": "UNAUTHORIZED_2001", "message": "required"}),
            (True, {"code": "INVALID_PARAM_1001", "message": ""}),
            (True, None),
        ):
            with self.subTest(http_ok=http_ok, body=body):
                self.assertFalse(MOD._required_field_rejected(http_ok, body))


if __name__ == "__main__":
    unittest.main()
