#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

REPO_ROOT="$SCRIPT_DIR/.."
WORKSPACE_ROOT="$SCRIPT_DIR/../.."
if [[ -d "$WORKSPACE_ROOT/hivemtk/user-server" ]]; then
  PROJECT_ROOT="$(cd "$WORKSPACE_ROOT" && pwd)"
  USER_SERVER="$PROJECT_ROOT/hivemtk/user-server"
  MIGRATION="$PROJECT_ROOT/hivemtk/migrations/047_pg_enums.sql"
else
  PROJECT_ROOT="$(cd "$WORKSPACE_ROOT" && pwd)"
  REPO="$(cd "$REPO_ROOT" && pwd)"
  USER_SERVER="$REPO/user-server"
  MIGRATION="$REPO/migrations/047_pg_enums.sql"
fi

ERRORS=0
WARNS=0

log_pass() { printf '\033[0;32m✅ %s\033[0m\n' "$1"; }
log_fail() { printf '\033[0;31m❌ %s\033[0m\n' "$1"; ERRORS=$((ERRORS + 1)); }
log_warn() { printf '\033[1;33m⚠️  %s\033[0m\n' "$1"; WARNS=$((WARNS + 1)); }

if [[ ! -d "$USER_SERVER" ]]; then
  log_fail "Go 源码目录不存在: $USER_SERVER"
  exit 1
fi
if [[ ! -f "$MIGRATION" ]]; then
  log_fail "迁移文件不存在: $MIGRATION"
  exit 1
fi

extract_sql_enum() {
  local enum_name="$1"
  {
    awk -v en="$enum_name" '
      $0 ~ ("CREATE TYPE " en " AS ENUM") { capture = 1; next }
      capture && /\);/ { capture = 0 }
      capture { print }
    ' "$MIGRATION" \
      | grep -oE "'[^']+'" \
      | tr -d "'" \
      | LC_ALL=C sort -u
  } || true
}

extract_go_constants() {
  local dir="$1" prefix="$2"
  {
    grep -rhoE "${prefix}[A-Za-z0-9_]+[[:space:]]+${prefix}[[:space:]]*=[[:space:]]*\"[^\"]+\"" "$dir" 2>/dev/null \
      | sed -E 's/.*"([^"]+)".*/\1/' \
      | LC_ALL=C sort -u
  } || true
}

check_pair() {
  local enum_name="$1" go_dir="$2" go_prefix="$3" known_gap="${4:-no}"

  local sql_vals
  sql_vals="$(extract_sql_enum "$enum_name")"
  if [[ -z "$sql_vals" ]]; then
    log_fail "[$enum_name] 无法从迁移文件解析出枚举值域（解析逻辑或文件格式已变更）"
    return
  fi

  local go_vals
  go_vals="$(extract_go_constants "$go_dir" "$go_prefix")"
  if [[ -z "$go_vals" ]]; then
    if [[ "$known_gap" == "yes" ]]; then
      log_warn "[$enum_name] Go 侧无 ${go_prefix}Xxx 常量绑定（已知缺口，见迁移文件第 3 节说明）"
    else
      log_fail "[$enum_name] 在 $go_dir 中未解析到 ${go_prefix}Xxx 常量——检查可能失效，或常量已被重命名"
    fi
    return
  fi

  local only_go only_sql
  only_go="$(comm -23 <(printf '%s\n' "$go_vals") <(printf '%s\n' "$sql_vals"))"
  only_sql="$(comm -13 <(printf '%s\n' "$go_vals") <(printf '%s\n' "$sql_vals"))"

  if [[ -n "$only_go" ]]; then
    log_fail "[$enum_name] Go 常量存在但 ENUM 值域缺失（VARCHAR→ENUM 强转会失败）："
    printf '%s\n' "$only_go" | sed 's/^/      - /'
  fi

  if [[ -n "$only_sql" ]]; then
    log_warn "[$enum_name] ENUM 值域比 Go 常量多出以下值（应为历史/种子数据，需在迁移中注明）："
    printf '%s\n' "$only_sql" | sed 's/^/      - /'
  fi

  if [[ -z "$only_go" && -z "$only_sql" ]]; then
    log_pass "[$enum_name] 与 ${go_prefix}Xxx 完全一致（$(printf '%s\n' "$sql_vals" | wc -l | tr -d ' ') 值）"
  fi
}

