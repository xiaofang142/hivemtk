package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

type supplyChainMatchRuntimeStoreStub struct {
	task          *model.SupplyChainTask
	scope         *model.SupplyChainMatchScopeAuthorization
	taskItemIDs   []string
	items         map[string]*repository.SupplyChainMatchStoredItem
	loadErrors    map[string]error
	writes        []repository.SupplyChainMatchRunWrite
	invalidations []repository.SupplyChainMatchPairInvalidation
	persistErr    error
}

func (stub *supplyChainMatchRuntimeStoreStub) LoadSupplyChainMatchTask(_ context.Context, tenantID uint, taskID string) (*model.SupplyChainTask, error) {
	if stub.task == nil || stub.task.TenantID != tenantID || stub.task.ID != taskID {
		return nil, repository.ErrSupplyChainMatchRunNotFound
	}
	copied := *stub.task
	return &copied, nil
}

func (stub *supplyChainMatchRuntimeStoreStub) LoadSupplyChainMatchScopeAuthorization(_ context.Context, tenantID uint, scopeID string, version uint) (*model.SupplyChainMatchScopeAuthorization, error) {
	if stub.scope == nil || stub.scope.TenantID != tenantID || stub.scope.ID != scopeID || stub.scope.Version != version {
		return nil, repository.ErrSupplyChainMatchRunNotFound
	}
	copied := *stub.scope
	return &copied, nil
}

func (stub *supplyChainMatchRuntimeStoreStub) ListSupplyChainMatchTaskItemIDs(_ context.Context, _ uint, _ string) ([]string, error) {
	return append([]string(nil), stub.taskItemIDs...), nil
}

func (stub *supplyChainMatchRuntimeStoreStub) LoadSupplyChainMatchStoredItem(_ context.Context, tenantID uint, itemID string) (*repository.SupplyChainMatchStoredItem, error) {
	if err := stub.loadErrors[itemID]; err != nil {
		return nil, err
	}
	stored, exists := stub.items[itemID]
	if !exists || stored == nil || stored.Item.TenantID != tenantID {
		return nil, repository.ErrSupplyChainMatchRunNotFound
	}
	return stored, nil
}

func (stub *supplyChainMatchRuntimeStoreStub) PersistSupplyChainMatchRun(_ context.Context, write repository.SupplyChainMatchRunWrite) (*repository.SupplyChainMatchRunPersistResult, error) {
	if stub.persistErr != nil {
		return nil, stub.persistErr
	}
	stub.writes = append(stub.writes, write)
	result := &repository.SupplyChainMatchRunPersistResult{}
	for index, pairWrite := range write.Pairs {
		pair := model.SupplyChainMatchPair{
			ID:                pairWrite.PairID,
			TenantID:          write.TenantID,
			BuyerItemID:       pairWrite.BuyerItemID,
			BuyerRevision:     pairWrite.BuyerRevision,
			SellerItemID:      pairWrite.SellerItemID,
			SellerRevision:    pairWrite.SellerRevision,
			FitClass:          pairWrite.FitClass,
			QualificationJSON: pairWrite.QualificationJSON,
			PriceReason:       pairWrite.PriceReason,
			Status:            "pending",
		}
		scopeID := pairWrite.MatchScopeID
		scopeVersion := pairWrite.MatchScopeVersion
		pair.MatchScopeID = &scopeID
		pair.MatchScopeVersion = &scopeVersion
		result.Pairs = append(result.Pairs, repository.SupplyChainMatchPersistedPair{
			Pair:                pair,
			Created:             index == 0,
			Updated:             index > 0,
			ContributionCreated: 2,
		})
	}
	for _, invalidation := range write.Invalidations {
		stub.invalidations = append(stub.invalidations, invalidation)
		if invalidation.PairID != "" {
			result.InvalidatedPairIDs = append(result.InvalidatedPairIDs, invalidation.PairID)
		}
	}
	result.InvalidatedCount = int64(len(write.Invalidations))
	return result, nil
}

func (stub *supplyChainMatchRuntimeStoreStub) InvalidateSupplyChainMatchPairs(_ context.Context, invalidation repository.SupplyChainMatchPairInvalidation) (int64, error) {
	stub.invalidations = append(stub.invalidations, invalidation)
	return 1, nil
}

type supplyChainMatchRuntimeScopeVerifierStub struct {
	err      error
	requests []SupplyChainMatchScopeRequest
}

func (stub *supplyChainMatchRuntimeScopeVerifierStub) VerifyMatchScope(_ context.Context, request SupplyChainMatchScopeRequest) error {
	stub.requests = append(stub.requests, request)
	return stub.err
}

type supplyChainMatchRuntimeAccessAuthorizerStub struct {
	deniedItems    map[string]bool
	deniedSources  map[string]bool
	itemErr        error
	sourceErr      error
	itemRequests   []SupplyChainMatchItemAuthorizationRequest
	sourceRequests []SupplyChainMatchSourceAuthorizationRequest
}

func (stub *supplyChainMatchRuntimeAccessAuthorizerStub) AuthorizeSupplyChainMatchItem(_ context.Context, request SupplyChainMatchItemAuthorizationRequest) (bool, error) {
	stub.itemRequests = append(stub.itemRequests, request)
	if stub.itemErr != nil {
		return false, stub.itemErr
	}
	return !stub.deniedItems[request.ItemID], nil
}

func (stub *supplyChainMatchRuntimeAccessAuthorizerStub) AuthorizeSupplyChainMatchSource(_ context.Context, request SupplyChainMatchSourceAuthorizationRequest) (bool, error) {
	stub.sourceRequests = append(stub.sourceRequests, request)
	if stub.sourceErr != nil {
		return false, stub.sourceErr
	}
	return !stub.deniedSources[request.EvidenceID], nil
}

type supplyChainMatchRuntimeRecallStub struct {
	pages    map[string]repository.SupplyChainMatchRunRecallPage
	err      error
	errAt    int
	requests []repository.SupplyChainMatchRunRecallRequest
}

func (stub *supplyChainMatchRuntimeRecallStub) RecallSupplyChainMatchCandidates(_ context.Context, request repository.SupplyChainMatchRunRecallRequest) (repository.SupplyChainMatchRunRecallPage, error) {
	stub.requests = append(stub.requests, request)
	if stub.err != nil && (stub.errAt == 0 || stub.errAt == len(stub.requests)) {
		return repository.SupplyChainMatchRunRecallPage{}, stub.err
	}
	key := request.TriggerItemID + "|" + request.Cursor
	if page, exists := stub.pages[key]; exists {
		return page, nil
	}
	return stub.pages[request.Cursor], nil
}

func supplyChainMatchRuntimeTestNow() time.Time {
	return time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
}

func supplyChainMatchRuntimeTestContext(t *testing.T, tenantID uint) context.Context {
	t.Helper()
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	return tenant.WithTenantID(context.Background(), tenantID)
}

func supplyChainMatchRuntimeTaskFixture() *model.SupplyChainTask {
	return &model.SupplyChainTask{
		ID: "task-match-1", TenantID: 17, EventID: "event-match-1", SystemMessageID: 501,
		ChannelAccountID: "10", AgentID: 1, ConfigurationVersion: 1,
		AuthorizationID: "scope-match-1", AuthorizationVersion: 2,
		AccountGroupID: "group-match-1", AccountGroupVersion: 3, Status: model.SupplyChainStatusRunning,
	}
}

func supplyChainMatchRuntimeScopeFixture(now time.Time) *model.SupplyChainMatchScopeAuthorization {
	effective := now.Add(-time.Hour)
	expires := now.Add(time.Hour)
	return &model.SupplyChainMatchScopeAuthorization{
		ID: "scope-match-1", TenantID: 17, GrantedByUserID: 7,
		GrantedToGroupID: "group-match-1", GroupVersion: 3,
		AccountIDsJSON: `["10","11","12"]`, Version: 2,
		Status: model.SupplyChainStatusActive, EffectiveAt: &effective, ExpiresAt: &expires,
	}
}

func supplyChainMatchRuntimeBuyerItem(itemID, customerID, sourceAccountID string, revision uint) *repository.SupplyChainMatchStoredItem {
	now := supplyChainMatchRuntimeTestNow()
	item := model.SupplyChainItem{
		ID: itemID, TenantID: 17, CustomerID: customerID, Role: model.SupplyChainRoleBuyer,
		SourceAccountID: sourceAccountID, PrincipalType: "self", Status: model.SupplyChainStatusActive,
		CurrentRevision: revision,
	}
	revisionRow := model.SupplyChainItemRevision{
		TenantID: 17, ItemID: itemID, Revision: revision,
		Title: "buyer-" + itemID, ProductServiceType: "抖音信息流投放", Description: "synthetic buyer demand",
		SpecificationsJSON:   `{}`,
		QuantityDeliveryJSON: `{"min_quantity":"1","max_quantity":"1"}`,
		LocationRemoteJSON:   `{"location":"上海","delivery_mode":"onsite_required"}`,
		PriceJSON:            `{"status":"quoted","min_amount":"6000","max_amount":"8000","currency":"CNY","unit":"项目","billing_basis":"服务费"}`,
		TimeWindowJSON:       `{"start":"2026-12-20T00:00:00Z","end":"2026-12-28T00:00:00Z"}`,
		ConstraintsJSON:      `{}`,
	}
	evidence := model.SupplyChainItemEvidence{
		ID: "ev-" + itemID, TenantID: 17, ItemID: itemID, ItemRevision: revision,
		SourceType: "system_message", ChannelAccountID: sourceAccountID, ConversationID: "conv-" + itemID,
		SystemMessageID: 701, ExternalEventID: "hub:701", AuthorID: customerID,
		SupportedField: "title", QuoteReference: "synthetic buyer", ContentHash: "hash-" + itemID, OccurredAt: now,
	}
	quantityEvidence := evidence
	quantityEvidence.ID = "ev-" + itemID + "-quantity_delivery"
	quantityEvidence.SupportedField = "quantity_delivery"
	quantityEvidence.QuoteReference = "1"
	locationEvidence := evidence
	locationEvidence.ID = "ev-" + itemID + "-location_remote"
	locationEvidence.SupportedField = "location_remote"
	locationEvidence.QuoteReference = "上海"
	constraintsEvidence := evidence
	constraintsEvidence.ID = "ev-" + itemID + "-constraints"
	constraintsEvidence.SupportedField = "constraints"
	constraintsEvidence.QuoteReference = "约束"
	return &repository.SupplyChainMatchStoredItem{Item: item, Revision: revisionRow, Evidence: []model.SupplyChainItemEvidence{evidence, quantityEvidence, locationEvidence, constraintsEvidence}}
}

