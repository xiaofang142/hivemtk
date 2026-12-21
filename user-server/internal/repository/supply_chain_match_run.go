package repository

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrSupplyChainMatchRunUnavailable         = errors.New("supply-chain match run repository unavailable")
	ErrSupplyChainMatchRunInvalid             = errors.New("supply-chain match run invalid")
	ErrSupplyChainMatchRunNotFound            = errors.New("supply-chain match run record not found")
	ErrSupplyChainMatchRunConflict            = errors.New("supply-chain match run conflict")
	ErrSupplyChainMatchRunAuthorizationDenied = errors.New("supply-chain match run authorization denied")
)

type SupplyChainMatchStoredItem struct {
	Item     model.SupplyChainItem
	Revision model.SupplyChainItemRevision
	Evidence []model.SupplyChainItemEvidence
}

type SupplyChainMatchRunRecallRequest struct {
	TenantID             uint
	TriggerItemID        string
	TriggerRole          string
	TargetRole           string
	AuthorizedAccountIDs []string
	KeywordTokens        []string
	Category             string
	Currency             string
	PriceUnit            string
	Location             string
	Cursor               string
	Limit                int
}

type SupplyChainMatchRunRecallCandidate struct {
	TenantID        uint
	ItemID          string
	Role            string
	CustomerID      string
	SourceAccountID string
	Revision        int64
}

type SupplyChainMatchRunRecallPage struct {
	Candidates []SupplyChainMatchRunRecallCandidate
	NextCursor string
	HasMore    bool
}

type SupplyChainMatchPairWrite struct {
	PairID            string
	BuyerItemID       string
	BuyerRevision     uint
	SellerItemID      string
	SellerRevision    uint
	BuyerCustomerID   string
	SellerCustomerID  string
	MatchScopeID      string
	MatchScopeVersion uint
	FitClass          string
	QualificationJSON string
	PriceReason       string
}

type SupplyChainMatchPairInvalidation struct {
	TenantID uint
	PairID   string
	ScopeID  string
	ItemID   string
	Reason   string
	Now      time.Time
}

type SupplyChainMatchRunWrite struct {
	TenantID      uint
	TaskID        string
	ItemID        string
	ScopeID       string
	ScopeVersion  uint
	GroupID       string
	GroupVersion  uint
	Now           time.Time
	Pairs         []SupplyChainMatchPairWrite
	Invalidations []SupplyChainMatchPairInvalidation
}

type SupplyChainMatchPersistedPair struct {
	Pair                model.SupplyChainMatchPair
	Created             bool
	Updated             bool
	ContributionCreated int
}

type SupplyChainMatchRunPersistResult struct {
	Pairs              []SupplyChainMatchPersistedPair
	InvalidatedPairIDs []string
	InvalidatedCount   int64
}

type SupplyChainMatchRunRepository interface {
	SupplyChainMatchItemTriggerRepository
	LoadSupplyChainMatchTask(context.Context, uint, string) (*model.SupplyChainTask, error)
	LoadSupplyChainMatchScopeAuthorization(context.Context, uint, string, uint) (*model.SupplyChainMatchScopeAuthorization, error)
	ListSupplyChainMatchTaskItemIDs(context.Context, uint, string) ([]string, error)
	LoadSupplyChainMatchStoredItem(context.Context, uint, string) (*SupplyChainMatchStoredItem, error)
	RecallSupplyChainMatchCandidates(context.Context, SupplyChainMatchRunRecallRequest) (SupplyChainMatchRunRecallPage, error)
	PersistSupplyChainMatchRun(context.Context, SupplyChainMatchRunWrite) (*SupplyChainMatchRunPersistResult, error)
	InvalidateSupplyChainMatchPairs(context.Context, SupplyChainMatchPairInvalidation) (int64, error)
}

type supplyChainMatchRunRepository struct {
	database *gorm.DB
}

func NewSupplyChainMatchRunRepository() SupplyChainMatchRunRepository {
	return NewSupplyChainMatchRunRepositoryWithDB(db.GetDB())
}

func NewSupplyChainMatchRunRepositoryWithDB(database *gorm.DB) SupplyChainMatchRunRepository {
	return &supplyChainMatchRunRepository{database: database}
}

func (repository *supplyChainMatchRunRepository) LoadSupplyChainMatchTask(ctx context.Context, tenantID uint, taskID string) (*model.SupplyChainTask, error) {
	if repository == nil || repository.database == nil || !supplyChainMatchRunTenantContext(ctx, tenantID) || strings.TrimSpace(taskID) == "" {
		return nil, ErrSupplyChainMatchRunUnavailable
	}
	var task model.SupplyChainTask
	err := repository.database.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, strings.TrimSpace(taskID)).First(&task).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrSupplyChainMatchRunNotFound
	}
	if err != nil {
		return nil, err
	}
	return &task, nil
}

