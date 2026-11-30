#!/usr/bin/env bash
# =============================================================================
# rotate-field-encryption.sh — FEK 字段加密密钥轮换: 计划输出 + 备份清理
# 配套策略: docs/operations/secret_rotation.md §4.3
# 创建日期: 2026-08-16
# 安全整改: 2026-11-30 T-P0-0022 / F-S168-01
#
# 当前状态（重要）:
#   1) 本脚本是 PLAN-ONLY: 默认只打印步骤和示例命令, 不连接数据库, 不改任何数据。
#   2) --execute 被显式禁用并退非 0: 仓内还没有接线并验证过的批量重加密工具。
#      在重加密 100% 完成且行数/NULL 不变量校验通过之前修改、删除或重命名加密列,
#      会把活密文替换成全 NULL, 同一轮还会删掉唯一备份。本脚本不会这样做。
#   3) 唯一会写库的模式是单独的 --purge-backup: 清理 T+30d 的备份表。
#      需要 PURGE_AUTHORIZED=1, 并先通过表名/列形状/行数/NULL 不变量校验;
#      不在计划模式或同一轮里顺带执行。
#
# 用法:
#   bash rotate-field-encryption.sh --column customer.phone_encrypted
#       # 计划模式 (默认 dry-run, 不连接数据库)
#   bash rotate-field-encryption.sh --list
#       # 列出脚本内置的 FEK 列清单 (历史示例, 使用前须与当前 schema 核对)
#   bash rotate-field-encryption.sh --purge-backup \
#        --column customer.phone_encrypted \
#        --backup-table customer_fek_backup_20260101_000000
#       # 实际清理备份表 (需 PURGE_AUTHORIZED=1; 校验失败即退非 0 且不删)
#   bash rotate-field-encryption.sh --dry-run --purge-backup ...
#       # 只打印清理模式会做的校验, 不连接数据库
#
# 环境变量:
#   PG* (PGHOST/PGUSER/PGPASSWORD/PGDATABASE) — 仅 --purge-backup 实际执行时读取
#   PURGE_AUTHORIZED=1 — --purge-backup 的显式授权
# =============================================================================

set -euo pipefail

# ---- 颜色 ----
if [ -t 1 ]; then C_INFO=$'\033[36m'; C_OK=$'\033[32m'; C_WARN=$'\033[33m'; C_FAIL=$'\033[31m'; C_RST=$'\033[0m'
else C_INFO=""; C_OK=""; C_WARN=""; C_FAIL=""; C_RST=""
fi
log()  { echo "${C_INFO}[INFO]${C_RST}  $*"; }
ok()   { echo "${C_OK}[OK]${C_RST}    $*"; }
warn() { echo "${C_WARN}[WARN]${C_RST}  $*"; }
fail() { echo "${C_FAIL}[FAIL]${C_RST}  $*"; }

# ---- 参数解析 ----
DRY_RUN=true
DRY_RUN_EXPLICIT=false
COLUMN=""
LIST_ONLY=false
PURGE_BACKUP=false
BACKUP_TABLE=""
EXECUTE_REQUESTED=false

while [[ $# -gt 0 ]]; do
  case "$1" in
    --dry-run) DRY_RUN=true; DRY_RUN_EXPLICIT=true; shift ;;
    --execute) EXECUTE_REQUESTED=true; shift ;;
    --column)
      [ $# -ge 2 ] || { fail "--column 需要一个值"; exit 2; }
      COLUMN="$2"; shift 2 ;;
    --backup-table)
      [ $# -ge 2 ] || { fail "--backup-table 需要一个值"; exit 2; }
      BACKUP_TABLE="$2"; shift 2 ;;
    --purge-backup) PURGE_BACKUP=true; shift ;;
    --list)         LIST_ONLY=true; shift ;;
    -h|--help)
      sed -n '2,32p' "$0"
      exit 0
      ;;
    *) fail "Unknown arg: $1"; exit 1 ;;
  esac
done

# --execute 在参数解析后立即拒绝, 不读取任何环境变量、不调用 psql。
if [ "$EXECUTE_REQUESTED" = true ]; then
  fail "--execute 已禁用 (T-P0-0022): 本脚本没有可用的批量重加密实现。"
  fail "在重加密工具接线并通过行数/NULL 不变量验证前, 执行切换会丢密文。"
  fail "本脚本只做计划输出; 备份清理请用独立的 --purge-backup 模式。"
  exit 2
fi

# --purge-backup 是显式的破坏性模式: 未同时给 --dry-run 时按实际清理处理。
if [ "$PURGE_BACKUP" = true ] && [ "$DRY_RUN_EXPLICIT" = false ]; then
  DRY_RUN=false
