package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

type customerOriginControllerResponse struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func customerOriginControllerRouter(ctl *CustomerOriginController, role string, tenantID uint) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(ctx *gin.Context) {
		ctx.Set("role", role)
		ctx.Set("user_id", uint(7))
		ctx.Set("username", "origin-admin")
		if tenantID > 0 {
			ctx.Request = ctx.Request.WithContext(tenant.WithTenantID(ctx.Request.Context(), tenantID))
		}
		ctx.Next()
	})
	group := router.Group("/api/manage/crm/customer-origin", middleware.RequireAdminMiddleware())
	group.GET("/preview", ctl.Preview)
	group.POST("/execute", ctl.Execute)
	group.POST("/rollback", ctl.Rollback)
	group.GET("/batches", ctl.ListBatches)
	group.GET("/batches/:id", ctl.GetBatch)
	return router
}

func customerOriginControllerRequest(t *testing.T, router *gin.Engine, method, path string, body any) (*httptest.ResponseRecorder, customerOriginControllerResponse) {
	t.Helper()
	var reader *bytes.Reader
	if body == nil {
		reader = bytes.NewReader(nil)
	} else {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(encoded)
	}
	request := httptest.NewRequest(method, path, reader)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	var response customerOriginControllerResponse
	_ = json.Unmarshal(recorder.Body.Bytes(), &response)
	return recorder, response
}