check_retired_unified_messages() {
  local err_before="$ERRORS"
  local retirement="${MIGRATION%/*}/111_drop_unified_messages.sql"
  if [[ ! -f "$retirement" ]] || ! grep -Eq '^[[:space:]]*DROP[[:space:]]+TABLE[[:space:]]+IF[[:space:]]+EXISTS[[:space:]]+unified_messages[[:space:]]*;' "$retirement"; then
    log_fail "[retired_unified_messages] 缺少 unified_messages 退役迁移或 DROP TABLE 声明"
  fi

  local model_refs
  model_refs="$(
    find "$USER_SERVER/internal/model" -type f -name '*.go' ! -name '*_test.go' \
      -exec grep -nEH '(^|[^[:alnum:]_])(UnifiedMessage|MessageStatus)([^[:alnum:]_]|$)|"unified_messages"' {} + || true
  )"
  if [[ -n "$model_refs" ]]; then
    log_fail "[retired_unified_messages] 已退役模型、表名或 MessageStatus 类型重新出现在生产模型中"
    printf '%s\n' "$model_refs" | sed 's/^/      /'
  fi

  if [[ "$ERRORS" -eq "$err_before" ]]; then
    log_pass "[retired_unified_messages] 退役迁移保留，生产模型无 UnifiedMessage 或 MessageStatus 绑定"
  fi
}

check_retired_platform_type_enum() {
  local err_before="$ERRORS"
  local cleanup="$USER_SERVER/internal/migration/migrations/v3_204_0_channel_brand_cleanup_migration.go"
  local drop_migration="$USER_SERVER/internal/migration/migrations/v3_205_0_legacy_brand_schema_drop_migration.go"
  if ! grep -Eq '^[[:space:]]*CREATE TYPE platform_type_enum AS ENUM' "$MIGRATION"; then
    log_fail "[retired_platform_type_enum] 047 历史迁移缺少 platform_type_enum 定义"
  fi
  if [[ ! -f "$cleanup" ]] || ! grep -q '"channel_type_enum"' "$cleanup" || ! grep -q '"platform_type_enum"' "$cleanup"; then
    log_fail "[retired_platform_type_enum] v3.204.0 清理迁移缺少 channel_type_enum/platform_type_enum 声明"
  fi
  if [[ ! -f "$drop_migration" ]] || ! grep -q 'channelLegacyEnumTypes' "$drop_migration" || ! grep -q 'DROP TYPE IF EXISTS' "$drop_migration"; then
    log_fail "[retired_platform_type_enum] v3.205.0 丢弃迁移缺少遗留枚举 DROP TYPE 声明"
  fi

  local model_refs
  model_refs="$(
    find "$USER_SERVER/internal/model" -type f -name '*.go' ! -name '*_test.go' \
      -exec grep -nEH '(^|[^[:alnum:]_])(ChannelType|platform_type_enum|channel_type_enum)([^[:alnum:]_]|$)' {} + || true
  )"
  if [[ -n "$model_refs" ]]; then
    log_fail "[retired_platform_type_enum] 已退役的 ChannelType 或旧平台枚举重新出现在生产模型中"
    printf '%s\n' "$model_refs" | sed 's/^/      /'
  fi

  if [[ "$ERRORS" -eq "$err_before" ]]; then
    log_pass "[retired_platform_type_enum] 历史枚举退役迁移保留，生产模型无 ChannelType 或旧平台枚举绑定"
  fi
}

INTENT_SRC="$USER_SERVER/internal/service/intent_recognition.go"

INTENT_NON_LEXICON="IntentClarify IntentUnknown"
INTENT_NON_LEXICON_MAX=2

