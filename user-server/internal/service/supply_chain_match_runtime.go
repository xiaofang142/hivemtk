package service

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

var (
	ErrSupplyChainMatchRunPermissionDenied  = errors.New("supply-chain match run permission denied")
	ErrSupplyChainMatchRunAccessUnavailable = errors.New("supply-chain match run access authorizer unavailable")
	ErrSupplyChainMatchRunInputInvalid      = errors.New("supply-chain match run input invalid")
)

const (
	SupplyChainMatchRunStatusMatched                 = "matched"
	SupplyChainMatchRunStatusNoMatch                 = "no_match"
	SupplyChainMatchRunStatusPendingConfirmation     = "pending_confirmation"
	SupplyChainMatchRunStatusInsufficientInformation = "insufficient_information"
	SupplyChainMatchRunStatusPermissionDenied        = "permission_denied"
	SupplyChainMatchRunStatusTechnicalFailure        = "technical_failure"

	SupplyChainMatchCandidateStatusMatched             = "matched"
	SupplyChainMatchCandidateStatusPendingConfirmation = "pending_confirmation"
	SupplyChainMatchCandidateStatusExcluded            = "excluded"

	SupplyChainMatchRunFailureAuthorizationUnavailable  = "authorization_unavailable"
	SupplyChainMatchRunFailureTenantDenied              = "tenant_denied"
	SupplyChainMatchRunFailureTenantMismatch            = "tenant_mismatch"
	SupplyChainMatchRunFailureServiceUnavailable        = "service_unavailable"
	SupplyChainMatchRunFailureTaskUnavailable           = "task_unavailable"
	SupplyChainMatchRunFailureScopeDenied               = "scope_denied"
	SupplyChainMatchRunFailureTaskItemsFailed           = "task_items_failed"
	SupplyChainMatchRunFailureItemUnavailable           = "item_unavailable"
	SupplyChainMatchRunFailureItemNotActive             = "item_not_active"
	SupplyChainMatchRunFailureItemNotYetValid           = "item_not_yet_valid"
	SupplyChainMatchRunFailureItemExpired               = "item_expired"
	SupplyChainMatchRunFailureItemValidityInvalid       = "item_validity_invalid"
	SupplyChainMatchRunFailureStaleRevision             = "stale_revision"
	SupplyChainMatchRunFailureScopeAccountDenied        = "scope_account_denied"
	SupplyChainMatchRunFailureItemAuthorizationDenied   = "item_authorization_denied"
	SupplyChainMatchRunFailureSourceAuthorizationDenied = "source_authorization_denied"
	SupplyChainMatchRunFailureRoleMismatch              = "role_mismatch"
	SupplyChainMatchRunFailureSelfPairForbidden         = "self_pair_forbidden"
	SupplyChainMatchRunFailureRecallFailed              = "recall_failed"
	SupplyChainMatchRunFailureRecallPaginationInvalid   = "recall_pagination_invalid"
	SupplyChainMatchRunFailureFactParseFailed           = "fact_parse_failed"
	SupplyChainMatchRunFailureItemLoadFailed            = "item_load_failed"
	SupplyChainMatchRunFailurePersistFailed             = "persist_failed"
	SupplyChainMatchRunFailureTechnicalFailure          = "technical_failure"

	supplyChainMatchRuntimeRecallPageSize = 50
)

type SupplyChainMatchItemAuthorizationRequest struct {
	TenantID        uint
	ScopeID         string
	ScopeVersion    uint
	GroupID         string
	GroupVersion    uint
	ItemID          string
	Revision        int64
	CustomerID      string
	Role            string
	SourceAccountID string
}

type SupplyChainMatchSourceAuthorizationRequest struct {
	TenantID         uint
	ScopeID          string
	ScopeVersion     uint
	GroupID          string
	GroupVersion     uint
	ItemID           string
	Revision         int64
	EvidenceID       string
	SourceType       string
	ChannelAccountID string
	ConversationID   string
	SystemMessageID  uint64
	ExternalEventID  string
	AuthorID         string
}

type SupplyChainMatchAccessAuthorizer interface {
	AuthorizeSupplyChainMatchItem(context.Context, SupplyChainMatchItemAuthorizationRequest) (bool, error)
	AuthorizeSupplyChainMatchSource(context.Context, SupplyChainMatchSourceAuthorizationRequest) (bool, error)
}

type SupplyChainMatchRunStore interface {
	LoadSupplyChainMatchTask(context.Context, uint, string) (*model.SupplyChainTask, error)
	LoadSupplyChainMatchScopeAuthorization(context.Context, uint, string, uint) (*model.SupplyChainMatchScopeAuthorization, error)
	ListSupplyChainMatchTaskItemIDs(context.Context, uint, string) ([]string, error)
	LoadSupplyChainMatchStoredItem(context.Context, uint, string) (*repository.SupplyChainMatchStoredItem, error)
	PersistSupplyChainMatchRun(context.Context, repository.SupplyChainMatchRunWrite) (*repository.SupplyChainMatchRunPersistResult, error)
	InvalidateSupplyChainMatchPairs(context.Context, repository.SupplyChainMatchPairInvalidation) (int64, error)
}

type SupplyChainMatchRecall interface {
	RecallSupplyChainMatchCandidates(context.Context, repository.SupplyChainMatchRunRecallRequest) (repository.SupplyChainMatchRunRecallPage, error)
}

type SupplyChainMatchRunResult struct {
	TenantID             uint
	TaskID               string
	ItemID               string
	AgentID              uint64
	AgentVersion         uint
	Status               string
	FailureCode          string
	ScopeID              string
	ScopeVersion         uint
	GroupID              string
	GroupVersion         uint
	Now                  time.Time
	Triggers             []SupplyChainMatchTriggerResult
	Pairs                []SupplyChainMatchPairResult
	SkippedCandidates    []SupplyChainMatchSkippedCandidate
	InvalidatedPairCount int64
}

type SupplyChainMatchTriggerResult struct {
	ItemID          string
	Revision        int64
	Role            string
	CustomerID      string
	SourceAccountID string
	Status          string
	FailureCode     string
	QualifiedCount  int
	PendingCount    int
	ExcludedCount   int
	FilteredCount   int
	CandidateCount  int
	Pages           int
	RecallComplete  bool
	RepairRequired  bool
	Candidates      []SupplyChainMatchTriggerCandidate
}

type SupplyChainMatchTriggerCandidate struct {
	PairID                string
	BuyerItemID           string
	BuyerRevision         uint
	BuyerCustomerID       string
	BuyerSourceAccountID  string
	SellerItemID          string
	SellerRevision        uint
	SellerCustomerID      string
	SellerSourceAccountID string
	Status                string
	Publishable           bool
	ReasonCode            string
	Evaluation            *SupplyChainMatchEvaluation
}

type SupplyChainMatchPairResult struct {
	PairID                string
	BuyerItemID           string
	BuyerRevision         uint
	BuyerCustomerID       string
	BuyerSourceAccountID  string
	SellerItemID          string
	SellerRevision        uint
	SellerCustomerID      string
	SellerSourceAccountID string
	MatchScopeID          string
	MatchScopeVersion     uint
	FitClass              string
	QualificationJSON     string
	PriceReason           string
	PairStatus            string
	Created               bool
	Updated               bool
	ContributionCreated   int
}

type SupplyChainMatchSkippedCandidate struct {
	TriggerItemID   string
	CandidateItemID string
	CandidateRole   string
	ReasonCode      string
}

type SupplyChainMatchRuntimeService struct {
	store            SupplyChainMatchRunStore
	recall           SupplyChainMatchRecall
	scopeVerifier    SupplyChainMatchScopeVerifier
	accessAuthorizer SupplyChainMatchAccessAuthorizer
	nowFn            func() time.Time
	RecallPageSize   int
}

func NewSupplyChainMatchRuntimeService(
	store SupplyChainMatchRunStore,
	recall SupplyChainMatchRecall,
	scopeVerifier SupplyChainMatchScopeVerifier,
	accessAuthorizer SupplyChainMatchAccessAuthorizer,
	nowFn func() time.Time,
) *SupplyChainMatchRuntimeService {
	if nowFn == nil {
		nowFn = time.Now
	}
	return &SupplyChainMatchRuntimeService{
		store: store, recall: recall, scopeVerifier: scopeVerifier,
		accessAuthorizer: accessAuthorizer, nowFn: nowFn,
		RecallPageSize: supplyChainMatchRuntimeRecallPageSize,
	}
}

type supplyChainMatchRuntimeRunState struct {
	tenantID      uint
	taskID        string
	itemID        string
	scopeID       string
	scopeVersion  uint
	groupID       string
	groupVersion  uint
	accounts      map[string]struct{}
	accountList   []string
	now           time.Time
	pairs         map[string]repository.SupplyChainMatchPairWrite
	invalidations map[string]repository.SupplyChainMatchPairInvalidation
}

type supplyChainMatchRuntimeTriggerOutcome struct {
	result           SupplyChainMatchTriggerResult
	pairs            map[string]repository.SupplyChainMatchPairWrite
	invalidations    map[string]repository.SupplyChainMatchPairInvalidation
	skipped          []SupplyChainMatchSkippedCandidate
	fatalStatus      string
	fatalFailureCode string
}

type supplyChainMatchRuntimeResolvedCandidate struct {
	buyerItemID           string
	buyerRevision         uint
	buyerCustomerID       string
	buyerSourceAccountID  string
	buyerFact             SupplyChainMatchBuyerFact
	sellerItemID          string
	sellerRevision        uint
	sellerCustomerID      string
	sellerSourceAccountID string
	sellerFact            SupplyChainMatchSellerFact
}

type supplyChainMatchRuntimeRevisionFacts struct {
	Buyer  SupplyChainMatchBuyerFact
	Seller SupplyChainMatchSellerFact
}

type supplyChainMatchRuntimeRankedResolved struct {
	resolved          supplyChainMatchRuntimeResolvedCandidate
	evaluation        SupplyChainMatchEvaluation
	buyerBudgetKey    *big.Rat
	buyerBudgetKeySet bool
}

