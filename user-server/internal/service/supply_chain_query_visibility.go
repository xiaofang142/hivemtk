package service

import (
	"errors"
	"math/big"
	"sort"
	"strings"
	"time"
)

var (
	ErrSupplyChainQueryScopeInvalid = errors.New("supply-chain query viewer scope invalid")
	ErrSupplyChainQueryProofInvalid = errors.New("supply-chain query permission proof invalid")
	ErrSupplyChainQueryInputInvalid = errors.New("supply-chain query input invalid")
)

const (
	SupplyChainQuerySurfaceSearch      = "search"
	SupplyChainQuerySurfaceCustomer360 = "customer360"
	SupplyChainQuerySurfaceChat        = "chat"
	SupplyChainQuerySurfaceAssistant   = "assistant"

	SupplyChainQueryStatusMatched        = "matched"
	SupplyChainQueryStatusNoVisibleMatch = "no_visible_match"
	SupplyChainQueryStatusProcessing     = "processing"
	SupplyChainQueryStatusFailed         = "failed"
	SupplyChainQueryStatusRestricted     = "restricted"

	SupplyChainQueryTaskStatusNone      = "none"
	SupplyChainQueryTaskStatusPending   = "pending"
	SupplyChainQueryTaskStatusRunning   = "running"
	SupplyChainQueryTaskStatusCompleted = "completed"
	SupplyChainQueryTaskStatusFailed    = "failed"

	SupplyChainQueryRoleBuyer  = "buyer"
	SupplyChainQueryRoleSeller = "seller"

	SupplyChainQuerySearchModeKeywordStructured = "keyword_structured"

	SupplyChainQueryCoverageComplete              = "complete"
	SupplyChainQueryCoverageKeywordStructuredOnly = "keyword_structured_only"
	SupplyChainQueryCoveragePartial               = "partial"
	SupplyChainQueryCoverageRestricted            = "restricted"

	SupplyChainQueryHintNoVisibleItems = "no_visible_items"

	SupplyChainQueryMaxPage     = 100000
	SupplyChainQueryMaxPageSize = 100
)

type SupplyChainQueryViewerScope struct {
	TenantID          uint
	UserID            uint
	AccountIDs        []string
	IncludeHistorical bool
}

type SupplyChainQueryTenantPermissionProof struct {
	TenantID uint
	Current  bool
}

type SupplyChainQueryAccountPermissionProof struct {
	TenantID     uint
	ViewerUserID uint
	AccountID    string
	Current      bool
	Allowed      bool
}

type SupplyChainQueryCustomerPermissionProof struct {
	TenantID     uint
	ViewerUserID uint
	CustomerID   string
	Current      bool
	Allowed      bool
}

type SupplyChainQuerySourcePermissionProof struct {
	TenantID     uint
	ViewerUserID uint
	AccountID    string
	SessionID    string
	MessageID    string
	AuthorID     string
	Current      bool
	Allowed      bool
}

type SupplyChainQueryPermissionProofs struct {
	Tenant    SupplyChainQueryTenantPermissionProof
	Accounts  []SupplyChainQueryAccountPermissionProof
	Customers []SupplyChainQueryCustomerPermissionProof
	Sources   []SupplyChainQuerySourcePermissionProof
}

type SupplyChainQueryEvidence struct {
	TenantID          uint
	EvidenceID        string
	SourceType        string
	SourceAccountID   string
	SourceAccountName string
	SessionID         string
	MessageID         string
	AuthorID          string
	AuthorName        string
	SupportedField    string
	OccurredAt        *time.Time
	Excerpt           string
}

type SupplyChainQueryItem struct {
	TenantID           uint
	ItemID             string
	CustomerID         string
	CustomerName       string
	Role               string
	SourceAccountID    string
	SourceAccountName  string
	Title              string
	ProductServiceType string
	ItemRevision       uint
	Specification      string
	Price              string
	PriceMin           string
	PriceMax           string
	Currency           string
	Unit               string
	Location           string
	ValidFrom          *time.Time
	ValidUntil         *time.Time
	Historical         bool
	ContextOnly        bool
	Evidence           []SupplyChainQueryEvidence
}

type SupplyChainQueryPair struct {
	TenantID     uint
	PairID       string
	BuyerItemID  string
	SellerItemID string
}

type SupplyChainQueryTaskState struct {
	TenantID uint
	Status   string
}

type SupplyChainQueryPagination struct {
	BuyerPage      int
	BuyerPageSize  int
	SellerPage     int
	SellerPageSize int
}

type SupplyChainQueryTarget struct {
	CustomerID string
	ItemID     string
	SessionID  string
	MessageID  string
}

