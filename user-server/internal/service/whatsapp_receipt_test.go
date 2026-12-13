package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/httpclient"
	"hivemtk-user/internal/pkg/tenant"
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
	for _, kind := range []string{model.DelayedKindQuietHours, model.DelayedKindSendRetry} {
		t.Run(kind, func(t *testing.T) {
			svc, _ := newBridgeSentTestService(t)
			ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
			defer svc.Stop(ctx)
			database := svc.eventRepo.GetDB()
			if err := database.AutoMigrate(&model.WhatsAppCloudAccount{}); err != nil {
				t.Fatal(err)
			}
			account := &model.WhatsAppCloudAccount{AccountName: "mock", PhoneNumberID: "1234", WhatsAppBusinessID: "5678", AccessToken: "mock", Status: 1}
			if err := database.WithContext(ctx).Create(account).Error; err != nil {
				t.Fatal(err)
			}
			calls := mockEmptyWhatsAppReceipt(t)
			now := time.Now()
			expires := now.Add(time.Minute)
			reply := &DelayedOutboundReply{
				TenantID: tenant.DefaultTenantID, Platform: "whatsapp", AccountID: fmt.Sprint(account.ID),
				SenderID: "15550001001", ConversationID: "15550001001", Content: "模拟延迟回答",
				Kind: kind, Status: model.DelayedStatusSending, SendAt: now, CreatedAt: now,
				ClaimToken: "mock-" + kind, ClaimedAt: &now, LeaseUntil: &expires,
			}
			if err := database.WithContext(ctx).Create(reply).Error; err != nil {
				t.Fatal(err)
			}
			seedReplayAISession(t, database, ctx, reply)
			releaseReplyClaimForTest(t, fmt.Sprintf("delayed-%d-%s", reply.ID, reply.ClaimToken))
			svc.replayDelayedOutbound(ctx, reply)
			var updated DelayedOutboundReply
			if err := database.WithContext(ctx).First(&updated, reply.ID).Error; err != nil {
				t.Fatal(err)
			}
			if *calls != 1 || updated.Status != model.DelayedStatusUnknown || updated.LastError == "" || updated.Attempts != 0 || updated.SentAt != nil {
				t.Errorf("calls=%d status=%s reason=%q attempts=%d sent=%v", *calls, updated.Status, updated.LastError, updated.Attempts, updated.SentAt)
			}
		})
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
