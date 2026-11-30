#!/usr/bin/env bash
# =============================================================================
# rotate-field-encryption_test.sh — rotate-field-encryption.sh 的失败路径回归
#
# 覆盖 T-P0-0022 / F-S168-01 的安全整改:
#   T1  --execute 退非 0, 不调用 psql, 输出不含列删除/表删除语句
#   T2  默认计划模式退 0, 不调用 psql, 只打印 [DRY-RUN]
#   T3  --list 退 0 且不调用 psql
#   T4  --purge-backup 缺 PURGE_AUTHORIZED 退非 0, 不调用 psql
#   T5  备份表名不合规时退非 0, 不调用 psql
#   T6  行数/NULL 不变量失败时退非 0, psql 日志里没有 DROP TABLE
#   T7  校验全通过时才执行 DROP TABLE (且只删备份表)
#   T8  --dry-run --purge-backup 不连接数据库
#   T9  静态面: 脚本不含 eval / DROP COLUMN / RENAME COLUMN
#   T10 PG 环境变量含非法字符时退非 0, 不调用 psql
#   T11 备份表不足 30 天时退非 0, psql 日志里没有 DROP TABLE
#
# 用法: bash scripts/ops/rotate-field-encryption_test.sh
#   rc=0 全部通过; rc=1 有失败
# =============================================================================

set -uo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SCRIPT="$SCRIPT_DIR/rotate-field-encryption.sh"
[ -f "$SCRIPT" ] || { echo "FAIL 找不到被测脚本 $SCRIPT"; exit 1; }

WORK=$(mktemp -d "${TMPDIR:-/tmp}/rotate-field-encryption-test.XXXXXX") || exit 1
FAKE_BIN="$WORK/bin"
PSQL_LOG="$WORK/psql.log"
OUT="$WORK/out.txt"
mkdir -p "$FAKE_BIN"
export PSQL_LOG

cleanup() {
  rm -rf "$WORK"
}
trap cleanup EXIT

PASS=0
FAIL=0
TEST_PURGE_AUTHORIZED=""
TEST_FAKE_PSQL_MODE="ok"
TEST_PGHOST="127.0.0.1"

pass() { printf 'PASS %s\n' "$1"; PASS=$((PASS + 1)); }
fail() {
  printf 'FAIL %s\n' "$1"
  FAIL=$((FAIL + 1))
  if [ -f "$OUT" ]; then sed -n '1,10p' "$OUT" | sed 's/^/       | /'; fi
}
expect_rc() {
  if [ "$3" = "$2" ]; then pass "$1 (rc=$3)"; else fail "$1 (rc=$3, want $2)"; fi
}
expect_rc_nonzero() {
  if [ "$2" -ne 0 ]; then pass "$1 (rc=$2)"; else fail "$1 (rc=0, want non-zero)"; fi
}
expect_no_psql() {
  if [ ! -s "$PSQL_LOG" ]; then pass "$1"; else fail "$1 (psql was called: $(tr '\n' ' ' < "$PSQL_LOG"))"; fi
}

# 假 psql: 记录每次 argv, 并按 SQL 形状返回校验结果; 不接触真数据库。
cat > "$FAKE_BIN/psql" <<'FAKE_PSQL'
#!/usr/bin/env bash
set -u
sql=""
prev=""
for arg in "$@"; do
  if [ "$prev" = "-c" ]; then sql="$arg"; fi
  prev="$arg"
done
printf '%s\n' "$*" >> "$PSQL_LOG"
case "$sql" in
  *"to_timestamp"*)
    if [ "${FAKE_PSQL_MODE:-ok}" = "young" ]; then printf 'f\n'; else printf 't\n'; fi
    ;;
  *"to_regclass"*)
    if [ "${FAKE_PSQL_MODE:-ok}" = "missing" ]; then printf '\n'; else printf 't\n'; fi
    ;;
  *"information_schema.columns"*)
    printf 't\n'
    ;;
  *"count(*)"*)
    if [ "${FAKE_PSQL_MODE:-ok}" = "mismatch" ]; then
      printf '10|9|10|10|0|0\n'
    else
      printf '10|10|10|10|0|0\n'
    fi
    ;;
  *) ;;