func (repository *supplyChainMatchRunRepository) LoadSupplyChainMatchScopeAuthorization(ctx context.Context, tenantID uint, scopeID string, version uint) (*model.SupplyChainMatchScopeAuthorization, error) {
	if repository == nil || repository.database == nil || !supplyChainMatchRunTenantContext(ctx, tenantID) || strings.TrimSpace(scopeID) == "" || version == 0 {
		return nil, ErrSupplyChainMatchRunUnavailable
	}
	var scope model.SupplyChainMatchScopeAuthorization
	err := repository.database.WithContext(ctx).Where("tenant_id = ? AND id = ? AND version = ?", tenantID, strings.TrimSpace(scopeID), version).First(&scope).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrSupplyChainMatchRunNotFound
	}
	if err != nil {
		return nil, err
	}
	return &scope, nil
}

func (repository *supplyChainMatchRunRepository) ListSupplyChainMatchTaskItemIDs(ctx context.Context, tenantID uint, taskID string) ([]string, error) {
	if repository == nil || repository.database == nil || !supplyChainMatchRunTenantContext(ctx, tenantID) || strings.TrimSpace(taskID) == "" {
		return nil, ErrSupplyChainMatchRunUnavailable
	}
	var taskItems []model.SupplyChainTaskItem
	err := repository.database.WithContext(ctx).
		Where("tenant_id = ? AND task_id = ?", tenantID, strings.TrimSpace(taskID)).
		Order("ordinal ASC, id ASC").Find(&taskItems).Error
	if err != nil {
		return nil, err
	}
	itemIDs := make([]string, 0, len(taskItems))
	for _, taskItem := range taskItems {
		itemIDs = append(itemIDs, taskItem.ItemID)
	}
	return itemIDs, nil
}

func (repository *supplyChainMatchRunRepository) LoadSupplyChainMatchStoredItem(ctx context.Context, tenantID uint, itemID string) (*SupplyChainMatchStoredItem, error) {
	if repository == nil || repository.database == nil || !supplyChainMatchRunTenantContext(ctx, tenantID) || strings.TrimSpace(itemID) == "" {
		return nil, ErrSupplyChainMatchRunUnavailable
	}
	var item model.SupplyChainItem
	err := repository.database.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, strings.TrimSpace(itemID)).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrSupplyChainMatchRunNotFound
	}
	if err != nil {
		return nil, err
	}
	if item.CurrentRevision == 0 {
		return nil, ErrSupplyChainMatchRunInvalid
	}
	revisionNumber := SupplyChainItemVisibleRevision(item)
	var revision model.SupplyChainItemRevision
	err = repository.database.WithContext(ctx).
		Where("tenant_id = ? AND item_id = ? AND revision = ?", tenantID, item.ID, revisionNumber).
		First(&revision).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrSupplyChainMatchRunInvalid
	}
	if err != nil {
		return nil, err
	}
	var evidence []model.SupplyChainItemEvidence
	err = repository.database.WithContext(ctx).
		Where("tenant_id = ? AND item_id = ? AND item_revision = ?", tenantID, item.ID, revisionNumber).
		Order("id ASC").Find(&evidence).Error
	if err != nil {
		return nil, err
	}
	return &SupplyChainMatchStoredItem{Item: item, Revision: revision, Evidence: evidence}, nil
}

