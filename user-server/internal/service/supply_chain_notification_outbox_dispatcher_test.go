package service

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"hivemtk-user/internal/migration/migrations"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

type supplyChainDispatcherSenderStub struct {
	requests []SupplyChainOutboxSendRequest
	send     func(SupplyChainOutboxSendRequest) (SupplyChainOutboxSendResult, error)
}

func (stub *supplyChainDispatcherSenderStub) Send(_ context.Context, request SupplyChainOutboxSendRequest) (SupplyChainOutboxSendResult, error) {
	stub.requests = append(stub.requests, request)
	if stub.send != nil {
		return stub.send(request)
	}
	return SupplyChainOutboxSendResult{Outcome: SupplyChainDeliveryOutcomeAccepted}, nil
}

func (fixture *supplyChainRuntimeFixture) publishPendingOutbox(t *testing.T) []model.SupplyChainOutboxDelivery {
	t.Helper()
	return fixture.publishPendingOutboxDeliveries(t, 2)
}

func (fixture *supplyChainRuntimeFixture) publishPendingOutboxDeliveries(t *testing.T, expected int) []model.SupplyChainOutboxDelivery {
	t.Helper()
	worker := NewSupplyChainMatchWorker(fixture.config(&supplyChainWorkerVisibilityStub{}))
	result, err := worker.RunTaskMatch(fixture.context(), fixture.tenantID, fixture.task.ID)
	if err != nil || result == nil || len(result.Publications) != 1 {
		t.Fatalf("prepare pending outbox: result=%+v err=%v", result, err)
	}
	var deliveries []model.SupplyChainOutboxDelivery
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ?", fixture.tenantID).Order("id ASC").Find(&deliveries).Error; err != nil {
		t.Fatal(err)
	}
	if len(deliveries) != expected {
		t.Fatalf("expected %d pending outbox rows, got %d", expected, len(deliveries))
	}
	return deliveries
}

func newSupplyChainAutoOwnerOutboxFixture(t *testing.T) *supplyChainRuntimeFixture {
	t.Helper()
	fixture := newSupplyChainRuntimeFixture(t)
	if err := fixture.db.WithContext(fixture.ctx).AutoMigrate(&model.EmployeeNotifyPreference{}); err != nil {
		t.Fatal(err)
	}
	autoGroupID := repository.SupplyChainAutoGroupID(fixture.tenantID)
	if err := fixture.db.WithContext(fixture.ctx).Create(&model.SupplyChainAccountNotificationGroup{
		TenantID: fixture.tenantID, GroupID: autoGroupID, Version: 1, CreatedBy: fixture.admin.ID,
	}).Error; err != nil {
		t.Fatal(err)
	}
	ownerIDs := model.JSONStrings{strconv.FormatUint(uint64(fixture.employee.ID), 10)}
	if err := fixture.db.WithContext(fixture.ctx).Model(&model.ChannelAccount{}).
		Where("tenant_id = ? AND id IN ?", fixture.tenantID, []uint{fixture.buyerAccount.ID, fixture.sellerAccount.ID}).
		Update("owner_user_ids", ownerIDs).Error; err != nil {
		t.Fatal(err)
	}
	if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainAccountBinding{}).
		Where("tenant_id = ?", fixture.tenantID).
		Updates(map[string]any{"account_group_id": autoGroupID, "account_group_version": 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainAccountGroupAssignment{}).
		Where("tenant_id = ?", fixture.tenantID).
		Updates(map[string]any{"group_id": autoGroupID, "group_version": 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainMatchScopeAuthorization{}).
		Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.scope.ID).
		Updates(map[string]any{"granted_to_group_id": autoGroupID, "group_version": 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainTask{}).
		Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.task.ID).
		Updates(map[string]any{"account_group_id": autoGroupID, "account_group_version": 1}).Error; err != nil {
		t.Fatal(err)
	}
	return fixture
}

func (fixture *supplyChainRuntimeFixture) dispatcherConfig(sender SupplyChainOutboxSender, visibility SupplyChainNotificationVisibilityAuthorizer, now time.Time) SupplyChainOutboxDispatcherConfig {
	return SupplyChainOutboxDispatcherConfig{
		Enabled: true,
		Store:   repository.NewSupplyChainOutboxDispatchRepositoryWithDB(fixture.db),
		Sender:  sender, VisibilityAuthorizer: visibility, Now: func() time.Time { return now },
		LiveVerifier: repository.NewSupplyChainNotificationLiveVerifierWithDB(fixture.db),
		MaxAttempts:  3,
		Backoff:      SupplyChainDeliveryBackoff{BaseDelay: time.Minute, Multiplier: 2, MaxDelay: 5 * time.Minute},
		BatchSize:    50,
	}
}

func (fixture *supplyChainRuntimeFixture) outboxDeliveries(t *testing.T) []model.SupplyChainOutboxDelivery {
	t.Helper()
	var deliveries []model.SupplyChainOutboxDelivery
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ?", fixture.tenantID).Order("id ASC").Find(&deliveries).Error; err != nil {
		t.Fatal(err)
	}
	return deliveries
}

func TestSupplyChainOutboxDispatcherDisabledFailsClosedWithoutSending(t *testing.T) {
	fixture := newSupplyChainRuntimeFixture(t)
	deliveries := fixture.publishPendingOutbox(t)
	sender := &supplyChainDispatcherSenderStub{}
	dispatcher := NewSupplyChainOutboxDispatcher(SupplyChainOutboxDispatcherConfig{})
	report, err := dispatcher.RunOnce(fixture.context(), fixture.tenantID)
	if !errors.Is(err, ErrSupplyChainOutboxDispatcherDisabled) {
		t.Fatalf("disabled dispatcher must fail closed, got %v", err)
	}
	if report.Listed != 0 || len(sender.requests) != 0 {
		t.Fatalf("disabled dispatcher must not list or send, report=%+v", report)
	}
	stored := fixture.outboxDeliveries(t)
	for index := range stored {
		if stored[index].ID != deliveries[index].ID || stored[index].Status != "pending" || stored[index].AttemptCount != 0 {
			t.Fatalf("disabled dispatcher must leave pending outbox untouched: %+v", stored[index])
		}
	}
}

func TestSupplyChainOutboxDispatcherSendsOnceAndRecordsHistory(t *testing.T) {
	fixture := newSupplyChainRuntimeFixture(t)
	deliveries := fixture.publishPendingOutbox(t)
	sender := &supplyChainDispatcherSenderStub{}
	now := fixture.now.Add(time.Minute)
	dispatcher := NewSupplyChainOutboxDispatcher(fixture.dispatcherConfig(sender, &supplyChainWorkerVisibilityStub{}, now))
	report, err := dispatcher.RunOnce(fixture.context(), fixture.tenantID)
	if err != nil {
		t.Fatalf("run dispatcher: %v", err)
	}
	if report.Listed != 2 || report.Sent != 2 || report.Blocked != 0 || report.Failed != 0 || len(sender.requests) != 2 {
		t.Fatalf("unexpected dispatch report %+v requests=%d", report, len(sender.requests))
	}
	for _, request := range sender.requests {
		if request.Channel != SupplyChainNotificationChannelWeCom || request.ChannelIdentity != fixture.employee.WeComUserID ||
			request.IdempotencyKey == "" || request.AttemptKey == "" || request.Title == "" ||
			!strings.Contains(request.Body, "/supply-chain/notifications/") || request.TemplateVersion != 1 {
			t.Fatalf("sender request must bind rendered safe notification and idempotency: %+v", request)
		}
	}
	stored := fixture.outboxDeliveries(t)
	for index := range stored {
		if stored[index].ID != deliveries[index].ID || stored[index].Status != "sent" || stored[index].AttemptCount != 1 ||
			stored[index].LastAttemptKey == "" || stored[index].NextAttemptAt != nil {
			t.Fatalf("accepted send must become sent with attempt key: %+v", stored[index])
		}
	}
	var histories []model.SupplyChainOutboxDeliveryHistory
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ?", fixture.tenantID).Order("id ASC").Find(&histories).Error; err != nil {
		t.Fatal(err)
	}
	if len(histories) != 2 {
		t.Fatalf("expected two delivery history rows, got %d", len(histories))
	}
	for _, history := range histories {
		if history.PreviousStatus != "pending" || history.NextStatus != "sent" || history.Outcome != string(SupplyChainDeliveryOutcomeAccepted) ||
			history.AuditAction != SupplyChainDeliveryAuditSent || history.Attempts != 1 || history.FailureCode != "" {
			t.Fatalf("unexpected delivery history %+v", history)
		}
	}
	second, err := dispatcher.RunOnce(fixture.context(), fixture.tenantID)
	if err != nil {
		t.Fatalf("second dispatch run: %v", err)
	}
	if second.Listed != 0 || len(sender.requests) != 2 {
		t.Fatalf("sent deliveries must not replay, report=%+v requests=%d", second, len(sender.requests))
	}
}

