package controller

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func controllerTenantContext(t *testing.T) (context.Context, *httptest.ResponseRecorder, *gin.Context, func(int, string, uint)) {
	t.Helper()
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })
	db := testutil.NewTestDB(t,
		&model.SystemUser{}, &model.BusinessAccountAuthorization{}, &model.ChannelAccountAuthorization{},
		&model.OperationLog{}, &model.Customer{}, &model.FollowUpReminder{}, &model.AIInsightDraft{},
		&model.FollowupRecord{}, &model.Company{}, &model.CustomerCompanyRelation{}, &model.Contact{}, &model.Opportunity{},
	)
	if db == nil {
		t.Fatal("测试库不可用")
	}
	sys := tenant.WithSystemScope(context.Background())
	if err := db.WithContext(sys).Create(&model.SystemUser{TenantID: 6401, ID: 7, Username: "staff7", Password: "x", Role: "staff", Enabled: true, Status: 1}).Error; err != nil {
		t.Fatalf("准备员工失败: %v", err)
	}
	return tenant.WithTenantID(context.Background(), 6401), nil, nil, nil
}

func controllerRequest(t *testing.T, ctx context.Context, method, path, body string, withUser bool, uid uint) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(method, path, bytes.NewBufferString(body))
	c.Request = c.Request.WithContext(ctx)
	c.Request.Header.Set("Content-Type", "application/json")
	if withUser {
		c.Set("user_id", uid)
		c.Set("username", "staff7")
	}
	return c, rec
}

func TestProfileReportController_ForbidsEmptyScopeAndInvalidDownload(t *testing.T) {
	ctx, _, _, _ := controllerTenantContext(t)
	ctrl := NewProfileReportController()
	c, rec := controllerRequest(t, ctx, http.MethodPost, "/api/manage/crm/reports/profile", `{}`, true, 7)
	ctrl.Generate(c)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("无授权范围生成应 403，实际 %d body=%s", rec.Code, rec.Body.String())
	}
	c, rec = controllerRequest(t, ctx, http.MethodGet, "/api/manage/crm/reports/profile/download?key=missing", "", true, 7)
	ctrl.Download(c)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("非法报告 key 下载应 403，实际 %d body=%s", rec.Code, rec.Body.String())
	}
	c, rec = controllerRequest(t, ctx, http.MethodPost, "/api/manage/crm/reports/profile", `{}`, false, 0)
	ctrl.Generate(c)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("未登录生成应 401，实际 %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestCRMAssistantController_AskFailsClosedAndActionZeroWrite(t *testing.T) {
	ctx, _, _, _ := controllerTenantContext(t)
	ctrl := NewCRMAssistantController()
	c, rec := controllerRequest(t, ctx, http.MethodPost, "/api/manage/crm/assistant/ask", `{"session_id":"http-s-1","question":"查一下客户","tool_calls":[{"name":"send_message"},{"name":"crm.query_customer","account_id":"acc-out"}]}`, true, 7)
	ctrl.Ask(c)
	if rec.Code != http.StatusOK {
		t.Fatalf("无证据助手请求应返回显式降级: %d body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"status":"degraded_no_evidence"`) || !strings.Contains(body, `"text":""`) {
		t.Fatalf("无证据不得生成回答: %s", body)
	}
	c, rec = controllerRequest(t, ctx, http.MethodPost, "/api/manage/crm/assistant/ask", `{"question":""}`, true, 7)
	ctrl.Ask(c)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("空问题应 400，实际 %d body=%s", rec.Code, rec.Body.String())
	}
	c, rec = controllerRequest(t, ctx, http.MethodPost, "/api/manage/crm/assistant/actions/confirm", `{"request_id":"http-req-1","customer_id":"c-1","evidence":[]}`, true, 7)
	ctrl.ConfirmAction(c)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("缺引用行动确认应 400，实际 %d body=%s", rec.Code, rec.Body.String())
	}
	c, rec = controllerRequest(t, ctx, http.MethodPost, "/api/manage/crm/assistant/actions/confirm", `{"request_id":"http-req-1"}`, false, 0)
	ctrl.ConfirmAction(c)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("未登录行动确认应 401，实际 %d body=%s", rec.Code, rec.Body.String())
	}
}