func supplyChainMatchRuntimeSellerItem(itemID, customerID, sourceAccountID string, revision uint) *repository.SupplyChainMatchStoredItem {
	now := supplyChainMatchRuntimeTestNow()
	item := model.SupplyChainItem{
		ID: itemID, TenantID: 17, CustomerID: customerID, Role: model.SupplyChainRoleSeller,
		SourceAccountID: sourceAccountID, PrincipalType: "self", Status: model.SupplyChainStatusActive,
		CurrentRevision: revision,
	}
	revisionRow := model.SupplyChainItemRevision{
		TenantID: 17, ItemID: itemID, Revision: revision,
		Title: "seller-" + itemID, ProductServiceType: "抖音信息流投放", Description: "synthetic seller resource",
		SpecificationsJSON:   `{}`,
		QuantityDeliveryJSON: `{"min_quantity":"1","max_quantity":"1"}`,
		LocationRemoteJSON:   `{"location":"上海","delivery_mode":"onsite_only"}`,
		PriceJSON:            `{"status":"quoted","min_amount":"7000","max_amount":"7000","currency":"CNY","unit":"项目","billing_basis":"服务费"}`,
		TimeWindowJSON:       `{"start":"2026-12-20T00:00:00Z","end":"2026-12-27T00:00:00Z"}`,
		ConstraintsJSON:      `{}`,
	}
	evidence := model.SupplyChainItemEvidence{
		ID: "ev-" + itemID, TenantID: 17, ItemID: itemID, ItemRevision: revision,
		SourceType: "system_message", ChannelAccountID: sourceAccountID, ConversationID: "conv-" + itemID,
		SystemMessageID: 702, ExternalEventID: "hub:702", AuthorID: customerID,
		SupportedField: "title", QuoteReference: "synthetic seller", ContentHash: "hash-" + itemID, OccurredAt: now,
	}
	quantityEvidence := evidence
	quantityEvidence.ID = "ev-" + itemID + "-quantity_delivery"
	quantityEvidence.SupportedField = "quantity_delivery"
	quantityEvidence.QuoteReference = "1"
	locationEvidence := evidence
	locationEvidence.ID = "ev-" + itemID + "-location_remote"
	locationEvidence.SupportedField = "location_remote"
	locationEvidence.QuoteReference = "上海"
	constraintsEvidence := evidence
	constraintsEvidence.ID = "ev-" + itemID + "-constraints"
	constraintsEvidence.SupportedField = "constraints"
	constraintsEvidence.QuoteReference = "约束"
	return &repository.SupplyChainMatchStoredItem{Item: item, Revision: revisionRow, Evidence: []model.SupplyChainItemEvidence{evidence, quantityEvidence, locationEvidence, constraintsEvidence}}
}

func supplyChainMatchRuntimeRecallCandidate(stored *repository.SupplyChainMatchStoredItem) repository.SupplyChainMatchRunRecallCandidate {
	return repository.SupplyChainMatchRunRecallCandidate{
		TenantID: stored.Item.TenantID, ItemID: stored.Item.ID, Role: stored.Item.Role,
		CustomerID: stored.Item.CustomerID, SourceAccountID: stored.Item.SourceAccountID,
		Revision: int64(repository.SupplyChainItemVisibleRevision(stored.Item)),
	}
}

func supplyChainMatchRuntimeStoreWithItems(now time.Time, task *model.SupplyChainTask, itemIDs []string, items ...*repository.SupplyChainMatchStoredItem) *supplyChainMatchRuntimeStoreStub {
	store := &supplyChainMatchRuntimeStoreStub{
		task: task, scope: supplyChainMatchRuntimeScopeFixture(now),
		taskItemIDs: itemIDs, items: make(map[string]*repository.SupplyChainMatchStoredItem, len(items)),
	}
	for _, stored := range items {
		store.items[stored.Item.ID] = stored
	}
	return store
}

func TestSupplyChainMatchRuntimeDeniesWithoutAuthorizer(t *testing.T) {
	ctx := supplyChainMatchRuntimeTestContext(t, 17)
	now := supplyChainMatchRuntimeTestNow()
	buyer := supplyChainMatchRuntimeBuyerItem("buyer-1", "customer-a", "10", 1)
	store := supplyChainMatchRuntimeStoreWithItems(now, supplyChainMatchRuntimeTaskFixture(), []string{"buyer-1"}, buyer)
	recall := &supplyChainMatchRuntimeRecallStub{}
	for _, testCase := range []struct {
		name       string
		verifier   SupplyChainMatchScopeVerifier
		authorizer SupplyChainMatchAccessAuthorizer
	}{
		{name: "missing access authorizer", verifier: &supplyChainMatchRuntimeScopeVerifierStub{}},
		{name: "missing scope verifier", authorizer: &supplyChainMatchRuntimeAccessAuthorizerStub{}},
		{name: "missing both"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			runtimeService := NewSupplyChainMatchRuntimeService(store, recall, testCase.verifier, testCase.authorizer, func() time.Time { return now })
			result, err := runtimeService.RunTaskMatch(ctx, 17, "task-match-1")
			if err != nil {
				t.Fatalf("structured denial must not return transport error: %v", err)
			}
			if result == nil || result.Status != SupplyChainMatchRunStatusPermissionDenied || result.FailureCode != SupplyChainMatchRunFailureAuthorizationUnavailable {
				t.Fatalf("missing authorizer must fail closed with permission denial, got %+v", result)
			}
			if len(recall.requests) != 0 || len(store.writes) != 0 {
				t.Fatalf("denied run must not recall or persist: recall=%d writes=%d", len(recall.requests), len(store.writes))
			}
		})
	}
}

func TestSupplyChainMatchRuntimeFiltersCandidatesBeforeRanking(t *testing.T) {
	ctx := supplyChainMatchRuntimeTestContext(t, 17)
	now := supplyChainMatchRuntimeTestNow()
	buyer := supplyChainMatchRuntimeBuyerItem("buyer-1", "customer-a", "10", 1)
	sellerAllowed := supplyChainMatchRuntimeSellerItem("seller-allowed", "customer-b", "11", 1)
	sellerOutsideScope := supplyChainMatchRuntimeSellerItem("seller-outside-scope", "customer-c", "99", 1)
	sellerOutsideScope.Revision.PriceJSON = `{"status":"quoted","min_amount":"100","max_amount":"100","currency":"CNY","unit":"项目","billing_basis":"服务费"}`
	sellerObjectDenied := supplyChainMatchRuntimeSellerItem("seller-object-denied", "customer-d", "11", 1)
	sellerSourceDenied := supplyChainMatchRuntimeSellerItem("seller-source-denied", "customer-e", "12", 1)
	store := supplyChainMatchRuntimeStoreWithItems(now, supplyChainMatchRuntimeTaskFixture(), []string{"buyer-1"},
		buyer, sellerAllowed, sellerOutsideScope, sellerObjectDenied, sellerSourceDenied)
	recall := &supplyChainMatchRuntimeRecallStub{pages: map[string]repository.SupplyChainMatchRunRecallPage{
		"buyer-1|": {Candidates: []repository.SupplyChainMatchRunRecallCandidate{
			supplyChainMatchRuntimeRecallCandidate(sellerOutsideScope),
			supplyChainMatchRuntimeRecallCandidate(sellerObjectDenied),
			supplyChainMatchRuntimeRecallCandidate(sellerSourceDenied),
			supplyChainMatchRuntimeRecallCandidate(sellerAllowed),
		}},
	}}
	authorizer := &supplyChainMatchRuntimeAccessAuthorizerStub{
		deniedItems:   map[string]bool{"seller-object-denied": true},
		deniedSources: map[string]bool{"ev-seller-source-denied": true},
	}
	verifier := &supplyChainMatchRuntimeScopeVerifierStub{}
	runtimeService := NewSupplyChainMatchRuntimeService(store, recall, verifier, authorizer, func() time.Time { return now })
	result, err := runtimeService.RunTaskMatch(ctx, 17, "task-match-1")
	if err != nil {
		t.Fatalf("run match task: %v", err)
	}
	if result.Status != SupplyChainMatchRunStatusMatched || len(result.Triggers) != 1 {
		t.Fatalf("expected one matched trigger, got %+v", result)
	}
	trigger := result.Triggers[0]
	if len(trigger.Candidates) != 1 || trigger.Candidates[0].SellerItemID != "seller-allowed" || trigger.QualifiedCount != 1 || trigger.FilteredCount != 3 {
		t.Fatalf("unauthorized candidates must be filtered before ranking, got trigger=%+v skipped=%+v", trigger, result.SkippedCandidates)
	}
	if len(result.SkippedCandidates) != 3 {
		t.Fatalf("expected three filtered candidates, got %+v", result.SkippedCandidates)
	}
	reasons := map[string]string{}
	for _, skipped := range result.SkippedCandidates {
		reasons[skipped.CandidateItemID] = skipped.ReasonCode
	}
	if reasons["seller-outside-scope"] != SupplyChainMatchRunFailureScopeAccountDenied ||
		reasons["seller-object-denied"] != SupplyChainMatchRunFailureItemAuthorizationDenied ||
		reasons["seller-source-denied"] != SupplyChainMatchRunFailureSourceAuthorizationDenied {
		t.Fatalf("unexpected pre-ranking filter reasons: %+v", reasons)
	}
	for _, request := range recall.requests {
		if len(request.AuthorizedAccountIDs) != 3 || request.AuthorizedAccountIDs[0] != "10" || request.AuthorizedAccountIDs[1] != "11" || request.AuthorizedAccountIDs[2] != "12" {
			t.Fatalf("recall must receive only current authorized accounts, got %+v", request)
		}
	}
	for _, request := range authorizer.itemRequests {
		if request.ItemID == "seller-outside-scope" {
			t.Fatalf("scope-denied candidate must be filtered before object authorizer, got %+v", authorizer.itemRequests)
		}
	}
	if len(store.writes) != 1 || len(store.writes[0].Pairs) != 1 || store.writes[0].Pairs[0].SellerItemID != "seller-allowed" {
		t.Fatalf("only authorized candidate may be persisted, got %+v", store.writes)
	}
	if store.writes[0].Pairs[0].PairID == "" || store.writes[0].Pairs[0].MatchScopeID != "scope-match-1" || store.writes[0].Pairs[0].MatchScopeVersion != 2 {
		t.Fatalf("persisted pair must carry canonical ID and current scope version, got %+v", store.writes[0].Pairs[0])
	}
}