intent_const_block() {
  {
    awk '/IntentType 销售意图类型常量/{ cap = 1; next }
         cap && /^\)/ { cap = 0 }
         cap { print }' "$INTENT_SRC"
  } || true
}

intent_value_consts() {
  {
    intent_const_block \
      | grep -oE 'Intent[A-Za-z0-9_]+[[:space:]]*=[[:space:]]*"[^"]+"' \
      | sed -E 's/^([A-Za-z0-9_]+)[[:space:]]*=.*$/\1/' \
      | LC_ALL=C sort -u
  } || true
}

intent_alias_pairs() {
  {
    intent_const_block \
      | grep -E '^[[:space:]]*Intent[A-Za-z0-9_]+[[:space:]]*=[[:space:]]*Intent[A-Za-z0-9_]+[[:space:]]*$' \
      | sed -E 's/^[[:space:]]*//; s/[[:space:]]*=[[:space:]]*/ /; s/[[:space:]]*$//'
  } || true
}

intent_lexicon_types() {
  {
    grep -E '^[[:space:]]*Type:[[:space:]]*Intent[A-Za-z0-9_]+,' "$INTENT_SRC" \
      | sed -E 's/.*Type:[[:space:]]*(Intent[A-Za-z0-9_]+),.*$/\1/' \
      | LC_ALL=C sort -u
  } || true
}

intent_produced_in_source() {
  { grep -Eq "IntentType:[[:space:]]*$1[,[:space:]]" "$INTENT_SRC"; } || return 1
}

