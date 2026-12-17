#!/bin/bash

set -e

BASE_URL="${1:-http://localhost:8080}"
JWT_TOKEN="${2:-}"
WF_WORKFLOW_ID="wf-revision-check-$(date -u +%Y%m%d%H%M%S)-$$"
WF_VERSION_ID=""
WF_EXPECTED_REVISION=""
WF_EXEC_ID=""
VERSION_CONFIRMED=false
WF_PUBLISHED=false

RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m'

log_success() { echo -e "${GREEN}[PASS]${NC} $1"; }
log_fail()    { echo -e "${RED}[FAIL]${NC} $1"; }
log_info()    { echo -e "${YELLOW}[INFO]${NC} $1"; }

if [ -z "$JWT_TOKEN" ]; then
    log_info "未提供 JWT Token，部分需要认证的接口将返回 401"
    log_info "使用: $0 <base_url> <jwt_token>"
fi

AUTH_HEADERS=()
if [ -n "$JWT_TOKEN" ]; then
    AUTH_HEADERS=(-H "Authorization: Bearer $JWT_TOKEN")
fi

workflow_version_snapshot() {
    python3 -c '
import json, sys
response = json.load(sys.stdin)
if type(response.get("code")) is not int or response["code"] != 0:
    sys.exit("工作流请求未返回 code:0")
version = response["data"]
if version["workflow_id"] != sys.argv[1]:
    sys.exit("响应 workflow_id 不属于本次合成流程")
if type(version["id"]) is not int or version["id"] <= 0:
    sys.exit("响应版本 ID 无效")
if type(version["revision"]) is not int or version["revision"] < 0:
    sys.exit("响应 revision 必须是非负整数")
print(version["id"], version["revision"])
' "$WF_WORKFLOW_ID"
}

workflow_response_succeeded() {
    python3 -c '
import json, sys
response = json.load(sys.stdin)
sys.exit(0 if type(response.get("code")) is int and response["code"] == 0 else 1)
'
}

echo ""
echo "=========================================="
echo " 工作流编排模块 API 测试"
echo " Base URL: $BASE_URL"
echo "=========================================="
echo ""

PASSED=0
FAILED=0

log_info "测试 1: 创建工作流版本"
CREATE_RESP=$(curl -s -w "\n%{http_code}" -X POST "$BASE_URL/api/workflows/versions" \
    -H "Content-Type: application/json" \
    "${AUTH_HEADERS[@]}" \
    -d '{
        "workflow_id": "'"$WF_WORKFLOW_ID"'",
        "name": "Test Workflow v1",
        "description": "Automated test",
        "definition": {
            "nodes": [
                {"id": "n1", "type": "trigger", "name": "Webhook"},
                {"id": "n2", "type": "action", "name": "Log", "config": {"action_type": "log", "message": "synthetic workflow check"}}
            ],
            "edges": [
                {"source": "n1", "target": "n2"}
            ]
        },
        "created_by": "test-script"
    }')
HTTP_CODE=$(printf '%s\n' "$CREATE_RESP" | tail -n1)
BODY=$(printf '%s\n' "$CREATE_RESP" | sed '$d')
if [ "$HTTP_CODE" = "200" ] && VERSION_SNAPSHOT=$(printf '%s\n' "$BODY" | workflow_version_snapshot); then
    read -r WF_VERSION_ID WF_EXPECTED_REVISION <<< "$VERSION_SNAPSHOT"
    log_success "创建版本成功 (HTTP $HTTP_CODE)"
    log_info "   workflow_id: ${WF_WORKFLOW_ID}，版本 ID: ${WF_VERSION_ID}，revision: $WF_EXPECTED_REVISION"
    PASSED=$((PASSED + 1))
else
    log_fail "创建版本失败 (HTTP $HTTP_CODE)"
    log_info "   响应: $BODY"
    FAILED=$((FAILED + 1))
fi