func (repository *supplyChainMatchRunRepository) RecallSupplyChainMatchCandidates(ctx context.Context, request SupplyChainMatchRunRecallRequest) (SupplyChainMatchRunRecallPage, error) {
	if repository == nil || repository.database == nil || !supplyChainMatchRunTenantContext(ctx, request.TenantID) {
		return SupplyChainMatchRunRecallPage{}, ErrSupplyChainMatchRunUnavailable
	}
	if strings.TrimSpace(request.TriggerItemID) == "" ||
		(request.TriggerRole != model.SupplyChainRoleBuyer && request.TriggerRole != model.SupplyChainRoleSeller) ||
		(request.TargetRole != model.SupplyChainRoleBuyer && request.TargetRole != model.SupplyChainRoleSeller) ||
		request.TriggerRole == request.TargetRole || request.Limit <= 0 {
		return SupplyChainMatchRunRecallPage{}, ErrSupplyChainMatchRunInvalid
	}
	accounts := make([]string, 0, len(request.AuthorizedAccountIDs))
	seenAccounts := make(map[string]struct{}, len(request.AuthorizedAccountIDs))
	for _, rawAccountID := range request.AuthorizedAccountIDs {
		accountID := strings.TrimSpace(rawAccountID)
		if accountID == "" {
			return SupplyChainMatchRunRecallPage{}, ErrSupplyChainMatchRunInvalid
		}
		if _, exists := seenAccounts[accountID]; exists {
			continue
		}
		seenAccounts[accountID] = struct{}{}
		accounts = append(accounts, accountID)
	}
	if len(accounts) == 0 {
		return SupplyChainMatchRunRecallPage{}, ErrSupplyChainMatchRunInvalid
	}
	sort.Strings(accounts)
	cursor := strings.TrimSpace(request.Cursor)
	tokens := make([]string, 0, len(request.KeywordTokens))
	for _, rawToken := range request.KeywordTokens {
		token := strings.ToLower(strings.TrimSpace(rawToken))
		if token == "" {
			continue
		}
		if len(token) > 64 {
			token = token[:64]
		}
		tokens = append(tokens, token)
	}
	like := func(value string) string {
		return "%" + strings.ReplaceAll(strings.ToLower(value), "%", "\\.%") + "%"
	}
	// Hybrid projection-backed recall: keyword/structured filters run against the
	// projection index first; the base scan still covers items whose projection
	// row is missing or stale so recall coverage never silently shrinks. Both
	// sides keep the authorization filters (tenant/role/status/accounts) and the
	// cursor pagination, merged and deduplicated by item ID.
	recallPage := SupplyChainMatchRunRecallPage{}
	recallCache := make(map[string]string)
	collectRecallItems := func(fetch func(string, int) ([]model.SupplyChainItem, error), startCursor string, want int) ([]model.SupplyChainItem, error) {
		if want <= 0 {
			return nil, nil
		}
		collected := make([]model.SupplyChainItem, 0, want)
		scanCursor := startCursor
		for len(collected) < want {
			remaining := want - len(collected)
			batchLimit := remaining
			if batchLimit < 8 {
				batchLimit = 8
			}
			rawItems, err := fetch(scanCursor, batchLimit)
			if err != nil {
				return nil, err
			}
			if len(rawItems) == 0 {
				break
			}
			for _, item := range rawItems {
				canonicalCustomerID, valid, validErr := repository.supplyChainRecallItemCustomerValid(ctx, request.TenantID, item, recallCache)
				if validErr != nil {
					return nil, validErr
				}
				if !valid {
					continue
				}
				item.CustomerID = canonicalCustomerID
				collected = append(collected, item)
				if len(collected) >= want {
					break
				}
			}
			if len(collected) >= want || len(rawItems) < batchLimit {
				break
			}
			scanCursor = rawItems[len(rawItems)-1].ID
		}
		return collected, nil
	}
	fetchBaseItems := func(fetchCursor string, fetchLimit int) ([]model.SupplyChainItem, error) {
		return supplyChainMatchRunRecallBaseItems(ctx, repository, request, fetchCursor, accounts, fetchLimit)
	}
	if len(tokens) > 0 {
		fetchProjectedItems := func(fetchCursor string, fetchLimit int) ([]model.SupplyChainItem, error) {
			projectionQuery := repository.database.WithContext(ctx).
				Table("supply_chain_item_projections AS projections").
				Joins("JOIN supply_chain_items AS items ON items.tenant_id = projections.tenant_id AND items.id = projections.item_id").
				Where("projections.tenant_id = ? AND projections.role = ? AND projections.status = ? AND projections.source_account_id IN ?", request.TenantID, request.TargetRole, model.SupplyChainStatusActive, accounts).
				Where("items.current_revision = projections.revision").
				Where("items.id > ?", fetchCursor)
			keywordClauses := make([]string, 0, len(tokens))
			keywordArgs := make([]any, 0, len(tokens))
			for _, token := range tokens {
				keywordClauses = append(keywordClauses, "projections.keyword_text LIKE ?")
				keywordArgs = append(keywordArgs, like(token))
			}
			projectionQuery = projectionQuery.Where(strings.Join(keywordClauses, " OR "), keywordArgs...)
			if category := strings.TrimSpace(request.Category); category != "" {
				projectionQuery = projectionQuery.Where("LOWER(projections.specification_text) LIKE ?", like(category))
			}
			if currency := strings.TrimSpace(request.Currency); currency != "" {
				projectionQuery = projectionQuery.Where("UPPER(projections.currency) = ?", strings.ToUpper(currency))
			}
			if unit := strings.TrimSpace(request.PriceUnit); unit != "" {
				projectionQuery = projectionQuery.Where("LOWER(projections.unit) = ?", strings.ToLower(unit))
			}
			if location := strings.TrimSpace(request.Location); location != "" {
				projectionQuery = projectionQuery.Where("LOWER(projections.location_text) LIKE ?", like(location))
			}
			var projectedItems []model.SupplyChainItem
			if err := projectionQuery.Select("items.*").Order("items.id ASC").Limit(fetchLimit).Find(&projectedItems).Error; err != nil {
				return nil, err
			}
			return projectedItems, nil
		}
		projectedItems, err := collectRecallItems(fetchProjectedItems, cursor, request.Limit+1)
		if err != nil {
			return SupplyChainMatchRunRecallPage{}, err
		}
		recallPage = supplyChainMatchRunRecallPageFromItems(projectedItems, request.Limit)
		if len(recallPage.Candidates) >= request.Limit {
			return recallPage, nil
		}
		remaining := request.Limit - len(recallPage.Candidates)
		baseItems, err := collectRecallItems(fetchBaseItems, cursor, remaining+1)
		if err != nil {
			return SupplyChainMatchRunRecallPage{}, err
		}
		basePage := supplyChainMatchRunRecallPageFromItems(baseItems, remaining)
		merged := append(append([]SupplyChainMatchRunRecallCandidate{}, recallPage.Candidates...), basePage.Candidates...)
		page := SupplyChainMatchRunRecallPage{Candidates: merged, HasMore: recallPage.HasMore || basePage.HasMore, NextCursor: basePage.NextCursor}
		if page.NextCursor == "" {
			page.NextCursor = recallPage.NextCursor
		}
		return page, nil
	}
	baseItems, err := collectRecallItems(fetchBaseItems, cursor, request.Limit+1)
	if err != nil {
		return SupplyChainMatchRunRecallPage{}, err
	}
	return supplyChainMatchRunRecallPageFromItems(baseItems, request.Limit), nil
}

