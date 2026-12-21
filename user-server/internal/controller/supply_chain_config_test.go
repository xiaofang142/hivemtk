package controller

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

type configServiceStub struct {
	actor        uint
	request      any
	tenantID     uint
	accountID    string
	createResult *model.SupplyChainAgent
	err          error
}

func (stub *configServiceStub) ListAgents(context.Context, uint, uint) ([]model.SupplyChainAgent, error) {
	return nil, stub.err
}
func (stub *configServiceStub) CreateAgent(_ context.Context, actor uint, request service.SupplyChainAgentCreateRequest) (*model.SupplyChainAgent, error) {
	stub.actor, stub.request = actor, request
	return stub.createResult, stub.err
}
func (stub *configServiceStub) UpdateAgent(context.Context, uint, service.SupplyChainAgentUpdateRequest) (*model.SupplyChainAgent, error) {
	return nil, stub.err
}
func (stub *configServiceStub) ListBindings(context.Context, uint, uint) ([]model.SupplyChainAccountBinding, error) {
	return nil, stub.err
}
func (stub *configServiceStub) UpdateBinding(context.Context, uint, service.SupplyChainBindingUpdateRequest) (*model.SupplyChainAccountBinding, error) {
	return nil, stub.err
}
func (stub *configServiceStub) SaveAccountBinding(_ context.Context, actor uint, request service.SupplyChainAccountBindingSaveRequest) (*model.SupplyChainAccountBinding, error) {
	stub.actor, stub.request = actor, request
	return nil, stub.err
}
func (stub *configServiceStub) PreviewBinding(_ context.Context, tenantID, actor uint, accountID string) (*service.SupplyChainConfigPreview, error) {
	stub.tenantID, stub.actor, stub.accountID = tenantID, actor, accountID
	return nil, stub.err
}
func (stub *configServiceStub) DeleteAgent(_ context.Context, actor uint, request service.SupplyChainAgentDeleteRequest) error {
	stub.actor, stub.request = actor, request
	return stub.err
}

func supplyChainConfigTestContext(method, target, body string, tenantID uint) (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	request := httptest.NewRequest(method, target, strings.NewReader(body))
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	ctx.Request = request.WithContext(tenant.WithTenantID(request.Context(), tenantID))
	ctx.Set("user_id", uint(23))
	return ctx, recorder
}

