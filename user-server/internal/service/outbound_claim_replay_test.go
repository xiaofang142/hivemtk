package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	agent_runtime "hivemtk-user/internal/aiagent/agent/runtime"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

func dingtalkRetryHub(t *testing.T, eventID string) (*model.MessageHub, *atomic.Int32) {
	t.Helper()
	allowAnyDingtalkHostForTest(t)
	t.Cleanup(DisableAIQuietHoursForTest(true))
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if eventID != "" && !agent_runtime.HasReplied(eventID) {
			t.Errorf("发送时事件 %s 应持有回复认领", eventID)
		}
		calls.Add(1)
		_, _ = w.Write([]byte(`{"errcode":310000,"errmsg":"session webhook has expired"}`))
	}))
	t.Cleanup(server.Close)
	return &model.MessageHub{
		Platform:       "dingtalk",
		ConversationID: "cs-claim-replay",
		Extra: model.JSONMap{
			"session_webhook":            server.URL,
			"session_webhook_expired_at": time.Now().Add(time.Hour).Unix(),
		},
	}, &calls
}

func TestSendOutbound_DelayedReplayNoRetry(t *testing.T) {
	database := outboundParityDB(t)
	ctx := tenant.WithTenantID(context.Background(), 1)
	svc := newOutboundParityService(t, database)
	svc.ingressSvc = nil
	releaseReplyClaimForTest(t, "evt-t110-replay-neg", "evt-t110-replay")
	hub, calls := dingtalkRetryHub(t, "")

	countRetries := func() int64 {
		var n int64
		if err := database.WithContext(ctx).Model(&DelayedOutboundReply{}).Where("tenant_id = ? AND kind = ?", 1, model.DelayedKindSendRetry).Count(&n).Error; err != nil {
			t.Fatalf("数重试行失败: %v", err)
		}
		return n
	}

	sent0, err0 := svc.sendOutbound(ctx, ChannelDingTalk, "107",
		&ParsedPayload{EventID: "evt-t110-replay-neg", Sender: "staff", Content: "在吗"},
		"首发正文", hub, nil)
	if sent0 || err0 == nil || !strings.Contains(err0.Error(), "310000") || calls.Load() != 1 {
		t.Fatalf("首发应收到一次平台拒绝，sent=%v err=%v calls=%d", sent0, err0, calls.Load())
	}
	if n := countRetries(); n != 1 {
		t.Fatalf("首发失败应入重试队 1 行，实际 %d", n)
	}

	sent, sendErr := svc.sendOutbound(DelayedReplayToContext(ctx), ChannelDingTalk, "107",
		&ParsedPayload{EventID: "evt-t110-replay", Sender: "staff", Content: "在吗"},
		"重放正文", hub, nil)
	if sent || sendErr == nil || !strings.Contains(sendErr.Error(), "310000") {
		t.Fatalf("重放应收到平台拒绝，sent=%v err=%v", sent, sendErr)
	}
	if calls.Load() != 2 {
		t.Fatalf("首发和重放应各发起一次 HTTP，实际共 %d 次", calls.Load())
	}
	if n := countRetries(); n != 1 {
		t.Fatalf("重放失败不得再入重试队列：重试行应仍为 1（只有负对照那条），实际 %d", n)
	}
	if rejection := AsChannelError(sendErr); rejection == nil || !rejection.Retryable {
		t.Fatalf("重放应模拟可重试的平台失败，实际 %v", sendErr)
	}
}

func TestSendOutbound_ReleasesClaimOnFailure(t *testing.T) {
	for _, scenario := range []struct {
		name       string
		retryQueue bool
	}{
		{name: "pending_retry_blocks_duplicate", retryQueue: true},
		{name: "without_queue_allows_resend"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			database := outboundParityDB(t)
			svc := newOutboundParityService(t, database)
			svc.ingressSvc = nil
			if !scenario.retryQueue {
				svc.delayedRepo = nil
			}
			eventID := "evt-t110-release-" + scenario.name
			releaseReplyClaimForTest(t, eventID)
			hub, calls := dingtalkRetryHub(t, eventID)
			ctx := tenant.WithTenantID(context.Background(), 1)
			send := func(content string) error {
				t.Helper()
				payload := &ParsedPayload{EventID: eventID, Sender: "staff", Content: "在吗"}
				sent, err := svc.sendOutbound(ctx, ChannelDingTalk, "107", payload, content, hub, nil)
				if sent || err == nil || agent_runtime.HasReplied(eventID) {
					t.Fatalf("发送失败后应释放事件认领，sent=%v err=%v claimed=%v", sent, err, agent_runtime.HasReplied(eventID))
				}
				return err
			}
			const originalContent = "首发正文"
			if err := send(originalContent); !strings.Contains(err.Error(), "310000") || calls.Load() != 1 {
				t.Fatalf("首次请求应收到一次平台拒绝，err=%v calls=%d", err, calls.Load())
			}
			if !scenario.retryQueue {
				if err := send(originalContent); !strings.Contains(err.Error(), "310000") || calls.Load() != 2 {
					t.Fatalf("无队列时再次发送应到达平台，err=%v calls=%d", err, calls.Load())
				}
				return
			}
			correlationID := newOutboundCorrelation(ChannelDingTalk, "107", hub.ConversationID, eventID)
			pendingRetry := func() *model.DelayedOutboundReply {
				t.Helper()
				retry, err := svc.delayedRepo.FindByCorrelationID(ctx, 1, correlationID)
				if err != nil || retry == nil || retry.ID == 0 || retry.Kind != model.DelayedKindSendRetry || retry.Status != model.DelayedStatusPending || retry.Content != originalContent {
					t.Fatalf("原回复应保留为待重试任务，任务=%+v err=%v", retry, err)
				}
				return retry
			}
			original := pendingRetry()
			rejection := AsChannelError(send("二次正文"))
			if rejection == nil || rejection.Category != CategoryBadRequest || rejection.Retryable || calls.Load() != 1 {
				t.Fatalf("已入队的回复应在发起第二次 HTTP 前被拒绝，err=%v calls=%d", rejection, calls.Load())
			}
			if current := pendingRetry(); current.ID != original.ID || !current.SendAt.Equal(original.SendAt) {
				t.Fatalf("重复请求改变了原任务或调度时间，原 ID=%d 现 ID=%d", original.ID, current.ID)
			}
			var count int64
			if err := database.WithContext(ctx).Model(&model.DelayedOutboundReply{}).Where("tenant_id = ?", 1).Count(&count).Error; err != nil || count != 1 {
				t.Fatalf("应只保留原任务，实际 %d 条，err=%v", count, err)
			}
		})
	}
}