func (repository *supplyChainMatchRunRepository) supplyChainRecallItemCustomerValid(ctx context.Context, tenantID uint, item model.SupplyChainItem, cache map[string]string) (string, bool, error) {
	customerID := strings.TrimSpace(item.CustomerID)
	if customerID == "" {
		return "", false, nil
	}
	cacheKey := strings.TrimSpace(item.ID) + "\x00" + customerID
	if cached, exists := cache[cacheKey]; exists {
		if cached == "" {
			return "", false, nil
		}
		return cached, true, nil
	}
	customer, err := resolveSupplyChainCustomerForItem(ctx, repository.database, tenantID, item.ID, customerID, item.SourceAccountID)
	if err != nil {
		if errors.Is(err, ErrSupplyChainNotificationDetailForbidden) ||
			errors.Is(err, ErrSupplyChainCustomerDeleted) ||
			errors.Is(err, ErrSupplyChainCustomerResolutionInvalid) ||
			errors.Is(err, gorm.ErrRecordNotFound) {
			cache[cacheKey] = ""
			return "", false, nil
		}
		return "", false, err
	}
	if customer == nil || customer.TenantID != tenantID || customer.MergedIntoID != "" ||
		customer.DeletedAt.Valid || strings.TrimSpace(customer.Name) == "" {
		cache[cacheKey] = ""
		return "", false, nil
	}
	cache[cacheKey] = customer.ID
	return customer.ID, true, nil
}

