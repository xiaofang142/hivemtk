package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/httpclient"
	"hivemtk-user/internal/repository"
)

func mockEmptyWhatsAppReceipt(t *testing.T) *int {
	t.Helper()
	calls := 0
	previous := httpclient.Client
	httpclient.Client = &http.Client{Transport: openAPIRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"messages":[]}`))}, nil
	})}
	t.Cleanup(func() { httpclient.Client = previous })
	return &calls
}

func TestWhatsAppMissingReceiptSettlesUnknown(t *testing.T) {
	database := setupChannelFullDB(t)
	if err := database.AutoMigrate(&model.SessionMessage{}, &DelayedOutboundReply{}); err != nil {
		t.Fatal(err)
	}
	ctx := outboundTestContext()
	account := &model.WhatsAppCloudAccount{AccountName: "mock", PhoneNumberID: "1234", WhatsAppBusinessID: "5678", AccessToken: "mock", Status: 1}
	if err := database.WithContext(ctx).Create(account).Error; err != nil {
		t.Fatal(err)
	}
	accountID := fmt.Sprint(account.ID)
	calls := mockEmptyWhatsAppReceipt(t)
	svc := NewWebhookService()
	defer svc.Stop(context.Background())
	const eventID = "mock-missing-wa-receipt"
	releaseReplyClaimForTest(t, eventID)
	const phone = "15550001001"
	hub := &model.MessageHub{Platform: "whatsapp", AccountID: accountID, MsgID: eventID, Direction: "inbound", MsgType: "text", SenderID: phone, Content: "mock", ConversationID: phone, SentAt: time.Now()}
	if err := database.WithContext(ctx).Create(hub).Error; err != nil {
		t.Fatal(err)
	}
	payload := &ParsedPayload{EventID: eventID, Sender: phone, ChatID: phone, Content: "mock"}
	sent, err := svc.sendOutbound(DelayedReplayToContext(ctx), ChannelWhatsapp, accountID, payload, "模拟回复", hub, nil)
	if *calls != 1 || sent || err == nil || AsChannelError(err).Retryable || WhatsAppSendOutcome("", err) != "uncertain" {
		t.Errorf("calls=%d sent=%v err=%v classification=%+v", *calls, sent, err, AsChannelError(err))
	}
	var rows []model.MessageHub
	if err := database.WithContext(ctx).Where("platform = ? AND direction = ?", "whatsapp", "outbound").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Status != OutboundStatusUnknown || rows[0].Extra["retryable"] != false {
		for _, row := range rows {
			t.Logf("id=%q status=%q retryable=%v", row.MsgID, row.Status, row.Extra["retryable"])
		}
		t.Fatalf("缺少供应商回执应仅保留一条不可重试的未知记录，实际 %d 条", len(rows))
	}
}

func TestWhatsAppMissingReceiptStopsDelayedReplay(t *testing.T) {
	fixture := claimDelayedReplyForTest(t, ChannelWhatsapp, model.DelayedKindSendRetry)
	database, ctx, reply := fixture.database, fixture.ctx, fixture.claim
	if err := database.AutoMigrate(&model.WhatsAppCloudAccount{}); err != nil {
		t.Fatal(err)
	}
	accountID, err := strconv.ParseUint(reply.AccountID, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	account := &model.WhatsAppCloudAccount{ID: uint(accountID), TenantID: reply.TenantID, AccountName: "mock", PhoneNumberID: "1234", WhatsAppBusinessID: "5678", AccessToken: "mock", Status: 1}
	if err := database.WithContext(ctx).Create(account).Error; err != nil {
		t.Fatal(err)
	}
	calls := mockEmptyWhatsAppReceipt(t)
	fixture.service.waIntegration = NewWhatsAppCloudIntegrationService(repository.NewWhatsAppCloudAccountRepositoryWithDB(database))
	fixture.service.senders[ChannelWhatsapp] = &WhatsappOutboundSender{svc: fixture.service}
	fixture.service.replayDelayedOutbound(ctx, reply)
	updated := fixture.storedTask(t)
	original := readOutboundParityRow(t, database, ChannelWhatsapp, reply.CorrelationID)
	if *calls != 1 || updated.Status != model.DelayedStatusUnknown || updated.LastError == "" || updated.Attempts != 0 || updated.SentAt != nil || original.ID != fixture.outbound.ID || original.Status != OutboundStatusUnknown || original.Extra["retryable"] != false {
		t.Fatalf("缺回执必须隔离原任务及原出站，调用 %d，任务 %s，出站 %s", *calls, updated.Status, original.Status)
	}
	fixture.service.replayDelayedOutbound(ctx, reply)
	claim, err := fixture.service.delayedRepo.ClaimForReplay(ctx, reply.ID, reply.Platform, reply.AccountID)
	if err != nil || claim != nil || *calls != 1 {
		t.Fatalf("缺回执后不得再发送或认领，调用 %d，租约 %+v，错误 %v", *calls, claim, err)
	}
	var outboundCount, taskCount int64
	if err := database.WithContext(ctx).Model(&model.MessageHub{}).Where("direction = ?", "outbound").Count(&outboundCount).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Model(&model.DelayedOutboundReply{}).Count(&taskCount).Error; err != nil {
		t.Fatal(err)
	}
	if outboundCount != 1 || taskCount != 1 {
		t.Fatalf("缺回执后只能保留原出站和任务，实际 %d/%d", outboundCount, taskCount)
	}
}

func TestWhatsAppDeferredReachHoldsUnconfirmedDelivery(t *testing.T) {
	queue, repo, _ := setupDeferredQueue(t)
	ctx := outboundTestContext()
	request := deferredTestReq()
	request.Channel = "whatsapp"
	if err := queue.Defer(ctx, request, time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	pipeline := &stubDeferredPipeline{resp: &SendResponse{OutcomeUnknown: true, Error: "missing receipt"}}
	queue.dispatchDue(ctx, pipeline)
	rows, _, err := repo.ListPending(ctx, "", model.DeferredReachStatusUnknown, 1, 10)
	if err != nil || len(rows) != 1 || rows[0].Attempts != 0 || !strings.Contains(rows[0].LastError, "missing receipt") || pipeline.calls != 1 {
		t.Fatalf("unknown rows=%v calls=%d err=%v", rows, pipeline.calls, err)
	}
}
