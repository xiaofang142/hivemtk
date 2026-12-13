#!/usr/bin/env bash

set -e

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
PROJECT_ROOT="$(cd "$REPO_ROOT/.." && pwd)"
PLATFORM_ROOT="$PROJECT_ROOT/hivemtk-platform"

# shellcheck source=lib/feature-doc-sections.sh
source "$SCRIPT_DIR/lib/feature-doc-sections.sh"

RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m'

ERRORS=0
WARNINGS=0
STRICT="${1:-}"

log_pass() { echo -e "${GREEN}✅ $1${NC}"; }
log_fail() { echo -e "${RED}❌ $1${NC}"; ERRORS=$((ERRORS+1)); }
log_warn() { echo -e "${YELLOW}⚠️  $1${NC}"; WARNINGS=$((WARNINGS+1)); }

if [ ! -f "$REPO_ROOT/deploy/deploy-api.sh" ]; then
  echo -e "${RED}❌ 未找到 $REPO_ROOT/deploy/deploy-api.sh，请从用户端仓库运行检查${NC}" >&2
  exit 2
fi

echo "============================================================"
echo "  文档一致性检查（OPT-DOC-15）"
echo "  项目根: $PROJECT_ROOT"
echo "  模式: ${STRICT:-normal}"
echo "============================================================"
echo ""

echo "[1/6] 文档索引引用检查..."

MARKETING_INDEX="$REPO_ROOT/docs/marketing-features/README.md"
PLATFORM_INDEX="$PLATFORM_ROOT/docs/INDEX.md"
for index_path in "$MARKETING_INDEX" "$REPO_ROOT/docs/INDEX.md" "$PLATFORM_INDEX"; do
  [ -f "$index_path" ] || continue
  MISSING=0
  while IFS= read -r ref; do
    [[ "$ref" =~ ^[[:alpha:]][[:alnum:]+.-]*:|^/ ]] && continue
    if [ ! -f "${index_path%/*}/$ref" ]; then
      log_fail "$index_path 引用了不存在的文件 $ref"
      MISSING=$((MISSING+1))
    fi
  done < <(grep -oE '\[[^]]+\]\([^[:space:]()]+\.md(#[^[:space:]()]*)?\)' "$index_path" \
    | sed -E 's/.*\(([^)#]+)(#[^)]*)?\)/\1/' | sort -u)
  if [ $MISSING -eq 0 ]; then
    log_pass "$index_path 的本地 Markdown 引用有效"
  fi
done

echo ""
echo "[2/6] ADR 编号连续性..."

ADR_DIR="$REPO_ROOT/docs/architecture/adr"
if [ -d "$ADR_DIR" ]; then
  VOIDED=""
  if [ -f "$ADR_DIR/README.md" ]; then
    VOIDED=$(grep -oE '\|[[:space:]]*ADR-0*[0-9]+[[:space:]]*\|[[:space:]]*(❌[[:space:]]*)?(已删除|作废)' "$ADR_DIR/README.md" \
             | grep -oE 'ADR-0*[0-9]+' | sed -E 's/ADR-0*//' | tr '\n' ' ' || true)
  fi
  is_voided() { case " $VOIDED " in *" $1 "*) return 0 ;; *) return 1 ;; esac; }

  ADR_FILES=$(ls "$ADR_DIR"/ADR-*.md 2>/dev/null | sort || true)
  if [ -n "$ADR_FILES" ]; then
    NUMBERS=$(echo "$ADR_FILES" | sed -E 's/.*ADR-0*([0-9]+).*/\1/' | sort -n)
    PREV=0
    GAPS=0
    for n in $NUMBERS; do
      if [ "$PREV" -ne 0 ] && [ "$n" -ne "$((PREV+1))" ]; then
        UNDOC=""
        for m in $(seq $((PREV+1)) $((n-1))); do
          if is_voided "$m"; then
            log_pass "ADR-$(printf '%03d' "$m") 已在 adr/README.md 登记为作废（有意缺号，不回填）"
          else
            UNDOC="$UNDOC ADR-$(printf '%03d' "$m")"
          fi
        done
        if [ -n "$UNDOC" ]; then
          log_warn "ADR 编号断档: ADR-$(printf '%03d' "$PREV") → ADR-$(printf '%03d' "$n")（未登记作废：${UNDOC}）"
          GAPS=$((GAPS+1))
        fi
      fi
      PREV=$n
    done
    if [ $GAPS -eq 0 ]; then
      log_pass "ADR 编号连续或断档均已登记（末号 ADR-$(printf '%03d' "$PREV")）"
    else
      log_warn "ADR 有 $GAPS 处未登记断档,需补档或在 adr/README.md 说明"
    fi
  fi
fi

echo ""
echo "[3/6] 功能文档的完成状态和核心原理..."

FEATURE_DOCS=$(find "$REPO_ROOT/docs/marketing-features" -maxdepth 1 -name "*.md" ! -name "README.md" ! -name "DEPRECATED_*" 2>/dev/null || true)
STRUCT_VIOLATIONS=0
FD_COUNT=$(printf '%s\n' "$FEATURE_DOCS" | grep -c . || true)
if [ "$FD_COUNT" -eq 0 ]; then
  log_warn "docs/marketing-features 下没有任何 feature doc，本节零覆盖（不是通过）"
fi
while IFS= read -r f; do
  [ -n "$f" ] || continue
  filename=$(basename "$f")
  if ! fd_section_present "$f" 0; then
    log_warn "缺 §一 功能完成状态: $filename"
    STRUCT_VIOLATIONS=$((STRUCT_VIOLATIONS+1))
  fi
  if ! fd_section_present "$f" 1; then
    log_warn "缺 §二 核心原理: $filename"
    STRUCT_VIOLATIONS=$((STRUCT_VIOLATIONS+1))
  fi