func supplyChainMatchRunRecallBaseItems(ctx context.Context, repository *supplyChainMatchRunRepository, request SupplyChainMatchRunRecallRequest, cursor string, accounts []string, limit int) ([]model.SupplyChainItem, error) {
	if limit <= 0 {
		return nil, nil
	}
	query := repository.database.WithContext(ctx).
		Where("tenant_id = ? AND role = ? AND status = ? AND source_account_id IN ?", request.TenantID, request.TargetRole, model.SupplyChainStatusActive, accounts)
	if cursor != "" {
		query = query.Where("id > ?", cursor)
	}
	var items []model.SupplyChainItem
	if err := query.Order("id ASC").Limit(limit).Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

func supplyChainMatchRunRecallPageFromItems(items []model.SupplyChainItem, limit int) SupplyChainMatchRunRecallPage {
	hasMore := len(items) > limit
	if hasMore {
		items = items[:limit]
	}
	page := SupplyChainMatchRunRecallPage{HasMore: hasMore}
	for _, item := range items {
		page.Candidates = append(page.Candidates, SupplyChainMatchRunRecallCandidate{
			TenantID: item.TenantID, ItemID: item.ID, Role: item.Role,
			CustomerID: item.CustomerID, SourceAccountID: item.SourceAccountID,
			Revision: int64(SupplyChainItemVisibleRevision(item)),
		})
	}
	if hasMore && len(items) > 0 {
		page.NextCursor = items[len(items)-1].ID
	}
	return page
}

func (repository *supplyChainMatchRunRepository) PersistSupplyChainMatchRun(ctx context.Context, write SupplyChainMatchRunWrite) (*SupplyChainMatchRunPersistResult, error) {
	if repository == nil || repository.database == nil || !supplyChainMatchRunTenantContext(ctx, write.TenantID) {
		return nil, ErrSupplyChainMatchRunUnavailable
	}
	if write.Now.IsZero() {
		write.Now = time.Now().UTC()
	} else {
		write.Now = write.Now.UTC()
	}
	if !validSupplyChainMatchRunWrite(write) {
		return nil, ErrSupplyChainMatchRunInvalid
	}
	result := &SupplyChainMatchRunPersistResult{}
	err := repository.database.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		scopeAccounts, err := validateSupplyChainMatchRunCurrentScope(transaction, write)
		if err != nil {
			return err
		}
		for _, invalidation := range write.Invalidations {
			if invalidation.TenantID == 0 {
				invalidation.TenantID = write.TenantID
			}
			if invalidation.TenantID != write.TenantID {
				return ErrSupplyChainMatchRunInvalid
			}
			if invalidation.Now.IsZero() {
				invalidation.Now = write.Now
			}
			if !validSupplyChainMatchRunInvalidation(invalidation) {
				return ErrSupplyChainMatchRunInvalid
			}
			ids, err := applySupplyChainMatchPairInvalidation(transaction, invalidation)
			if err != nil {
				return err
			}
			result.InvalidatedPairIDs = append(result.InvalidatedPairIDs, ids...)
			result.InvalidatedCount += int64(len(ids))
		}
		seenPairIDs := make(map[string]struct{}, len(write.Pairs))
		for _, pairWrite := range write.Pairs {
			if _, exists := seenPairIDs[pairWrite.PairID]; exists {
				return fmt.Errorf("%w: duplicate pair write", ErrSupplyChainMatchRunInvalid)
			}
			seenPairIDs[pairWrite.PairID] = struct{}{}
			if err := validateSupplyChainMatchRunPairWrite(write, pairWrite, scopeAccounts); err != nil {
				return err
			}
			buyerItem, err := loadSupplyChainMatchRunCurrentItem(transaction, write.TenantID, pairWrite.BuyerItemID, pairWrite.BuyerRevision, model.SupplyChainRoleBuyer, write.Now)
			if err != nil {
				return err
			}
			sellerItem, err := loadSupplyChainMatchRunCurrentItem(transaction, write.TenantID, pairWrite.SellerItemID, pairWrite.SellerRevision, model.SupplyChainRoleSeller, write.Now)
			if err != nil {
				return err
			}
			if _, authorized := scopeAccounts[buyerItem.SourceAccountID]; !authorized {
				return fmt.Errorf("%w: buyer source outside scope", ErrSupplyChainMatchRunAuthorizationDenied)
			}
			if _, authorized := scopeAccounts[sellerItem.SourceAccountID]; !authorized {
				return fmt.Errorf("%w: seller source outside scope", ErrSupplyChainMatchRunAuthorizationDenied)
			}
			if err := invalidateSupplyChainMatchRunStaleRevisionPairs(transaction, write, pairWrite, result); err != nil {
				return err
			}
			persistedPair, created, updated, err := upsertSupplyChainMatchRunPair(transaction, write, pairWrite)
			if err != nil {
				return err
			}
			result.Pairs = append(result.Pairs, SupplyChainMatchPersistedPair{
				Pair: persistedPair, Created: created, Updated: updated,
			})
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrSupplyChainMatchRunInvalid) || errors.Is(err, ErrSupplyChainMatchRunUnavailable) ||
			errors.Is(err, ErrSupplyChainMatchRunConflict) || errors.Is(err, ErrSupplyChainMatchRunAuthorizationDenied) {
			return nil, err
		}
		return nil, fmt.Errorf("persist supply-chain match run: %w", err)
	}
	return result, nil
}

func (repository *supplyChainMatchRunRepository) InvalidateSupplyChainMatchPairs(ctx context.Context, invalidation SupplyChainMatchPairInvalidation) (int64, error) {
	if repository == nil || repository.database == nil || !supplyChainMatchRunTenantContext(ctx, invalidation.TenantID) {
		return 0, ErrSupplyChainMatchRunUnavailable
	}
	if invalidation.Now.IsZero() {
		invalidation.Now = time.Now().UTC()
	} else {
		invalidation.Now = invalidation.Now.UTC()
	}
	if !validSupplyChainMatchRunInvalidation(invalidation) {
		return 0, ErrSupplyChainMatchRunInvalid
	}
	var invalidated int64
	err := repository.database.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		ids, err := applySupplyChainMatchPairInvalidation(transaction, invalidation)
		if err != nil {
			return err
		}
		invalidated = int64(len(ids))
		return nil
	})
	if err != nil {
		return 0, err
	}
	return invalidated, nil
}

func supplyChainMatchRunTenantContext(ctx context.Context, tenantID uint) bool {
	if ctx == nil || tenant.IsSystemScope(ctx) || tenantID == 0 {
		return false
	}
	contextTenantID, ok := tenant.FromContext(ctx)
	return ok && contextTenantID != 0 && contextTenantID == tenantID
}

func validSupplyChainMatchRunWrite(write SupplyChainMatchRunWrite) bool {
	hasTask := strings.TrimSpace(write.TaskID) != ""
	hasItem := strings.TrimSpace(write.ItemID) != ""
	if write.TenantID == 0 || strings.TrimSpace(write.ScopeID) == "" ||
		write.ScopeVersion == 0 || strings.TrimSpace(write.GroupID) == "" || write.GroupVersion == 0 ||
		len(write.Pairs) == 0 && len(write.Invalidations) == 0 || hasTask == hasItem {
		return false
	}
	if hasItem && !validSupplyChainMatchRunIdentifier(write.ItemID, 64) {
		return false
	}
	return true
}

