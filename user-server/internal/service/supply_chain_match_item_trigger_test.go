package service

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

func supplyChainTriggerManualItemWrite(fixture *supplyChainRuntimeFixture, role, customerID, accountID, title, price, deliveryMode string) repository.SupplyChainManualItemWrite {
	return repository.SupplyChainManualItemWrite{
		Role: role, CustomerID: customerID, SourceAccountID: accountID,
		Status: model.SupplyChainStatusActive, Title: title,
		ProductServiceType: "抖音信息流投放", Description: "人工录入" + title,
		Specifications:   map[string]string{},
		QuantityDelivery: map[string]string{"min_quantity": "1", "max_quantity": "1"},
		LocationRemote:   map[string]string{"location": "上海", "delivery_mode": deliveryMode},
		Price:            price, TimeWindow: "", Constraints: map[string]string{},
		StatusReason: "manual_entry", ActorID: "operator-701",
		OccurredAt: fixture.now,
		Evidence: []repository.SupplyChainManualEvidenceWrite{
			{Field: "title", Value: title},
			{Field: "description", Value: "人工录入" + title},
			{Field: "quantity_delivery", Value: "1"},
			{Field: "location_remote", Value: "上海"},
			{Field: "constraints", Value: "无"},
		},
	}
}

func supplyChainTriggerCreateManualItem(t *testing.T, fixture *supplyChainRuntimeFixture, role, customerID, accountID, title, price string) *model.SupplyChainItem {
	t.Helper()
	deliveryMode := "onsite_required"
	if role == model.SupplyChainRoleSeller {
		deliveryMode = "onsite_only"
	}
	itemRepository := repository.NewSupplyChainItemRepositoryWithDB(fixture.db)
	item, err := itemRepository.CreateManualSupplyChainItem(
		fixture.ctx, fixture.tenantID,
		supplyChainTriggerManualItemWrite(fixture, role, customerID, accountID, title, price, deliveryMode),
	)
	if err != nil {
		t.Fatalf("create manual item %s: %v", role, err)
	}
	return item
}

func supplyChainTriggerPauseFixtureItems(t *testing.T, fixture *supplyChainRuntimeFixture) {
	t.Helper()
	if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainItem{}).
		Where("tenant_id = ? AND id IN ?", fixture.tenantID, []string{fixture.buyerItem.ID, fixture.sellerItem.ID}).
		Update("status", "paused").Error; err != nil {
		t.Fatal(err)
	}
}

func supplyChainTriggerExtendScope(t *testing.T, fixture *supplyChainRuntimeFixture, duration time.Duration) {
	t.Helper()
	expires := fixture.now.Add(duration)
	if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainMatchScopeAuthorization{}).
		Where("tenant_id = ? AND id = ? AND version = ?", fixture.tenantID, fixture.scope.ID, fixture.scope.Version).
		Update("expires_at", expires).Error; err != nil {
		t.Fatal(err)
	}
	fixture.scope.ExpiresAt = &expires
}

func supplyChainTriggerLoadRow(t *testing.T, fixture *supplyChainRuntimeFixture, itemID string) model.SupplyChainMatchItemTrigger {
	t.Helper()
	var trigger model.SupplyChainMatchItemTrigger
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND item_id = ?", fixture.tenantID, itemID).First(&trigger).Error; err != nil {
		t.Fatal(err)
	}
	return trigger
}