fi

# ---- 列出所有 FEK 加密列 ----
# 注意: 以下名单来自 2026-08 的历史骨架, 尚未与当前 user-server schema 核对。
# 在真正的重加密工具接线前, 本脚本不会用它们执行任何写操作。
FEK_COLUMNS=(
  "customer.phone_encrypted"
  "customer.email_encrypted"
  "payment.bank_account_encrypted"
  "merchant.api_secret_encrypted"
)

if [ "$PURGE_BACKUP" = true ]; then
  MODE_LABEL=$([ "$DRY_RUN" = true ] && echo "PURGE-DRY-RUN" || echo "PURGE")
else
  MODE_LABEL="PLAN"
fi

echo "============================================================"
echo "  FEK 字段加密密钥轮换 (OPT-SEC-EXT-1)"
echo "  模式: $MODE_LABEL"
echo "============================================================"
echo ""

if [ "$LIST_ONLY" = true ]; then
  log "FEK 加密列清单 (历史示例, 使用前须与当前 schema 核对):"
  for col in "${FEK_COLUMNS[@]}"; do
    echo "  - $col"
  done
  exit 0
fi

# ---- 校验列名 ----
if [ -z "$COLUMN" ]; then
  fail "必须指定 --column (e.g. --column customer.phone_encrypted)"
  exit 1
fi

VALID=false
for c in "${FEK_COLUMNS[@]}"; do
  if [ "$c" = "$COLUMN" ]; then VALID=true; break; fi
done
if [ "$VALID" = false ]; then
  fail "列 $COLUMN 不在白名单, 拒绝执行"
  exit 1
fi

# 解析 table/column (白名单已保证恰好两段: <table>.<column>, 表名走 search_path)
TABLE=$(printf '%s' "$COLUMN" | cut -d. -f1)
COL=$(printf '%s' "$COLUMN" | cut -d. -f2)

echo "  目标: $TABLE.$COL"
echo ""

# ---- PG 连接参数的 argv 安全校验 ----
# 本脚本不再把命令拼成字符串交给 shell 重新求值; psql 一律用 argv 数组调用。
# 这里仍拒绝空白/控制符/前导 "-" 等形状, 避免连接参数变成选项或注入面。
validate_pg_env() {
  [ -n "${PGHOST:-}" ]     || { fail "Must export PGHOST"; exit 2; }
  [ -n "${PGUSER:-}" ]     || { fail "Must export PGUSER"; exit 2; }
  [ -n "${PGPASSWORD:-}" ] || { fail "Must export PGPASSWORD"; exit 2; }
  [ -n "${PGDATABASE:-}" ] || { fail "Must export PGDATABASE"; exit 2; }

  case "$PGHOST" in
    *[!A-Za-z0-9._:/@%-]*) fail "PGHOST 含不允许的字符: 仅允许字母数字和 . _ : / @ % -"; exit 2 ;;
  esac
  case "$PGUSER" in
    *[!A-Za-z0-9_.-]*) fail "PGUSER 含不允许的字符: 仅允许字母数字和 . _ -"; exit 2 ;;
  esac
  case "$PGDATABASE" in
    *[!A-Za-z0-9_.-]*) fail "PGDATABASE 含不允许的字符: 仅允许字母数字和 . _ -"; exit 2 ;;
  esac
}

psql_exec() {
  psql -X -v ON_ERROR_STOP=1 -h "$PGHOST" -U "$PGUSER" -d "$PGDATABASE" "$@"
}

psql_value() {
  psql_exec -tA -c "$1"
}