func TestSupplyChainOutboxDispatcherConfirmedBecomesDelivered(t *testing.T) {
	fixture := newSupplyChainRuntimeFixture(t)
	fixture.publishPendingOutbox(t)
	sender := &supplyChainDispatcherSenderStub{send: func(SupplyChainOutboxSendRequest) (SupplyChainOutboxSendResult, error) {
		return SupplyChainOutboxSendResult{Outcome: SupplyChainDeliveryOutcomeConfirmed}, nil
	}}
	dispatcher := NewSupplyChainOutboxDispatcher(fixture.dispatcherConfig(sender, &supplyChainWorkerVisibilityStub{}, fixture.now.Add(time.Minute)))
	report, err := dispatcher.RunOnce(fixture.context(), fixture.tenantID)
	if err != nil || report.Delivered != 2 {
		t.Fatalf("confirmed outcome must become delivered, report=%+v err=%v", report, err)
	}
	for _, delivery := range fixture.outboxDeliveries(t) {
		if delivery.Status != "delivered" || delivery.FailureCode != "" {
			t.Fatalf("unexpected delivered state %+v", delivery)
		}
	}
}

func TestSupplyChainOutboxDispatcherRetriesPendingThenSendsWithSameIdempotencyKey(t *testing.T) {
	fixture := newSupplyChainRuntimeFixture(t)
	fixture.publishPendingOutbox(t)
	calls := 0
	sender := &supplyChainDispatcherSenderStub{send: func(SupplyChainOutboxSendRequest) (SupplyChainOutboxSendResult, error) {
		calls++
		if calls <= 2 {
			return SupplyChainOutboxSendResult{Outcome: SupplyChainDeliveryOutcomeFailedRetryable, Reason: "synthetic_retryable"}, nil
		}
		return SupplyChainOutboxSendResult{Outcome: SupplyChainDeliveryOutcomeAccepted}, nil
	}}
	now := fixture.now.Add(time.Minute)
	dispatcher := NewSupplyChainOutboxDispatcher(fixture.dispatcherConfig(sender, &supplyChainWorkerVisibilityStub{}, now))
	report, err := dispatcher.RunOnce(fixture.context(), fixture.tenantID)
	if err != nil || report.Retried != 2 || len(sender.requests) != 2 {
		t.Fatalf("retryable outcome must schedule pending retry, report=%+v err=%v", report, err)
	}
	for _, delivery := range fixture.outboxDeliveries(t) {
		if delivery.Status != "pending" || delivery.AttemptCount != 1 || delivery.NextAttemptAt == nil || !delivery.NextAttemptAt.After(now) ||
			delivery.FailureCode != SupplyChainDeliveryFailureRetryable {
			t.Fatalf("unexpected retry state %+v", delivery)
		}
	}
	notDue := NewSupplyChainOutboxDispatcher(fixture.dispatcherConfig(sender, &supplyChainWorkerVisibilityStub{}, now.Add(30*time.Second)))
	early, err := notDue.RunOnce(fixture.context(), fixture.tenantID)
	if err != nil || early.Listed != 0 || len(sender.requests) != 2 {
		t.Fatalf("future retry must not be listed, report=%+v err=%v", early, err)
	}
	due := NewSupplyChainOutboxDispatcher(fixture.dispatcherConfig(sender, &supplyChainWorkerVisibilityStub{}, now.Add(2*time.Minute)))
	retried, err := due.RunOnce(fixture.context(), fixture.tenantID)
	if err != nil || retried.Sent != 2 || len(sender.requests) != 4 {
		t.Fatalf("due retry must send, report=%+v err=%v", retried, err)
	}
	if sender.requests[0].IdempotencyKey != sender.requests[2].IdempotencyKey ||
		sender.requests[1].IdempotencyKey != sender.requests[3].IdempotencyKey ||
		sender.requests[0].AttemptKey == sender.requests[2].AttemptKey {
		t.Fatalf("retry must keep business idempotency key with new attempt key: %+v", sender.requests)
	}
	for _, delivery := range fixture.outboxDeliveries(t) {
		if delivery.Status != "sent" || delivery.AttemptCount != 2 || delivery.NextAttemptAt != nil {
			t.Fatalf("second attempt must become sent: %+v", delivery)
		}
	}
}

func TestSupplyChainOutboxDispatcherUnknownIsTerminalManualReconciliation(t *testing.T) {
	fixture := newSupplyChainRuntimeFixture(t)
	fixture.publishPendingOutbox(t)
	pairsBefore := fixture.count(&model.SupplyChainMatchPair{})
	contributionsBefore := fixture.count(&model.SupplyChainRecommendationContribution{})
	sender := &supplyChainDispatcherSenderStub{send: func(SupplyChainOutboxSendRequest) (SupplyChainOutboxSendResult, error) {
		return SupplyChainOutboxSendResult{Outcome: SupplyChainDeliveryOutcomeTimeout, Reason: "synthetic_timeout"}, nil
	}}
	now := fixture.now.Add(time.Minute)
	dispatcher := NewSupplyChainOutboxDispatcher(fixture.dispatcherConfig(sender, &supplyChainWorkerVisibilityStub{}, now))
	report, err := dispatcher.RunOnce(fixture.context(), fixture.tenantID)
	if err != nil || report.Unknown != 2 || len(sender.requests) != 2 {
		t.Fatalf("timeout must become unknown, report=%+v err=%v", report, err)
	}
	for _, delivery := range fixture.outboxDeliveries(t) {
		if delivery.Status != "unknown" || delivery.AttemptCount != 1 || delivery.FailureCode != SupplyChainDeliveryFailureTimeout {
			t.Fatalf("unexpected unknown delivery %+v", delivery)
		}
	}
	var histories []model.SupplyChainOutboxDeliveryHistory
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ?", fixture.tenantID).Order("id ASC").Find(&histories).Error; err != nil {
		t.Fatal(err)
	}
	for _, history := range histories {
		if history.NextStatus != "unknown" || history.AuditAction != SupplyChainDeliveryAuditManualReconciliation {
			t.Fatalf("unknown history must require manual reconciliation: %+v", history)
		}
	}
	second, err := dispatcher.RunOnce(fixture.context(), fixture.tenantID)
	if err != nil || second.Listed != 0 || len(sender.requests) != 2 {
		t.Fatalf("unknown must not auto replay, report=%+v err=%v", second, err)
	}
	if fixture.count(&model.SupplyChainMatchPair{}) != pairsBefore ||
		fixture.count(&model.SupplyChainRecommendationContribution{}) != contributionsBefore {
		t.Fatal("dispatch ACK or unknown must not create or mutate pair/contribution facts")
	}
}

func TestSupplyChainOutboxDispatcherSenderNotSendableFailsVisibly(t *testing.T) {
	fixture := newSupplyChainRuntimeFixture(t)
	fixture.publishPendingOutbox(t)
	sender := &supplyChainDispatcherSenderStub{send: func(SupplyChainOutboxSendRequest) (SupplyChainOutboxSendResult, error) {
		return SupplyChainOutboxSendResult{NotSendable: true, Reason: "channel_transport_unavailable"}, nil
	}}
	now := fixture.now.Add(time.Minute)
	dispatcher := NewSupplyChainOutboxDispatcher(fixture.dispatcherConfig(sender, &supplyChainWorkerVisibilityStub{}, now))
	report, err := dispatcher.RunOnce(fixture.context(), fixture.tenantID)
	if err != nil || report.Blocked != 2 || report.Failed != 2 || report.Sent != 0 {
		t.Fatalf("unsendable channel must fail visibly without fake success, report=%+v err=%v", report, err)
	}
	for _, delivery := range fixture.outboxDeliveries(t) {
		if delivery.Status != "failed" || delivery.AttemptCount != 1 || delivery.LastAttemptKey == "" || delivery.FailureCode != SupplyChainDeliveryFailurePermanent {
			t.Fatalf("unsendable delivery must become terminal failed with visible code: %+v", delivery)
		}
	}
	var histories []model.SupplyChainOutboxDeliveryHistory
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ?", fixture.tenantID).Order("id ASC").Find(&histories).Error; err != nil {
		t.Fatal(err)
	}
	if len(histories) != 2 {
		t.Fatalf("blocked send must write blocked failure history, got %d", len(histories))
	}
	for _, history := range histories {
		if history.Outcome != string(SupplyChainDeliveryOutcomePermanent) || history.FailureCode != SupplyChainDeliveryFailurePermanent ||
			history.AuditAction != SupplyChainDeliveryAuditFailedTerminal || !strings.HasPrefix(history.Reason, "blocked_channel_transport_unavailable") {
			t.Fatalf("blocked failure history mismatch: %+v", history)
		}
	}
}