esac
exit 0
FAKE_PSQL
chmod +x "$FAKE_BIN/psql"

reset_log() { : > "$PSQL_LOG"; }

run_script() {
  PATH="$FAKE_BIN:$PATH" \
  PGHOST="$TEST_PGHOST" \
  PGUSER="tester" \
  PGPASSWORD="secret" \
  PGDATABASE="hivemtk" \
  PURGE_AUTHORIZED="$TEST_PURGE_AUTHORIZED" \
  FAKE_PSQL_MODE="$TEST_FAKE_PSQL_MODE" \
  bash "$SCRIPT" "$@" >"$OUT" 2>&1
}

COL="customer.phone_encrypted"
BACKUP="customer_fek_backup_20260101_000000"

# ---- T1: --execute 必须被拒绝, 且不碰 psql ----
reset_log
run_script --execute --column "$COL"
RC=$?
expect_rc_nonzero "T1 --execute 退非 0" "$RC"
if grep -qF -- "--execute 已禁用" "$OUT"; then pass "T1 输出说明 --execute 已禁用"; else fail "T1 缺少拒绝原因"; fi
expect_no_psql "T1 --execute 不调用 psql"
if ! grep -qF "DROP COLUMN" "$OUT"; then pass "T1 输出不含 DROP COLUMN"; else fail "T1 输出出现 DROP COLUMN"; fi
if ! grep -qF "DROP TABLE" "$OUT"; then pass "T1 输出不含 DROP TABLE"; else fail "T1 输出出现 DROP TABLE"; fi

# ---- T2: 默认计划模式只打印, 不连接数据库 ----
reset_log
run_script --dry-run --column "$COL"
RC=$?
expect_rc "T2 计划模式退 0" 0 "$RC"
expect_no_psql "T2 计划模式不调用 psql"
if grep -qF "[DRY-RUN]" "$OUT"; then pass "T2 打印 [DRY-RUN]"; else fail "T2 缺少 [DRY-RUN]"; fi
if ! grep -qF "EXECUTING" "$OUT"; then pass "T2 不打印 EXECUTING"; else fail "T2 出现 EXECUTING"; fi

# ---- T3: --list ----
reset_log
run_script --list
RC=$?
expect_rc "T3 --list 退 0" 0 "$RC"
expect_no_psql "T3 --list 不调用 psql"
if grep -qF "FEK 加密列清单" "$OUT"; then pass "T3 打印列清单"; else fail "T3 缺少列清单"; fi

# ---- T4: purge 缺授权 ----
reset_log
TEST_PURGE_AUTHORIZED=""
run_script --purge-backup --column "$COL" --backup-table "$BACKUP"
RC=$?
expect_rc_nonzero "T4 purge 缺授权退非 0" "$RC"
expect_no_psql "T4 purge 缺授权不调用 psql"
if grep -qF "PURGE_AUTHORIZED=1" "$OUT"; then pass "T4 提示需要授权"; else fail "T4 缺少授权提示"; fi

# ---- T5: 备份表名不合规 ----
reset_log
TEST_PURGE_AUTHORIZED="1"
run_script --purge-backup --column "$COL" --backup-table "customer_fek_backup_bad"
RC=$?
expect_rc_nonzero "T5 坏备份表名退非 0" "$RC"
expect_no_psql "T5 坏备份表名不调用 psql"
if grep -qF "备份表名不合规" "$OUT"; then pass "T5 命中表名校验"; else fail "T5 未命中表名校验"; fi

# ---- T6: 行数/NULL 不变量失败 -> 不删 ----
reset_log
TEST_PURGE_AUTHORIZED="1"
TEST_FAKE_PSQL_MODE="mismatch"
run_script --purge-backup --column "$COL" --backup-table "$BACKUP"
RC=$?
expect_rc_nonzero "T6 不变量失败退非 0" "$RC"
if [ -s "$PSQL_LOG" ]; then pass "T6 确实执行了只读校验"; else fail "T6 没有执行校验"; fi
if ! grep -qF "DROP TABLE" "$PSQL_LOG"; then pass "T6 校验失败时没有 DROP TABLE"; else fail "T6 校验失败仍执行了 DROP TABLE"; fi
if grep -qF "非 NULL 数不一致" "$OUT"; then pass "T6 命中 NULL 不变量"; else fail "T6 未命中 NULL 不变量"; fi

