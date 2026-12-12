package controller

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func TestSalesCockpit_CanceledQueryDoesNotReturnSuccessfulStatistics(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	testutil.NewTestDB(t, &model.LLMRoutingLog{}, &model.SOPExecution{}, &model.RagQueryLog{},
		&model.ReachJob{}, &model.PlatformAccount{}, &model.IntentRecord{}, &model.MessageTrace{})
	tenantContext := tenant.WithTenantID(context.Background(), 861)
	baselineRecorder := httptest.NewRecorder()
	baselineContext, _ := gin.CreateTestContext(baselineRecorder)
	baselineContext.Request = httptest.NewRequest(http.MethodGet, "/api/ai/sales-cockpit", nil).WithContext(tenantContext)
	ctl := NewSalesCockpitController()
	ctl.GetCockpit(baselineContext)
	if baselineRecorder.Code != http.StatusOK {
		t.Fatalf("取消前必须能够正常读取统计，实际 HTTP%d 响应=%s", baselineRecorder.Code, baselineRecorder.Body.String())
	}
	ctx, cancel := context.WithCancel(tenantContext)
	cancel()
	recorder := httptest.NewRecorder()
	requestContext, _ := gin.CreateTestContext(recorder)
	requestContext.Request = httptest.NewRequest(http.MethodGet, "/api/ai/sales-cockpit", nil).WithContext(ctx)
	ctl.GetCockpit(requestContext)
	var body map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if recorder.Code != http.StatusInternalServerError || body["code"] != "INTERNAL_ERROR_6002" || body["data"] != nil {
		t.Fatalf("查询失败必须 HTTP500 且无统计，实际 HTTP%d 响应=%s", recorder.Code, recorder.Body.String())
	}
}

func TestSalesCockpit_QueryFailureReturnsSafeServerError(t *testing.T) {
	database := testutil.NewTestDB(t, &model.LLMRoutingLog{})
	queryFailure := errors.New("private_cockpit_marker: column secret_column does not exist (SQLSTATE 42703)")
	if err := database.Callback().Query().Before("gorm:query").Register("test:cockpit_query_failure", func(query *gorm.DB) {
		query.AddError(queryFailure)
	}); err != nil {
		t.Fatal(err)
	}
	recorder := httptest.NewRecorder()
	requestContext, _ := gin.CreateTestContext(recorder)
	requestContext.Request = httptest.NewRequest(http.MethodGet, "/api/ai/sales-cockpit", nil).
		WithContext(tenant.WithTenantID(context.Background(), 861))
	NewSalesCockpitController().GetCockpit(requestContext)
	var body map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if recorder.Code != http.StatusInternalServerError || body["code"] != "INTERNAL_ERROR_6002" || body["data"] != nil {
		t.Fatalf("查询故障不得返回成功统计，HTTP%d 响应=%s", recorder.Code, recorder.Body.String())
	}
	for _, detail := range []string{"private_cockpit_marker", "SQLSTATE", "secret_column", "llm_routing_logs"} {
		if strings.Contains(recorder.Body.String(), detail) {
			t.Fatalf("响应泄漏查询细节 %q: %s", detail, recorder.Body.String())
		}
	}
}

func TestSalesCockpit_ValidEmptyDatabaseReturnsSuccessfulZeroStatistics(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	testutil.NewTestDB(t, &model.LLMRoutingLog{}, &model.SOPExecution{}, &model.RagQueryLog{},
		&model.ReachJob{}, &model.PlatformAccount{}, &model.IntentRecord{}, &model.MessageTrace{})
	recorder := httptest.NewRecorder()
	requestContext, _ := gin.CreateTestContext(recorder)
	requestContext.Request = httptest.NewRequest(http.MethodGet, "/api/ai/sales-cockpit", nil).
		WithContext(tenant.WithTenantID(context.Background(), 861))
	NewSalesCockpitController().GetCockpit(requestContext)
	var body struct {
		Code int `json:"code"`
		Data struct {
			React struct {
				TotalRuns int `json:"totalRuns"`
			} `json:"react"`
			LLMRoutes []map[string]any `json:"llmRoutes"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if recorder.Code != http.StatusOK || body.Code != 0 || body.Data.React.TotalRuns != 0 || body.Data.LLMRoutes == nil || len(body.Data.LLMRoutes) != 0 {
		t.Fatalf("正常空库必须保留成功零统计，HTTP%d 响应=%s", recorder.Code, recorder.Body.String())
	}
}
