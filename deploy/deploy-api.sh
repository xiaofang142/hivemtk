#!/usr/bin/env bash

set -Eeuo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
SERVER_DIR="${REPO_ROOT}/user-server"

SSH_HOST="${HIVE_SSH_HOST:-mtk-prod}"
REMOTE_DIR="${HIVE_REMOTE_DIR:-/www/wwwroot/hivemtk/user-server}"
COMPOSE_SERVICE="${HIVE_COMPOSE_SERVICE:-user-server}"
CONTAINER_NAME="mtk-user-server"
IMAGE_NAME="mtk-user-server"
HEALTH_URL_LOCAL="http://127.0.0.1:8204/api/health"
HEALTH_URL_PUBLIC="https://workapi.xapptool.cn/api/health"
STATE_FILE="${HIVE_DEPLOY_STATE_FILE:-${SCRIPT_DIR}/.api-deploy-state.json}"

FORCE=0
DRY_RUN=0
SKIP_TESTS=0
HEALTH_ONLY=0
FAILURE_ACTION=rollback
for arg in "$@"; do
  case "$arg" in
    --force) FORCE=1 ;;
    --dry-run) DRY_RUN=1 ;;
    --skip-tests) SKIP_TESTS=1 ;;
    --health-only) HEALTH_ONLY=1 ;;
    --fail-stop) FAILURE_ACTION=stop ;;
    -h|--help)
      cat <<'EOF'
链 A：API 发布线上（user-server → mtk-prod）
用法：deploy/deploy-api.sh [--force] [--dry-run] [--skip-tests] [--health-only] [--fail-stop]
  默认            变更驱动，执行 go vet 和完整 make test-go 后发布
  --force         跳过变更门
  --dry-run       执行预检与构建，不上传或重建生产容器
  --skip-tests    跳过测试，不用于正常完整发布验收
  --health-only   发布后仅发起健康检查，默认口令检查记为未判定
  --fail-stop     新版启动或健康检查失败后停止服务，不恢复或启动旧二进制
前置：mtk-prod SSH 免密、本机 Go 与 make、真实 PostgreSQL 测试凭证。
发布流程与回滚说明：docs/operations/RELEASE-PIPELINE.md
EOF
      exit 0
      ;;
    *) echo "未知参数：$arg" >&2; exit 2 ;;
  esac
done

log()  { printf '\033[36m[deploy]\033[0m %s\n' "$*"; }
ok()   { printf '\033[32m[  ok  ]\033[0m %s\n' "$*"; }
warn() { printf '\033[33m[ warn ]\033[0m %s\n' "$*" >&2; }
die()  { printf '\033[31m[ FAIL ]\033[0m %s\n' "$*" >&2; exit 1; }

# shellcheck source=message_hub_schema.sh
source "${SCRIPT_DIR}/message_hub_schema.sh"

STAMP="$(date +%Y%m%d-%H%M%S)"
LOCAL_BIN="${TMPDIR:-/tmp}/hivemtk-user-${STAMP}"

rsh() { ssh -o BatchMode=yes -o ConnectTimeout=15 "${SSH_HOST}" "$@" 2>/dev/null; }

cd "${REPO_ROOT}"
BRANCH="$(git rev-parse --abbrev-ref HEAD)"
[ "${BRANCH}" = "master" ] || [ "${BRANCH}" = "HEAD" ] || die "当前分支 ${BRANCH}，线上只从 master 发布（先合并再发布）"
HEAD_SHA="$(git rev-parse HEAD)"
HEAD_SHORT="$(git rev-parse --short HEAD)"

UNCOMMITTED="$(git status --porcelain -- user-server/ | wc -l | tr -d ' ')"
[ "${UNCOMMITTED}" = "0" ] || die "user-server/ 有 ${UNCOMMITTED} 个未提交改动——未提交的代码不许发布线上"

PUSHED_TO_REMOTE="$(git branch -r --contains HEAD 2>/dev/null | grep -c . || true)"
if [ "${PUSHED_TO_REMOTE}" = "0" ]; then
  warn "HEAD 尚未 push 到任何远端；先 push 再发布（保证线上代码=仓库代码）"
  [ "${FORCE}" = "1" ] || die "未 push 的代码不发布（--force 可跳过，但不推荐）"