log_info "测试 2: 查询版本详情"
if [ -n "$WF_VERSION_ID" ]; then
    GET_RESP=$(curl -s -w "\n%{http_code}" -X GET "$BASE_URL/api/workflows/versions/$WF_VERSION_ID" \
        "${AUTH_HEADERS[@]}")
    HTTP_CODE=$(printf '%s\n' "$GET_RESP" | tail -n1)
    BODY=$(printf '%s\n' "$GET_RESP" | sed '$d')
    if [ "$HTTP_CODE" = "200" ] && VERSION_SNAPSHOT=$(printf '%s\n' "$BODY" | workflow_version_snapshot) &&
        [ "$VERSION_SNAPSHOT" = "$WF_VERSION_ID $WF_EXPECTED_REVISION" ]; then
        VERSION_CONFIRMED=true
        log_success "查询版本详情成功 (HTTP $HTTP_CODE)"
        PASSED=$((PASSED + 1))
    else
        log_fail "查询版本详情失败或 revision 已漂移 (HTTP $HTTP_CODE)，停止后续更新与发布"
        FAILED=$((FAILED + 1))
    fi
else
    log_info "   跳过（版本 ID 不可用）"
fi

log_info "测试 3: 列出工作流版本"
LIST_RESP=$(curl -s -w "\n%{http_code}" -X GET "$BASE_URL/api/workflows/versions?workflow_id=$WF_WORKFLOW_ID" \
    "${AUTH_HEADERS[@]}")
HTTP_CODE=$(echo "$LIST_RESP" | tail -n1)
if [ "$HTTP_CODE" = "200" ]; then
    log_success "列出版本成功 (HTTP $HTTP_CODE)"
    PASSED=$((PASSED + 1))
else
    log_fail "列出版本失败 (HTTP $HTTP_CODE)"
    FAILED=$((FAILED + 1))
fi

log_info "测试 4: 更新工作流版本"
if [ "$VERSION_CONFIRMED" = true ]; then
    UPDATE_RESP=$(curl -s -w "\n%{http_code}" -X PUT "$BASE_URL/api/workflows/versions/$WF_VERSION_ID" \
        -H "Content-Type: application/json" \
        "${AUTH_HEADERS[@]}" \
        -d '{
            "name": "Updated Workflow v1",
            "expected_revision": '"$WF_EXPECTED_REVISION"',
            "definition": {
                "nodes": [
                    {"id": "n1", "type": "trigger", "name": "Webhook"},
                    {"id": "n2", "type": "action", "name": "Log", "config": {"action_type": "log", "message": "synthetic workflow check"}},
                    {"id": "n3", "type": "action", "name": "Updated Log", "config": {"action_type": "log", "message": "synthetic revision update"}}
                ],
                "edges": [
                    {"source": "n1", "target": "n2"},
                    {"source": "n2", "target": "n3"}
                ]
            },
            "changelog": "Added synthetic log node"
        }')
    HTTP_CODE=$(printf '%s\n' "$UPDATE_RESP" | tail -n1)
    BODY=$(printf '%s\n' "$UPDATE_RESP" | sed '$d')
    if [ "$HTTP_CODE" = "200" ] && printf '%s\n' "$BODY" | workflow_response_succeeded; then
        WF_EXPECTED_REVISION=$((WF_EXPECTED_REVISION + 1))
        log_success "更新版本成功 (HTTP $HTTP_CODE)"
        log_info "   本次成功写入后的 revision: $WF_EXPECTED_REVISION"
        PASSED=$((PASSED + 1))
    else
        VERSION_CONFIRMED=false
        log_fail "更新版本失败 (HTTP $HTTP_CODE)，停止发布，不重取最新 revision 重试"
        FAILED=$((FAILED + 1))
    fi
else
    log_info "   跳过（合成版本及 revision 未确认）"
fi

log_info "测试 5: 发布工作流版本"
if [ "$VERSION_CONFIRMED" = true ]; then
    PUBLISH_RESP=$(curl -s -w "\n%{http_code}" -X POST "$BASE_URL/api/workflows/versions/$WF_VERSION_ID/publish" \
        -H "Content-Type: application/json" \
        "${AUTH_HEADERS[@]}" \
        -d '{"expected_revision": '"$WF_EXPECTED_REVISION"'}')
    HTTP_CODE=$(printf '%s\n' "$PUBLISH_RESP" | tail -n1)
    BODY=$(printf '%s\n' "$PUBLISH_RESP" | sed '$d')
    if [ "$HTTP_CODE" = "200" ] && printf '%s\n' "$BODY" | workflow_response_succeeded; then
        WF_EXPECTED_REVISION=$((WF_EXPECTED_REVISION + 1))
        WF_PUBLISHED=true
        log_success "发布版本成功 (HTTP $HTTP_CODE)"
        log_info "   本次成功发布后的 revision: $WF_EXPECTED_REVISION"
        PASSED=$((PASSED + 1))
    else
        log_fail "发布版本失败 (HTTP $HTTP_CODE)"
        FAILED=$((FAILED + 1))
    fi