func validateSupplyChainMatchRunCurrentScope(transaction *gorm.DB, write SupplyChainMatchRunWrite) (map[string]struct{}, error) {
	var scope model.SupplyChainMatchScopeAuthorization
	err := transaction.Clauses(clause.Locking{Strength: "SHARE"}).
		Where("tenant_id = ? AND id = ? AND version = ?", write.TenantID, write.ScopeID, write.ScopeVersion).
		First(&scope).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("%w: scope not found", ErrSupplyChainMatchRunAuthorizationDenied)
	}
	if err != nil {
		return nil, err
	}
	if scope.Status != model.SupplyChainStatusActive ||
		(scope.EffectiveAt != nil && write.Now.Before(*scope.EffectiveAt)) ||
		(scope.ExpiresAt != nil && !write.Now.Before(*scope.ExpiresAt)) {
		return nil, fmt.Errorf("%w: scope is not current", ErrSupplyChainMatchRunAuthorizationDenied)
	}
	if scope.AgentID > 0 {
		if scope.GrantedToGroupID != write.GroupID || scope.GroupVersion != write.GroupVersion ||
			scope.GrantedToGroupID != SupplyChainAgentAutoGroupID(write.TenantID, scope.AgentID) {
			return nil, fmt.Errorf("%w: scope is not current", ErrSupplyChainMatchRunAuthorizationDenied)
		}
	}
	accounts, err := supplyChainMatchRunScopeAccounts(scope.AccountIDsJSON)
	if err != nil {
		return nil, fmt.Errorf("%w: scope accounts invalid", ErrSupplyChainMatchRunAuthorizationDenied)
	}
	if write.TaskID != "" {
		var task model.SupplyChainTask
		err = transaction.Clauses(clause.Locking{Strength: "SHARE"}).
			Where("tenant_id = ? AND id = ?", write.TenantID, write.TaskID).First(&task).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("%w: task not found", ErrSupplyChainMatchRunAuthorizationDenied)
		}
		if err != nil {
			return nil, err
		}
		if task.AuthorizationID != write.ScopeID || task.AuthorizationVersion != write.ScopeVersion ||
			task.AccountGroupID != write.GroupID || task.AccountGroupVersion != write.GroupVersion {
			return nil, fmt.Errorf("%w: task authorization mismatch", ErrSupplyChainMatchRunAuthorizationDenied)
		}
		if _, authorized := accounts[task.ChannelAccountID]; !authorized {
			return nil, fmt.Errorf("%w: task account outside scope", ErrSupplyChainMatchRunAuthorizationDenied)
		}
		return accounts, nil
	}
	var item model.SupplyChainItem
	err = transaction.Clauses(clause.Locking{Strength: "SHARE"}).
		Where("tenant_id = ? AND id = ?", write.TenantID, write.ItemID).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("%w: item not found", ErrSupplyChainMatchRunConflict)
	}
	if err != nil {
		return nil, err
	}
	if item.TenantID != write.TenantID || item.ID != write.ItemID {
		return nil, fmt.Errorf("%w: item state is not current", ErrSupplyChainMatchRunConflict)
	}
	if _, authorized := accounts[strings.TrimSpace(item.SourceAccountID)]; !authorized {
		return nil, fmt.Errorf("%w: item source outside scope", ErrSupplyChainMatchRunAuthorizationDenied)
	}
	return accounts, nil
}

func supplyChainMatchRunScopeAccounts(raw string) (map[string]struct{}, error) {
	var accountIDs []string
	if err := json.Unmarshal([]byte(raw), &accountIDs); err != nil || len(accountIDs) == 0 {
		return nil, ErrSupplyChainMatchRunAuthorizationDenied
	}
	accounts := make(map[string]struct{}, len(accountIDs))
	for _, rawAccountID := range accountIDs {
		accountID := strings.TrimSpace(rawAccountID)
		if accountID == "" {
			return nil, ErrSupplyChainMatchRunAuthorizationDenied
		}
		accounts[accountID] = struct{}{}
	}
	return accounts, nil
}

func validateSupplyChainMatchRunPairWrite(write SupplyChainMatchRunWrite, pairWrite SupplyChainMatchPairWrite, scopeAccounts map[string]struct{}) error {
	if pairWrite.MatchScopeID != write.ScopeID || pairWrite.MatchScopeVersion != write.ScopeVersion ||
		!validSupplyChainMatchRunIdentifier(pairWrite.BuyerItemID, 64) || !validSupplyChainMatchRunIdentifier(pairWrite.SellerItemID, 64) ||
		pairWrite.BuyerItemID == pairWrite.SellerItemID || pairWrite.BuyerRevision == 0 || pairWrite.SellerRevision == 0 ||
		!validSupplyChainMatchRunFitClass(pairWrite.FitClass) || !json.Valid([]byte(pairWrite.QualificationJSON)) ||
		strings.TrimSpace(pairWrite.QualificationJSON) == "" {
		return fmt.Errorf("%w: pair write fields invalid", ErrSupplyChainMatchRunInvalid)
	}
	if supplyChainMatchRunPairID(write.TenantID, pairWrite.BuyerItemID, pairWrite.BuyerRevision, pairWrite.SellerItemID, pairWrite.SellerRevision) != pairWrite.PairID {
		return fmt.Errorf("%w: pair ID is not canonical", ErrSupplyChainMatchRunInvalid)
	}
	if len(scopeAccounts) == 0 {
		return fmt.Errorf("%w: scope accounts missing", ErrSupplyChainMatchRunAuthorizationDenied)
	}
	return nil
}