check_intent_dictionary() {
  local err_before="$ERRORS"
  if [[ ! -f "$INTENT_SRC" ]]; then
    log_fail "[intent_dict] 源文件不存在: $INTENT_SRC"
    return
  fi

  local consts pairs types declared
  consts="$(intent_value_consts)"
  pairs="$(intent_alias_pairs)"
  types="$(intent_lexicon_types)"

  if [[ -z "$consts" ]]; then
    log_fail "[intent_dict] 未解析到任何 IntentXxx 字符串值常量——检查可能失效（const 块形状或注释锚点变了）"
    return
  fi
  if [[ -z "$types" ]]; then
    log_fail "[intent_dict] 未解析到任何 DefaultIntents 词条 Type——检查可能失效（词条行形状变了）"
    return
  fi

  declared="$(printf '%s\n%s\n' "$consts" "$(printf '%s\n' "$pairs" | awk 'NF==2 {print $1}')" \
    | grep -E '^Intent[A-Za-z0-9_]+$' | LC_ALL=C sort -u)"

  local exempt missing
  exempt="$(printf '%s\n' "$INTENT_NON_LEXICON" | tr ' ' '\n' | LC_ALL=C sort -u)"
  local exempt_n
  exempt_n="$(printf '%s\n' "$exempt" | grep -c . )"
  if [[ "$exempt_n" -gt "$INTENT_NON_LEXICON_MAX" ]]; then
    log_fail "[intent_dict] 非词条产出豁免已达 ${exempt_n} 项，超过上界 ${INTENT_NON_LEXICON_MAX}——新增意图应配词条，别往豁免名单里塞"
  fi

  missing="$(comm -23 <(printf '%s\n' "$consts") <(printf '%s\n' "$types"))"
  missing="$(comm -23 <(printf '%s\n' "$missing") <(printf '%s\n' "$exempt"))"
  if [[ -n "$missing" ]]; then
    log_fail "[intent_dict] 常量存在但无词条（规则层永远产不出该意图）："
    printf '%s\n' "$missing" | sed 's/^/      - /'
  fi

  local extra
  extra="$(comm -13 <(printf '%s\n' "$declared") <(printf '%s\n' "$types"))"
  if [[ -n "$extra" ]]; then
    log_fail "[intent_dict] 词条 Type 引用了未声明的常量（改名或拼错）："
    printf '%s\n' "$extra" | sed 's/^/      - /'
  fi

  local name
  for name in $INTENT_NON_LEXICON; do
    if ! printf '%s\n' "$consts" | grep -Fxq "$name"; then
      log_fail "[intent_dict] 豁免项 $name 已不在常量表里——请从 INTENT_NON_LEXICON 删除，留着会掩盖同名常量的重新丢失"
      continue
    fi
    if printf '%s\n' "$types" | grep -Fxq "$name"; then
      log_fail "[intent_dict] 豁免项 $name 现在已有词条——豁免过期，请从 INTENT_NON_LEXICON 删除，否则日后删词条不会红"
      continue
    fi
    if ! intent_produced_in_source "$name"; then
      log_fail "[intent_dict] 豁免项 $name 在源码里没有任何 IntentType 产出点——它既无词条也不会被产出，属死常量"
    fi
  done

  if [[ -n "$pairs" ]]; then
    local src dst
    while read -r src dst; do
      [[ -z "${src:-}" || -z "${dst:-}" ]] && continue
      if ! printf '%s\n' "$consts" | grep -Fxq "$dst"; then
        log_fail "[intent_dict] 归并别名 $src 指向未声明的常量 $dst"
        continue
      fi
      if ! printf '%s\n' "$types" | grep -Fxq "$dst"; then
        log_fail "[intent_dict] 归并别名 $src → ${dst}，但 $dst 无词条：归并后仍然产不出该意图"
      fi
    done <<< "$pairs"
  fi

  local vals val_dups
  vals="$(intent_const_block | grep -oE '"[^"]+"' | LC_ALL=C sort)"
  val_dups="$(printf '%s\n' "$vals" | LC_ALL=C uniq -d)"
  if [[ -n "$val_dups" ]]; then
    log_fail "[intent_dict] 字符串值常量出现重复值（词条覆盖会顶包）："
    printf '%s\n' "$val_dups" | sed 's/^/      - /'
  fi

  if [[ "$ERRORS" -eq "$err_before" ]]; then
    log_pass "[intent_dict] $(printf '%s\n' "$consts" | grep -c .) 个意图常量 / $(printf '%s\n' "$types" | grep -c .) 个词条 Type，覆盖完整（豁免 ${exempt_n} 项）"
  fi
}

echo "============================================================"
echo "  ENUM 一致性检查（OPT-DB-08 配套）"
echo "============================================================"
echo "静态检查：047 SQL 设计稿与当前模型；不连接数据库或证明 ENUM 已部署"
echo "迁移文件 : ${MIGRATION#"$(cd "$SCRIPT_DIR/.." && pwd)"/}"
echo "Go 源码  : ${USER_SERVER#"$(cd "$SCRIPT_DIR/.." && pwd)"/}"
echo ""

echo "[1/6] platform_type_enum 退役契约"
check_retired_platform_type_enum

echo ""
echo "[2/6] intent_major_enum ↔ IntentMajorXxx"
check_pair "intent_major_enum" "$USER_SERVER/internal/service" "IntentMajor" "yes"

echo ""
echo "[3/6] unified_messages 退役契约"
check_retired_unified_messages

echo ""
echo "[4/6] embed_status_enum ↔ EmbedStatusXxx"
check_pair "embed_status_enum" "$USER_SERVER/internal/model" "EmbedStatus"

echo ""
echo "[5/6] source_type_enum ↔ SourceTypeXxx"
check_pair "source_type_enum" "$USER_SERVER/internal/model" "SourceType"

echo ""
echo "[6/6] IntentXxx 常量 ↔ DefaultIntents 词条 Type"
check_intent_dictionary

echo ""
echo "============================================================"
if [[ "$ERRORS" -gt 0 ]]; then
  printf '\033[0;31m❌ ENUM 一致性检查失败：%d 个错误\033[0m\n' "$ERRORS"
  echo "   值域不一致会导致 AutoMigrate 的 VARCHAR→ENUM 强转失败并使应用启动 panic。"
  exit 1
fi
if [[ "$WARNS" -gt 0 ]]; then
  printf '\033[1;33m⚠️  ENUM 一致性检查通过（%d 个警告）\033[0m\n' "$WARNS"
else
  printf '\033[0;32m✅ ENUM 一致性检查完全通过\033[0m\n'
fi
exit 0
