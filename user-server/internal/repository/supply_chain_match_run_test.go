package repository_test

import (
	"context"
	"errors"
	"sort"
	"testing"
	"time"

	"hivemtk-user/internal/migration/migrations"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"gorm.io/gorm"
)

type supplyChainMatchRunScopeReader struct {
	database *gorm.DB
}

func (reader supplyChainMatchRunScopeReader) FindScope(ctx context.Context, tenantID uint, scopeID string, version uint) (*model.SupplyChainMatchScopeAuthorization, error) {
	var authorization model.SupplyChainMatchScopeAuthorization
	if err := reader.database.WithContext(ctx).Where("tenant_id = ? AND id = ? AND version = ?", tenantID, scopeID, version).First(&authorization).Error; err != nil {
		return nil, err
	}
	return &authorization, nil
}

func (reader supplyChainMatchRunScopeReader) FindBindings(ctx context.Context, tenantID uint, accountIDs []string) ([]model.SupplyChainAccountBinding, error) {
	var bindings []model.SupplyChainAccountBinding
	if err := reader.database.WithContext(ctx).Where("tenant_id = ? AND channel_account_id IN ?", tenantID, accountIDs).Order("channel_account_id ASC").Find(&bindings).Error; err != nil {
		return nil, err
	}
	return bindings, nil
}

func (reader supplyChainMatchRunScopeReader) FindAssignments(ctx context.Context, tenantID uint, accountIDs []string) ([]model.SupplyChainAccountGroupAssignment, error) {
	var assignments []model.SupplyChainAccountGroupAssignment
	if err := reader.database.WithContext(ctx).Where("tenant_id = ? AND channel_account_id IN ?", tenantID, accountIDs).Order("channel_account_id ASC").Find(&assignments).Error; err != nil {
		return nil, err
	}
	return assignments, nil
}

func (reader supplyChainMatchRunScopeReader) FindNotificationGroup(ctx context.Context, tenantID uint, groupID string) (*model.SupplyChainAccountNotificationGroup, error) {
	var group model.SupplyChainAccountNotificationGroup
	if err := reader.database.WithContext(ctx).Where("tenant_id = ? AND group_id = ?", tenantID, groupID).First(&group).Error; err != nil {
		return nil, err
	}
	return &group, nil
}

func (reader supplyChainMatchRunScopeReader) FindAgent(ctx context.Context, tenantID uint, agentID uint64) (*model.SupplyChainAgent, error) {
	var agent model.SupplyChainAgent
	if err := reader.database.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, agentID).First(&agent).Error; err != nil {
		return nil, err
	}
	return &agent, nil
}

type supplyChainMatchRunAllowAuthorizer struct{}

func (supplyChainMatchRunAllowAuthorizer) AuthorizeSupplyChainMatchItem(context.Context, service.SupplyChainMatchItemAuthorizationRequest) (bool, error) {
	return true, nil
}

func (supplyChainMatchRunAllowAuthorizer) AuthorizeSupplyChainMatchSource(context.Context, service.SupplyChainMatchSourceAuthorizationRequest) (bool, error) {
	return true, nil
}

type supplyChainMatchRunFixture struct {
	tenantID      uint
	now           time.Time
	groupID       string
	groupVersion  uint
	scopeID       string
	scopeVersion  uint
	taskBuyerID   string
	taskSellerID  string
	buyerItemID   string
	sellerItemID  string
	buyerAccount  string
	sellerAccount string
}

func supplyChainMatchRunTestNow() time.Time {
	return time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
}

func supplyChainMatchRunTestBuyerJSON() (string, string, string, string) {
	return `{"min_quantity":"1","max_quantity":"1"}`,
		`{"location":"上海","delivery_mode":"onsite_required"}`,
		`{"status":"quoted","min_amount":"6000","max_amount":"8000","currency":"CNY","unit":"项目","billing_basis":"服务费"}`,
		`{"start":"2026-12-20T00:00:00Z","end":"2026-12-28T00:00:00Z"}`
}

func supplyChainMatchRunTestSellerJSON() (string, string, string, string) {
	return `{"min_quantity":"1","max_quantity":"1"}`,
		`{"location":"上海","delivery_mode":"onsite_only"}`,
		`{"status":"quoted","min_amount":"7000","max_amount":"7000","currency":"CNY","unit":"项目","billing_basis":"服务费"}`,
		`{"start":"2026-12-20T00:00:00Z","end":"2026-12-27T00:00:00Z"}`
}

