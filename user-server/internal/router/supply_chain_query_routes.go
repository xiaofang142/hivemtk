package router

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strconv"
	"strings"

	"hivemtk-user/internal/controller"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const supplyChainQueryEmptyViewerScopeAccount = "__supply_chain_query_empty_viewer_scope__"

func RegisterSupplyChainQueryRoutes(auth *gin.RouterGroup, database *gorm.DB) {
	permission := service.NewCustomerPermissionService()
	sourcePermissions := service.NewSupplyChainQuerySourcePermissionResolver(
		permission,
		repository.NewSupplyChainQuerySourceStoreWithDB(database),
	)
	executor := &supplyChainQueryRouteExecutor{
		permission:      permission,
		channelAccounts: repository.NewChannelAccountRepositoryWithDB(database),
		dataProvider: repository.NewSupplyChainQueryDataProviderWithDB(
			database,
			&supplyChainCustomerPermissionProofProvider{
				permission:        permission,
				sourcePermissions: sourcePermissions,
			},
		),
	}
	queryController := controller.NewSupplyChainQueryController(executor)
	customerTagsController := controller.NewSupplyChainCustomerTagsController(executor)
	leadMarkController := controller.NewSupplyChainLeadMarkController(
		service.NewSupplyChainLeadMarkService(
			repository.NewSupplyChainLeadMarkRepositoryWithDB(database),
			permission,
			sourcePermissions,
		),
	)
	group := auth.Group("/supply-chain")
	group.GET("/search", queryController.Search)
	group.GET("/customer360", queryController.Customer360)
	group.GET("/chat", queryController.Chat)
	group.GET("/items", queryController.Items)
	group.GET("/customer-tags", customerTagsController.CustomerTags)
	group.GET("/lead-marks", leadMarkController.List)
}

type supplyChainQueryRouteExecutor struct {
	permission      *service.CustomerPermissionService
	channelAccounts repository.ChannelAccountRepository
	dataProvider    *repository.SupplyChainQueryDataProvider
}