func (service *SupplyChainMatchRuntimeService) RunTaskMatch(ctx context.Context, tenantID uint, taskID string) (*SupplyChainMatchRunResult, error) {
	now := time.Now().UTC()
	if service != nil && service.nowFn != nil {
		now = service.nowFn().UTC()
	}
	result := &SupplyChainMatchRunResult{TenantID: tenantID, TaskID: strings.TrimSpace(taskID), Now: now}
	if service == nil || service.nowFn == nil || service.store == nil || service.recall == nil {
		return supplyChainMatchRuntimeFailure(result, SupplyChainMatchRunStatusTechnicalFailure, SupplyChainMatchRunFailureServiceUnavailable), nil
	}
	if !supplyChainMatchRunTenantContext(ctx, tenantID) {
		return supplyChainMatchRuntimeFailure(result, SupplyChainMatchRunStatusPermissionDenied, SupplyChainMatchRunFailureTenantDenied), nil
	}
	if service.scopeVerifier == nil || service.accessAuthorizer == nil {
		return supplyChainMatchRuntimeFailure(result, SupplyChainMatchRunStatusPermissionDenied, SupplyChainMatchRunFailureAuthorizationUnavailable), nil
	}
	if strings.TrimSpace(taskID) == "" {
		return supplyChainMatchRuntimeFailure(result, SupplyChainMatchRunStatusPermissionDenied, SupplyChainMatchRunFailureTaskUnavailable), nil
	}
	task, err := service.store.LoadSupplyChainMatchTask(ctx, tenantID, strings.TrimSpace(taskID))
	if err != nil {
		if errors.Is(err, repository.ErrSupplyChainMatchRunNotFound) {
			return supplyChainMatchRuntimeFailure(result, SupplyChainMatchRunStatusPermissionDenied, SupplyChainMatchRunFailureTaskUnavailable), nil
		}
		return supplyChainMatchRuntimeFailure(result, SupplyChainMatchRunStatusTechnicalFailure, SupplyChainMatchRunFailureTaskUnavailable), nil
	}
	if task == nil || task.TenantID != tenantID || task.ID != strings.TrimSpace(taskID) ||
		strings.TrimSpace(task.AuthorizationID) == "" || task.AuthorizationVersion == 0 ||
		strings.TrimSpace(task.AccountGroupID) == "" || task.AccountGroupVersion == 0 ||
		strings.TrimSpace(task.ChannelAccountID) == "" {
		return supplyChainMatchRuntimeFailure(result, SupplyChainMatchRunStatusPermissionDenied, SupplyChainMatchRunFailureScopeDenied), nil
	}
	result.AgentID = task.AgentID
	result.AgentVersion = task.AgentVersion
	result.ScopeID = task.AuthorizationID
	result.ScopeVersion = task.AuthorizationVersion
	result.GroupID = task.AccountGroupID
	result.GroupVersion = task.AccountGroupVersion
	scope, err := service.store.LoadSupplyChainMatchScopeAuthorization(ctx, tenantID, task.AuthorizationID, task.AuthorizationVersion)
	if err != nil || scope == nil {
		result.InvalidatedPairCount = service.invalidateSupplyChainMatchScopePairs(ctx, tenantID, task.AuthorizationID, SupplyChainMatchRunFailureScopeDenied, now)
		return supplyChainMatchRuntimeFailure(result, SupplyChainMatchRunStatusPermissionDenied, SupplyChainMatchRunFailureScopeDenied), nil
	}
	accounts, accountList, scopeReason := supplyChainMatchRuntimeValidateScope(scope, task, tenantID, now)
	if scopeReason != "" {
		result.InvalidatedPairCount = service.invalidateSupplyChainMatchScopePairs(ctx, tenantID, task.AuthorizationID, scopeReason, now)
		return supplyChainMatchRuntimeFailure(result, SupplyChainMatchRunStatusPermissionDenied, SupplyChainMatchRunFailureScopeDenied), nil
	}
	scopeAuthorizer := NewSupplyChainMatchScopeAuthorizer(service.scopeVerifier)
	if err := scopeAuthorizer.Authorize(ctx, SupplyChainMatchScopeRequest{
		TenantID: tenantID, ActorUserID: scope.GrantedByUserID,
		AuthorizationID: scope.ID, Version: scope.Version, ChannelAccountIDs: append([]string(nil), accountList...),
	}); err != nil {
		result.InvalidatedPairCount = service.invalidateSupplyChainMatchScopePairs(ctx, tenantID, task.AuthorizationID, SupplyChainMatchRunFailureScopeDenied, now)
		return supplyChainMatchRuntimeFailure(result, SupplyChainMatchRunStatusPermissionDenied, SupplyChainMatchRunFailureScopeDenied), nil
	}
	itemIDs, err := service.store.ListSupplyChainMatchTaskItemIDs(ctx, tenantID, task.ID)
	if err != nil {
		return supplyChainMatchRuntimeFailure(result, SupplyChainMatchRunStatusTechnicalFailure, SupplyChainMatchRunFailureTaskItemsFailed), nil
	}
	state := &supplyChainMatchRuntimeRunState{
		tenantID: tenantID, taskID: task.ID, scopeID: scope.ID, scopeVersion: scope.Version,
		groupID: scope.GrantedToGroupID, groupVersion: scope.GroupVersion, accounts: accounts,
		accountList: accountList, now: now,
		pairs:         make(map[string]repository.SupplyChainMatchPairWrite),
		invalidations: make(map[string]repository.SupplyChainMatchPairInvalidation),
	}
	return service.executeSupplyChainMatchRun(ctx, result, state, itemIDs), nil
}

func (service *SupplyChainMatchRuntimeService) RunItemMatch(ctx context.Context, tenantID uint, itemID string, expectedRevision uint, authorization *repository.SupplyChainMatchItemAuthorization) (*SupplyChainMatchRunResult, error) {
	now := time.Now().UTC()
	if service != nil && service.nowFn != nil {
		now = service.nowFn().UTC()
	}
	result := &SupplyChainMatchRunResult{TenantID: tenantID, ItemID: strings.TrimSpace(itemID), Now: now}
	if service == nil || service.nowFn == nil || service.store == nil || service.recall == nil {
		return supplyChainMatchRuntimeFailure(result, SupplyChainMatchRunStatusTechnicalFailure, SupplyChainMatchRunFailureServiceUnavailable), nil
	}
	if !supplyChainMatchRunTenantContext(ctx, tenantID) {
		return supplyChainMatchRuntimeFailure(result, SupplyChainMatchRunStatusPermissionDenied, SupplyChainMatchRunFailureTenantDenied), nil
	}
	if service.scopeVerifier == nil || service.accessAuthorizer == nil {
		return supplyChainMatchRuntimeFailure(result, SupplyChainMatchRunStatusPermissionDenied, SupplyChainMatchRunFailureAuthorizationUnavailable), nil
	}
	trimmedItemID := strings.TrimSpace(itemID)
	if trimmedItemID == "" || expectedRevision == 0 || authorization == nil ||
		authorization.TenantID != tenantID || authorization.ItemID != trimmedItemID ||
		authorization.ItemRevision != expectedRevision || strings.TrimSpace(authorization.SourceAccountID) == "" {
		return supplyChainMatchRuntimeFailure(result, SupplyChainMatchRunStatusPermissionDenied, SupplyChainMatchRunFailureItemUnavailable), nil
	}
	scope := authorization.Scope
	result.AgentID = authorization.AgentID
	result.AgentVersion = authorization.AgentVersion
	result.ScopeID = scope.ID
	result.ScopeVersion = scope.Version
	result.GroupID = scope.GrantedToGroupID
	result.GroupVersion = scope.GroupVersion
	accounts, accountList, scopeReason := supplyChainMatchRuntimeValidateScopeAuthorization(
		&scope, tenantID, scope.ID, scope.Version, authorization.Group.GroupID, authorization.Group.Version,
		authorization.SourceAccountID, now,
	)
	if scopeReason != "" || strings.TrimSpace(scope.ID) == "" || scope.Version == 0 ||
		authorization.Binding.TenantID != tenantID || !authorization.Binding.Enabled ||
		authorization.Binding.AccountGroupID != authorization.Group.GroupID ||
		authorization.Binding.AccountGroupVersion != authorization.Group.Version ||
		authorization.Group.TenantID != tenantID || authorization.Group.Version == 0 {
		result.InvalidatedPairCount = service.invalidateSupplyChainMatchScopePairs(ctx, tenantID, scope.ID, SupplyChainMatchRunFailureScopeDenied, now)
		return supplyChainMatchRuntimeFailure(result, SupplyChainMatchRunStatusPermissionDenied, SupplyChainMatchRunFailureScopeDenied), nil
	}
	scopeAuthorizer := NewSupplyChainMatchScopeAuthorizer(service.scopeVerifier)
	if err := scopeAuthorizer.Authorize(ctx, SupplyChainMatchScopeRequest{
		TenantID: tenantID, ActorUserID: scope.GrantedByUserID,
		AuthorizationID: scope.ID, Version: scope.Version, ChannelAccountIDs: append([]string(nil), accountList...),
	}); err != nil {
		result.InvalidatedPairCount = service.invalidateSupplyChainMatchScopePairs(ctx, tenantID, scope.ID, SupplyChainMatchRunFailureScopeDenied, now)
		return supplyChainMatchRuntimeFailure(result, SupplyChainMatchRunStatusPermissionDenied, SupplyChainMatchRunFailureScopeDenied), nil
	}
	state := &supplyChainMatchRuntimeRunState{
		tenantID: tenantID, itemID: trimmedItemID, scopeID: scope.ID, scopeVersion: scope.Version,
		groupID: scope.GrantedToGroupID, groupVersion: scope.GroupVersion, accounts: accounts,
		accountList: accountList, now: now,
		pairs:         make(map[string]repository.SupplyChainMatchPairWrite),
		invalidations: make(map[string]repository.SupplyChainMatchPairInvalidation),
	}
	return service.executeSupplyChainMatchRun(ctx, result, state, []string{trimmedItemID}), nil
}