type SupplyChainQueryInput struct {
	Surface           string
	SearchMode        string
	Viewer            SupplyChainQueryViewerScope
	Proofs            SupplyChainQueryPermissionProofs
	Items             []SupplyChainQueryItem
	Pairs             []SupplyChainQueryPair
	Task              SupplyChainQueryTaskState
	Target            *SupplyChainQueryTarget
	Filters           SupplyChainQueryFilters
	Pagination        SupplyChainQueryPagination
	IncludeHistorical bool
	Coverage          string
	Truncated         bool
}

type SupplyChainQueryFilters struct {
	Keyword       string
	Specification string
	Price         string
	PriceMin      string
	PriceMax      string
	Currency      string
	Unit          string
	Location      string
	ValidFrom     string
	ValidUntil    string
}

type SupplyChainQueryProjectedEvidence struct {
	EvidenceID        string
	SourceType        string
	SourceAccountID   string
	SourceAccountName string
	SessionID         string
	MessageID         string
	AuthorID          string
	AuthorName        string
	SupportedField    string
	OccurredAt        *time.Time
	Excerpt           string
}

type SupplyChainQueryProjectedSide struct {
	ItemID             string
	CustomerID         string
	CustomerName       string
	Role               string
	SourceAccountID    string
	SourceAccountName  string
	Title              string
	ProductServiceType string
	ItemRevision       uint
	Specification      string
	Price              string
	PriceMin           string
	PriceMax           string
	Currency           string
	Unit               string
	Location           string
	ValidFrom          *time.Time
	ValidUntil         *time.Time
	Evidence           []SupplyChainQueryProjectedEvidence
	SourceRestricted   bool
}

type SupplyChainQueryProjectedMatch struct {
	PairID      string
	Counterpart SupplyChainQueryProjectedSide
}

type SupplyChainQueryProjectedItem struct {
	SupplyChainQueryProjectedSide
	Historical        bool
	Matches           []SupplyChainQueryProjectedMatch
	VisibleMatchCount int
}

type SupplyChainQueryListPage struct {
	Role           string
	Page           int
	PageSize       int
	TotalItems     int
	TotalCustomers int
	HasMore        bool
	Items          []SupplyChainQueryProjectedItem
}

type SupplyChainQueryProjection struct {
	TenantID   uint
	Surface    string
	Status     string
	TaskStatus string
	Hint       string
	Buyer      SupplyChainQueryListPage
	Seller     SupplyChainQueryListPage
	Coverage   string
	Truncated  bool
}

type supplyChainQuerySourceKey struct {
	AccountID string
	SessionID string
	MessageID string
	AuthorID  string
}

type supplyChainQueryProofIndex struct {
	accounts  map[string]SupplyChainQueryAccountPermissionProof
	customers map[string]SupplyChainQueryCustomerPermissionProof
	sources   map[supplyChainQuerySourceKey]SupplyChainQuerySourcePermissionProof
}

type supplyChainQueryVisibleItem struct {
	side           SupplyChainQueryProjectedSide
	historical     bool
	contextOnly    bool
	matches        []SupplyChainQueryProjectedMatch
	matchesFilters bool
}

