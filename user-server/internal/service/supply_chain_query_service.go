package service

import (
	"context"

	"hivemtk-user/internal/pkg/tenant"
)

type SupplyChainQueryRequest struct {
	TenantID          uint
	UserID            uint
	AccountIDs        []string
	Surface           string
	SearchMode        string
	Target            *SupplyChainQueryTarget
	Filters           SupplyChainQueryFilters
	Pagination        SupplyChainQueryPagination
	IncludeHistorical bool
}

type SupplyChainQueryDataProvider interface {
	LoadSupplyChainQueryInput(context.Context, uint, SupplyChainQueryRequest) (SupplyChainQueryInput, error)
}

type SupplyChainQueryService interface {
	QuerySupplyChain(context.Context, SupplyChainQueryRequest) (*SupplyChainQueryProjection, error)
}

type supplyChainQueryService struct {
	provider SupplyChainQueryDataProvider
}

func NewSupplyChainQueryService(provider SupplyChainQueryDataProvider) SupplyChainQueryService {
	return &supplyChainQueryService{provider: provider}
}

func (service *supplyChainQueryService) QuerySupplyChain(ctx context.Context, request SupplyChainQueryRequest) (*SupplyChainQueryProjection, error) {
	contextTenantID, ok := tenant.FromContext(ctx)
	if service == nil || service.provider == nil || ctx == nil || tenant.IsSystemScope(ctx) || !ok || contextTenantID == 0 || contextTenantID != request.TenantID || request.TenantID == 0 || request.UserID == 0 {
		return nil, ErrSupplyChainQueryScopeInvalid
	}
	request.AccountIDs = append([]string(nil), request.AccountIDs...)
	if request.Target != nil {
		targetCopy := *request.Target
		request.Target = &targetCopy
	}
	loaded, err := service.provider.LoadSupplyChainQueryInput(ctx, request.TenantID, request)
	if err != nil {
		return nil, err
	}
	loaded.Surface = request.Surface
	loaded.SearchMode = request.SearchMode
	loaded.Viewer = SupplyChainQueryViewerScope{
		TenantID: request.TenantID, UserID: request.UserID,
		AccountIDs: append([]string(nil), request.AccountIDs...), IncludeHistorical: request.IncludeHistorical,
	}
	loaded.Target = nil
	if request.Target != nil {
		targetCopy := *request.Target
		loaded.Target = &targetCopy
	}
	loaded.Filters = request.Filters
	loaded.Pagination = request.Pagination
	loaded.IncludeHistorical = request.IncludeHistorical
	return ProjectSupplyChainQuery(loaded)
}
