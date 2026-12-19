package repository_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"gorm.io/gorm"
	"hivemtk-user/internal/migration/migrations"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func newSupplyChainOutboxDeliveryFixture(t *testing.T, tenantID uint) (*model.SupplyChainOutboxDelivery, string, context.Context, *gorm.DB) {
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
	if err := migrations.NewSupplyChainManualDeliveryReconciliationMigration(database).Up(ctx); err != nil {
		t.Fatal(err)
	}
	fixtureSuffix := fmt.Sprintf("-%d-%d", tenantID, time.Now().UnixNano())
	buyer := model.SupplyChainItem{ID: "outbox-buyer" + fixtureSuffix, TenantID: tenantID, CustomerID: "outbox-customer-buyer" + fixtureSuffix, Role: model.SupplyChainRoleBuyer}
	seller := model.SupplyChainItem{ID: "outbox-seller" + fixtureSuffix, TenantID: tenantID, CustomerID: "outbox-customer-seller" + fixtureSuffix, Role: model.SupplyChainRoleSeller}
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
	pair := model.SupplyChainMatchPair{ID: "outbox-pair" + fixtureSuffix, TenantID: tenantID, BuyerItemID: buyer.ID, BuyerRevision: 1, SellerItemID: seller.ID, SellerRevision: 1}
	if err := database.WithContext(ctx).Create(&pair).Error; err != nil {
		t.Fatal(err)
	}
	notification := model.SupplyChainNotificationEvent{ID: "outbox-notification" + fixtureSuffix, TenantID: tenantID, PairID: pair.ID, ChannelAccountID: "outbox-account" + fixtureSuffix, ViewLevel: "safe_task"}
	if err := database.WithContext(ctx).Create(&notification).Error; err != nil {
		t.Fatal(err)
	}
	recipient := model.SupplyChainNotificationRecipient{
		TenantID: tenantID, NotificationID: notification.ID, EmployeeUserID: 29,
		ChannelIdentity: "outbox-identity" + fixtureSuffix, IdentityVersion: 1,
	}
	if err := database.WithContext(ctx).Create(&recipient).Error; err != nil {
		t.Fatal(err)
	}
	delivery := model.SupplyChainOutboxDelivery{TenantID: tenantID, RecipientID: recipient.ID, IdempotencyKey: "outbox-key" + fixtureSuffix, Status: "pending"}
	if err := database.WithContext(ctx).Create(&delivery).Error; err != nil {
		t.Fatal(err)
	}
	return &delivery, notification.ID, ctx, database
}

func TestSupplyChainOutboxDeliveryRepository_SynchronizesNotificationEventStatus(t *testing.T) {
	delivery, notificationID, ctx, database := newSupplyChainOutboxDeliveryFixture(t, 78)
	secondRecipient := model.SupplyChainNotificationRecipient{
		TenantID: 78, NotificationID: notificationID, EmployeeUserID: 30,
		ChannelIdentity: "outbox-identity-2" + notificationID, IdentityVersion: 1,
	}
	if err := database.WithContext(ctx).Create(&secondRecipient).Error; err != nil {
		t.Fatal(err)
	}
	secondDelivery := model.SupplyChainOutboxDelivery{TenantID: 78, RecipientID: secondRecipient.ID, IdempotencyKey: "outbox-key-2" + notificationID, Status: "pending"}
	if err := database.WithContext(ctx).Create(&secondDelivery).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	outboxRepository := repository.NewSupplyChainOutboxDeliveryRepositoryWithDB(database)
	for _, currentDelivery := range []*model.SupplyChainOutboxDelivery{delivery, &secondDelivery} {
		updated, _, err := outboxRepository.ApplySupplyChainDeliveryTransition(ctx, repository.SupplyChainOutboxTransitionWrite{
			TenantID: 78, DeliveryID: currentDelivery.ID, ExpectedStatus: "pending", ExpectedAttempts: 0, ExpectedLastAttemptKey: "",
			NextStatus: "sent", Attempts: 1, LastAttemptKey: "attempt-" + currentDelivery.IdempotencyKey,
			Outcome: "sent", AuditAction: "delivery_sent", OccurredAt: now,
		})
		if err != nil {
			t.Fatalf("应用投递状态变更失败：%v", err)
		}
		if updated.Status != "sent" {
			t.Fatalf("投递状态应为 sent，实际为 %q", updated.Status)
		}
		var event model.SupplyChainNotificationEvent
		if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", 78, notificationID).First(&event).Error; err != nil {
			t.Fatal(err)
		}
		wantStatus := "pending"
		if currentDelivery.ID == secondDelivery.ID {
			wantStatus = "sent"
		}
		if event.Status != wantStatus {
			t.Fatalf("通知事件收件人投递聚合状态应为 %q，实际为 %q", wantStatus, event.Status)
		}
	}
}