func ProjectSupplyChainQuery(input SupplyChainQueryInput) (*SupplyChainQueryProjection, error) {
	if !supplyChainQuerySurfaceValid(input.Surface) || !supplyChainQuerySearchModeValid(input.SearchMode) || !supplyChainQueryPaginationValid(input.Pagination) {
		return nil, ErrSupplyChainQueryInputInvalid
	}
	scope, scopeAccounts, err := supplyChainQueryNormalizeScope(input.Viewer)
	if err != nil {
		return nil, err
	}
	if input.IncludeHistorical && !scope.IncludeHistorical {
		return nil, ErrSupplyChainQueryScopeInvalid
	}
	proofs, err := supplyChainQueryBuildProofIndex(scope, scopeAccounts, input.Proofs)
	if err != nil {
		return nil, err
	}
	taskStatus, err := supplyChainQueryNormalizeTaskStatus(scope.TenantID, input.Task)
	if err != nil {
		return nil, err
	}
	filters := input.Filters
	filters.Keyword = strings.TrimSpace(filters.Keyword)
	filters.Specification = strings.TrimSpace(filters.Specification)
	filters.Price = strings.TrimSpace(filters.Price)
	filters.PriceMin = strings.TrimSpace(filters.PriceMin)
	filters.PriceMax = strings.TrimSpace(filters.PriceMax)
	filters.Currency = strings.TrimSpace(filters.Currency)
	filters.Unit = strings.TrimSpace(filters.Unit)
	filters.Location = strings.TrimSpace(filters.Location)
	filters.ValidFrom = strings.TrimSpace(filters.ValidFrom)
	filters.ValidUntil = strings.TrimSpace(filters.ValidUntil)
	validFrom, err := supplyChainQueryParseDate(filters.ValidFrom)
	if err != nil {
		return nil, err
	}
	validUntil, err := supplyChainQueryParseDate(filters.ValidUntil)
	if err != nil || (validFrom != nil && validUntil != nil && validFrom.After(*validUntil)) {
		return nil, ErrSupplyChainQueryInputInvalid
	}
	if validUntil != nil {
		endOfValidUntilDate := validUntil.AddDate(0, 0, 1)
		validUntil = &endOfValidUntilDate
	}
	if !supplyChainQueryPriceRangeValid(filters.PriceMin, filters.PriceMax) {
		return nil, ErrSupplyChainQueryInputInvalid
	}
	items, itemMap, err := supplyChainQueryNormalizeItems(scope.TenantID, input.Items)
	if err != nil {
		return nil, err
	}
	pairs, err := supplyChainQueryNormalizePairs(scope.TenantID, input.Pairs, itemMap)
	if err != nil {
		return nil, err
	}
	target, err := supplyChainQueryNormalizeTarget(input.Target)
	if err != nil {
		return nil, err
	}
	includeHistorical := scope.IncludeHistorical && input.IncludeHistorical
	visible := make(map[string]*supplyChainQueryVisibleItem)
	for _, item := range items {
		if item.Historical && !includeHistorical {
			continue
		}
		side, ok := supplyChainQueryProjectSide(scopeAccounts, proofs, item)
		if !ok {
			continue
		}
		visible[item.ItemID] = &supplyChainQueryVisibleItem{
			side:           side,
			historical:     item.Historical,
			contextOnly:    item.ContextOnly,
			matches:        []SupplyChainQueryProjectedMatch{},
			matchesFilters: supplyChainQueryItemMatchesFilters(item, side, filters, validFrom, validUntil),
		}
	}
	customerTargetApproved := false
	if target != nil && target.CustomerID != "" && target.ItemID == "" && target.SessionID == "" && target.MessageID == "" {
		customerProof, exists := proofs.customers[target.CustomerID]
		if !exists || !customerProof.Current || !customerProof.Allowed {
			return supplyChainQueryRestrictedProjection(scope.TenantID, input.Surface, taskStatus, input.Pagination), nil
		}
		customerTargetApproved = true
		for _, item := range input.Items {
			if item.CustomerID != target.CustomerID {
				continue
			}
			if _, inScope := scopeAccounts[item.SourceAccountID]; !inScope {
				return supplyChainQueryRestrictedProjection(scope.TenantID, input.Surface, taskStatus, input.Pagination), nil
			}
			accountProof, accountProofExists := proofs.accounts[item.SourceAccountID]
			if !accountProofExists || !accountProof.Current || !accountProof.Allowed {
				return supplyChainQueryRestrictedProjection(scope.TenantID, input.Surface, taskStatus, input.Pagination), nil
			}
		}
	}
	if target != nil && !customerTargetApproved {
		targetVisible := false
		for _, item := range visible {
			if supplyChainQueryItemMatchesTarget(item.side, target) {
				targetVisible = true
				break
			}
		}
		if !targetVisible {
			return supplyChainQueryRestrictedProjection(scope.TenantID, input.Surface, taskStatus, input.Pagination), nil
		}
	}
	for _, pair := range pairs {
		buyer, buyerVisible := visible[pair.BuyerItemID]
		seller, sellerVisible := visible[pair.SellerItemID]
		if !buyerVisible || !sellerVisible || buyer.historical || seller.historical {
			continue
		}
		buyer.matches = append(buyer.matches, SupplyChainQueryProjectedMatch{
			PairID:      pair.PairID,
			Counterpart: supplyChainQueryCloneSide(seller.side),
		})
		seller.matches = append(seller.matches, SupplyChainQueryProjectedMatch{
			PairID:      pair.PairID,
			Counterpart: supplyChainQueryCloneSide(buyer.side),
		})
	}
	for itemID, item := range visible {
		if !item.matchesFilters {
			delete(visible, itemID)
		}
	}
	for _, item := range visible {
		sort.SliceStable(item.matches, func(left, right int) bool {
			return item.matches[left].PairID < item.matches[right].PairID
		})
	}
	if target != nil {
		targeted := make(map[string]*supplyChainQueryVisibleItem)
		for itemID, item := range visible {
			if supplyChainQueryItemMatchesTarget(item.side, target) {
				targeted[itemID] = item
			}
		}
		visible = targeted
	}
	buyerItems := make([]SupplyChainQueryProjectedItem, 0, len(visible))
	sellerItems := make([]SupplyChainQueryProjectedItem, 0, len(visible))
	sourceRestricted := false
	for _, item := range visible {
		if item.contextOnly {
			continue
		}
		if item.side.SourceRestricted {
			sourceRestricted = true
		}
		projected := SupplyChainQueryProjectedItem{
			SupplyChainQueryProjectedSide: supplyChainQueryCloneSide(item.side),
			Historical:                    item.historical,
			Matches:                       make([]SupplyChainQueryProjectedMatch, len(item.matches)),
			VisibleMatchCount:             len(item.matches),
		}
		copy(projected.Matches, item.matches)
		if projected.Role == SupplyChainQueryRoleBuyer {
			buyerItems = append(buyerItems, projected)
		} else {
			sellerItems = append(sellerItems, projected)
		}
	}
	sort.SliceStable(buyerItems, func(left, right int) bool {
		return supplyChainQueryItemLess(buyerItems[left], buyerItems[right])
	})
	sort.SliceStable(sellerItems, func(left, right int) bool {
		return supplyChainQueryItemLess(sellerItems[left], sellerItems[right])
	})
	buyerPage := supplyChainQueryBuildPage(SupplyChainQueryRoleBuyer, buyerItems, input.Pagination.BuyerPage, input.Pagination.BuyerPageSize)
	sellerPage := supplyChainQueryBuildPage(SupplyChainQueryRoleSeller, sellerItems, input.Pagination.SellerPage, input.Pagination.SellerPageSize)
	status := supplyChainQueryStatus(buyerPage.TotalItems+sellerPage.TotalItems, taskStatus)
	hint := ""
	if target != nil && status == SupplyChainQueryStatusNoVisibleMatch {
		hint = SupplyChainQueryHintNoVisibleItems
	}
	coverage := input.Coverage
	if coverage == "" {
		coverage = SupplyChainQueryCoverageComplete
		if input.Surface == SupplyChainQuerySurfaceSearch || input.SearchMode == SupplyChainQuerySearchModeKeywordStructured {
			coverage = SupplyChainQueryCoverageKeywordStructuredOnly
		}
	}
	truncated := input.Truncated || sourceRestricted || buyerPage.HasMore || sellerPage.HasMore
	if truncated && coverage == SupplyChainQueryCoverageComplete {
		coverage = SupplyChainQueryCoveragePartial
	}
	return &SupplyChainQueryProjection{
		TenantID:   scope.TenantID,
		Surface:    input.Surface,
		Status:     status,
		TaskStatus: taskStatus,
		Hint:       hint,
		Buyer:      buyerPage,
		Seller:     sellerPage,
		Coverage:   coverage,
		Truncated:  truncated,
	}, nil
}