# ---- 备份清理模式 (唯一的写库路径) ----
purge_backup() {
  # 备份表名必须由本脚本的命名规则生成: <table>_fek_backup_YYYYMMDD_HHMMSS
  case "$BACKUP_TABLE" in
    "${TABLE}_fek_backup_"[0-9][0-9][0-9][0-9][0-9][0-9][0-9][0-9]"_"[0-9][0-9][0-9][0-9][0-9][0-9]) ;;
    *)
      fail "备份表名不合规: 期望 ${TABLE}_fek_backup_YYYYMMDD_HHMMSS, 实际 '$BACKUP_TABLE'"
      exit 2
      ;;
  esac

  if [ "$DRY_RUN" = true ]; then
    log "PURGE-DRY-RUN: 不会连接数据库, 仅列出实际清理前的校验:"
    echo "  1) 备份表名形如 ${TABLE}_fek_backup_YYYYMMDD_HHMMSS"
    echo "  2) 备份表时间戳距今 >= 30 天 (T+30d 灰度期)"
    echo "  3) 备份表存在, 且恰好只有 id 和 $COL 两列"
    echo "  4) 线上表与备份表总行数一致"
    echo "  5) 线上非 NULL 行数 == 备份非 NULL 行数"
    echo "  6) 不存在「备份有密文、线上为 NULL」的行"
    echo "  7) 不存在 id 集合差异"
    ok "未连接数据库, 未执行任何 SQL"
    return 0
  fi

  if [ "${PURGE_AUTHORIZED:-}" != "1" ]; then
    fail "拒绝清理: 需要显式授权 PURGE_AUTHORIZED=1"
    exit 2
  fi

  validate_pg_env

  log "校验 1/4: 备份表已过 30 天灰度期"
  local backup_ts backup_age_ok
  backup_ts="${BACKUP_TABLE##*_fek_backup_}"
  backup_age_ok=$(psql_value "SELECT (to_timestamp('$backup_ts', 'YYYYMMDD_HH24MISS') <= now() - interval '30 days')::text;")
  if [ "$backup_age_ok" != "t" ]; then
    fail "备份表 $BACKUP_TABLE 不足 30 天, 拒绝清理 (T+30d 灰度期未满)"
    exit 1
  fi

  log "校验 2/4: 备份表存在"
  local exists
  exists=$(psql_value "SELECT to_regclass('$BACKUP_TABLE') IS NOT NULL;")
  if [ "$exists" != "t" ]; then
    fail "备份表 $BACKUP_TABLE 不存在 (或不在 search_path 中), 拒绝清理"
    exit 1
  fi

  log "校验 3/4: 备份表列形状"
  local shape
  shape=$(psql_value "SELECT (count(*) = 2 AND bool_and(column_name IN ('id', '$COL')))::text FROM information_schema.columns WHERE table_schema = ANY (current_schemas(false)) AND table_name = '$BACKUP_TABLE';")
  if [ "$shape" != "t" ]; then
    fail "备份表 $BACKUP_TABLE 不是预期的 (id, $COL) 两列形状, 拒绝清理"
    exit 1
  fi

  log "校验 4/4: 行数与 NULL 不变量"
  local counts
  counts=$(psql_value "SELECT (SELECT count(*) FROM \"$TABLE\")::text || '|' || (SELECT count(*) FROM \"$TABLE\" WHERE \"$COL\" IS NOT NULL)::text || '|' || (SELECT count(*) FROM \"$BACKUP_TABLE\")::text || '|' || (SELECT count(*) FROM \"$BACKUP_TABLE\" WHERE \"$COL\" IS NOT NULL)::text || '|' || (SELECT count(*) FROM \"$BACKUP_TABLE\" b JOIN \"$TABLE\" l ON l.id = b.id WHERE b.\"$COL\" IS NOT NULL AND l.\"$COL\" IS NULL)::text || '|' || (SELECT count(*) FROM \"$BACKUP_TABLE\" b FULL JOIN \"$TABLE\" l ON l.id = b.id WHERE b.id IS NULL OR l.id IS NULL)::text;")
  if [ -z "$counts" ]; then
    fail "无法取得行数校验结果, 拒绝清理"
    exit 1
  fi

  local live_total live_nonnull backup_total backup_nonnull null_regressions id_mismatch
  IFS='|' read -r live_total live_nonnull backup_total backup_nonnull null_regressions id_mismatch <<< "$counts"
  for n in "$live_total" "$live_nonnull" "$backup_total" "$backup_nonnull" "$null_regressions" "$id_mismatch"; do
    case "$n" in
      ''|*[!0-9]*) fail "无法解析行数校验结果: '$counts'"; exit 1 ;;
    esac
  done

  if [ "$live_total" != "$backup_total" ]; then
    fail "行数不一致: 线上=$live_total 备份=$backup_total, 拒绝清理"
    exit 1
  fi
  if [ "$live_nonnull" != "$backup_nonnull" ]; then
    fail "非 NULL 数不一致: 线上=$live_nonnull 备份=$backup_nonnull, 拒绝清理"
    exit 1
  fi
  if [ "$null_regressions" != "0" ]; then
    fail "发现 $null_regressions 行「备份有密文、线上为 NULL」, 拒绝清理"
    exit 1
  fi
  if [ "$id_mismatch" != "0" ]; then
    fail "发现 $id_mismatch 行 id 集合差异, 拒绝清理"
    exit 1
  fi
  if [ "$backup_nonnull" = "0" ]; then
    warn "备份表目标列全为 NULL; 若线上也全为 NULL, 删除不会丢密文"
  fi

  log "全部校验通过 (rows=$live_total nonnull=$live_nonnull)"
  log "清理备份表 $BACKUP_TABLE"
  psql_exec -c "DROP TABLE \"$BACKUP_TABLE\";"
  ok "已删除备份表 $BACKUP_TABLE"
}