func TestSupplyChainMatchRuntimeResultCarriesAgentIdentity(t *testing.T) {
	ctx := supplyChainMatchRuntimeTestContext(t, 17)
	now := supplyChainMatchRuntimeTestNow()
	task := supplyChainMatchRuntimeTaskFixture()
	task.AgentID = 42
	task.AgentVersion = 7
	buyer := supplyChainMatchRuntimeBuyerItem("buyer-1", "customer-a", "10", 1)
	seller := supplyChainMatchRuntimeSellerItem("seller-1", "customer-b", "11", 1)
	store := supplyChainMatchRuntimeStoreWithItems(now, task, []string{"buyer-1"}, buyer, seller)
	recall := &supplyChainMatchRuntimeRecallStub{pages: map[string]repository.SupplyChainMatchRunRecallPage{
		"buyer-1|": {Candidates: []repository.SupplyChainMatchRunRecallCandidate{supplyChainMatchRuntimeRecallCandidate(seller)}},
	}}
	runtimeService := NewSupplyChainMatchRuntimeService(store, recall, &supplyChainMatchRuntimeScopeVerifierStub{}, &supplyChainMatchRuntimeAccessAuthorizerStub{}, func() time.Time { return now })
	taskResult, err := runtimeService.RunTaskMatch(ctx, 17, "task-match-1")
	if err != nil {
		t.Fatalf("run task match: %v", err)
	}
	if taskResult == nil || taskResult.AgentID != 42 || taskResult.AgentVersion != 7 {
		t.Fatalf("task match result must carry task agent identity, got %+v", taskResult)
	}
	scope := supplyChainMatchRuntimeScopeFixture(now)
	authorization := &repository.SupplyChainMatchItemAuthorization{
		TenantID: 17, ItemID: "buyer-1", ItemRevision: 1, AgentID: 42, AgentVersion: 7, SourceAccountID: "10",
		Binding: model.SupplyChainAccountBinding{
			TenantID: 17, ChannelAccountID: "10", AgentID: 42, Enabled: true,
			AccountGroupID: "group-match-1", AccountGroupVersion: 3,
		},
		Group: model.SupplyChainAccountNotificationGroup{TenantID: 17, GroupID: "group-match-1", Version: 3},
		Scope: *scope,
	}
	itemStore := supplyChainMatchRuntimeStoreWithItems(now, task, []string{"buyer-1"}, buyer, seller)
	itemRuntimeService := NewSupplyChainMatchRuntimeService(itemStore, recall, &supplyChainMatchRuntimeScopeVerifierStub{}, &supplyChainMatchRuntimeAccessAuthorizerStub{}, func() time.Time { return now })
	itemResult, err := itemRuntimeService.RunItemMatch(ctx, 17, "buyer-1", 1, authorization)
	if err != nil {
		t.Fatalf("run item match: %v", err)
	}
	if itemResult == nil || itemResult.AgentID != 42 || itemResult.AgentVersion != 7 {
		t.Fatalf("item match result must carry authorization agent identity, got %+v", itemResult)
	}
}

func TestSupplyChainMatchRuntimeExcludesHardConstraintMismatchAndKeepsPending(t *testing.T) {
	ctx := supplyChainMatchRuntimeTestContext(t, 17)
	now := supplyChainMatchRuntimeTestNow()

	t.Run("category mismatch is pending confirmation despite cheap price", func(t *testing.T) {
		buyer := supplyChainMatchRuntimeBuyerItem("buyer-1", "customer-a", "10", 1)
		seller := supplyChainMatchRuntimeSellerItem("seller-mismatch", "customer-b", "11", 1)
		seller.Revision.ProductServiceType = "小红书投放"
		seller.Revision.PriceJSON = `{"status":"quoted","min_amount":"100","max_amount":"100","currency":"CNY","unit":"项目","billing_basis":"服务费"}`
		store := supplyChainMatchRuntimeStoreWithItems(now, supplyChainMatchRuntimeTaskFixture(), []string{"buyer-1"}, buyer, seller)
		recall := &supplyChainMatchRuntimeRecallStub{pages: map[string]repository.SupplyChainMatchRunRecallPage{
			"buyer-1|": {Candidates: []repository.SupplyChainMatchRunRecallCandidate{supplyChainMatchRuntimeRecallCandidate(seller)}},
		}}
		runtimeService := NewSupplyChainMatchRuntimeService(store, recall, &supplyChainMatchRuntimeScopeVerifierStub{}, &supplyChainMatchRuntimeAccessAuthorizerStub{}, func() time.Time { return now })
		result, err := runtimeService.RunTaskMatch(ctx, 17, "task-match-1")
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != SupplyChainMatchRunStatusPendingConfirmation || len(result.Triggers) != 1 {
			t.Fatalf("category mismatch must rely on pending confirmation, got %+v", result)
		}
		trigger := result.Triggers[0]
		if trigger.QualifiedCount != 0 || trigger.PendingCount != 1 || trigger.ExcludedCount != 0 || len(trigger.Candidates) != 1 {
			t.Fatalf("category mismatch candidate must be pending, got %+v", trigger)
		}
		candidate := trigger.Candidates[0]
		if candidate.Status != SupplyChainMatchCandidateStatusPendingConfirmation || !candidate.Publishable || candidate.Evaluation == nil ||
			candidate.Evaluation.Classification != SupplyChainMatchClassificationPendingVerification {
			t.Fatalf("pending category mismatch evidence must be preserved, got %+v", candidate)
		}
		foundCategoryReason := false
		for _, reason := range candidate.Evaluation.Reasons {
			if reason.Code == SupplyChainMatchReasonCategoryMismatch {
				foundCategoryReason = true
			}
		}
		if !foundCategoryReason {
			t.Fatalf("category mismatch reason must be preserved, got %+v", candidate.Evaluation.Reasons)
		}
		if len(result.Pairs) != 1 || result.Pairs[0].FitClass != "pending" {
			t.Fatalf("pending candidate must persist as pending fit, got %+v", result.Pairs)
		}
		if len(store.writes) != 1 || len(store.writes[0].Pairs) != 1 || store.writes[0].Pairs[0].FitClass != "pending" {
			t.Fatalf("pending candidate must be written as pending pair, got %+v", store.writes)
		}
	})

	t.Run("unknown hard constraint stays pending confirmation", func(t *testing.T) {
		buyer := supplyChainMatchRuntimeBuyerItem("buyer-1", "customer-a", "10", 1)
		seller := supplyChainMatchRuntimeSellerItem("seller-pending", "customer-b", "11", 1)
		seller.Revision.QuantityDeliveryJSON = `{"quantity_unknown":true}`
		store := supplyChainMatchRuntimeStoreWithItems(now, supplyChainMatchRuntimeTaskFixture(), []string{"buyer-1"}, buyer, seller)
		recall := &supplyChainMatchRuntimeRecallStub{pages: map[string]repository.SupplyChainMatchRunRecallPage{
			"buyer-1|": {Candidates: []repository.SupplyChainMatchRunRecallCandidate{supplyChainMatchRuntimeRecallCandidate(seller)}},
		}}
		runtimeService := NewSupplyChainMatchRuntimeService(store, recall, &supplyChainMatchRuntimeScopeVerifierStub{}, &supplyChainMatchRuntimeAccessAuthorizerStub{}, func() time.Time { return now })
		result, err := runtimeService.RunTaskMatch(ctx, 17, "task-match-1")
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != SupplyChainMatchRunStatusPendingConfirmation || len(result.Triggers) != 1 {
			t.Fatalf("unknown constraint must produce pending_confirmation, got %+v", result)
		}
		trigger := result.Triggers[0]
		if trigger.PendingCount != 1 || trigger.QualifiedCount != 0 || len(trigger.Candidates) != 1 {
			t.Fatalf("pending candidate counts wrong: %+v", trigger)
		}
		candidate := trigger.Candidates[0]
		if candidate.Status != SupplyChainMatchCandidateStatusPendingConfirmation || !candidate.Publishable || candidate.Evaluation == nil ||
			candidate.Evaluation.Classification != SupplyChainMatchClassificationPendingVerification {
			t.Fatalf("pending candidate must remain independently publishable, got %+v", candidate)
		}
		if len(store.writes) != 1 || len(store.writes[0].Pairs) != 1 || store.writes[0].Pairs[0].FitClass != "pending" {
			t.Fatalf("pending candidate must persist in pending fit class, got %+v", store.writes)
		}
	})
}

func TestSupplyChainMatchRuntimeBidirectionalTriggerDeduplicatesPair(t *testing.T) {
	ctx := supplyChainMatchRuntimeTestContext(t, 17)
	now := supplyChainMatchRuntimeTestNow()
	buyer := supplyChainMatchRuntimeBuyerItem("buyer-1", "customer-a", "10", 1)
	seller := supplyChainMatchRuntimeSellerItem("seller-1", "customer-b", "11", 1)
	store := supplyChainMatchRuntimeStoreWithItems(now, supplyChainMatchRuntimeTaskFixture(), []string{"buyer-1", "seller-1"}, buyer, seller)
	recall := &supplyChainMatchRuntimeRecallStub{pages: map[string]repository.SupplyChainMatchRunRecallPage{
		"buyer-1|":  {Candidates: []repository.SupplyChainMatchRunRecallCandidate{supplyChainMatchRuntimeRecallCandidate(seller)}},
		"seller-1|": {Candidates: []repository.SupplyChainMatchRunRecallCandidate{supplyChainMatchRuntimeRecallCandidate(buyer)}},
	}}
	runtimeService := NewSupplyChainMatchRuntimeService(store, recall, &supplyChainMatchRuntimeScopeVerifierStub{}, &supplyChainMatchRuntimeAccessAuthorizerStub{}, func() time.Time { return now })
	result, err := runtimeService.RunTaskMatch(ctx, 17, "task-match-1")
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != SupplyChainMatchRunStatusMatched || len(result.Triggers) != 2 || len(result.Pairs) != 1 {
		t.Fatalf("bidirectional triggers must produce one canonical pair, got %+v", result)
	}
	buyerTrigger := result.Triggers[0]
	sellerTrigger := result.Triggers[1]
	if len(buyerTrigger.Candidates) != 1 || len(sellerTrigger.Candidates) != 1 {
		t.Fatalf("each trigger needs its own result group, got %+v", result.Triggers)
	}
	if buyerTrigger.Candidates[0].PairID == "" || buyerTrigger.Candidates[0].PairID != sellerTrigger.Candidates[0].PairID {
		t.Fatalf("both directions must share stable pair ID, got buyer=%q seller=%q", buyerTrigger.Candidates[0].PairID, sellerTrigger.Candidates[0].PairID)
	}
	if len(store.writes) != 1 || len(store.writes[0].Pairs) != 1 || store.writes[0].Pairs[0].PairID != buyerTrigger.Candidates[0].PairID {
		t.Fatalf("pair write must be deduplicated across triggers, got %+v", store.writes)
	}
}