done <<< "$FEATURE_DOCS"
if [ "$FD_COUNT" -gt 0 ] && [ $STRUCT_VIOLATIONS -eq 0 ]; then
  log_pass "所有 feature doc 含 §一 §二 必填节（共检查 $FD_COUNT 个）"
fi

echo ""
echo "[4/6] CODEOWNERS 路径检查..."

if [ -f "$REPO_ROOT/CODEOWNERS" ]; then
  PATHS=$(grep -E "^/" "$REPO_ROOT/CODEOWNERS" | awk '{print $1}' | grep -v "^$" || true)
  MISSING=0
  for p in $PATHS; do
    if [[ "$p" =~ \* ]]; then
      continue
    fi
    stripped="${p#/}"
    full_path="$REPO_ROOT/$stripped"
    if [ ! -e "$full_path" ]; then
      log_warn "CODEOWNERS 引用的路径不存在: $p"
      MISSING=$((MISSING+1))
    fi
  done
  if [ $MISSING -eq 0 ]; then
    log_pass "CODEOWNERS 路径引用全部有效"
  fi
else
  log_warn "未找到 CODEOWNERS: $REPO_ROOT/CODEOWNERS"
fi

echo ""
echo "[5/6] 顶层架构文档 vs 营销文档一致性..."

ARCH_DOC="$PROJECT_ROOT/docs/architecture/ARCHITECTURE_OVERVIEW.md"
if [ -f "$ARCH_DOC" ]; then
  REFS=$(grep -oE 'marketing-features/[a-zA-Z0-9_./-]+\.md' "$ARCH_DOC" | sort -u || true)
  MISSING=0
  for ref in $REFS; do
    full_path="$REPO_ROOT/docs/$ref"
    if [ ! -f "$full_path" ]; then
      log_warn "ARCHITECTURE_OVERVIEW.md 引用了不存在的营销文档: $ref"
      MISSING=$((MISSING+1))
    fi
  done
  if [ $MISSING -eq 0 ]; then
    log_pass "ARCHITECTURE_OVERVIEW.md 营销文档引用全部有效"
  fi
fi

echo ""
echo "[6/6] 关键文件存在性..."

KEY_FILES=(
  "$REPO_ROOT/README.md"
  "$REPO_ROOT/README.en.md"
  "$REPO_ROOT/LICENSE"
  "$REPO_ROOT/CONTRIBUTING.md"
  "$REPO_ROOT/CODE_OF_CONDUCT.md"
  "$REPO_ROOT/SECURITY.md"
  "$REPO_ROOT/CHANGELOG.md"
  "$REPO_ROOT/NOTICE"
  "$REPO_ROOT/THIRD_PARTY_LICENSES.md"
  "$REPO_ROOT/CLA.md"
  "$REPO_ROOT/CODEOWNERS"
  "$REPO_ROOT/docs/INDEX.md"
  "$MARKETING_INDEX"
  "$REPO_ROOT/docs/architecture/CODE_ARCHITECTURE.md"
  "$REPO_ROOT/docs/architecture/PLATFORM_USER_COMMUNICATION.md"
  "$REPO_ROOT/docs/standards/FEATURE_DOCUMENTATION_TEMPLATE.md"
  "$REPO_ROOT/docs/standards/MASTER_RULES.md"
  "$REPO_ROOT/docs/standards/FRONTEND-CODING-STANDARDS.md"
  "$REPO_ROOT/docs/operations/RELEASE-PIPELINE.md"
  "$REPO_ROOT/migrations/README.md"
)

if [ -d "$PLATFORM_ROOT" ] || [ -d "$PROJECT_ROOT/docs" ]; then
  KEY_FILES+=(
    "$PLATFORM_ROOT/README.md"
    "$PLATFORM_ROOT/LICENSE"
    "$PLATFORM_ROOT/NOTICE"
    "$PLATFORM_INDEX"
    "$PLATFORM_ROOT/docs/architecture/CODE_ARCHITECTURE.md"
  )
else
  echo "  未检测到平台仓或工作区文档，跳过平台仓检查"
fi
if [ -d "$PROJECT_ROOT/docs" ]; then
  KEY_FILES+=(
    "$PROJECT_ROOT/docs/DOCS_SYSTEM.md"
    "$PROJECT_ROOT/docs/INDEX.md"
    "$PROJECT_ROOT/docs/architecture/ARCHITECTURE_OVERVIEW.md"
  )
else
  echo "  未检测到工作区文档，跳过工作区检查"
fi

MISSING=0
for full_path in "${KEY_FILES[@]}"; do
  if [ ! -f "$full_path" ]; then
    log_warn "关键文件缺失: $full_path"
    MISSING=$((MISSING+1))
  fi
done
if [ $MISSING -eq 0 ]; then
  log_pass "已核对 ${#KEY_FILES[@]} 个关键文件"
fi

echo ""
echo "============================================================"
echo "  总结"
echo "============================================================"
if [ $ERRORS -gt 0 ]; then
  echo -e "${RED}❌ 发现 $ERRORS 个错误${NC}"
fi
if [ $WARNINGS -gt 0 ]; then
  echo -e "${YELLOW}⚠️  发现 $WARNINGS 个警告${NC}"
fi
if [ $ERRORS -eq 0 ] && [ $WARNINGS -eq 0 ]; then
  echo -e "${GREEN}✅ 全部检查通过${NC}"
  exit 0
fi

if [ -n "$STRICT" ] && [ $WARNINGS -gt 0 ]; then
  echo ""
  echo "::error::strict 模式下 ${WARNINGS} 个警告视为错误"
  exit 1
fi

if [ $ERRORS -gt 0 ]; then
  exit 1
fi
exit 0