func newSupplyChainMatchRunFixture(t *testing.T) (*gorm.DB, repository.SupplyChainMatchRunRepository, context.Context, supplyChainMatchRunFixture) {
	t.Helper()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	fixture := supplyChainMatchRunFixture{
		tenantID: 131, now: supplyChainMatchRunTestNow(),
		groupID: "match-run-group-131", groupVersion: 2,
		scopeID: "match-run-scope-131", scopeVersion: 3,
		taskBuyerID: "task-buyer-131", taskSellerID: "task-seller-131",
		buyerItemID: "buyer-item-131", sellerItemID: "seller-item-131",
		buyerAccount: "10", sellerAccount: "11",
	}
	ctx := tenant.WithTenantID(context.Background(), fixture.tenantID)
	database := testutil.NewTestDB(t,
		&model.SystemUser{},
		&model.Customer{},
		&model.SupplyChainAgent{},
		&model.SupplyChainAccountBinding{},
		&model.SupplyChainMatchScopeAuthorization{},
		&model.SupplyChainMatchScopeAuditEvent{},
		&model.SupplyChainItem{},
		&model.SupplyChainItemRevision{},
		&model.SupplyChainItemEvidence{},
		&model.SupplyChainKnowledgeFact{},
		&model.SupplyChainProjectionEvent{},
		&model.SupplyChainTask{},
		&model.SupplyChainTaskItem{},
		&model.SupplyChainMatchPair{},
		&model.SupplyChainRecommendationContribution{},
		&model.SupplyChainNotificationEvent{},
		&model.SupplyChainNotificationRecipient{},
		&model.SupplyChainOutboxDelivery{},
		&model.SupplyChainEmployeeAction{},
		&model.SupplyChainTraceEvent{},
		&model.SupplyChainConfigAudit{},
		&model.SupplyChainAccountNotificationGroup{},
		&model.SupplyChainAccountGroupAssignment{},
		&model.SupplyChainAccountGroupSnapshot{},
		&model.SupplyChainAccountGroupAudit{},
	)
	if err := migrations.NewSupplyChainMigration(database).Up(ctx); err != nil {
		t.Fatalf("apply supply-chain migration: %v", err)
	}
	if err := migrations.NewSupplyChainAccountGroupsMigration(database).Up(ctx); err != nil {
		t.Fatalf("apply supply-chain account-group migration: %v", err)
	}
	group := model.SupplyChainAccountNotificationGroup{TenantID: fixture.tenantID, GroupID: fixture.groupID, Version: fixture.groupVersion, CreatedBy: 7}
	if err := database.WithContext(ctx).Create(&group).Error; err != nil {
		t.Fatal(err)
	}
	agent := model.SupplyChainAgent{TenantID: fixture.tenantID, Name: "match-run-agent-131", Status: model.SupplyChainStatusActive, Version: 1}
	if err := database.WithContext(ctx).Create(&agent).Error; err != nil {
		t.Fatal(err)
	}
	accounts := []string{"10", "11", "12"}
	for _, accountID := range accounts {
		binding := model.SupplyChainAccountBinding{
			TenantID: fixture.tenantID, ChannelAccountID: accountID, AgentID: agent.ID,
			AccountGroupID: fixture.groupID, AccountGroupVersion: fixture.groupVersion, Enabled: true, Version: 1,
		}
		if err := database.WithContext(ctx).Create(&binding).Error; err != nil {
			t.Fatal(err)
		}
		assignment := model.SupplyChainAccountGroupAssignment{
			TenantID: fixture.tenantID, ChannelAccountID: accountID, GroupID: fixture.groupID, GroupVersion: fixture.groupVersion,
		}
		if err := database.WithContext(ctx).Create(&assignment).Error; err != nil {
			t.Fatal(err)
		}
	}
	effective := fixture.now.Add(-time.Hour)
	expires := fixture.now.Add(time.Hour)
	scope := model.SupplyChainMatchScopeAuthorization{
		ID: fixture.scopeID, TenantID: fixture.tenantID, GrantedByUserID: 7,
		GrantedToGroupID: fixture.groupID, GroupVersion: fixture.groupVersion,
		AccountIDsJSON: `["10","11","12"]`, Version: fixture.scopeVersion,
		Status: model.SupplyChainStatusActive, EffectiveAt: &effective, ExpiresAt: &expires,
	}
	if err := database.WithContext(ctx).Create(&scope).Error; err != nil {
		t.Fatal(err)
	}
	for _, customer := range []model.Customer{
		{TenantID: fixture.tenantID, ID: "customer-buyer-131", UnifiedID: "match-run:buyer:131", Name: "买方客户", SourceAccountID: fixture.buyerAccount},
		{TenantID: fixture.tenantID, ID: "customer-seller-131", UnifiedID: "match-run:seller:131", Name: "卖方客户", SourceAccountID: fixture.sellerAccount},
	} {
		if err := database.WithContext(ctx).Create(&customer).Error; err != nil {
			t.Fatal(err)
		}
	}
	buyer := model.SupplyChainItem{
		ID: fixture.buyerItemID, TenantID: fixture.tenantID, CustomerID: "customer-buyer-131",
		Role: model.SupplyChainRoleBuyer, SourceAccountID: fixture.buyerAccount, PrincipalType: "self",
		Status: model.SupplyChainStatusActive, CurrentRevision: 1,
	}
	seller := model.SupplyChainItem{
		ID: fixture.sellerItemID, TenantID: fixture.tenantID, CustomerID: "customer-seller-131",
		Role: model.SupplyChainRoleSeller, SourceAccountID: fixture.sellerAccount, PrincipalType: "self",
		Status: model.SupplyChainStatusActive, CurrentRevision: 1,
	}
	if err := database.WithContext(ctx).Create(&buyer).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Create(&seller).Error; err != nil {
		t.Fatal(err)
	}
	quantity, location, price, timeWindow := supplyChainMatchRunTestBuyerJSON()
	buyerRevision := model.SupplyChainItemRevision{
		TenantID: fixture.tenantID, ItemID: fixture.buyerItemID, Revision: 1,
		Title: "buyer demand", ProductServiceType: "抖音信息流投放", Description: "synthetic buyer",
		SpecificationsJSON: `{}`, QuantityDeliveryJSON: quantity, LocationRemoteJSON: location,
		PriceJSON: price, TimeWindowJSON: timeWindow, ConstraintsJSON: `{}`,
	}
	quantity, location, price, timeWindow = supplyChainMatchRunTestSellerJSON()
	sellerRevision := model.SupplyChainItemRevision{
		TenantID: fixture.tenantID, ItemID: fixture.sellerItemID, Revision: 1,
		Title: "seller resource", ProductServiceType: "抖音信息流投放", Description: "synthetic seller",
		SpecificationsJSON: `{}`, QuantityDeliveryJSON: quantity, LocationRemoteJSON: location,
		PriceJSON: price, TimeWindowJSON: timeWindow, ConstraintsJSON: `{}`,
	}
	if err := database.WithContext(ctx).Create(&buyerRevision).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Create(&sellerRevision).Error; err != nil {
		t.Fatal(err)
	}
	evidenceRows := []model.SupplyChainItemEvidence{
		{
			ID: "evidence-buyer-131", TenantID: fixture.tenantID, ItemID: fixture.buyerItemID, ItemRevision: 1,
			SourceType: "system_message", ChannelAccountID: fixture.buyerAccount, ConversationID: "conversation-buyer-131",
			SystemMessageID: 501, ExternalEventID: "hub:501", AuthorID: "customer-buyer-131",
			SupportedField: "title", QuoteReference: "synthetic buyer", ContentHash: "hash-buyer-131", OccurredAt: fixture.now,
		},
		{
			ID: "evidence-seller-131", TenantID: fixture.tenantID, ItemID: fixture.sellerItemID, ItemRevision: 1,
			SourceType: "system_message", ChannelAccountID: fixture.sellerAccount, ConversationID: "conversation-seller-131",
			SystemMessageID: 502, ExternalEventID: "hub:502", AuthorID: "customer-seller-131",
			SupportedField: "title", QuoteReference: "synthetic seller", ContentHash: "hash-seller-131", OccurredAt: fixture.now,
		},
	}
	if err := database.WithContext(ctx).Create(&evidenceRows).Error; err != nil {
		t.Fatal(err)
	}
	tasks := []model.SupplyChainTask{
		{
			ID: fixture.taskBuyerID, TenantID: fixture.tenantID, EventID: "event-buyer-131", SystemMessageID: 501,
			ChannelAccountID: fixture.buyerAccount, AgentID: agent.ID, ConfigurationVersion: 1,
			AuthorizationID: fixture.scopeID, AuthorizationVersion: fixture.scopeVersion,
			AccountGroupID: fixture.groupID, AccountGroupVersion: fixture.groupVersion, Status: model.SupplyChainStatusRunning,
		},
		{
			ID: fixture.taskSellerID, TenantID: fixture.tenantID, EventID: "event-seller-131", SystemMessageID: 502,
			ChannelAccountID: fixture.sellerAccount, AgentID: agent.ID, ConfigurationVersion: 1,
			AuthorizationID: fixture.scopeID, AuthorizationVersion: fixture.scopeVersion,
			AccountGroupID: fixture.groupID, AccountGroupVersion: fixture.groupVersion, Status: model.SupplyChainStatusRunning,
		},
	}
	if err := database.WithContext(ctx).Create(&tasks).Error; err != nil {
		t.Fatal(err)
	}
	taskItems := []model.SupplyChainTaskItem{
		{TenantID: fixture.tenantID, TaskID: fixture.taskBuyerID, Ordinal: 1, ItemID: fixture.buyerItemID},
		{TenantID: fixture.tenantID, TaskID: fixture.taskSellerID, Ordinal: 1, ItemID: fixture.sellerItemID},
	}
	if err := database.WithContext(ctx).Create(&taskItems).Error; err != nil {
		t.Fatal(err)
	}
	return database, repository.NewSupplyChainMatchRunRepositoryWithDB(database), ctx, fixture
}