func TestSupplyChainMatchItemTriggerWorkerMatchesManualItemsIdempotently(t *testing.T) {
	fixture := newSupplyChainRuntimeFixture(t)
	supplyChainTriggerPauseFixtureItems(t, fixture)
	buyer := supplyChainTriggerCreateManualItem(t, fixture, model.SupplyChainRoleBuyer, fixture.buyerCustomer.ID, fixture.buyerAccountID, "抖音信息流投放采购", "7000")
	seller := supplyChainTriggerCreateManualItem(t, fixture, model.SupplyChainRoleSeller, fixture.sellerCustomer.ID, fixture.sellerAccountID, "抖音信息流投放承接", "7000")
	for _, item := range []*model.SupplyChainItem{buyer, seller} {
		trigger := supplyChainTriggerLoadRow(t, fixture, item.ID)
		if trigger.Status != model.SupplyChainMatchItemTriggerStatusPending || trigger.ItemRevision != 1 || trigger.Attempts != 0 {
			t.Fatalf("manual item must enqueue pending trigger: %+v", trigger)
		}
	}
	visibility := &supplyChainWorkerVisibilityStub{}
	worker := NewSupplyChainMatchWorker(fixture.config(visibility))
	results, err := worker.RunDueItemMatches(fixture.ctx, fixture.tenantID, 10)
	if err != nil {
		t.Fatalf("run due item triggers: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("expected two processed triggers, got %+v", results)
	}
	for _, result := range results {
		if result == nil || result.TriggerStatus != model.SupplyChainMatchItemTriggerStatusCompleted || result.TriggerFailureCode != "" {
			t.Fatalf("manual trigger must complete successfully: %+v", result)
		}
	}
	pairID := supplyChainWorkerPairID(fixture.tenantID, buyer.ID, 1, seller.ID, 1)
	var pair model.SupplyChainMatchPair
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, pairID).First(&pair).Error; err != nil {
		t.Fatalf("manual buyer and seller must produce canonical pair: %v", err)
	}
	if pair.Status != "notified" && pair.Status != "pending" {
		t.Fatalf("unexpected manual pair status: %+v", pair)
	}
	if fixture.count(&model.SupplyChainMatchPair{}) != 1 || fixture.count(&model.SupplyChainRecommendationContribution{}) != 2 ||
		fixture.count(&model.SupplyChainNotificationEvent{}) != 1 || fixture.count(&model.SupplyChainOutboxDelivery{}) != 1 {
		t.Fatalf("manual trigger publication counts wrong pair=%d contribution=%d event=%d outbox=%d",
			fixture.count(&model.SupplyChainMatchPair{}), fixture.count(&model.SupplyChainRecommendationContribution{}),
			fixture.count(&model.SupplyChainNotificationEvent{}), fixture.count(&model.SupplyChainOutboxDelivery{}))
	}
	for _, item := range []*model.SupplyChainItem{buyer, seller} {
		trigger := supplyChainTriggerLoadRow(t, fixture, item.ID)
		if trigger.Status != model.SupplyChainMatchItemTriggerStatusCompleted || trigger.Attempts != 1 || trigger.FailureCode != "" {
			t.Fatalf("trigger must be durably completed: %+v", trigger)
		}
	}
	repeatResults, err := worker.RunDueItemMatches(fixture.ctx, fixture.tenantID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(repeatResults) != 0 {
		t.Fatalf("completed triggers must not be claimed again: %+v", repeatResults)
	}
	if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainMatchItemTrigger{}).
		Where("tenant_id = ? AND item_id = ?", fixture.tenantID, buyer.ID).
		Updates(map[string]any{
			"status": model.SupplyChainMatchItemTriggerStatusPending, "attempts": 0,
			"failure_code": "", "next_retry_at": nil,
		}).Error; err != nil {
		t.Fatal(err)
	}
	duplicateResults, err := worker.RunDueItemMatches(fixture.ctx, fixture.tenantID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(duplicateResults) != 1 || duplicateResults[0].TriggerStatus != model.SupplyChainMatchItemTriggerStatusCompleted {
		t.Fatalf("duplicate trigger must complete idempotently: %+v", duplicateResults)
	}
	if fixture.count(&model.SupplyChainMatchPair{}) != 1 || fixture.count(&model.SupplyChainNotificationEvent{}) != 1 ||
		fixture.count(&model.SupplyChainOutboxDelivery{}) != 1 {
		t.Fatalf("duplicate trigger must not duplicate rows pair=%d event=%d outbox=%d",
			fixture.count(&model.SupplyChainMatchPair{}), fixture.count(&model.SupplyChainNotificationEvent{}),
			fixture.count(&model.SupplyChainOutboxDelivery{}))
	}
}

func TestSupplyChainMatchItemTriggerWorkerRevalidatesRevisionAndStatus(t *testing.T) {
	fixture := newSupplyChainRuntimeFixture(t)
	supplyChainTriggerPauseFixtureItems(t, fixture)
	itemRepository := repository.NewSupplyChainItemRepositoryWithDB(fixture.db)
	buyer := supplyChainTriggerCreateManualItem(t, fixture, model.SupplyChainRoleBuyer, fixture.buyerCustomer.ID, fixture.buyerAccountID, "抖音信息流投放采购", "7000")
	seller := supplyChainTriggerCreateManualItem(t, fixture, model.SupplyChainRoleSeller, fixture.sellerCustomer.ID, fixture.sellerAccountID, "抖音信息流投放承接", "7000")
	worker := NewSupplyChainMatchWorker(fixture.config(&supplyChainWorkerVisibilityStub{}))
	if _, err := worker.RunDueItemMatches(fixture.ctx, fixture.tenantID, 10); err != nil {
		t.Fatal(err)
	}
	firstPairID := supplyChainWorkerPairID(fixture.tenantID, buyer.ID, 1, seller.ID, 1)
	if fixture.count(&model.SupplyChainMatchPair{}) != 1 {
		t.Fatal("first revision pair must exist")
	}
	revisionWrite := supplyChainTriggerManualItemWrite(fixture, model.SupplyChainRoleBuyer, fixture.buyerCustomer.ID, fixture.buyerAccountID, "抖音信息流投放采购修订", "7200", "onsite_required")
	revisionWrite.ExpectedVersion = 1
	revised, err := itemRepository.AppendManualSupplyChainRevision(fixture.ctx, fixture.tenantID, buyer.ID, revisionWrite)
	if err != nil {
		t.Fatal(err)
	}
	if revised.CurrentRevision != 2 || revised.SubstantiveRevision != 2 {
		t.Fatalf("unexpected revised manual item: %+v", revised)
	}
	trigger := supplyChainTriggerLoadRow(t, fixture, buyer.ID)
	if trigger.Status != model.SupplyChainMatchItemTriggerStatusPending || trigger.ItemRevision != 2 ||
		trigger.Attempts != 0 || trigger.FailureCode != "" || trigger.NextRetryAt != nil {
		t.Fatalf("append revision must reset trigger: %+v", trigger)
	}
	if _, err := worker.RunDueItemMatches(fixture.ctx, fixture.tenantID, 10); err != nil {
		t.Fatal(err)
	}
	var oldPair model.SupplyChainMatchPair
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, firstPairID).First(&oldPair).Error; err != nil {
		t.Fatal(err)
	}
	if oldPair.Status != "invalidated" || oldPair.InvalidatedAt == nil {
		t.Fatalf("old revision pair must be invalidated: %+v", oldPair)
	}
	secondPairID := supplyChainWorkerPairID(fixture.tenantID, buyer.ID, 2, seller.ID, 1)
	var secondPair model.SupplyChainMatchPair
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, secondPairID).First(&secondPair).Error; err != nil {
		t.Fatalf("revised manual item must produce revision two pair: %v", err)
	}
	if fixture.count(&model.SupplyChainMatchPair{}) != 2 {
		t.Fatalf("expected two revision pairs, got %d", fixture.count(&model.SupplyChainMatchPair{}))
	}
	paused, err := itemRepository.TransitionSupplyChainItemStatus(fixture.ctx, fixture.tenantID, buyer.ID, "paused", "manual_pause", "operator-701")
	if err != nil {
		t.Fatal(err)
	}
	if paused.CurrentRevision != 3 || paused.SubstantiveRevision != 2 {
		t.Fatalf("status transition must pin substantive revision: %+v", paused)
	}
	trigger = supplyChainTriggerLoadRow(t, fixture, buyer.ID)
	if trigger.Status != model.SupplyChainMatchItemTriggerStatusPending || trigger.ItemRevision != 2 || trigger.Attempts != 0 {
		t.Fatalf("status transition must reset trigger at visible revision: %+v", trigger)
	}
	results, err := worker.RunDueItemMatches(fixture.ctx, fixture.tenantID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].TriggerStatus != model.SupplyChainMatchItemTriggerStatusCompleted {
		t.Fatalf("non-active trigger must complete without matching: %+v", results)
	}
	var pairs []model.SupplyChainMatchPair
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ?", fixture.tenantID).Find(&pairs).Error; err != nil {
		t.Fatal(err)
	}
	if len(pairs) != 2 {
		t.Fatalf("non-active item must not create a new pair, got %d pairs", len(pairs))
	}
	for _, storedPair := range pairs {
		if storedPair.Status != "invalidated" || storedPair.InvalidatedAt == nil {
			t.Fatalf("non-active item must invalidate existing pairs: %+v", storedPair)
		}
	}
	trigger = supplyChainTriggerLoadRow(t, fixture, buyer.ID)
	if trigger.Status != model.SupplyChainMatchItemTriggerStatusCompleted || trigger.FailureCode != "" {
		t.Fatalf("non-active trigger must complete: %+v", trigger)
	}
}