func TestSupplyChainMatchRuntimeSupportsMultipleItemsForOneCustomer(t *testing.T) {
	ctx := supplyChainMatchRuntimeTestContext(t, 17)
	now := supplyChainMatchRuntimeTestNow()
	buyerOne := supplyChainMatchRuntimeBuyerItem("buyer-1", "customer-a", "10", 1)
	buyerTwo := supplyChainMatchRuntimeBuyerItem("buyer-2", "customer-a", "10", 1)
	seller := supplyChainMatchRuntimeSellerItem("seller-1", "customer-b", "11", 1)
	store := supplyChainMatchRuntimeStoreWithItems(now, supplyChainMatchRuntimeTaskFixture(), []string{"buyer-1", "buyer-2"}, buyerOne, buyerTwo, seller)
	recall := &supplyChainMatchRuntimeRecallStub{pages: map[string]repository.SupplyChainMatchRunRecallPage{
		"buyer-1|": {Candidates: []repository.SupplyChainMatchRunRecallCandidate{supplyChainMatchRuntimeRecallCandidate(seller)}},
		"buyer-2|": {Candidates: []repository.SupplyChainMatchRunRecallCandidate{supplyChainMatchRuntimeRecallCandidate(seller)}},
	}}
	runtimeService := NewSupplyChainMatchRuntimeService(store, recall, &supplyChainMatchRuntimeScopeVerifierStub{}, &supplyChainMatchRuntimeAccessAuthorizerStub{}, func() time.Time { return now })
	result, err := runtimeService.RunTaskMatch(ctx, 17, "task-match-1")
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != SupplyChainMatchRunStatusMatched || len(result.Triggers) != 2 || len(result.Pairs) != 2 {
		t.Fatalf("same customer with multiple items must produce independent pairs, got %+v", result)
	}
	if result.Triggers[0].Status != SupplyChainMatchRunStatusMatched || result.Triggers[1].Status != SupplyChainMatchRunStatusMatched {
		t.Fatalf("each item needs an independent result group: %+v", result.Triggers)
	}
	firstPairID := result.Triggers[0].Candidates[0].PairID
	secondPairID := result.Triggers[1].Candidates[0].PairID
	if firstPairID == "" || secondPairID == "" || firstPairID == secondPairID {
		t.Fatalf("distinct trigger items must keep distinct pair IDs even for one customer: %q %q", firstPairID, secondPairID)
	}
	if len(store.writes) != 1 || len(store.writes[0].Pairs) != 2 {
		t.Fatalf("multiple same-customer pairs must persist in one run, got %+v", store.writes)
	}
}

func TestSupplyChainMatchRuntimeCoversAllRecallPages(t *testing.T) {
	ctx := supplyChainMatchRuntimeTestContext(t, 17)
	now := supplyChainMatchRuntimeTestNow()
	buyer := supplyChainMatchRuntimeBuyerItem("buyer-1", "customer-a", "10", 1)
	sellers := []*repository.SupplyChainMatchStoredItem{
		supplyChainMatchRuntimeSellerItem("seller-1", "customer-b", "11", 1),
		supplyChainMatchRuntimeSellerItem("seller-2", "customer-c", "11", 1),
		supplyChainMatchRuntimeSellerItem("seller-3", "customer-d", "12", 1),
		supplyChainMatchRuntimeSellerItem("seller-4", "customer-e", "11", 1),
		supplyChainMatchRuntimeSellerItem("seller-5", "customer-f", "12", 1),
	}
	store := supplyChainMatchRuntimeStoreWithItems(now, supplyChainMatchRuntimeTaskFixture(), []string{"buyer-1"}, append([]*repository.SupplyChainMatchStoredItem{buyer}, sellers...)...)
	recall := &supplyChainMatchRuntimeRecallStub{pages: map[string]repository.SupplyChainMatchRunRecallPage{
		"buyer-1|": {
			Candidates: []repository.SupplyChainMatchRunRecallCandidate{supplyChainMatchRuntimeRecallCandidate(sellers[0]), supplyChainMatchRuntimeRecallCandidate(sellers[1])},
			NextCursor: "cursor-page-2", HasMore: true,
		},
		"buyer-1|cursor-page-2": {
			Candidates: []repository.SupplyChainMatchRunRecallCandidate{
				supplyChainMatchRuntimeRecallCandidate(sellers[1]),
				supplyChainMatchRuntimeRecallCandidate(sellers[2]),
				supplyChainMatchRuntimeRecallCandidate(sellers[3]),
			},
			NextCursor: "cursor-page-3", HasMore: true,
		},
		"buyer-1|cursor-page-3": {
			Candidates: []repository.SupplyChainMatchRunRecallCandidate{supplyChainMatchRuntimeRecallCandidate(sellers[4])},
		},
	}}
	runtimeService := NewSupplyChainMatchRuntimeService(store, recall, &supplyChainMatchRuntimeScopeVerifierStub{}, &supplyChainMatchRuntimeAccessAuthorizerStub{}, func() time.Time { return now })
	result, err := runtimeService.RunTaskMatch(ctx, 17, "task-match-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(recall.requests) != 3 {
		t.Fatalf("expected three recall pages, got %d", len(recall.requests))
	}
	if recall.requests[0].Cursor != "" || recall.requests[1].Cursor != "cursor-page-2" || recall.requests[2].Cursor != "cursor-page-3" {
		t.Fatalf("unexpected recall cursors: %+v", recall.requests)
	}
	for _, request := range recall.requests {
		if request.Limit <= 0 || request.TargetRole != model.SupplyChainRoleSeller {
			t.Fatalf("recall request missing target role or page bound: %+v", request)
		}
	}
	trigger := result.Triggers[0]
	if trigger.Pages != 3 || !trigger.RecallComplete || trigger.QualifiedCount != 5 || len(trigger.Candidates) != 5 || trigger.CandidateCount != 5 {
		t.Fatalf("pagination coverage incomplete or duplicated: %+v", trigger)
	}
	seenPairIDs := map[string]bool{}
	for _, candidate := range trigger.Candidates {
		if candidate.PairID == "" || seenPairIDs[candidate.PairID] {
			t.Fatalf("pair ID must be stable and unique across pages, got %+v", trigger.Candidates)
		}
		seenPairIDs[candidate.PairID] = true
	}
	if len(store.writes) != 1 || len(store.writes[0].Pairs) != 5 {
		t.Fatalf("all unique pages must persist exactly once, got %+v", store.writes)
	}
}

func TestSupplyChainMatchRuntimeRevocationAndInvalidation(t *testing.T) {
	ctx := supplyChainMatchRuntimeTestContext(t, 17)
	now := supplyChainMatchRuntimeTestNow()

	t.Run("revoked scope invalidates old pairs and denies", func(t *testing.T) {
		buyer := supplyChainMatchRuntimeBuyerItem("buyer-1", "customer-a", "10", 1)
		store := supplyChainMatchRuntimeStoreWithItems(now, supplyChainMatchRuntimeTaskFixture(), []string{"buyer-1"}, buyer)
		store.scope.Status = model.SupplyChainStatusRevoked
		recall := &supplyChainMatchRuntimeRecallStub{}
		runtimeService := NewSupplyChainMatchRuntimeService(store, recall, &supplyChainMatchRuntimeScopeVerifierStub{}, &supplyChainMatchRuntimeAccessAuthorizerStub{}, func() time.Time { return now })
		result, err := runtimeService.RunTaskMatch(ctx, 17, "task-match-1")
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != SupplyChainMatchRunStatusPermissionDenied || result.FailureCode != SupplyChainMatchRunFailureScopeDenied {
			t.Fatalf("revoked scope must deny, got %+v", result)
		}
		if len(recall.requests) != 0 || len(store.writes) != 0 {
			t.Fatalf("revoked scope must not recall or persist: recall=%d writes=%d", len(recall.requests), len(store.writes))
		}
		if len(store.invalidations) != 1 || store.invalidations[0].ScopeID != "scope-match-1" || store.invalidations[0].TenantID != 17 {
			t.Fatalf("revoked scope must invalidate its old pairs, got %+v", store.invalidations)
		}
	})

	t.Run("scope verifier denial invalidates old pairs", func(t *testing.T) {
		buyer := supplyChainMatchRuntimeBuyerItem("buyer-1", "customer-a", "10", 1)
		store := supplyChainMatchRuntimeStoreWithItems(now, supplyChainMatchRuntimeTaskFixture(), []string{"buyer-1"}, buyer)
		recall := &supplyChainMatchRuntimeRecallStub{}
		runtimeService := NewSupplyChainMatchRuntimeService(store, recall, &supplyChainMatchRuntimeScopeVerifierStub{err: ErrSupplyChainMatchScopeDenied}, &supplyChainMatchRuntimeAccessAuthorizerStub{}, func() time.Time { return now })
		result, err := runtimeService.RunTaskMatch(ctx, 17, "task-match-1")
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != SupplyChainMatchRunStatusPermissionDenied || len(store.invalidations) != 1 || store.invalidations[0].ScopeID != "scope-match-1" {
			t.Fatalf("verifier denial must deny and invalidate scope pairs, result=%+v invalidations=%+v", result, store.invalidations)
		}
	})

	t.Run("expired candidate is skipped and old pair invalidated", func(t *testing.T) {
		buyer := supplyChainMatchRuntimeBuyerItem("buyer-1", "customer-a", "10", 1)
		seller := supplyChainMatchRuntimeSellerItem("seller-expired", "customer-b", "11", 1)
		expired := now.Add(-time.Minute)
		seller.Item.ValidUntil = &expired
		store := supplyChainMatchRuntimeStoreWithItems(now, supplyChainMatchRuntimeTaskFixture(), []string{"buyer-1"}, buyer, seller)
		recall := &supplyChainMatchRuntimeRecallStub{pages: map[string]repository.SupplyChainMatchRunRecallPage{
			"buyer-1|": {Candidates: []repository.SupplyChainMatchRunRecallCandidate{supplyChainMatchRuntimeRecallCandidate(seller)}},
		}}
		runtimeService := NewSupplyChainMatchRuntimeService(store, recall, &supplyChainMatchRuntimeScopeVerifierStub{}, &supplyChainMatchRuntimeAccessAuthorizerStub{}, func() time.Time { return now })
		result, err := runtimeService.RunTaskMatch(ctx, 17, "task-match-1")
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != SupplyChainMatchRunStatusNoMatch || result.Triggers[0].FilteredCount != 1 || len(result.Pairs) != 0 {
			t.Fatalf("expired candidate must be skipped, got %+v", result)
		}
		foundInvalidation := false
		for _, invalidation := range store.invalidations {
			if invalidation.ItemID == "seller-expired" && invalidation.Reason == SupplyChainMatchRunFailureItemExpired {
				foundInvalidation = true
			}
		}
		if !foundInvalidation {
			t.Fatalf("expired candidate must invalidate old item pairs, got %+v", store.invalidations)
		}
		for _, write := range store.writes {
			if len(write.Pairs) != 0 {
				t.Fatalf("expired candidate must not persist, got %+v", write.Pairs)
			}
		}
	})

	t.Run("stale recalled revision is skipped for repair", func(t *testing.T) {
		buyer := supplyChainMatchRuntimeBuyerItem("buyer-1", "customer-a", "10", 1)
		seller := supplyChainMatchRuntimeSellerItem("seller-stale", "customer-b", "11", 2)
		staleCandidate := supplyChainMatchRuntimeRecallCandidate(seller)
		staleCandidate.Revision = 1
		store := supplyChainMatchRuntimeStoreWithItems(now, supplyChainMatchRuntimeTaskFixture(), []string{"buyer-1"}, buyer, seller)
		recall := &supplyChainMatchRuntimeRecallStub{pages: map[string]repository.SupplyChainMatchRunRecallPage{
			"buyer-1|": {Candidates: []repository.SupplyChainMatchRunRecallCandidate{staleCandidate}},
		}}
		runtimeService := NewSupplyChainMatchRuntimeService(store, recall, &supplyChainMatchRuntimeScopeVerifierStub{}, &supplyChainMatchRuntimeAccessAuthorizerStub{}, func() time.Time { return now })
		result, err := runtimeService.RunTaskMatch(ctx, 17, "task-match-1")
		if err != nil {
			t.Fatal(err)
		}
		if !result.Triggers[0].RepairRequired || result.Triggers[0].FilteredCount != 1 {
			t.Fatalf("stale index revision must request repair, got %+v", result.Triggers[0])
		}
		skipped := result.SkippedCandidates
		if len(skipped) != 1 || skipped[0].ReasonCode != SupplyChainMatchRunFailureStaleRevision {
			t.Fatalf("stale revision reason must be visible, got %+v", skipped)
		}
		foundInvalidation := false
		for _, invalidation := range store.invalidations {
			if invalidation.ItemID == "seller-stale" && invalidation.Reason == SupplyChainMatchRunFailureStaleRevision {
				foundInvalidation = true
			}
		}
		if !foundInvalidation {
			t.Fatalf("stale revision must invalidate old pairs, got %+v", store.invalidations)
		}
	})
}