func (executor *supplyChainQueryRouteExecutor) QuerySupplyChainView(ctx context.Context, tenantID uint, userID uint, view controller.SupplyChainQueryViewRequest) (*service.SupplyChainQueryProjection, error) {
	if executor == nil || executor.permission == nil || executor.channelAccounts == nil || executor.dataProvider == nil {
		return nil, service.ErrSupplyChainQueryScopeInvalid
	}
	if ctx == nil || tenant.IsSystemScope(ctx) || tenantID == 0 || userID == 0 {
		return nil, service.ErrSupplyChainQueryScopeInvalid
	}
	contextTenantID, ok := tenant.FromContext(ctx)
	if !ok || contextTenantID == 0 || contextTenantID != tenantID {
		return nil, service.ErrSupplyChainQueryScopeInvalid
	}
	scope, err := executor.permission.ResolveSupplyChainObjectScope(ctx, userID)
	if err != nil {
		return nil, service.ErrSupplyChainQueryScopeInvalid
	}
	viewerAccounts, err := executor.resolveViewerAccounts(ctx, tenantID, scope)
	if err != nil {
		return nil, err
	}
	dataAccounts := append([]string(nil), viewerAccounts...)
	if !scope.AllAccounts && len(dataAccounts) == 0 {
		dataAccounts = []string{supplyChainQueryEmptyViewerScopeAccount}
	}
	queryCustomerID := strings.TrimSpace(view.CustomerID)
	if queryCustomerID != "" {
		resolvedCustomerID, resolveErr := executor.dataProvider.ResolveQueryCustomerID(ctx, tenantID, queryCustomerID)
		if resolveErr != nil {
			return nil, mapSupplyChainQueryRepositoryError(resolveErr)
		}
		queryCustomerID = resolvedCustomerID
	}
	data, err := executor.dataProvider.LoadSupplyChainQueryData(ctx, tenantID, repository.SupplyChainQueryDataRequest{
		ViewerUserID: userID, AccountIDs: dataAccounts,
		AccountID: view.AccountID, CustomerID: queryCustomerID, ItemID: view.ItemID,
		Role: view.Role, Status: view.Status, MessageID: view.MessageID,
		IncludeHistorical:        view.IncludeHistorical,
		IncludeMatchCounterparts: view.Surface == service.SupplyChainQuerySurfaceCustomer360,
	})
	if err != nil {
		logger.Ctx(ctx).Error().Err(err).Uint("tenant_id", tenantID).Uint("viewer_user_id", userID).Msg("[SupplyChainQuery] load data failed")
		return nil, mapSupplyChainQueryRepositoryError(err)
	}
	serviceAccounts := append([]string(nil), viewerAccounts...)
	if scope.AllAccounts {
		for _, item := range data.Items {
			serviceAccounts = append(serviceAccounts, item.SourceAccountID)
			for _, evidence := range item.Evidence {
				serviceAccounts = append(serviceAccounts, evidence.SourceAccountID)
			}
		}
	}
	serviceAccounts = sortedUniqueSupplyChainQueryStrings(serviceAccounts)
	if len(serviceAccounts) == 0 {
		serviceAccounts = []string{supplyChainQueryEmptyViewerScopeAccount}
	}
	loaded := supplyChainQueryServiceInputFromData(data)
	queryService := service.NewSupplyChainQueryService(supplyChainQueryStaticDataProvider{input: loaded})
	target := supplyChainQueryTargetFromView(view)
	if target != nil && queryCustomerID != "" {
		target.CustomerID = queryCustomerID
	}
	return queryService.QuerySupplyChain(ctx, service.SupplyChainQueryRequest{
		TenantID: tenantID, UserID: userID, AccountIDs: serviceAccounts,
		Surface: view.Surface, SearchMode: view.SearchMode, Target: target, Pagination: view.Pagination,
		Filters: service.SupplyChainQueryFilters{
			Keyword: view.Keyword, Specification: view.Specification, Price: view.Price,
			PriceMin: view.PriceMin, PriceMax: view.PriceMax, Currency: view.Currency, Unit: view.Unit,
			Location: view.Location, ValidFrom: view.ValidFrom, ValidUntil: view.ValidUntil,
		},
		IncludeHistorical: view.IncludeHistorical,
	})
}