func (service *SupplyChainMatchRuntimeService) executeSupplyChainMatchRun(ctx context.Context, result *SupplyChainMatchRunResult, state *supplyChainMatchRuntimeRunState, itemIDs []string) *SupplyChainMatchRunResult {
	seenTriggerItems := make(map[string]struct{}, len(itemIDs))
	for _, triggerItemID := range itemIDs {
		triggerItemID = strings.TrimSpace(triggerItemID)
		if triggerItemID == "" {
			continue
		}
		if _, exists := seenTriggerItems[triggerItemID]; exists {
			continue
		}
		seenTriggerItems[triggerItemID] = struct{}{}
		outcome := service.runSupplyChainMatchTrigger(ctx, state, triggerItemID)
		result.Triggers = append(result.Triggers, outcome.result)
		result.SkippedCandidates = append(result.SkippedCandidates, outcome.skipped...)
		if outcome.fatalStatus != "" {
			result.Status = outcome.fatalStatus
			result.FailureCode = outcome.fatalFailureCode
			result.Pairs = nil
			return result
		}
		if outcome.result.Status == SupplyChainMatchRunStatusTechnicalFailure {
			continue
		}
		for pairID, pairWrite := range outcome.pairs {
			state.pairs[pairID] = pairWrite
		}
		for key, invalidation := range outcome.invalidations {
			state.invalidations[key] = invalidation
		}
	}
	if len(state.pairs) > 0 || len(state.invalidations) > 0 {
		write := repository.SupplyChainMatchRunWrite{
			TenantID: state.tenantID, TaskID: state.taskID, ItemID: state.itemID,
			ScopeID: state.scopeID, ScopeVersion: state.scopeVersion,
			GroupID: state.groupID, GroupVersion: state.groupVersion,
			Now: state.now,
		}
		pairIDs := make([]string, 0, len(state.pairs))
		for pairID := range state.pairs {
			pairIDs = append(pairIDs, pairID)
		}
		sort.Strings(pairIDs)
		for _, pairID := range pairIDs {
			write.Pairs = append(write.Pairs, state.pairs[pairID])
		}
		invalidationKeys := make([]string, 0, len(state.invalidations))
		for key := range state.invalidations {
			invalidationKeys = append(invalidationKeys, key)
		}
		sort.Strings(invalidationKeys)
		for _, key := range invalidationKeys {
			write.Invalidations = append(write.Invalidations, state.invalidations[key])
		}
		persisted, persistErr := service.store.PersistSupplyChainMatchRun(ctx, write)
		if persistErr != nil {
			if errors.Is(persistErr, repository.ErrSupplyChainMatchRunAuthorizationDenied) {
				result.InvalidatedPairCount += service.invalidateSupplyChainMatchScopePairs(ctx, state.tenantID, state.scopeID, SupplyChainMatchRunFailureScopeDenied, state.now)
				return supplyChainMatchRuntimeFailure(result, SupplyChainMatchRunStatusPermissionDenied, SupplyChainMatchRunFailureScopeDenied)
			}
			return supplyChainMatchRuntimeFailure(result, SupplyChainMatchRunStatusTechnicalFailure, SupplyChainMatchRunFailurePersistFailed)
		}
		if persisted != nil {
			result.InvalidatedPairCount += persisted.InvalidatedCount
			for _, persistedPair := range persisted.Pairs {
				pairResult := SupplyChainMatchPairResult{
					PairID: persistedPair.Pair.ID, BuyerItemID: persistedPair.Pair.BuyerItemID,
					BuyerRevision: persistedPair.Pair.BuyerRevision, SellerItemID: persistedPair.Pair.SellerItemID,
					SellerRevision: persistedPair.Pair.SellerRevision,
					FitClass:       persistedPair.Pair.FitClass, QualificationJSON: persistedPair.Pair.QualificationJSON,
					PriceReason: persistedPair.Pair.PriceReason, PairStatus: persistedPair.Pair.Status,
					Created: persistedPair.Created, Updated: persistedPair.Updated,
					ContributionCreated: persistedPair.ContributionCreated,
				}
				if pairResult.MatchScopeID == "" && persistedPair.Pair.MatchScopeID != nil {
					pairResult.MatchScopeID = *persistedPair.Pair.MatchScopeID
				}
				if pairResult.MatchScopeVersion == 0 && persistedPair.Pair.MatchScopeVersion != nil {
					pairResult.MatchScopeVersion = *persistedPair.Pair.MatchScopeVersion
				}
				fillSupplyChainMatchPairResultMeta(&pairResult, result.Triggers)
				result.Pairs = append(result.Pairs, pairResult)
			}
		}
	}
	result.Status = supplyChainMatchRuntimeAggregateStatus(result.Triggers)
	return result
}

func supplyChainMatchRuntimeFailure(result *SupplyChainMatchRunResult, status, failureCode string) *SupplyChainMatchRunResult {
	result.Status = status
	result.FailureCode = failureCode
	return result
}

func supplyChainMatchRunTenantContext(ctx context.Context, tenantID uint) bool {
	if ctx == nil || tenant.IsSystemScope(ctx) || tenantID == 0 {
		return false
	}
	contextTenantID, ok := tenant.FromContext(ctx)
	return ok && contextTenantID != 0 && contextTenantID == tenantID
}

func supplyChainMatchRuntimeValidateScope(
	scope *model.SupplyChainMatchScopeAuthorization,
	task *model.SupplyChainTask,
	tenantID uint,
	now time.Time,
) (map[string]struct{}, []string, string) {
	if task == nil {
		return nil, nil, SupplyChainMatchRunFailureScopeDenied
	}
	return supplyChainMatchRuntimeValidateScopeAuthorization(
		scope, tenantID, task.AuthorizationID, task.AuthorizationVersion,
		task.AccountGroupID, task.AccountGroupVersion, task.ChannelAccountID, now,
	)
}

func supplyChainMatchRuntimeValidateScopeAuthorization(
	scope *model.SupplyChainMatchScopeAuthorization,
	tenantID uint,
	scopeID string,
	scopeVersion uint,
	groupID string,
	groupVersion uint,
	accountID string,
	now time.Time,
) (map[string]struct{}, []string, string) {
	if scope == nil || scope.TenantID != tenantID || scope.ID != scopeID ||
		scope.Version != scopeVersion || scope.Version == 0 || scope.Status != model.SupplyChainStatusActive ||
		strings.TrimSpace(groupID) == "" ||
		scope.GroupVersion == 0 ||
		scope.GrantedByUserID == 0 ||
		(scope.EffectiveAt != nil && now.Before(*scope.EffectiveAt)) ||
		(scope.ExpiresAt != nil && !now.Before(*scope.ExpiresAt)) {
		return nil, nil, SupplyChainMatchRunFailureScopeDenied
	}
	if scope.AgentID > 0 {
		if scope.GrantedToGroupID != groupID || scope.GroupVersion != groupVersion ||
			scope.GrantedToGroupID != repository.SupplyChainAgentAutoGroupID(tenantID, scope.AgentID) {
			return nil, nil, SupplyChainMatchRunFailureScopeDenied
		}
	}
	var rawAccountIDs []string
	if err := json.Unmarshal([]byte(scope.AccountIDsJSON), &rawAccountIDs); err != nil || len(rawAccountIDs) == 0 {
		return nil, nil, SupplyChainMatchRunFailureScopeDenied
	}
	accountList, err := canonicalSupplyChainAccountIDs(rawAccountIDs)
	if err != nil || len(accountList) == 0 {
		return nil, nil, SupplyChainMatchRunFailureScopeDenied
	}
	trimmedAccountID := strings.TrimSpace(accountID)
	if trimmedAccountID == "" || !containsSupplyChainAccountID(accountList, trimmedAccountID) {
		return nil, nil, SupplyChainMatchRunFailureScopeDenied
	}
	accounts := make(map[string]struct{}, len(accountList))
	for _, invariantAccountID := range accountList {
		accounts[invariantAccountID] = struct{}{}
	}
	return accounts, accountList, ""
}

func (service *SupplyChainMatchRuntimeService) invalidateSupplyChainMatchScopePairs(ctx context.Context, tenantID uint, scopeID, reason string, now time.Time) int64 {
	if service == nil || service.store == nil || strings.TrimSpace(scopeID) == "" {
		return 0
	}
	invalidated, err := service.store.InvalidateSupplyChainMatchPairs(ctx, repository.SupplyChainMatchPairInvalidation{
		TenantID: tenantID, ScopeID: scopeID, Reason: reason, Now: now,
	})
	if err != nil {
		return 0
	}
	return invalidated
}

func newSupplyChainMatchRuntimeTriggerOutcome(itemID string) *supplyChainMatchRuntimeTriggerOutcome {
	return &supplyChainMatchRuntimeTriggerOutcome{
		result:        SupplyChainMatchTriggerResult{ItemID: itemID, Candidates: []SupplyChainMatchTriggerCandidate{}},
		pairs:         make(map[string]repository.SupplyChainMatchPairWrite),
		invalidations: make(map[string]repository.SupplyChainMatchPairInvalidation),
	}
}

func (outcome *supplyChainMatchRuntimeTriggerOutcome) addInvalidation(tenantID uint, now time.Time, pairID, itemID, reason string) {
	if pairID == "" && itemID == "" {
		return
	}
	key := pairID + "|" + itemID + "|" + reason
	if _, exists := outcome.invalidations[key]; exists {
		return
	}
	outcome.invalidations[key] = repository.SupplyChainMatchPairInvalidation{
		TenantID: tenantID, PairID: pairID, ItemID: itemID, Reason: reason, Now: now,
	}
}

func (outcome *supplyChainMatchRuntimeTriggerOutcome) addSkipped(triggerItemID string, candidate repository.SupplyChainMatchRunRecallCandidate, reason string) {
	outcome.skipped = append(outcome.skipped, SupplyChainMatchSkippedCandidate{
		TriggerItemID: triggerItemID, CandidateItemID: candidate.ItemID,
		CandidateRole: candidate.Role, ReasonCode: reason,
	})
}