func TestSupplyChainMatchItemTriggerWorkerBackoffExhaustionAndRecovery(t *testing.T) {
	fixture := newSupplyChainRuntimeFixture(t)
	supplyChainTriggerPauseFixtureItems(t, fixture)
	supplyChainTriggerExtendScope(t, fixture, 72*time.Hour)
	clockNow := fixture.now
	config := fixture.config(&supplyChainWorkerVisibilityStub{})
	config.Now = func() time.Time { return clockNow }
	worker := NewSupplyChainMatchWorker(config)
	missingBuyer := supplyChainTriggerCreateManualItem(t, fixture, model.SupplyChainRoleBuyer, fixture.buyerCustomer.ID, "70199", "抖音信息流投放采购", "7000")
	for attempt := uint(1); attempt <= model.SupplyChainMatchItemTriggerMaxAttempts; attempt++ {
		results, err := worker.RunDueItemMatches(fixture.ctx, fixture.tenantID, 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(results) != 1 {
			t.Fatalf("attempt %d expected one trigger result, got %+v", attempt, results)
		}
		trigger := supplyChainTriggerLoadRow(t, fixture, missingBuyer.ID)
		if trigger.Attempts != attempt || trigger.FailureCode != SupplyChainMatchWorkerFailureBinding {
			t.Fatalf("attempt %d binding failure state wrong: %+v", attempt, trigger)
		}
		if attempt < model.SupplyChainMatchItemTriggerMaxAttempts {
			if trigger.Status != model.SupplyChainMatchItemTriggerStatusRetryable || trigger.NextRetryAt == nil || !trigger.NextRetryAt.After(clockNow) {
				t.Fatalf("attempt %d must back off retryable: %+v", attempt, trigger)
			}
			clockNow = *trigger.NextRetryAt
		} else if trigger.Status != model.SupplyChainMatchItemTriggerStatusExhausted || trigger.NextRetryAt != nil {
			t.Fatalf("max attempt must exhaust trigger: %+v", trigger)
		}
	}
	if fixture.count(&model.SupplyChainMatchPair{}) != 0 {
		t.Fatal("missing binding must not create pairs")
	}
	agent := fixture.agent
	channelAccount := model.ChannelAccount{
		ID: 70199, TenantID: fixture.tenantID, Name: "未绑定补齐账号", Type: "dm", Status: 1,
		IdentifyCode: "worker-missing-account", DataScope: "{}", OwnerUserIDs: model.JSONStrings{fmt.Sprintf("%d", fixture.employee.ID)},
	}
	fixture.create(&channelAccount)
	fixture.create(&model.SupplyChainAccountBinding{
		TenantID: fixture.tenantID, ChannelAccountID: "70199", AgentID: agent.ID,
		AccountGroupID: fixture.group.GroupID, AccountGroupVersion: fixture.group.Version, Enabled: true, Version: 1,
	})
	fixture.create(&model.SupplyChainAccountGroupAssignment{
		TenantID: fixture.tenantID, ChannelAccountID: "70199",
		GroupID: fixture.group.GroupID, GroupVersion: fixture.group.Version,
	})
	fixture.create(&model.SupplyChainAccountGroupSnapshot{
		TenantID: fixture.tenantID, ChannelAccountID: "70199",
		GroupID: fixture.group.GroupID, GroupVersion: fixture.group.Version,
		EmployeeUserID: fixture.employee.ID, ChannelIdentity: model.SystemUserNotifyIdentity(&fixture.employee, model.LeadNotifyChannelWeCom), IdentitySource: "wecom",
	})
	scopeAccounts := `["` + fixture.buyerAccountID + `","` + fixture.sellerAccountID + `","70199"]`
	if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainMatchScopeAuthorization{}).
		Where("tenant_id = ? AND id = ? AND version = ?", fixture.tenantID, fixture.scope.ID, fixture.scope.Version).
		Update("account_ids_json", scopeAccounts).Error; err != nil {
		t.Fatal(err)
	}
	seller := supplyChainTriggerCreateManualItem(t, fixture, model.SupplyChainRoleSeller, fixture.sellerCustomer.ID, fixture.sellerAccountID, "抖音信息流投放承接", "7000")
	if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainMatchItemTrigger{}).
		Where("tenant_id = ? AND item_id = ?", fixture.tenantID, seller.ID).
		Updates(map[string]any{
			"status": model.SupplyChainMatchItemTriggerStatusCompleted, "attempts": 1,
			"failure_code": "", "next_retry_at": nil,
		}).Error; err != nil {
		t.Fatal(err)
	}
	recoveredWrite := supplyChainTriggerManualItemWrite(fixture, model.SupplyChainRoleBuyer, fixture.buyerCustomer.ID, "70199", "抖音信息流投放采购恢复", "7200", "onsite_required")
	recoveredWrite.ExpectedVersion = 1
	recovered, err := repository.NewSupplyChainItemRepositoryWithDB(fixture.db).
		AppendManualSupplyChainRevision(fixture.ctx, fixture.tenantID, missingBuyer.ID, recoveredWrite)
	if err != nil {
		t.Fatal(err)
	}
	recoveredResults, err := worker.RunDueItemMatches(fixture.ctx, fixture.tenantID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(recoveredResults) != 1 || recoveredResults[0].TriggerStatus != model.SupplyChainMatchItemTriggerStatusCompleted {
		t.Fatalf("trigger with repaired binding must complete: %+v", recoveredResults)
	}
	recoveredPairID := supplyChainWorkerPairID(fixture.tenantID, recovered.ID, 2, seller.ID, 1)
	var pair model.SupplyChainMatchPair
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, recoveredPairID).First(&pair).Error; err != nil {
		t.Fatalf("recovered trigger must produce pair: %v", err)
	}
}