else
    log_info "   跳过（合成版本及 revision 未确认）"
fi

log_info "测试 6: 执行工作流"
if [ "$WF_PUBLISHED" = true ]; then
    EXEC_RESP=$(curl -s -w "\n%{http_code}" -X POST "$BASE_URL/api/workflows/execute" \
        -H "Content-Type: application/json" \
        "${AUTH_HEADERS[@]}" \
        -d '{
            "workflow_id": "'"$WF_WORKFLOW_ID"'",
            "trigger_payload": {
                "user_id": "u001",
                "message": "Hello, test"
            }
        }')
    HTTP_CODE=$(printf '%s\n' "$EXEC_RESP" | tail -n1)
    BODY=$(printf '%s\n' "$EXEC_RESP" | sed '$d')
    if [ "$HTTP_CODE" = "200" ] && printf '%s\n' "$BODY" | workflow_response_succeeded &&
        WF_EXEC_ID=$(printf '%s\n' "$BODY" | python3 -c '
import json, sys
execution_id = json.load(sys.stdin)["data"]["id"]
if type(execution_id) is not int or execution_id <= 0:
    sys.exit("响应执行 ID 无效")
print(execution_id)
'); then
        log_success "执行工作流成功 (HTTP $HTTP_CODE)"
        log_info "   执行 ID: $WF_EXEC_ID"
        PASSED=$((PASSED + 1))
    else
        log_fail "执行工作流失败 (HTTP $HTTP_CODE)"
        log_info "   响应: $BODY"
        FAILED=$((FAILED + 1))
    fi
else
    log_info "   跳过（本次合成流程未确认发布成功）"
fi

log_info "测试 7: 查询执行详情"
if [ -n "$WF_EXEC_ID" ]; then
    GET_EXEC_RESP=$(curl -s -w "\n%{http_code}" -X GET "$BASE_URL/api/workflows/executions/$WF_EXEC_ID" \
        "${AUTH_HEADERS[@]}")
    HTTP_CODE=$(echo "$GET_EXEC_RESP" | tail -n1)
    if [ "$HTTP_CODE" = "200" ]; then
        log_success "查询执行详情成功 (HTTP $HTTP_CODE)"
        PASSED=$((PASSED + 1))
    else
        log_fail "查询执行详情失败 (HTTP $HTTP_CODE)"
        FAILED=$((FAILED + 1))
    fi
else
    log_info "   跳过（执行 ID 不可用）"
fi

log_info "测试 8: 列出执行实例"
LIST_EXEC_RESP=$(curl -s -w "\n%{http_code}" -X GET "$BASE_URL/api/workflows/executions?workflow_id=$WF_WORKFLOW_ID&page=1&page_size=20" \
    "${AUTH_HEADERS[@]}")
HTTP_CODE=$(echo "$LIST_EXEC_RESP" | tail -n1)
if [ "$HTTP_CODE" = "200" ]; then
    log_success "列出执行实例成功 (HTTP $HTTP_CODE)"
    PASSED=$((PASSED + 1))
else
    log_fail "列出执行实例失败 (HTTP $HTTP_CODE)"
    FAILED=$((FAILED + 1))
fi

log_info "测试 9: 获取节点执行明细"
if [ -n "$WF_EXEC_ID" ]; then
    NODES_RESP=$(curl -s -w "\n%{http_code}" -X GET "$BASE_URL/api/workflows/executions/$WF_EXEC_ID/nodes" \
        "${AUTH_HEADERS[@]}")
    HTTP_CODE=$(echo "$NODES_RESP" | tail -n1)
    if [ "$HTTP_CODE" = "200" ]; then
        log_success "获取节点执行明细成功 (HTTP $HTTP_CODE)"
        PASSED=$((PASSED + 1))
    else
        log_fail "获取节点执行明细失败 (HTTP $HTTP_CODE)"
        FAILED=$((FAILED + 1))
    fi
else
    log_info "   跳过（执行 ID 不可用）"
fi

log_info "测试 10: 归档工作流版本"
if [ -n "$WF_VERSION_ID" ]; then
    ARCHIVE_RESP=$(curl -s -w "\n%{http_code}" -X POST "$BASE_URL/api/workflows/versions/$WF_VERSION_ID/archive" \
        "${AUTH_HEADERS[@]}")
    HTTP_CODE=$(echo "$ARCHIVE_RESP" | tail -n1)
    if [ "$HTTP_CODE" = "200" ]; then
        log_success "归档版本成功 (HTTP $HTTP_CODE)"
        PASSED=$((PASSED + 1))
    else
        log_fail "归档版本失败 (HTTP $HTTP_CODE)"
        FAILED=$((FAILED + 1))
    fi
else
    log_info "   跳过（版本 ID 不可用）"
fi

log_info "测试 11: 删除工作流版本"
if [ -n "$WF_VERSION_ID" ]; then
    DELETE_DRAFT_RESP=$(curl -s -w "\n%{http_code}" -X POST "$BASE_URL/api/workflows/versions" \
        -H "Content-Type: application/json" \
        "${AUTH_HEADERS[@]}" \
        -d '{
            "workflow_id": "'"$WF_WORKFLOW_ID"'",
            "name": "Synthetic unreferenced draft",
            "definition": {"nodes": [{"id": "start", "type": "trigger"}]},
            "created_by": "test-script"
        }')
    HTTP_CODE=$(printf '%s\n' "$DELETE_DRAFT_RESP" | tail -n1)
    BODY=$(printf '%s\n' "$DELETE_DRAFT_RESP" | sed '$d')
    if [ "$HTTP_CODE" = "200" ] && DELETE_SNAPSHOT=$(printf '%s\n' "$BODY" | workflow_version_snapshot); then
        read -r DELETE_VERSION_ID DELETE_REVISION <<< "$DELETE_SNAPSHOT"
        if [ "$DELETE_VERSION_ID" = "$WF_VERSION_ID" ]; then
            log_fail "待删除草稿不能复用执行版本 ID"
            exit 1
        fi
        log_info "   删除本次合成未引用草稿 ID: ${DELETE_VERSION_ID}，revision: $DELETE_REVISION"
        DELETE_RESP=$(curl -s -w "\n%{http_code}" -X DELETE "$BASE_URL/api/workflows/versions/$DELETE_VERSION_ID" \
            "${AUTH_HEADERS[@]}")
        HTTP_CODE=$(printf '%s\n' "$DELETE_RESP" | tail -n1)
        BODY=$(printf '%s\n' "$DELETE_RESP" | sed '$d')
    else
        HTTP_CODE="draft-create-failed"
    fi
    if [ "$HTTP_CODE" = "200" ] && printf '%s\n' "$BODY" | workflow_response_succeeded; then
        log_success "删除版本成功 (HTTP $HTTP_CODE)"
        PASSED=$((PASSED + 1))
    else
        log_fail "删除版本失败 (HTTP $HTTP_CODE)"
        FAILED=$((FAILED + 1))
    fi
else
    log_info "   跳过（版本 ID 不可用）"
fi

log_info "测试 12: 查询不存在的版本 (应返回 404)"
INVALID_RESP=$(curl -s -w "\n%{http_code}" -X GET "$BASE_URL/api/workflows/versions/99999" \
    "${AUTH_HEADERS[@]}")
HTTP_CODE=$(echo "$INVALID_RESP" | tail -n1)
if [ "$HTTP_CODE" = "404" ]; then
    log_success "查询不存在版本返回 404 (HTTP $HTTP_CODE)"
    PASSED=$((PASSED + 1))
else
    log_fail "查询不存在版本期望 404，得到 $HTTP_CODE"
    FAILED=$((FAILED + 1))
fi

echo ""
echo "=========================================="
echo " 测试结果汇总"
echo "=========================================="
echo -e " ${GREEN}通过: $PASSED${NC}"
echo -e " ${RED}失败: $FAILED${NC}"
TOTAL=$((PASSED + FAILED))
echo -e " 总计: $TOTAL"
echo ""

if [ "$FAILED" -gt 0 ]; then
    echo -e "${RED}部分测试失败，请检查日志${NC}"
    exit 1
else
    echo -e "${GREEN}所有测试通过！${NC}"
    exit 0
fi