func (service *SupplyChainMatchRuntimeService) runSupplyChainMatchTrigger(
	ctx context.Context,
	state *supplyChainMatchRuntimeRunState,
	triggerItemID string,
) *supplyChainMatchRuntimeTriggerOutcome {
	outcome := newSupplyChainMatchRuntimeTriggerOutcome(triggerItemID)
	triggerStored, err := service.store.LoadSupplyChainMatchStoredItem(ctx, state.tenantID, triggerItemID)
	if err != nil {
		if errors.Is(err, repository.ErrSupplyChainMatchRunNotFound) || errors.Is(err, repository.ErrSupplyChainMatchRunInvalid) {
			outcome.result.Status = SupplyChainMatchRunStatusNoMatch
			outcome.result.FailureCode = SupplyChainMatchRunFailureItemUnavailable
			outcome.addInvalidation(state.tenantID, state.now, "", triggerItemID, SupplyChainMatchRunFailureItemUnavailable)
			return outcome
		}
		outcome.result.Status = SupplyChainMatchRunStatusTechnicalFailure
		outcome.result.FailureCode = SupplyChainMatchRunFailureItemLoadFailed
		return outcome
	}
	if reason := supplyChainMatchRuntimeStoredItemStateReason(triggerStored, state.tenantID, state.now); reason != "" {
		outcome.result.Status = SupplyChainMatchRunStatusNoMatch
		outcome.result.FailureCode = reason
		outcome.addInvalidation(state.tenantID, state.now, "", triggerItemID, reason)
		return outcome
	}
	triggerVisibleRevision := repository.SupplyChainItemVisibleRevision(triggerStored.Item)
	if triggerStored.Revision.TenantID != state.tenantID || triggerStored.Revision.ItemID != triggerStored.Item.ID ||
		triggerStored.Revision.Revision != triggerVisibleRevision {
		outcome.result.Status = SupplyChainMatchRunStatusNoMatch
		outcome.result.FailureCode = SupplyChainMatchRunFailureItemUnavailable
		outcome.addInvalidation(state.tenantID, state.now, "", triggerItemID, SupplyChainMatchRunFailureItemUnavailable)
		return outcome
	}
	outcome.result.Revision = int64(triggerVisibleRevision)
	outcome.result.Role = triggerStored.Item.Role
	outcome.result.CustomerID = triggerStored.Item.CustomerID
	outcome.result.SourceAccountID = triggerStored.Item.SourceAccountID
	if _, authorized := state.accounts[triggerStored.Item.SourceAccountID]; !authorized {
		outcome.result.Status = SupplyChainMatchRunStatusPermissionDenied
		outcome.result.FailureCode = SupplyChainMatchRunFailureScopeAccountDenied
		outcome.addInvalidation(state.tenantID, state.now, "", triggerItemID, SupplyChainMatchRunFailureScopeAccountDenied)
		return outcome
	}
	itemAllowed, err := service.authorizeSupplyChainMatchItem(ctx, state, triggerStored)
	if err != nil {
		outcome.fatalStatus = SupplyChainMatchRunStatusPermissionDenied
		outcome.fatalFailureCode = SupplyChainMatchRunFailureAuthorizationUnavailable
		return outcome
	}
	if !itemAllowed {
		outcome.result.Status = SupplyChainMatchRunStatusPermissionDenied
		outcome.result.FailureCode = SupplyChainMatchRunFailureItemAuthorizationDenied
		outcome.addInvalidation(state.tenantID, state.now, "", triggerItemID, SupplyChainMatchRunFailureItemAuthorizationDenied)
		return outcome
	}
	sourcesAllowed, err := service.authorizeSupplyChainMatchSources(ctx, state, triggerStored)
	if err != nil {
		outcome.fatalStatus = SupplyChainMatchRunStatusPermissionDenied
		outcome.fatalFailureCode = SupplyChainMatchRunFailureAuthorizationUnavailable
		return outcome
	}
	if !sourcesAllowed {
		outcome.result.Status = SupplyChainMatchRunStatusPermissionDenied
		outcome.result.FailureCode = SupplyChainMatchRunFailureSourceAuthorizationDenied
		outcome.addInvalidation(state.tenantID, state.now, "", triggerItemID, SupplyChainMatchRunFailureSourceAuthorizationDenied)
		return outcome
	}
	triggerFacts, err := supplyChainMatchRuntimeFactsFromStored(triggerStored)
	if err != nil {
		outcome.result.Status = SupplyChainMatchRunStatusTechnicalFailure
		outcome.result.FailureCode = SupplyChainMatchRunFailureFactParseFailed
		return outcome
	}
	targetRole := model.SupplyChainRoleSeller
	if triggerStored.Item.Role == model.SupplyChainRoleSeller {
		targetRole = model.SupplyChainRoleBuyer
	}
	recalled := service.collectSupplyChainMatchRecall(ctx, state, outcome, triggerItemID, triggerStored.Item.Role, targetRole, triggerFacts)
	if outcome.result.Status == SupplyChainMatchRunStatusTechnicalFailure {
		return outcome
	}
	logSupplyChainMatchRecallDebug(ctx, state.tenantID, triggerItemID, triggerStored.Item.Role, targetRole, state.accountList, triggerFacts, len(recalled), outcome.result)
	if len(recalled) == 0 {
		if supplyChainMatchRuntimeTriggerFactsInsufficient(triggerStored.Item.Role, triggerFacts) {
			outcome.result.Status = SupplyChainMatchRunStatusInsufficientInformation
		} else {
			outcome.result.Status = SupplyChainMatchRunStatusNoMatch
		}
		return outcome
	}
	resolved := make([]supplyChainMatchRuntimeResolvedCandidate, 0, len(recalled))
	for _, candidate := range recalled {
		entry, skipReason, fatal := service.resolveSupplyChainMatchCandidate(ctx, state, outcome, triggerItemID, triggerStored, triggerFacts, candidate, targetRole)
		if fatal != nil {
			logger.Ctx(ctx).Warn().Uint("tenant_id", state.tenantID).Str("trigger_item_id", triggerItemID).Str("candidate_item_id", candidate.ItemID).Str("fatal_status", fatal.fatalStatus).Str("fatal_failure", fatal.fatalFailureCode).Msg("[SupplyChainMatch] candidate fatal")
			outcome.fatalStatus = fatal.fatalStatus
			outcome.fatalFailureCode = fatal.fatalFailureCode
			return outcome
		}
		if outcome.result.Status == SupplyChainMatchRunStatusTechnicalFailure {
			logger.Ctx(ctx).Warn().Uint("tenant_id", state.tenantID).Str("trigger_item_id", triggerItemID).Str("candidate_item_id", candidate.ItemID).Str("failure_code", outcome.result.FailureCode).Msg("[SupplyChainMatch] candidate technical failure")
			return outcome
		}
		if skipReason == SupplyChainMatchRunFailureStaleRevision {
			outcome.result.RepairRequired = true
		}
		if skipReason != "" {
			logger.Ctx(ctx).Warn().Uint("tenant_id", state.tenantID).Str("trigger_item_id", triggerItemID).Str("candidate_item_id", candidate.ItemID).Str("target_role", targetRole).Str("skip_reason", skipReason).Msg("[SupplyChainMatch] candidate skipped")
			outcome.result.FilteredCount++
			outcome.addSkipped(triggerItemID, candidate, skipReason)
			if skipReason != SupplyChainMatchRunFailureSelfPairForbidden &&
				skipReason != SupplyChainMatchRunFailureRoleMismatch &&
				skipReason != SupplyChainMatchRunFailureTenantMismatch {
				outcome.addInvalidation(state.tenantID, state.now, "", candidate.ItemID, skipReason)
			}
			continue
		}
		resolved = append(resolved, entry)
	}
	if len(resolved) == 0 {
		if supplyChainMatchRuntimeTriggerFactsInsufficient(triggerStored.Item.Role, triggerFacts) {
			outcome.result.Status = SupplyChainMatchRunStatusInsufficientInformation
		} else {
			outcome.result.Status = SupplyChainMatchRunStatusNoMatch
		}
		return outcome
	}
	if triggerStored.Item.Role == model.SupplyChainRoleBuyer {
		sellers := make([]SupplyChainMatchSellerFact, 0, len(resolved))
		bySellerItemID := make(map[string]supplyChainMatchRuntimeResolvedCandidate, len(resolved))
		for _, entry := range resolved {
			sellers = append(sellers, entry.sellerFact)
			bySellerItemID[entry.sellerItemID] = entry
		}
		ranking, rankErr := RankSupplyChainMatchCandidates(SupplyChainMatchRankingInput{
			Buyer: triggerFacts.Buyer, Sellers: sellers, Now: state.now,
		})
		if rankErr != nil {
			outcome.result.Status = SupplyChainMatchRunStatusTechnicalFailure
			outcome.result.FailureCode = SupplyChainMatchRunFailureFactParseFailed
			return outcome
		}
		for _, evaluation := range ranking.Results {
			entry, exists := bySellerItemID[evaluation.SellerItemID]
			if !exists {
				outcome.result.Status = SupplyChainMatchRunStatusTechnicalFailure
				outcome.result.FailureCode = SupplyChainMatchRunFailureFactParseFailed
				return outcome
			}
			if recordErr := service.recordSupplyChainMatchEvaluation(state, outcome, entry, evaluation); recordErr != nil {
				outcome.result.Status = SupplyChainMatchRunStatusTechnicalFailure
				outcome.result.FailureCode = SupplyChainMatchRunFailureFactParseFailed
				return outcome
			}
		}
	} else {
		ranked := make([]supplyChainMatchRuntimeRankedResolved, 0, len(resolved))
		for _, entry := range resolved {
			ranking, rankErr := RankSupplyChainMatchCandidates(SupplyChainMatchRankingInput{
				Buyer: entry.buyerFact, Sellers: []SupplyChainMatchSellerFact{triggerFacts.Seller}, Now: state.now,
			})
			if rankErr != nil || len(ranking.Results) != 1 {
				outcome.result.Status = SupplyChainMatchRunStatusTechnicalFailure
				outcome.result.FailureCode = SupplyChainMatchRunFailureFactParseFailed
				return outcome
			}
			evaluation := ranking.Results[0]
			budgetKey, budgetKeySet := supplyChainMatchRuntimeBuyerBudgetKey(evaluation)
			ranked = append(ranked, supplyChainMatchRuntimeRankedResolved{
				resolved: entry, evaluation: evaluation,
				buyerBudgetKey: budgetKey, buyerBudgetKeySet: budgetKeySet,
			})
		}
		sort.SliceStable(ranked, func(first, second int) bool {
			return supplyChainMatchRuntimeSellerTriggerLess(ranked[first], ranked[second])
		})
		for _, item := range ranked {
			if recordErr := service.recordSupplyChainMatchEvaluation(state, outcome, item.resolved, item.evaluation); recordErr != nil {
				outcome.result.Status = SupplyChainMatchRunStatusTechnicalFailure
				outcome.result.FailureCode = SupplyChainMatchRunFailureFactParseFailed
				return outcome
			}
		}
	}
	outcome.result.CandidateCount = len(outcome.result.Candidates)
	switch {
	case outcome.result.QualifiedCount > 0:
		outcome.result.Status = SupplyChainMatchRunStatusMatched
	case outcome.result.PendingCount > 0:
		outcome.result.Status = SupplyChainMatchRunStatusPendingConfirmation
	case supplyChainMatchRuntimeTriggerFactsInsufficient(triggerStored.Item.Role, triggerFacts):
		outcome.result.Status = SupplyChainMatchRunStatusInsufficientInformation
	default:
		outcome.result.Status = SupplyChainMatchRunStatusNoMatch
	}
	logger.Ctx(ctx).Info().Uint("tenant_id", state.tenantID).Str("trigger_item_id", triggerItemID).Int("qualified", outcome.result.QualifiedCount).Int("pending", outcome.result.PendingCount).Int("excluded", outcome.result.ExcludedCount).Int("candidates", outcome.result.CandidateCount).Int("pairs", len(outcome.pairs)).Int("invalidations", len(outcome.invalidations)).Str("status", outcome.result.Status).Msg("[SupplyChainMatch] evaluation summary")
	return outcome
}

