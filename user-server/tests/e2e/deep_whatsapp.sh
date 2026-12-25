#!/usr/bin/env bash
set -uo pipefail
source "$(dirname "$0")/deep_lib.sh"
mtk_login || exit 1

PASS=0; FAIL=0
U="$(date +%s%N | tail -c 7)"

api GET "/api/channel-groups/options"
if [ "$API_HTTP" = "200" ] && printf '%s' "$API_BODY" | jq -e '.data.list | any(.group_code == "whatsapp")' >/dev/null 2>&1; then
  pass "渠道分组 whatsapp 可选"
else
  fail "渠道分组 whatsapp 缺失 http=$API_HTTP body=$API_BODY"
fi

api POST /api/whatsapp-cloud/accounts "{\"account_name\":\"regwa_$U\",\"phone_number_id\":\"pn_$U\",\"whatsapp_business_id\":\"waba_$U\",\"access_token\":\"tok_$U\",\"verify_token\":\"ver_$U\"}"
WA_ID="$(jdata id)"
CAID="$(jdata channel_account_id)"
CODE="$(jdata identify_code)"
if [ "$API_HTTP" = "200" ] && [ -n "$WA_ID" ] && [ -n "$CAID" ]; then
  pass "WhatsApp Cloud 账号创建 200 id=$WA_ID channel_account_id=$CAID"
else
  fail "WhatsApp Cloud 账号创建 http=$API_HTTP body=$API_BODY"
fi

if [ -n "${WA_ID:-}" ] && [ "$WA_ID" -gt 0 ] 2>/dev/null; then
  dbv=$(dbqv "select account_name from adapter_accounts where group_code='whatsapp' and id=$WA_ID;")
  [ "$dbv" = "regwa_$U" ] && pass "adapter_accounts 落库" || fail "adapter_accounts 期望 regwa_$U 实=$dbv"
  dbv=$(dbqv "select config->>'phone_number_id' from adapter_accounts where group_code='whatsapp' and id=$WA_ID;")
  [ "$dbv" = "pn_$U" ] && pass "adapter_accounts.config 保留协议字段" || fail "phone_number_id 期望 pn_$U 实=$dbv"

  api GET "/api/whatsapp-cloud/accounts/$WA_ID"
  [ "$API_HTTP" = "200" ] && [ "$(jdata account_name)" = "regwa_$U" ] && pass "WhatsApp Cloud 详情 200" || fail "详情 http=$API_HTTP body=$API_BODY"

  api GET /api/whatsapp-cloud/accounts
  if [ "$API_HTTP" = "200" ] && printf '%s' "$API_BODY" | jq -e --argjson id "$WA_ID" '.data.list | any(.id == $id)' >/dev/null 2>&1; then
    pass "WhatsApp Cloud 列表包含新账号"
  else
    fail "WhatsApp Cloud 列表 http=$API_HTTP"
  fi

  api PUT "/api/whatsapp-cloud/accounts/$WA_ID" "{\"account_name\":\"regwa_${U}_v2\",\"webhook_enabled\":true}"
  [ "$API_HTTP" = "200" ] && pass "WhatsApp Cloud 更新 200" || fail "更新 http=$API_HTTP body=$API_BODY"
  dbv=$(dbqv "select account_name from adapter_accounts where group_code='whatsapp' and id=$WA_ID;")
  [ "$dbv" = "regwa_${U}_v2" ] && pass "adapter_accounts 更新落库" || fail "更新 DB 期望 regwa_${U}_v2 实=$dbv"

  if [ -n "${CAID:-}" ] && [ "$CAID" -gt 0 ] 2>/dev/null; then
    dbv=$(dbqv "select group_code from channel_accounts where id=$CAID;")
    [ "$dbv" = "whatsapp" ] && pass "channel_accounts.group_code=whatsapp" || fail "channel_accounts group_code 实=$dbv"
    api GET "/api/channel-accounts/$CAID"
    [ "$API_HTTP" = "200" ] && [ "$(jdata group_code)" = "whatsapp" ] && pass "渠道账号详情 200" || fail "渠道账号详情 http=$API_HTTP"
    [ -n "${CODE:-}" ] && [ "$(jdata identify_code)" = "$CODE" ] && pass "渠道账号识别码回读一致" || fail "识别码回读不一致 code=$CODE body=$API_BODY"
  fi

  api GET "/api/channel-accounts?group_code=whatsapp"
  if [ "$API_HTTP" = "200" ] && printf '%s' "$API_BODY" | jq -e --argjson id "${CAID:-0}" '.data.list | any(.id == $id)' >/dev/null 2>&1; then
    pass "渠道账号列表按 group_code 过滤"
  else
    fail "渠道账号列表按 group_code 过滤 http=$API_HTTP"
  fi
fi

api POST /api/whatsapp-cloud/accounts "{}"
[ "$API_HTTP" = "400" ] && pass "WhatsApp Cloud 缺必填 400" || fail "WhatsApp Cloud 缺必填期望400 实=$API_HTTP"

if [ -n "${WA_ID:-}" ]; then
  api DELETE "/api/whatsapp-cloud/accounts/$WA_ID"
  [ "$API_HTTP" = "200" ] && pass "WhatsApp Cloud 删除 200" || fail "删除 http=$API_HTTP"
  dbv=$(dbqv "select count(*) from adapter_accounts where group_code='whatsapp' and id=$WA_ID;")
  [ "$dbv" = "0" ] && pass "adapter_accounts 已删除" || fail "adapter_accounts 残留 $dbv"
fi
if [ -n "${CAID:-}" ]; then
  api DELETE "/api/channel-accounts/$CAID" >/dev/null 2>&1
  dbv=$(dbqv "select count(*) from channel_accounts where id=$CAID;")
  [ "$dbv" = "0" ] && pass "channel_accounts 已清理" || info "channel_accounts 仍保留 id=$CAID count=$dbv"
fi

echo "通过: $PASS  失败: $FAIL"
[ "$FAIL" -eq 0 ] && echo "RESULT: GREEN" || echo "RESULT: RED"
exit "$FAIL"