func TestSupplyChainMatchRuntimeReportsTechnicalFailureAndInsufficientInformation(t *testing.T) {
	ctx := supplyChainMatchRuntimeTestContext(t, 17)
	now := supplyChainMatchRuntimeTestNow()

	t.Run("recall failure is technical failure not no match", func(t *testing.T) {
		buyer := supplyChainMatchRuntimeBuyerItem("buyer-1", "customer-a", "10", 1)
		store := supplyChainMatchRuntimeStoreWithItems(now, supplyChainMatchRuntimeTaskFixture(), []string{"buyer-1"}, buyer)
		recall := &supplyChainMatchRuntimeRecallStub{err: errors.New("synthetic recall unavailable")}
		runtimeService := NewSupplyChainMatchRuntimeService(store, recall, &supplyChainMatchRuntimeScopeVerifierStub{}, &supplyChainMatchRuntimeAccessAuthorizerStub{}, func() time.Time { return now })
		result, err := runtimeService.RunTaskMatch(ctx, 17, "task-match-1")
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != SupplyChainMatchRunStatusTechnicalFailure || len(result.Triggers) != 1 ||
			result.Triggers[0].Status != SupplyChainMatchRunStatusTechnicalFailure ||
			result.Triggers[0].FailureCode != SupplyChainMatchRunFailureRecallFailed {
			t.Fatalf("recall failure must remain technical failure, got %+v", result)
		}
		if len(result.Pairs) != 0 || len(store.writes) != 0 {
			t.Fatalf("recall failure must not publish pairs, got %+v", result.Pairs)
		}
	})

	t.Run("authorizer error fails closed without writes", func(t *testing.T) {
		buyer := supplyChainMatchRuntimeBuyerItem("buyer-1", "customer-a", "10", 1)
		seller := supplyChainMatchRuntimeSellerItem("seller-1", "customer-b", "11", 1)
		store := supplyChainMatchRuntimeStoreWithItems(now, supplyChainMatchRuntimeTaskFixture(), []string{"buyer-1"}, buyer, seller)
		recall := &supplyChainMatchRuntimeRecallStub{pages: map[string]repository.SupplyChainMatchRunRecallPage{
			"buyer-1|": {Candidates: []repository.SupplyChainMatchRunRecallCandidate{supplyChainMatchRuntimeRecallCandidate(seller)}},
		}}
		authorizer := &supplyChainMatchRuntimeAccessAuthorizerStub{itemErr: errors.New("synthetic authorization backend down")}
		runtimeService := NewSupplyChainMatchRuntimeService(store, recall, &supplyChainMatchRuntimeScopeVerifierStub{}, authorizer, func() time.Time { return now })
		result, err := runtimeService.RunTaskMatch(ctx, 17, "task-match-1")
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != SupplyChainMatchRunStatusPermissionDenied || result.FailureCode != SupplyChainMatchRunFailureAuthorizationUnavailable {
			t.Fatalf("authorizer failure must fail closed, got %+v", result)
		}
		if len(store.writes) != 0 {
			t.Fatalf("authorizer failure must not write pairs, got %+v", store.writes)
		}
	})

	t.Run("missing candidate facts return insufficient information", func(t *testing.T) {
		buyer := supplyChainMatchRuntimeBuyerItem("buyer-1", "customer-a", "10", 1)
		buyer.Revision.ProductServiceType = ""
		store := supplyChainMatchRuntimeStoreWithItems(now, supplyChainMatchRuntimeTaskFixture(), []string{"buyer-1"}, buyer)
		recall := &supplyChainMatchRuntimeRecallStub{}
		runtimeService := NewSupplyChainMatchRuntimeService(store, recall, &supplyChainMatchRuntimeScopeVerifierStub{}, &supplyChainMatchRuntimeAccessAuthorizerStub{}, func() time.Time { return now })
		result, err := runtimeService.RunTaskMatch(ctx, 17, "task-match-1")
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != SupplyChainMatchRunStatusInsufficientInformation || result.Triggers[0].Status != SupplyChainMatchRunStatusInsufficientInformation {
			t.Fatalf("missing trigger category with no candidates must be insufficient_information, got %+v", result)
		}
	})
}

func TestSupplyChainMatchRuntimeSellerTriggerRanksBuyersByBudgetFit(t *testing.T) {
	ctx := supplyChainMatchRuntimeTestContext(t, 17)
	now := supplyChainMatchRuntimeTestNow()
	seller := supplyChainMatchRuntimeSellerItem("seller-1", "customer-seller", "11", 1)

	buyerHighBudget := supplyChainMatchRuntimeBuyerItem("buyer-z", "customer-high", "10", 1)
	buyerHighBudget.Revision.PriceJSON = `{"status":"quoted","min_amount":"7000","max_amount":"9000","currency":"CNY","unit":"项目","billing_basis":"服务费"}`

	buyerLowBudget := supplyChainMatchRuntimeBuyerItem("buyer-a", "customer-low", "10", 1)
	buyerLowBudget.Revision.PriceJSON = `{"status":"quoted","min_amount":"6000","max_amount":"8000","currency":"CNY","unit":"项目","billing_basis":"服务费"}`

	buyerMissingBudgetAmount := supplyChainMatchRuntimeBuyerItem("buyer-m", "customer-missing", "10", 1)
	buyerMissingBudgetAmount.Revision.PriceJSON = `{"status":"quoted","min_amount":"6000","max_amount":"","currency":"CNY","unit":"项目","billing_basis":"服务费"}`

	buyerIncomparable := supplyChainMatchRuntimeBuyerItem("buyer-0", "customer-negotiable", "10", 1)
	buyerIncomparable.Revision.PriceJSON = `{"status":"negotiable","currency":"CNY","unit":"项目","billing_basis":"服务费"}`

	buyerPartial := supplyChainMatchRuntimeBuyerItem("buyer-partial", "customer-partial", "10", 1)
	buyerPartial.Revision.PriceJSON = `{"status":"quoted","min_amount":"6000","max_amount":"20000","currency":"CNY","unit":"项目","billing_basis":"服务费"}`
	buyerPartial.Revision.ConstraintsJSON = `{"preferences":["美业"]}`

	buyerOverBudget := supplyChainMatchRuntimeBuyerItem("buyer-over", "customer-over", "10", 1)
	buyerOverBudget.Revision.PriceJSON = `{"status":"quoted","min_amount":"4000","max_amount":"5000","currency":"CNY","unit":"项目","billing_basis":"服务费"}`

	buyers := []*repository.SupplyChainMatchStoredItem{
		buyerLowBudget, buyerHighBudget, buyerMissingBudgetAmount, buyerIncomparable, buyerPartial, buyerOverBudget,
	}
	items := []*repository.SupplyChainMatchStoredItem{seller}
	candidates := make([]repository.SupplyChainMatchRunRecallCandidate, 0, len(buyers))
	for _, buyer := range buyers {
		items = append(items, buyer)
		candidates = append(candidates, supplyChainMatchRuntimeRecallCandidate(buyer))
	}
	store := supplyChainMatchRuntimeStoreWithItems(now, supplyChainMatchRuntimeTaskFixture(), []string{"seller-1"}, items...)
	recall := &supplyChainMatchRuntimeRecallStub{pages: map[string]repository.SupplyChainMatchRunRecallPage{
		"seller-1|": {Candidates: candidates},
	}}
	runtimeService := NewSupplyChainMatchRuntimeService(store, recall, &supplyChainMatchRuntimeScopeVerifierStub{}, &supplyChainMatchRuntimeAccessAuthorizerStub{}, func() time.Time { return now })
	result, err := runtimeService.RunTaskMatch(ctx, 17, "task-match-1")
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != SupplyChainMatchRunStatusMatched || len(result.Triggers) != 1 {
		t.Fatalf("expected one matched seller trigger, got %+v", result)
	}
	trigger := result.Triggers[0]
	wantOrder := []string{
		"buyer-z", "buyer-a", "buyer-m", "buyer-0", "buyer-partial", "buyer-over",
	}
	gotOrder := make([]string, 0, len(trigger.Candidates))
	for _, candidate := range trigger.Candidates {
		gotOrder = append(gotOrder, candidate.BuyerItemID)
	}
	if len(gotOrder) != len(wantOrder) {
		t.Fatalf("unexpected candidate count: got %v want %v", gotOrder, wantOrder)
	}
	for index := range wantOrder {
		if gotOrder[index] != wantOrder[index] {
			t.Fatalf("seller trigger must rank fit group first then higher buyer budget fit: got %v want %v", gotOrder, wantOrder)
		}
	}
	if trigger.Candidates[len(trigger.Candidates)-1].Status != SupplyChainMatchCandidateStatusExcluded {
		t.Fatalf("buyer below seller quote must stay excluded, got %+v", trigger.Candidates[len(trigger.Candidates)-1])
	}
	if len(store.writes) != 1 || len(store.writes[0].Pairs) != 5 {
		t.Fatalf("only compatible qualified candidates may persist pairs, got %+v", store.writes)
	}
}