func TestSupplyChainOutboxDispatcherPreflightRechecksGroupScopeACLAndItemValidity(t *testing.T) {
	t.Run("group version changed", func(t *testing.T) {
		fixture := newSupplyChainRuntimeFixture(t)
		fixture.publishPendingOutbox(t)
		if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainAccountNotificationGroup{}).
			Where("tenant_id = ? AND group_id = ?", fixture.tenantID, fixture.group.GroupID).
			Update("version", fixture.group.Version+1).Error; err != nil {
			t.Fatal(err)
		}
		assertSupplyChainDispatcherPreflightDenied(t, fixture, &supplyChainWorkerVisibilityStub{})
	})
	t.Run("membership removed", func(t *testing.T) {
		fixture := newSupplyChainRuntimeFixture(t)
		fixture.publishPendingOutbox(t)
		if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ?", fixture.tenantID).
			Delete(&model.SupplyChainAccountGroupSnapshot{}).Error; err != nil {
			t.Fatal(err)
		}
		assertSupplyChainDispatcherPreflightDenied(t, fixture, &supplyChainWorkerVisibilityStub{})
	})
	t.Run("scope revoked", func(t *testing.T) {
		fixture := newSupplyChainRuntimeFixture(t)
		fixture.publishPendingOutbox(t)
		if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainMatchScopeAuthorization{}).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.scope.ID).
			Updates(map[string]any{"status": model.SupplyChainStatusRevoked, "version": fixture.scope.Version + 1}).Error; err != nil {
			t.Fatal(err)
		}
		assertSupplyChainDispatcherPreflightDenied(t, fixture, &supplyChainWorkerVisibilityStub{})
	})
	t.Run("item expired", func(t *testing.T) {
		fixture := newSupplyChainRuntimeFixture(t)
		fixture.publishPendingOutbox(t)
		if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainItem{}).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.sellerItem.ID).
			Update("valid_until", fixture.now.Add(-time.Minute)).Error; err != nil {
			t.Fatal(err)
		}
		assertSupplyChainDispatcherPreflightDenied(t, fixture, &supplyChainWorkerVisibilityStub{})
	})
	t.Run("unproven acl delivers generic safe task", func(t *testing.T) {
		fixture := newSupplyChainRuntimeFixture(t)
		fixture.publishPendingOutbox(t)
		pairsBefore := fixture.count(&model.SupplyChainMatchPair{})
		contributionsBefore := fixture.count(&model.SupplyChainRecommendationContribution{})
		sender := &supplyChainDispatcherSenderStub{}
		dispatcher := NewSupplyChainOutboxDispatcher(fixture.dispatcherConfig(sender, &supplyChainWorkerVisibilityStub{deny: true}, fixture.now.Add(time.Minute)))
		report, err := dispatcher.RunOnce(fixture.context(), fixture.tenantID)
		if err != nil {
			t.Fatal(err)
		}
		if report.Listed != 2 || report.Sent != 2 || report.Denied != 0 || report.Failed != 0 || len(sender.requests) != 2 {
			t.Fatalf("unproven object/source ACL must still allow generic safe task delivery: %+v requests=%d", report, len(sender.requests))
		}
		for _, request := range sender.requests {
			if request.Channel != SupplyChainNotificationChannelWeCom || request.ChannelIdentity != fixture.employee.WeComUserID ||
				request.IdempotencyKey == "" || request.AttemptKey == "" || request.Title == "" || request.TemplateVersion != 1 ||
				!strings.Contains(request.Body, "/supply-chain/notifications/") {
				t.Fatalf("invalid safe task request: %+v", request)
			}
		}
		stored := fixture.outboxDeliveries(t)
		for _, delivery := range stored {
			if delivery.Status != "sent" || delivery.AttemptCount != 1 ||
				delivery.LastAttemptKey == "" || delivery.FailureCode != "" || delivery.NextAttemptAt != nil {
				t.Fatalf("unexpected safe task delivery state: %+v", delivery)
			}
		}
		var histories []model.SupplyChainOutboxDeliveryHistory
		if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ?", fixture.tenantID).Order("id ASC").Find(&histories).Error; err != nil {
			t.Fatal(err)
		}
		if len(histories) != 2 {
			t.Fatalf("expected 2 safe task history rows, got %d", len(histories))
		}
		for _, history := range histories {
			if history.PreviousStatus != "pending" || history.NextStatus != "sent" ||
				history.Outcome != string(SupplyChainDeliveryOutcomeAccepted) ||
				history.AuditAction != SupplyChainDeliveryAuditSent || history.Attempts != 1 || history.FailureCode != "" {
				t.Fatalf("unexpected safe task history: %+v", history)
			}
		}
		if fixture.count(&model.SupplyChainMatchPair{}) != pairsBefore ||
			fixture.count(&model.SupplyChainRecommendationContribution{}) != contributionsBefore {
			t.Fatal("safe task delivery must not change pair or contribution state")
		}
	})
}

func assertSupplyChainDispatcherPreflightDenied(t *testing.T, fixture *supplyChainRuntimeFixture, visibility *supplyChainWorkerVisibilityStub) {
	t.Helper()
	sender := &supplyChainDispatcherSenderStub{}
	pairsBefore := fixture.count(&model.SupplyChainMatchPair{})
	contributionsBefore := fixture.count(&model.SupplyChainRecommendationContribution{})
	now := fixture.now.Add(time.Minute)
	dispatcher := NewSupplyChainOutboxDispatcher(fixture.dispatcherConfig(sender, visibility, now))
	report, err := dispatcher.RunOnce(fixture.context(), fixture.tenantID)
	if err != nil {
		t.Fatalf("dispatch preflight denial should not fail worker: %v", err)
	}
	if report.Denied != 2 || len(sender.requests) != 0 {
		t.Fatalf("preflight failure must deny without sender call, report=%+v requests=%d", report, len(sender.requests))
	}
	for _, delivery := range fixture.outboxDeliveries(t) {
		if delivery.Status != "failed" || delivery.AttemptCount != 1 || delivery.FailureCode != SupplyChainDeliveryFailurePermanent {
			t.Fatalf("preflight denial must become terminal failed: %+v", delivery)
		}
	}
	var histories []model.SupplyChainOutboxDeliveryHistory
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ?", fixture.tenantID).Find(&histories).Error; err != nil {
		t.Fatal(err)
	}
	if len(histories) != 2 {
		t.Fatalf("expected preflight denial history rows, got %d", len(histories))
	}
	for _, history := range histories {
		if history.AuditAction != SupplyChainDeliveryAuditFailedTerminal || !strings.HasPrefix(history.Reason, "preflight_") {
			t.Fatalf("preflight denial history mismatch: %+v", history)
		}
	}
	if fixture.count(&model.SupplyChainMatchPair{}) != pairsBefore ||
		fixture.count(&model.SupplyChainRecommendationContribution{}) != contributionsBefore {
		t.Fatal("preflight denial must not create or mutate pair/contribution facts")
	}
}