func (executor *supplyChainQueryRouteExecutor) QuerySupplyChainCustomerTags(ctx context.Context, tenantID uint, userID uint, view controller.SupplyChainCustomerTagsViewRequest) (*service.SupplyChainCustomerTags, error) {
	if executor == nil || executor.permission == nil || executor.channelAccounts == nil || executor.dataProvider == nil {
		return nil, service.ErrSupplyChainQueryScopeInvalid
	}
	if ctx == nil || tenant.IsSystemScope(ctx) || tenantID == 0 || userID == 0 {
		return nil, service.ErrSupplyChainQueryScopeInvalid
	}
	contextTenantID, ok := tenant.FromContext(ctx)
	if !ok || contextTenantID == 0 || contextTenantID != tenantID {
		return nil, service.ErrSupplyChainQueryScopeInvalid
	}
	customerID := strings.TrimSpace(view.CustomerID)
	if customerID == "" {
		return nil, service.ErrSupplyChainQueryInputInvalid
	}
	scope, err := executor.permission.ResolveSupplyChainObjectScope(ctx, userID)
	if err != nil {
		return nil, service.ErrSupplyChainQueryScopeInvalid
	}
	if scope.UserID != userID || (!scope.AllAccounts && !scope.RestrictedAccounts && len(scope.AccountRules) == 0) {
		return nil, service.ErrSupplyChainQueryScopeInvalid
	}
	viewerAccounts, err := executor.resolveViewerAccounts(ctx, tenantID, scope)
	if err != nil {
		return nil, err
	}
	dataAccounts := append([]string(nil), viewerAccounts...)
	if !scope.AllAccounts && len(dataAccounts) == 0 {
		dataAccounts = []string{supplyChainQueryEmptyViewerScopeAccount}
	}
	resolvedCustomerID, resolveErr := executor.dataProvider.ResolveQueryCustomerID(ctx, tenantID, customerID)
	if resolveErr != nil {
		if errors.Is(resolveErr, repository.ErrSupplyChainQueryDataInvalid) ||
			errors.Is(resolveErr, repository.ErrSupplyChainCustomerDeleted) ||
			errors.Is(resolveErr, repository.ErrSupplyChainCustomerResolutionInvalid) ||
			errors.Is(resolveErr, repository.ErrSupplyChainNotificationDetailForbidden) ||
			errors.Is(resolveErr, gorm.ErrRecordNotFound) {
			return nil, service.ErrSupplyChainQueryScopeInvalid
		}
		return nil, mapSupplyChainQueryRepositoryError(resolveErr)
	}
	data, err := executor.dataProvider.LoadSupplyChainQueryData(ctx, tenantID, repository.SupplyChainQueryDataRequest{
		ViewerUserID: userID, AccountIDs: dataAccounts, CustomerID: resolvedCustomerID,
		IncludeHistorical: view.IncludeHistorical,
	})
	if err != nil {
		logger.Ctx(ctx).Error().Err(err).Uint("tenant_id", tenantID).Uint("viewer_user_id", userID).Msg("[SupplyChainQuery] load customer tag data failed")
		return nil, mapSupplyChainQueryRepositoryError(err)
	}
	customerProofPresent, customerAllowed := false, false
	for _, proof := range data.Proofs.Customers {
		if proof.CustomerID != resolvedCustomerID {
			continue
		}
		customerProofPresent = true
		customerAllowed = proof.Current && proof.Allowed
		break
	}
	if !customerProofPresent {
		loaded, lookupErr := executor.permission.GetByIDScoped(ctx, scope, resolvedCustomerID)
		if lookupErr != nil {
			if errors.Is(lookupErr, service.ErrCRMCustomerForbidden) || errors.Is(lookupErr, gorm.ErrRecordNotFound) {
				return nil, service.ErrSupplyChainQueryScopeInvalid
			}
			return nil, lookupErr
		}
		customerAllowed = loaded != nil && loaded.TenantID == tenantID && loaded.ID == resolvedCustomerID &&
			loaded.MergedIntoID == "" && !loaded.DeletedAt.Valid
	}
	if !customerAllowed {
		return nil, service.ErrSupplyChainQueryScopeInvalid
	}
	serviceAccounts := append([]string(nil), viewerAccounts...)
	if scope.AllAccounts {
		for _, item := range data.Items {
			serviceAccounts = append(serviceAccounts, item.SourceAccountID)
			for _, evidence := range item.Evidence {
				serviceAccounts = append(serviceAccounts, evidence.SourceAccountID)
			}
		}
	}
	serviceAccounts = sortedUniqueSupplyChainQueryStrings(serviceAccounts)
	if len(serviceAccounts) == 0 {
		serviceAccounts = []string{supplyChainQueryEmptyViewerScopeAccount}
	}
	loaded := supplyChainQueryServiceInputFromData(data)
	queryService := service.NewSupplyChainQueryService(supplyChainQueryStaticDataProvider{input: loaded})
	projectedItems := make([]service.SupplyChainQueryProjectedItem, 0)
	for page := 1; page <= service.SupplyChainQueryMaxPage; page++ {
		projection, queryErr := queryService.QuerySupplyChain(ctx, service.SupplyChainQueryRequest{
			TenantID: tenantID, UserID: userID, AccountIDs: serviceAccounts,
			Surface: service.SupplyChainQuerySurfaceCustomer360,
			Target:  &service.SupplyChainQueryTarget{CustomerID: resolvedCustomerID},
			Pagination: service.SupplyChainQueryPagination{
				BuyerPage: page, BuyerPageSize: service.SupplyChainQueryMaxPageSize,
				SellerPage: page, SellerPageSize: service.SupplyChainQueryMaxPageSize,
			},
			IncludeHistorical: view.IncludeHistorical,
		})
		if queryErr != nil {
			return nil, queryErr
		}
		if projection == nil || projection.Status == service.SupplyChainQueryStatusRestricted {
			return nil, service.ErrSupplyChainQueryScopeInvalid
		}
		projectedItems = append(projectedItems, projection.Buyer.Items...)
		projectedItems = append(projectedItems, projection.Seller.Items...)
		if !projection.Buyer.HasMore && !projection.Seller.HasMore {
			break
		}
	}
	tags := service.BuildSupplyChainCustomerTags(resolvedCustomerID, projectedItems)
	return &tags, nil
}