else
  ok "HEAD 已被远端包含（$(git branch -r --contains HEAD 2>/dev/null | tr -d ' ' | paste -sd, -)）"
fi

LAST_SHA=""
if [ -f "${STATE_FILE}" ]; then
  LAST_SHA="$(sed -n 's/.*"deployed_sha"[[:space:]]*:[[:space:]]*"\([0-9a-f]*\)".*/\1/p' "${STATE_FILE}" | head -1)"
fi

if [ -f "${STATE_FILE}" ] && [ "${FORCE}" = "0" ] && [ "${DRY_RUN}" = "0" ]; then
  PREV_PROBE="$(sed -n 's/.*"default_credential_probe"[[:space:]]*:[[:space:]]*"\([a-z]*\)".*/\1/p' "${STATE_FILE}" | head -1)"
  if [ "${PREV_PROBE}" = "fail" ]; then
    die "上一轮部署的默认口令探针为 fail（公开 seed 口令仍可登录，见 scripts/check-admin-default-credential.sh）。先换掉线上 admin 口令（scripts/rotate-admin-password.sh）或 --force 显式放行"
  fi
fi

if [ -n "${LAST_SHA}" ]; then
  if ! git cat-file -e "${LAST_SHA}^{commit}" 2>/dev/null; then
    warn "台账记录的基线 ${LAST_SHA} 不在当前历史（rebase/force-push 过？），变更门改按服务器二进制时间兜底"
    LAST_SHA=""
  fi
fi

if [ -z "${LAST_SHA}" ]; then
  warn "无部署台账基线（deploy/.api-deploy-state.json 缺失）"
  { [ "${FORCE}" = "1" ] || [ "${DRY_RUN}" = "1" ]; } || die "首次部署必须显式 --force（确认线上现状后由人工放行）"
  LAST_SHA="$(git rev-list -1 --before="$(rsh "stat -c %y ${REMOTE_DIR}/user-server 2>/dev/null | cut -d. -f1" || echo '2026-11-12 17:07')" HEAD)"
  [ -n "${LAST_SHA}" ] || die "无法按服务器二进制时间收敛出基线提交"
  log "按服务器二进制 mtime 收敛基线：$(git rev-parse --short "${LAST_SHA}")"
fi

CHANGED_COMMITS="$(git log --oneline "${LAST_SHA}..HEAD" -- user-server/ || true)"
CHANGED_COUNT="$(printf '%s' "${CHANGED_COMMITS}" | grep -c . || true)"

log "分支=${BRANCH} HEAD=${HEAD_SHORT} 上次发布基线=$(git rev-parse --short "${LAST_SHA}")"
if [ "${CHANGED_COUNT}" = "0" ]; then
  ok "user-server 自上次发布以来零改动 ⇒ 无 API 变更，不触发部署（规则：设计了 API 才发布）"
  [ "${FORCE}" = "1" ] || { log "（--force 可强制重发）"; exit 0; }
  warn "--force 指定，仍执行部署"
else
  log "user-server 待发布提交 ${CHANGED_COUNT} 个："
  printf '%s\n' "${CHANGED_COMMITS}" | sed 's/^/    /'
fi

log "本地预检：go vet"
( cd "${SERVER_DIR}" && go vet ./... ) || die "go vet 不过，不发布"

if [ "${SKIP_TESTS}" = "0" ]; then
  log "本地预检：make test-go（真实 DB 预检，全包、禁缓存、串行、既定 50 分钟预算）"
  TEST_LOG="$(mktemp "${TMPDIR:-/tmp}/gotest-deploy.XXXXXX")"
  set +e
  ( cd "${REPO_ROOT}" && make test-go 2>&1 ) | tee "${TEST_LOG}" | tail -3
  TEST_RC="${PIPESTATUS[0]}"
  set -e

  # shellcheck source=test_gate.sh
  source "${SCRIPT_DIR}/test_gate.sh"
  GATE_VERDICT="$(gate_verdict "${TEST_LOG}" "${TEST_RC}")"
  case "${GATE_VERDICT}" in
    GREEN)
      ok "go test 全绿（rc=${TEST_RC}）"
      ;;
    UNVERIFIED)
      warn "go test 仅 DB 环境门禁失败（rc=${TEST_RC}，缺 POSTGRES_TEST_PASSWORD）——标未验，实际代码测试结果未知，不据此宣称通过"
      ;;
    BLOCK|*)
      DB_GATED="$(grep -c 'test password is missing' "${TEST_LOG}" || true)"
      die "go test 发布门阻断（rc=${TEST_RC}，判定=${GATE_VERDICT}，DB 门禁行=${DB_GATED}）——存在业务失败/混合故障/编译或进程异常/零用例，不发布（证据：${TEST_LOG}）"
      ;;
  esac
  rm -f "${TEST_LOG}"