func supplyChainQueryItemMatchesFilters(item SupplyChainQueryItem, side SupplyChainQueryProjectedSide, filters SupplyChainQueryFilters, validFrom, validUntil *time.Time) bool {
	if !supplyChainQueryContainsFold(item.Title, filters.Keyword) &&
		!supplyChainQueryContainsFold(item.Specification, filters.Keyword) &&
		!supplyChainQueryContainsFold(item.Price, filters.Keyword) &&
		!supplyChainQueryContainsFold(item.Location, filters.Keyword) &&
		!supplyChainQueryEvidenceContainsFold(side.Evidence, filters.Keyword) {
		return false
	}
	if !supplyChainQueryContainsFold(item.Specification, filters.Specification) ||
		!supplyChainQueryContainsFold(item.Price, filters.Price) ||
		!supplyChainQueryContainsFold(item.Location, filters.Location) {
		return false
	}
	if !supplyChainQueryPriceMatches(item, filters) {
		return false
	}
	if validFrom != nil && item.ValidUntil != nil && item.ValidUntil.Before(*validFrom) {
		return false
	}
	if validFrom != nil && item.ValidUntil == nil {
		return false
	}
	if validUntil != nil && item.ValidFrom != nil && !item.ValidFrom.Before(*validUntil) {
		return false
	}
	if validUntil != nil && item.ValidFrom == nil {
		return false
	}
	return true
}

func supplyChainQueryPriceRangeValid(minimum, maximum string) bool {
	minimumValue, minimumValid := supplyChainQueryParsePrice(minimum)
	maximumValue, maximumValid := supplyChainQueryParsePrice(maximum)
	if !minimumValid || !maximumValid {
		return false
	}
	return minimumValue == nil || maximumValue == nil || minimumValue.Cmp(maximumValue) <= 0
}

func supplyChainQueryPriceMatches(item SupplyChainQueryItem, filters SupplyChainQueryFilters) bool {
	if filters.PriceMin == "" && filters.PriceMax == "" && filters.Currency == "" && filters.Unit == "" {
		return true
	}
	itemMinimum, itemMinimumValid := supplyChainQueryParsePrice(item.PriceMin)
	itemMaximum, itemMaximumValid := supplyChainQueryParsePrice(item.PriceMax)
	if !itemMinimumValid || !itemMaximumValid {
		return false
	}
	if (filters.PriceMin != "" || filters.PriceMax != "") && (itemMinimum == nil || itemMaximum == nil) {
		return false
	}
	if filters.PriceMin != "" {
		minimum, _ := supplyChainQueryParsePrice(filters.PriceMin)
		if itemMaximum.Cmp(minimum) < 0 {
			return false
		}
	}
	if filters.PriceMax != "" {
		maximum, _ := supplyChainQueryParsePrice(filters.PriceMax)
		if itemMinimum.Cmp(maximum) > 0 {
			return false
		}
	}
	return supplyChainQueryEqualsFold(item.Currency, filters.Currency) && supplyChainQueryEqualsFold(item.Unit, filters.Unit)
}