func (executor *supplyChainQueryRouteExecutor) resolveViewerAccounts(ctx context.Context, tenantID uint, scope service.CustomerDataScope) ([]string, error) {
	accountIDs := append([]string(nil), scope.AccountIDs...)
	if !scope.AllAccounts {
		for _, rule := range scope.AccountRules {
			if scope.RestrictedAccounts && !slices.Contains(scope.AccountIDs, rule.AccountID) {
				continue
			}
			accountIDs = append(accountIDs, rule.AccountID)
			accountIDs = append(accountIDs, rule.SourceAccountIDs...)
		}
		return sortedUniqueSupplyChainQueryStrings(accountIDs), nil
	}
	accounts, err := executor.channelAccounts.List(ctx, repository.ChannelAccountListOptions{TenantID: tenantID})
	if err != nil {
		return nil, err
	}
	for _, account := range accounts {
		accountIDs = append(accountIDs, strconv.FormatUint(uint64(account.ID), 10))
	}
	return sortedUniqueSupplyChainQueryStrings(accountIDs), nil
}

type supplyChainQueryStaticDataProvider struct {
	input service.SupplyChainQueryInput
}

func (provider supplyChainQueryStaticDataProvider) LoadSupplyChainQueryInput(context.Context, uint, service.SupplyChainQueryRequest) (service.SupplyChainQueryInput, error) {
	return provider.input, nil
}

func supplyChainQueryTargetFromView(view controller.SupplyChainQueryViewRequest) *service.SupplyChainQueryTarget {
	if view.CustomerID == "" && view.ItemID == "" && view.SessionID == "" && view.MessageID == "" {
		return nil
	}
	return &service.SupplyChainQueryTarget{
		CustomerID: view.CustomerID, ItemID: view.ItemID,
		SessionID: view.SessionID, MessageID: view.MessageID,
	}
}