func TestSupplyChainMatchItemTriggerWorkerClassifiesScopeAndTenantPreconditions(t *testing.T) {
	t.Run("missing active scope", func(t *testing.T) {
		fixture := newSupplyChainRuntimeFixture(t)
		supplyChainTriggerPauseFixtureItems(t, fixture)
		supplyChainTriggerExtendScope(t, fixture, 24*time.Hour)
		clockNow := fixture.now
		config := fixture.config(&supplyChainWorkerVisibilityStub{})
		config.Now = func() time.Time { return clockNow }
		worker := NewSupplyChainMatchWorker(config)
		buyer := supplyChainTriggerCreateManualItem(t, fixture, model.SupplyChainRoleBuyer, fixture.buyerCustomer.ID, fixture.buyerAccountID, "抖音信息流投放采购", "7000")
		if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainMatchScopeAuthorization{}).
			Where("tenant_id = ? AND id = ? AND version = ?", fixture.tenantID, fixture.scope.ID, fixture.scope.Version).
			Update("status", model.SupplyChainStatusRevoked).Error; err != nil {
			t.Fatal(err)
		}
		for attempt := uint(1); attempt <= model.SupplyChainMatchItemTriggerMaxAttempts; attempt++ {
			results, err := worker.RunDueItemMatches(fixture.ctx, fixture.tenantID, 10)
			if err != nil {
				t.Fatal(err)
			}
			if len(results) != 1 || results[0].TriggerStatus != model.SupplyChainMatchItemTriggerStatusRetryable && attempt < model.SupplyChainMatchItemTriggerMaxAttempts {
				t.Fatalf("attempt %d missing scope must be retryable: %+v", attempt, results)
			}
			trigger := supplyChainTriggerLoadRow(t, fixture, buyer.ID)
			if trigger.Attempts != attempt || trigger.FailureCode != SupplyChainMatchWorkerFailureScope {
				t.Fatalf("attempt %d missing scope failure state wrong: %+v", attempt, trigger)
			}
			if attempt < model.SupplyChainMatchItemTriggerMaxAttempts {
				if trigger.Status != model.SupplyChainMatchItemTriggerStatusRetryable || trigger.NextRetryAt == nil || !trigger.NextRetryAt.After(clockNow) {
					t.Fatalf("attempt %d missing scope must back off: %+v", attempt, trigger)
				}
				clockNow = *trigger.NextRetryAt
			} else if trigger.Status != model.SupplyChainMatchItemTriggerStatusExhausted || trigger.NextRetryAt != nil {
				t.Fatalf("missing scope trigger must exhaust: %+v", trigger)
			}
		}
		if fixture.count(&model.SupplyChainMatchPair{}) != 0 {
			t.Fatal("missing scope must not create pair")
		}
	})
	t.Run("account outside scope", func(t *testing.T) {
		fixture := newSupplyChainRuntimeFixture(t)
		supplyChainTriggerPauseFixtureItems(t, fixture)
		worker := NewSupplyChainMatchWorker(fixture.config(&supplyChainWorkerVisibilityStub{}))
		buyer := supplyChainTriggerCreateManualItem(t, fixture, model.SupplyChainRoleBuyer, fixture.buyerCustomer.ID, fixture.buyerAccountID, "抖音信息流投放采购", "7000")
		if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainMatchScopeAuthorization{}).
			Where("tenant_id = ? AND id = ? AND version = ?", fixture.tenantID, fixture.scope.ID, fixture.scope.Version).
			Update("account_ids_json", `["`+fixture.sellerAccountID+`"]`).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := worker.RunDueItemMatches(fixture.ctx, fixture.tenantID, 10); err != nil {
			t.Fatal(err)
		}
		trigger := supplyChainTriggerLoadRow(t, fixture, buyer.ID)
		if trigger.Status != model.SupplyChainMatchItemTriggerStatusRetryable ||
			trigger.FailureCode != SupplyChainMatchWorkerFailureScope || trigger.NextRetryAt == nil {
			t.Fatalf("account outside scope failure state wrong: %+v", trigger)
		}
	})
	t.Run("cross tenant item invisible", func(t *testing.T) {
		fixture := newSupplyChainRuntimeFixture(t)
		supplyChainTriggerPauseFixtureItems(t, fixture)
		foreignTenantID := fixture.tenantID + 1
		foreignCtx := tenant.WithTenantID(context.Background(), foreignTenantID)
		foreignItem := model.SupplyChainItem{
			ID: "worker-foreign-trigger-item", TenantID: foreignTenantID,
			CustomerID: fixture.sellerCustomer.ID, Role: model.SupplyChainRoleSeller,
			SourceAccountID: fixture.sellerAccountID, PrincipalType: "self",
			Status: model.SupplyChainStatusActive, CurrentRevision: 1, SubstantiveRevision: 1,
		}
		if err := fixture.db.WithContext(foreignCtx).Create(&foreignItem).Error; err != nil {
			t.Fatal(err)
		}
		if err := fixture.db.WithContext(fixture.ctx).Create(&model.SupplyChainMatchItemTrigger{
			TenantID: fixture.tenantID, ItemID: foreignItem.ID, ItemRevision: 1,
			Status: model.SupplyChainMatchItemTriggerStatusPending,
		}).Error; err != nil {
			t.Fatal(err)
		}
		clockNow := fixture.now
		config := fixture.config(&supplyChainWorkerVisibilityStub{})
		config.Now = func() time.Time { return clockNow }
		worker := NewSupplyChainMatchWorker(config)
		for attempt := uint(1); attempt <= model.SupplyChainMatchItemTriggerMaxAttempts; attempt++ {
			results, err := worker.RunDueItemMatches(fixture.ctx, fixture.tenantID, 10)
			if err != nil {
				t.Fatal(err)
			}
			if len(results) != 1 {
				t.Fatalf("attempt %d expected one trigger result, got %+v", attempt, results)
			}
			trigger := supplyChainTriggerLoadRow(t, fixture, foreignItem.ID)
			if trigger.Attempts != attempt || trigger.FailureCode != SupplyChainMatchWorkerFailureItemNotCurrent {
				t.Fatalf("attempt %d cross tenant trigger state wrong: %+v", attempt, trigger)
			}
			if attempt < model.SupplyChainMatchItemTriggerMaxAttempts {
				if trigger.Status != model.SupplyChainMatchItemTriggerStatusRetryable || trigger.NextRetryAt == nil {
					t.Fatalf("attempt %d cross tenant trigger must back off: %+v", attempt, trigger)
				}
				clockNow = *trigger.NextRetryAt
			} else if trigger.Status != model.SupplyChainMatchItemTriggerStatusExhausted {
				t.Fatalf("cross tenant trigger must exhaust: %+v", trigger)
			}
		}
		if fixture.count(&model.SupplyChainMatchPair{}) != 0 {
			t.Fatal("cross tenant trigger must not create pairs")
		}
		var foreignTriggers int64
		if err := fixture.db.WithContext(foreignCtx).Model(&model.SupplyChainMatchItemTrigger{}).
			Where("tenant_id = ?", foreignTenantID).Count(&foreignTriggers).Error; err != nil {
			t.Fatal(err)
		}
		if foreignTriggers != 0 {
			t.Fatal("cross tenant trigger processing must not write other tenant triggers")
		}
	})
}