func TestSupplyChainMatchRunService_PersistsBidirectionalPairIdempotentlyAndInvalidatesOnRevoke(t *testing.T) {
	database, matchRepository, ctx, fixture := newSupplyChainMatchRunFixture(t)
	scopeVerifier := service.NewSupplyChainPersistedMatchScopeVerifier(
		supplyChainMatchRunScopeReader{database: database},
		func() time.Time { return fixture.now },
	)
	allowAuthorizer := supplyChainMatchRunAllowAuthorizer{}
	runtimeService := service.NewSupplyChainMatchRuntimeService(
		matchRepository, matchRepository, scopeVerifier, allowAuthorizer,
		func() time.Time { return fixture.now },
	)

	buyerResult, err := runtimeService.RunTaskMatch(ctx, fixture.tenantID, fixture.taskBuyerID)
	if err != nil {
		t.Fatalf("run buyer match task: %v", err)
	}
	if buyerResult.Status != service.SupplyChainMatchRunStatusMatched || len(buyerResult.Pairs) != 1 ||
		buyerResult.Pairs[0].PairStatus != "pending" || buyerResult.Pairs[0].FitClass != "exact" ||
		!buyerResult.Pairs[0].Created || buyerResult.Pairs[0].ContributionCreated != 0 {
		t.Fatalf("unexpected buyer match result: %+v", buyerResult)
	}
	identity, err := service.NormalizeSupplyChainPairIdentity(
		service.SupplyChainPairItemIdentity{TenantID: fixture.tenantID, ItemID: fixture.buyerItemID, Role: model.SupplyChainRoleBuyer, Revision: 1},
		service.SupplyChainPairItemIdentity{TenantID: fixture.tenantID, ItemID: fixture.sellerItemID, Role: model.SupplyChainRoleSeller, Revision: 1},
	)
	if err != nil {
		t.Fatal(err)
	}
	if buyerResult.Pairs[0].PairID != identity.ID {
		t.Fatalf("pair ID must be canonical: got %q want %q", buyerResult.Pairs[0].PairID, identity.ID)
	}
	var pair model.SupplyChainMatchPair
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, identity.ID).First(&pair).Error; err != nil {
		t.Fatal(err)
	}
	if pair.Status != "pending" || pair.MatchScopeID == nil || *pair.MatchScopeID != fixture.scopeID ||
		pair.MatchScopeVersion == nil || *pair.MatchScopeVersion != fixture.scopeVersion ||
		pair.BuyerItemID != fixture.buyerItemID || pair.SellerItemID != fixture.sellerItemID {
		t.Fatalf("canonical pair state wrong: %+v", pair)
	}
	assertSupplyChainMatchRunRowCounts(t, ctx, database, fixture.tenantID, 1, 0, 0, 0, 0)

	sellerResult, err := runtimeService.RunTaskMatch(ctx, fixture.tenantID, fixture.taskSellerID)
	if err != nil {
		t.Fatalf("run seller match task: %v", err)
	}
	if sellerResult.Status != service.SupplyChainMatchRunStatusMatched || len(sellerResult.Pairs) != 1 ||
		sellerResult.Pairs[0].PairID != identity.ID || sellerResult.Pairs[0].Created || !sellerResult.Pairs[0].Updated ||
		sellerResult.Pairs[0].ContributionCreated != 0 {
		t.Fatalf("reverse direction must update same pair without new contributions: %+v", sellerResult)
	}
	assertSupplyChainMatchRunRowCounts(t, ctx, database, fixture.tenantID, 1, 0, 0, 0, 0)

	if err := database.WithContext(ctx).Create(&model.SupplyChainItemRevision{
		TenantID: fixture.tenantID, ItemID: fixture.sellerItemID, Revision: 2,
		Title: "seller resource revised", ProductServiceType: "抖音信息流投放", Description: "synthetic seller revised",
		SpecificationsJSON: `{}`, QuantityDeliveryJSON: `{"min_quantity":"1","max_quantity":"1"}`,
		LocationRemoteJSON: `{"location":"上海","delivery_mode":"onsite_only"}`,
		PriceJSON:          `{"status":"quoted","min_amount":"7000","max_amount":"7000","currency":"CNY","unit":"项目","billing_basis":"服务费"}`,
		TimeWindowJSON:     `{"start":"2026-12-20T00:00:00Z","end":"2026-12-27T00:00:00Z"}`,
		ConstraintsJSON:    `{}`,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Create(&model.SupplyChainItemEvidence{
		ID: "evidence-seller-131-revision-2", TenantID: fixture.tenantID, ItemID: fixture.sellerItemID, ItemRevision: 2,
		SourceType: "system_message", ChannelAccountID: fixture.sellerAccount, ConversationID: "conversation-seller-131",
		SystemMessageID: 503, ExternalEventID: "hub:503", AuthorID: "customer-seller-131",
		SupportedField: "title", QuoteReference: "synthetic seller revised", ContentHash: "hash-seller-131-r2", OccurredAt: fixture.now,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Model(&model.SupplyChainItem{}).
		Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.sellerItemID).
		Update("current_revision", 2).Error; err != nil {
		t.Fatal(err)
	}
	revisedResult, err := runtimeService.RunTaskMatch(ctx, fixture.tenantID, fixture.taskBuyerID)
	if err != nil {
		t.Fatalf("run match after revision: %v", err)
	}
	if revisedResult.Status != service.SupplyChainMatchRunStatusMatched || len(revisedResult.Pairs) != 1 ||
		revisedResult.Pairs[0].PairID == identity.ID || revisedResult.Pairs[0].SellerRevision != 2 {
		t.Fatalf("substantive revision must produce new canonical pair: %+v", revisedResult)
	}
	var oldPair model.SupplyChainMatchPair
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, identity.ID).First(&oldPair).Error; err != nil {
		t.Fatal(err)
	}
	if oldPair.Status != "invalidated" || oldPair.InvalidatedAt == nil {
		t.Fatalf("old revision pair must become unpublishable: %+v", oldPair)
	}
	assertSupplyChainMatchRunRowCounts(t, ctx, database, fixture.tenantID, 2, 0, 0, 0, 0)

	if err := database.WithContext(ctx).Model(&model.SupplyChainMatchScopeAuthorization{}).
		Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.scopeID).
		Updates(map[string]any{"status": model.SupplyChainStatusRevoked, "version": fixture.scopeVersion + 1}).Error; err != nil {
		t.Fatal(err)
	}
	revokedResult, err := runtimeService.RunTaskMatch(ctx, fixture.tenantID, fixture.taskBuyerID)
	if err != nil {
		t.Fatalf("run match after revocation: %v", err)
	}
	if revokedResult.Status != service.SupplyChainMatchRunStatusPermissionDenied || revokedResult.FailureCode != service.SupplyChainMatchRunFailureScopeDenied {
		t.Fatalf("revoked scope must deny matching, got %+v", revokedResult)
	}
	var pairs []model.SupplyChainMatchPair
	if err := database.WithContext(ctx).Where("tenant_id = ?", fixture.tenantID).Find(&pairs).Error; err != nil {
		t.Fatal(err)
	}
	if len(pairs) != 2 {
		t.Fatalf("expected two historical pairs, got %+v", pairs)
	}
	for _, storedPair := range pairs {
		if storedPair.Status != "invalidated" || storedPair.InvalidatedAt == nil {
			t.Fatalf("revocation must invalidate all pairs: %+v", storedPair)
		}
	}
	assertSupplyChainMatchRunRowCounts(t, ctx, database, fixture.tenantID, 2, 0, 0, 0, 0)
}

