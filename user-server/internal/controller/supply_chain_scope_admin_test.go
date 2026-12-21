package controller

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

type scopeAdminServiceFake struct {
	actor    uint
	grant    service.SupplyChainScopeGrantRequest
	listUser uint
	listTen  uint
	listAgt  uint64
}

func (fake *scopeAdminServiceFake) Grant(_ context.Context, actor uint, request service.SupplyChainScopeGrantRequest) (*model.SupplyChainMatchScopeAuthorization, error) {
	fake.actor, fake.grant = actor, request
	return &model.SupplyChainMatchScopeAuthorization{ID: "scope-1", TenantID: request.TenantID, AgentID: request.AgentID}, nil
}
func (fake *scopeAdminServiceFake) Revoke(context.Context, uint, uint, string, string, uint) (*model.SupplyChainMatchScopeAuthorization, error) {
	return &model.SupplyChainMatchScopeAuthorization{Status: model.SupplyChainStatusRevoked}, nil
}
func (fake *scopeAdminServiceFake) List(_ context.Context, actorUserID, tenantID uint, agentID uint64) ([]model.SupplyChainMatchScopeAuthorization, error) {
	fake.listUser, fake.listTen, fake.listAgt = actorUserID, tenantID, agentID
	return []model.SupplyChainMatchScopeAuthorization{{ID: "scope-7", TenantID: tenantID, AgentID: agentID, AgentName: "agent-seven"}}, nil
}

func TestSupplyChainScopeAdminController_GrantUsesAuthenticatedIdentity(t *testing.T) {
	gin.SetMode(gin.TestMode)
	fake := &scopeAdminServiceFake{}
	controller := NewSupplyChainScopeAdminController(fake)
	request := httptest.NewRequest(http.MethodPost, "/supply-chain/match-scopes", strings.NewReader(`{"tenant_id":17,"agent_id":7,"account_ids":["31","32"],"reason":"approved","expires_at":"2026-12-31T00:00:00Z"}`))
	request.Header.Set("Content-Type", "application/json")
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = request
	ctx.Set("user_id", uint(23))
	ctx.Request = ctx.Request.WithContext(tenant.WithTenantID(ctx.Request.Context(), 17))
	controller.Grant(ctx)
	if fake.actor != 23 || fake.grant.TenantID != 17 || fake.grant.AgentID != 7 || len(fake.grant.AccountIDs) != 2 || fake.grant.ExpiresAt == nil {
		t.Fatalf("authenticated actor/tenant and grant request were not passed: actor=%d request=%+v", fake.actor, fake.grant)
	}
}

func TestSupplyChainScopeAdminController_ListFiltersByAgent(t *testing.T) {
	gin.SetMode(gin.TestMode)
	fake := &scopeAdminServiceFake{}
	controller := NewSupplyChainScopeAdminController(fake)
	request := httptest.NewRequest(http.MethodGet, "/supply-chain/match-scopes?agent_id=7", nil)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = request
	ctx.Set("user_id", uint(23))
	ctx.Request = ctx.Request.WithContext(tenant.WithTenantID(ctx.Request.Context(), 17))
	controller.List(ctx)
	if recorder.Code != http.StatusOK || fake.listUser != 23 || fake.listTen != 17 || fake.listAgt != 7 {
		t.Fatalf("list filter not passed: code=%d user=%d tenant=%d agent=%d body=%s", recorder.Code, fake.listUser, fake.listTen, fake.listAgt, recorder.Body.String())
	}
	invalidRequest := httptest.NewRequest(http.MethodGet, "/supply-chain/match-scopes?agent_id=abc", nil)
	invalidRecorder := httptest.NewRecorder()
	invalidCtx, _ := gin.CreateTestContext(invalidRecorder)
	invalidCtx.Request = invalidRequest
	invalidCtx.Set("user_id", uint(23))
	invalidCtx.Request = invalidCtx.Request.WithContext(tenant.WithTenantID(invalidCtx.Request.Context(), 17))
	controller.List(invalidCtx)
	if invalidRecorder.Code != http.StatusBadRequest {
		t.Fatalf("invalid agent filter must return 400, got %d", invalidRecorder.Code)
	}
}
