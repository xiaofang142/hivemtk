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
	actor uint
	grant service.SupplyChainScopeGrantRequest
}

func (fake *scopeAdminServiceFake) Grant(_ context.Context, actor uint, request service.SupplyChainScopeGrantRequest) (*model.SupplyChainMatchScopeAuthorization, error) {
	fake.actor, fake.grant = actor, request
	return &model.SupplyChainMatchScopeAuthorization{ID: "scope-1", TenantID: request.TenantID}, nil
}
func (fake *scopeAdminServiceFake) Revoke(context.Context, uint, uint, string, string, uint) (*model.SupplyChainMatchScopeAuthorization, error) {
	return &model.SupplyChainMatchScopeAuthorization{Status: model.SupplyChainStatusRevoked}, nil
}
func (fake *scopeAdminServiceFake) List(context.Context, uint, uint) ([]model.SupplyChainMatchScopeAuthorization, error) {
	return nil, nil
}

func TestSupplyChainScopeAdminController_GrantUsesAuthenticatedIdentity(t *testing.T) {
	gin.SetMode(gin.TestMode)
	fake := &scopeAdminServiceFake{}
	controller := NewSupplyChainScopeAdminController(fake)
	request := httptest.NewRequest(http.MethodPost, "/supply-chain/match-scopes", strings.NewReader(`{"tenant_id":17,"group_id":"g1","account_ids":["31"],"reason":"approved","version":1}`))
	request.Header.Set("Content-Type", "application/json")
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = request
	ctx.Set("user_id", uint(23))
	ctx.Request = ctx.Request.WithContext(tenant.WithTenantID(ctx.Request.Context(), 17))
	controller.Grant(ctx)
	if fake.actor != 23 || fake.grant.TenantID != 17 || len(fake.grant.AccountIDs) != 1 {
		t.Fatalf("authenticated actor/tenant and grant request were not passed: actor=%d request=%+v", fake.actor, fake.grant)
	}
}