func TestSupplyChainMatchRunRepository_RecallCoversAllAuthorizedPages(t *testing.T) {
	database, matchRepository, ctx, fixture := newSupplyChainMatchRunFixture(t)
	if err := database.WithContext(ctx).Create(&model.Customer{
		TenantID: fixture.tenantID, ID: "customer-paging-131", UnifiedID: "match-run:paging:131", Name: "分页客户", SourceAccountID: "11",
	}).Error; err != nil {
		t.Fatal(err)
	}
	expected := []string{fixture.sellerItemID}
	for index, accountID := range []string{"11", "12", "11", "12", "11"} {
		itemID := "seller-paging-" + string(rune('a'+index)) + "-131"
		item := model.SupplyChainItem{
			ID: itemID, TenantID: fixture.tenantID, CustomerID: "customer-paging-131",
			Role: model.SupplyChainRoleSeller, SourceAccountID: accountID, PrincipalType: "self",
			Status: model.SupplyChainStatusActive, CurrentRevision: 1,
		}
		if err := database.WithContext(ctx).Create(&item).Error; err != nil {
			t.Fatal(err)
		}
		expected = append(expected, itemID)
	}
	excluded := []model.SupplyChainItem{
		{ID: "seller-paging-unauthorized-131", TenantID: fixture.tenantID, CustomerID: "customer-paging-131", Role: model.SupplyChainRoleSeller, SourceAccountID: "99", PrincipalType: "self", Status: model.SupplyChainStatusActive, CurrentRevision: 1},
		{ID: "seller-paging-paused-131", TenantID: fixture.tenantID, CustomerID: "customer-paging-131", Role: model.SupplyChainRoleSeller, SourceAccountID: "11", PrincipalType: "self", Status: "paused", CurrentRevision: 1},
		{ID: "buyer-paging-extra-131", TenantID: fixture.tenantID, CustomerID: "customer-paging-131", Role: model.SupplyChainRoleBuyer, SourceAccountID: "11", PrincipalType: "self", Status: model.SupplyChainStatusActive, CurrentRevision: 1},
	}
	if err := database.WithContext(ctx).Create(&excluded).Error; err != nil {
		t.Fatal(err)
	}
	foreign := model.SupplyChainItem{
		ID: "seller-paging-foreign-131", TenantID: fixture.tenantID + 1, CustomerID: "customer-paging-131",
		Role: model.SupplyChainRoleSeller, SourceAccountID: "11", PrincipalType: "self",
		Status: model.SupplyChainStatusActive, CurrentRevision: 1,
	}
	if err := database.WithContext(tenant.WithTenantID(context.Background(), fixture.tenantID+1)).Create(&foreign).Error; err != nil {
		t.Fatal(err)
	}
	sort.Strings(expected)
	collected := make([]string, 0, len(expected))
	cursor := ""
	pages := 0
	for {
		page, err := matchRepository.RecallSupplyChainMatchCandidates(ctx, repository.SupplyChainMatchRunRecallRequest{
			TenantID: fixture.tenantID, TriggerItemID: fixture.buyerItemID,
			TriggerRole: model.SupplyChainRoleBuyer, TargetRole: model.SupplyChainRoleSeller,
			AuthorizedAccountIDs: []string{"11", "12"}, Cursor: cursor, Limit: 2,
		})
		if err != nil {
			t.Fatalf("recall candidates: %v", err)
		}
		pages++
		for _, candidate := range page.Candidates {
			collected = append(collected, candidate.ItemID)
			if candidate.Revision != 1 || candidate.Role != model.SupplyChainRoleSeller || candidate.TenantID != fixture.tenantID {
				t.Fatalf("unexpected recalled candidate: %+v", candidate)
			}
		}
		if !page.HasMore {
			if page.NextCursor != "" {
				t.Fatalf("final page must not carry next cursor: %+v", page)
			}
			break
		}
		if page.NextCursor == "" || page.NextCursor == cursor || pages > 10 {
			t.Fatalf("pagination cursor invalid: page=%d cursor=%q next=%q", pages, cursor, page.NextCursor)
		}
		cursor = page.NextCursor
	}
	if pages != 3 || len(collected) != len(expected) {
		t.Fatalf("paging incomplete pages=%d collected=%v expected=%v", pages, collected, expected)
	}
	for index := range expected {
		if collected[index] != expected[index] {
			t.Fatalf("recall order or coverage wrong: got %v want %v", collected, expected)
		}
	}
}

