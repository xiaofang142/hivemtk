package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

type CRM360View struct {
	CustomerID       string                    `json:"customer_id"`
	Profile          *Customer360DTO           `json:"profile"`
	Companies        []CRMIndustryCrossItem    `json:"companies"`
	Contacts         []*model.Contact          `json:"contacts"`
	Suppliers        []*model.Supplier         `json:"suppliers"`
	ServiceProviders []*model.ServiceProvider  `json:"service_providers"`
	MergeHistory     []*model.CustomerMerge    `json:"merge_history"`
	SubStates        map[string]CRM360SubState `json:"sub_states"`
	Source           *CRM360SourceState        `json:"source,omitempty"`
	Sources          []*CRM360SourceState      `json:"sources"`
}

type CRM360SubState struct {
	Page      int    `json:"page"`
	PageSize  int    `json:"page_size"`
	Total     int64  `json:"total"`
	Truncated bool   `json:"truncated"`
	Available bool   `json:"available"`
	Status    string `json:"status"`
	Error     string `json:"error,omitempty"`
}

type CRM360ViewOptions struct {
	Page            int
	PageSize        int
	SourceAccountID string
	Section         string
}

type CRM360SourceState struct {
	AccountID      string `json:"account_id"`
	Channel        string `json:"channel,omitempty"`
	ConversationID string `json:"conversation_id,omitempty"`
	MessageID      string `json:"message_id,omitempty"`
	Status         string `json:"status"`
}

func crm360SubState(page, pageSize int, total int64, err error) CRM360SubState {
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 50
	}
	state := CRM360SubState{Page: page, PageSize: pageSize, Available: err == nil}
	switch {
	case errors.Is(err, ErrCRMCustomerForbidden):
		state.Status, state.Error = "out_of_scope", "无访问权限"
	case err != nil:
		state.Status, state.Error = "failed", "加载失败"
	case total == 0:
		state.Status = "missing"
	default:
		state.Status, state.Total, state.Truncated = "available", total, total > int64(page*pageSize)
	}
	return state
}

func crm360SourceState(scope CustomerDataScope, customer *model.Customer, canAccess func(CustomerDataScope, *model.Customer) bool) *CRM360SourceState {
	if customer == nil {
		return nil
	}
	state := &CRM360SourceState{
		AccountID: customer.SourceAccountID, Channel: customer.SourceChannel, Status: "missing",
		ConversationID: customer.SourceConversationID, MessageID: customer.SourceMessageID,
	}
	if canAccess != nil && !canAccess(scope, customer) {
		state.Status = "out_of_scope"
	} else if (CRMSourceRef{AccountID: state.AccountID, MessageID: state.MessageID}).Valid() {
		state.Status = "available"
	}
	return state
}

type CRMIndustryCrossItem = repository.CRMCrossSearchItem
type CRMIndustryCrossRow = repository.CRMIndustryAccountCount

type CRMIndustryCrossResult struct {
	Items                []CRMIndustryCrossItem  `json:"items"`
	Total                int64                   `json:"total"`
	CrossTab             []CRMIndustryCrossRow   `json:"cross_tab"`
	Scope                CrossAccountSearchScope `json:"scope"`
	AuthorizedAccountIDs []string                `json:"authorized_account_ids,omitempty"`
	EntityTypes          []string                `json:"entity_types"`
	Page                 int                     `json:"page"`
	PageSize             int                     `json:"page_size"`
	PerType              []CRMCrossEntityStat    `json:"per_type"`
}

type CRMCrossEntityStat struct {
	EntityType string                `json:"entity_type"`
	Total      int64                 `json:"total"`
	Items      int                   `json:"items"`
	Available  bool                  `json:"available"`
	Status     string                `json:"status"`
	Error      string                `json:"error,omitempty"`
	CrossTab   []CRMIndustryCrossRow `json:"cross_tab"`
}

type CRM360Service struct {
	profile    *Customer360Service
	permission *CustomerPermissionService
	contacts   repository.ContactRepository
	suppliers  repository.SupplierRepository
	providers  repository.ServiceProviderRepository
	merges     repository.CustomerMergeRepository
	cross      repository.CRMCrossSearchRepository
}

func NewCRM360Service() *CRM360Service {
	return &CRM360Service{
		permission: NewCustomerPermissionService(),
		contacts:   repository.NewContactRepository(),
		suppliers:  repository.NewSupplierRepository(),
		providers:  repository.NewServiceProviderRepository(),
		merges:     repository.NewCustomerMergeRepository(),
		cross:      repository.NewCRMCrossSearchRepository(),
	}
}