func supplyChainQueryParsePrice(value string) (*big.Rat, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, true
	}
	if strings.HasPrefix(value, "+") || strings.HasPrefix(value, "-") || strings.Count(value, ".") > 1 || strings.Trim(value, "0123456789.") != "" {
		return nil, false
	}
	parsed, ok := new(big.Rat).SetString(value)
	return parsed, ok && parsed.Sign() >= 0
}

func supplyChainQueryEqualsFold(value, filter string) bool {
	filter = strings.TrimSpace(filter)
	return filter == "" || strings.EqualFold(strings.TrimSpace(value), filter)
}

func supplyChainQueryContainsFold(value, query string) bool {
	query = strings.TrimSpace(query)
	return query == "" || strings.Contains(strings.ToLower(value), strings.ToLower(query))
}

func supplyChainQueryEvidenceContainsFold(evidence []SupplyChainQueryProjectedEvidence, query string) bool {
	for _, entry := range evidence {
		if supplyChainQueryContainsFold(entry.Excerpt, query) {
			return true
		}
	}
	return strings.TrimSpace(query) == ""
}

func supplyChainQueryParseDate(value string) (*time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	parsed, err := time.Parse("2006-01-02", value)
	if err != nil {
		return nil, ErrSupplyChainQueryInputInvalid
	}
	return &parsed, nil
}

func supplyChainQuerySurfaceValid(surface string) bool {
	switch surface {
	case SupplyChainQuerySurfaceSearch, SupplyChainQuerySurfaceCustomer360, SupplyChainQuerySurfaceChat, SupplyChainQuerySurfaceAssistant:
		return true
	default:
		return false
	}
}

func supplyChainQuerySearchModeValid(mode string) bool {
	switch mode {
	case "", SupplyChainQuerySearchModeKeywordStructured:
		return true
	default:
		return false
	}
}

func supplyChainQueryPaginationValid(pagination SupplyChainQueryPagination) bool {
	return supplyChainQueryPageValid(pagination.BuyerPage, pagination.BuyerPageSize) &&
		supplyChainQueryPageValid(pagination.SellerPage, pagination.SellerPageSize)
}

func supplyChainQueryPageValid(page, pageSize int) bool {
	return page >= 1 && page <= SupplyChainQueryMaxPage && pageSize >= 1 && pageSize <= SupplyChainQueryMaxPageSize
}

func supplyChainQueryNormalizeScope(scope SupplyChainQueryViewerScope) (SupplyChainQueryViewerScope, map[string]struct{}, error) {
	if scope.TenantID == 0 || scope.UserID == 0 || len(scope.AccountIDs) == 0 {
		return SupplyChainQueryViewerScope{}, nil, ErrSupplyChainQueryScopeInvalid
	}
	normalized := SupplyChainQueryViewerScope{
		TenantID:          scope.TenantID,
		UserID:            scope.UserID,
		IncludeHistorical: scope.IncludeHistorical,
	}
	accounts := make(map[string]struct{}, len(scope.AccountIDs))
	for _, rawAccountID := range scope.AccountIDs {
		accountID := strings.TrimSpace(rawAccountID)
		if accountID == "" {
			return SupplyChainQueryViewerScope{}, nil, ErrSupplyChainQueryScopeInvalid
		}
		if _, exists := accounts[accountID]; exists {
			return SupplyChainQueryViewerScope{}, nil, ErrSupplyChainQueryScopeInvalid
		}
		accounts[accountID] = struct{}{}
		normalized.AccountIDs = append(normalized.AccountIDs, accountID)
	}
	return normalized, accounts, nil
}