func TestSupplyChainOutboxDispatcherVisibleRevisionPreflight(t *testing.T) {
	upgradeItems := func(t *testing.T, fixture *supplyChainRuntimeFixture, current, substantive uint) {
		t.Helper()
		for _, itemID := range []string{fixture.buyerItem.ID, fixture.sellerItem.ID} {
			if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainItem{}).
				Where("tenant_id = ? AND id = ?", fixture.tenantID, itemID).
				Updates(map[string]any{"current_revision": current, "substantive_revision": substantive}).Error; err != nil {
				t.Fatal(err)
			}
			row := model.SupplyChainItemRevision{TenantID: fixture.tenantID, ItemID: itemID, Revision: current, Title: "revision", ProductServiceType: "抖音信息流投放", Description: "revision"}
			if err := fixture.db.WithContext(fixture.ctx).Create(&row).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Run("non-substantive revision keeps pending outbox sendable", func(t *testing.T) {
		fixture := newSupplyChainRuntimeFixture(t)
		fixture.publishPendingOutbox(t)
		upgradeItems(t, fixture, 2, 1)
		sender := &supplyChainDispatcherSenderStub{}
		dispatcher := NewSupplyChainOutboxDispatcher(fixture.dispatcherConfig(sender, &supplyChainWorkerVisibilityStub{}, fixture.now.Add(time.Minute)))
		report, err := dispatcher.RunOnce(fixture.context(), fixture.tenantID)
		if err != nil {
			t.Fatal(err)
		}
		if report.Listed != 2 || report.Sent != 2 || report.Denied != 0 || report.Failed != 0 || len(sender.requests) != 2 {
			t.Fatalf("visible revision one must pass preflight after non-substantive revision: %+v requests=%d", report, len(sender.requests))
		}
	})
	t.Run("substantive revision rejects old pair preflight", func(t *testing.T) {
		fixture := newSupplyChainRuntimeFixture(t)
		fixture.publishPendingOutbox(t)
		upgradeItems(t, fixture, 3, 3)
		assertSupplyChainDispatcherPreflightDenied(t, fixture, &supplyChainWorkerVisibilityStub{})
	})
}

func TestSupplyChainOutboxDispatcherRequiresVisibilityAuthorizer(t *testing.T) {
	fixture := newSupplyChainRuntimeFixture(t)
	fixture.publishPendingOutbox(t)
	sender := &supplyChainDispatcherSenderStub{}
	config := fixture.dispatcherConfig(sender, nil, fixture.now.Add(time.Minute))
	report, err := NewSupplyChainOutboxDispatcher(config).RunOnce(fixture.context(), fixture.tenantID)
	if !errors.Is(err, ErrSupplyChainOutboxDispatcherUnavailable) {
		t.Fatalf("missing visibility authorizer must fail closed, got %v", err)
	}
	if report.Listed != 0 || len(sender.requests) != 0 {
		t.Fatalf("unavailable dispatcher must not send, report=%+v", report)
	}
	for _, delivery := range fixture.outboxDeliveries(t) {
		if delivery.Status != "pending" || delivery.AttemptCount != 0 {
			t.Fatalf("unavailable dispatcher must leave pending untouched: %+v", delivery)
		}
	}
}

func TestSupplyChainOutboxDispatcherRendersFrozenArchivedTemplate(t *testing.T) {
	fixture := newSupplyChainRuntimeFixture(t)
	fixture.publishPendingOutbox(t)
	variables := []SupplyChainNotificationVariableSchema{{
		Name: SupplyChainNotificationDispatchVariableDetailURL, Type: SupplyChainNotificationVariableTypeLink,
		Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 256,
	}}
	raw, err := json.Marshal(variables)
	if err != nil {
		fixture.t.Fatal(err)
	}
	fixture.create(&model.SupplyChainNotificationTemplateRevision{
		ID: "worker-template-wecom-2", TenantID: fixture.tenantID, TemplateKey: "wecom", Version: 2,
		Title: "二号模板标题", Body: "二号模板 {{ detail_url }}",
		VariableSchemaJSON: string(raw), SensitivityPolicy: "internal", Status: "active", CreatedBy: fixture.admin.ID,
	})
	if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainNotificationTemplateState{}).
		Where("tenant_id = ? AND template_key = ?", fixture.tenantID, "wecom").
		Updates(map[string]any{"active_version": 2, "version": 2}).Error; err != nil {
		t.Fatal(err)
	}
	if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainNotificationTemplateRevision{}).
		Where("tenant_id = ? AND template_key = ? AND version = ?", fixture.tenantID, "wecom", 1).
		Update("status", "archived").Error; err != nil {
		t.Fatal(err)
	}
	sender := &supplyChainDispatcherSenderStub{}
	dispatcher := NewSupplyChainOutboxDispatcher(fixture.dispatcherConfig(sender, &supplyChainWorkerVisibilityStub{}, fixture.now.Add(time.Minute)))
	report, err := dispatcher.RunOnce(fixture.context(), fixture.tenantID)
	if err != nil {
		t.Fatal(err)
	}
	if report.Listed != 2 || report.Sent != 2 || report.Denied != 0 || report.Failed != 0 {
		t.Fatalf("pending events frozen on archived revision must still deliver: %+v", report)
	}
	for _, request := range sender.requests {
		if request.TemplateVersion != 1 || !strings.Contains(request.Body, "/supply-chain/notifications/") {
			t.Fatalf("frozen template must render the pinned revision: %+v", request)
		}
	}
}

func TestSupplyChainOutboxDispatcherRejectsDisabledTemplateState(t *testing.T) {
	fixture := newSupplyChainRuntimeFixture(t)
	fixture.publishPendingOutbox(t)
	if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainNotificationTemplateState{}).
		Where("tenant_id = ? AND template_key = ?", fixture.tenantID, "wecom").
		Updates(map[string]any{"disabled": true, "version": 2}).Error; err != nil {
		t.Fatal(err)
	}
	sender := &supplyChainDispatcherSenderStub{}
	dispatcher := NewSupplyChainOutboxDispatcher(fixture.dispatcherConfig(sender, &supplyChainWorkerVisibilityStub{}, fixture.now.Add(time.Minute)))
	report, err := dispatcher.RunOnce(fixture.context(), fixture.tenantID)
	if err != nil {
		t.Fatal(err)
	}
	if report.Listed != 2 || report.Denied != 2 || report.Sent != 0 || len(sender.requests) != 0 {
		t.Fatalf("disabled template state must deny pending outbox: report=%+v requests=%d", report, len(sender.requests))
	}
	for _, delivery := range fixture.outboxDeliveries(t) {
		if delivery.Status != "failed" || delivery.AttemptCount != 1 || delivery.FailureCode != SupplyChainDeliveryFailurePermanent {
			t.Fatalf("disabled template denial must become terminal failed: %+v", delivery)
		}
	}
	var histories []model.SupplyChainOutboxDeliveryHistory
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ?", fixture.tenantID).Find(&histories).Error; err != nil {
		t.Fatal(err)
	}
	if len(histories) != 2 {
		t.Fatalf("expected two denial history rows, got %d", len(histories))
	}
	for _, history := range histories {
		if history.Reason != "preflight_template_disabled" {
			t.Fatalf("disabled template denial reason mismatch: %+v", history)
		}
	}
}

func TestSupplyChainOutboxDispatcherAllowsPendingWhenTemplateStateMissing(t *testing.T) {
	fixture := newSupplyChainRuntimeFixture(t)
	fixture.publishPendingOutbox(t)
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND template_key = ?", fixture.tenantID, "wecom").
		Delete(&model.SupplyChainNotificationTemplateState{}).Error; err != nil {
		t.Fatal(err)
	}
	sender := &supplyChainDispatcherSenderStub{}
	dispatcher := NewSupplyChainOutboxDispatcher(fixture.dispatcherConfig(sender, &supplyChainWorkerVisibilityStub{}, fixture.now.Add(time.Minute)))
	report, err := dispatcher.RunOnce(fixture.context(), fixture.tenantID)
	if err != nil {
		t.Fatal(err)
	}
	if report.Listed != 2 || report.Sent != 2 || report.Denied != 0 || len(sender.requests) != 2 {
		t.Fatalf("missing template state must remain compatible: report=%+v requests=%d", report, len(sender.requests))
	}
}

func TestSupplyChainOutboxDispatcherRendersPascalCaseProductionSchema(t *testing.T) {
	fixture := newSupplyChainRuntimeFixture(t)
	fixture.publishPendingOutbox(t)
	productionSchema := `[{"Name":"buyer_summary","Type":"text","Required":true,"Sensitivity":"internal","MinLength":1,"MaxLength":1000},` +
		`{"Name":"seller_summary","Type":"text","Required":true,"Sensitivity":"internal","MinLength":1,"MaxLength":1000},` +
		`{"Name":"detail_url","Type":"link","Required":true,"Sensitivity":"internal","MinLength":1,"MaxLength":512}]`
	result := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainNotificationTemplateRevision{}).
		Where("tenant_id = ? AND template_key = ? AND version = ?", fixture.tenantID, "wecom", 1).
		Updates(map[string]any{
			"body":                 "需求 {{ buyer_summary }}，供给 {{ seller_summary }}，请登录 {{ detail_url }} 查看。",
			"variable_schema_json": productionSchema,
		})
	if result.Error != nil || result.RowsAffected != 1 {
		t.Fatalf("update production schema fixture failed: rows=%d err=%v", result.RowsAffected, result.Error)
	}
	sender := &supplyChainDispatcherSenderStub{}
	dispatcher := NewSupplyChainOutboxDispatcher(fixture.dispatcherConfig(sender, &supplyChainWorkerVisibilityStub{}, fixture.now.Add(time.Minute)))
	report, err := dispatcher.RunOnce(fixture.context(), fixture.tenantID)
	if err != nil {
		t.Fatal(err)
	}
	if report.Listed != 2 || report.Sent != 2 || report.Denied != 0 || len(sender.requests) != 2 {
		t.Fatalf("PascalCase production schema must render in outbox: report=%+v requests=%d", report, len(sender.requests))
	}
	for _, request := range sender.requests {
		if !strings.Contains(request.Body, "抖音信息流投放") || !strings.Contains(request.Body, "/supply-chain/notifications/") {
			t.Fatalf("PascalCase production schema rendered unexpected body: %+v", request)
		}
	}
}