func logSupplyChainMatchRecallDebug(ctx context.Context, tenantID uint, triggerItemID, triggerRole, targetRole string, accounts []string, facts *supplyChainMatchRuntimeRevisionFacts, recalled int, result SupplyChainMatchTriggerResult) {
	cat := ""
	loc := ""
	cur := ""
	unit := ""
	if facts != nil {
		if triggerRole == model.SupplyChainRoleBuyer {
			cat = facts.Buyer.Category
			loc = facts.Buyer.Location
			cur = facts.Buyer.Budget.Currency
			unit = facts.Buyer.Budget.Unit
		} else {
			cat = facts.Seller.Category
			loc = facts.Seller.Location
			cur = facts.Seller.Price.Currency
			unit = facts.Seller.Price.Unit
		}
	}
	logger.Ctx(ctx).Info().Uint("tenant_id", tenantID).Str("trigger_item_id", triggerItemID).Str("trigger_role", triggerRole).Str("target_role", targetRole).Strs("accounts", accounts).Str("category", cat).Str("location", loc).Str("currency", cur).Str("unit", unit).Int("recalled", recalled).Int("pages", result.Pages).Str("status_hint", result.Status).Str("failure_code", result.FailureCode).Bool("recall_complete", result.RecallComplete).Msg("[SupplyChainMatch] recall debug")
}

func (service *SupplyChainMatchRuntimeService) collectSupplyChainMatchRecall(
	ctx context.Context,
	state *supplyChainMatchRuntimeRunState,
	outcome *supplyChainMatchRuntimeTriggerOutcome,
	triggerItemID string,
	triggerRole string,
	targetRole string,
	triggerFacts *supplyChainMatchRuntimeRevisionFacts,
) []repository.SupplyChainMatchRunRecallCandidate {
	pageSize := service.RecallPageSize
	if pageSize <= 0 {
		pageSize = supplyChainMatchRuntimeRecallPageSize
	}
	cursor := ""
	seenCursors := map[string]bool{"": true}
	seenCandidates := make(map[string]struct{})
	recalled := make([]repository.SupplyChainMatchRunRecallCandidate, 0)
	for {
		recallRequest := repository.SupplyChainMatchRunRecallRequest{
			TenantID: state.tenantID, TriggerItemID: triggerItemID,
			TriggerRole: triggerRole, TargetRole: targetRole,
			AuthorizedAccountIDs: append([]string(nil), state.accountList...),
			Cursor:               cursor, Limit: pageSize,
		}
		supplyChainMatchRuntimeFillRecallFilters(&recallRequest, triggerRole, triggerFacts)
		page, err := service.recall.RecallSupplyChainMatchCandidates(ctx, recallRequest)
		if err != nil {
			outcome.result.Status = SupplyChainMatchRunStatusTechnicalFailure
			outcome.result.FailureCode = SupplyChainMatchRunFailureRecallFailed
			return nil
		}
		outcome.result.Pages++
		for _, candidate := range page.Candidates {
			key := strconv.FormatUint(uint64(candidate.TenantID), 10) + "|" + candidate.ItemID + "|" + candidate.Role + "|" + strconv.FormatInt(candidate.Revision, 10)
			if _, exists := seenCandidates[key]; exists {
				continue
			}
			seenCandidates[key] = struct{}{}
			recalled = append(recalled, candidate)
		}
		if !page.HasMore {
			if strings.TrimSpace(page.NextCursor) != "" {
				outcome.result.Status = SupplyChainMatchRunStatusTechnicalFailure
				outcome.result.FailureCode = SupplyChainMatchRunFailureRecallPaginationInvalid
				return nil
			}
			outcome.result.RecallComplete = true
			break
		}
		nextCursor := strings.TrimSpace(page.NextCursor)
		if nextCursor == "" || seenCursors[nextCursor] {
			outcome.result.Status = SupplyChainMatchRunStatusTechnicalFailure
			outcome.result.FailureCode = SupplyChainMatchRunFailureRecallPaginationInvalid
			return nil
		}
		seenCursors[nextCursor] = true
		cursor = nextCursor
	}
	return recalled
}

func supplyChainMatchRuntimeFillRecallFilters(request *repository.SupplyChainMatchRunRecallRequest, triggerRole string, facts *supplyChainMatchRuntimeRevisionFacts) {
	if facts == nil {
		return
	}
	buyer := facts.Buyer
	seller := facts.Seller
	if triggerRole == model.SupplyChainRoleBuyer {
		request.Category = strings.TrimSpace(buyer.Category)
		request.Location = strings.TrimSpace(buyer.Location)
		request.Currency = strings.TrimSpace(buyer.Budget.Currency)
		request.PriceUnit = strings.TrimSpace(buyer.Budget.Unit)
		request.KeywordTokens = supplyChainMatchRuntimeRecallTokens(
			buyer.Category, buyer.Location, buyer.DeliveryMode,
			buyer.Budget.Unit, buyer.Preferences, buyer.HardConstraints,
		)
		return
	}
	request.Category = strings.TrimSpace(seller.Category)
	request.Location = strings.TrimSpace(seller.Location)
	request.Currency = strings.TrimSpace(seller.Price.Currency)
	request.PriceUnit = strings.TrimSpace(seller.Price.Unit)
	request.KeywordTokens = supplyChainMatchRuntimeRecallTokens(
		seller.Category, seller.Location, seller.DeliveryMode,
		seller.Price.Unit, seller.Attributes, seller.HardConstraints,
	)
}

func supplyChainMatchRuntimeRecallTokens(values ...any) []string {
	tokens := make([]string, 0, 16)
	for _, value := range values {
		switch typed := value.(type) {
		case string:
			if token := strings.ToLower(strings.TrimSpace(typed)); token != "" {
				tokens = append(tokens, token)
			}
		case []string:
			for _, item := range typed {
				if token := strings.ToLower(strings.TrimSpace(item)); token != "" {
					tokens = append(tokens, token)
				}
			}
		}
	}
	return tokens
}

func (service *SupplyChainMatchRuntimeService) resolveSupplyChainMatchCandidate(
	ctx context.Context,
	state *supplyChainMatchRuntimeRunState,
	outcome *supplyChainMatchRuntimeTriggerOutcome,
	triggerItemID string,
	triggerStored *repository.SupplyChainMatchStoredItem,
	triggerFacts *supplyChainMatchRuntimeRevisionFacts,
	candidate repository.SupplyChainMatchRunRecallCandidate,
	targetRole string,
) (supplyChainMatchRuntimeResolvedCandidate, string, *supplyChainMatchRuntimeTriggerOutcome) {
	if candidate.TenantID != state.tenantID {
		return supplyChainMatchRuntimeResolvedCandidate{}, SupplyChainMatchRunFailureTenantMismatch, nil
	}
	if candidate.Role != targetRole || candidate.Role == triggerStored.Item.Role {
		return supplyChainMatchRuntimeResolvedCandidate{}, SupplyChainMatchRunFailureRoleMismatch, nil
	}
	if strings.TrimSpace(candidate.SourceAccountID) == "" {
		return supplyChainMatchRuntimeResolvedCandidate{}, SupplyChainMatchRunFailureScopeAccountDenied, nil
	}
	if _, authorized := state.accounts[candidate.SourceAccountID]; !authorized {
		return supplyChainMatchRuntimeResolvedCandidate{}, SupplyChainMatchRunFailureScopeAccountDenied, nil
	}
	if candidate.ItemID == triggerItemID {
		return supplyChainMatchRuntimeResolvedCandidate{}, SupplyChainMatchRunFailureSelfPairForbidden, nil
	}
	storedCandidate, err := service.store.LoadSupplyChainMatchStoredItem(ctx, state.tenantID, candidate.ItemID)
	if err != nil {
		if errors.Is(err, repository.ErrSupplyChainMatchRunNotFound) || errors.Is(err, repository.ErrSupplyChainMatchRunInvalid) {
			return supplyChainMatchRuntimeResolvedCandidate{}, SupplyChainMatchRunFailureItemUnavailable, nil
		}
		outcome.result.Status = SupplyChainMatchRunStatusTechnicalFailure
		outcome.result.FailureCode = SupplyChainMatchRunFailureItemLoadFailed
		return supplyChainMatchRuntimeResolvedCandidate{}, "", nil
	}
	if storedCandidate == nil || storedCandidate.Item.TenantID != state.tenantID || storedCandidate.Item.ID != candidate.ItemID {
		return supplyChainMatchRuntimeResolvedCandidate{}, SupplyChainMatchRunFailureItemUnavailable, nil
	}
	if storedCandidate.Item.Role != targetRole {
		return supplyChainMatchRuntimeResolvedCandidate{}, SupplyChainMatchRunFailureRoleMismatch, nil
	}
	candidateVisibleRevision := int64(repository.SupplyChainItemVisibleRevision(storedCandidate.Item))
	if candidate.Revision <= 0 || candidate.Revision != candidateVisibleRevision {
		return supplyChainMatchRuntimeResolvedCandidate{}, SupplyChainMatchRunFailureStaleRevision, nil
	}
	if storedCandidate.Revision.TenantID != state.tenantID || storedCandidate.Revision.ItemID != storedCandidate.Item.ID ||
		storedCandidate.Revision.Revision != repository.SupplyChainItemVisibleRevision(storedCandidate.Item) {
		return supplyChainMatchRuntimeResolvedCandidate{}, SupplyChainMatchRunFailureItemUnavailable, nil
	}
	if reason := supplyChainMatchRuntimeStoredItemStateReason(storedCandidate, state.tenantID, state.now); reason != "" {
		return supplyChainMatchRuntimeResolvedCandidate{}, reason, nil
	}
	if storedCandidate.Item.SourceAccountID != candidate.SourceAccountID {
		return supplyChainMatchRuntimeResolvedCandidate{}, SupplyChainMatchRunFailureScopeAccountDenied, nil
	}
	if _, authorized := state.accounts[storedCandidate.Item.SourceAccountID]; !authorized {
		return supplyChainMatchRuntimeResolvedCandidate{}, SupplyChainMatchRunFailureScopeAccountDenied, nil
	}
	itemAllowed, err := service.authorizeSupplyChainMatchItem(ctx, state, storedCandidate)
	if err != nil {
		return supplyChainMatchRuntimeResolvedCandidate{}, "", supplyChainMatchRuntimeTriggerOutcomeForFatal(triggerItemID)
	}
	if !itemAllowed {
		return supplyChainMatchRuntimeResolvedCandidate{}, SupplyChainMatchRunFailureItemAuthorizationDenied, nil
	}
	sourcesAllowed, err := service.authorizeSupplyChainMatchSources(ctx, state, storedCandidate)
	if err != nil {
		return supplyChainMatchRuntimeResolvedCandidate{}, "", supplyChainMatchRuntimeTriggerOutcomeForFatal(triggerItemID)
	}
	if !sourcesAllowed {
		return supplyChainMatchRuntimeResolvedCandidate{}, SupplyChainMatchRunFailureSourceAuthorizationDenied, nil
	}
	candidateFacts, err := supplyChainMatchRuntimeFactsFromStored(storedCandidate)
	if err != nil {
		outcome.result.Status = SupplyChainMatchRunStatusTechnicalFailure
		outcome.result.FailureCode = SupplyChainMatchRunFailureFactParseFailed
		return supplyChainMatchRuntimeResolvedCandidate{}, "", nil
	}
	triggerVisibleRevision := repository.SupplyChainItemVisibleRevision(triggerStored.Item)
	if triggerStored.Item.Role == model.SupplyChainRoleBuyer {
		return supplyChainMatchRuntimeResolvedCandidate{
			buyerItemID: triggerStored.Item.ID, buyerRevision: triggerVisibleRevision,
			buyerCustomerID: triggerStored.Item.CustomerID, buyerSourceAccountID: triggerStored.Item.SourceAccountID,
			buyerFact:    triggerFacts.Buyer,
			sellerItemID: storedCandidate.Item.ID, sellerRevision: repository.SupplyChainItemVisibleRevision(storedCandidate.Item),
			sellerCustomerID: storedCandidate.Item.CustomerID, sellerSourceAccountID: storedCandidate.Item.SourceAccountID,
			sellerFact: candidateFacts.Seller,
		}, "", nil
	}
	return supplyChainMatchRuntimeResolvedCandidate{
		buyerItemID: storedCandidate.Item.ID, buyerRevision: repository.SupplyChainItemVisibleRevision(storedCandidate.Item),
		buyerCustomerID: storedCandidate.Item.CustomerID, buyerSourceAccountID: storedCandidate.Item.SourceAccountID,
		buyerFact:    candidateFacts.Buyer,
		sellerItemID: triggerStored.Item.ID, sellerRevision: triggerVisibleRevision,
		sellerCustomerID: triggerStored.Item.CustomerID, sellerSourceAccountID: triggerStored.Item.SourceAccountID,
		sellerFact: triggerFacts.Seller,
	}, "", nil
}