if [ "$PURGE_BACKUP" = true ]; then
  purge_backup
  exit 0
fi

# ---- 以下是纯计划输出 (不连接数据库, 不执行任何 SQL) ----
plan_cmd() {
  printf '  [DRY-RUN]'
  printf ' %q' "$@"
  printf '\n'
}

# ---- 步骤 1: 检查应用 FEK 状态 ----
log "步骤 1/7: 检查应用层 FEK 双密钥配置"
warn "应用层应同时支持 FEK_OLD 和 FEK_NEW, 由 ConfigMap / Secret 控制"
warn "本脚本假设应用层已是双密钥模式 (verify 双密钥, encrypt 用 NEW)"

# ---- 步骤 2: 备份原加密列 ----
log "步骤 2/7: 备份原加密列 (计划)"
BACKUP_TABLE="${TABLE}_fek_backup_$(date +%Y%m%d_%H%M%S)"
warn "计划备份表名: $BACKUP_TABLE"
plan_cmd psql -h "${PGHOST:-<unset>}" -U "${PGUSER:-<unset>}" -d "${PGDATABASE:-<unset>}" -c "CREATE TABLE $BACKUP_TABLE AS SELECT id, $COL FROM $TABLE;"

# ---- 步骤 3: 添加新加密列 ----
log "步骤 3/7: 添加 ${COL}_new 列 (双 FEK 灰度期, 计划)"
plan_cmd psql -h "${PGHOST:-<unset>}" -U "${PGUSER:-<unset>}" -d "${PGDATABASE:-<unset>}" -c "ALTER TABLE $TABLE ADD COLUMN ${COL}_new BYTEA;"

# ---- 步骤 4: 应用层批量重加密 (脱机工具) ----
log "步骤 4/7: 应用层批量重加密 (estimate row count first)"
log "  4.1 估算行数:"
plan_cmd psql -h "${PGHOST:-<unset>}" -U "${PGUSER:-<unset>}" -d "${PGDATABASE:-<unset>}" -tAc "SELECT count(*) FROM $TABLE WHERE $COL IS NOT NULL;"

log "  4.2 重加密 (Go/Java 脚本, 分批 1000 行/批, 防长事务):"
warn "  仓内目前没有接线并验证过的重加密工具, 因此本步骤只有示例, 不执行。"
warn "  示例形状:"
warn "    psql -tAc 'SELECT id, $COL FROM $TABLE WHERE $COL IS NOT NULL AND ${COL}_new IS NULL LIMIT 1000;' \\"
warn "      | xargs -I {} go run ./cmd/reencrypt --id={} --col=$COL --old=\$FEK_OLD --new=\$FEK_NEW"

# ---- 步骤 5: 校验重加密进度 ----
log "步骤 5/7: 校验 100% 重加密"
plan_cmd psql -h "${PGHOST:-<unset>}" -U "${PGUSER:-<unset>}" -d "${PGDATABASE:-<unset>}" -tAc "SELECT count(*) FROM $TABLE WHERE $COL IS NOT NULL AND ${COL}_new IS NULL;"
warn "输出应 = 0, 否则继续步骤 4"

# ---- 步骤 6: 原子切换 (不在本脚本内实现) ----
log "步骤 6/7: 安全切换 (本脚本不执行)"
warn "本脚本不会修改、删除或重命名任何列。"
warn "切换必须由经过验证的重加密工具在以下条件后单独执行:"
warn "  a) 步骤 5 的未重加密行数 = 0; b) 独立备份已验证可恢复; c) DBA + SRE 双人审批。"

# ---- 步骤 7: 灰度期 30d 后清理 ----
log "步骤 7/7: 灰度期 30d 后的备份清理 (独立模式)"
warn "  T+30d: 应用层移除 FEK_OLD 环境变量"
warn "  不要在轮换同一轮里清理备份。T+30d 后单独执行:"
warn "    PURGE_AUTHORIZED=1 bash $0 --purge-backup --column $COLUMN --backup-table <备份表>"

echo ""
echo "============================================================"
ok "FEK 轮换计划输出完成 (模式: PLAN)"
echo "  - 列: $COLUMN"
echo "  - 计划备份表: $BACKUP_TABLE (仅打印, 未创建)"
echo "  - 灰度期: 30 天 (应用层 FEK_OLD + FEK_NEW)"
echo "  - 清理: T+30d 用 --purge-backup 单独执行"
echo "============================================================"