func TestSupplyChainOutboxDispatcherRejectsDraftTemplate(t *testing.T) {
	fixture := newSupplyChainRuntimeFixture(t)
	fixture.publishPendingOutbox(t)
	if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainNotificationTemplateRevision{}).
		Where("tenant_id = ? AND template_key = ? AND version = ?", fixture.tenantID, "wecom", 1).
		Update("status", "draft").Error; err != nil {
		t.Fatal(err)
	}
	sender := &supplyChainDispatcherSenderStub{}
	dispatcher := NewSupplyChainOutboxDispatcher(fixture.dispatcherConfig(sender, &supplyChainWorkerVisibilityStub{}, fixture.now.Add(time.Minute)))
	report, err := dispatcher.RunOnce(fixture.context(), fixture.tenantID)
	if err != nil {
		t.Fatal(err)
	}
	if report.Denied == 0 || report.Sent != 0 {
		t.Fatalf("draft revision frozen on event must be denied: %+v", report)
	}
	for _, delivery := range fixture.outboxDeliveries(t) {
		if delivery.Status != "failed" || delivery.FailureCode != "delivery_permanent_failure" {
			t.Fatalf("draft revision must be denied terminally with preflight_template_unavailable reason: %+v", delivery)
		}
		var histories []model.SupplyChainOutboxDeliveryHistory
		if err := fixture.db.WithContext(fixture.ctx).
			Where("tenant_id = ?", fixture.tenantID).Find(&histories).Error; err != nil {
			t.Fatal(err)
		}
		for _, history := range histories {
			if history.Reason != "preflight_template_unavailable" {
				t.Fatalf("draft revision denial must record template_unavailable reason: %+v", history)
			}
		}
	}
}

func updateSupplyChainDispatcherSummaryTemplate(t *testing.T, fixture *supplyChainRuntimeFixture) {
	t.Helper()
	variables := []SupplyChainNotificationVariableSchema{
		{Name: SupplyChainNotificationDispatchVariableDetailURL, Type: SupplyChainNotificationVariableTypeLink, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 256},
		{Name: "buyer_summary", Type: SupplyChainNotificationVariableTypeString, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 1024},
		{Name: "seller_summary", Type: SupplyChainNotificationVariableTypeString, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 1024},
	}
	raw, err := json.Marshal(variables)
	if err != nil {
		t.Fatal(err)
	}
	result := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainNotificationTemplateRevision{}).
		Where("tenant_id = ? AND template_key = ? AND version = ?", fixture.tenantID, "wecom", 1).
		Updates(map[string]any{
			"body":                 "需求 {{ buyer_summary }}，匹配供给 {{ seller_summary }}，请登录 {{ detail_url }} 查看。",
			"variable_schema_json": string(raw),
		})
	if result.Error != nil || result.RowsAffected != 1 {
		t.Fatalf("update summary template failed: rows=%d err=%v", result.RowsAffected, result.Error)
	}
}

func TestSupplyChainOutboxDispatcherSummaryTemplateFailsClosedWithoutVisibility(t *testing.T) {
	fixture := newSupplyChainRuntimeFixture(t)
	fixture.publishPendingOutbox(t)
	updateSupplyChainDispatcherSummaryTemplate(t, fixture)
	sender := &supplyChainDispatcherSenderStub{}
	dispatcher := NewSupplyChainOutboxDispatcher(fixture.dispatcherConfig(sender, &supplyChainWorkerVisibilityStub{deny: true}, fixture.now.Add(time.Minute)))
	report, err := dispatcher.RunOnce(fixture.context(), fixture.tenantID)
	if err != nil {
		t.Fatal(err)
	}
	if report.Listed != 2 || report.Denied != 2 || report.Sent != 0 || len(sender.requests) != 0 {
		t.Fatalf("summary template must fail closed without complete visibility: report=%+v requests=%d", report, len(sender.requests))
	}
	for _, delivery := range fixture.outboxDeliveries(t) {
		if delivery.Status != "failed" || delivery.AttemptCount != 1 || delivery.FailureCode != SupplyChainDeliveryFailurePermanent {
			t.Fatalf("summary visibility denial must become terminal failed: %+v", delivery)
		}
	}
}

func TestSupplyChainOutboxDispatcherSummaryTemplateRendersWhenVisibilityProven(t *testing.T) {
	fixture := newSupplyChainRuntimeFixture(t)
	fixture.publishPendingOutbox(t)
	updateSupplyChainDispatcherSummaryTemplate(t, fixture)
	sender := &supplyChainDispatcherSenderStub{}
	dispatcher := NewSupplyChainOutboxDispatcher(fixture.dispatcherConfig(sender, &supplyChainWorkerVisibilityStub{}, fixture.now.Add(time.Minute)))
	report, err := dispatcher.RunOnce(fixture.context(), fixture.tenantID)
	if err != nil {
		t.Fatal(err)
	}
	if report.Sent != 2 || report.Denied != 0 || len(sender.requests) != 2 {
		t.Fatalf("proven visibility must render summaries: report=%+v requests=%d", report, len(sender.requests))
	}
	for _, request := range sender.requests {
		if !strings.Contains(request.Body, "抖音信息流投放") || !strings.Contains(request.Body, "/supply-chain/notifications/") {
			t.Fatalf("summary template did not render expected summaries: %+v", request)
		}
	}
}

func TestSupplyChainOutboxDispatcherAutoOwnerSummaryRequiresCurrentOwnerAndSources(t *testing.T) {
	assertDenied := func(t *testing.T, fixture *supplyChainRuntimeFixture) {
		t.Helper()
		sender := &supplyChainDispatcherSenderStub{}
		dispatcher := NewSupplyChainOutboxDispatcher(fixture.dispatcherConfig(sender, &supplyChainWorkerVisibilityStub{deny: true}, fixture.now.Add(time.Minute)))
		report, err := dispatcher.RunOnce(fixture.context(), fixture.tenantID)
		if err != nil {
			t.Fatal(err)
		}
		if report.Listed != 1 || report.Denied != 1 || report.Sent != 0 || len(sender.requests) != 0 {
			t.Fatalf("auto owner summary without current owner/source must deny: report=%+v requests=%d", report, len(sender.requests))
		}
		for _, delivery := range fixture.outboxDeliveries(t) {
			if delivery.Status != "failed" || delivery.AttemptCount != 1 || delivery.FailureCode != SupplyChainDeliveryFailurePermanent {
				t.Fatalf("auto owner summary denial must become terminal failed: %+v", delivery)
			}
		}
	}
	t.Run("current owner and current sources sends summaries", func(t *testing.T) {
		fixture := newSupplyChainAutoOwnerOutboxFixture(t)
		fixture.publishPendingOutboxDeliveries(t, 1)
		updateSupplyChainDispatcherSummaryTemplate(t, fixture)
		sender := &supplyChainDispatcherSenderStub{}
		dispatcher := NewSupplyChainOutboxDispatcher(fixture.dispatcherConfig(sender, &supplyChainWorkerVisibilityStub{deny: true}, fixture.now.Add(time.Minute)))
		report, err := dispatcher.RunOnce(fixture.context(), fixture.tenantID)
		if err != nil {
			t.Fatal(err)
		}
		if report.Listed != 1 || report.Sent != 1 || report.Denied != 0 || len(sender.requests) != 1 {
			t.Fatalf("current auto owner must receive summaries: report=%+v requests=%d", report, len(sender.requests))
		}
		if !strings.Contains(sender.requests[0].Body, "抖音信息流投放") || !strings.Contains(sender.requests[0].Body, "/supply-chain/notifications/") {
			t.Fatalf("auto owner summary did not render expected content: %+v", sender.requests[0])
		}
	})
	t.Run("recalled source denies summaries", func(t *testing.T) {
		fixture := newSupplyChainAutoOwnerOutboxFixture(t)
		fixture.publishPendingOutboxDeliveries(t, 1)
		updateSupplyChainDispatcherSummaryTemplate(t, fixture)
		if err := fixture.db.WithContext(fixture.ctx).Model(&model.MessageHub{}).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.buyerHub.ID).
			Update("recalled_at", fixture.now).Error; err != nil {
			t.Fatal(err)
		}
		assertDenied(t, fixture)
	})
	t.Run("removed owner denies", func(t *testing.T) {
		fixture := newSupplyChainAutoOwnerOutboxFixture(t)
		fixture.publishPendingOutboxDeliveries(t, 1)
		updateSupplyChainDispatcherSummaryTemplate(t, fixture)
		if err := fixture.db.WithContext(fixture.ctx).Model(&model.ChannelAccount{}).
			Where("tenant_id = ? AND id IN ?", fixture.tenantID, []uint{fixture.buyerAccount.ID, fixture.sellerAccount.ID}).
			Update("owner_user_ids", model.JSONStrings{strconv.FormatUint(uint64(fixture.admin.ID), 10)}).Error; err != nil {
			t.Fatal(err)
		}
		assertDenied(t, fixture)
	})
	t.Run("disabled binding denies", func(t *testing.T) {
		fixture := newSupplyChainAutoOwnerOutboxFixture(t)
		fixture.publishPendingOutboxDeliveries(t, 1)
		updateSupplyChainDispatcherSummaryTemplate(t, fixture)
		if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainAccountBinding{}).
			Where("tenant_id = ? AND channel_account_id = ?", fixture.tenantID, fixture.buyerAccountID).
			Update("enabled", false).Error; err != nil {
			t.Fatal(err)
		}
		assertDenied(t, fixture)
	})
}