func supplyChainQueryBuildProofIndex(
	scope SupplyChainQueryViewerScope,
	scopeAccounts map[string]struct{},
	proofs SupplyChainQueryPermissionProofs,
) (supplyChainQueryProofIndex, error) {
	if !proofs.Tenant.Current || proofs.Tenant.TenantID != scope.TenantID {
		return supplyChainQueryProofIndex{}, ErrSupplyChainQueryProofInvalid
	}
	index := supplyChainQueryProofIndex{
		accounts:  make(map[string]SupplyChainQueryAccountPermissionProof, len(proofs.Accounts)),
		customers: make(map[string]SupplyChainQueryCustomerPermissionProof, len(proofs.Customers)),
		sources:   make(map[supplyChainQuerySourceKey]SupplyChainQuerySourcePermissionProof, len(proofs.Sources)),
	}
	for _, proof := range proofs.Accounts {
		proof.AccountID = strings.TrimSpace(proof.AccountID)
		if proof.TenantID != scope.TenantID || proof.ViewerUserID != scope.UserID || proof.AccountID == "" {
			return supplyChainQueryProofIndex{}, ErrSupplyChainQueryProofInvalid
		}
		if _, exists := index.accounts[proof.AccountID]; exists {
			return supplyChainQueryProofIndex{}, ErrSupplyChainQueryProofInvalid
		}
		if proof.Current && proof.Allowed {
			if _, inScope := scopeAccounts[proof.AccountID]; !inScope {
				return supplyChainQueryProofIndex{}, ErrSupplyChainQueryProofInvalid
			}
		}
		index.accounts[proof.AccountID] = proof
	}
	for _, proof := range proofs.Customers {
		proof.CustomerID = strings.TrimSpace(proof.CustomerID)
		if proof.TenantID != scope.TenantID || proof.ViewerUserID != scope.UserID || proof.CustomerID == "" {
			return supplyChainQueryProofIndex{}, ErrSupplyChainQueryProofInvalid
		}
		if _, exists := index.customers[proof.CustomerID]; exists {
			return supplyChainQueryProofIndex{}, ErrSupplyChainQueryProofInvalid
		}
		index.customers[proof.CustomerID] = proof
	}
	for _, proof := range proofs.Sources {
		proof.AccountID = strings.TrimSpace(proof.AccountID)
		proof.SessionID = strings.TrimSpace(proof.SessionID)
		proof.MessageID = strings.TrimSpace(proof.MessageID)
		proof.AuthorID = strings.TrimSpace(proof.AuthorID)
		if proof.TenantID != scope.TenantID || proof.ViewerUserID != scope.UserID ||
			proof.AccountID == "" || proof.SessionID == "" || proof.MessageID == "" || proof.AuthorID == "" {
			return supplyChainQueryProofIndex{}, ErrSupplyChainQueryProofInvalid
		}
		key := supplyChainQuerySourceKey{
			AccountID: proof.AccountID,
			SessionID: proof.SessionID,
			MessageID: proof.MessageID,
			AuthorID:  proof.AuthorID,
		}
		if _, exists := index.sources[key]; exists {
			return supplyChainQueryProofIndex{}, ErrSupplyChainQueryProofInvalid
		}
		if proof.Current && proof.Allowed {
			if _, inScope := scopeAccounts[proof.AccountID]; !inScope {
				return supplyChainQueryProofIndex{}, ErrSupplyChainQueryProofInvalid
			}
		}
		index.sources[key] = proof
	}
	return index, nil
}

func supplyChainQueryNormalizeTaskStatus(tenantID uint, task SupplyChainQueryTaskState) (string, error) {
	status := strings.TrimSpace(task.Status)
	if task.TenantID == 0 && status == "" {
		return SupplyChainQueryTaskStatusNone, nil
	}
	if task.TenantID != tenantID {
		return "", ErrSupplyChainQueryInputInvalid
	}
	switch status {
	case SupplyChainQueryTaskStatusNone, SupplyChainQueryTaskStatusPending, SupplyChainQueryTaskStatusRunning,
		SupplyChainQueryTaskStatusCompleted, SupplyChainQueryTaskStatusFailed:
		return status, nil
	default:
		return "", ErrSupplyChainQueryInputInvalid
	}
}

func supplyChainQueryNormalizeItems(tenantID uint, source []SupplyChainQueryItem) ([]SupplyChainQueryItem, map[string]SupplyChainQueryItem, error) {
	items := make([]SupplyChainQueryItem, 0, len(source))
	itemMap := make(map[string]SupplyChainQueryItem, len(source))
	for _, item := range source {
		item.ItemID = strings.TrimSpace(item.ItemID)
		item.CustomerID = strings.TrimSpace(item.CustomerID)
		item.SourceAccountID = strings.TrimSpace(item.SourceAccountID)
		item.ProductServiceType = strings.TrimSpace(item.ProductServiceType)
		if item.TenantID != tenantID || item.ItemID == "" || item.CustomerID == "" || item.SourceAccountID == "" ||
			(item.Role != SupplyChainQueryRoleBuyer && item.Role != SupplyChainQueryRoleSeller) {
			return nil, nil, ErrSupplyChainQueryInputInvalid
		}
		if _, exists := itemMap[item.ItemID]; exists {
			return nil, nil, ErrSupplyChainQueryInputInvalid
		}
		evidence := make([]SupplyChainQueryEvidence, 0, len(item.Evidence))
		for _, entry := range item.Evidence {
			entry.SourceAccountID = strings.TrimSpace(entry.SourceAccountID)
			entry.SessionID = strings.TrimSpace(entry.SessionID)
			entry.MessageID = strings.TrimSpace(entry.MessageID)
			entry.AuthorID = strings.TrimSpace(entry.AuthorID)
			if entry.TenantID != tenantID || entry.SourceAccountID == "" || entry.SessionID == "" ||
				entry.MessageID == "" || entry.AuthorID == "" {
				return nil, nil, ErrSupplyChainQueryInputInvalid
			}
			evidence = append(evidence, entry)
		}
		item.Evidence = evidence
		itemMap[item.ItemID] = item
		items = append(items, item)
	}
	return items, itemMap, nil
}

