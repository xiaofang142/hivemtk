package router

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"hivemtk-user/internal/controller"
	"hivemtk-user/internal/pkg/tenant"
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
	group := auth.Group("/supply-chain")
	group.GET("/search", queryController.Search)
	group.GET("/customer360", queryController.Customer360)
	group.GET("/chat", queryController.Chat)
	group.GET("/items", queryController.Items)
	group.GET("/lead-marks", supplyChainLeadMarksHandler(database))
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
	data, err := executor.dataProvider.LoadSupplyChainQueryData(ctx, tenantID, repository.SupplyChainQueryDataRequest{
		ViewerUserID: userID, AccountIDs: dataAccounts,
		AccountID: view.AccountID, ItemID: view.ItemID,
		Role: view.Role, Status: view.Status, MessageID: view.MessageID,
		IncludeHistorical: view.IncludeHistorical,
	})
	if err != nil {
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
	if target != nil && strings.TrimSpace(target.CustomerID) != "" {
		customerID, resolveErr := executor.dataProvider.ResolveQueryCustomerID(ctx, tenantID, target.CustomerID)
		if resolveErr != nil {
			return nil, mapSupplyChainQueryRepositoryError(resolveErr)
		}
		target.CustomerID = customerID
	}
	return queryService.QuerySupplyChain(ctx, service.SupplyChainQueryRequest{
		TenantID: tenantID, UserID: userID, AccountIDs: serviceAccounts,
		Surface: view.Surface, Target: target, Pagination: view.Pagination,
		Filters: service.SupplyChainQueryFilters{
			Keyword: view.Keyword, Specification: view.Specification, Price: view.Price,
			PriceMin: view.PriceMin, PriceMax: view.PriceMax, Currency: view.Currency, Unit: view.Unit,
			Location: view.Location, ValidFrom: view.ValidFrom, ValidUntil: view.ValidUntil,
		},
		IncludeHistorical: view.IncludeHistorical,
	})
}

func (executor *supplyChainQueryRouteExecutor) resolveViewerAccounts(ctx context.Context, tenantID uint, scope service.CustomerDataScope) ([]string, error) {
	accountIDs := append([]string(nil), scope.AccountIDs...)
	if !scope.AllAccounts {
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
			Title: item.Title, Specification: item.Specification, Price: item.Price, Location: item.Location,
			PriceMin: item.PriceMin, PriceMax: item.PriceMax, Currency: item.Currency, Unit: item.Unit,
			ValidFrom: item.ValidFrom, ValidUntil: item.ValidUntil, Historical: item.Historical,
		}
		for _, evidence := range item.Evidence {
			converted.Evidence = append(converted.Evidence, service.SupplyChainQueryEvidence{
				TenantID: data.TenantID, EvidenceID: evidence.EvidenceID, SourceType: evidence.SourceType,
				SourceAccountID: evidence.SourceAccountID,
				SessionID:       evidence.SessionID, MessageID: evidence.MessageID,
				AuthorID: evidence.AuthorID, Excerpt: evidence.Excerpt,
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
			allowed = loaded != nil && loaded.TenantID == request.TenantID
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

type supplyChainLeadMark struct {
	MessageHubID int64    `json:"message_hub_id"`
	IsLead       bool     `json:"is_supply_chain_lead"`
	Roles        []string `json:"roles"`
	ItemCount    int64    `json:"item_count"`
}

func supplyChainLeadMarksHandler(database *gorm.DB) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		tenantID, ok := tenant.FromContext(ctx.Request.Context())
		if !ok || tenantID == 0 {
			ctx.JSON(http.StatusUnauthorized, gin.H{"error": "tenant required"})
			return
		}
		raw := strings.TrimSpace(ctx.Query("message_ids"))
		if raw == "" {
			ctx.JSON(http.StatusOK, gin.H{"items": []supplyChainLeadMark{}})
			return
		}
		parts := strings.Split(raw, ",")
		ids := make([]int64, 0, len(parts))
		seen := map[int64]bool{}
		for _, part := range parts {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			n, err := strconv.ParseInt(part, 10, 64)
			if err != nil || n <= 0 || seen[n] {
				continue
			}
			seen[n] = true
			ids = append(ids, n)
		}
		if len(ids) == 0 {
			ctx.JSON(http.StatusOK, gin.H{"items": []supplyChainLeadMark{}})
			return
		}
		type row struct {
			MessageHubID int64
			Role         string
			ItemCount    int64
		}
		var rows []row
		err := database.WithContext(ctx.Request.Context()).Raw(`
			SELECT t.source_message_id AS message_hub_id, i.role AS role, COUNT(DISTINCT i.id) AS item_count
			FROM supply_chain_tasks t
			JOIN supply_chain_task_items ti ON ti.tenant_id=t.tenant_id AND ti.task_id=t.id
			JOIN supply_chain_items i ON i.tenant_id=ti.tenant_id AND i.id=ti.item_id
			WHERE t.tenant_id=? AND t.source_message_id IN ?
			GROUP BY t.source_message_id, i.role
		`, tenantID, ids).Scan(&rows).Error
		if err != nil {
			ctx.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		byID := map[int64]*supplyChainLeadMark{}
		for _, r := range rows {
			m := byID[r.MessageHubID]
			if m == nil {
				m = &supplyChainLeadMark{MessageHubID: r.MessageHubID, IsLead: true}
				byID[r.MessageHubID] = m
			}
			m.ItemCount += r.ItemCount
			exists := false
			for _, role := range m.Roles {
				if role == r.Role {
					exists = true
					break
				}
			}
			if !exists {
				m.Roles = append(m.Roles, r.Role)
			}
		}
		out := make([]supplyChainLeadMark, 0, len(byID))
		for _, id := range ids {
			if m, ok := byID[id]; ok {
				out = append(out, *m)
			}
		}
		ctx.JSON(http.StatusOK, gin.H{"items": out})
	}
}