func supplyChainQueryServiceInputFromData(data *repository.SupplyChainQueryData) service.SupplyChainQueryInput {
	input := service.SupplyChainQueryInput{
		Task: service.SupplyChainQueryTaskState{TenantID: data.Task.TenantID, Status: data.Task.Status},
		Proofs: service.SupplyChainQueryPermissionProofs{
			Tenant: service.SupplyChainQueryTenantPermissionProof{
				TenantID: data.Proofs.Tenant.TenantID, Current: data.Proofs.Tenant.Current,
			},
		},
	}
	for _, item := range data.Items {
		converted := service.SupplyChainQueryItem{
			TenantID: data.TenantID, ItemID: item.ItemID, CustomerID: item.CustomerID,
			CustomerName: item.CustomerName, Role: item.Role, SourceAccountID: item.SourceAccountID,
			SourceAccountName: item.SourceAccountName,
			Title:             item.Title, ProductServiceType: item.ProductServiceType,
			ItemRevision:  repository.SupplyChainVisibleRevision(item.CurrentRevision, item.SubstantiveRevision),
			Specification: item.Specification, Price: item.Price, Location: item.Location,
			PriceMin: item.PriceMin, PriceMax: item.PriceMax, Currency: item.Currency, Unit: item.Unit,
			ValidFrom: item.ValidFrom, ValidUntil: item.ValidUntil, Historical: item.Historical,
			ContextOnly: item.ContextOnly,
		}
		for _, evidence := range item.Evidence {
			converted.Evidence = append(converted.Evidence, service.SupplyChainQueryEvidence{
				TenantID: data.TenantID, EvidenceID: evidence.EvidenceID, SourceType: evidence.SourceType,
				SourceAccountID:   evidence.SourceAccountID,
				SourceAccountName: evidence.SourceAccountName,
				SessionID:         evidence.SessionID, MessageID: evidence.MessageID,
				AuthorID: evidence.AuthorID, AuthorName: evidence.AuthorName,
				SupportedField: evidence.SupportedField, OccurredAt: evidence.OccurredAt,
				Excerpt: evidence.Excerpt,
			})
		}
		input.Items = append(input.Items, converted)
	}
	for _, pair := range data.Pairs {
		input.Pairs = append(input.Pairs, service.SupplyChainQueryPair{
			TenantID: data.TenantID, PairID: pair.PairID,
			BuyerItemID: pair.BuyerItemID, SellerItemID: pair.SellerItemID,
		})
	}
	for _, proof := range data.Proofs.Accounts {
		input.Proofs.Accounts = append(input.Proofs.Accounts, service.SupplyChainQueryAccountPermissionProof{
			TenantID: proof.TenantID, ViewerUserID: proof.ViewerUserID,
			AccountID: proof.AccountID, Current: proof.Current, Allowed: proof.Allowed,
		})
	}
	for _, proof := range data.Proofs.Customers {
		input.Proofs.Customers = append(input.Proofs.Customers, service.SupplyChainQueryCustomerPermissionProof{
			TenantID: proof.TenantID, ViewerUserID: proof.ViewerUserID,
			CustomerID: proof.CustomerID, Current: proof.Current, Allowed: proof.Allowed,
		})
	}
	for _, proof := range data.Proofs.Sources {
		input.Proofs.Sources = append(input.Proofs.Sources, service.SupplyChainQuerySourcePermissionProof{
			TenantID: proof.TenantID, ViewerUserID: proof.ViewerUserID,
			AccountID: proof.AccountID, SessionID: proof.SessionID, MessageID: proof.MessageID,
			AuthorID: proof.AuthorID, Current: proof.Current, Allowed: proof.Allowed,
		})
	}
	return input
}

func mapSupplyChainQueryRepositoryError(err error) error {
	switch {
	case errors.Is(err, repository.ErrSupplyChainQueryScopeInvalid):
		return service.ErrSupplyChainQueryScopeInvalid
	case errors.Is(err, repository.ErrSupplyChainQueryDataInvalid):
		return service.ErrSupplyChainQueryInputInvalid
	case errors.Is(err, repository.ErrSupplyChainQueryProofUnavailable), errors.Is(err, repository.ErrSupplyChainQueryProofInvalid):
		return service.ErrSupplyChainQueryProofInvalid
	default:
		return err
	}
}

type supplyChainCustomerPermissionProofProvider struct {
	permission        *service.CustomerPermissionService
	sourcePermissions *service.SupplyChainQuerySourcePermissionResolver
}

