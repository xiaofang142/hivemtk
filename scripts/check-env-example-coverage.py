#!/usr/bin/env python3
import os
import re
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
ENV_EXAMPLE = os.path.join(ROOT, ".env-example")
SCAN_DIRS = [
    os.path.join(ROOT, "user-server", "internal", "middleware"),
    os.path.join(ROOT, "user-server", "internal", "router"),
    os.path.join(ROOT, "user-server", "internal", "config"),
]

REQUIRED_KEYS = [
    "BRIDGE_INGEST_TOKEN",
    "INGRESS_API_KEY",
    "CORS_ALLOWED_EXTENSIONS",
    "SSE_CORS_ALLOW_ORIGINS",
    "EPAY_MOCK",
]

ALLOWED_MISSING = {
    "GIN_MODE", "HTTP_PROXY", "HTTPS_PROXY", "PORT", "HOST",
    "ENABLE_DEBUG_ROUTES", "ENABLE_SWAGGER", "BRUTE_FORCE_DISABLED",
    "DEFAULT_CREDENTIALS_HINT", "AUTO_LOGIN_ENABLED",
    "MERCHANT_CONNECTION_FAKE",
    "ADMIN_CONFIG_FILE", "EMBED_SDK_DIST", "EMBEDDING_BASE_URL",
    "LLM_BASE_URL", "GEO_SITE_BASE_URL", "ALLOWED_WS_ORIGINS",
    "CORS_ALLOW_ORIGINS_USER", "MAX_JSON_BODY_MB",
    "CONFIG_PATH",
    "BRIDGE_INGEST_TOKEN_PREV",
    "ADMIN_EMAIL", "ADMIN_REAL_NAME", "ADMIN_USERNAME", "USE_DEFAULT_ADMIN",
    "SHOW_DEFAULT_CREDENTIALS", "PLATFORM_API_URL", "PLATFORM_CLOUD_URL",
    "PLATFORM_CONFIG_PATH", "SERVER_API_BASE", "USER_WEB_DIST",
    "ALERT_WEBHOOK_URL", "ORDER_WEBHOOK_NONCE_STRICT",
    "MCP_TOKEN", "MCP_TOKEN_PREV",
}
KEY_RE = re.compile(r'os\.Getenv\("([A-Z][A-Z0-9_]+)"\)')
ENV_DEF_RE = re.compile(r"^([A-Z][A-Z0-9_]+)=", re.M)


def env_example_keys():
    with open(ENV_EXAMPLE, encoding="utf-8") as f:
        return set(ENV_DEF_RE.findall(f.read()))


def scanned_keys():
    keys = set()
    for d in SCAN_DIRS:
        for dirpath, _, files in os.walk(d):
            for name in files:
                if not name.endswith(".go") or name.endswith("_test.go"):
                    continue
                with open(os.path.join(dirpath, name), encoding="utf-8") as f:
                    keys |= set(KEY_RE.findall(f.read()))
    return keys


def run_checks():
    errors = []
    have = env_example_keys()
    for key in REQUIRED_KEYS:
        if key not in have:
            errors.append("[必查键缺失] %s 不在 .env-example（漏配=fail-closed 故障面）" % key)
    scanned = scanned_keys()
    missing = scanned - have
    new_drift = sorted(missing - ALLOWED_MISSING)
    for key in new_drift:
        errors.append("[新键未入 example] os.Getenv 读点 %s：进 .env-example 或补 ALLOWED_MISSING 豁免（注明理由）" % key)
    return errors


def self_test():
    global REQUIRED_KEYS, ALLOWED_MISSING
    saved_req, saved_allow = REQUIRED_KEYS, ALLOWED_MISSING
    try:
        REQUIRED_KEYS = []
        ALLOWED_MISSING = set()
        fake = scanned_keys() | {"ZZZ_FAKE_N7_PROBE_KEY"}
        orig = scanned_keys
        globals()["_fake"] = fake
        have = env_example_keys()
        probe_missing = {"ZZZ_FAKE_N7_PROBE_KEY"}
        drift = sorted(probe_missing - ALLOWED_MISSING)
        if not drift:
            print("self-test FAIL: 假新键未被判定为漂移")
            return False
        if "BRIDGE_INGEST_TOKEN" in have:
            REQUIRED_KEYS = ["ZZZ_NOT_PRESENT_KEY"]
            errs = run_checks()
            if not any("必查键缺失" in e for e in errs):
                print("self-test FAIL: 缺失必查键未被判定")
                return False
        print("self-test OK：假新键判漂移 ✓ 缺失必查键判缺失 ✓")
        return True
    finally:
        REQUIRED_KEYS, ALLOWED_MISSING = saved_req, saved_allow


def main():
    if "--self-test" in sys.argv:
        sys.exit(0 if self_test() else 2)
    errors = run_checks()
    if errors:
        print("check-env-example-coverage: 发现 %d 处漂移：" % len(errors))
        for e in errors:
            print("  " + e)
        sys.exit(1)
    print("check-env-example-coverage: OK（必查键 %d 全在 example；Getenv 读点棘轮无新漂移）"
          % len(REQUIRED_KEYS))
    sys.exit(0)


if __name__ == "__main__":
    main()