fi

log "交叉编译 CGO_ENABLED=0 GOOS=linux GOARCH=amd64"
( cd "${SERVER_DIR}" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o "${LOCAL_BIN}" ./cmd/api ) \
  || die "编译失败，不发布"
[ -s "${LOCAL_BIN}" ] || die "编译产物为空"
file "${LOCAL_BIN}" | grep -q "x86-64" || die "编译产物不是 x86-64（线上是 x86_64）"
LOCAL_SHA="$(shasum -a 256 "${LOCAL_BIN}" | cut -d' ' -f1)"
ok "本地产物 $(du -h "${LOCAL_BIN}" | cut -f1) sha256=${LOCAL_SHA:0:16}…"

BUILDINFO="$(go version -m "${LOCAL_BIN}" 2>/dev/null || true)"
BUILD_VCS_REVISION="$(printf '%s\n' "${BUILDINFO}" | sed -n 's/.*vcs.revision=\([0-9a-f]*\).*/\1/p' | head -1)"
BUILD_VCS_MODIFIED="$(printf '%s\n' "${BUILDINFO}" | sed -n 's/.*vcs.modified=\([a-z]*\).*/\1/p' | head -1)"
BUILD_VCS_REVISION="${BUILD_VCS_REVISION:-unknown}"
BUILD_VCS_MODIFIED="${BUILD_VCS_MODIFIED:-unknown}"
GIT_TOPLEVEL="$(git rev-parse --show-toplevel 2>/dev/null || true)"
BUILD_SOURCE_DIR="${GIT_TOPLEVEL:-${REPO_ROOT}}"
if [ "${BUILD_VCS_REVISION}" = "unknown" ]; then
  warn "二进制无 vcs.revision（构建环境缺 git 或 buildvcs 关闭）：台账记 unknown，事后无法用二进制自证来源"
elif [ "${BUILD_VCS_REVISION}" != "${HEAD_SHA}" ]; then
  die "二进制内嵌 revision=${BUILD_VCS_REVISION:0:12}… 与 HEAD=${HEAD_SHORT} 不一致（拿到的是别的树的产物），拒绝发布"
else
  ok "二进制内嵌 revision 与 HEAD 一致（${HEAD_SHORT}）"
fi
if [ "${BUILD_VCS_MODIFIED}" = "true" ]; then
  warn "二进制 buildinfo 标记 vcs.modified=true：构建树有未提交改动，线上代码不等于 HEAD"