func (provider *supplyChainCustomerPermissionProofProvider) LoadSupplyChainQueryProofs(ctx context.Context, request repository.SupplyChainQueryProofRequest) (repository.SupplyChainQueryProofSet, error) {
	if provider == nil || provider.permission == nil || ctx == nil ||
		request.TenantID == 0 || request.ViewerUserID == 0 || tenant.IsSystemScope(ctx) {
		return repository.SupplyChainQueryProofSet{}, repository.ErrSupplyChainQueryProofUnavailable
	}
	contextTenantID, ok := tenant.FromContext(ctx)
	if !ok || contextTenantID == 0 || contextTenantID != request.TenantID {
		return repository.SupplyChainQueryProofSet{}, repository.ErrSupplyChainQueryProofUnavailable
	}
	scope, err := provider.permission.ResolveSupplyChainObjectScope(ctx, request.ViewerUserID)
	if err != nil {
		return repository.SupplyChainQueryProofSet{}, err
	}
	if scope.UserID != request.ViewerUserID ||
		(!scope.AllAccounts && !scope.RestrictedAccounts && len(scope.AccountRules) == 0) {
		return repository.SupplyChainQueryProofSet{}, repository.ErrSupplyChainQueryProofUnavailable
	}
	proofs := repository.SupplyChainQueryProofSet{
		Tenant: repository.SupplyChainQueryTenantProof{TenantID: request.TenantID, Current: true},
	}
	for _, accountID := range request.AccountIDs {
		proofs.Accounts = append(proofs.Accounts, repository.SupplyChainQueryAccountProof{
			TenantID: request.TenantID, ViewerUserID: request.ViewerUserID, AccountID: accountID,
			Current: true, Allowed: supplyChainCustomerScopeAllowsAccount(scope, accountID),
		})
	}
	for _, customerID := range request.CustomerIDs {
		allowed := false
		if loaded, lookupErr := provider.permission.GetByIDScoped(ctx, scope, customerID); lookupErr == nil {
			allowed = loaded != nil && loaded.TenantID == request.TenantID && loaded.ID == customerID &&
				loaded.MergedIntoID == "" && !loaded.DeletedAt.Valid
		} else if !errors.Is(lookupErr, service.ErrCRMCustomerForbidden) && !errors.Is(lookupErr, gorm.ErrRecordNotFound) {
			return repository.SupplyChainQueryProofSet{}, lookupErr
		}
		proofs.Customers = append(proofs.Customers, repository.SupplyChainQueryCustomerProof{
			TenantID: request.TenantID, ViewerUserID: request.ViewerUserID, CustomerID: customerID,
			Current: true, Allowed: allowed,
		})
	}
	sourcePermissions := provider.sourcePermissions
	if sourcePermissions == nil {
		sourcePermissions = service.NewSupplyChainQuerySourcePermissionResolver(
			provider.permission,
			repository.NewSupplyChainQuerySourceStore(),
		)
	}
	for _, source := range request.Sources {
		allowed, authorizeErr := sourcePermissions.AuthorizeSupplyChainQuerySource(
			ctx, request.TenantID, request.ViewerUserID, scope, source,
		)
		if authorizeErr != nil {
			return repository.SupplyChainQueryProofSet{}, authorizeErr
		}
		proofs.Sources = append(proofs.Sources, repository.SupplyChainQuerySourceProof{
			TenantID: request.TenantID, ViewerUserID: request.ViewerUserID,
			AccountID: source.AccountID, SessionID: source.SessionID, MessageID: source.MessageID, AuthorID: source.AuthorID,
			Current: true, Allowed: allowed,
		})
	}
	return proofs, nil
}

func supplyChainCustomerScopeAllowsAccount(scope service.CustomerDataScope, accountID string) bool {
	if scope.AllAccounts {
		return true
	}
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return false
	}
	for _, id := range scope.AccountIDs {
		if strings.TrimSpace(id) == accountID {
			return true
		}
	}
	for _, rule := range scope.AccountRules {
		if strings.TrimSpace(rule.AccountID) == accountID {
			return true
		}
		for _, ref := range rule.SourceAccountIDs {
			if strings.TrimSpace(ref) == accountID {
				return true
			}
		}
	}
	return false
}

func sortedUniqueSupplyChainQueryStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	unique := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		unique = append(unique, value)
	}
	sort.Strings(unique)
	return unique
}