func validSupplyChainMatchRunFitClass(fitClass string) bool {
	switch fitClass {
	case "exact", "partial", "pending":
		return true
	default:
		return false
	}
}

func validSupplyChainMatchRunIdentifier(value string, maxLength int) bool {
	return value != "" && len(value) <= maxLength && value == strings.TrimSpace(value) &&
		!strings.ContainsAny(value, "\x00\r\n")
}

func validSupplyChainMatchRunInvalidation(invalidation SupplyChainMatchPairInvalidation) bool {
	if invalidation.TenantID == 0 || invalidation.Now.IsZero() ||
		strings.TrimSpace(invalidation.Reason) == "" {
		return false
	}
	if strings.TrimSpace(invalidation.PairID) == "" && strings.TrimSpace(invalidation.ScopeID) == "" &&
		strings.TrimSpace(invalidation.ItemID) == "" {
		return false
	}
	return true
}

func loadSupplyChainMatchRunCurrentItem(transaction *gorm.DB, tenantID uint, itemID string, revision uint, role string, now time.Time) (model.SupplyChainItem, error) {
	var item model.SupplyChainItem
	err := transaction.Clauses(clause.Locking{Strength: "SHARE"}).
		Where("tenant_id = ? AND id = ?", tenantID, itemID).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.SupplyChainItem{}, fmt.Errorf("%w: item not found", ErrSupplyChainMatchRunConflict)
	}
	if err != nil {
		return model.SupplyChainItem{}, err
	}
	if item.Role != role || item.Status != model.SupplyChainStatusActive || SupplyChainItemVisibleRevision(item) != revision ||
		strings.TrimSpace(item.CustomerID) == "" || strings.TrimSpace(item.SourceAccountID) == "" {
		return model.SupplyChainItem{}, fmt.Errorf("%w: item state is not current", ErrSupplyChainMatchRunConflict)
	}
	if item.ValidFrom != nil && item.ValidUntil != nil && !item.ValidUntil.After(*item.ValidFrom) {
		return model.SupplyChainItem{}, fmt.Errorf("%w: item validity invalid", ErrSupplyChainMatchRunConflict)
	}
	if item.ValidFrom != nil && now.Before(*item.ValidFrom) {
		return model.SupplyChainItem{}, fmt.Errorf("%w: item not yet valid", ErrSupplyChainMatchRunConflict)
	}
	if item.ValidUntil != nil && !now.Before(*item.ValidUntil) {
		return model.SupplyChainItem{}, fmt.Errorf("%w: item expired", ErrSupplyChainMatchRunConflict)
	}
	var revisionRow model.SupplyChainItemRevision
	err = transaction.Clauses(clause.Locking{Strength: "SHARE"}).
		Where("tenant_id = ? AND item_id = ? AND revision = ?", tenantID, item.ID, revision).First(&revisionRow).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.SupplyChainItem{}, fmt.Errorf("%w: item revision missing", ErrSupplyChainMatchRunConflict)
	}
	if err != nil {
		return model.SupplyChainItem{}, err
	}
	return item, nil
}

