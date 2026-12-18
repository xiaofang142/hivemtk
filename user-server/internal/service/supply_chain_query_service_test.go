package service_test

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/service"
)

type supplyChainQueryDataProviderStub struct {
	input     service.SupplyChainQueryInput
	loadCalls int
}

func (stub *supplyChainQueryDataProviderStub) LoadSupplyChainQueryInput(_ context.Context, _ uint, _ service.SupplyChainQueryRequest) (service.SupplyChainQueryInput, error) {
	stub.loadCalls++
	return stub.input, nil
}

func TestSupplyChainQueryService_BindsAuthenticatedViewerBeforeProjection(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	ctx := tenant.WithTenantID(context.Background(), 31)
	providerStub := &supplyChainQueryDataProviderStub{}
	queryService := service.NewSupplyChainQueryService(providerStub)
	request := service.SupplyChainQueryRequest{
		TenantID: 31, UserID: 47, AccountIDs: []string{"account-1"},
		Surface:    service.SupplyChainQuerySurfaceSearch,
		Pagination: service.SupplyChainQueryPagination{BuyerPage: 1, BuyerPageSize: 10, SellerPage: 1, SellerPageSize: 10},
	}
	providerStub.input = service.SupplyChainQueryInput{
		Surface: service.SupplyChainQuerySurfaceAssistant,
		Viewer: service.SupplyChainQueryViewerScope{
			TenantID: 31, UserID: 47, AccountIDs: []string{"account-1"},
		},
		Proofs: service.SupplyChainQueryPermissionProofs{
			Tenant: service.SupplyChainQueryTenantPermissionProof{TenantID: 31, Current: true},
			Accounts: []service.SupplyChainQueryAccountPermissionProof{{
				TenantID: 31, ViewerUserID: 47, AccountID: "account-1", Current: true, Allowed: true,
			}},
		},
		Task:       service.SupplyChainQueryTaskState{TenantID: 31, Status: "none"},
		Pagination: service.SupplyChainQueryPagination{BuyerPage: 1, BuyerPageSize: 10, SellerPage: 1, SellerPageSize: 10},
	}
	projection, err := queryService.QuerySupplyChain(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if projection.Surface != service.SupplyChainQuerySurfaceSearch || projection.TenantID != 31 {
		t.Fatalf("服务必须使用认证请求的 surface/租户而非数据源值: %+v", projection)
	}
	if providerStub.loadCalls != 1 {
		t.Fatal("应调用一次数据源")
	}
	_, err = queryService.QuerySupplyChain(ctx, service.SupplyChainQueryRequest{
		TenantID: 32, UserID: 47, Surface: service.SupplyChainQuerySurfaceSearch,
		Pagination: request.Pagination,
	})
	if !errors.Is(err, service.ErrSupplyChainQueryScopeInvalid) && !errors.Is(err, service.ErrSupplyChainQueryInputInvalid) {
		t.Fatalf("跨租户查询必须失败关闭，实际错误: %v", err)
	}
	if providerStub.loadCalls != 1 {
		t.Fatal("校验失败不得调用数据源")
	}
}