func TestSupplyChainOutboxDeliveryRepository_PreservesRevokedNotificationEventFailure(t *testing.T) {
	delivery, notificationID, ctx, database := newSupplyChainOutboxDeliveryFixture(t, 84)
	if err := database.WithContext(ctx).Model(&model.SupplyChainNotificationEvent{}).
		Where("tenant_id = ? AND id = ?", 84, notificationID).Update("status", "failed").Error; err != nil {
		t.Fatal(err)
	}
	_, _, err := repository.NewSupplyChainOutboxDeliveryRepositoryWithDB(database).ApplySupplyChainDeliveryTransition(ctx, repository.SupplyChainOutboxTransitionWrite{
		TenantID: 84, DeliveryID: delivery.ID, ExpectedStatus: "pending", ExpectedAttempts: 0, ExpectedLastAttemptKey: "",
		NextStatus: "sent", Attempts: 1, LastAttemptKey: "attempt-revoked-event",
		Outcome: "sent", AuditAction: "delivery_sent", OccurredAt: time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("应用投递状态变更失败：%v", err)
	}
	var event model.SupplyChainNotificationEvent
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", 84, notificationID).First(&event).Error; err != nil {
		t.Fatal(err)
	}
	if event.Status != "failed" {
		t.Fatalf("已撤销通知事件必须保持 failed，实际为 %q", event.Status)
	}
}

func TestSupplyChainOutboxDeliveryRepository_AggregatesNotificationEventTerminalStatuses(t *testing.T) {
	testCases := []struct {
		name             string
		firstStatus      string
		firstOutcome     string
		firstAuditAction string
		secondStatus     string
		wantEventStatus  string
	}{
		{name: "all failed", firstStatus: "failed", firstOutcome: "permanent", firstAuditAction: "delivery_failed", secondStatus: "failed", wantEventStatus: "failed"},
		{name: "unknown outcome", firstStatus: "sent", firstOutcome: "sent", firstAuditAction: "delivery_sent", secondStatus: "unknown", wantEventStatus: "unknown"},
		{name: "unknown suspends pending recipients", firstStatus: "unknown", firstOutcome: "timeout", firstAuditAction: "delivery_manual_reconciliation_required", secondStatus: "pending", wantEventStatus: "unknown"},
		{name: "partial success", firstStatus: "sent", firstOutcome: "sent", firstAuditAction: "delivery_sent", secondStatus: "failed", wantEventStatus: "sent"},
	}
	for index, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			tenantID := uint(81 + index)
			firstDelivery, notificationID, ctx, database := newSupplyChainOutboxDeliveryFixture(t, tenantID)
			secondRecipient := model.SupplyChainNotificationRecipient{
				TenantID: tenantID, NotificationID: notificationID, EmployeeUserID: 30,
				ChannelIdentity: "outbox-identity-2" + notificationID, IdentityVersion: 1,
			}
			if err := database.WithContext(ctx).Create(&secondRecipient).Error; err != nil {
				t.Fatal(err)
			}
			secondDelivery := model.SupplyChainOutboxDelivery{
				TenantID: tenantID, RecipientID: secondRecipient.ID,
				IdempotencyKey: "outbox-key-2" + notificationID, Status: testCase.secondStatus,
			}
			if err := database.WithContext(ctx).Create(&secondDelivery).Error; err != nil {
				t.Fatal(err)
			}
			_, _, err := repository.NewSupplyChainOutboxDeliveryRepositoryWithDB(database).ApplySupplyChainDeliveryTransition(ctx, repository.SupplyChainOutboxTransitionWrite{
				TenantID: tenantID, DeliveryID: firstDelivery.ID, ExpectedStatus: "pending", ExpectedAttempts: 0, ExpectedLastAttemptKey: "",
				NextStatus: testCase.firstStatus, Attempts: 1, LastAttemptKey: fmt.Sprintf("attempt-%d", tenantID),
				Outcome: testCase.firstOutcome, AuditAction: testCase.firstAuditAction,
				OccurredAt: time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC),
			})
			if err != nil {
				t.Fatalf("应用投递状态变更失败：%v", err)
			}
			var event model.SupplyChainNotificationEvent
			if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, notificationID).First(&event).Error; err != nil {
				t.Fatal(err)
			}
			if event.Status != testCase.wantEventStatus {
				t.Fatalf("事件状态应为 %q，实际为 %q", testCase.wantEventStatus, event.Status)
			}
		})
	}
}