func TestSupplyChainMatchItemTriggerWorkerPassesAgentContextToReranker(t *testing.T) {
	fixture := newSupplyChainRuntimeFixture(t)
	supplyChainTriggerPauseFixtureItems(t, fixture)
	buyer := supplyChainTriggerCreateManualItem(t, fixture, model.SupplyChainRoleBuyer, fixture.buyerCustomer.ID, fixture.buyerAccountID, "抖音信息流投放采购", "7000")
	seller := supplyChainTriggerCreateManualItem(t, fixture, model.SupplyChainRoleSeller, fixture.sellerCustomer.ID, fixture.sellerAccountID, "抖音信息流投放承接", "7000")
	visibility := &supplyChainWorkerVisibilityStub{}
	config := fixture.config(visibility)
	resolver := &supplyChainWorkerMatchingModelResolverStub{model: " item-matching-model "}
	promptResolver := &supplyChainWorkerMatchingPromptResolverStub{prompt: " 条目排序偏好 "}
	reranker := &supplyChainWorkerRerankerStub{}
	config.MatchingModelResolver = resolver
	config.MatchingPromptResolver = promptResolver
	config.Reranker = reranker
	results, err := NewSupplyChainMatchWorker(config).RunDueItemMatches(fixture.ctx, fixture.tenantID, 10)
	if err != nil {
		t.Fatalf("run due item triggers: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("expected two processed triggers, got %+v", results)
	}
	for _, result := range results {
		if result == nil || result.TriggerStatus != model.SupplyChainMatchItemTriggerStatusCompleted || result.TriggerFailureCode != "" {
			t.Fatalf("item trigger must complete: %+v", result)
		}
		if result.MatchResult == nil || result.MatchResult.AgentID != fixture.agent.ID || result.MatchResult.AgentVersion != 1 {
			t.Fatalf("item match result must carry active agent identity: %+v", result.MatchResult)
		}
	}
	if resolver.calls == 0 || resolver.tenantID != fixture.tenantID || resolver.agentID != fixture.agent.ID || resolver.agentVersion != 1 {
		t.Fatalf("item trigger resolver context mismatch: %+v", resolver)
	}
	if promptResolver.calls == 0 || promptResolver.tenantID != fixture.tenantID || promptResolver.agentID != fixture.agent.ID || promptResolver.agentVersion != 1 {
		t.Fatalf("item trigger prompt resolver context mismatch: %+v", promptResolver)
	}
	if len(reranker.requests) == 0 {
		t.Fatal("item trigger matching must invoke reranker when matching model is configured")
	}
	for _, request := range reranker.requests {
		if request.TaskID != "" || request.ItemID == "" || request.ItemRevision != 1 ||
			request.AgentID != fixture.agent.ID || request.AgentVersion != 1 || request.Model != "item-matching-model" ||
			request.MatchingPrompt != "条目排序偏好" {
			t.Fatalf("item trigger rerank request context mismatch: %+v", request)
		}
		if len(request.Candidates) != 1 {
			t.Fatalf("item trigger rerank candidates mismatch: %+v", request.Candidates)
		}
	}
	pairID := supplyChainWorkerPairID(fixture.tenantID, buyer.ID, 1, seller.ID, 1)
	var pair model.SupplyChainMatchPair
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, pairID).First(&pair).Error; err != nil {
		t.Fatalf("item trigger matching must persist canonical pair: %v", err)
	}
}

