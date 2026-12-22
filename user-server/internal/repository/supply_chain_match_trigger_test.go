package repository_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"hivemtk-user/internal/migration/migrations"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

func newSupplyChainTriggerTestDatabase(t *testing.T) *gorm.DB {
	t.Helper()
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(previousMode)
	})
	database := testutil.NewTestDB(t,
		&model.MessageHub{},
		&model.Channel{},
		&model.ChannelAccount{},
		&model.Customer{},
		&model.SupplyChainAgent{},
		&model.SupplyChainAccountBinding{},
		&model.SupplyChainAccountNotificationGroup{},
		&model.SupplyChainAccountGroupAssignment{},
		&model.SupplyChainAccountGroupSnapshot{},
		&model.SupplyChainAccountGroupAudit{},
		&model.SupplyChainMatchScopeAuthorization{},
		&model.SupplyChainMatchScopeAuditEvent{},
		&model.SupplyChainTask{},
		&model.SupplyChainTaskItem{},
		&model.SupplyChainMatchItemTrigger{},
		&model.SupplyChainMatchPair{},
		&model.SupplyChainItem{},
		&model.SupplyChainItemRevision{},
		&model.SupplyChainItemEvidence{},
		&model.SupplyChainKnowledgeFact{},
		&model.SupplyChainProjectionEvent{},
	)
	systemCtx := tenant.WithSystemScope(context.Background())
	if err := migrations.NewSupplyChainMigration(database).Up(systemCtx); err != nil {
		t.Fatal(err)
	}
	if err := migrations.NewSupplyChainAccountGroupsMigration(database).Up(systemCtx); err != nil {
		t.Fatal(err)
	}
	if err := migrations.NewSupplyChainMatchItemTriggersMigration(database).Up(systemCtx); err != nil {
		t.Fatal(err)
	}
	return database
}

func TestSupplyChainMatchItemTriggerRepositoryManualWritesResetTrigger(t *testing.T) {
	database := newSupplyChainTriggerTestDatabase(t)
	tenantID := uint(91)
	ctx := tenant.WithTenantID(context.Background(), tenantID)
	itemRepository := repository.NewSupplyChainItemRepositoryWithDB(database)
	triggerRepository := repository.NewSupplyChainMatchRunRepositoryWithDB(database)

	write := supplyChainManualItemWrite()
	write.Status = model.SupplyChainStatusActive
	write.TimeWindow = ""
	item, err := itemRepository.CreateManualSupplyChainItem(ctx, tenantID, write)
	if err != nil {
		t.Fatal(err)
	}
	if item.PrincipalType != "self" {
		t.Fatalf("manual item principal type = %q, want self", item.PrincipalType)
	}
	loadTrigger := func() model.SupplyChainMatchItemTrigger {
		t.Helper()
		var trigger model.SupplyChainMatchItemTrigger
		if err := database.WithContext(ctx).Where("tenant_id = ? AND item_id = ?", tenantID, item.ID).First(&trigger).Error; err != nil {
			t.Fatal(err)
		}
		return trigger
	}
	trigger := loadTrigger()
	if trigger.Status != model.SupplyChainMatchItemTriggerStatusPending || trigger.ItemRevision != 1 ||
		trigger.Attempts != 0 || trigger.FailureCode != "" || trigger.NextRetryAt != nil {
		t.Fatalf("created manual item must schedule pending trigger: %+v", trigger)
	}
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	claimed, err := triggerRepository.ClaimDueSupplyChainMatchItemTriggers(ctx, tenantID, 10, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(claimed) != 1 || claimed[0].ItemID != item.ID || claimed[0].Attempts != 1 || claimed[0].Status != model.SupplyChainMatchItemTriggerStatusRetryable {
		t.Fatalf("unexpected claimed trigger: %+v", claimed)
	}
	updated, err := triggerRepository.RecordSupplyChainMatchItemTriggerOutcome(
		ctx, tenantID, item.ID, 1, 1, model.SupplyChainMatchItemTriggerStatusRetryable, "binding_unavailable", now,
	)
	if err != nil || !updated {
		t.Fatalf("record retry outcome updated=%t err=%v", updated, err)
	}
	trigger = loadTrigger()
	if trigger.Status != model.SupplyChainMatchItemTriggerStatusRetryable || trigger.Attempts != 1 ||
		trigger.FailureCode != "binding_unavailable" || trigger.NextRetryAt == nil || !trigger.NextRetryAt.After(now) {
		t.Fatalf("unexpected retryable trigger state: %+v", trigger)
	}

	revisionWrite := supplyChainManualItemWrite()
	revisionWrite.ExpectedVersion = 1
	revisionWrite.Status = model.SupplyChainStatusActive
	revisionWrite.Title = "采购合成钢材修订"
	revisionWrite.Price = "1200"
	revisionWrite.TimeWindow = ""
	appended, err := itemRepository.AppendManualSupplyChainRevision(ctx, tenantID, item.ID, revisionWrite)
	if err != nil {
		t.Fatal(err)
	}
	if appended.CurrentRevision != 2 || appended.SubstantiveRevision != 2 {
		t.Fatalf("unexpected appended revision: %+v", appended)
	}
	trigger = loadTrigger()
	if trigger.ItemRevision != 2 || trigger.Status != model.SupplyChainMatchItemTriggerStatusPending ||
		trigger.Attempts != 0 || trigger.FailureCode != "" || trigger.NextRetryAt != nil {
		t.Fatalf("appended revision must reset trigger: %+v", trigger)
	}
	transitioned, err := itemRepository.TransitionSupplyChainItemStatus(ctx, tenantID, item.ID, "paused", "pause", "operator-7")
	if err != nil {
		t.Fatal(err)
	}
	if transitioned.CurrentRevision != 3 || transitioned.SubstantiveRevision != 2 {
		t.Fatalf("status transition must keep substantive revision: %+v", transitioned)
	}
	trigger = loadTrigger()
	if trigger.ItemRevision != 2 || trigger.Status != model.SupplyChainMatchItemTriggerStatusPending ||
		trigger.Attempts != 0 || trigger.FailureCode != "" || trigger.NextRetryAt != nil {
		t.Fatalf("status transition must reset trigger at visible revision: %+v", trigger)
	}
	var count int64
	if err := database.WithContext(ctx).Model(&model.SupplyChainMatchItemTrigger{}).
		Where("tenant_id = ? AND item_id = ?", tenantID, item.ID).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("trigger rows must be merged per item, got %d", count)
	}
}

