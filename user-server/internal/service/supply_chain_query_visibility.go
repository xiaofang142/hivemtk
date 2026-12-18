package service

import (
	"errors"
	"sort"
	"strings"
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
	TenantID        uint
	EvidenceID      string
	SourceType      string
	SourceAccountID string
	SessionID       string
	MessageID       string
	AuthorID        string
	Excerpt         string
}

type SupplyChainQueryItem struct {
	TenantID        uint
	ItemID          string
	CustomerID      string
	CustomerName    string
	Role            string
	SourceAccountID string
	Title           string
	Specification   string
	Price           string
	Historical      bool
	Evidence        []SupplyChainQueryEvidence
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
	Viewer            SupplyChainQueryViewerScope
	Proofs            SupplyChainQueryPermissionProofs
	Items             []SupplyChainQueryItem
	Pairs             []SupplyChainQueryPair
	Task              SupplyChainQueryTaskState
	Target            *SupplyChainQueryTarget
	Pagination        SupplyChainQueryPagination
	IncludeHistorical bool
	Coverage          string
	Truncated         bool
}

type SupplyChainQueryProjectedEvidence struct {
	EvidenceID      string
	SourceType      string
	SourceAccountID string
	SessionID       string
	MessageID       string
	AuthorID        string
	Excerpt         string
}

type SupplyChainQueryProjectedSide struct {
	ItemID           string
	CustomerID       string
	CustomerName     string
	Role             string
	SourceAccountID  string
	Title            string
	Specification    string
	Price            string
	Evidence         []SupplyChainQueryProjectedEvidence
	SourceRestricted bool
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
	side       SupplyChainQueryProjectedSide
	historical bool
	matches    []SupplyChainQueryProjectedMatch
}

func ProjectSupplyChainQuery(input SupplyChainQueryInput) (*SupplyChainQueryProjection, error) {
	if !supplyChainQuerySurfaceValid(input.Surface) || !supplyChainQueryPaginationValid(input.Pagination) {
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
			side:       side,
			historical: item.Historical,
			matches:    []SupplyChainQueryProjectedMatch{},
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
		if len(targeted) == 0 {
			return supplyChainQueryRestrictedProjection(scope.TenantID, input.Surface, taskStatus, input.Pagination), nil
		}
		visible = targeted
	}
	buyerItems := make([]SupplyChainQueryProjectedItem, 0, len(visible))
	sellerItems := make([]SupplyChainQueryProjectedItem, 0, len(visible))
	for _, item := range visible {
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
	coverage := input.Coverage
	if coverage == "" {
		coverage = "complete"
	}
	return &SupplyChainQueryProjection{
		TenantID:   scope.TenantID,
		Surface:    input.Surface,
		Status:     status,
		TaskStatus: taskStatus,
		Buyer:      buyerPage,
		Seller:     sellerPage,
		Coverage:   coverage,
		Truncated:  input.Truncated,
	}, nil
}

func supplyChainQuerySurfaceValid(surface string) bool {
	switch surface {
	case SupplyChainQuerySurfaceSearch, SupplyChainQuerySurfaceCustomer360, SupplyChainQuerySurfaceChat, SupplyChainQuerySurfaceAssistant:
		return true
	default:
		return false
	}
}

func supplyChainQueryPaginationValid(pagination SupplyChainQueryPagination) bool {
	return pagination.BuyerPage >= 1 && pagination.BuyerPageSize >= 1 &&
		pagination.SellerPage >= 1 && pagination.SellerPageSize >= 1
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
			EvidenceID:      entry.EvidenceID,
			SourceType:      entry.SourceType,
			SourceAccountID: entry.SourceAccountID,
			SessionID:       entry.SessionID,
			MessageID:       entry.MessageID,
			AuthorID:        entry.AuthorID,
			Excerpt:         entry.Excerpt,
		})
	}
	return SupplyChainQueryProjectedSide{
		ItemID:           item.ItemID,
		CustomerID:       item.CustomerID,
		CustomerName:     item.CustomerName,
		Role:             item.Role,
		SourceAccountID:  item.SourceAccountID,
		Title:            item.Title,
		Specification:    item.Specification,
		Price:            item.Price,
		Evidence:         evidence,
		SourceRestricted: sourceRestricted,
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
	start := (page - 1) * pageSize
	if start > len(items) {
		start = len(items)
	}
	end := start + pageSize
	if end > len(items) {
		end = len(items)
	}
	pageItems := make([]SupplyChainQueryProjectedItem, 0, end-start)
	pageItems = append(pageItems, items[start:end]...)
	return SupplyChainQueryListPage{
		Role:           role,
		Page:           page,
		PageSize:       pageSize,
		TotalItems:     len(items),
		TotalCustomers: len(customers),
		HasMore:        end < len(items),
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
		Coverage:   "restricted",
	}
}
