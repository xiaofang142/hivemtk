#!/usr/bin/env bash
set -uo pipefail
cd "$(dirname "$0")"
source ./deep_lib.sh

mtk_login || { echo "LOGIN_FAIL"; exit 1; }
U="$(date +%s%N | tail -c 7)"
PASS=0; FAIL=0

api GET "/api/channel-groups/options"
if [ "$API_HTTP" = "200" ] && printf '%s' "$API_BODY" | jq -e '.data.list | any(.group_code == "wecom")' >/dev/null 2>&1; then
  pass "渠道分组 wecom 可选"
else
  fail "渠道分组 wecom 缺失 http=$API_HTTP body=$API_BODY"
fi

api GET "/api/wecom/health/accounts"
[ "$API_HTTP" = "200" ] && pass "wecom health/accounts 200" || fail "wecom health/accounts http=$API_HTTP"

api GET "/api/wecom/accounts"
[ "$API_HTTP" = "200" ] && pass "wecom accounts 列表 200" || fail "wecom accounts 列表 http=$API_HTTP"

api POST "/api/wecom/accounts" "{\"corp_id\":\"corp_$U\",\"corp_secret\":\"sec_$U\",\"agent_id\":12345}"
WAID="$(jdata id)"
CAID="$(jdata channel_account_id)"
CODE="$(jdata identify_code)"
if [ "$API_HTTP" = "200" ] && [ -n "$WAID" ] && [ -n "$CAID" ]; then
  pass "wecom account 创建 200 id=$WAID channel_account_id=$CAID"
else
  fail "wecom account 创建失败 http=$API_HTTP body=$API_BODY"
fi

if [ -n "${WAID:-}" ] && [ "$WAID" -gt 0 ] 2>/dev/null; then
  dbv=$(dbqv "select config->>'corp_id' from adapter_accounts where group_code='wecom' and id=$WAID;")
  [ "$dbv" = "corp_$U" ] && pass "DB adapter_accounts.config corp_id 落库" || fail "DB corp_id 期望 corp_$U 实=$dbv"

  api GET "/api/wecom/accounts/$WAID"
  [ "$API_HTTP" = "200" ] && pass "wecom account 详情 200" || fail "wecom account 详情 http=$API_HTTP"

  api PUT "/api/wecom/accounts/$WAID" "{\"corp_id\":\"corp_$U\",\"agent_id\":12345,\"webhook_path\":\"/wecom/test_$U\"}"
  [ "$API_HTTP" = "200" ] && pass "wecom account 更新 200" || fail "wecom account 更新 http=$API_HTTP body=$API_BODY"
  dbv=$(dbqv "select config->>'webhook_path' from adapter_accounts where group_code='wecom' and id=$WAID;")
  [ "$dbv" = "/wecom/test_$U" ] && pass "DB webhook_path 更新生效" || fail "DB webhook_path 实=$dbv"

  dbv=$(dbqv "select group_code from channel_accounts where id=$CAID;")
  [ "$dbv" = "wecom" ] && pass "DB channel_accounts.group_code=wecom" || fail "DB channel_accounts group_code=$dbv"
  api GET "/api/channel-accounts/$CAID"
  if [ "$API_HTTP" = "200" ] && [ "$(jdata group_code)" = "wecom" ] && [ "$(jdata identify_code)" = "$CODE" ]; then
    pass "关联渠道账号与识别码一致"
  else
    fail "关联渠道账号校验 http=$API_HTTP body=$API_BODY"
  fi

  api GET "/api/channel-accounts?group_code=wecom"
  if [ "$API_HTTP" = "200" ] && printf '%s' "$API_BODY" | jq -e --argjson id "$CAID" '.data.list | any(.id == $id)' >/dev/null 2>&1; then
    pass "渠道账号列表按 group_code=wecom 过滤"
  else
    fail "渠道账号列表 http=$API_HTTP"
  fi

  api GET "/api/identify-codes"
  if [ "$API_HTTP" = "200" ] && printf '%s' "$API_BODY" | jq -e --argjson id "$CAID" '.data.list | any(.account_id == $id)' >/dev/null 2>&1; then
    pass "识别码列表含该账号"
  else
    fail "识别码列表 http=$API_HTTP"
  fi

  api DELETE "/api/wecom/accounts/$WAID"
  [ "$API_HTTP" = "200" ] && pass "wecom account 删除 200" || fail "wecom account 删除 http=$API_HTTP"
  dbv=$(dbqv "select count(*) from adapter_accounts where group_code='wecom' and id=$WAID;")
  [ "$dbv" = "0" ] && pass "DB adapter_accounts 已删除" || fail "DB adapter_accounts 残留 $dbv"
fi
if [ -n "${CAID:-}" ]; then
  api DELETE "/api/channel-accounts/$CAID" >/dev/null 2>&1
fi

echo "通过: $PASS  失败: $FAIL"
[ "$FAIL" -eq 0 ] && echo "RESULT: GREEN" || echo "RESULT: RED"
exit "$FAIL"
