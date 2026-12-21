package controller

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

type employeeActionControllerServiceStub struct {
	request service.SupplyChainEmployeeActionRequest
	err     error
}

func (stub *employeeActionControllerServiceStub) RecordSupplyChainEmployeeAction(_ context.Context, request service.SupplyChainEmployeeActionRequest) (*model.SupplyChainEmployeeAction, error) {
	stub.request = request
	if stub.err != nil {
		return nil, stub.err
	}
	return &model.SupplyChainEmployeeAction{ID: "action-1", Action: request.Action}, nil
}

func TestSupplyChainEmployeeActionController_FillsAuthenticatedTenantAndActor(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &employeeActionControllerServiceStub{}
	actionController := NewSupplyChainEmployeeActionController(stub)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest("POST", "/api/supply-chain/notifications/notification-1/actions", bytes.NewBufferString(`{"action":"dismissed","customer_id":"customer-1","reason":"不匹配"}`))
	ctx.Request.Header.Set("Content-Type", "application/json")
	ctx.Params = gin.Params{{Key: "notification_id", Value: "notification-1"}}
	ctx.Set("user_id", uint(23))
	ctx.Request = ctx.Request.WithContext(tenant.WithTenantID(ctx.Request.Context(), 19))
	actionController.Record(ctx)
	if recorder.Code != 200 {
		t.Fatalf("合法动作请求应成功，状态码 %d，响应 %s", recorder.Code, recorder.Body.String())
	}
	if stub.request.TenantID != 19 || stub.request.ActorUserID != 23 || stub.request.NotificationID != "notification-1" || stub.request.Action != "dismissed" || stub.request.Reason != "不匹配" {
		t.Fatalf("控制器必须从认证上下文填充租户和员工身份: %+v", stub.request)
	}
}

func TestSupplyChainEmployeeActionController_DenialIsForbiddenNotUnauthorized(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &employeeActionControllerServiceStub{err: service.ErrSupplyChainEmployeeActionUnavailable}
	actionController := NewSupplyChainEmployeeActionController(stub)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest("POST", "/api/supply-chain/notifications/notification-1/actions", bytes.NewBufferString(`{"action":"opened"}`))
	ctx.Request.Header.Set("Content-Type", "application/json")
	ctx.Params = gin.Params{{Key: "notification_id", Value: "notification-1"}}
	ctx.Set("user_id", uint(23))
	ctx.Request = ctx.Request.WithContext(tenant.WithTenantID(ctx.Request.Context(), 19))
	actionController.Record(ctx)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("授权拒绝应返回 403 而不是 401 触发登出，状态码 %d", recorder.Code)
	}
}