func (service *SupplyChainMatchRuntimeService) authorizeSupplyChainMatchItem(ctx context.Context, state *supplyChainMatchRuntimeRunState, stored *repository.SupplyChainMatchStoredItem) (bool, error) {
	if service == nil || service.accessAuthorizer == nil || stored == nil {
		return false, ErrSupplyChainMatchRunAccessUnavailable
	}
	return service.accessAuthorizer.AuthorizeSupplyChainMatchItem(ctx, SupplyChainMatchItemAuthorizationRequest{
		TenantID: state.tenantID, ScopeID: state.scopeID, ScopeVersion: state.scopeVersion,
		GroupID: state.groupID, GroupVersion: state.groupVersion,
		ItemID: stored.Item.ID, Revision: int64(repository.SupplyChainItemVisibleRevision(stored.Item)),
		CustomerID: stored.Item.CustomerID, Role: stored.Item.Role, SourceAccountID: stored.Item.SourceAccountID,
	})
}

func supplyChainMatchRuntimeTriggerOutcomeForFatal(triggerItemID string) *supplyChainMatchRuntimeTriggerOutcome {
	fatal := newSupplyChainMatchRuntimeTriggerOutcome(triggerItemID)
	fatal.fatalStatus = SupplyChainMatchRunStatusPermissionDenied
	fatal.fatalFailureCode = SupplyChainMatchRunFailureAuthorizationUnavailable
	fatal.result.Status = SupplyChainMatchRunStatusPermissionDenied
	fatal.result.FailureCode = SupplyChainMatchRunFailureAuthorizationUnavailable
	return fatal
}

func (service *SupplyChainMatchRuntimeService) authorizeSupplyChainMatchSources(ctx context.Context, state *supplyChainMatchRuntimeRunState, stored *repository.SupplyChainMatchStoredItem) (bool, error) {
	if service == nil || service.accessAuthorizer == nil || stored == nil {
		return false, ErrSupplyChainMatchRunAccessUnavailable
	}
	if len(stored.Evidence) == 0 {
		return false, nil
	}
	for _, evidence := range stored.Evidence {
		if !supplyChainMatchRuntimeEvidenceEligible(evidence, state.tenantID, stored.Item.ID, repository.SupplyChainItemVisibleRevision(stored.Item)) {
			return false, nil
		}
		allowed, err := service.accessAuthorizer.AuthorizeSupplyChainMatchSource(ctx, SupplyChainMatchSourceAuthorizationRequest{
			TenantID: state.tenantID, ScopeID: state.scopeID, ScopeVersion: state.scopeVersion,
			GroupID: state.groupID, GroupVersion: state.groupVersion,
			ItemID: stored.Item.ID, Revision: int64(repository.SupplyChainItemVisibleRevision(stored.Item)),
			EvidenceID: evidence.ID, SourceType: evidence.SourceType,
			ChannelAccountID: evidence.ChannelAccountID, ConversationID: evidence.ConversationID,
			SystemMessageID: evidence.SystemMessageID, ExternalEventID: evidence.ExternalEventID,
			AuthorID: evidence.AuthorID,
		})
		if err != nil {
			return false, err
		}
		if !allowed {
			return false, nil
		}
	}
	return true, nil
}

func supplyChainMatchRuntimeEvidenceEligible(evidence model.SupplyChainItemEvidence, tenantID uint, itemID string, revision uint) bool {
	if evidence.TenantID != tenantID || evidence.ItemID != itemID || evidence.ItemRevision != revision {
		return false
	}
	if strings.TrimSpace(evidence.ID) == "" || strings.TrimSpace(evidence.SourceType) == "" ||
		strings.TrimSpace(evidence.SupportedField) == "" {
		return false
	}
	if strings.TrimSpace(evidence.AuthorID) == "" && strings.TrimSpace(evidence.QuoteReference) == "" &&
		strings.TrimSpace(evidence.ContentHash) == "" && strings.TrimSpace(evidence.ExternalEventID) == "" &&
		evidence.SystemMessageID == 0 {
		return false
	}
	return true
}

func (service *SupplyChainMatchRuntimeService) recordSupplyChainMatchEvaluation(
	state *supplyChainMatchRuntimeRunState,
	outcome *supplyChainMatchRuntimeTriggerOutcome,
	resolved supplyChainMatchRuntimeResolvedCandidate,
	evaluation SupplyChainMatchEvaluation,
) error {
	identity, err := NormalizeSupplyChainPairIdentity(
		SupplyChainPairItemIdentity{TenantID: state.tenantID, ItemID: resolved.buyerItemID, Role: model.SupplyChainRoleBuyer, Revision: int64(resolved.buyerRevision)},
		SupplyChainPairItemIdentity{TenantID: state.tenantID, ItemID: resolved.sellerItemID, Role: model.SupplyChainRoleSeller, Revision: int64(resolved.sellerRevision)},
	)
	if err != nil {
		return err
	}
	evaluationCopy := evaluation
	candidateResult := SupplyChainMatchTriggerCandidate{
		PairID:      identity.ID,
		BuyerItemID: resolved.buyerItemID, BuyerRevision: resolved.buyerRevision,
		BuyerCustomerID: resolved.buyerCustomerID, BuyerSourceAccountID: resolved.buyerSourceAccountID,
		SellerItemID: resolved.sellerItemID, SellerRevision: resolved.sellerRevision,
		SellerCustomerID: resolved.sellerCustomerID, SellerSourceAccountID: resolved.sellerSourceAccountID,
		Evaluation: &evaluationCopy,
	}
	switch evaluation.Classification {
	case SupplyChainMatchClassificationQualified:
		outcome.result.QualifiedCount++
		candidateResult.Status = SupplyChainMatchCandidateStatusMatched
		candidateResult.Publishable = true
	case SupplyChainMatchClassificationPendingVerification:
		outcome.result.PendingCount++
		candidateResult.Status = SupplyChainMatchCandidateStatusPendingConfirmation
		candidateResult.Publishable = true
	case SupplyChainMatchClassificationIncompatible:
		outcome.result.ExcludedCount++
		candidateResult.Status = SupplyChainMatchCandidateStatusExcluded
		candidateResult.Publishable = false
		candidateResult.ReasonCode = supplyChainMatchRuntimeFirstReasonCode(evaluation)
		outcome.addInvalidation(state.tenantID, state.now, identity.ID, "", candidateResult.ReasonCode)
		supplyChainMatchRuntimeAddPreviousRevisionInvalidations(outcome, state, resolved, identity.ID, candidateResult.ReasonCode)
	default:
		return ErrInvalidSupplyChainMatchEvaluation
	}
	outcome.result.Candidates = append(outcome.result.Candidates, candidateResult)
	if !candidateResult.Publishable {
		return nil
	}
	qualificationJSON, err := json.Marshal(evaluation)
	if err != nil {
		return err
	}
	outcome.pairs[identity.ID] = repository.SupplyChainMatchPairWrite{
		PairID:      identity.ID,
		BuyerItemID: resolved.buyerItemID, BuyerRevision: resolved.buyerRevision,
		SellerItemID: resolved.sellerItemID, SellerRevision: resolved.sellerRevision,
		BuyerCustomerID: resolved.buyerCustomerID, SellerCustomerID: resolved.sellerCustomerID,
		MatchScopeID: state.scopeID, MatchScopeVersion: state.scopeVersion,
		FitClass:          supplyChainMatchRuntimeFitClass(evaluation.RankingGroup),
		QualificationJSON: string(qualificationJSON),
		PriceReason:       evaluation.Price.Reason,
	}
	return nil
}