func supplyChainQueryNormalizePairs(
	tenantID uint,
	source []SupplyChainQueryPair,
	itemMap map[string]SupplyChainQueryItem,
) ([]SupplyChainQueryPair, error) {
	pairs := make([]SupplyChainQueryPair, 0, len(source))
	seen := make(map[string]struct{}, len(source))
	for _, pair := range source {
		pair.PairID = strings.TrimSpace(pair.PairID)
		pair.BuyerItemID = strings.TrimSpace(pair.BuyerItemID)
		pair.SellerItemID = strings.TrimSpace(pair.SellerItemID)
		if pair.TenantID != tenantID || pair.PairID == "" || pair.BuyerItemID == "" || pair.SellerItemID == "" ||
			pair.BuyerItemID == pair.SellerItemID {
			return nil, ErrSupplyChainQueryInputInvalid
		}
		if _, exists := seen[pair.PairID]; exists {
			return nil, ErrSupplyChainQueryInputInvalid
		}
		buyer, buyerExists := itemMap[pair.BuyerItemID]
		seller, sellerExists := itemMap[pair.SellerItemID]
		if !buyerExists || !sellerExists || buyer.Role != SupplyChainQueryRoleBuyer || seller.Role != SupplyChainQueryRoleSeller {
			return nil, ErrSupplyChainQueryInputInvalid
		}
		seen[pair.PairID] = struct{}{}
		pairs = append(pairs, pair)
	}
	return pairs, nil
}

func supplyChainQueryNormalizeTarget(target *SupplyChainQueryTarget) (*SupplyChainQueryTarget, error) {
	if target == nil {
		return nil, nil
	}
	normalized := SupplyChainQueryTarget{
		CustomerID: strings.TrimSpace(target.CustomerID),
		ItemID:     strings.TrimSpace(target.ItemID),
		SessionID:  strings.TrimSpace(target.SessionID),
		MessageID:  strings.TrimSpace(target.MessageID),
	}
	if normalized.CustomerID == "" && normalized.ItemID == "" && normalized.SessionID == "" && normalized.MessageID == "" {
		return nil, nil
	}
	if (normalized.SessionID == "") != (normalized.MessageID == "") {
		return nil, ErrSupplyChainQueryInputInvalid
	}
	return &normalized, nil
}

func supplyChainQueryProjectSide(
	scopeAccounts map[string]struct{},
	proofs supplyChainQueryProofIndex,
	item SupplyChainQueryItem,
) (SupplyChainQueryProjectedSide, bool) {
	if _, inScope := scopeAccounts[item.SourceAccountID]; !inScope {
		return SupplyChainQueryProjectedSide{}, false
	}
	accountProof, accountProofExists := proofs.accounts[item.SourceAccountID]
	if !accountProofExists || !accountProof.Current || !accountProof.Allowed {
		return SupplyChainQueryProjectedSide{}, false
	}
	customerProof, customerProofExists := proofs.customers[item.CustomerID]
	if !customerProofExists || !customerProof.Current || !customerProof.Allowed {
		return SupplyChainQueryProjectedSide{}, false
	}
	evidence := make([]SupplyChainQueryProjectedEvidence, 0, len(item.Evidence))
	sourceRestricted := false
	for _, entry := range item.Evidence {
		evidenceAllowed := supplyChainQueryEvidenceAllowed(scopeAccounts, proofs, entry)
		if !evidenceAllowed {
			sourceRestricted = true
			continue
		}
		evidence = append(evidence, SupplyChainQueryProjectedEvidence{
			EvidenceID:        entry.EvidenceID,
			SourceType:        entry.SourceType,
			SourceAccountID:   entry.SourceAccountID,
			SourceAccountName: entry.SourceAccountName,
			SessionID:         entry.SessionID,
			MessageID:         entry.MessageID,
			AuthorID:          entry.AuthorID,
			AuthorName:        entry.AuthorName,
			SupportedField:    entry.SupportedField,
			OccurredAt:        entry.OccurredAt,
			Excerpt:           entry.Excerpt,
		})
	}
	return SupplyChainQueryProjectedSide{
		ItemID:             item.ItemID,
		CustomerID:         item.CustomerID,
		CustomerName:       item.CustomerName,
		Role:               item.Role,
		SourceAccountID:    item.SourceAccountID,
		SourceAccountName:  item.SourceAccountName,
		Title:              item.Title,
		ProductServiceType: item.ProductServiceType,
		ItemRevision:       item.ItemRevision,
		Specification:      item.Specification,
		Price:              item.Price,
		PriceMin:           item.PriceMin,
		PriceMax:           item.PriceMax,
		Currency:           item.Currency,
		Unit:               item.Unit,
		Location:           item.Location,
		ValidFrom:          item.ValidFrom,
		ValidUntil:         item.ValidUntil,
		Evidence:           evidence,
		SourceRestricted:   sourceRestricted,
	}, true
}

