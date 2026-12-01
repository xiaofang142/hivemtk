#!/usr/bin/env bash
# check-sql-secrets.test.sh —— 证明 scripts/check-sql-secrets.py「能红也能绿」
#
# 立项（T-P0-0023 / F-S169-01）：SQL 种子曾把生产 merchant_key、第三方 appKey 与
# 商户主体名称写进注释。静态闸如果只有"作者手动跑"一个入口，恒红与坏掉长得一样；
# 本档把正反两格固定下来：
#   L1 干净树                全仓扫描 rc=0（扫描面必须非 0，否则零命中只是没扫到）
#   L2 merchant_key 注释红   种入合成值 ⇒ rc=1，点名探针文件
#   L3 appKey 空格形式红     `appKey ak_...`（无等号）同样 rc=1，证明不是只认 `=`
#   L4 干净 SQL 绿           DDL 列定义 + `:'psql_var'` 注入 + 占位符 ⇒ rc=0
#   L5 PEM 私钥红            BEGIN PRIVATE KEY 块 ⇒ rc=1
#   L6 空目录退 2            没有 .sql 时 rc=2（"没扫到"不许冒充"干净"）
#   L7 自检绿                --self-check 的内存判据全部有牙
#   L8 红因不吐值            任一红格的输出都不得出现夹具值本体
#
# 夹具只写进 `mktemp -d` 的临时目录（不在仓内），走 trap 清理；不碰 git 索引/工作树，
# 避免与共享工作树里的其它泳道互相吞改动。
#
# 用法： bash scripts/check-sql-secrets.test.sh
# 退出码：0=全过；1=至少一格断言失败；2=装架前提坏了（不在仓内/找不到被测脚本/缺 python）
set -uo pipefail

ROOT=$(git rev-parse --show-toplevel 2>/dev/null || true)
if [[ -z $ROOT ]]; then
  echo "BROKEN: 不在 git 仓内，本反向测试没有可写的临时目录" >&2
  exit 2
fi
cd "$ROOT" || exit 2

GATE=scripts/check-sql-secrets.py
[[ -f $GATE ]] || { echo "BROKEN: 找不到被测闸 ${GATE}（cwd=$(pwd)）" >&2; exit 2; }
PYTHON=${PYTHON:-python3}
command -v "$PYTHON" >/dev/null 2>&1 || {
  echo "BROKEN: 找不到 python（可用 PYTHON=/path/to/python 指定）" >&2
  exit 2
}

TMP=$(mktemp -d)
FAILS=0
RAN=0
cleanup() { rm -rf "$TMP"; }
trap cleanup EXIT

# 合成假值：不对应任何系统；不含 change_me/example/test 等占位词，
# 否则"门没牙"与"夹具不满足判据前置"两种红分不开。
FAKE=Zx9Qw3Er7Ty1Ui5Op2As4Df6Gh8Jk0Lm

ok() { RAN=$((RAN + 1)); echo "  ✓ $1"; }
bad() { # $1=断言 $2=红因（必须传，只印标题等于把红因扔掉）
  RAN=$((RAN + 1)); FAILS=$((FAILS + 1)); echo "  ❌ $1"; [[ -n ${2:-} ]] && echo "     红因：$2"; return 0
}

run_gate() { "$PYTHON" -I "$GATE" "$@" </dev/null; }

echo "══════ scripts/check-sql-secrets.py 反向测试 ══════"

# ── L1 干净树：rc=0，且扫描面非 0 ──────────────────────────────
out=$(run_gate 2>&1); rc=$?
n=$(printf '%s\n' "$out" | awk '/扫描面:/ {for (i=1;i<=NF;i++) if ($i=="个") {print $(i-1); exit}}')
if [[ $rc != 0 ]]; then
  bad "L1 干净树应绿" "$(printf '%s' "$out" | tail -3 | tr '\n' ' ')"
elif [[ -z $n || $n -le 0 ]]; then
  bad "L1 闸没报出非零扫描面" "零命中可能只是没扫到；输出：$(printf '%s' "$out" | head -2 | tr '\n' ' ')"
else
  ok "L1 干净树绿，扫描面 ${n} 个 .sql"
fi

# ── L2 merchant_key 注释字面量必须红 ───────────────────────────
LEAK="$TMP/leak-merchant-key.sql"
printf '%s\n' "-- 目标租户：tenant_id=1（商户 Example / merchant_key=${FAKE}）" >"$LEAK"
out=$(run_gate "$LEAK" 2>&1); rc=$?
if [[ $rc != 1 ]]; then
  bad "L2 merchant_key 注释字面量应退 1" "实退 ${rc}，输出：$(printf '%s' "$out" | head -2 | tr '\n' ' ')"
