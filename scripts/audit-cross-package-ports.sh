#!/usr/bin/env bash
set -e

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
WORKSPACE_ROOT="$(cd "$ROOT/.." && pwd)"
WORKSPACE_EXPLICIT=0
while [[ $# -gt 0 ]]; do
  case "$1" in
    --workspace)
      if [[ $# -lt 2 || ! -d "$2" ]]; then
        echo "--workspace 必须指定存在的目录" >&2
        exit 2
      fi
      WORKSPACE_ROOT="$(cd -- "$2" && pwd)"
      WORKSPACE_EXPLICIT=1
      shift 2
      ;;
    *)
      echo "用法：audit-cross-package-ports.sh [--workspace <目录>]" >&2
      exit 2
      ;;
  esac
done

cd "$ROOT"

RED='\033[0;31m'
YELLOW='\033[0;33m'
GREEN='\033[0;32m'
NC='\033[0m'

ERRORS=0
WARNS=0

err() { echo -e "${RED}✗ $1${NC}"; ERRORS=$((ERRORS+1)); }
warn() { echo -e "${YELLOW}⚠ $1${NC}"; WARNS=$((WARNS+1)); }
ok() { echo -e "${GREEN}✓ $1${NC}"; }

USER_SERVER_PORTS_FILE="$ROOT/user-server/internal/config/ports.go"
PLATFORM_ROOT="$WORKSPACE_ROOT/hivemtk-platform"
PLATFORM_PORTS_FILE="$PLATFORM_ROOT/platform-server/internal/config/ports.go"
BRIDGE_CONST_FILE="$WORKSPACE_ROOT/hivemtk-bridge/src/core/constants.js"

if [[ "$WORKSPACE_EXPLICIT" == 1 && ! -f "$PLATFORM_PORTS_FILE" ]]; then
  echo "指定工作区缺少 $PLATFORM_PORTS_FILE" >&2
  exit 1
fi
if [[ ! -f "$BRIDGE_CONST_FILE" ]]; then
  echo "缺少 ${BRIDGE_CONST_FILE}；可用 --workspace 指定实际工作区" >&2
  exit 1
fi

echo "============================================================"
echo "Step 1: 提取 user-server ports.go 单一源"
echo "============================================================"

US_LISTEN_PORT=$(grep -E 'DefaultListenPort[[:space:]]*=[[:space:]]*"' "$USER_SERVER_PORTS_FILE" | head -1 | sed -E 's/.*"([0-9]+)".*/\1/') || true
US_DB_PORT_DEV=$(grep -E 'DefaultDBPortDev[[:space:]]*=[[:space:]]*[0-9]+' "$USER_SERVER_PORTS_FILE" | head -1 | grep -oE '[0-9]+$') || true
US_DB_PORT_DOCKER=$(grep -E 'DefaultDBPortDocker[[:space:]]*=[[:space:]]*[0-9]+' "$USER_SERVER_PORTS_FILE" | head -1 | grep -oE '[0-9]+$') || true
US_REDIS_PORT=$(grep -E 'DefaultRedisPort[[:space:]]*=[[:space:]]*"' "$USER_SERVER_PORTS_FILE" | head -1 | sed -E 's/.*"([0-9]+)".*/\1/') || true
US_PLATFORM_PORT=$(grep -E 'DefaultPlatformPort[[:space:]]*=[[:space:]]*"' "$USER_SERVER_PORTS_FILE" | head -1 | sed -E 's/.*"([0-9]+)".*/\1/') || true
US_CDP_PORT=$(grep -E 'DefaultChromiumCDPPort[[:space:]]*=[[:space:]]*"' "$USER_SERVER_PORTS_FILE" | head -1 | sed -E 's/.*"([0-9]+)".*/\1/') || true
US_LLM_PORT=$(grep -E 'DefaultLLMPort[[:space:]]*=[[:space:]]*[0-9]+' "$USER_SERVER_PORTS_FILE" | head -1 | grep -oE '[0-9]+$') || true
US_EMB_PORT=$(grep -E 'DefaultEmbeddingPort[[:space:]]*=[[:space:]]*[0-9]+' "$USER_SERVER_PORTS_FILE" | head -1 | grep -oE '[0-9]+$') || true
US_RERANK_PORT=$(grep -E 'DefaultRerankPort[[:space:]]*=[[:space:]]*[0-9]+' "$USER_SERVER_PORTS_FILE" | head -1 | grep -oE '[0-9]+$') || true

echo "  DefaultListenPort      = $US_LISTEN_PORT"
echo "  DefaultDBPortDev       = $US_DB_PORT_DEV"
echo "  DefaultDBPortDocker    = $US_DB_PORT_DOCKER"
echo "  DefaultRedisPort       = $US_REDIS_PORT"
echo "  DefaultPlatformPort    = $US_PLATFORM_PORT"
echo "  DefaultChromiumCDPPort = $US_CDP_PORT"
echo "  DefaultLLMPort         = $US_LLM_PORT"
echo "  DefaultEmbeddingPort   = $US_EMB_PORT"
echo "  DefaultRerankPort      = $US_RERANK_PORT"
echo
for pair in "DefaultListenPort=$US_LISTEN_PORT" "DefaultDBPortDev=$US_DB_PORT_DEV" \
            "DefaultDBPortDocker=$US_DB_PORT_DOCKER" "DefaultRedisPort=$US_REDIS_PORT" \
            "DefaultPlatformPort=$US_PLATFORM_PORT" "DefaultChromiumCDPPort=$US_CDP_PORT" \
            "DefaultLLMPort=$US_LLM_PORT" "DefaultEmbeddingPort=$US_EMB_PORT" \
            "DefaultRerankPort=$US_RERANK_PORT"; do
  [[ -n "${pair#*=}" ]] || err "user-server ports.go 提取不到 ${pair%%=*}（单一源缺该常量或被改名）"
done
echo

echo "============================================================"
echo "Step 2: 提取 platform-server ports.go 单一源"
echo "============================================================"

if [[ -f "$PLATFORM_PORTS_FILE" ]]; then
  PS_SERVER_PORT=$(grep -E 'DefaultServerPort[[:space:]]*=[[:space:]]*"' "$PLATFORM_PORTS_FILE" | head -1 | sed -E 's/.*"([0-9]+)".*/\1/') || true
  PS_DB_PORT=$(grep -E 'DefaultDBPortDev[[:space:]]*=[[:space:]]*[0-9]+' "$PLATFORM_PORTS_FILE" | head -1 | grep -oE '[0-9]+$') || true
  PS_REDIS=$(grep -E 'DefaultRedisAddr[[:space:]]*=[[:space:]]*"' "$PLATFORM_PORTS_FILE" | head -1 | sed -E 's/.*"([^"]+)".*/\1/') || true
  PS_OLLAMA=$(grep -E 'DefaultOllamaBaseURL[[:space:]]*=[[:space:]]*"' "$PLATFORM_PORTS_FILE" | head -1 | sed -E 's/.*"([^"]+)".*/\1/') || true
  for pair in "DefaultServerPort=$PS_SERVER_PORT" "DefaultDBPortDev=$PS_DB_PORT" \
              "DefaultRedisAddr=$PS_REDIS" "DefaultOllamaBaseURL=$PS_OLLAMA"; do
    [[ -n "${pair#*=}" ]] || err "platform-server ports.go 提取不到 ${pair%%=*}（单一源缺该常量或被改名）"
  done
else
  PS_SERVER_PORT=""; PS_DB_PORT=""; PS_REDIS=""; PS_OLLAMA=""
  PS_ABSENT=1
  warn "对端仓未 checkout：$PLATFORM_PORTS_FILE 不存在，Step 2/5 跨仓比对跳过"
fi

echo "  DefaultServerPort    = $PS_SERVER_PORT"
echo "  DefaultDBPortDev     = $PS_DB_PORT"
echo "  DefaultRedisAddr     = $PS_REDIS"
echo "  DefaultOllamaBaseURL = $PS_OLLAMA"
echo

echo "============================================================"
echo "Step 3: 提取 bridge constants.js 单一源"
echo "============================================================"

BRIDGE_US_PORT=$(grep -E "port:[[:space:]]*[0-9]+" "$BRIDGE_CONST_FILE" | head -1 | grep -oE '[0-9]+')
echo "  DEFAULT_USER_SERVER.port = $BRIDGE_US_PORT"
echo

echo "============================================================"
echo "Step 4: 验证 user-server <-> bridge 端口对齐"
echo "============================================================"
if [[ "$US_LISTEN_PORT" == "$BRIDGE_US_PORT" ]]; then
  ok "user-server.DefaultListenPort == bridge.DEFAULT_USER_SERVER.port ($US_LISTEN_PORT)"
else
  err "user-server.DefaultListenPort($US_LISTEN_PORT) != bridge.DEFAULT_USER_SERVER.port($BRIDGE_US_PORT)"
fi
echo

echo "============================================================"
echo "Step 5: 验证 user-server <-> platform-server 端口对齐"
echo "============================================================"
if [[ ${PS_ABSENT:-0} == 1 ]]; then
  warn "Step 5 未执行：DefaultPlatformPort($US_PLATFORM_PORT) 未与对端核对（本机/工作区跑 make audit-ports 才会核）"
elif [[ "$US_PLATFORM_PORT" == "$PS_SERVER_PORT" ]]; then
  ok "user-server.DefaultPlatformPort == platform-server.DefaultServerPort ($US_PLATFORM_PORT)"
else
  err "user-server.DefaultPlatformPort($US_PLATFORM_PORT) != platform-server.DefaultServerPort($PS_SERVER_PORT)"
fi
echo

echo "============================================================"
echo "Step 6: 审计 .yaml 配置文件 base_url 端口字面量"
echo "============================================================"

check_yaml_hardcode() {
  local file="$1"
  local label="$2"
  if [[ ! -f "$file" ]]; then
    warn "$label: $file 不存在，跳过"
    return
  fi
  local value_hits
  value_hits=$(grep -nE "^[[:space:]]*[^[:space:]#]" "$file" 2>/dev/null \
    | sed -E 's/\$\{[^}]+\}//g' \
    | grep -E "https?://[^/\"'#]*:82(04|05|07|08|09)" \
    | grep -vE "127\.0\.0\.1|localhost|host\.docker\.internal|mtk-" \
    | grep -vE "ports\.go|ports_test\.go|docs/|README\.md|swagger|\.env|\.gitignore" \
    || true)
  if [[ -n "$value_hits" ]]; then
    err "$label: $file 中存在非私域 base_url 端口硬编码（仅 127.0.0.1/localhost/host.docker.internal/mtk-* 合法）"
    echo "$value_hits" | while read -r line; do echo "    $line"; done
  else
    ok "$label: $file 无端口字面量违规（私域 127.0.0.1 字面量合法）"
  fi
}

check_yaml_hardcode "$ROOT/user-server/config.yaml" "user-server config"
check_yaml_hardcode "$ROOT/user-server/config/platform.yaml" "user-server config/platform"
check_yaml_hardcode "$PLATFORM_ROOT/platform-server/config.yaml" "platform-server config"
echo

echo "============================================================"
echo "Step 7: 审计 vite.config.js 单一源约束注释"
echo "============================================================"

for f in \
  "$ROOT/user-web/vite.config.js" \
  "$PLATFORM_ROOT/platform-web/vite.config.js" \
  "$PLATFORM_ROOT/platform-contributor/vite.config.js" \
  "$ROOT/website/vite.config.js" \
  "$ROOT/website/dev-server.cjs"
do
  if [[ -f "$f" ]]; then
    if grep -qE "单一源约束|单一文档源|单一代码源" "$f"; then
      ok "$f 包含单一源约束注释"
    else
      warn "$f 缺少单一源约束注释（建议添加 ports.go 引用注释）"
    fi
  else
    warn "$f 不存在，跳过（对端仓未 checkout 时属正常）"
  fi
done
echo

echo "============================================================"
echo "审计总结"
echo "============================================================"
echo -e "  Errors: ${RED}$ERRORS${NC}"
echo -e "  Warns:  ${YELLOW}$WARNS${NC}"
echo

if [[ $ERRORS -gt 0 ]]; then
  echo -e "${RED}✗ 跨包审计失败：存在 $ERRORS 处硬编码/不一致违规${NC}"
  exit 1
fi

echo -e "${GREEN}✓ 跨包审计通过：所有端口字面量与单一源一致${NC}"
exit 0