func supplyChainMatchRuntimeFitClass(group SupplyChainMatchRankingGroup) string {
	switch group {
	case SupplyChainMatchRankingGroupExact:
		return "exact"
	case SupplyChainMatchRankingGroupPartial:
		return "partial"
	default:
		return "pending"
	}
}

func supplyChainMatchRuntimeFirstReasonCode(evaluation SupplyChainMatchEvaluation) string {
	if len(evaluation.Reasons) == 0 {
		return "incompatible"
	}
	return evaluation.Reasons[0].Code
}

func supplyChainMatchRuntimeAddPreviousRevisionInvalidations(
	outcome *supplyChainMatchRuntimeTriggerOutcome,
	state *supplyChainMatchRuntimeRunState,
	resolved supplyChainMatchRuntimeResolvedCandidate,
	currentPairID, reason string,
) {
	if resolved.buyerRevision == 0 || resolved.sellerRevision == 0 {
		return
	}
	for buyerRevision := uint(1); buyerRevision <= resolved.buyerRevision; buyerRevision++ {
		for sellerRevision := uint(1); sellerRevision <= resolved.sellerRevision; sellerRevision++ {
			if buyerRevision == resolved.buyerRevision && sellerRevision == resolved.sellerRevision {
				continue
			}
			identity, err := NormalizeSupplyChainPairIdentity(
				SupplyChainPairItemIdentity{TenantID: state.tenantID, ItemID: resolved.buyerItemID, Role: model.SupplyChainRoleBuyer, Revision: int64(buyerRevision)},
				SupplyChainPairItemIdentity{TenantID: state.tenantID, ItemID: resolved.sellerItemID, Role: model.SupplyChainRoleSeller, Revision: int64(sellerRevision)},
			)
			if err != nil || identity.ID == "" || identity.ID == currentPairID {
				continue
			}
			outcome.addInvalidation(state.tenantID, state.now, identity.ID, "", reason)
		}
	}
}

func supplyChainMatchRuntimeBuyerBudgetKey(evaluation SupplyChainMatchEvaluation) (*big.Rat, bool) {
	if !evaluation.Price.Comparable || strings.TrimSpace(evaluation.Price.BudgetMax) == "" {
		return nil, false
	}
	parsed, err := parseSupplyChainMatchDecimal(evaluation.Price.BudgetMax)
	if err != nil || parsed == nil {
		return nil, false
	}
	return parsed, true
}

func supplyChainMatchRuntimeSellerTriggerLess(first, second supplyChainMatchRuntimeRankedResolved) bool {
	firstGroup := supplyChainMatchRankingGroupOrder(first.evaluation.RankingGroup)
	secondGroup := supplyChainMatchRankingGroupOrder(second.evaluation.RankingGroup)
	if firstGroup != secondGroup {
		return firstGroup < secondGroup
	}
	if first.evaluation.Price.Comparable != second.evaluation.Price.Comparable {
		return first.evaluation.Price.Comparable
	}
	if first.evaluation.Price.Comparable && first.buyerBudgetKeySet != second.buyerBudgetKeySet {
		return first.buyerBudgetKeySet
	}
	if first.evaluation.Price.Comparable && first.buyerBudgetKeySet && second.buyerBudgetKeySet &&
		first.buyerBudgetKey != nil && second.buyerBudgetKey != nil {
		if comparison := first.buyerBudgetKey.Cmp(second.buyerBudgetKey); comparison != 0 {
			return comparison > 0
		}
	}
	firstReasonKey := supplyChainMatchEvaluationReasonKey(first.evaluation)
	secondReasonKey := supplyChainMatchEvaluationReasonKey(second.evaluation)
	if firstReasonKey != secondReasonKey {
		return firstReasonKey < secondReasonKey
	}
	if first.evaluation.Price.Code != second.evaluation.Price.Code {
		return first.evaluation.Price.Code < second.evaluation.Price.Code
	}
	if first.evaluation.Price.Reason != second.evaluation.Price.Reason {
		return first.evaluation.Price.Reason < second.evaluation.Price.Reason
	}
	if first.resolved.buyerItemID != second.resolved.buyerItemID {
		return first.resolved.buyerItemID < second.resolved.buyerItemID
	}
	return first.resolved.buyerRevision < second.resolved.buyerRevision
}

func supplyChainMatchRuntimeStoredItemStateReason(stored *repository.SupplyChainMatchStoredItem, tenantID uint, now time.Time) string {
	if stored == nil {
		return SupplyChainMatchRunFailureItemUnavailable
	}
	item := stored.Item
	if item.TenantID != tenantID || strings.TrimSpace(item.ID) == "" || strings.TrimSpace(item.CustomerID) == "" ||
		strings.TrimSpace(item.SourceAccountID) == "" || item.CurrentRevision == 0 {
		return SupplyChainMatchRunFailureItemUnavailable
	}
	if item.Role != model.SupplyChainRoleBuyer && item.Role != model.SupplyChainRoleSeller {
		return SupplyChainMatchRunFailureRoleMismatch
	}
	principalType := strings.ToLower(strings.TrimSpace(item.PrincipalType))
	if principalType != SupplyChainSemanticPrincipalSelf && principalType != SupplyChainSemanticPrincipalAuthorizedProxy {
		return SupplyChainMatchRunFailureItemAuthorizationDenied
	}
	if item.Status != model.SupplyChainStatusActive {
		return SupplyChainMatchRunFailureItemNotActive
	}
	if item.ValidFrom != nil && item.ValidUntil != nil && !item.ValidUntil.After(*item.ValidFrom) {
		return SupplyChainMatchRunFailureItemValidityInvalid
	}
	if item.ValidFrom != nil && now.Before(*item.ValidFrom) {
		return SupplyChainMatchRunFailureItemNotYetValid
	}
	if item.ValidUntil != nil && !now.Before(*item.ValidUntil) {
		return SupplyChainMatchRunFailureItemExpired
	}
	return ""
}

func supplyChainMatchRuntimeTriggerFactsInsufficient(role string, facts *supplyChainMatchRuntimeRevisionFacts) bool {
	if facts == nil {
		return true
	}
	if role == model.SupplyChainRoleBuyer {
		return facts.Buyer.CategoryUnknown
	}
	return facts.Seller.CategoryUnknown
}

func supplyChainMatchRuntimeAggregateStatus(triggers []SupplyChainMatchTriggerResult) string {
	if len(triggers) == 0 {
		return SupplyChainMatchRunStatusNoMatch
	}
	best := SupplyChainMatchRunStatusNoMatch
	rank := map[string]int{
		SupplyChainMatchRunStatusNoMatch:                 1,
		SupplyChainMatchRunStatusInsufficientInformation: 2,
		SupplyChainMatchRunStatusPendingConfirmation:     3,
		SupplyChainMatchRunStatusMatched:                 4,
		SupplyChainMatchRunStatusPermissionDenied:        5,
		SupplyChainMatchRunStatusTechnicalFailure:        6,
	}
	for _, trigger := range triggers {
		if rank[trigger.Status] > rank[best] {
			best = trigger.Status
		}
	}
	return best
}

func fillSupplyChainMatchPairResultMeta(result *SupplyChainMatchPairResult, triggers []SupplyChainMatchTriggerResult) {
	for _, trigger := range triggers {
		for _, candidate := range trigger.Candidates {
			if candidate.PairID != result.PairID {
				continue
			}
			result.BuyerCustomerID = candidate.BuyerCustomerID
			result.BuyerSourceAccountID = candidate.BuyerSourceAccountID
			result.SellerCustomerID = candidate.SellerCustomerID
			result.SellerSourceAccountID = candidate.SellerSourceAccountID
			return
		}
	}
}