func TestSupplyChainOutboxDeliveryRepository_AppliesTransitionAndHistoryAtomically(t *testing.T) {
	delivery, notificationID, ctx, database := newSupplyChainOutboxDeliveryFixture(t, 79)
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
	var event model.SupplyChainNotificationEvent
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", 79, notificationID).First(&event).Error; err != nil {
		t.Fatal(err)
	}
	if event.Status != "pending" {
		t.Fatalf("retryable delivery must keep the notification event pending, got %q", event.Status)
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

func TestSupplyChainOutboxDeliveryRepository_ManuallyResolvesUnknownWithoutRetry(t *testing.T) {
	delivery, notificationID, ctx, database := newSupplyChainOutboxDeliveryFixture(t, 85)
	ctx = tenant.WithTenantID(context.Background(), 85)
	if err := database.WithContext(ctx).AutoMigrate(&model.SystemUser{}); err != nil {
		t.Fatal(err)
	}
	adminUserID := uint(time.Now().UnixNano() % 1000000000)
	if err := database.WithContext(ctx).Create(&model.SystemUser{
		ID: adminUserID, TenantID: 85, Username: fmt.Sprintf("synthetic-admin-%d", adminUserID), Password: "synthetic",
		Role: model.SystemUserRoleAdmin, Status: 1, Enabled: true,
	}).Error; err != nil {
		t.Fatal(err)
	}
	nonAdminUserID := adminUserID + 1
	if err := database.WithContext(ctx).Create(&model.SystemUser{
		ID: nonAdminUserID, TenantID: 85, Username: fmt.Sprintf("synthetic-user-%d", nonAdminUserID), Password: "synthetic",
		Role: model.SystemUserRoleUser, Status: 1, Enabled: true,
	}).Error; err != nil {
		t.Fatal(err)
	}
	unknown, _, err := repository.NewSupplyChainOutboxDeliveryRepositoryWithDB(database).ApplySupplyChainDeliveryTransition(ctx, repository.SupplyChainOutboxTransitionWrite{
		TenantID: 85, DeliveryID: delivery.ID, ExpectedStatus: "pending", ExpectedAttempts: 0,
		NextStatus: "unknown", Attempts: 1, LastAttemptKey: "attempt-unknown", Outcome: "timeout",
		AuditAction: "delivery_manual_reconciliation_required", OccurredAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}
	resolved, history, err := repository.NewSupplyChainOutboxDeliveryRepositoryWithDB(database).ManuallyResolveUnknownSupplyChainDelivery(ctx, repository.SupplyChainOutboxManualResolutionWrite{
		TenantID: 85, DeliveryID: unknown.ID, ActorUserID: adminUserID, NextStatus: "delivered",
		Reason: "synthetic provider receipt verified", VerificationReference: "receipt://synthetic-85-1",
		OccurredAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("manual disposition failed: %v", err)
	}
	if resolved.Status != "delivered" || resolved.AttemptCount != unknown.AttemptCount || resolved.LastAttemptKey != unknown.LastAttemptKey {
		t.Fatalf("manual disposition must not schedule another send: before=%+v after=%+v", unknown, resolved)
	}
	if history.PreviousStatus != "unknown" || history.NextStatus != "delivered" || history.ActorUserID != adminUserID || history.Reason == "" || history.VerificationReference != "receipt://synthetic-85-1" {
		t.Fatalf("manual disposition audit is incomplete: %+v", history)
	}
	var event model.SupplyChainNotificationEvent
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", 85, notificationID).First(&event).Error; err != nil {
		t.Fatal(err)
	}
	if event.Status != "sent" {
		t.Fatalf("notification aggregate should reflect manually confirmed delivery, got %q", event.Status)
	}
	_, _, err = repository.NewSupplyChainOutboxDeliveryRepositoryWithDB(database).ManuallyResolveUnknownSupplyChainDelivery(ctx, repository.SupplyChainOutboxManualResolutionWrite{
		TenantID: 85, DeliveryID: unknown.ID, ActorUserID: adminUserID, NextStatus: "delivered",
		Reason: "duplicate resolution", VerificationReference: "receipt://synthetic-85-1", OccurredAt: time.Now().UTC(),
	})
	if !errors.Is(err, repository.ErrSupplyChainOutboxConflict) {
		t.Fatalf("replaying a manual disposition must conflict, got %v", err)
	}
}

func TestSupplyChainOutboxDeliveryRepository_ManualResolutionRequiresAdminAndEvidence(t *testing.T) {
	delivery, _, ctx, database := newSupplyChainOutboxDeliveryFixture(t, 86)
	ctx = tenant.WithTenantID(context.Background(), 86)
	if err := database.WithContext(ctx).AutoMigrate(&model.SystemUser{}); err != nil {
		t.Fatal(err)
	}
	userIDs := []uint{uint(time.Now().UnixNano()%1000000000) + 100, uint(time.Now().UnixNano()%1000000000) + 200}
	for index, userID := range userIDs {
		role := model.SystemUserRoleUser
		if index == 1 {
			role = model.SystemUserRoleAdmin
		}
		if err := database.WithContext(ctx).Create(&model.SystemUser{
			ID: userID, TenantID: 86, Username: fmt.Sprintf("synthetic-reconcile-%d", userID), Password: "synthetic",
			Role: role, Status: 1, Enabled: true,
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	unknown, _, err := repository.NewSupplyChainOutboxDeliveryRepositoryWithDB(database).ApplySupplyChainDeliveryTransition(ctx, repository.SupplyChainOutboxTransitionWrite{
		TenantID: 86, DeliveryID: delivery.ID, ExpectedStatus: "pending", ExpectedAttempts: 0,
		NextStatus: "unknown", Attempts: 1, LastAttemptKey: "attempt-unknown", Outcome: "timeout",
		AuditAction: "delivery_manual_reconciliation_required", OccurredAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}
	adminUserID := userIDs[1]
	baseWrite := repository.SupplyChainOutboxManualResolutionWrite{
		TenantID: 86, DeliveryID: unknown.ID, ActorUserID: adminUserID, NextStatus: "failed",
		Reason: "synthetic provider confirmed rejection", VerificationReference: "receipt://synthetic-86-1", OccurredAt: time.Now().UTC(),
	}
	for _, testCase := range []struct {
		name  string
		ctx   context.Context
		write repository.SupplyChainOutboxManualResolutionWrite
		want  error
	}{
		{name: "non-admin", ctx: ctx, write: manualResolutionWriteWithActor(baseWrite, userIDs[0]), want: repository.ErrSupplyChainScopeAdminForbidden},
		{name: "wrong tenant", ctx: tenant.WithTenantID(context.Background(), 87), write: baseWrite, want: repository.ErrSupplyChainOutboxUnavailable},
		{name: "unsupported status", ctx: ctx, write: manualResolutionWriteWithStatus(baseWrite, "pending"), want: repository.ErrSupplyChainOutboxInvalid},
		{name: "empty reason", ctx: ctx, write: manualResolutionWriteWithReason(baseWrite, "  "), want: repository.ErrSupplyChainOutboxInvalid},
		{name: "empty verification reference", ctx: ctx, write: manualResolutionWriteWithReference(baseWrite, " "), want: repository.ErrSupplyChainOutboxInvalid},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			_, _, err := repository.NewSupplyChainOutboxDeliveryRepositoryWithDB(database).ManuallyResolveUnknownSupplyChainDelivery(testCase.ctx, testCase.write)
			if !errors.Is(err, testCase.want) {
				t.Fatalf("manual resolution error = %v, want %v", err, testCase.want)
			}
		})
	}
	var unchanged model.SupplyChainOutboxDelivery
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", 86, unknown.ID).First(&unchanged).Error; err != nil {
		t.Fatal(err)
	}
	if unchanged.Status != "unknown" || unchanged.AttemptCount != unknown.AttemptCount || unchanged.LastAttemptKey != unknown.LastAttemptKey {
		t.Fatalf("rejected resolutions must not mutate delivery: %+v", unchanged)
	}
}

func TestSupplyChainOutboxDeliveryRepository_ManualFailedResolutionPreservesRevokedEvent(t *testing.T) {
	delivery, notificationID, ctx, database := newSupplyChainOutboxDeliveryFixture(t, 88)
	ctx = tenant.WithTenantID(context.Background(), 88)
	if err := database.WithContext(ctx).AutoMigrate(&model.SystemUser{}); err != nil {
		t.Fatal(err)
	}
	adminUserID := uint(time.Now().UnixNano()%1000000000) + 300
	if err := database.WithContext(ctx).Create(&model.SystemUser{
		ID: adminUserID, TenantID: 88, Username: fmt.Sprintf("synthetic-reconcile-failed-%d", adminUserID), Password: "synthetic",
		Role: model.SystemUserRoleAdmin, Status: 1, Enabled: true,
	}).Error; err != nil {
		t.Fatal(err)
	}
	unknown, _, err := repository.NewSupplyChainOutboxDeliveryRepositoryWithDB(database).ApplySupplyChainDeliveryTransition(ctx, repository.SupplyChainOutboxTransitionWrite{
		TenantID: 88, DeliveryID: delivery.ID, ExpectedStatus: "pending", ExpectedAttempts: 0,
		NextStatus: "unknown", Attempts: 1, LastAttemptKey: "attempt-unknown", Outcome: "timeout",
		AuditAction: "delivery_manual_reconciliation_required", OccurredAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Model(&model.SupplyChainNotificationEvent{}).
		Where("tenant_id = ? AND id = ?", 88, notificationID).Update("status", "failed").Error; err != nil {
		t.Fatal(err)
	}
	resolved, history, err := repository.NewSupplyChainOutboxDeliveryRepositoryWithDB(database).ManuallyResolveUnknownSupplyChainDelivery(ctx, repository.SupplyChainOutboxManualResolutionWrite{
		TenantID: 88, DeliveryID: unknown.ID, ActorUserID: adminUserID, NextStatus: "failed",
		Reason: "synthetic provider confirmed rejection", VerificationReference: "receipt://synthetic-88-1", OccurredAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Status != "failed" || resolved.AttemptCount != unknown.AttemptCount || resolved.LastAttemptKey != unknown.LastAttemptKey {
		t.Fatalf("manual failure must not schedule another send: before=%+v after=%+v", unknown, resolved)
	}
	if history.Outcome != "manual-failed" || history.FailureCode != "delivery_manually_confirmed_failed" || history.ActorUserID != adminUserID {
		t.Fatalf("manual failure audit is incomplete: %+v", history)
	}
	var event model.SupplyChainNotificationEvent
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", 88, notificationID).First(&event).Error; err != nil {
		t.Fatal(err)
	}
	if event.Status != "failed" {
		t.Fatalf("manual resolution must preserve the revoked event terminal status, got %q", event.Status)
	}
}

func manualResolutionWriteWithActor(write repository.SupplyChainOutboxManualResolutionWrite, actorID uint) repository.SupplyChainOutboxManualResolutionWrite {
	write.ActorUserID = actorID
	return write
}

func manualResolutionWriteWithStatus(write repository.SupplyChainOutboxManualResolutionWrite, status string) repository.SupplyChainOutboxManualResolutionWrite {
	write.NextStatus = status
	return write
}

func manualResolutionWriteWithReason(write repository.SupplyChainOutboxManualResolutionWrite, reason string) repository.SupplyChainOutboxManualResolutionWrite {
	write.Reason = reason
	return write
}

func manualResolutionWriteWithReference(write repository.SupplyChainOutboxManualResolutionWrite, reference string) repository.SupplyChainOutboxManualResolutionWrite {
	write.VerificationReference = reference
	return write
}
