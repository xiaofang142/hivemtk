package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/model"
)

type supplyChainTransportStub struct {
	requests []SupplyChainOutboxSendRequest
	result   SupplyChainOutboxSendResult
	err      error
}

func (stub *supplyChainTransportStub) SendSupplyChainNotification(_ context.Context, request SupplyChainOutboxSendRequest) (SupplyChainOutboxSendResult, error) {
	stub.requests = append(stub.requests, request)
	return stub.result, stub.err
}

func supplyChainAdapterTestRequest() SupplyChainOutboxSendRequest {
	return SupplyChainOutboxSendRequest{
		TenantID: 701, DeliveryID: 11, IdempotencyKey: "idem-key", AttemptKey: "attempt-key",
		NotificationID: "notification-1", EventID: "event-1", PairID: "pair-1",
		RecipientID: 12, EmployeeUserID: 13, Channel: SupplyChainNotificationChannelWeCom,
		ChannelAccountID: "20", ChannelIdentity: "employee-wecom", TemplateVersion: 1,
		Title: "有一条新的供需线索待处理", Body: "请登录 /supply-chain/notifications/notification-1/recipients/12 查看并处理。",
		DetailLink: "/supply-chain/notifications/notification-1/recipients/12",
	}
}

func TestSupplyChainConfiguredChannelSenderDefaultsClosed(t *testing.T) {
	transport := &supplyChainTransportStub{result: SupplyChainOutboxSendResult{Outcome: SupplyChainDeliveryOutcomeAccepted}}
	for _, config := range []SupplyChainConfiguredChannelSenderConfig{
		{},
		{Enabled: true, Transport: transport},
		{Enabled: true, Channels: map[SupplyChainNotificationTemplateChannel]bool{SupplyChainNotificationChannelWeCom: true}},
		{Enabled: true, Channels: map[SupplyChainNotificationTemplateChannel]bool{SupplyChainNotificationChannelFeishu: true}, Transport: transport},
	} {
		sender := NewSupplyChainConfiguredChannelSender(config)
		result, err := sender.Send(context.Background(), supplyChainAdapterTestRequest())
		if err != nil {
			t.Fatalf("closed adapter must not return error, got %v", err)
		}
		if !result.NotSendable || result.Outcome != "" || result.Reason == "" {
			t.Fatalf("closed adapter must return unsendable without outcome: %+v", result)
		}
	}
	if len(transport.requests) != 0 {
		t.Fatalf("closed adapter must never call transport, got %d", len(transport.requests))
	}
}

func TestSupplyChainConfiguredChannelSenderDelegatesOnlyWhenExplicitlyEnabled(t *testing.T) {
	transport := &supplyChainTransportStub{result: SupplyChainOutboxSendResult{Outcome: SupplyChainDeliveryOutcomeAccepted}}
	sender := NewSupplyChainConfiguredChannelSender(SupplyChainConfiguredChannelSenderConfig{
		Enabled: true, Channels: map[SupplyChainNotificationTemplateChannel]bool{SupplyChainNotificationChannelWeCom: true},
		Transport: transport,
	})
	result, err := sender.Send(context.Background(), supplyChainAdapterTestRequest())
	if err != nil || result.NotSendable || result.Outcome != SupplyChainDeliveryOutcomeAccepted || len(transport.requests) != 1 {
		t.Fatalf("enabled adapter must delegate once, result=%+v err=%v requests=%d", result, err, len(transport.requests))
	}
	if transport.requests[0].IdempotencyKey != "idem-key" || transport.requests[0].AttemptKey != "attempt-key" {
		t.Fatalf("adapter must preserve idempotency and attempt keys: %+v", transport.requests[0])
	}
}

func TestSupplyChainConfiguredChannelSenderAmbiguousTransportErrorBecomesUnknown(t *testing.T) {
	transport := &supplyChainTransportStub{err: errors.New("synthetic transport timeout")}
	sender := NewSupplyChainConfiguredChannelSender(SupplyChainConfiguredChannelSenderConfig{
		Enabled: true, Channels: map[SupplyChainNotificationTemplateChannel]bool{SupplyChainNotificationChannelWeCom: true},
		Transport: transport,
	})
	result, err := sender.Send(context.Background(), supplyChainAdapterTestRequest())
	if err == nil || result.NotSendable || result.Outcome != SupplyChainDeliveryOutcomeUnknown {
		t.Fatalf("ambiguous transport error must be unknown, result=%+v err=%v", result, err)
	}
	transport.result = SupplyChainOutboxSendResult{Outcome: SupplyChainDeliveryOutcomeConfirmed}
	transport.err = nil
	result, err = sender.Send(context.Background(), supplyChainAdapterTestRequest())
	if err != nil || result.Outcome != SupplyChainDeliveryOutcomeConfirmed {
		t.Fatalf("confirmed transport result must pass through, result=%+v err=%v", result, err)
	}
}

func TestSupplyChainOutboxDispatcherWithDefaultProductionAdapterFailsVisibly(t *testing.T) {
	fixture := newSupplyChainLegacyGroupRuntimeFixture(t)
	fixture.publishPendingOutbox(t)
	sender := NewSupplyChainConfiguredChannelSender(SupplyChainConfiguredChannelSenderConfig{})
	now := fixture.now.Add(time.Minute)
	dispatcher := NewSupplyChainOutboxDispatcher(fixture.dispatcherConfig(sender, &supplyChainWorkerVisibilityStub{}, now))
	report, err := dispatcher.RunOnce(fixture.context(), fixture.tenantID)
	if err != nil || report.Blocked != 2 || report.Failed != 2 || report.Sent != 0 {
		t.Fatalf("default production adapter must fail visibly without fake success, report=%+v err=%v", report, err)
	}
	for _, delivery := range fixture.outboxDeliveries(t) {
		if delivery.Status != "failed" || delivery.AttemptCount != 1 || delivery.LastAttemptKey == "" || delivery.FailureCode != SupplyChainDeliveryFailurePermanent {
			t.Fatalf("blocked production delivery must become terminal failed: %+v", delivery)
		}
	}
	if fixture.count(&model.SupplyChainOutboxDeliveryHistory{}) != 2 {
		t.Fatal("blocked production adapter must write failure history")
	}
	if _, err := NewSupplyChainOutboxDispatcher(fixture.dispatcherConfig(sender, &supplyChainWorkerVisibilityStub{}, now.Add(time.Minute))).RunOnce(fixture.context(), fixture.tenantID); err != nil {
		t.Fatal(err)
	}
	if fixture.count(&model.SupplyChainRecommendationContribution{}) != 2 {
		t.Fatal("blocked ACK must not mutate contribution facts")
	}
}