fi
case "${BUILD_SOURCE_DIR}" in
  "${TMPDIR:-/tmp}"*|/tmp/*|/private/var/folders/*)
    warn "构建源位于临时目录 ${BUILD_SOURCE_DIR}，台账默认写在该目录内（随目录消失）。"
    warn "需要回写权威台账时设 HIVE_DEPLOY_STATE_FILE=<仓库>/deploy/.api-deploy-state.json"
    ;;
esac

if [ "${DRY_RUN}" = "1" ]; then
  log "DRY-RUN：以下步骤被跳过——scp 上传 / 二进制备份 / compose up -d --build / 健康检查"
  exit 0
fi

log "读取线上现状"
REMOTE_BIN_SHA="$(rsh "sha256sum ${REMOTE_DIR}/user-server | cut -d' ' -f1" || true)"
[[ "${REMOTE_BIN_SHA}" =~ ^[0-9a-f]{64}$ ]] || die "无法记录部署前线上二进制 SHA256"
ROLLBACK_SCHEMA_IDENTITY="$(message_hub_schema_read "${SSH_HOST}" "${SCRIPT_DIR}/message_hub_schema.sql" 2>/dev/null)" || die "无法读取部署前 message_hub schema，拒绝部署"
message_hub_schema_is_known "${ROLLBACK_SCHEMA_IDENTITY}" || die "部署前 message_hub schema 缺失或形状未知，拒绝部署"
ROLLBACK_SCHEMA_FINGERPRINT="$(message_hub_schema_fingerprint "${ROLLBACK_SCHEMA_IDENTITY}")"
ROLLBACK_SCHEMA_IDENTITY_JSON="$(python3 -c 'import json,sys; print(json.dumps(sys.argv[1]))' "${ROLLBACK_SCHEMA_IDENTITY}")"
log "部署前 schema 身份已记录 sha256=${ROLLBACK_SCHEMA_FINGERPRINT:0:16}…，二进制 sha256=${REMOTE_BIN_SHA:0:16}…"

log "上传二进制到 ${SSH_HOST}:${REMOTE_DIR}/user-server.new"
scp -q -o BatchMode=yes "${LOCAL_BIN}" "${SSH_HOST}:${REMOTE_DIR}/user-server.new" || die "scp 失败"
REMOTE_NEW_SHA="$(rsh "sha256sum ${REMOTE_DIR}/user-server.new | cut -d' ' -f1")"
[ "${REMOTE_NEW_SHA}" = "${LOCAL_SHA}" ] || { rsh "rm -f ${REMOTE_DIR}/user-server.new"; die "上传后 sha256 不一致（${REMOTE_NEW_SHA}≠${LOCAL_SHA}），已删除半截文件"; }
ok "双端 sha256 一致"

log "备份线上二进制与 schema 身份（rollback-${STAMP}）"
rsh "cp -p ${REMOTE_DIR}/user-server ${REMOTE_DIR}/user-server.bak-${STAMP}" || die "二进制备份失败，中止（不覆盖生产）"
BACKUP_BINARY_SHA="$(rsh "sha256sum ${REMOTE_DIR}/user-server.bak-${STAMP} | cut -d' ' -f1" || true)"
[ "${BACKUP_BINARY_SHA}" = "${REMOTE_BIN_SHA}" ] || die "部署前二进制备份 hash 不匹配，拒绝继续"
ok "二进制 user-server.bak-${STAMP} 与部署前 schema 身份均已留证"

rollback() {
  warn "触发回滚（${1:-未知原因}）"
  rsh "cd ${REMOTE_DIR} && docker compose stop ${COMPOSE_SERVICE}" || die "回滚拒绝：无法停止目标服务；未恢复或启动旧二进制"
  if [ "${FAILURE_ACTION}" = stop ]; then
    die "部署失败停机：${1:-未知原因}；目标服务已停止，未恢复或启动旧二进制，须使用兼容历史隔离边界的版本修复"
  fi
  sleep 5
  local current_schema_identity current_schema_fingerprint current_binary_sha rollback_health rollback_schema_identity
  current_schema_identity="$(message_hub_schema_read "${SSH_HOST}" "${SCRIPT_DIR}/message_hub_schema.sql" 2>/dev/null)" || die "回滚拒绝：无法读取当前 message_hub schema；目标服务保持停止且数据不变"
  message_hub_schema_is_compatible "${ROLLBACK_SCHEMA_IDENTITY}" "${current_schema_identity}" || die "回滚拒绝：当前 message_hub schema 与部署前记录不兼容/不一致；目标服务保持停止且未恢复旧二进制"
  current_schema_fingerprint="$(message_hub_schema_fingerprint "${current_schema_identity}")"
  [ "${current_schema_fingerprint}" = "${ROLLBACK_SCHEMA_FINGERPRINT}" ] || die "回滚拒绝：schema 指纹变化；目标服务保持停止且未恢复旧二进制"
  current_binary_sha="$(rsh "sha256sum ${REMOTE_DIR}/user-server.bak-${STAMP} | cut -d' ' -f1" || true)"
  [ "${current_binary_sha}" = "${BACKUP_BINARY_SHA}" ] || die "回滚拒绝：部署前二进制备份不可读或 hash 变化；目标服务保持停止"
  rsh "cp -p ${REMOTE_DIR}/user-server.bak-${STAMP} ${REMOTE_DIR}/user-server" || die "回滚失败：恢复部署前二进制失败；目标服务保持停止"
  if ! rsh "cd ${REMOTE_DIR} && docker compose up -d --build ${COMPOSE_SERVICE}"; then
    rsh "cd ${REMOTE_DIR} && docker compose stop ${COMPOSE_SERVICE}" || true
    die "回滚失败：旧二进制容器启动失败；目标服务已停止，无镜像回退"
  fi
  sleep 5
  rollback_health="$(rsh "curl -sf --max-time 5 ${HEALTH_URL_LOCAL}" || true)"
  if ! echo "${rollback_health}" | grep -q '"status":"ok"'; then
    rsh "cd ${REMOTE_DIR} && docker compose stop ${COMPOSE_SERVICE}" || true
    die "回滚失败：旧二进制健康检查未通过；目标服务已停止，无镜像回退"
  fi
  rollback_schema_identity="$(message_hub_schema_read "${SSH_HOST}" "${SCRIPT_DIR}/message_hub_schema.sql" 2>/dev/null)" || {
    rsh "cd ${REMOTE_DIR} && docker compose stop ${COMPOSE_SERVICE}" || true
    die "回滚失败：启动后无法读取 message_hub schema；目标服务已停止"
  }
  if ! message_hub_schema_is_compatible "${ROLLBACK_SCHEMA_IDENTITY}" "${rollback_schema_identity}"; then
    rsh "cd ${REMOTE_DIR} && docker compose stop ${COMPOSE_SERVICE}" || true
    die "回滚失败：旧二进制启动后改变了 message_hub schema；目标服务已停止且数据保留"
  fi
  current_binary_sha="$(rsh "sha256sum ${REMOTE_DIR}/user-server | cut -d' ' -f1" || true)"
  if [ "${current_binary_sha}" != "${BACKUP_BINARY_SHA}" ]; then
    rsh "cd ${REMOTE_DIR} && docker compose stop ${COMPOSE_SERVICE}" || true
    die "回滚失败：运行二进制 hash 与部署前记录不一致；目标服务已停止"
  fi
  ok "回滚成功：schema 身份未变化且线上二进制与部署前 hash 一致"
  die "部署失败已回滚：${1:-未知原因}"
}

log "二进制就位并重建容器"
rsh "cd ${REMOTE_DIR} && mv user-server.new user-server && chmod +x user-server" || rollback "二进制就位失败"
rsh "cd ${REMOTE_DIR} && docker compose up -d --build ${COMPOSE_SERVICE}" || rollback "compose up -d --build 失败"

log "健康检查（最多 60s）"
HEALTHY=0
for i in $(seq 1 30); do
  BODY="$(rsh "curl -sf --max-time 5 ${HEALTH_URL_LOCAL}" || true)"
  if echo "${BODY}" | grep -q '"status":"ok"'; then HEALTHY=1; break; fi
  sleep 2
done
[ "${HEALTHY}" = "1" ] || rollback "健康检查 60s 未过：${BODY:-空响应}"
ok "容器内健康检查通过"

PUBLIC_BODY="$(curl -sf --max-time 10 "${HEALTH_URL_PUBLIC}" || true)"
echo "${PUBLIC_BODY}" | grep -q '"status":"ok"' || warn "公网 ${HEALTH_URL_PUBLIC} 未取到 ok（可能 CDN/缓存，稍后复验）"
ok "公网健康检查：${PUBLIC_BODY:-（见 warn）}"

PROBE_SCRIPT="${SCRIPT_DIR}/../scripts/check-admin-default-credential.sh"
PROBE_URL="${HEALTH_URL_PUBLIC%/api/health}"
PROBE_STATUS="inconclusive"
PROBE_OUT=""
if [ "${HEALTH_ONLY}" = "1" ]; then
  warn "本轮仅发起健康检查，默认口令未判定（inconclusive）"
elif [ ! -f "${PROBE_SCRIPT}" ]; then
  warn "探针脚本缺失：${PROBE_SCRIPT}（台账按 inconclusive 记）"
else
  PROBE_RC=0
  PROBE_OUT="$(PROBE_BASE_URL="${PROBE_URL}" bash "${PROBE_SCRIPT}" 2>&1)" || PROBE_RC=$?
  case "${PROBE_RC}" in
    0) PROBE_STATUS="ok";    ok "默认口令探针：仓库公开口令已被拒绝（公网 ${PROBE_URL}）" ;;
    1) PROBE_STATUS="fail";  warn "默认口令探针 fail：公开 seed 口令仍能登录！改法见输出尾部与 docs/DEPLOYMENT_GUIDE.md §6.2" ;;
    *) PROBE_STATUS="inconclusive"; warn "默认口令探针未得出结论（rc=${PROBE_RC}），台账按 inconclusive 记、不阻断" ;;
  esac
  printf '%s\n' "${PROBE_OUT}" | tail -3
fi

READ_FALLBACKS_FILE="$(mktemp "${TMPDIR:-/tmp}/deploy-fallback.XXXXXX")"
: > "${READ_FALLBACKS_FILE}"
remote_read() {
  local label="$1" cmd="$2" fallback="$3" value="" i
  for i in 1 2 3; do
    value="$(rsh "${cmd}" || true)"
    [ -n "${value}" ] && { printf '%s' "${value}"; return 0; }
    sleep 2
  done
  warn "远程读数失败：${label}（用已知兜底值；不影响已通过的部署）"
  printf '%s\n' "${label}" >> "${READ_FALLBACKS_FILE}"
  printf '%s' "${fallback}"
}
STARTED_AT="$(remote_read "容器启动时间" "docker inspect --format '{{.State.StartedAt}}' ${CONTAINER_NAME}" "")"
REMOTE_SHA_AFTER="$(remote_read "远端二进制 sha256" "sha256sum ${REMOTE_DIR}/user-server | cut -d' ' -f1" "${REMOTE_NEW_SHA}")"
NEW_IMAGE="$(remote_read "运行镜像" "docker inspect --format '{{.Image}}' ${CONTAINER_NAME}" "")"

cat > "${STATE_FILE}" <<EOF
{
  "deployed_sha": "${HEAD_SHA}",
  "deployed_at": "$(date -Iseconds)",
  "build_source_dir": "${BUILD_SOURCE_DIR}",
  "build_vcs_revision": "${BUILD_VCS_REVISION}",
  "build_vcs_modified": "${BUILD_VCS_MODIFIED}",
  "local_binary_sha256": "${LOCAL_SHA}",
  "remote_binary_sha256": "${REMOTE_SHA_AFTER}",
  "image_id": "${NEW_IMAGE:-unknown}",
  "container_started_at": "${STARTED_AT:-unknown}",
  "verify_note": "$({ [ -s "${READ_FALLBACKS_FILE}" ] && printf 'fallback: %s（ssh 读数失败，值来源见 RELEASE-PIPELINE.md）' "$(paste -sd, "${READ_FALLBACKS_FILE}")"; } || true)",
  "rollback_binary": "${REMOTE_DIR}/user-server.bak-${STAMP}",
  "failure_action": "${FAILURE_ACTION}",
  "message_hub_schema_identity": ${ROLLBACK_SCHEMA_IDENTITY_JSON},
  "message_hub_schema_sha256": "${ROLLBACK_SCHEMA_FINGERPRINT}",
  "default_credential_probe": "${PROBE_STATUS}",
  "commits": [
$(printf '%s\n' "${CHANGED_COMMITS}" | sed 's/[\\"]/\\&/g; s/^/    "/; s/$/",/' | sed '$ s/,$//')
  ]
}
EOF

python3 -m json.tool "${STATE_FILE}" >/dev/null 2>&1 || die "部署 state JSON 非法（${STATE_FILE}），发布已完成但台账写入失败，请人工核对"
rm -f "${READ_FALLBACKS_FILE}"
ok "部署 state JSON 校验通过"

echo
ok "================ 发布完成 ================"
log "代码：${HEAD_SHORT}（${CHANGED_COUNT} 个 user-server 提交）"
log "线上二进制 sha256=${REMOTE_SHA_AFTER:0:16}…"
log "容器启动=${STARTED_AT}"
log "回滚点：二进制 ${REMOTE_DIR}/user-server.bak-${STAMP} / schema sha256=${ROLLBACK_SCHEMA_FINGERPRINT:0:16}…（failure_action=${FAILURE_ACTION}；自动回滚只允许 schema 精确匹配）"
log "台账：${STATE_FILE}"
echo
log "待办：把本次发布登记进 docs/operations/PROD_TOPOLOGY_CHANGES.md（版本/buildId/时间/回滚点）"