func TestSupplyChainMatchRuntimeRequiresEligibleOwnershipAndCurrentEvidence(t *testing.T) {
	ctx := supplyChainMatchRuntimeTestContext(t, 17)
	now := supplyChainMatchRuntimeTestNow()

	t.Run("candidate ownership and evidence must be eligible current and non-empty", func(t *testing.T) {
		buyer := supplyChainMatchRuntimeBuyerItem("buyer-1", "customer-a", "10", 1)
		sellerSelf := supplyChainMatchRuntimeSellerItem("seller-self", "customer-b", "11", 1)
		sellerAuthorizedProxy := supplyChainMatchRuntimeSellerItem("seller-proxy", "customer-c", "11", 1)
		sellerAuthorizedProxy.Item.PrincipalType = "authorized_proxy"
		sellerThirdParty := supplyChainMatchRuntimeSellerItem("seller-third", "customer-d", "11", 1)
		sellerThirdParty.Item.PrincipalType = "third_party"
		sellerUnknown := supplyChainMatchRuntimeSellerItem("seller-unknown", "customer-e", "11", 1)
		sellerUnknown.Item.PrincipalType = "unknown"
		sellerEmptyPrincipal := supplyChainMatchRuntimeSellerItem("seller-empty", "customer-f", "11", 1)
		sellerEmptyPrincipal.Item.PrincipalType = ""
		sellerNoEvidence := supplyChainMatchRuntimeSellerItem("seller-no-evidence", "customer-g", "11", 1)
		sellerNoEvidence.Evidence = nil
		sellerWrongTenantEvidence := supplyChainMatchRuntimeSellerItem("seller-tenant", "customer-h", "11", 1)
		sellerWrongTenantEvidence.Evidence[0].TenantID = 99
		sellerWrongRevisionEvidence := supplyChainMatchRuntimeSellerItem("seller-revision", "customer-i", "11", 1)
		sellerWrongRevisionEvidence.Evidence[0].ItemRevision = 2
		sellerEmptyEvidenceID := supplyChainMatchRuntimeSellerItem("seller-empty-evidence", "customer-j", "11", 1)
		sellerEmptyEvidenceID.Evidence[0].ID = " "
		sellers := []*repository.SupplyChainMatchStoredItem{
			sellerSelf, sellerAuthorizedProxy, sellerThirdParty, sellerUnknown, sellerEmptyPrincipal,
			sellerNoEvidence, sellerWrongTenantEvidence, sellerWrongRevisionEvidence, sellerEmptyEvidenceID,
		}
		items := []*repository.SupplyChainMatchStoredItem{buyer}
		candidates := make([]repository.SupplyChainMatchRunRecallCandidate, 0, len(sellers))
		for _, seller := range sellers {
			items = append(items, seller)
			candidates = append(candidates, supplyChainMatchRuntimeRecallCandidate(seller))
		}
		store := supplyChainMatchRuntimeStoreWithItems(now, supplyChainMatchRuntimeTaskFixture(), []string{"buyer-1"}, items...)
		recall := &supplyChainMatchRuntimeRecallStub{pages: map[string]repository.SupplyChainMatchRunRecallPage{
			"buyer-1|": {Candidates: candidates},
		}}
		runtimeService := NewSupplyChainMatchRuntimeService(store, recall, &supplyChainMatchRuntimeScopeVerifierStub{}, &supplyChainMatchRuntimeAccessAuthorizerStub{}, func() time.Time { return now })
		result, err := runtimeService.RunTaskMatch(ctx, 17, "task-match-1")
		if err != nil {
			t.Fatal(err)
		}
		trigger := result.Triggers[0]
		if len(trigger.Candidates) != 2 {
			t.Fatalf("only self and authorized_proxy candidates with current evidence may be publishable: %+v", trigger.Candidates)
		}
		publishable := map[string]bool{}
		for _, candidate := range trigger.Candidates {
			if !candidate.Publishable {
				t.Fatalf("candidate in result must be publishable: %+v", candidate)
			}
			publishable[candidate.SellerItemID] = true
		}
		if !publishable["seller-self"] || !publishable["seller-proxy"] || publishable["seller-third"] ||
			publishable["seller-unknown"] || publishable["seller-empty"] || publishable["seller-no-evidence"] ||
			publishable["seller-tenant"] || publishable["seller-revision"] || publishable["seller-empty-evidence"] {
			t.Fatalf("unexpected publishable candidate set: %+v", publishable)
		}
		skippedReasons := map[string]string{}
		for _, skipped := range result.SkippedCandidates {
			skippedReasons[skipped.CandidateItemID] = skipped.ReasonCode
		}
		for _, deniedOwnership := range []string{"seller-third", "seller-unknown", "seller-empty"} {
			if skippedReasons[deniedOwnership] != SupplyChainMatchRunFailureItemAuthorizationDenied {
				t.Fatalf("%s must be denied by ownership, got %+v", deniedOwnership, skippedReasons)
			}
		}
		for _, deniedSource := range []string{"seller-no-evidence", "seller-tenant", "seller-revision", "seller-empty-evidence"} {
			if skippedReasons[deniedSource] != SupplyChainMatchRunFailureSourceAuthorizationDenied {
				t.Fatalf("%s must be denied by source evidence, got %+v", deniedSource, skippedReasons)
			}
		}
		if len(store.writes) != 1 || len(store.writes[0].Pairs) != 2 {
			t.Fatalf("only eligible candidates may persist pairs, got %+v", store.writes)
		}
	})

	t.Run("trigger without current non-empty evidence is denied before recall", func(t *testing.T) {
		buyer := supplyChainMatchRuntimeBuyerItem("buyer-1", "customer-a", "10", 1)
		buyer.Evidence = nil
		seller := supplyChainMatchRuntimeSellerItem("seller-1", "customer-b", "11", 1)
		store := supplyChainMatchRuntimeStoreWithItems(now, supplyChainMatchRuntimeTaskFixture(), []string{"buyer-1"}, buyer, seller)
		recall := &supplyChainMatchRuntimeRecallStub{pages: map[string]repository.SupplyChainMatchRunRecallPage{
			"buyer-1|": {Candidates: []repository.SupplyChainMatchRunRecallCandidate{supplyChainMatchRuntimeRecallCandidate(seller)}},
		}}
		runtimeService := NewSupplyChainMatchRuntimeService(store, recall, &supplyChainMatchRuntimeScopeVerifierStub{}, &supplyChainMatchRuntimeAccessAuthorizerStub{}, func() time.Time { return now })
		result, err := runtimeService.RunTaskMatch(ctx, 17, "task-match-1")
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != SupplyChainMatchRunStatusPermissionDenied || len(result.Triggers) != 1 ||
			result.Triggers[0].FailureCode != SupplyChainMatchRunFailureSourceAuthorizationDenied {
			t.Fatalf("evidence-less trigger must be denied, got %+v", result)
		}
		if len(recall.requests) != 0 || len(result.Pairs) != 0 {
			t.Fatalf("evidence-less trigger must not recall or publish pairs, recall=%d pairs=%d", len(recall.requests), len(result.Pairs))
		}
		for _, write := range store.writes {
			if len(write.Pairs) != 0 {
				t.Fatalf("evidence-less trigger must not persist pairs, got %+v", write.Pairs)
			}
		}
	})

	t.Run("trigger with ineligible ownership is denied before recall", func(t *testing.T) {
		buyer := supplyChainMatchRuntimeBuyerItem("buyer-1", "customer-a", "10", 1)
		buyer.Item.PrincipalType = "third_party"
		seller := supplyChainMatchRuntimeSellerItem("seller-1", "customer-b", "11", 1)
		store := supplyChainMatchRuntimeStoreWithItems(now, supplyChainMatchRuntimeTaskFixture(), []string{"buyer-1"}, buyer, seller)
		recall := &supplyChainMatchRuntimeRecallStub{pages: map[string]repository.SupplyChainMatchRunRecallPage{
			"buyer-1|": {Candidates: []repository.SupplyChainMatchRunRecallCandidate{supplyChainMatchRuntimeRecallCandidate(seller)}},
		}}
		runtimeService := NewSupplyChainMatchRuntimeService(store, recall, &supplyChainMatchRuntimeScopeVerifierStub{}, &supplyChainMatchRuntimeAccessAuthorizerStub{}, func() time.Time { return now })
		result, err := runtimeService.RunTaskMatch(ctx, 17, "task-match-1")
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Triggers) != 1 || result.Triggers[0].FailureCode != SupplyChainMatchRunFailureItemAuthorizationDenied {
			t.Fatalf("third-party trigger must be denied by ownership, got %+v", result)
		}
		if len(recall.requests) != 0 || len(result.Pairs) != 0 {
			t.Fatalf("ineligible trigger must not recall or publish pairs, recall=%d pairs=%d", len(recall.requests), len(result.Pairs))
		}
		for _, write := range store.writes {
			if len(write.Pairs) != 0 {
				t.Fatalf("ineligible trigger must not persist pairs, got %+v", write.Pairs)
			}
		}
	})
}