func TestSupplyChainNotificationDetailLinkUsesFrontendHashRoute(t *testing.T) {
	t.Setenv("FRONTEND_URL", "https://work.xapptool.cn/")
	t.Setenv("PUBLIC_BASE_URL", "https://workapi.xapptool.cn")
	SetGlobalForTest(nil)

	got := supplyChainNotificationDetailLink(context.Background(), "evt-1", 12)
	want := "https://work.xapptool.cn/#/supply-chain/notifications/evt-1/recipients/12"
	if got != want {
		t.Fatalf("detail link = %q, want %q", got, want)
	}
	if !validSupplyChainNotificationLink(got) {
		t.Fatalf("detail link must pass template link validation: %q", got)
	}
	if strings.Contains(got, "workapi.xapptool.cn") {
		t.Fatalf("detail link must not target API host: %q", got)
	}
}

func TestSupplyChainNotificationDetailLinkFallsBackToRelativeWithoutValidFrontendBase(t *testing.T) {
	for _, base := range []string{"", "http://work.xapptool.cn", "not-a-url", "https://work.xapptool.cn/?x=1"} {
		t.Setenv("FRONTEND_URL", base)
		SetGlobalForTest(nil)
		got := supplyChainNotificationDetailLink(context.Background(), "evt-1", 12)
		want := "/supply-chain/notifications/evt-1/recipients/12"
		if got != want {
			t.Fatalf("base %q: detail link = %q, want %q", base, got, want)
		}
		if !validSupplyChainNotificationLink(got) {
			t.Fatalf("base %q: relative fallback must pass template link validation", base)
		}
	}
}

func TestSupplyChainNotificationTemplateAllowsSafeFrontendHashLinkOnly(t *testing.T) {
	if !validSupplyChainNotificationLink("https://work.xapptool.cn/#/supply-chain/notifications/evt-1/recipients/12") {
		t.Fatal("frontend hash detail link must be accepted")
	}
	for _, link := range []string{
		"https://work.xapptool.cn/#../admin",
		"https://work.xapptool.cn/#/../admin",
		"https://work.xapptool.cn/#/supply-chain/notifications?token=abc",
		"https://work.xapptool.cn/#/supply-chain/notifications?access_token=abc",
		"https://work.xapptool.cn/#foo",
		"https://work.xapptool.cn/#/supply-chain\\notifications",
		"https://user:pass@work.xapptool.cn/#/supply-chain/notifications/evt/recipients/1",
		"#/supply-chain/notifications/evt-1/recipients/12",
	} {
		if validSupplyChainNotificationLink(link) {
			t.Fatalf("unsafe link must be rejected: %q", link)
		}
	}
}

func TestSupplyChainNotificationDetailLinkFallsBackFromInvalidParamToEnvironment(t *testing.T) {
	svc := newFrontendURLParamFixture(t)
	t.Setenv("FRONTEND_URL", "https://work.xapptool.cn")
	t.Setenv("PUBLIC_BASE_URL", "https://workapi.xapptool.cn")
	if err := svc.UpdateValue(context.Background(), "urls", "frontend_url", "http://localhost:3000", 1); err != nil {
		t.Fatalf("update invalid frontend url failed: %v", err)
	}
	got := supplyChainNotificationDetailLink(context.Background(), "evt-2", 13)
	want := "https://work.xapptool.cn/#/supply-chain/notifications/evt-2/recipients/13"
	if got != want {
		t.Fatalf("invalid param frontend url must fall back to env, got %q want %q", got, want)
	}
	if err := svc.UpdateValue(context.Background(), "urls", "frontend_url", "https://param.example.com", 1); err != nil {
		t.Fatalf("update valid frontend url failed: %v", err)
	}
	got = supplyChainNotificationDetailLink(context.Background(), "evt-2", 13)
	want = "https://param.example.com/#/supply-chain/notifications/evt-2/recipients/13"
	if got != want {
		t.Fatalf("valid param frontend url must take precedence, got %q want %q", got, want)
	}
}

type supplyChainBarrierDispatchStore struct {
	SupplyChainOutboxDispatchStore
	barrier *sync.WaitGroup
}

func (store *supplyChainBarrierDispatchStore) ListDueSupplyChainOutboxDeliveries(ctx context.Context, tenantID uint, now time.Time, limit int) ([]model.SupplyChainOutboxDelivery, error) {
	deliveries, err := store.SupplyChainOutboxDispatchStore.ListDueSupplyChainOutboxDeliveries(ctx, tenantID, now, limit)
	if store.barrier != nil {
		store.barrier.Done()
		store.barrier.Wait()
	}
	return deliveries, err
}

type supplyChainConcurrentSender struct {
	mutex    sync.Mutex
	requests []SupplyChainOutboxSendRequest
}

func (sender *supplyChainConcurrentSender) Send(_ context.Context, request SupplyChainOutboxSendRequest) (SupplyChainOutboxSendResult, error) {
	sender.mutex.Lock()
	sender.requests = append(sender.requests, request)
	sender.mutex.Unlock()
	return SupplyChainOutboxSendResult{Outcome: SupplyChainDeliveryOutcomeAccepted}, nil
}

func TestSupplyChainOutboxDispatcherClaimsBeforeSendWithConfiguredLease(t *testing.T) {
	fixture := newSupplyChainRuntimeFixture(t)
	deliveries := fixture.publishPendingOutbox(t)
	now := fixture.now.Add(time.Minute)
	lease := 30 * time.Second
	var claimedDuringSend []model.SupplyChainOutboxDelivery
	sender := &supplyChainDispatcherSenderStub{send: func(request SupplyChainOutboxSendRequest) (SupplyChainOutboxSendResult, error) {
		var delivery model.SupplyChainOutboxDelivery
		if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, request.DeliveryID).First(&delivery).Error; err != nil {
			t.Fatal(err)
		}
		claimedDuringSend = append(claimedDuringSend, delivery)
		return SupplyChainOutboxSendResult{Outcome: SupplyChainDeliveryOutcomeAccepted}, nil
	}}
	config := fixture.dispatcherConfig(sender, &supplyChainWorkerVisibilityStub{}, now)
	config.ClaimLease = lease
	report, err := NewSupplyChainOutboxDispatcher(config).RunOnce(fixture.context(), fixture.tenantID)
	if err != nil || report.Sent != 2 || len(sender.requests) != 2 {
		t.Fatalf("dispatch with configured claim lease: report=%+v err=%v requests=%d", report, err, len(sender.requests))
	}
	if len(claimedDuringSend) != 2 {
		t.Fatalf("sender must observe claimed rows for each delivery, got %d", len(claimedDuringSend))
	}
	for _, delivery := range claimedDuringSend {
		if delivery.Status != "pending" || delivery.ClaimToken == "" || len(delivery.ClaimToken) > 64 ||
			delivery.LeaseUntil == nil || !delivery.LeaseUntil.Equal(now.Add(lease)) {
			t.Fatalf("delivery must be claimed with configured lease before send: %+v", delivery)
		}
	}
	stored := fixture.outboxDeliveries(t)
	if len(stored) != len(deliveries) {
		t.Fatalf("expected %d deliveries, got %d", len(deliveries), len(stored))
	}
	for _, delivery := range stored {
		if delivery.Status != "sent" || delivery.ClaimToken != "" || delivery.LeaseUntil != nil || delivery.AttemptCount != 1 {
			t.Fatalf("successful send must clear claim and lease: %+v", delivery)
		}
	}
}

