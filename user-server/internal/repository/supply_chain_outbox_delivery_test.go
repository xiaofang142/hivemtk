package repository_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/migration/migrations"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func newSupplyChainOutboxDeliveryFixture(t *testing.T, tenantID uint) (*model.SupplyChainOutboxDelivery, context.Context) {
	t.Helper()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	database := testutil.NewTestDB(t)
	ctx := tenant.WithTenantID(context.Background(), tenantID)
	if err := migrations.NewSupplyChainMigration(database).Up(ctx); err != nil {
		t.Fatal(err)
	}
	buyer := model.SupplyChainItem{ID: "outbox-buyer", TenantID: tenantID, CustomerID: "outbox-customer-buyer", Role: model.SupplyChainRoleBuyer}
	seller := model.SupplyChainItem{ID: "outbox-seller", TenantID: tenantID, CustomerID: "outbox-customer-seller", Role: model.SupplyChainRoleSeller}
	if err := database.WithContext(ctx).Create(&buyer).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Create(&seller).Error; err != nil {
		t.Fatal(err)
	}
	revisions := []model.SupplyChainItemRevision{
		{TenantID: tenantID, ItemID: buyer.ID, Revision: 1},
		{TenantID: tenantID, ItemID: seller.ID, Revision: 1},
	}
	if err := database.WithContext(ctx).Create(&revisions).Error; err != nil {
		t.Fatal(err)
	}
	pair := model.SupplyChainMatchPair{ID: "outbox-pair", TenantID: tenantID, BuyerItemID: buyer.ID, BuyerRevision: 1, SellerItemID: seller.ID, SellerRevision: 1}
	if err := database.WithContext(ctx).Create(&pair).Error; err != nil {
		t.Fatal(err)
	}
	notification := model.SupplyChainNotificationEvent{ID: "outbox-notification", TenantID: tenantID, PairID: pair.ID, ChannelAccountID: "outbox-account", ViewLevel: "safe_task"}
	if err := database.WithContext(ctx).Create(&notification).Error; err != nil {
		t.Fatal(err)
	}
	recipient := model.SupplyChainNotificationRecipient{
		TenantID: tenantID, NotificationID: notification.ID, EmployeeUserID: 29,
		ChannelIdentity: "outbox-identity", IdentityVersion: 1,
	}
	if err := database.WithContext(ctx).Create(&recipient).Error; err != nil {
		t.Fatal(err)
	}
	delivery := model.SupplyChainOutboxDelivery{TenantID: tenantID, RecipientID: recipient.ID, IdempotencyKey: "outbox-key", Status: "pending"}
	if err := database.WithContext(ctx).Create(&delivery).Error; err != nil {
		t.Fatal(err)
	}
	return &delivery, ctx
}

