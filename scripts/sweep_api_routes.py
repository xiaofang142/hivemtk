#!/usr/bin/env python3
import json
import re
import sys

EXPECTED_REJECT = {
    "SERVICE_UNAVAILABLE_6003",
    "403", "404", "400", "409", "401",
    "4301",
    "4305",
    "PARAM_ERROR", "NOT_FOUND", "FORBIDDEN", "UNAUTHORIZED", "CONFLICT",
}


def classify(body_text, http_status):
    try:
        d = json.loads(body_text)
    except Exception:
        m = re.search(r'"code"\s*:\s*("?)([0-9A-Za-z_]+)\1', body_text[:120])
        if m:
            code = m.group(2)
            if code in ("0", "SUCCESS"):
                return "通过", "(响应体截断)"
            if code in EXPECTED_REJECT:
                return "设计内拒绝", code
            return "待查", f"code={code}（响应体截断）"
        return "非 JSON", body_text[:160]
    if not isinstance(d, dict):
        return "非 JSON", body_text[:160]
    code = d.get("code")
    if code == 0 or code == "0" or code == "SUCCESS":
        return "通过", ""
    if str(code) in EXPECTED_REJECT:
        return "设计内拒绝", str(d.get("message", ""))[:120]
    if http_status in (401, 403, 404):
        return "设计内拒绝", f"HTTP {http_status} {str(d.get('message',''))[:100]}"
    return "待查", f"code={code} msg={str(d.get('message',''))[:140]}"


if __name__ == "__main__":
    for line in open(sys.argv[1], encoding="utf-8"):
        line = line.strip()
        if not line:
            continue
        rec = json.loads(line)
        verdict, detail = classify(rec.get("body", ""), rec.get("status", 200))
        rec["verdict"] = verdict
        rec["detail"] = detail
        print(json.dumps(rec, ensure_ascii=False))