func supplyChainQueryEvidenceAllowed(
	scopeAccounts map[string]struct{},
	proofs supplyChainQueryProofIndex,
	entry SupplyChainQueryEvidence,
) bool {
	if _, inScope := scopeAccounts[entry.SourceAccountID]; !inScope {
		return false
	}
	accountProof, accountProofExists := proofs.accounts[entry.SourceAccountID]
	if !accountProofExists || !accountProof.Current || !accountProof.Allowed {
		return false
	}
	sourceType := strings.ToLower(strings.TrimSpace(entry.SourceType))
	if sourceType == "manual" || strings.HasPrefix(entry.MessageID, "manual:") {
		return true
	}
	key := supplyChainQuerySourceKey{
		AccountID: entry.SourceAccountID,
		SessionID: entry.SessionID,
		MessageID: entry.MessageID,
		AuthorID:  entry.AuthorID,
	}
	sourceProof, sourceProofExists := proofs.sources[key]
	return sourceProofExists && sourceProof.Current && sourceProof.Allowed
}

func supplyChainQueryCloneSide(side SupplyChainQueryProjectedSide) SupplyChainQueryProjectedSide {
	cloned := side
	cloned.Evidence = make([]SupplyChainQueryProjectedEvidence, len(side.Evidence))
	copy(cloned.Evidence, side.Evidence)
	return cloned
}

func supplyChainQueryItemMatchesTarget(side SupplyChainQueryProjectedSide, target *SupplyChainQueryTarget) bool {
	if target.CustomerID != "" && side.CustomerID != target.CustomerID {
		return false
	}
	if target.ItemID != "" && side.ItemID != target.ItemID {
		return false
	}
	if target.SessionID != "" && target.MessageID != "" {
		matchedSource := false
		for _, evidence := range side.Evidence {
			if evidence.SessionID == target.SessionID && evidence.MessageID == target.MessageID {
				matchedSource = true
				break
			}
		}
		if !matchedSource {
			return false
		}
	}
	return true
}

func supplyChainQueryItemLess(left, right SupplyChainQueryProjectedItem) bool {
	if left.CustomerID != right.CustomerID {
		return left.CustomerID < right.CustomerID
	}
	return left.ItemID < right.ItemID
}

func supplyChainQueryBuildPage(
	role string,
	items []SupplyChainQueryProjectedItem,
	page int,
	pageSize int,
) SupplyChainQueryListPage {
	customers := make(map[string]struct{}, len(items))
	for _, item := range items {
		customers[item.CustomerID] = struct{}{}
	}
	total := int64(len(items))
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 1
	}
	size := int64(pageSize)
	pageIndex := int64(page - 1)
	start := total
	if pageIndex <= total/size {
		start = pageIndex * size
	}
	if start < 0 {
		start = 0
	}
	if start > total {
		start = total
	}
	end := total
	if size <= total-start {
		end = start + size
	}
	pageItems := make([]SupplyChainQueryProjectedItem, 0, end-start)
	pageItems = append(pageItems, items[int(start):int(end)]...)
	return SupplyChainQueryListPage{
		Role:           role,
		Page:           page,
		PageSize:       pageSize,
		TotalItems:     len(items),
		TotalCustomers: len(customers),
		HasMore:        end < total,
		Items:          pageItems,
	}
}

func supplyChainQueryStatus(visibleItems int, taskStatus string) string {
	if visibleItems > 0 {
		return SupplyChainQueryStatusMatched
	}
	switch taskStatus {
	case SupplyChainQueryTaskStatusPending, SupplyChainQueryTaskStatusRunning:
		return SupplyChainQueryStatusProcessing
	case SupplyChainQueryTaskStatusFailed:
		return SupplyChainQueryStatusFailed
	default:
		return SupplyChainQueryStatusNoVisibleMatch
	}
}

func supplyChainQueryRestrictedProjection(
	tenantID uint,
	surface string,
	taskStatus string,
	pagination SupplyChainQueryPagination,
) *SupplyChainQueryProjection {
	return &SupplyChainQueryProjection{
		TenantID:   tenantID,
		Surface:    surface,
		Status:     SupplyChainQueryStatusRestricted,
		TaskStatus: taskStatus,
		Buyer:      supplyChainQueryBuildPage(SupplyChainQueryRoleBuyer, nil, pagination.BuyerPage, pagination.BuyerPageSize),
		Seller:     supplyChainQueryBuildPage(SupplyChainQueryRoleSeller, nil, pagination.SellerPage, pagination.SellerPageSize),
		Coverage:   SupplyChainQueryCoverageRestricted,
	}
}