func TestSupplyChainOutboxDeliveryRepository_AppliesTransitionAndHistoryAtomically(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	database := testutil.NewTestDB(t)
	ctx := tenant.WithTenantID(context.Background(), 79)
	if err := migrations.NewSupplyChainMigration(database).Up(ctx); err != nil {
		t.Fatal(err)
	}
	buyer := model.SupplyChainItem{ID: "outbox-buyer", TenantID: 79, CustomerID: "outbox-customer-buyer", Role: model.SupplyChainRoleBuyer}
	seller := model.SupplyChainItem{ID: "outbox-seller", TenantID: 79, CustomerID: "outbox-customer-seller", Role: model.SupplyChainRoleSeller}
	if err := database.WithContext(ctx).Create(&buyer).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Create(&seller).Error; err != nil {
		t.Fatal(err)
	}
	revisions := []model.SupplyChainItemRevision{
		{TenantID: 79, ItemID: buyer.ID, Revision: 1},
		{TenantID: 79, ItemID: seller.ID, Revision: 1},
	}
	if err := database.WithContext(ctx).Create(&revisions).Error; err != nil {
		t.Fatal(err)
	}
	pair := model.SupplyChainMatchPair{ID: "outbox-pair", TenantID: 79, BuyerItemID: buyer.ID, BuyerRevision: 1, SellerItemID: seller.ID, SellerRevision: 1}
	if err := database.WithContext(ctx).Create(&pair).Error; err != nil {
		t.Fatal(err)
	}
	notification := model.SupplyChainNotificationEvent{ID: "outbox-notification", TenantID: 79, PairID: pair.ID, ChannelAccountID: "outbox-account", ViewLevel: "safe_task"}
	if err := database.WithContext(ctx).Create(&notification).Error; err != nil {
		t.Fatal(err)
	}
	recipient := model.SupplyChainNotificationRecipient{TenantID: 79, NotificationID: notification.ID, EmployeeUserID: 29, ChannelIdentity: "outbox-identity", IdentityVersion: 1}
	if err := database.WithContext(ctx).Create(&recipient).Error; err != nil {
		t.Fatal(err)
	}
	delivery := model.SupplyChainOutboxDelivery{TenantID: 79, RecipientID: recipient.ID, IdempotencyKey: "outbox-key", Status: "pending"}
	if err := database.WithContext(ctx).Create(&delivery).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	nextAttempt := now.Add(time.Minute)
	outboxRepository := repository.NewSupplyChainOutboxDeliveryRepositoryWithDB(database)
	updated, history, err := outboxRepository.ApplySupplyChainDeliveryTransition(ctx, repository.SupplyChainOutboxTransitionWrite{
		TenantID: 79, DeliveryID: delivery.ID, ExpectedStatus: "pending", ExpectedAttempts: 0, ExpectedLastAttemptKey: "",
		NextStatus: "pending", Attempts: 1, LastAttemptKey: "attempt-1", FailureCode: "delivery_retryable_failure",
		NextAttemptAt: &nextAttempt, LastAttemptAt: &now, Outcome: "failed-retryable", AuditAction: "delivery_retry_scheduled",
		ActorUserID: 29, OccurredAt: now,
	})
	if err != nil {
		t.Fatalf("apply transition: %v", err)
	}
	if updated.Status != "pending" || updated.AttemptCount != 1 || updated.LastAttemptKey != "attempt-1" || updated.FailureCode != "delivery_retryable_failure" ||
		updated.NextAttemptAt == nil || !updated.NextAttemptAt.Equal(nextAttempt) || updated.LastAttemptAt == nil || !updated.LastAttemptAt.Equal(now) {
		t.Fatalf("unexpected updated delivery: %+v", updated)
	}
	if history.ID == 0 || history.DeliveryID != delivery.ID || history.PreviousStatus != "pending" || history.NextStatus != "pending" ||
		history.Outcome != "failed-retryable" || history.AuditAction != "delivery_retry_scheduled" || history.Attempts != 1 {
		t.Fatalf("unexpected delivery history: %+v", history)
	}
	_, _, err = outboxRepository.ApplySupplyChainDeliveryTransition(ctx, repository.SupplyChainOutboxTransitionWrite{
		TenantID: 79, DeliveryID: delivery.ID, ExpectedStatus: "pending", ExpectedAttempts: 0, ExpectedLastAttemptKey: "",
		NextStatus: "sent", Attempts: 1, LastAttemptKey: "stale", Outcome: "accepted", AuditAction: "delivery_sent", OccurredAt: now,
	})
	if !errors.Is(err, repository.ErrSupplyChainOutboxConflict) {
		t.Fatalf("stale transition must conflict, got %v", err)
	}
	_, _, err = outboxRepository.ApplySupplyChainDeliveryTransition(ctx, repository.SupplyChainOutboxTransitionWrite{
		TenantID: 79, DeliveryID: delivery.ID, ExpectedStatus: "pending", ExpectedAttempts: 1, ExpectedLastAttemptKey: "attempt-1",
		NextStatus: "sent", Attempts: 1, LastAttemptKey: "attempt-2", Outcome: "unknown-outcome", AuditAction: "delivery_sent", OccurredAt: now,
	})
	if !errors.Is(err, repository.ErrSupplyChainOutboxInvalid) {
		t.Fatalf("invalid outcome must be rejected, got %v", err)
	}
	var stored model.SupplyChainOutboxDelivery
	if err := database.WithContext(ctx).First(&stored, "tenant_id = ? AND id = ?", 79, delivery.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.LastAttemptKey != "attempt-1" || stored.AttemptCount != 1 {
		t.Fatalf("failed transition must not mutate delivery: %+v", stored)
	}
	var historyCount int64
	if err := database.WithContext(ctx).Model(&model.SupplyChainOutboxDeliveryHistory{}).Where("tenant_id = ? AND delivery_id = ?", 79, delivery.ID).Count(&historyCount).Error; err != nil {
		t.Fatal(err)
	}
	if historyCount != 1 {
		t.Fatalf("only successful transition should persist history, got %d", historyCount)
	}
	_, _, err = outboxRepository.ApplySupplyChainDeliveryTransition(ctx, repository.SupplyChainOutboxTransitionWrite{
		TenantID: 80, DeliveryID: delivery.ID, ExpectedStatus: "pending", ExpectedAttempts: 1, ExpectedLastAttemptKey: "attempt-1",
		NextStatus: "sent", Attempts: 1, LastAttemptKey: "attempt-2", Outcome: "accepted", AuditAction: "delivery_sent", OccurredAt: now,
	})
	if !errors.Is(err, repository.ErrSupplyChainOutboxUnavailable) {
		t.Fatalf("tenant mismatch must fail closed, got %v", err)
	}
}