func TestSupplyChainMatchRuntimeDegradesLegacyUnverifiedStructuredFields(t *testing.T) {
	ctx := supplyChainMatchRuntimeTestContext(t, 17)
	now := supplyChainMatchRuntimeTestNow()
	buyer := supplyChainMatchRuntimeBuyerItem("buyer-legacy", "customer-a", "10", 1)
	buyer.Revision.QuantityDeliveryJSON = `{"min_quantity":"50","max_quantity":"50","unit":"件"}`
	buyer.Revision.LocationRemoteJSON = `{"location":"北京","delivery_mode":"onsite_required"}`
	buyer.Revision.ConstraintsJSON = `{"preferences":["小红书"],"hard_constraints":["必须北京"],"location_unknown":true,"quantity_unknown":true}`
	buyer.Evidence = []model.SupplyChainItemEvidence{buyer.Evidence[0]}
	facts, err := supplyChainMatchRuntimeFactsFromStored(buyer)
	if err != nil {
		t.Fatalf("旧条目未验证结构化字段不得导致事实解析失败: %v", err)
	}
	if facts.Buyer.Location != "" || facts.Buyer.DeliveryMode != "" ||
		facts.Buyer.MinQuantity != "" || facts.Buyer.MaxQuantity != "" || facts.Buyer.QuantityUnit != "" ||
		len(facts.Buyer.Preferences) != 0 || len(facts.Buyer.HardConstraints) != 0 {
		t.Fatalf("旧条目未验证的结构化字段必须按空处理: %+v", facts.Buyer)
	}
	if !facts.Buyer.LocationUnknown || !facts.Buyer.QuantityUnknown {
		t.Fatalf("旧条目未验证字段的显式未知标记必须保留为未知: %+v", facts.Buyer)
	}

	verified := supplyChainMatchRuntimeBuyerItem("buyer-verified", "customer-a", "10", 1)
	verified.Revision.ConstraintsJSON = `{"preferences":["美业"]}`
	verifiedFacts, err := supplyChainMatchRuntimeFactsFromStored(verified)
	if err != nil {
		t.Fatalf("已提供证据的字段应可读取: %v", err)
	}
	if verifiedFacts.Buyer.Location != "上海" || verifiedFacts.Buyer.DeliveryMode != "onsite_required" ||
		verifiedFacts.Buyer.MinQuantity != "1" || verifiedFacts.Buyer.MaxQuantity != "1" ||
		len(verifiedFacts.Buyer.Preferences) != 1 || verifiedFacts.Buyer.Preferences[0] != "美业" ||
		verifiedFacts.Buyer.LocationUnknown || verifiedFacts.Buyer.QuantityUnknown {
		t.Fatalf("已验证结构化字段必须按原值读取: %+v", verifiedFacts.Buyer)
	}

	seller := supplyChainMatchRuntimeSellerItem("seller-1", "customer-b", "11", 1)
	store := supplyChainMatchRuntimeStoreWithItems(now, supplyChainMatchRuntimeTaskFixture(), []string{"buyer-legacy"}, buyer, seller)
	recall := &supplyChainMatchRuntimeRecallStub{pages: map[string]repository.SupplyChainMatchRunRecallPage{
		"buyer-legacy|": {Candidates: []repository.SupplyChainMatchRunRecallCandidate{supplyChainMatchRuntimeRecallCandidate(seller)}},
	}}
	runtimeService := NewSupplyChainMatchRuntimeService(store, recall, &supplyChainMatchRuntimeScopeVerifierStub{}, &supplyChainMatchRuntimeAccessAuthorizerStub{}, func() time.Time { return now })
	result, err := runtimeService.RunTaskMatch(ctx, 17, "task-match-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Triggers) != 1 || len(result.Triggers[0].Candidates) != 1 {
		t.Fatalf("旧条目降级后不得被排除: %+v", result)
	}
	candidate := result.Triggers[0].Candidates[0]
	if !candidate.Publishable || candidate.Status == SupplyChainMatchCandidateStatusExcluded {
		t.Fatalf("旧条目未验证字段不得导致整条被排除: %+v", candidate)
	}
}

func TestSupplyChainMatchRuntimeVisibleRevisionSemantics(t *testing.T) {
	ctx := supplyChainMatchRuntimeTestContext(t, 17)
	now := supplyChainMatchRuntimeTestNow()
	setVisible := func(item *repository.SupplyChainMatchStoredItem, current, substantive uint) {
		t.Helper()
		item.Item.CurrentRevision = current
		item.Item.SubstantiveRevision = substantive
	}
	t.Run("non-substantive activation matches visible revision", func(t *testing.T) {
		buyer := supplyChainMatchRuntimeBuyerItem("buyer-visible", "customer-a", "10", 1)
		seller := supplyChainMatchRuntimeSellerItem("seller-visible", "customer-b", "11", 1)
		setVisible(buyer, 2, 1)
		setVisible(seller, 2, 1)
		store := supplyChainMatchRuntimeStoreWithItems(now, supplyChainMatchRuntimeTaskFixture(), []string{"buyer-visible"}, buyer, seller)
		recall := &supplyChainMatchRuntimeRecallStub{pages: map[string]repository.SupplyChainMatchRunRecallPage{
			"buyer-visible|": {Candidates: []repository.SupplyChainMatchRunRecallCandidate{supplyChainMatchRuntimeRecallCandidate(seller)}},
		}}
		runtimeService := NewSupplyChainMatchRuntimeService(store, recall, &supplyChainMatchRuntimeScopeVerifierStub{}, &supplyChainMatchRuntimeAccessAuthorizerStub{}, func() time.Time { return now })
		result, err := runtimeService.RunTaskMatch(ctx, 17, "task-match-1")
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != SupplyChainMatchRunStatusMatched || len(result.Pairs) != 1 ||
			result.Pairs[0].PairStatus != "pending" ||
			result.Pairs[0].BuyerRevision != 1 || result.Pairs[0].SellerRevision != 1 {
			t.Fatalf("non-substantive activation must match visible revision one, got %+v", result)
		}
		if len(store.writes) != 1 || len(store.writes[0].Pairs) != 1 ||
			store.writes[0].Pairs[0].BuyerRevision != 1 || store.writes[0].Pairs[0].SellerRevision != 1 {
			t.Fatalf("persisted pair must pin visible revision one, got %+v", store.writes)
		}
	})
	t.Run("repeated trigger keeps stable pair identity", func(t *testing.T) {
		buyer := supplyChainMatchRuntimeBuyerItem("buyer-stable", "customer-a", "10", 1)
		seller := supplyChainMatchRuntimeSellerItem("seller-stable", "customer-b", "11", 2)
		setVisible(buyer, 4, 1)
		setVisible(seller, 3, 2)
		store := supplyChainMatchRuntimeStoreWithItems(now, supplyChainMatchRuntimeTaskFixture(), []string{"buyer-stable"}, buyer, seller)
		recall := &supplyChainMatchRuntimeRecallStub{pages: map[string]repository.SupplyChainMatchRunRecallPage{
			"buyer-stable|": {Candidates: []repository.SupplyChainMatchRunRecallCandidate{supplyChainMatchRuntimeRecallCandidate(seller)}},
		}}
		runtimeService := NewSupplyChainMatchRuntimeService(store, recall, &supplyChainMatchRuntimeScopeVerifierStub{}, &supplyChainMatchRuntimeAccessAuthorizerStub{}, func() time.Time { return now })
		first, err := runtimeService.RunTaskMatch(ctx, 17, "task-match-1")
		if err != nil || first.Status != SupplyChainMatchRunStatusMatched || len(first.Pairs) != 1 {
			t.Fatalf("first visible revision match failed: result=%+v err=%v", first, err)
		}
		second, err := runtimeService.RunTaskMatch(ctx, 17, "task-match-1")
		if err != nil || second.Status != SupplyChainMatchRunStatusMatched || len(second.Pairs) != 1 {
			t.Fatalf("repeated visible revision match failed: result=%+v err=%v", second, err)
		}
		if first.Pairs[0].PairID == "" || first.Pairs[0].PairID != second.Pairs[0].PairID ||
			first.Pairs[0].BuyerRevision != 1 || first.Pairs[0].SellerRevision != 2 {
			t.Fatalf("same visible content must keep stable pair identity: first=%+v second=%+v", first.Pairs[0], second.Pairs[0])
		}
	})
	t.Run("non-visible current revision candidate is stale and invalidates old pair", func(t *testing.T) {
		buyer := supplyChainMatchRuntimeBuyerItem("buyer-stale", "customer-a", "10", 1)
		seller := supplyChainMatchRuntimeSellerItem("seller-stale-visible", "customer-b", "11", 1)
		setVisible(buyer, 2, 1)
		setVisible(seller, 2, 1)
		staleCandidate := supplyChainMatchRuntimeRecallCandidate(seller)
		staleCandidate.Revision = 2
		store := supplyChainMatchRuntimeStoreWithItems(now, supplyChainMatchRuntimeTaskFixture(), []string{"buyer-stale"}, buyer, seller)
		recall := &supplyChainMatchRuntimeRecallStub{pages: map[string]repository.SupplyChainMatchRunRecallPage{
			"buyer-stale|": {Candidates: []repository.SupplyChainMatchRunRecallCandidate{staleCandidate}},
		}}
		runtimeService := NewSupplyChainMatchRuntimeService(store, recall, &supplyChainMatchRuntimeScopeVerifierStub{}, &supplyChainMatchRuntimeAccessAuthorizerStub{}, func() time.Time { return now })
		result, err := runtimeService.RunTaskMatch(ctx, 17, "task-match-1")
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Pairs) != 0 || result.Triggers[0].FilteredCount != 1 || len(result.SkippedCandidates) != 1 ||
			result.SkippedCandidates[0].ReasonCode != SupplyChainMatchRunFailureStaleRevision {
			t.Fatalf("candidate using non-visible current revision must be stale, got %+v", result)
		}
		foundInvalidation := false
		for _, invalidation := range store.invalidations {
			if invalidation.ItemID == "seller-stale-visible" && invalidation.Reason == SupplyChainMatchRunFailureStaleRevision {
				foundInvalidation = true
			}
		}
		if !foundInvalidation {
			t.Fatalf("stale visible candidate must invalidate old pairs, got %+v", store.invalidations)
		}
	})
}

