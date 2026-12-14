package controller

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

func TestPublicErrorResponse_WrappedEditionError(t *testing.T) {
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPut, "/api/channels/edition", nil)
	err := fmt.Errorf("private edition detail: %w", service.ErrTenantEditionInvalid)
	NewChannelEditionController(nil).respondError(ctx, err, "更新版本类型失败")
	assertPublicError(t, recorder, http.StatusBadRequest, utils.ErrorCodeInvalidParameter, "版本类型只能是 opensource 或 custom")
}

func TestPublicErrorResponse_JourneyUnavailable(t *testing.T) {
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/message-journey", nil)
	NewMessageJourneyController(service.NewMessageJourneyService(nil)).Snapshot(ctx)
	assertPublicError(t, recorder, http.StatusServiceUnavailable, utils.ErrorCodeServiceUnavailable, "消息旅程读数不可用，请稍后重试")
}

func TestPublicErrorResponse_InvalidWorkflowAction(t *testing.T) {
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	body := `{"workflow_id":"draft","name":"草稿","definition":{"nodes":[{"id":"a","type":"action","config":{"action_type":"private-action"}}]}}`
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/workflows/versions", strings.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")
	workflow := service.NewWorkflowOrchestratorService(nil, nil, nil)
	NewWorkflowOrchestratorController(workflow).CreateVersion(ctx)
	assertPublicError(t, recorder, http.StatusBadRequest, utils.ErrorCodeInvalidParameter, "工作流定义无效，请检查节点、动作和连线")
}

func assertPublicError(t *testing.T, recorder *httptest.ResponseRecorder, status int, code utils.ErrorCode, message string) {
	t.Helper()
	var result struct {
		Code    utils.ErrorCode `json:"code"`
		Message string          `json:"message"`
		Data    any             `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
		t.Fatalf("错误响应无法解析：%v", err)
	}
	if recorder.Code != status || result.Code != code || result.Message != message || result.Data != nil {
		t.Fatalf("期望 HTTP %d、错误码 %s、提示 %q 且无附加数据，实际 HTTP %d %s", status, code, message, recorder.Code, recorder.Body.String())
	}
}