func TestSupplyChainOutboxDispatcherSendsPendingPeerAfterUnknownDelivery(t *testing.T) {
	fixture := newSupplyChainRuntimeFixture(t)
	secondEmployee := model.SystemUser{
		TenantID: fixture.tenantID, Username: "worker-employee-peer", Password: "synthetic",
		Role: model.SystemUserRoleUser, Status: 1, Enabled: true, WeComUserID: "worker-employee-peer-wecom",
	}
	fixture.create(&secondEmployee)
	for _, accountID := range []string{fixture.buyerAccountID, fixture.sellerAccountID} {
		fixture.create(&model.SupplyChainAccountGroupSnapshot{
			TenantID: fixture.tenantID, ChannelAccountID: accountID, GroupID: fixture.group.GroupID,
			GroupVersion: fixture.group.Version, EmployeeUserID: secondEmployee.ID,
			ChannelIdentity: secondEmployee.WeComUserID, IdentitySource: "wecom",
		})
	}
	result, err := NewSupplyChainMatchWorker(fixture.config(&supplyChainWorkerVisibilityStub{})).RunTaskMatch(fixture.context(), fixture.tenantID, fixture.task.ID)
	if err != nil || result == nil || result.Status != SupplyChainMatchRunStatusMatched || len(result.Publications) != 1 {
		t.Fatalf("publish peer recipients: result=%+v err=%v", result, err)
	}
	deliveries := fixture.outboxDeliveries(t)
	if len(deliveries) != 4 {
		t.Fatalf("expected four pending deliveries across two events, got %d", len(deliveries))
	}
	var recipients []model.SupplyChainNotificationRecipient
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ?", fixture.tenantID).Find(&recipients).Error; err != nil {
		t.Fatal(err)
	}
	notificationByRecipientID := make(map[uint64]string, len(recipients))
	for _, recipient := range recipients {
		notificationByRecipientID[recipient.ID] = recipient.NotificationID
	}
	deliveriesByEvent := make(map[string][]model.SupplyChainOutboxDelivery)
	for _, delivery := range deliveries {
		notificationID := notificationByRecipientID[delivery.RecipientID]
		if notificationID == "" {
			t.Fatalf("delivery %d has no recipient event", delivery.ID)
		}
		deliveriesByEvent[notificationID] = append(deliveriesByEvent[notificationID], delivery)
	}
	targetEventID := ""
	for notificationID, eventDeliveries := range deliveriesByEvent {
		if len(eventDeliveries) == 2 {
			targetEventID = notificationID
			break
		}
	}
	if targetEventID == "" {
		t.Fatalf("expected an event with two recipient deliveries, got %+v", deliveriesByEvent)
	}
	targetDeliveries := deliveriesByEvent[targetEventID]
	now := fixture.now.Add(time.Minute)
	for notificationID, eventDeliveries := range deliveriesByEvent {
		if notificationID == targetEventID {
			continue
		}
		for _, delivery := range eventDeliveries {
			if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainOutboxDelivery{}).
				Where("tenant_id = ? AND id = ?", fixture.tenantID, delivery.ID).
				Updates(map[string]any{"status": "sent", "attempt_count": 1, "last_attempt_key": "attempt-other-" + delivery.IdempotencyKey}).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	unknownDelivery := targetDeliveries[0]
	pendingDelivery := targetDeliveries[1]
	outboxRepository := repository.NewSupplyChainOutboxDeliveryRepositoryWithDB(fixture.db)
	if _, _, err := outboxRepository.ApplySupplyChainDeliveryTransition(fixture.context(), repository.SupplyChainOutboxTransitionWrite{
		TenantID: fixture.tenantID, DeliveryID: unknownDelivery.ID, ExpectedStatus: "pending", ExpectedAttempts: 0, ExpectedLastAttemptKey: "",
		NextStatus: "unknown", Attempts: 1, LastAttemptKey: "attempt-unknown-" + unknownDelivery.IdempotencyKey,
		FailureCode: SupplyChainDeliveryFailureTimeout, Outcome: string(SupplyChainDeliveryOutcomeTimeout),
		AuditAction: SupplyChainDeliveryAuditManualReconciliation, OccurredAt: now,
	}); err != nil {
		t.Fatalf("mark first recipient unknown: %v", err)
	}
	var event model.SupplyChainNotificationEvent
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, targetEventID).First(&event).Error; err != nil {
		t.Fatal(err)
	}
	if event.Status != "pending" {
		t.Fatalf("unknown delivery must keep event pending while peer delivery is pending, got %q", event.Status)
	}
	sender := &supplyChainDispatcherSenderStub{}
	dispatcher := NewSupplyChainOutboxDispatcher(fixture.dispatcherConfig(sender, &supplyChainWorkerVisibilityStub{}, now))
	report, err := dispatcher.RunOnce(fixture.context(), fixture.tenantID)
	if err != nil {
		t.Fatalf("dispatch pending peer: %v", err)
	}
	if report.Listed != 1 || report.Sent != 1 || report.Denied != 0 || report.Failed != 0 || report.Unknown != 0 || len(sender.requests) != 1 {
		t.Fatalf("pending peer must be sent once without preflight denial: report=%+v requests=%d", report, len(sender.requests))
	}
	if sender.requests[0].DeliveryID != pendingDelivery.ID {
		t.Fatalf("sender must send pending peer delivery %d, got %d", pendingDelivery.ID, sender.requests[0].DeliveryID)
	}
	var storedPending model.SupplyChainOutboxDelivery
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, pendingDelivery.ID).First(&storedPending).Error; err != nil {
		t.Fatal(err)
	}
	if storedPending.Status != "sent" || storedPending.AttemptCount != 1 || storedPending.ClaimToken != "" || storedPending.LeaseUntil != nil {
		t.Fatalf("pending peer delivery must become sent once: %+v", storedPending)
	}
	var pendingHistory []model.SupplyChainOutboxDeliveryHistory
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND delivery_id = ?", fixture.tenantID, pendingDelivery.ID).Find(&pendingHistory).Error; err != nil {
		t.Fatal(err)
	}
	if len(pendingHistory) != 1 || pendingHistory[0].PreviousStatus != "pending" || pendingHistory[0].NextStatus != "sent" ||
		pendingHistory[0].Outcome != string(SupplyChainDeliveryOutcomeAccepted) || pendingHistory[0].AuditAction != SupplyChainDeliveryAuditSent {
		t.Fatalf("pending peer must have one successful send history without preflight denial: %+v", pendingHistory)
	}
	for _, history := range pendingHistory {
		if strings.HasPrefix(history.Reason, "preflight_") {
			t.Fatalf("pending peer must not fail preflight: %+v", history)
		}
	}
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, targetEventID).First(&event).Error; err != nil {
		t.Fatal(err)
	}
	if event.Status != "unknown" {
		t.Fatalf("event with unknown and sent recipients must aggregate unknown, got %q", event.Status)
	}
}

func TestSupplyChainOutboxDispatcherConcurrentWorkersSendEachDeliveryOnce(t *testing.T) {
	fixture := newSupplyChainRuntimeFixture(t)
	deliveries := fixture.publishPendingOutbox(t)
	now := fixture.now.Add(time.Minute)
	store := &supplyChainBarrierDispatchStore{
		SupplyChainOutboxDispatchStore: repository.NewSupplyChainOutboxDispatchRepositoryWithDB(fixture.db),
		barrier:                        &sync.WaitGroup{},
	}
	store.barrier.Add(2)
	sender := &supplyChainConcurrentSender{}
	config := fixture.dispatcherConfig(sender, &supplyChainWorkerVisibilityStub{}, now)
	config.Store = store
	dispatcherA := NewSupplyChainOutboxDispatcher(config)
	dispatcherB := NewSupplyChainOutboxDispatcher(config)
	reports := make([]SupplyChainOutboxDispatchReport, 2)
	errs := make([]error, 2)
	var waitGroup sync.WaitGroup
	for index, dispatcher := range []*SupplyChainOutboxDispatcher{dispatcherA, dispatcherB} {
		waitGroup.Add(1)
		go func(slot int, current *SupplyChainOutboxDispatcher) {
			defer waitGroup.Done()
			reports[slot], errs[slot] = current.RunOnce(fixture.context(), fixture.tenantID)
		}(index, dispatcher)
	}
	waitGroup.Wait()
	for index, err := range errs {
		if err != nil {
			t.Fatalf("concurrent dispatcher %d failed: %v", index, err)
		}
	}
	totalSent := reports[0].Sent + reports[1].Sent
	totalListed := reports[0].Listed + reports[1].Listed
	totalSkippedOrConflict := reports[0].Skipped + reports[1].Skipped + reports[0].Conflicts + reports[1].Conflicts
	if totalSent != len(deliveries) || totalListed != len(deliveries)*2 || totalSkippedOrConflict < len(deliveries) ||
		len(sender.requests) != len(deliveries) {
		t.Fatalf("concurrent dispatch must send each delivery once: reports=%+v requests=%d deliveries=%d", reports, len(sender.requests), len(deliveries))
	}
	seenDeliveryIDs := make(map[uint64]bool, len(sender.requests))
	for _, request := range sender.requests {
		if seenDeliveryIDs[request.DeliveryID] {
			t.Fatalf("delivery %d was sent more than once", request.DeliveryID)
		}
		seenDeliveryIDs[request.DeliveryID] = true
	}
	var histories []model.SupplyChainOutboxDeliveryHistory
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ?", fixture.tenantID).Find(&histories).Error; err != nil {
		t.Fatal(err)
	}
	if len(histories) != len(deliveries) {
		t.Fatalf("concurrent dispatch must write one history per delivery, got %d", len(histories))
	}
	for _, delivery := range fixture.outboxDeliveries(t) {
		if delivery.Status != "sent" || delivery.AttemptCount != 1 || delivery.ClaimToken != "" || delivery.LeaseUntil != nil || delivery.LastAttemptKey == "" {
			t.Fatalf("concurrently sent delivery state invalid: %+v", delivery)
		}
	}
}