func (s *CRM360Service) SetCrossSearchRepository(repo repository.CRMCrossSearchRepository) {
	if repo != nil {
		s.cross = repo
	}
}

func (s *CRM360Service) SetProfileService(svc *Customer360Service) {
	if svc != nil {
		s.profile = svc
	}
}

func crmSearchAccountRefs(scope CustomerDataScope, account string) []string {
	if account == "" {
		return nil
	}
	for _, rule := range scope.AccountRules {
		if scope.RestrictedAccounts && !scope.AllAccounts && !containsCRMString(scope.AccountIDs, rule.AccountID) {
			continue
		}
		if (rule.AccountID == account || containsCRMString(rule.SourceAccountIDs, account)) && len(rule.SourceAccountIDs) > 0 {
			return rule.SourceAccountIDs
		}
	}
	return []string{account}
}

func crm360VisiblePage[T any](rows []T, total int64, err error) ([]T, int64, error) {
	if err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

func (s *CRM360Service) View(ctx context.Context, scope CustomerDataScope, customerID string, opts ...CRM360ViewOptions) (*CRM360View, error) {
	if s.permission == nil {
		return nil, errors.New("CRM 数据权限服务未装配")
	}
	if _, ok := tenant.FromContext(ctx); !ok || tenant.IsSystemScope(ctx) {
		return nil, ErrCRMCustomerForbidden
	}
	scope.RestrictedAccounts = !scope.AllAccounts
	if scope.RestrictedAccounts && len(scope.AccountIDs) == 0 {
		return nil, ErrCRMCustomerForbidden
	}
	options := CRM360ViewOptions{}
	if len(opts) > 0 {
		options = opts[0]
	}
	page := crm360SubState(options.Page, options.PageSize, 0, nil)
	sourceFilter, err := s.permission.customerListFilter(ctx, scope, nil, map[string]string{"source_account_id": options.SourceAccountID}, page.Page, page.PageSize)
	if err != nil {
		return nil, err
	}
	accountRefs := sourceFilter.SourceAccountIDs
	customer, err := s.permission.GetByIDScoped(ctx, scope, customerID)
	if err != nil {
		return nil, err
	}
	origins, err := repository.CRMCustomerOrigins(ctx, customer)
	if err != nil {
		return nil, err
	}
	view := &CRM360View{CustomerID: customer.ID, SubStates: map[string]CRM360SubState{}}
	filter := repository.CRMEntityAccountFilter{RestrictedAccounts: true, AllowUnassigned: len(origins) == 1}
	if len(accountRefs) == 0 && (scope.AllAccounts || len(origins) == 1) {
		filter = s.permission.EntityAccountFilter(scope, customer)
	}
	for i := range origins {
		origin := &origins[i]
		if !s.permission.CanAccess(scope, origin) || len(accountRefs) > 0 && !containsCRMString(accountRefs, origin.SourceAccountID) {
			continue
		}
		if view.Source == nil {
			view.Source = crm360SourceState(scope, origin, s.permission.CanAccess)
			if len(accountRefs) > 0 {
				origin.ID = customer.ID
				customer = origin
			}
		}
		if origin.SourceAccountID != "" || origin.SourceChannel != "" {
			view.Sources = append(view.Sources, crm360SourceState(scope, origin, s.permission.CanAccess))
		}
		if filter.RestrictedAccounts && (len(origins) > 1 || len(accountRefs) > 0) {
			refs := accountRefs
			if len(refs) == 0 {
				refs = crmSearchAccountRefs(scope, origin.SourceAccountID)
			}
			for _, ref := range refs {
				if id, parseErr := strconv.ParseUint(ref, 10, strconv.IntSize); parseErr == nil && id > 0 && strconv.FormatUint(id, 10) == ref {
					filter.AccountIDs = append(filter.AccountIDs, uint(id))
				}
			}
		}
	}
	if view.Source == nil {
		return nil, ErrCRMCustomerForbidden
	}
	view.SubStates["sources"] = crm360SubState(1, max(1, len(view.Sources)), int64(len(view.Sources)), nil)
	include := func(section string) bool { return options.Section == "" || options.Section == section }
	if include("profile") {
		if s.profile != nil {
			view.Profile, err = s.profile.GetCustomer360ByCustomerIDScoped(ctx, scope, customer.ID)
		}
		if errors.Is(err, ErrCRMCustomerForbidden) {
			return nil, err
		}
		if view.Profile == nil || err != nil || len(accountRefs) > 0 && (view.Profile.BasicInfo == nil || view.Profile.BasicInfo.SourceAccountID != customer.SourceAccountID) {
			view.Profile = &Customer360DTO{BasicInfo: (&Customer360Service{}).buildBasicInfoFromCustomer(customer, nil)}
		}
		if basic := view.Profile.BasicInfo; basic != nil && !scope.AllAccounts {
			basic.UserPhone, basic.UserEmail = maskPhone(basic.UserPhone), maskEmail(basic.UserEmail)
		}
		view.Profile.CompanyRelations = nil
		view.SubStates["profile"] = crm360SubState(1, 1, 1, err)
	}
	var total int64
	if include("companies") && s.cross != nil {
		base := s.permission.ToFilter(scope, sourceFilter)
		view.Companies, total, err = crm360VisiblePage(s.cross.ListScoped(ctx, repository.CRMCrossSearchFilter{EntityType: "company", CustomerID: customer.ID, CustomerScopeFilter: base}))
		view.SubStates["companies"] = crm360SubState(page.Page, page.PageSize, total, err)
		if view.Profile != nil && err == nil {
			for _, company := range view.Companies {
				if company.CompanyID != nil {
					view.Profile.CompanyRelations = append(view.Profile.CompanyRelations, &CustomerCompanyRelationDTO{
						ID: company.RelationID, CustomerID: company.CustomerID, CompanyID: *company.CompanyID,
						CompanyName: company.Name, Industry: company.Industry, RelationType: company.RelationType,
						Source: company.Source, SourceRef: company.SourceRef, IsPrimary: company.IsPrimary,
					})
				}
			}
		}
	}
	if include("contacts") {
		view.Contacts, total, err = crm360VisiblePage(s.contacts.ListByCustomer(ctx, customer.ID, page.Page, page.PageSize, filter))
		view.SubStates["contacts"] = crm360SubState(page.Page, page.PageSize, total, err)
	}
	if include("suppliers") {
		view.Suppliers, total, err = crm360VisiblePage(s.suppliers.ListByCustomer(ctx, customer.ID, page.Page, page.PageSize, filter))
		view.SubStates["suppliers"] = crm360SubState(page.Page, page.PageSize, total, err)
	}
	if include("service_providers") {
		view.ServiceProviders, total, err = crm360VisiblePage(s.providers.ListByCustomer(ctx, customer.ID, page.Page, page.PageSize, filter))
		view.SubStates["service_providers"] = crm360SubState(page.Page, page.PageSize, total, err)
	}
	if include("merge_history") {
		if len(origins) != len(view.Sources) && len(origins) > 1 {
			err = ErrCRMCustomerForbidden
		} else {
			audit := CustomerDedupeService{permission: s.permission, scoped: s.permission.customers, mergeRepo: s.merges}
			view.MergeHistory, err = audit.ListMergeAudit(ctx, scope, customer.ID)
			if err != nil {
				view.MergeHistory = nil
			}
			for _, merge := range view.MergeHistory {
				merge.OriginalValues, merge.OneID, merge.Reason = "", "", ""
			}
		}
		view.SubStates["merge_history"] = crm360SubState(1, 100, int64(len(view.MergeHistory)), err)
	}
	return view, nil
}

type CRMIndustrySearchOptions struct {
	Dictionary          *DictionaryService
	SourceAccountID     string
	BusinessType        string
	RequirementCategory string
	Tag                 string
	OwnerUserID         uint
	CompanyID           int64
	MaskContacts        bool
}

func (s *CRM360Service) CrossIndustrySearch(ctx context.Context, tid uint, scope CustomerDataScope, keyword, industry string, page, pageSize int) (*CRMIndustryCrossResult, error) {
	return s.CrossIndustrySearchWithEntities(ctx, tid, scope, keyword, industry, []string{"customer"}, page, pageSize)
}

func (s *CRM360Service) CrossIndustrySearchWithEntities(ctx context.Context, tid uint, scope CustomerDataScope, keyword, industry string, entityTypes []string, page, pageSize int, opts ...CRMIndustrySearchOptions) (*CRMIndustryCrossResult, error) {
	if s.permission == nil {
		return nil, errors.New("CRM 数据权限服务未装配")
	}
	if current, ok := tenant.FromContext(ctx); !ok || current != tid || tenant.IsSystemScope(ctx) {
		return nil, ErrCRMCustomerForbidden
	}
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 500 {
		pageSize = 20
	}
	if len(entityTypes) == 0 {
		entityTypes = []string{"customer"}
	}
	options := CRMIndustrySearchOptions{}
	if len(opts) > 0 {
		options = opts[0]
	}
	var dictionary crmBusinessDictReader
	if options.Dictionary != nil {
		dictionary = options.Dictionary
	}
	scope.RestrictedAccounts = !scope.AllAccounts
	base, err := s.permission.customerListFilter(ctx, scope, dictionary, map[string]string{
		"keyword": keyword, "industry": industry, "tag": options.Tag,
		"source_account_id": options.SourceAccountID,
		"business_type":     options.BusinessType, "requirement_category": options.RequirementCategory,
	}, page, pageSize)
	if err != nil {
		return nil, err
	}
	base.CompanyID, base.OwnerUserID, base.PageSize = options.CompanyID, options.OwnerUserID, pageSize
	parent := base
	parent.SourceAccountIDs = nil
	parentScope := s.permission.ToFilter(scope, parent)
	base = s.permission.ToFilter(scope, base)
	result := &CRMIndustryCrossResult{
		Items: []CRMIndustryCrossItem{}, CrossTab: []CRMIndustryCrossRow{}, Page: page, PageSize: pageSize,
		Scope:                CrossAccountSearchScope{AllAccounts: scope.AllAccounts, Restricted: !scope.AllAccounts, AuthorizedAccountCount: len(scope.AccountIDs)},
		AuthorizedAccountIDs: scope.AccountIDs,
	}
	cross := s.cross
	if cross == nil {
		cross = repository.NewCRMCrossSearchRepository()
	}
	byAccount := make(map[[2]string]int64)
	for _, entityType := range entityTypes {
		if containsCRMString(result.EntityTypes, entityType) {
			continue
		}
		result.EntityTypes = append(result.EntityTypes, entityType)
		filter := repository.CRMCrossSearchFilter{EntityType: entityType, CustomerScopeFilter: base}
		switch entityType {
		case "contact", "supplier", "service_provider":
			filter.CustomerScopeFilter = parentScope
			filter.ResourceAccountIDs = base.SourceAccountIDs
		}
		stat := CRMCrossEntityStat{EntityType: entityType}
		var rows []repository.CRMCrossSearchItem
		var err error
		if base.DenyAll || !scope.AllAccounts && len(scope.AccountIDs) == 0 {
			err = ErrCRMCustomerForbidden
		} else {
			rows, stat.Total, err = cross.ListScoped(ctx, filter)
			if err == nil {
				stat.CrossTab, err = cross.CountIndustryAccount(ctx, filter)
			}
		}
		state := crm360SubState(page, pageSize, stat.Total, err)
		stat.Status, stat.Available, stat.Error, stat.Total = state.Status, state.Available, state.Error, state.Total
		if err == nil {
			stat.Items = len(rows)
			result.Total += stat.Total
			for _, row := range rows {
				row.EntityType = entityType
				if !scope.AllAccounts || options.MaskContacts {
					row.Phone, row.Email = maskPhone(row.Phone), maskEmail(row.Email)
				}
				result.Items = append(result.Items, row)
			}
			for _, count := range stat.CrossTab {
				byAccount[[2]string{count.Industry, count.SourceAccountID}] += count.Count
			}
		} else {
			stat.CrossTab = nil
		}
		result.PerType = append(result.PerType, stat)
	}
	for pair, count := range byAccount {
		result.CrossTab = append(result.CrossTab, CRMIndustryCrossRow{Industry: pair[0], SourceAccountID: pair[1], Count: count})
	}
	sort.Slice(result.CrossTab, func(i, j int) bool {
		a, b := result.CrossTab[i], result.CrossTab[j]
		if a.Industry != b.Industry {
			return a.Industry < b.Industry
		}
		return a.SourceAccountID < b.SourceAccountID
	})
	return result, nil
}

func (result *CRMIndustryCrossResult) AuditSearch(ctx context.Context, scope CustomerDataScope, options CRMIndustrySearchOptions) {
	success := true
	var types []string
	for _, stat := range result.PerType {
		success = success && stat.Available
		switch stat.EntityType {
		case "customer", "company", "contact", "supplier", "service_provider":
			types = append(types, stat.EntityType)
		}
	}
	summary := fmt.Sprintf("types=%s account_filter=%t business_filter=%t page=%d size=%d total=%d", strings.Join(types, ","), options.SourceAccountID != "", options.BusinessType != "" || options.RequirementCategory != "", result.Page, result.PageSize, result.Total)
	RecordCRMAction(ctx, scope, "search", "cross_industry", "", success, summary)
}