func TestSupplyChainMatchRuntimeInvalidatesPreviousRevisionPairsOnIncompatibleEvaluation(t *testing.T) {
	ctx := supplyChainMatchRuntimeTestContext(t, 17)
	now := supplyChainMatchRuntimeTestNow()

	testCases := []struct {
		name             string
		buyerRevision    uint
		sellerRevision   uint
		oldBuyerRev      int64
		oldSellerRev     int64
		currentBuyerRev  int64
		currentSellerRev int64
	}{
		{name: "buyer revised", buyerRevision: 2, sellerRevision: 1, oldBuyerRev: 1, oldSellerRev: 1, currentBuyerRev: 2, currentSellerRev: 1},
		{name: "seller revised", buyerRevision: 1, sellerRevision: 2, oldBuyerRev: 1, oldSellerRev: 1, currentBuyerRev: 1, currentSellerRev: 2},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			buyer := supplyChainMatchRuntimeBuyerItem("buyer-rev", "customer-a", "10", testCase.buyerRevision)
			buyer.Revision.ProductServiceType = "抖音信息流投放"
			seller := supplyChainMatchRuntimeSellerItem("seller-rev", "customer-b", "11", testCase.sellerRevision)
			seller.Revision.ProductServiceType = "小红书投放"
			oldIdentity, err := NormalizeSupplyChainPairIdentity(
				SupplyChainPairItemIdentity{TenantID: 17, ItemID: "buyer-rev", Role: model.SupplyChainRoleBuyer, Revision: testCase.oldBuyerRev},
				SupplyChainPairItemIdentity{TenantID: 17, ItemID: "seller-rev", Role: model.SupplyChainRoleSeller, Revision: testCase.oldSellerRev},
			)
			if err != nil {
				t.Fatal(err)
			}
			currentIdentity, err := NormalizeSupplyChainPairIdentity(
				SupplyChainPairItemIdentity{TenantID: 17, ItemID: "buyer-rev", Role: model.SupplyChainRoleBuyer, Revision: testCase.currentBuyerRev},
				SupplyChainPairItemIdentity{TenantID: 17, ItemID: "seller-rev", Role: model.SupplyChainRoleSeller, Revision: testCase.currentSellerRev},
			)
			if err != nil {
				t.Fatal(err)
			}
			triggerID := "buyer-rev"
			if testCase.sellerRevision > 1 {
				triggerID = "seller-rev"
			}
			store := supplyChainMatchRuntimeStoreWithItems(now, supplyChainMatchRuntimeTaskFixture(), []string{triggerID}, buyer, seller)
			recall := &supplyChainMatchRuntimeRecallStub{pages: map[string]repository.SupplyChainMatchRunRecallPage{
				triggerID + "|": {Candidates: []repository.SupplyChainMatchRunRecallCandidate{
					supplyChainMatchRuntimeRecallCandidate(buyer),
					supplyChainMatchRuntimeRecallCandidate(seller),
				}},
			}}
			runtimeService := NewSupplyChainMatchRuntimeService(store, recall, &supplyChainMatchRuntimeScopeVerifierStub{}, &supplyChainMatchRuntimeAccessAuthorizerStub{}, func() time.Time { return now })
			result, err := runtimeService.RunTaskMatch(ctx, 17, "task-match-1")
			if err != nil {
				t.Fatal(err)
			}
			trigger := result.Triggers[0]
			if trigger.PendingCount != 1 || len(trigger.Candidates) != 1 || trigger.Candidates[0].Status != SupplyChainMatchCandidateStatusPendingConfirmation {
				t.Fatalf("revisioned category mismatch pair must be pending confirmation, got %+v", trigger)
			}
			if len(store.writes) != 1 || len(store.writes[0].Pairs) != 1 {
				t.Fatalf("pending revisioned evaluation must persist current pair write, got %+v", store.writes)
			}
			if store.writes[0].Pairs[0].PairID != currentIdentity.ID || store.writes[0].Pairs[0].FitClass != "pending" {
				t.Fatalf("current revision pending pair must be persisted, got %+v want current %s", store.writes[0].Pairs, currentIdentity.ID)
			}
			if currentIdentity.ID == oldIdentity.ID {
				t.Fatalf("revisioned identities must differ, old=%s current=%s", oldIdentity.ID, currentIdentity.ID)
			}
		})
	}
}

func TestSupplyChainMatchRuntimeHardConstraintsUseStoredListingFacts(t *testing.T) {
	ctx := supplyChainMatchRuntimeTestContext(t, 17)
	now := supplyChainMatchRuntimeTestNow()

	contains := func(items []string, want string) bool {
		for _, item := range items {
			if item == want {
				return true
			}
		}
		return false
	}

	t.Run("buyer hard constraints matched from seller revision facts", func(t *testing.T) {
		buyer := supplyChainMatchRuntimeBuyerItem("buyer-final3", "customer-a", "10", 1)
		buyer.Revision.Title = "上海静安区高中物理一对一家教"
		buyer.Revision.Description = "需要上海静安区高中物理一对一家教"
		buyer.Revision.ProductServiceType = "家教服务"
		buyer.Revision.SpecificationsJSON = `{"年级":"高中","科目":"高中物理","授课形式":"一对一","教学经验":"重点中学教学经验"}`
		buyer.Revision.TimeWindowJSON = `{"raw":"每周二晚上","start":"2026-12-20T00:00:00Z","end":"2026-12-28T00:00:00Z"}`
		buyer.Revision.ConstraintsJSON = `{"attributes":["一对一"],"preferences":["希望有重点中学教学经验"],"hard_constraints":["上海静安区","高中物理","每周二晚上"]}`
		seller := supplyChainMatchRuntimeSellerItem("seller-final3", "customer-b", "11", 1)
		seller.Revision.Title = "上海静安区高中物理一对一家教"
		seller.Revision.Description = "提供上海静安区高中物理一对一家教"
		seller.Revision.ProductServiceType = "家教服务"
		seller.Revision.SpecificationsJSON = `{"年级":"高中","科目":"物理","授课形式":"一对一","教学经验":"重点中学教学经验","attributes":["重点中学"]}`
		seller.Revision.TimeWindowJSON = `{"raw":"每周二晚上","start":"2026-12-20T00:00:00Z","end":"2026-12-27T00:00:00Z"}`
		seller.Revision.ConstraintsJSON = `{}`

		facts, err := supplyChainMatchRuntimeFactsFromStored(seller)
		if err != nil {
			t.Fatalf("parse stored seller facts: %v", err)
		}
		if facts.Seller.Title != "上海静安区高中物理一对一家教" ||
			facts.Seller.Description != "提供上海静安区高中物理一对一家教" ||
			facts.Seller.TimeWindow.Raw != "每周二晚上" ||
			!contains(facts.Seller.Specifications, "高中") ||
			!contains(facts.Seller.Specifications, "物理") ||
			!contains(facts.Seller.Specifications, "一对一") ||
			!contains(facts.Seller.Specifications, "重点中学教学经验") ||
			contains(facts.Seller.Specifications, "重点中学") ||
			!contains(facts.Seller.Attributes, "重点中学") {
			t.Fatalf("stored seller listing facts incomplete: %+v", facts.Seller)
		}

		unknownWindow, err := supplyChainMatchRuntimeTimeWindowFromValues(map[string]any{"raw": "每周二晚上"})
		if err != nil {
			t.Fatalf("parse raw time window: %v", err)
		}
		if unknownWindow.Raw != "每周二晚上" || !unknownWindow.Unknown {
			t.Fatalf("raw-only time window must preserve expression and unknown flag: %+v", unknownWindow)
		}

		store := supplyChainMatchRuntimeStoreWithItems(now, supplyChainMatchRuntimeTaskFixture(), []string{"buyer-final3"}, buyer, seller)
		recall := &supplyChainMatchRuntimeRecallStub{pages: map[string]repository.SupplyChainMatchRunRecallPage{
			"buyer-final3|": {Candidates: []repository.SupplyChainMatchRunRecallCandidate{supplyChainMatchRuntimeRecallCandidate(seller)}},
		}}
		runtimeService := NewSupplyChainMatchRuntimeService(store, recall, &supplyChainMatchRuntimeScopeVerifierStub{}, &supplyChainMatchRuntimeAccessAuthorizerStub{}, func() time.Time { return now })
		result, err := runtimeService.RunTaskMatch(ctx, 17, "task-match-1")
		if err != nil {
			t.Fatal(err)
		}
		trigger := result.Triggers[0]
		if result.Status != SupplyChainMatchRunStatusMatched || trigger.QualifiedCount != 1 || trigger.ExcludedCount != 0 || len(result.Pairs) != 1 {
			t.Fatalf("listing facts must qualify final3 candidate instead of excluding it: result=%+v trigger=%+v", result, trigger)
		}
		candidate := trigger.Candidates[0]
		if candidate.Evaluation == nil || candidate.Evaluation.Classification != SupplyChainMatchClassificationQualified {
			t.Fatalf("final3 candidate must be qualified by listing facts: %+v", candidate)
		}
	})

	t.Run("seller hard constraints matched from buyer revision facts", func(t *testing.T) {
		buyer := supplyChainMatchRuntimeBuyerItem("buyer-final3", "customer-a", "10", 1)
		buyer.Revision.Title = "上海静安区高中物理一对一家教"
		buyer.Revision.Description = "需要上海静安区高中物理一对一家教"
		buyer.Revision.ProductServiceType = "家教服务"
		buyer.Revision.SpecificationsJSON = `{"年级":"高中","科目":"高中物理","授课形式":"一对一","教学经验":"重点中学教学经验"}`
		buyer.Revision.TimeWindowJSON = `{"raw":"每周二晚上","start":"2026-12-20T00:00:00Z","end":"2026-12-28T00:00:00Z"}`
		buyer.Revision.ConstraintsJSON = `{}`
		seller := supplyChainMatchRuntimeSellerItem("seller-final3", "customer-b", "11", 1)
		seller.Revision.Title = "上海静安区高中物理一对一家教"
		seller.Revision.Description = "提供上海静安区高中物理一对一家教"
		seller.Revision.ProductServiceType = "家教服务"
		seller.Revision.SpecificationsJSON = `{"年级":"高中","科目":"物理","授课形式":"一对一","教学经验":"重点中学教学经验"}`
		seller.Revision.TimeWindowJSON = `{"raw":"每周二晚上","start":"2026-12-20T00:00:00Z","end":"2026-12-27T00:00:00Z"}`
		seller.Revision.ConstraintsJSON = `{"hard_constraints":["上海静安区","高中物理","每周二晚上"]}`

		facts, err := supplyChainMatchRuntimeFactsFromStored(buyer)
		if err != nil {
			t.Fatalf("parse stored buyer facts: %v", err)
		}
		if facts.Buyer.Title != "上海静安区高中物理一对一家教" ||
			facts.Buyer.TimeWindow.Raw != "每周二晚上" ||
			!contains(facts.Buyer.Specifications, "高中物理") {
			t.Fatalf("stored buyer listing facts incomplete: %+v", facts.Buyer)
		}

		store := supplyChainMatchRuntimeStoreWithItems(now, supplyChainMatchRuntimeTaskFixture(), []string{"buyer-final3"}, buyer, seller)
		recall := &supplyChainMatchRuntimeRecallStub{pages: map[string]repository.SupplyChainMatchRunRecallPage{
			"buyer-final3|": {Candidates: []repository.SupplyChainMatchRunRecallCandidate{supplyChainMatchRuntimeRecallCandidate(seller)}},
		}}
		runtimeService := NewSupplyChainMatchRuntimeService(store, recall, &supplyChainMatchRuntimeScopeVerifierStub{}, &supplyChainMatchRuntimeAccessAuthorizerStub{}, func() time.Time { return now })
		result, err := runtimeService.RunTaskMatch(ctx, 17, "task-match-1")
		if err != nil {
			t.Fatal(err)
		}
		trigger := result.Triggers[0]
		if result.Status != SupplyChainMatchRunStatusMatched || trigger.QualifiedCount != 1 || trigger.ExcludedCount != 0 || len(result.Pairs) != 1 || result.Pairs[0].FitClass != "exact" {
			t.Fatalf("buyer listing facts must satisfy seller hard constraints: result=%+v trigger=%+v", result, trigger)
		}
	})
}