func TestSupplyChainOutboxDispatcherRecoversExpiredClaimAsUnknownWithoutSending(t *testing.T) {
	fixture := newSupplyChainRuntimeFixture(t)
	deliveries := fixture.publishPendingOutbox(t)
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND id <> ?", fixture.tenantID, deliveries[0].ID).
		Delete(&model.SupplyChainOutboxDelivery{}).Error; err != nil {
		t.Fatal(err)
	}
	target := deliveries[0]
	claimNow := fixture.now.Add(time.Minute)
	claimToken := "stale-claim-token"
	dispatchRepository := repository.NewSupplyChainOutboxDispatchRepositoryWithDB(fixture.db)
	claimed, err := dispatchRepository.ClaimSupplyChainOutboxDelivery(fixture.context(), repository.SupplyChainOutboxClaimWrite{
		TenantID: fixture.tenantID, DeliveryID: target.ID, ClaimToken: claimToken,
		ExpectedAttempts: 0, ExpectedLastAttemptKey: "", Now: claimNow, LeaseUntil: claimNow.Add(time.Minute),
	})
	if err != nil || !claimed {
		t.Fatalf("claim target delivery: claimed=%t err=%v", claimed, err)
	}
	recoveryNow := claimNow.Add(2 * time.Minute)
	sender := &supplyChainDispatcherSenderStub{}
	dispatcher := NewSupplyChainOutboxDispatcher(fixture.dispatcherConfig(sender, &supplyChainWorkerVisibilityStub{}, recoveryNow))
	report, err := dispatcher.RunOnce(fixture.context(), fixture.tenantID)
	if err != nil {
		t.Fatalf("recover expired claim: %v", err)
	}
	if report.Recovered != 1 || report.Listed != 0 || report.Sent != 0 || report.Conflicts != 0 || len(sender.requests) != 0 {
		t.Fatalf("expired claim must recover without sending: report=%+v requests=%d", report, len(sender.requests))
	}
	expectedAttemptKey := supplyChainOutboxAttemptKey(target.IdempotencyKey, 0)
	var stored model.SupplyChainOutboxDelivery
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, target.ID).First(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Status != "unknown" || stored.AttemptCount != 1 || stored.LastAttemptKey != expectedAttemptKey ||
		stored.FailureCode != SupplyChainDeliveryFailureClaimLeaseExpired || stored.ClaimToken != "" || stored.LeaseUntil != nil ||
		stored.NextAttemptAt != nil || stored.LastAttemptAt == nil || !stored.LastAttemptAt.Equal(recoveryNow) {
		t.Fatalf("recovered delivery state invalid: %+v", stored)
	}
	var histories []model.SupplyChainOutboxDeliveryHistory
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND delivery_id = ?", fixture.tenantID, target.ID).Find(&histories).Error; err != nil {
		t.Fatal(err)
	}
	if len(histories) != 1 || histories[0].PreviousStatus != "pending" || histories[0].NextStatus != "unknown" ||
		histories[0].Outcome != string(SupplyChainDeliveryOutcomeTimeout) ||
		histories[0].AuditAction != SupplyChainDeliveryAuditManualReconciliation ||
		histories[0].FailureCode != SupplyChainDeliveryFailureClaimLeaseExpired ||
		histories[0].Reason != "dispatch_claim_lease_expired_outcome_unknown" ||
		histories[0].AttemptKey != expectedAttemptKey || histories[0].Attempts != 1 || !histories[0].OccurredAt.Equal(recoveryNow) {
		t.Fatalf("recovered delivery history invalid: %+v", histories)
	}
	var event model.SupplyChainNotificationEvent
	recipientID := target.RecipientID
	var recipient model.SupplyChainNotificationRecipient
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, recipientID).First(&recipient).Error; err != nil {
		t.Fatal(err)
	}
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, recipient.NotificationID).First(&event).Error; err != nil {
		t.Fatal(err)
	}
	if event.Status != "unknown" {
		t.Fatalf("recovered single-recipient event must become unknown, got %q", event.Status)
	}
	if _, _, conflictErr := dispatchRepository.ApplySupplyChainDeliveryTransition(fixture.context(), repository.SupplyChainOutboxTransitionWrite{
		TenantID: fixture.tenantID, DeliveryID: target.ID, ExpectedStatus: "pending", ExpectedAttempts: 0, ExpectedLastAttemptKey: "",
		ExpectedClaimToken: claimToken, NextStatus: "sent", Attempts: 1, LastAttemptKey: expectedAttemptKey,
		Outcome: string(SupplyChainDeliveryOutcomeAccepted), AuditAction: SupplyChainDeliveryAuditSent, OccurredAt: recoveryNow,
	}); !errors.Is(conflictErr, repository.ErrSupplyChainOutboxConflict) {
		t.Fatalf("original worker write after lease recovery must conflict, got %v", conflictErr)
	}
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, target.ID).First(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Status != "unknown" || stored.AttemptCount != 1 || stored.LastAttemptKey != expectedAttemptKey {
		t.Fatalf("conflicting original worker write must not overwrite recovered state: %+v", stored)
	}
	second, err := dispatcher.RunOnce(fixture.context(), fixture.tenantID)
	if err != nil || second.Listed != 0 || second.Recovered != 0 || second.Sent != 0 || len(sender.requests) != 0 {
		t.Fatalf("recovered unknown delivery must not replay: report=%+v err=%v", second, err)
	}
	if err := migrations.NewSupplyChainManualDeliveryReconciliationMigration(fixture.db).Up(fixture.context()); err != nil {
		t.Fatalf("apply manual reconciliation migration: %v", err)
	}
	resolved, _, err := repository.NewSupplyChainOutboxDeliveryRepositoryWithDB(fixture.db).ManuallyResolveUnknownSupplyChainDelivery(fixture.context(), repository.SupplyChainOutboxManualResolutionWrite{
		TenantID: fixture.tenantID, DeliveryID: target.ID, ActorUserID: fixture.admin.ID, NextStatus: "delivered",
		Reason: "synthetic provider receipt verified", VerificationReference: "receipt://synthetic-claim-lease",
		OccurredAt: recoveryNow.Add(time.Minute),
	})
	if err != nil {
		t.Fatalf("manual resolution after lease expiry: %v", err)
	}
	if resolved.Status != "delivered" || resolved.ClaimToken != "" || resolved.LeaseUntil != nil {
		t.Fatalf("manual resolution must clear claim fields and deliver: %+v", resolved)
	}
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, recipient.NotificationID).First(&event).Error; err != nil {
		t.Fatal(err)
	}
	if event.Status != "sent" {
		t.Fatalf("event after manual delivered resolution must be sent, got %q", event.Status)
	}
}

func TestSupplyChainOutboxDispatcherDoesNotRecoverUnexpiredClaim(t *testing.T) {
	fixture := newSupplyChainRuntimeFixture(t)
	deliveries := fixture.publishPendingOutbox(t)
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND id <> ?", fixture.tenantID, deliveries[0].ID).
		Delete(&model.SupplyChainOutboxDelivery{}).Error; err != nil {
		t.Fatal(err)
	}
	target := deliveries[0]
	claimNow := fixture.now.Add(time.Minute)
	leaseUntil := claimNow.Add(2 * time.Minute)
	claimToken := "live-claim-token"
	dispatchRepository := repository.NewSupplyChainOutboxDispatchRepositoryWithDB(fixture.db)
	claimed, err := dispatchRepository.ClaimSupplyChainOutboxDelivery(fixture.context(), repository.SupplyChainOutboxClaimWrite{
		TenantID: fixture.tenantID, DeliveryID: target.ID, ClaimToken: claimToken,
		ExpectedAttempts: 0, ExpectedLastAttemptKey: "", Now: claimNow, LeaseUntil: leaseUntil,
	})
	if err != nil || !claimed {
		t.Fatalf("claim target delivery: claimed=%t err=%v", claimed, err)
	}
	sender := &supplyChainDispatcherSenderStub{}
	dispatcher := NewSupplyChainOutboxDispatcher(fixture.dispatcherConfig(sender, &supplyChainWorkerVisibilityStub{}, claimNow.Add(time.Minute)))
	report, err := dispatcher.RunOnce(fixture.context(), fixture.tenantID)
	if err != nil || report.Recovered != 0 || report.Listed != 0 || len(sender.requests) != 0 {
		t.Fatalf("unexpired claim must not recover or send: report=%+v err=%v", report, err)
	}
	var stored model.SupplyChainOutboxDelivery
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, target.ID).First(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Status != "pending" || stored.AttemptCount != 0 || stored.ClaimToken != claimToken ||
		stored.LeaseUntil == nil || !stored.LeaseUntil.Equal(leaseUntil) {
		t.Fatalf("unexpired claim must remain untouched: %+v", stored)
	}
	var historyCount int64
	if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainOutboxDeliveryHistory{}).
		Where("tenant_id = ? AND delivery_id = ?", fixture.tenantID, target.ID).Count(&historyCount).Error; err != nil {
		t.Fatal(err)
	}
	if historyCount != 0 {
		t.Fatalf("unexpired claim must not write history, got %d", historyCount)
	}
}