func TestSupplyChainMatchRunRepository_RejectsInvalidPairAndRevokedScope(t *testing.T) {
	database, matchRepository, ctx, fixture := newSupplyChainMatchRunFixture(t)
	identity, err := service.NormalizeSupplyChainPairIdentity(
		service.SupplyChainPairItemIdentity{TenantID: fixture.tenantID, ItemID: fixture.buyerItemID, Role: model.SupplyChainRoleBuyer, Revision: 1},
		service.SupplyChainPairItemIdentity{TenantID: fixture.tenantID, ItemID: fixture.sellerItemID, Role: model.SupplyChainRoleSeller, Revision: 1},
	)
	if err != nil {
		t.Fatal(err)
	}
	baseWrite := repository.SupplyChainMatchRunWrite{
		TenantID: fixture.tenantID, TaskID: fixture.taskBuyerID,
		ScopeID: fixture.scopeID, ScopeVersion: fixture.scopeVersion,
		GroupID: fixture.groupID, GroupVersion: fixture.groupVersion, Now: fixture.now,
		Pairs: []repository.SupplyChainMatchPairWrite{{
			PairID: identity.ID, BuyerItemID: fixture.buyerItemID, BuyerRevision: 1,
			SellerItemID: fixture.sellerItemID, SellerRevision: 1,
			BuyerCustomerID: "customer-buyer-131", SellerCustomerID: "customer-seller-131",
			MatchScopeID: fixture.scopeID, MatchScopeVersion: fixture.scopeVersion,
			FitClass: "exact", QualificationJSON: `{"classification":"qualified"}`, PriceReason: "comparable",
		}},
	}
	invalidWrite := baseWrite
	invalidWrite.Pairs = append([]repository.SupplyChainMatchPairWrite(nil), baseWrite.Pairs...)
	invalidWrite.Pairs[0].PairID = "fabricated-pair-id"
	if _, err := matchRepository.PersistSupplyChainMatchRun(ctx, invalidWrite); !errors.Is(err, repository.ErrSupplyChainMatchRunInvalid) {
		t.Fatalf("non-canonical pair ID must be invalid, got %v", err)
	}
	assertSupplyChainMatchRunRowCounts(t, ctx, database, fixture.tenantID, 0, 0, 0, 0, 0)

	if err := database.WithContext(ctx).Model(&model.SupplyChainMatchScopeAuthorization{}).
		Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.scopeID).
		Updates(map[string]any{"status": model.SupplyChainStatusRevoked, "version": fixture.scopeVersion + 1}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := matchRepository.PersistSupplyChainMatchRun(ctx, baseWrite); !errors.Is(err, repository.ErrSupplyChainMatchRunAuthorizationDenied) &&
		!errors.Is(err, repository.ErrSupplyChainMatchRunConflict) {
		t.Fatalf("revoked scope must reject persistence, got %v", err)
	}
	assertSupplyChainMatchRunRowCounts(t, ctx, database, fixture.tenantID, 0, 0, 0, 0, 0)
}

