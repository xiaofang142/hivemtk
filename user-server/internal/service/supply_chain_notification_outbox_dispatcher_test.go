package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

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
	worker := NewSupplyChainMatchWorker(fixture.config(&supplyChainWorkerVisibilityStub{}))
	result, err := worker.RunTaskMatch(fixture.context(), fixture.tenantID, fixture.task.ID)
	if err != nil || result == nil || len(result.Publications) != 1 {
		t.Fatalf("prepare pending outbox: result=%+v err=%v", result, err)
	}
	var deliveries []model.SupplyChainOutboxDelivery
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ?", fixture.tenantID).Order("id ASC").Find(&deliveries).Error; err != nil {
		t.Fatal(err)
	}
	if len(deliveries) != 2 {
		t.Fatalf("expected two pending outbox rows, got %d", len(deliveries))
	}
	return deliveries
}

func (fixture *supplyChainRuntimeFixture) dispatcherConfig(sender SupplyChainOutboxSender, visibility SupplyChainNotificationVisibilityAuthorizer, now time.Time) SupplyChainOutboxDispatcherConfig {
	return SupplyChainOutboxDispatcherConfig{
		Enabled: true,
		Store:   repository.NewSupplyChainOutboxDispatchRepositoryWithDB(fixture.db),
		Sender:  sender, VisibilityAuthorizer: visibility, Now: func() time.Time { return now },
		MaxAttempts: 3,
		Backoff:     SupplyChainDeliveryBackoff{BaseDelay: time.Minute, Multiplier: 2, MaxDelay: 5 * time.Minute},
		BatchSize:   50,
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