func supplyChainMatchRuntimeFactsFromStored(stored *repository.SupplyChainMatchStoredItem) (*supplyChainMatchRuntimeRevisionFacts, error) {
	if stored == nil {
		return nil, ErrInvalidSupplyChainMatchEvaluation
	}
	item := stored.Item
	revision := stored.Revision
	specifications, err := supplyChainMatchRuntimeJSONObject(revision.SpecificationsJSON)
	if err != nil {
		return nil, err
	}
	quantityDelivery, err := supplyChainMatchRuntimeJSONObject(revision.QuantityDeliveryJSON)
	if err != nil {
		return nil, err
	}
	locationRemote, err := supplyChainMatchRuntimeJSONObject(revision.LocationRemoteJSON)
	if err != nil {
		return nil, err
	}
	priceValues, err := supplyChainMatchRuntimeJSONObject(revision.PriceJSON)
	if err != nil {
		return nil, err
	}
	timeWindowValues, err := supplyChainMatchRuntimeJSONObject(revision.TimeWindowJSON)
	if err != nil {
		return nil, err
	}
	constraints, err := supplyChainMatchRuntimeJSONObject(revision.ConstraintsJSON)
	if err != nil {
		return nil, err
	}
	verifiedEvidenceFields := supplyChainMatchRuntimeVerifiedEvidenceFields(stored.Evidence)
	quantityDeliveryValues := quantityDelivery
	locationRemoteValues := locationRemote
	constraintsValues := constraints
	if !verifiedEvidenceFields[supplyChainEvidenceFieldQuantityDelivery] {
		quantityDeliveryValues = map[string]any{}
	}
	if !verifiedEvidenceFields[supplyChainEvidenceFieldLocationRemote] {
		locationRemoteValues = map[string]any{}
	}
	if !verifiedEvidenceFields[supplyChainEvidenceFieldConstraints] {
		constraintsValues = map[string]any{}
	}
	category := strings.TrimSpace(revision.ProductServiceType)
	categoryUnknown := category == "" || supplyChainMatchRuntimeBoolField(constraints, "category_unknown")
	location := supplyChainMatchRuntimeStringField(locationRemoteValues, "location", "city")
	deliveryMode := supplyChainMatchRuntimeStringField(locationRemoteValues, "delivery_mode", "mode")
	locationUnknown := supplyChainMatchRuntimeBoolField(locationRemote, "location_unknown") ||
		supplyChainMatchRuntimeBoolField(constraints, "location_unknown")
	minQuantity := supplyChainMatchRuntimeStringField(quantityDeliveryValues, "min_quantity", "min")
	maxQuantity := supplyChainMatchRuntimeStringField(quantityDeliveryValues, "max_quantity", "max")
	quantityUnit := supplyChainMatchRuntimeStringField(quantityDeliveryValues, "unit")
	if minQuantity == "" && maxQuantity == "" {
		if singleQuantity := supplyChainMatchRuntimeStringField(quantityDeliveryValues, "quantity"); singleQuantity != "" {
			minQuantity = singleQuantity
			maxQuantity = singleQuantity
		}
	}
	quantityUnknown := supplyChainMatchRuntimeBoolField(quantityDelivery, "quantity_unknown") ||
		supplyChainMatchRuntimeBoolField(constraints, "quantity_unknown")
	timeWindow, err := supplyChainMatchRuntimeTimeWindowFromValues(timeWindowValues)
	if err != nil {
		return nil, err
	}
	if supplyChainMatchRuntimeBoolField(constraints, "time_window_unknown") {
		timeWindow.Unknown = true
	}
	price, err := supplyChainMatchRuntimePriceFromValues(priceValues)
	if err != nil {
		return nil, err
	}
	preferences := supplyChainMatchRuntimeStringSliceField(constraintsValues, "preferences")
	attributes := supplyChainMatchRuntimeStringSliceField(constraintsValues, "attributes")
	hardConstraints := supplyChainMatchRuntimeStringSliceField(constraintsValues, "hard_constraints")
	specificationAttributes := supplyChainMatchRuntimeStringSliceField(specifications, "attributes")
	attributes = append(attributes, specificationAttributes...)
	specificationValues := supplyChainMatchRuntimeSpecificationValues(specifications)
	title := strings.TrimSpace(revision.Title)
	description := strings.TrimSpace(revision.Description)
	visibleRevision := int64(repository.SupplyChainItemVisibleRevision(item))
	facts := &supplyChainMatchRuntimeRevisionFacts{
		Buyer: SupplyChainMatchBuyerFact{
			TenantID: item.TenantID, ItemID: item.ID, CustomerID: item.CustomerID,
			Role: item.Role, Revision: visibleRevision, Status: item.Status,
			ValidFrom: item.ValidFrom, ValidUntil: item.ValidUntil,
			Title: title, Description: description,
			Category: category, CategoryUnknown: categoryUnknown,
			Location: location, LocationUnknown: locationUnknown, DeliveryMode: deliveryMode,
			MinQuantity: minQuantity, MaxQuantity: maxQuantity, QuantityUnit: quantityUnit, QuantityUnknown: quantityUnknown,
			TimeWindow: timeWindow, Budget: price, Specifications: append([]string(nil), specificationValues...),
			Preferences: preferences, HardConstraints: hardConstraints,
		},
		Seller: SupplyChainMatchSellerFact{
			TenantID: item.TenantID, ItemID: item.ID, CustomerID: item.CustomerID,
			Role: item.Role, Revision: visibleRevision, Status: item.Status,
			ValidFrom: item.ValidFrom, ValidUntil: item.ValidUntil,
			Title: title, Description: description,
			Category: category, CategoryUnknown: categoryUnknown,
			Location: location, LocationUnknown: locationUnknown, DeliveryMode: deliveryMode,
			MinQuantity: minQuantity, MaxQuantity: maxQuantity, QuantityUnit: quantityUnit, QuantityUnknown: quantityUnknown,
			TimeWindow: timeWindow, Price: price, Specifications: append([]string(nil), specificationValues...),
			Attributes: attributes, HardConstraints: hardConstraints,
		},
	}
	if item.Role == model.SupplyChainRoleBuyer {
		if err := validateSupplyChainMatchBuyer(facts.Buyer); err != nil {
			return nil, err
		}
	} else {
		if err := validateSupplyChainMatchSeller(facts.Seller); err != nil {
			return nil, err
		}
	}
	return facts, nil
}

func supplyChainMatchRuntimeVerifiedEvidenceFields(evidence []model.SupplyChainItemEvidence) map[string]bool {
	fields := make(map[string]bool, len(evidence))
	for _, row := range evidence {
		field := normalizeSupplyChainField(row.SupportedField)
		if field == "" {
			continue
		}
		fields[field] = true
	}
	return fields
}

func supplyChainMatchRuntimeJSONObject(raw string) (map[string]any, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "{}" {
		return map[string]any{}, nil
	}
	decoder := json.NewDecoder(strings.NewReader(trimmed))
	decoder.UseNumber()
	var values map[string]any
	if err := decoder.Decode(&values); err != nil {
		return nil, err
	}
	if values == nil {
		values = map[string]any{}
	}
	return values, nil
}

func supplyChainMatchRuntimeStringField(values map[string]any, keys ...string) string {
	for _, key := range keys {
		value, exists := values[key]
		if !exists || value == nil {
			continue
		}
		switch typed := value.(type) {
		case string:
			trimmed := strings.TrimSpace(typed)
			if trimmed != "" {
				return trimmed
			}
		case json.Number:
			return typed.String()
		case float64:
			return strconv.FormatFloat(typed, 'f', -1, 64)
		case bool:
			if typed {
				return "true"
			}
		}
	}
	return ""
}

func supplyChainMatchRuntimeBoolField(values map[string]any, keys ...string) bool {
	for _, key := range keys {
		value, exists := values[key]
		if !exists || value == nil {
			continue
		}
		switch typed := value.(type) {
		case bool:
			return typed
		case string:
			return strings.EqualFold(strings.TrimSpace(typed), "true")
		}
	}
	return false
}

func supplyChainMatchRuntimeStringSliceField(values map[string]any, key string) []string {
	value, exists := values[key]
	if !exists || value == nil {
		return nil
	}
	items := make([]string, 0)
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			if text, ok := item.(string); ok {
				if trimmed := strings.TrimSpace(text); trimmed != "" {
					items = append(items, trimmed)
				}
			}
		}
	case []string:
		for _, item := range typed {
			if trimmed := strings.TrimSpace(item); trimmed != "" {
				items = append(items, trimmed)
			}
		}
	}
	return items
}

func supplyChainMatchRuntimeSpecificationValues(values map[string]any) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		trimmedKey := strings.TrimSpace(key)
		if trimmedKey == "" || strings.EqualFold(trimmedKey, "attributes") {
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	items := make([]string, 0, len(keys))
	for _, key := range keys {
		items = append(items, supplyChainMatchRuntimeTextValues(values[key])...)
	}
	return items
}

func supplyChainMatchRuntimeTextValues(value any) []string {
	switch typed := value.(type) {
	case string:
		if trimmed := strings.TrimSpace(typed); trimmed != "" {
			return []string{trimmed}
		}
	case json.Number:
		if text := typed.String(); text != "" {
			return []string{text}
		}
	case float64:
		return []string{strconv.FormatFloat(typed, 'f', -1, 64)}
	case bool:
		if typed {
			return []string{"true"}
		}
		return []string{"false"}
	case []any:
		items := make([]string, 0, len(typed))
		for _, item := range typed {
			items = append(items, supplyChainMatchRuntimeTextValues(item)...)
		}
		return items
	case []string:
		items := make([]string, 0, len(typed))
		for _, item := range typed {
			if trimmed := strings.TrimSpace(item); trimmed != "" {
				items = append(items, trimmed)
			}
		}
		return items
	}
	return nil
}

func supplyChainMatchRuntimeTimeWindowFromValues(values map[string]any) (SupplyChainMatchTimeWindow, error) {
	var window SupplyChainMatchTimeWindow
	window.Raw = supplyChainMatchRuntimeStringField(values, "raw", "expression", "text", "raw_expression")
	startText := supplyChainMatchRuntimeStringField(values, "start")
	if startText != "" {
		parsed, err := time.Parse(time.RFC3339, startText)
		if err != nil {
			return SupplyChainMatchTimeWindow{}, err
		}
		window.Start = &parsed
	}
	endText := supplyChainMatchRuntimeStringField(values, "end")
	if endText != "" {
		parsed, err := time.Parse(time.RFC3339, endText)
		if err != nil {
			return SupplyChainMatchTimeWindow{}, err
		}
		window.End = &parsed
	}
	window.Unknown = supplyChainMatchRuntimeBoolField(values, "unknown") ||
		supplyChainMatchRuntimeBoolField(values, "time_window_unknown")
	if window.Raw != "" && window.Start == nil && window.End == nil {
		window.Unknown = true
	}
	return window, nil
}

func supplyChainMatchRuntimePriceFromValues(values map[string]any) (SupplyChainMatchPrice, error) {
	status := strings.TrimSpace(supplyChainMatchRuntimeStringField(values, "status"))
	minAmount := supplyChainMatchRuntimeStringField(values, "min_amount")
	maxAmount := supplyChainMatchRuntimeStringField(values, "max_amount")
	if status == "" {
		rawText := supplyChainMatchRuntimeStringField(values, "raw")
		switch rawText {
		case "":
			return SupplyChainMatchPrice{}, nil
		case "面议":
			status = string(SupplyChainMatchPriceNegotiable)
		case "免费":
			status = string(SupplyChainMatchPriceFree)
		case "未知":
			status = string(SupplyChainMatchPriceUnknown)
		default:
			parsed, err := parseSupplyChainMatchDecimal(rawText)
			if err == nil && parsed != nil {
				status = string(SupplyChainMatchPriceQuoted)
				minAmount = rawText
				maxAmount = rawText
			} else {
				status = string(SupplyChainMatchPriceUnknown)
			}
		}
	}
	price := SupplyChainMatchPrice{
		Status:    SupplyChainMatchPriceStatus(status),
		MinAmount: minAmount, MaxAmount: maxAmount,
		Currency:     supplyChainMatchRuntimeStringField(values, "currency"),
		Unit:         supplyChainMatchRuntimeStringField(values, "unit"),
		BillingBasis: supplyChainMatchRuntimeStringField(values, "billing_basis", "billing_period"),
	}
	switch strings.ToLower(strings.TrimSpace(supplyChainMatchRuntimeStringField(values, "tax_included"))) {
	case "included", "true":
		taxIncluded := true
		price.TaxIncluded = &taxIncluded
	case "excluded", "false":
		taxIncluded := false
		price.TaxIncluded = &taxIncluded
	}
	return price, nil
}