func TestSupplyChainMatchItemTriggerRepositoryConcurrentClaimAndLease(t *testing.T) {
	database := newSupplyChainTriggerTestDatabase(t)
	tenantID := uint(92)
	ctx := tenant.WithTenantID(context.Background(), tenantID)
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	item := model.SupplyChainItem{
		ID: "trigger-concurrent-item", TenantID: tenantID, CustomerID: "trigger-concurrent-customer",
		Role: model.SupplyChainRoleBuyer, SourceAccountID: "9201", PrincipalType: "self",
		Status: model.SupplyChainStatusActive, CurrentRevision: 1, SubstantiveRevision: 1,
	}
	if err := database.WithContext(ctx).Create(&item).Error; err != nil {
		t.Fatal(err)
	}
	trigger := model.SupplyChainMatchItemTrigger{
		TenantID: tenantID, ItemID: item.ID, ItemRevision: 1,
		Status: model.SupplyChainMatchItemTriggerStatusPending,
	}
	if err := database.WithContext(ctx).Create(&trigger).Error; err != nil {
		t.Fatal(err)
	}
	triggerRepository := repository.NewSupplyChainMatchRunRepositoryWithDB(database)
	start := make(chan struct{})
	results := make(chan []model.SupplyChainMatchItemTrigger, 2)
	errs := make(chan error, 2)
	var wait sync.WaitGroup
	for range 2 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			<-start
			claimed, err := triggerRepository.ClaimDueSupplyChainMatchItemTriggers(ctx, tenantID, 10, now)
			results <- claimed
			errs <- err
		}()
	}
	close(start)
	wait.Wait()
	close(results)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	total := 0
	for claimed := range results {
		total += len(claimed)
	}
	if total != 1 {
		t.Fatalf("concurrent workers must claim the trigger exactly once, got %d", total)
	}
	claimedAgain, err := triggerRepository.ClaimDueSupplyChainMatchItemTriggers(ctx, tenantID, 10, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if len(claimedAgain) != 0 {
		t.Fatalf("leased trigger must not be claimed within lease: %+v", claimedAgain)
	}
	reclaimed, err := triggerRepository.ClaimDueSupplyChainMatchItemTriggers(ctx, tenantID, 10, now.Add(3*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if len(reclaimed) != 1 || reclaimed[0].Attempts != 2 {
		t.Fatalf("expired lease must allow reclaim with incremented attempts: %+v", reclaimed)
	}
	var stored model.SupplyChainMatchItemTrigger
	if err := database.WithContext(ctx).Where("tenant_id = ? AND item_id = ?", tenantID, item.ID).First(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Attempts != 2 || stored.Status != model.SupplyChainMatchItemTriggerStatusRetryable {
		t.Fatalf("unexpected claimed trigger row: %+v", stored)
	}
}

func TestSupplyChainMatchItemTriggerRepositoryBackoffExhaustionAndTokenGuard(t *testing.T) {
	database := newSupplyChainTriggerTestDatabase(t)
	tenantID := uint(93)
	ctx := tenant.WithTenantID(context.Background(), tenantID)
	triggerRepository := repository.NewSupplyChainMatchRunRepositoryWithDB(database)
	item := model.SupplyChainItem{
		ID: "trigger-backoff-item", TenantID: tenantID, CustomerID: "trigger-customer", Role: model.SupplyChainRoleBuyer,
		SourceAccountID: "9301", PrincipalType: "self", Status: model.SupplyChainStatusActive,
		CurrentRevision: 1, SubstantiveRevision: 1,
	}
	if err := database.WithContext(ctx).Create(&item).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Create(&model.SupplyChainMatchItemTrigger{
		TenantID: tenantID, ItemID: item.ID, ItemRevision: 1,
		Status: model.SupplyChainMatchItemTriggerStatusPending,
	}).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	for attempt := uint(1); attempt <= model.SupplyChainMatchItemTriggerMaxAttempts; attempt++ {
		claimed, err := triggerRepository.ClaimDueSupplyChainMatchItemTriggers(ctx, tenantID, 10, now)
		if err != nil {
			t.Fatal(err)
		}
		if len(claimed) != 1 || claimed[0].ItemID != "trigger-backoff-item" || claimed[0].Attempts != attempt {
			t.Fatalf("attempt %d claim mismatch: %+v", attempt, claimed)
		}
		updated, err := triggerRepository.RecordSupplyChainMatchItemTriggerOutcome(
			ctx, tenantID, claimed[0].ItemID, claimed[0].ItemRevision, claimed[0].Attempts,
			model.SupplyChainMatchItemTriggerStatusRetryable, "binding_unavailable", now,
		)
		if err != nil || !updated {
			t.Fatalf("attempt %d record updated=%t err=%v", attempt, updated, err)
		}
		var stored model.SupplyChainMatchItemTrigger
		if err := database.WithContext(ctx).Where("tenant_id = ? AND item_id = ?", tenantID, claimed[0].ItemID).First(&stored).Error; err != nil {
			t.Fatal(err)
		}
		if attempt < model.SupplyChainMatchItemTriggerMaxAttempts {
			if stored.Status != model.SupplyChainMatchItemTriggerStatusRetryable || stored.FailureCode != "binding_unavailable" ||
				stored.NextRetryAt == nil || stored.NextRetryAt.Equal(now) {
				t.Fatalf("attempt %d retryable state mismatch: %+v", attempt, stored)
			}
			beforeDue, err := triggerRepository.ClaimDueSupplyChainMatchItemTriggers(ctx, tenantID, 10, now)
			if err != nil {
				t.Fatal(err)
			}
			if len(beforeDue) != 0 {
				t.Fatalf("attempt %d must back off before retry deadline: %+v", attempt, beforeDue)
			}
			now = *stored.NextRetryAt
		} else {
			if stored.Status != model.SupplyChainMatchItemTriggerStatusExhausted || stored.NextRetryAt != nil ||
				stored.Attempts != model.SupplyChainMatchItemTriggerMaxAttempts || stored.FailureCode != "binding_unavailable" {
				t.Fatalf("max attempt must exhaust trigger: %+v", stored)
			}
		}
	}
	tokenNow := now.Add(time.Minute)
	tokenItem := model.SupplyChainItem{
		ID: "trigger-token-item", TenantID: tenantID, CustomerID: "trigger-customer", Role: model.SupplyChainRoleBuyer,
		SourceAccountID: "9301", PrincipalType: "self", Status: model.SupplyChainStatusActive,
		CurrentRevision: 1, SubstantiveRevision: 1,
	}
	if err := database.WithContext(ctx).Create(&tokenItem).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Create(&model.SupplyChainMatchItemTrigger{
		TenantID: tenantID, ItemID: tokenItem.ID, ItemRevision: 1,
		Status: model.SupplyChainMatchItemTriggerStatusPending,
	}).Error; err != nil {
		t.Fatal(err)
	}
	claimedToken, err := triggerRepository.ClaimDueSupplyChainMatchItemTriggers(ctx, tenantID, 10, tokenNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(claimedToken) != 1 || claimedToken[0].ItemID != "trigger-token-item" || claimedToken[0].Attempts != 1 {
		t.Fatalf("unexpected token claim: %+v", claimedToken)
	}
	if err := database.WithContext(ctx).Model(&model.SupplyChainMatchItemTrigger{}).
		Where("tenant_id = ? AND item_id = ?", tenantID, "trigger-token-item").
		Updates(map[string]any{"item_revision": 2, "status": model.SupplyChainMatchItemTriggerStatusPending, "attempts": 0, "failure_code": "", "next_retry_at": nil}).Error; err != nil {
		t.Fatal(err)
	}
	updated, err := triggerRepository.RecordSupplyChainMatchItemTriggerOutcome(
		ctx, tenantID, "trigger-token-item", 1, 1, model.SupplyChainMatchItemTriggerStatusRetryable, "binding_unavailable", tokenNow,
	)
	if err != nil {
		t.Fatal(err)
	}
	if updated {
		t.Fatal("stale trigger token must not overwrite reset trigger row")
	}
	var stored model.SupplyChainMatchItemTrigger
	if err := database.WithContext(ctx).Where("tenant_id = ? AND item_id = ?", tenantID, "trigger-token-item").First(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if stored.ItemRevision != 2 || stored.Status != model.SupplyChainMatchItemTriggerStatusPending || stored.Attempts != 0 {
		t.Fatalf("reset trigger row was overwritten: %+v", stored)
	}
	if _, err := triggerRepository.RecordSupplyChainMatchItemTriggerOutcome(
		ctx, tenantID+1, "trigger-token-item", 2, 1, model.SupplyChainMatchItemTriggerStatusCompleted, "", tokenNow,
	); !errors.Is(err, repository.ErrSupplyChainMatchItemTriggerInvalid) {
		t.Fatalf("cross-tenant outcome write must be rejected, got %v", err)
	}
}

func TestSupplyChainMatchItemTriggerRepositoryResolvesActiveAgentIdentity(t *testing.T) {
	database := newSupplyChainTriggerTestDatabase(t)
	tenantID := uint(94)
	ctx := tenant.WithTenantID(context.Background(), tenantID)
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	channel := model.Channel{TenantID: tenantID, Name: "触发授权渠道", Code: "wecom", Type: "dm", Enabled: true}
	if err := database.WithContext(ctx).Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	account := model.ChannelAccount{ID: 9401, TenantID: tenantID, ChannelID: channel.ID, Name: "触发授权账号", Type: "dm", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}, IdentifyCode: "trigger-agent-identity-account"}
	if err := database.WithContext(ctx).Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	accountID := "9401"
	if err := database.WithContext(ctx).Create(&model.SupplyChainAgent{
		ID: 9402, TenantID: tenantID, Name: "触发授权智能体", Status: model.SupplyChainStatusActive, Version: 3,
	}).Error; err != nil {
		t.Fatal(err)
	}
	groupID := repository.SupplyChainAgentAutoGroupID(tenantID, 9402)
	if err := database.WithContext(ctx).Create(&model.SupplyChainAccountNotificationGroup{
		TenantID: tenantID, GroupID: groupID, Version: 1, CreatedBy: 23,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Create(&model.SupplyChainAccountBinding{
		TenantID: tenantID, ChannelAccountID: accountID, AgentID: 9402,
		AccountGroupID: groupID, AccountGroupVersion: 1, Enabled: true, Version: 1,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Create(&model.SupplyChainAccountGroupAssignment{
		TenantID: tenantID, ChannelAccountID: accountID, GroupID: groupID, GroupVersion: 1,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Create(&model.SupplyChainMatchScopeAuthorization{
		ID: "trigger-scope-94", TenantID: tenantID, AgentID: 9402, GrantedByUserID: 23,
		GrantedToGroupID: groupID, GroupVersion: 1, ExplicitAccountIDsJSON: "[]",
		AccountIDsJSON: `["` + accountID + `"]`, Version: 1, Status: model.SupplyChainStatusActive,
	}).Error; err != nil {
		t.Fatal(err)
	}
	item := model.SupplyChainItem{
		ID: "trigger-identity-item", TenantID: tenantID, CustomerID: "trigger-identity-customer",
		Role: model.SupplyChainRoleBuyer, SourceAccountID: accountID, PrincipalType: "self",
		Status: model.SupplyChainStatusActive, CurrentRevision: 1, SubstantiveRevision: 1,
	}
	if err := database.WithContext(ctx).Create(&item).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Create(&model.SupplyChainItemRevision{
		TenantID: tenantID, ItemID: item.ID, Revision: 1, Title: "触发授权条目",
		ProductServiceType: "抖音信息流投放", Description: "触发授权条目",
		SpecificationsJSON: "{}", QuantityDeliveryJSON: "{}", LocationRemoteJSON: "{}",
		PriceJSON: "{}", TimeWindowJSON: "{}", ConstraintsJSON: "{}",
	}).Error; err != nil {
		t.Fatal(err)
	}
	triggerRepository := repository.NewSupplyChainMatchRunRepositoryWithDB(database)
	authorization, err := triggerRepository.ResolveSupplyChainMatchItemAuthorization(ctx, tenantID, item.ID, 1, now)
	if err != nil {
		t.Fatalf("resolve item authorization: %v", err)
	}
	if authorization == nil || authorization.AgentID != 9402 || authorization.AgentVersion != 3 ||
		authorization.SourceAccountID != accountID || authorization.Scope.ID != "trigger-scope-94" {
		t.Fatalf("item authorization must carry active agent identity and version: %+v", authorization)
	}
}