func upsertSupplyChainMatchRunPair(transaction *gorm.DB, write SupplyChainMatchRunWrite, pairWrite SupplyChainMatchPairWrite) (model.SupplyChainMatchPair, bool, bool, error) {
	var existing model.SupplyChainMatchPair
	err := transaction.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("tenant_id = ? AND buyer_item_id = ? AND buyer_revision = ? AND seller_item_id = ? AND seller_revision = ?",
			write.TenantID, pairWrite.BuyerItemID, pairWrite.BuyerRevision, pairWrite.SellerItemID, pairWrite.SellerRevision).
		First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		scopeID := write.ScopeID
		scopeVersion := write.ScopeVersion
		pair := model.SupplyChainMatchPair{
			ID: pairWrite.PairID, TenantID: write.TenantID,
			BuyerItemID: pairWrite.BuyerItemID, BuyerRevision: pairWrite.BuyerRevision,
			SellerItemID: pairWrite.SellerItemID, SellerRevision: pairWrite.SellerRevision,
			MatchScopeID: &scopeID, MatchScopeVersion: &scopeVersion,
			FitClass: pairWrite.FitClass, QualificationJSON: pairWrite.QualificationJSON,
			PriceReason: pairWrite.PriceReason, Status: "pending",
		}
		if err := transaction.Create(&pair).Error; err != nil {
			return model.SupplyChainMatchPair{}, false, false, err
		}
		return pair, true, false, nil
	}
	if err != nil {
		return model.SupplyChainMatchPair{}, false, false, err
	}
	if existing.ID != pairWrite.PairID {
		return model.SupplyChainMatchPair{}, false, false, fmt.Errorf("%w: pair identity conflict", ErrSupplyChainMatchRunConflict)
	}
	status := existing.Status
	if status == "invalidated" || status == "" {
		status = "pending"
	}
	scopeID := write.ScopeID
	scopeVersion := write.ScopeVersion
	updates := map[string]any{
		"match_scope_id": scopeID, "match_scope_version": scopeVersion,
		"fit_class": pairWrite.FitClass, "qualification_json": pairWrite.QualificationJSON,
		"price_reason": pairWrite.PriceReason, "status": status,
		"invalidated_at": nil, "updated_at": write.Now,
	}
	if err := transaction.Model(&model.SupplyChainMatchPair{}).
		Where("tenant_id = ? AND id = ?", write.TenantID, existing.ID).Updates(updates).Error; err != nil {
		return model.SupplyChainMatchPair{}, false, false, err
	}
	existing.MatchScopeID = &scopeID
	existing.MatchScopeVersion = &scopeVersion
	existing.FitClass = pairWrite.FitClass
	existing.QualificationJSON = pairWrite.QualificationJSON
	existing.PriceReason = pairWrite.PriceReason
	existing.Status = status
	existing.InvalidatedAt = nil
	existing.UpdatedAt = write.Now
	return existing, false, true, nil
}

func invalidateSupplyChainMatchRunStaleRevisionPairs(transaction *gorm.DB, write SupplyChainMatchRunWrite, pairWrite SupplyChainMatchPairWrite, result *SupplyChainMatchRunPersistResult) error {
	query := transaction.Model(&model.SupplyChainMatchPair{}).
		Where("tenant_id = ? AND ((buyer_item_id = ? AND buyer_revision <> ?) OR (seller_item_id = ? AND seller_revision <> ?)) AND (status <> ? OR match_scope_id IS NOT NULL)",
			write.TenantID,
			pairWrite.BuyerItemID, pairWrite.BuyerRevision,
			pairWrite.SellerItemID, pairWrite.SellerRevision, "invalidated")
	var staleIDs []string
	if err := query.Pluck("id", &staleIDs).Error; err != nil {
		return err
	}
	if len(staleIDs) == 0 {
		return nil
	}
	update := transaction.Model(&model.SupplyChainMatchPair{}).
		Where("tenant_id = ? AND id IN ?", write.TenantID, staleIDs).
		Updates(map[string]any{
			"status": "invalidated", "invalidated_at": gorm.Expr("COALESCE(invalidated_at, ?)", write.Now),
			"updated_at": write.Now, "match_scope_id": nil, "match_scope_version": nil,
		})
	if update.Error != nil {
		return update.Error
	}
	result.InvalidatedPairIDs = append(result.InvalidatedPairIDs, staleIDs...)
	result.InvalidatedCount += int64(update.RowsAffected)
	return nil
}

func applySupplyChainMatchPairInvalidation(transaction *gorm.DB, invalidation SupplyChainMatchPairInvalidation) ([]string, error) {
	query := transaction.Model(&model.SupplyChainMatchPair{}).
		Where("tenant_id = ? AND status <> ?", invalidation.TenantID, "invalidated")
	if invalidation.PairID != "" {
		query = query.Where("id = ?", invalidation.PairID)
	}
	if invalidation.ScopeID != "" {
		query = query.Where("match_scope_id = ?", invalidation.ScopeID)
	}
	if invalidation.ItemID != "" {
		query = query.Where("((buyer_item_id = ?) OR (seller_item_id = ?))", invalidation.ItemID, invalidation.ItemID)
	}
	var ids []string
	if err := query.Pluck("id", &ids).Error; err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, nil
	}
	if err := transaction.Model(&model.SupplyChainMatchPair{}).
		Where("tenant_id = ? AND id IN ? AND status <> ?", invalidation.TenantID, ids, "invalidated").
		Updates(map[string]any{"status": "invalidated", "invalidated_at": invalidation.Now, "updated_at": invalidation.Now}).Error; err != nil {
		return nil, err
	}
	return ids, nil
}

func supplyChainMatchRunPairID(tenantID uint, buyerItemID string, buyerRevision uint, sellerItemID string, sellerRevision uint) string {
	canonical, err := json.Marshal(struct {
		TenantID       uint
		BuyerItemID    string
		BuyerRevision  uint
		SellerItemID   string
		SellerRevision uint
	}{tenantID, buyerItemID, buyerRevision, sellerItemID, sellerRevision})
	if err != nil {
		return ""
	}
	hash := sha256.Sum256(canonical)
	return hex.EncodeToString(hash[:])
}