func TestSupplyChainConfigController_CreateUsesAuthenticatedIdentityAndDefaultsTenant(t *testing.T) {
	stub := &configServiceStub{createResult: &model.SupplyChainAgent{ID: 101, TenantID: 17, Status: model.SupplyChainStatusDisabled, Version: 1}}
	controller := NewSupplyChainConfigController(stub)
	ctx, recorder := supplyChainConfigTestContext(http.MethodPost, "/supply-chain/config/agents", `{"name":"合成智能体","reason":"approved"}`, 17)
	controller.CreateAgent(ctx)
	if recorder.Code != http.StatusOK {
		t.Fatalf("create should succeed, status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	request, ok := stub.request.(service.SupplyChainAgentCreateRequest)
	if !ok || stub.actor != 23 || request.TenantID != 17 || request.Name != "合成智能体" {
		t.Fatalf("authenticated identity and defaulted tenant were not passed: actor=%d request=%+v", stub.actor, stub.request)
	}
}

func TestSupplyChainConfigController_DeleteAgentUsesPathIdentityAndBody(t *testing.T) {
	stub := &configServiceStub{}
	controller := NewSupplyChainConfigController(stub)
	ctx, recorder := supplyChainConfigTestContext(http.MethodDelete, "/supply-chain/config/agents/101", `{"expected_version":3,"reason":"撤销"}`, 17)
	ctx.Params = gin.Params{{Key: "agent_id", Value: "101"}}
	controller.DeleteAgent(ctx)
	if recorder.Code != http.StatusOK {
		t.Fatalf("delete should succeed, status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	request, ok := stub.request.(service.SupplyChainAgentDeleteRequest)
	if !ok || stub.actor != 23 || request.TenantID != 17 || request.AgentID != 101 || request.ExpectedVersion != 3 || request.Reason != "撤销" {
		t.Fatalf("delete must bind path and body with authenticated identity: actor=%d request=%+v", stub.actor, stub.request)
	}
}

func TestSupplyChainConfigController_DeleteAgentRejectsInvalidPathAndMapsErrors(t *testing.T) {
	controller := NewSupplyChainConfigController(&configServiceStub{})
	ctx, recorder := supplyChainConfigTestContext(http.MethodDelete, "/supply-chain/config/agents/abc", `{"expected_version":3,"reason":"撤销"}`, 17)
	ctx.Params = gin.Params{{Key: "agent_id", Value: "abc"}}
	controller.DeleteAgent(ctx)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("invalid agent id must be bad request, status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	cases := []struct {
		name   string
		err    error
		status int
	}{
		{name: "forbidden", err: service.ErrSupplyChainConfigAdminForbidden, status: http.StatusForbidden},
		{name: "unavailable", err: service.ErrSupplyChainConfigUnavailable, status: http.StatusUnauthorized},
		{name: "invalid", err: service.ErrSupplyChainConfigInvalid, status: http.StatusBadRequest},
		{name: "conflict", err: service.ErrSupplyChainConfigVersionConflict, status: http.StatusConflict},
		{name: "notfound", err: service.ErrSupplyChainConfigNotFound, status: http.StatusNotFound},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			stub := &configServiceStub{err: test.err}
			controller := NewSupplyChainConfigController(stub)
			ctx, recorder := supplyChainConfigTestContext(http.MethodDelete, "/supply-chain/config/agents/101", `{"expected_version":3,"reason":"撤销"}`, 17)
			ctx.Params = gin.Params{{Key: "agent_id", Value: "101"}}
			controller.DeleteAgent(ctx)
			if recorder.Code != test.status {
				t.Fatalf("expected status %d, got %d body=%s", test.status, recorder.Code, recorder.Body.String())
			}
			request, ok := stub.request.(service.SupplyChainAgentDeleteRequest)
			if !ok || stub.actor != 23 || request.AgentID != 101 || request.ExpectedVersion != 3 {
				t.Fatalf("failed delete must pass parsed request: actor=%d request=%+v", stub.actor, stub.request)
			}
		})
	}
}

func TestSupplyChainConfigController_MapsDomainErrorsAndPreviewQuery(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		status int
	}{
		{name: "forbidden", err: service.ErrSupplyChainConfigAdminForbidden, status: http.StatusForbidden},
		{name: "unavailable", err: service.ErrSupplyChainConfigUnavailable, status: http.StatusUnauthorized},
		{name: "invalid", err: service.ErrSupplyChainConfigInvalid, status: http.StatusBadRequest},
		{name: "conflict", err: service.ErrSupplyChainConfigVersionConflict, status: http.StatusConflict},
		{name: "notfound", err: service.ErrSupplyChainConfigNotFound, status: http.StatusNotFound},
		{name: "unexpected", err: errors.New("synthetic storage failure"), status: http.StatusInternalServerError},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			stub := &configServiceStub{err: test.err}
			controller := NewSupplyChainConfigController(stub)
			ctx, recorder := supplyChainConfigTestContext(http.MethodGet, "/supply-chain/config/bindings/preview?channel_account_id=31", "", 17)
			controller.PreviewBinding(ctx)
			if recorder.Code != test.status {
				t.Fatalf("expected status %d, got %d body=%s", test.status, recorder.Code, recorder.Body.String())
			}
			if stub.actor != 23 || stub.tenantID != 17 || stub.accountID != "31" {
				t.Fatalf("preview must pass authenticated identity and query account: %+v", stub)
			}
		})
	}
}