func TestSupplyChainMatchRunRepository_VisibleRevisionSemantics(t *testing.T) {
	database, matchRepository, ctx, fixture := newSupplyChainMatchRunFixture(t)
	setVisible := func(itemID string, current, substantive uint) {
		t.Helper()
		if err := database.WithContext(ctx).Model(&model.SupplyChainItem{}).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, itemID).
			Updates(map[string]any{"current_revision": current, "substantive_revision": substantive}).Error; err != nil {
			t.Fatal(err)
		}
	}
	createRevision := func(itemID string, revision uint, title string) {
		t.Helper()
		quantity, location, price, timeWindow := supplyChainMatchRunTestBuyerJSON()
		if itemID == fixture.sellerItemID {
			quantity, location, price, timeWindow = supplyChainMatchRunTestSellerJSON()
		}
		row := model.SupplyChainItemRevision{
			TenantID: fixture.tenantID, ItemID: itemID, Revision: revision,
			Title: title, ProductServiceType: "抖音信息流投放", Description: title,
			SpecificationsJSON: `{}`, QuantityDeliveryJSON: quantity, LocationRemoteJSON: location,
			PriceJSON: price, TimeWindowJSON: timeWindow, ConstraintsJSON: `{}`,
		}
		if err := database.WithContext(ctx).Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	createEvidence := func(id, itemID string, revision uint, accountID string) {
		t.Helper()
		row := model.SupplyChainItemEvidence{
			ID: id, TenantID: fixture.tenantID, ItemID: itemID, ItemRevision: revision,
			SourceType: "system_message", ChannelAccountID: accountID, ConversationID: "conversation-" + itemID,
			SystemMessageID: uint64(600 + revision), ExternalEventID: "hub:600", AuthorID: "customer-" + itemID,
			SupportedField: "title", QuoteReference: id, ContentHash: "hash-" + id, OccurredAt: fixture.now,
		}
		if err := database.WithContext(ctx).Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	setVisible(fixture.buyerItemID, 2, 1)
	setVisible(fixture.sellerItemID, 2, 1)
	createRevision(fixture.buyerItemID, 2, "buyer demand rev2")
	createRevision(fixture.sellerItemID, 2, "seller resource rev2")
	createEvidence("evidence-buyer-131-r2", fixture.buyerItemID, 2, fixture.buyerAccount)
	createEvidence("evidence-seller-131-r2", fixture.sellerItemID, 2, fixture.sellerAccount)

	storedBuyer, err := matchRepository.LoadSupplyChainMatchStoredItem(ctx, fixture.tenantID, fixture.buyerItemID)
	if err != nil {
		t.Fatal(err)
	}
	if storedBuyer.Revision.Revision != 1 || len(storedBuyer.Evidence) != 1 ||
		storedBuyer.Evidence[0].ID != "evidence-buyer-131" || storedBuyer.Evidence[0].ItemRevision != 1 {
		t.Fatalf("stored item must load visible revision one, got revision=%d evidence=%+v", storedBuyer.Revision.Revision, storedBuyer.Evidence)
	}

	recallPage, err := matchRepository.RecallSupplyChainMatchCandidates(ctx, repository.SupplyChainMatchRunRecallRequest{
		TenantID: fixture.tenantID, TriggerItemID: fixture.buyerItemID,
		TriggerRole: model.SupplyChainRoleBuyer, TargetRole: model.SupplyChainRoleSeller,
		AuthorizedAccountIDs: []string{fixture.sellerAccount}, Limit: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	recalledSeller := false
	for _, candidate := range recallPage.Candidates {
		if candidate.ItemID != fixture.sellerItemID {
			continue
		}
		recalledSeller = true
		if candidate.Revision != 1 {
			t.Fatalf("recall candidate must expose visible revision one, got %+v", candidate)
		}
	}
	if !recalledSeller {
		t.Fatalf("expected seller candidate in recall page: %+v", recallPage)
	}

	pairID := func(buyerRevision, sellerRevision uint) string {
		t.Helper()
		identity, identityErr := service.NormalizeSupplyChainPairIdentity(
			service.SupplyChainPairItemIdentity{TenantID: fixture.tenantID, ItemID: fixture.buyerItemID, Role: model.SupplyChainRoleBuyer, Revision: int64(buyerRevision)},
			service.SupplyChainPairItemIdentity{TenantID: fixture.tenantID, ItemID: fixture.sellerItemID, Role: model.SupplyChainRoleSeller, Revision: int64(sellerRevision)},
		)
		if identityErr != nil {
			t.Fatal(identityErr)
		}
		return identity.ID
	}
	writePair := func(buyerRevision, sellerRevision uint) repository.SupplyChainMatchRunWrite {
		return repository.SupplyChainMatchRunWrite{
			TenantID: fixture.tenantID, TaskID: fixture.taskBuyerID,
			ScopeID: fixture.scopeID, ScopeVersion: fixture.scopeVersion,
			GroupID: fixture.groupID, GroupVersion: fixture.groupVersion, Now: fixture.now,
			Pairs: []repository.SupplyChainMatchPairWrite{{
				PairID:      pairID(buyerRevision, sellerRevision),
				BuyerItemID: fixture.buyerItemID, BuyerRevision: buyerRevision,
				SellerItemID: fixture.sellerItemID, SellerRevision: sellerRevision,
				BuyerCustomerID: "customer-buyer-131", SellerCustomerID: "customer-seller-131",
				MatchScopeID: fixture.scopeID, MatchScopeVersion: fixture.scopeVersion,
				FitClass: "exact", QualificationJSON: `{"classification":"qualified"}`, PriceReason: "comparable",
			}},
		}
	}

	if _, err := matchRepository.PersistSupplyChainMatchRun(ctx, writePair(2, 1)); !errors.Is(err, repository.ErrSupplyChainMatchRunConflict) {
		t.Fatalf("pair pinned to non-visible current revision must conflict, got %v", err)
	}
	if _, err := matchRepository.PersistSupplyChainMatchRun(ctx, writePair(1, 1)); err != nil {
		t.Fatalf("pair pinned to visible revision must persist: %v", err)
	}
	oldPairID := pairID(1, 1)

	setVisible(fixture.buyerItemID, 3, 3)
	createRevision(fixture.buyerItemID, 3, "buyer demand rev3")
	createEvidence("evidence-buyer-131-r3", fixture.buyerItemID, 3, fixture.buyerAccount)
	newPairID := pairID(3, 1)
	newWrite := writePair(3, 1)
	if _, err := matchRepository.PersistSupplyChainMatchRun(ctx, newWrite); err != nil {
		t.Fatalf("substantive revision pair must persist: %v", err)
	}
	var oldPair model.SupplyChainMatchPair
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, oldPairID).First(&oldPair).Error; err != nil {
		t.Fatal(err)
	}
	if oldPair.Status != "invalidated" || oldPair.InvalidatedAt == nil {
		t.Fatalf("old visible pair must be invalidated after substantive revision, got %+v", oldPair)
	}
	var newPair model.SupplyChainMatchPair
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, newPairID).First(&newPair).Error; err != nil {
		t.Fatal(err)
	}
	if newPair.Status != "pending" || newPair.BuyerRevision != 3 || newPair.SellerRevision != 1 {
		t.Fatalf("new substantive pair state wrong: %+v", newPair)
	}
}

func assertSupplyChainMatchRunRowCounts(t *testing.T, ctx context.Context, database *gorm.DB, tenantID uint, pairs, contributions, notifications, recipients, outboxes int64) {
	t.Helper()
	checks := []struct {
		name  string
		model any
		want  int64
	}{
		{name: "pairs", model: &model.SupplyChainMatchPair{}, want: pairs},
		{name: "contributions", model: &model.SupplyChainRecommendationContribution{}, want: contributions},
		{name: "notifications", model: &model.SupplyChainNotificationEvent{}, want: notifications},
		{name: "recipients", model: &model.SupplyChainNotificationRecipient{}, want: recipients},
		{name: "outboxes", model: &model.SupplyChainOutboxDelivery{}, want: outboxes},
	}
	for _, check := range checks {
		var count int64
		if err := database.WithContext(ctx).Model(check.model).Where("tenant_id = ?", tenantID).Count(&count).Error; err != nil {
			t.Fatal(err)
		}
		if count != check.want {
			t.Fatalf("%s count=%d want=%d", check.name, count, check.want)
		}
	}
}

func TestSupplyChainMatchRunRepository_RecallCanonicalizesMergedAndExcludesDeletedCustomers(t *testing.T) {
	database, matchRepository, ctx, fixture := newSupplyChainMatchRunFixture(t)
	create := func(row any) {
		t.Helper()
		if err := database.WithContext(ctx).Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	create(&model.Customer{TenantID: fixture.tenantID, ID: "recall-primary-131", UnifiedID: "recall:primary:131", Name: "召回主客户", SourceAccountID: "11"})
	create(&model.Customer{TenantID: fixture.tenantID, ID: "recall-secondary-131", UnifiedID: "recall:secondary:131", Name: "召回副客户", SourceAccountID: "11", MergedIntoID: "recall-primary-131"})
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, "recall-secondary-131").Delete(&model.Customer{}).Error; err != nil {
		t.Fatal(err)
	}
	create(&model.Customer{TenantID: fixture.tenantID, ID: "recall-deleted-131", UnifiedID: "recall:deleted:131", Name: "召回已删除", SourceAccountID: "11"})
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, "recall-deleted-131").Delete(&model.Customer{}).Error; err != nil {
		t.Fatal(err)
	}
	create(&model.SupplyChainItem{ID: "recall-item-merged", TenantID: fixture.tenantID, CustomerID: "recall-secondary-131", Role: model.SupplyChainRoleSeller, SourceAccountID: "11", Status: model.SupplyChainStatusActive, CurrentRevision: 1})
	create(&model.SupplyChainItem{ID: "recall-item-deleted", TenantID: fixture.tenantID, CustomerID: "recall-deleted-131", Role: model.SupplyChainRoleSeller, SourceAccountID: "11", Status: model.SupplyChainStatusActive, CurrentRevision: 1})
	page, err := matchRepository.RecallSupplyChainMatchCandidates(ctx, repository.SupplyChainMatchRunRecallRequest{
		TenantID: fixture.tenantID, TriggerItemID: fixture.buyerItemID,
		TriggerRole: model.SupplyChainRoleBuyer, TargetRole: model.SupplyChainRoleSeller,
		AuthorizedAccountIDs: []string{"11", "12"}, Limit: 10,
	})
	if err != nil {
		t.Fatalf("recall candidates: %v", err)
	}
	foundMerged := false
	for _, candidate := range page.Candidates {
		if candidate.ItemID == "recall-item-deleted" {
			t.Fatalf("deleted customer item must be excluded from recall: %+v", candidate)
		}
		if candidate.ItemID == "recall-item-merged" {
			foundMerged = true
			if candidate.CustomerID != "recall-primary-131" {
				t.Fatalf("merged recall candidate must use canonical customer, got %+v", candidate)
			}
		}
	}
	if !foundMerged {
		t.Fatalf("merged customer item must remain recallable: %+v", page.Candidates)
	}
}
