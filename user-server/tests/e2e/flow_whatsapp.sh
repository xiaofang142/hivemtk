#!/usr/bin/env bash
set -uo pipefail
cd "$(dirname "$0")"
source ./deep_lib.sh

mtk_login || { echo "LOGIN_FAIL"; exit 1; }
U="$(date +%s%N | tail -c 8)"

api GET "/api/channel-groups"
if [ "$API_HTTP" = "200" ] && printf '%s' "$API_BODY" | jq -e '.data.list | any(.group_code == "whatsapp")' >/dev/null 2>&1; then
  pass "1.渠道分组目录含 whatsapp"
else
  fail "1.渠道分组目录 http=$API_HTTP body=$API_BODY"
fi

api POST /api/whatsapp-cloud/accounts "{\"account_name\":\"流WA账号$U\",\"phone_number_id\":\"pn_$U\",\"whatsapp_business_id\":\"waba_$U\",\"access_token\":\"tok_$U\",\"verify_token\":\"ver_$U\"}"
WA_ID="$(jdata id)"
CAID="$(jdata channel_account_id)"
CODE="$(jdata identify_code)"
if [ "$API_HTTP" = "200" ] && [ -n "$WA_ID" ] && [ -n "$CAID" ]; then
  pass "2.WhatsApp Cloud 账号创建 200"
else
  fail "2.账号创建 http=$API_HTTP body=$API_BODY"
fi

if [ -n "${WA_ID:-}" ]; then
  [ "$(dbqv "select account_name from adapter_accounts where group_code='whatsapp' and id=$WA_ID;")" = "流WA账号$U" ] && pass "2.DB adapter_accounts 落库" || fail "2.DB adapter_accounts 不一致"
  api GET "/api/channel-accounts/$CAID"
  [ "$API_HTTP" = "200" ] && [ "$(jdata group_code)" = "whatsapp" ] && pass "3.关联渠道账号 group_code=whatsapp" || fail "3.渠道账号 http=$API_HTTP body=$API_BODY"
  [ -n "${CODE:-}" ] && [ "$(jdata identify_code)" = "$CODE" ] && pass "3.关联识别码一致" || fail "3.识别码不一致"

  api POST "/api/identify-codes/0/rotate-for-account?account_id=$CAID"
  if [ "$API_HTTP" = "200" ]; then
    api GET "/api/channel-accounts/$CAID"
    NEW_CODE="$(jdata identify_code)"
    if [ -n "$NEW_CODE" ] && [ "$NEW_CODE" != "$CODE" ]; then
      pass "4.识别码重置生效"
    else
      fail "4.识别码未变化 code=$NEW_CODE"
    fi
    [ "$(dbqv "select identify_code from channel_accounts where id=$CAID;")" = "$NEW_CODE" ] && pass "4.DB identify_code 已更新" || fail "4.DB identify_code 未更新"
  else
    fail "4.识别码重置 http=$API_HTTP body=$API_BODY"
  fi

  api PUT "/api/whatsapp-cloud/accounts/$WA_ID" "{\"account_name\":\"流WA账号${U}_v2\"}"
  [ "$API_HTTP" = "200" ] && pass "5.账号更新 200" || fail "5.账号更新 http=$API_HTTP"
  [ "$(dbqv "select account_name from adapter_accounts where group_code='whatsapp' and id=$WA_ID;")" = "流WA账号${U}_v2" ] && pass "5.DB 更新生效" || fail "5.DB 更新未生效"

  api GET "/api/whatsapp-cloud/accounts/$WA_ID"
  [ "$API_HTTP" = "200" ] && [ "$(jdata account_name)" = "流WA账号${U}_v2" ] && pass "5.账号详情节回读一致" || fail "5.账号详情 http=$API_HTTP"

  api DELETE "/api/whatsapp-cloud/accounts/$WA_ID"
  [ "$API_HTTP" = "200" ] && pass "6.平台账号删除 200" || fail "6.平台账号删除 http=$API_HTTP"
  api DELETE "/api/channel-accounts/$CAID" >/dev/null 2>&1
  [ "$(dbqv "select count(*) from adapter_accounts where group_code='whatsapp' and id=$WA_ID;")" = "0" ] && pass "6.DB platform 账号已删除" || fail "6.DB platform 账号残留"
fi

echo "通过: $PASS  失败: $FAIL"
[ "$FAIL" -eq 0 ] && echo "RESULT: GREEN" || echo "RESULT: RED"
exit "$FAIL"
