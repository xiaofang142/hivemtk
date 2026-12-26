#!/usr/bin/env bash
set -euo pipefail

BASE="${BASE_URL:-http://localhost:8204/api}"

echo "======================================"
echo " 渠道分组架构回归检查"
echo "======================================"

TOKEN=$(curl -s -X POST -H "Content-Type: application/json" \
    -d '{"username":"admin","password":"TestPwd_2026!"}' \
    "$BASE/auth/login" | python3 -c "import json,sys; print(json.load(sys.stdin).get('data',{}).get('token',''))")
if [ -z "$TOKEN" ]; then
    echo "  ❌ 登录失败"
    exit 1
fi
echo "  ✅ 登录成功"
AUTH=(-H "Authorization: Bearer $TOKEN")

check_get() {
    local path="$1"
    local expected="$2"
    local body code
    body=$(curl -s "${AUTH[@]}" "$BASE$path")
    code=$(printf '%s' "$body" | python3 -c "import json,sys; d=json.load(sys.stdin); print(d.get('code',''))" 2>/dev/null || true)
    if [ "$code" = "$expected" ]; then
        echo "  ✅ GET $path code=$code"
        return 0
    fi
    echo "  ❌ GET $path code=$code body=$body"
    return 1
}

check_get "/channel-groups/options" "0"
check_get "/channel-accounts/options" "0"
check_get "/channel-accounts/managed" "0"
check_get "/identify-codes" "0"
check_get "/channel-groups/catalog" "0"
check_get "/channelbus/capabilities" "0"

GROUPS=$(curl -s "${AUTH[@]}" "$BASE/channel-groups/options")
if printf '%s' "$GROUPS" | python3 -c "import json,sys; rows=json.load(sys.stdin).get('data',{}).get('list',[]); codes={r.get('group_code') for r in rows}; assert {'sagex','wecom','telegram','feishu','whatsapp'}.issubset(codes)" 2>/dev/null; then
    echo "  ✅ 渠道分组目录包含核心分组编码"
else
    echo "  ❌ 渠道分组目录缺少核心分组编码: $GROUPS"
    exit 1
fi

echo "======================================"
echo " 回归检查完成"
echo "======================================"