elif ! printf '%s' "$out" | grep -q 'leak-merchant-key.sql'; then
  bad "L2 退了 1 却没点名探针文件" "输出：$(printf '%s' "$out" | head -2 | tr '\n' ' ')"
elif printf '%s' "$out" | grep -qF "$FAKE"; then
  bad "L2 红因打印了值本体（该只报行号/值长）" "见输出"
else
  ok "L2 merchant_key 注释字面量红，且不吐值"
fi

# ── L3 appKey 空格形式（无等号）必须红 ─────────────────────────
LEAK2="$TMP/leak-appkey.sql"
printf '%s\n' "-- 浮标 appKey ak_$FAKE" >"$LEAK2"
out=$(run_gate "$LEAK2" 2>&1); rc=$?
if [[ $rc != 1 ]]; then
  bad "L3 appKey 空格形式应退 1" "实退 ${rc}，输出：$(printf '%s' "$out" | head -2 | tr '\n' ' ')"
elif printf '%s' "$out" | grep -qF "$FAKE"; then
  bad "L3 红因打印了值本体" "见输出"
else
  ok "L3 appKey 空格形式红，且不吐值"
fi

# ── L4 干净 SQL：DDL / psql 变量 / 占位符都不许误伤 ────────────
CLEAN="$TMP/clean.sql"
cat >"$CLEAN" <<'SQL'
CREATE TABLE t (
    merchant_key VARCHAR(64),
    secret       TEXT,
    token        TEXT,
    password     VARCHAR(256)
);
UPDATE t SET merchant_key = :'merchant_key', app_key = :'app_key', token = :'token';
-- 示例：merchant_key=<merchant-key>，appKey=YOUR_APP_KEY
SQL
out=$(run_gate "$CLEAN" 2>&1); rc=$?
if [[ $rc != 0 ]]; then
  bad "L4 干净 SQL 应绿" "实退 ${rc}，输出：$(printf '%s' "$out" | head -3 | tr '\n' ' ')"
else
  ok "L4 干净 SQL 绿（DDL/psql 变量/占位符不误伤）"
fi

# ── L5 PEM 私钥块必须红 ───────────────────────────────────────
PEM="$TMP/leak-key.sql"
printf '%s\n' "-----BEGIN OPENSSH PRIVATE KEY-----" >"$PEM"
out=$(run_gate "$PEM" 2>&1); rc=$?
if [[ $rc != 1 ]]; then
  bad "L5 PEM 私钥块应退 1" "实退 ${rc}，输出：$(printf '%s' "$out" | head -2 | tr '\n' ' ')"
else
  ok "L5 PEM 私钥块红"
fi

# ── L6 空目录退 2：没扫到 ≠ 干净 ──────────────────────────────
EMPTY="$TMP/empty"
mkdir -p "$EMPTY"
out=$(run_gate "$EMPTY" 2>&1); rc=$?
if [[ $rc != 2 ]]; then
  bad "L6 空目录应退 2（门没跑过）" "实退 ${rc}，输出：$(printf '%s' "$out" | head -2 | tr '\n' ' ')"
else
  ok "L6 空目录退 2，不冒充绿"
fi

# ── L7 自检：各条判据各自有牙 ─────────────────────────────────
out=$("$PYTHON" -I "$GATE" --self-check 2>&1); rc=$?
if [[ $rc != 0 ]]; then
  bad "L7 --self-check 应绿" "$(printf '%s' "$out" | tail -3 | tr '\n' ' ')"
else
  ok "L7 --self-check 绿（判据各自能开火、干净 SQL 不误伤）"
fi

# ── L8 红格合计：值本体一次都不许出现 ─────────────────────────
# 上面各格已逐个断言；这一格是对"所有红格输出"的总口径复核，防止新增红格漏掉遮码。
out=$(run_gate "$LEAK" "$LEAK2" "$PEM" 2>&1); rc=$?
if printf '%s' "$out" | grep -qF "$FAKE"; then
  bad "L8 合并红格的输出含夹具值本体" "见输出"
else
  ok "L8 合并红格仍不吐值（rc=${rc}）"
fi

echo "────────────────────────────────────"
if [[ $FAILS != 0 ]]; then
  echo "❌ ${RAN} 格中 ${FAILS} 格失败"
  exit 1
fi
echo "✅ ${RAN} 格全过"