func TestSupplyChainMatchItemTriggerWorkerConcurrentExecutionProcessesOnce(t *testing.T) {
	fixture := newSupplyChainRuntimeFixture(t)
	supplyChainTriggerPauseFixtureItems(t, fixture)
	buyer := supplyChainTriggerCreateManualItem(t, fixture, model.SupplyChainRoleBuyer, fixture.buyerCustomer.ID, fixture.buyerAccountID, "抖音信息流投放采购", "7000")
	seller := supplyChainTriggerCreateManualItem(t, fixture, model.SupplyChainRoleSeller, fixture.sellerCustomer.ID, fixture.sellerAccountID, "抖音信息流投放承接", "7000")
	if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainMatchItemTrigger{}).
		Where("tenant_id = ? AND item_id = ?", fixture.tenantID, seller.ID).
		Updates(map[string]any{
			"status": model.SupplyChainMatchItemTriggerStatusCompleted, "attempts": 1,
			"failure_code": "", "next_retry_at": nil,
		}).Error; err != nil {
		t.Fatal(err)
	}
	worker := NewSupplyChainMatchWorker(fixture.config(&supplyChainWorkerVisibilityStub{}))
	start := make(chan struct{})
	results := make(chan []*SupplyChainMatchWorkerResult, 2)
	errs := make(chan error, 2)
	var wait sync.WaitGroup
	for range 2 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			<-start
			processed, err := worker.RunDueItemMatches(fixture.ctx, fixture.tenantID, 10)
			results <- processed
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
	for processed := range results {
		total += len(processed)
	}
	if total != 1 {
		t.Fatalf("concurrent workers must process trigger exactly once, got %d", total)
	}
	trigger := supplyChainTriggerLoadRow(t, fixture, buyer.ID)
	if trigger.Attempts != 1 || trigger.Status != model.SupplyChainMatchItemTriggerStatusCompleted {
		t.Fatalf("concurrent trigger row wrong: %+v", trigger)
	}
	pairID := supplyChainWorkerPairID(fixture.tenantID, buyer.ID, 1, seller.ID, 1)
	var pair model.SupplyChainMatchPair
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, pairID).First(&pair).Error; err != nil {
		t.Fatal(err)
	}
	if pair.ID != pairID || fixture.count(&model.SupplyChainMatchPair{}) != 1 {
		t.Fatalf("expected one pair from concurrent workers, got %+v", pair)
	}
}