func TestCustomerOriginControllerAdminEndpointsAndPermissions(t *testing.T) {
	database := testutil.NewTestDB(t,
		&model.Customer{},
		&model.MessageHub{},
		&model.OperationLog{},
		&model.CustomerOriginRepairBatch{},
		&model.CustomerOriginRepairItem{},
	)
	ctx := tenant.WithTenantID(context.Background(), 18)
	base := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	wrongFirst := base.Add(3 * time.Hour)
	wrongLast := base.Add(4 * time.Hour)
	customer := &model.Customer{
		TenantID: 18, ID: "cust-ctrl", Name: "控制器客户", UnifiedID: "wechat:wx-ctrl", WechatOpenID: "wx-ctrl",
		SourceChannel: "wechat", SourceAccountID: "acc-101", SourceConversationID: "conv-ctrl",
		SourceMessageID: "old-ctrl", FirstTouchAt: &wrongFirst, LastTouchAt: &wrongLast, Tags: "[]", ChurnRisk: "low",
	}
	if err := database.WithContext(ctx).Create(customer).Error; err != nil {
		t.Fatal(err)
	}
	older := &model.MessageHub{
		TenantID: 18, GroupCode: "wechat", AccountID: "acc-101", ConversationID: "conv-ctrl", MsgID: "msg-old",
		Direction: "inbound", MsgType: "text", SenderID: "wx-ctrl", SenderName: "控制器客户", SentAt: base.Add(time.Hour),
		OccurredAt: &base, Content: "旧消息",
	}
	newer := &model.MessageHub{
		TenantID: 18, GroupCode: "wechat", AccountID: "acc-101", ConversationID: "conv-ctrl", MsgID: "msg-new",
		Direction: "inbound", MsgType: "text", SenderID: "wx-ctrl", SenderName: "控制器客户", SentAt: base.Add(2 * time.Hour), Content: "新消息",
	}
	if err := database.WithContext(ctx).Create(&[]*model.MessageHub{newer, older}).Error; err != nil {
		t.Fatal(err)
	}
	ctl := NewCustomerOriginControllerWithService(service.NewCustomerOriginRepairService())
	adminRouter := customerOriginControllerRouter(ctl, "admin", 18)
	recorder, response := customerOriginControllerRequest(t, adminRouter, http.MethodGet, "/api/manage/crm/customer-origin/preview?customer_id="+customer.ID, nil)
	if recorder.Code != http.StatusOK || response.Code != 0 {
		t.Fatalf("preview failed: status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	var preview service.CustomerOriginRepairReport
	if err := json.Unmarshal(response.Data, &preview); err != nil {
		t.Fatal(err)
	}
	if preview.Repairable != 1 || preview.Changed != 0 || len(preview.Items) != 1 || preview.Items[0].Suggested == nil {
		t.Fatalf("unexpected preview report: %+v", preview)
	}
	recorder, response = customerOriginControllerRequest(t, adminRouter, http.MethodPost, "/api/manage/crm/customer-origin/execute", map[string]any{"customer_id": customer.ID, "request_id": "ctrl-req-1"})
	if recorder.Code != http.StatusOK || response.Code != 0 {
		t.Fatalf("execute failed: status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	var executed service.CustomerOriginRepairReport
	if err := json.Unmarshal(response.Data, &executed); err != nil {
		t.Fatal(err)
	}
	if executed.BatchID == "" || executed.Changed != 1 || executed.Items[0].ApplicationStatus != "applied" {
		t.Fatalf("unexpected execute report: %+v", executed)
	}
	recorder, response = customerOriginControllerRequest(t, adminRouter, http.MethodPost, "/api/manage/crm/customer-origin/rollback", map[string]any{"batch_id": executed.BatchID, "reason": "控制器测试"})
	if recorder.Code != http.StatusOK || response.Code != 0 {
		t.Fatalf("rollback failed: status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	var rolledBack service.CustomerOriginRepairReport
	if err := json.Unmarshal(response.Data, &rolledBack); err != nil {
		t.Fatal(err)
	}
	if rolledBack.RolledBack != 1 || rolledBack.RollbackSkipped != 0 {
		t.Fatalf("unexpected rollback report: %+v", rolledBack)
	}
	recorder, response = customerOriginControllerRequest(t, adminRouter, http.MethodGet, "/api/manage/crm/customer-origin/batches", nil)
	if recorder.Code != http.StatusOK || response.Code != 0 {
		t.Fatalf("batch list failed: status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	var batchList struct {
		List  []*model.CustomerOriginRepairBatch `json:"list"`
		Total int64                              `json:"total"`
	}
	if err := json.Unmarshal(response.Data, &batchList); err != nil || batchList.Total != 1 || len(batchList.List) != 1 {
		t.Fatalf("unexpected batch list: %s err=%v", string(response.Data), err)
	}
	recorder, response = customerOriginControllerRequest(t, adminRouter, http.MethodGet, "/api/manage/crm/customer-origin/batches/"+executed.BatchID, nil)
	if recorder.Code != http.StatusOK || response.Code != 0 {
		t.Fatalf("batch detail failed: status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	var detail service.CustomerOriginRepairBatchDetail
	if err := json.Unmarshal(response.Data, &detail); err != nil || detail.Batch == nil || len(detail.Items) != 1 || detail.Items[0].Status != "rolled_back" {
		t.Fatalf("unexpected batch detail: %s err=%v", string(response.Data), err)
	}
	recorder, _ = customerOriginControllerRequest(t, adminRouter, http.MethodGet, "/api/manage/crm/customer-origin/preview?cursor=invalid", nil)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("invalid cursor must be 400: status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	recorder, _ = customerOriginControllerRequest(t, adminRouter, http.MethodGet, "/api/manage/crm/customer-origin/batches/missing-batch", nil)
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("missing batch must be 404: status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	staffRouter := customerOriginControllerRouter(ctl, "staff", 18)
	recorder, _ = customerOriginControllerRequest(t, staffRouter, http.MethodGet, "/api/manage/crm/customer-origin/preview", nil)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("non-admin must be forbidden: status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	noTenantRouter := customerOriginControllerRouter(ctl, "admin", 0)
	recorder, _ = customerOriginControllerRequest(t, noTenantRouter, http.MethodGet, "/api/manage/crm/customer-origin/preview", nil)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("missing tenant must be forbidden: status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}