# ---- T7: 校验通过 -> 只删备份表 ----
reset_log
TEST_PURGE_AUTHORIZED="1"
TEST_FAKE_PSQL_MODE="ok"
run_script --purge-backup --column "$COL" --backup-table "$BACKUP"
RC=$?
expect_rc "T7 校验通过退 0" 0 "$RC"
if grep -qF "DROP TABLE" "$PSQL_LOG"; then pass "T7 执行 DROP TABLE"; else fail "T7 没有 DROP TABLE"; fi
DROP_COUNT=$(grep -cF "DROP TABLE" "$PSQL_LOG")
if [ "$DROP_COUNT" -eq 1 ]; then pass "T7 只执行一次 DROP TABLE"; else fail "T7 DROP TABLE 次数=$DROP_COUNT"; fi
if grep -qF "已删除备份表 $BACKUP" "$OUT"; then pass "T7 删除的是指定备份表"; else fail "T7 删除目标不符"; fi

# ---- T8: purge 计划模式不连接数据库 ----
reset_log
TEST_PURGE_AUTHORIZED=""
TEST_FAKE_PSQL_MODE="ok"
run_script --dry-run --purge-backup --column "$COL" --backup-table "$BACKUP"
RC=$?
expect_rc "T8 purge 计划模式退 0" 0 "$RC"
expect_no_psql "T8 purge 计划模式不调用 psql"
if grep -qF "未连接数据库" "$OUT"; then pass "T8 明确未连接数据库"; else fail "T8 缺少未连接声明"; fi

# ---- T9: 静态面 ----
: > "$OUT"
if grep -Eq '(^|[^[:alnum:]_])eval([^[:alnum:]_]|$)' "$SCRIPT"; then
  fail "T9 脚本仍含 eval"
else
  pass "T9 脚本不含 eval"
fi
if ! grep -qF "DROP COLUMN" "$SCRIPT"; then pass "T9 脚本不含 DROP COLUMN"; else fail "T9 脚本仍含 DROP COLUMN"; fi
if ! grep -qF "RENAME COLUMN" "$SCRIPT"; then pass "T9 脚本不含 RENAME COLUMN"; else fail "T9 脚本仍含 RENAME COLUMN"; fi

# ---- T10: PG 环境变量非法字符 ----
reset_log
TEST_PURGE_AUTHORIZED="1"
TEST_FAKE_PSQL_MODE="ok"
TEST_PGHOST="127.0.0.1;echo pwned"
run_script --purge-backup --column "$COL" --backup-table "$BACKUP"
RC=$?
expect_rc_nonzero "T10 非法 PGHOST 退非 0" "$RC"
expect_no_psql "T10 非法 PGHOST 不调用 psql"
if grep -qF "PGHOST 含不允许的字符" "$OUT"; then pass "T10 命中 PGHOST 校验"; else fail "T10 未命中 PGHOST 校验"; fi

# ---- T11: 备份表不足 30 天 -> 不删 ----
reset_log
TEST_PURGE_AUTHORIZED="1"
TEST_FAKE_PSQL_MODE="young"
TEST_PGHOST="127.0.0.1"
run_script --purge-backup --column "$COL" --backup-table "$BACKUP"
RC=$?
expect_rc_nonzero "T11 备份不足 30 天退非 0" "$RC"
if [ -s "$PSQL_LOG" ]; then pass "T11 确实执行了只读校验"; else fail "T11 没有执行校验"; fi
if ! grep -qF "DROP TABLE" "$PSQL_LOG"; then pass "T11 灰度期未满时没有 DROP TABLE"; else fail "T11 灰度期未满仍执行了 DROP TABLE"; fi
if grep -qF "不足 30 天" "$OUT"; then pass "T11 命中 30 天灰度期校验"; else fail "T11 未命中 30 天灰度期校验"; fi

echo "----------------------------------------"
printf 'PASS=%d FAIL=%d\n' "$PASS" "$FAIL"
if [ "$FAIL" -ne 0 ]; then
  exit 1
fi
echo "ALL TESTS PASSED"
