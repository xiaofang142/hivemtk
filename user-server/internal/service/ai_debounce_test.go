package service

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"hivemtk-user/internal/cache"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

type stubAITrigger struct {
	mu    sync.Mutex
	calls []stubAICall
}

type stubAICall struct {
	conversationID string
	content        string
	eventID        string
	meta           TriggerInboundMeta
	claim          *replyMessageBatchClaim
}

func (s *stubAITrigger) TriggerInboundAI(ctx context.Context, channel, accountID, conversationID, customerID, content, eventID string, opts ...TriggerInboundOption) {
	var meta TriggerInboundMeta
	for _, opt := range opts {
		opt(&meta)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, stubAICall{conversationID: conversationID, content: content, eventID: eventID, meta: meta, claim: replyMessageBatchClaimFromContext(ctx)})
}

func (s *stubAITrigger) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.calls)
}

func (s *stubAITrigger) last() stubAICall {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.calls) == 0 {
		return stubAICall{}
	}
	return s.calls[len(s.calls)-1]
}

// debounceFixtureSeq 单调递增的 fixture 序号。
// sessionID 不能取 time.Now().UnixNano():Windows 墙钟粒度粗(亚毫秒级),
// 全量套件中相邻的快速测试极易取到相同时间戳,进而得到相同 conversationID。
var debounceFixtureSeq atomic.Int64

func newDebounceFixture(t *testing.T, seconds int) (*InboxIngressService, *stubAITrigger, string) {
	t.Helper()
	// 每个 fixture 使用独立内存缓存,而非 cache.GetGlobalCache() 的进程级单例:
	// triggerAIForEvent 触发前会对 hivemtk:ai_processing:<conv> 做 SetNX(TTL 2 分钟),
	// 防抖链路自身不释放该排他锁(生产中由 AI 完成回调释放)。若与其他测试共享
	// 全局缓存,前序测试遗留的排他锁会静默跳过本次触发,导致偶发失败。
	memCache := cache.NewMemoryCache()
	t.Cleanup(memCache.Close)
	svc := NewInboxIngressService()
	svc.cache = memCache
	stub := &stubAITrigger{}
	svc.aiTrigger = stub
	seq := debounceFixtureSeq.Add(1)
	return svc, stub, fmt.Sprintf("debounce-test-%s-%d-%d", t.Name(), seq, seconds)
}

func newAuthorizedDebounceFixture(t *testing.T, seconds int) (*replyIngressFixture, *stubAITrigger, string) {
	t.Helper()
	fixture := newAuthorizedReplyIngressFixture(t, "xiaohongshu", "acc-1")
	stub := &stubAITrigger{}
	fixture.svc.SetAITrigger(stub)
	seq := debounceFixtureSeq.Add(1)
	return fixture, stub, fmt.Sprintf("debounce-test-%s-%d-%d", t.Name(), seq, seconds)
}

func triggerRegisteredDebounceEvent(t *testing.T, fixture *replyIngressFixture, event *model.MessageEvent) {
	t.Helper()
	fixture.registerInbound(t, event)
	fixture.requirePendingReceipt(t, event)
	fixture.svc.triggerAIWithDebounce(fixture.ctx, event)
}

func requireDebounceClaim(t *testing.T, call stubAICall, messages int) *replyMessageBatchClaim {
	t.Helper()
	if call.claim == nil || call.claim.batch == nil || len(call.claim.batch.MessageIDs) != messages || call.meta.ReplyAuthorization == nil ||
		!call.meta.ReplyAuthorization.Enforced || !call.meta.ReplyAuthorization.Allowed {
		t.Fatalf("防抖触发必须经强制授权并认领 %d 条来源，实际 %+v", messages, call)
	}
	return call.claim
}

func debounceEvent(sessionID, content string, seconds int) *model.MessageEvent {
	conv := sessionID + "-conv"
	return &model.MessageEvent{
		EventID:        sessionID + "-" + fmt.Sprint(time.Now().UnixNano()),
		SessionID:      sessionID,
		Channel:        "xiaohongshu",
		SenderID:       conv,
		SenderType:     "customer",
		MsgType:        "text",
		Timestamp:      time.Now(),
		Content:        content,
		ConversationID: conv,
		Extra: map[string]any{
			"account_id":          "acc-1",
			"ai_debounce_seconds": seconds,
		},
	}
}

func TestAIDebounce_CoalesceWindow(t *testing.T) {
	fixture, stub, session := newAuthorizedDebounceFixture(t, 1)
	if err := fixture.database.WithContext(fixture.ctx).Model(&model.ChannelAccount{}).Where("name = ?", "acc-1").Update("private_reply_message_threshold", 3).Error; err != nil {
		t.Fatal(err)
	}

	triggerRegisteredDebounceEvent(t, fixture, debounceEvent(session, "在吗", 1))
	triggerRegisteredDebounceEvent(t, fixture, debounceEvent(session, "有个问题", 1))
	triggerRegisteredDebounceEvent(t, fixture, debounceEvent(session, "就是那个订单", 1))

	if got := stub.count(); got != 0 {
		t.Fatalf("窗口内不应触发 AI, got %d calls", got)
	}

	deadline := time.Now().Add(4 * time.Second)
	for stub.count() == 0 && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if stub.count() != 1 {
		t.Fatalf("窗口关闭后应恰好触发 1 次 AI, got %d", stub.count())
	}
	last := stub.last()
	requireDebounceClaim(t, last, 3)
	for _, want := range []string{"在吗", "有个问题", "就是那个订单"} {
		if !strings.Contains(last.content, want) {
			t.Fatalf("合并内容应包含 %q, got %q", want, last.content)
		}
	}

	if strings.Index(last.content, "在吗") > strings.Index(last.content, "就是那个订单") {
		t.Fatalf("合并内容应为时间序, got %q", last.content)
	}
}

// TestAIDebounce_NaturalOrder 带客户端序号的补报/重试必须按 (seq,content) 升序合并，
// 回复锚点取最大序号；不能沿用旧路径的「到达顺序反转」。
func TestAIDebounce_NaturalOrder(t *testing.T) {
	fixture, stub, session := newAuthorizedDebounceFixture(t, 1)
	if err := fixture.database.WithContext(fixture.ctx).Model(&model.ChannelAccount{}).Where("name = ?", "acc-1").Update("private_reply_message_threshold", 3).Error; err != nil {
		t.Fatal(err)
	}

	arrivals := []struct {
		seq     int64
		content string
	}{{2, "第二条"}, {1, "第一条"}, {3, "第三条"}}
	wantEventID := ""
	for _, a := range arrivals {
		ev := debounceEvent(session, a.content, 1)
		ev.ClientSeq = a.seq
		ev.ConversationKey = "stable-group-key"
		if a.seq == 3 {
			wantEventID = ev.EventID
		}
		triggerRegisteredDebounceEvent(t, fixture, ev)
	}

	deadline := time.Now().Add(4 * time.Second)
	for stub.count() == 0 && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if stub.count() != 1 {
		t.Fatalf("窗口关闭后应恰好触发 1 次 AI, got %d", stub.count())
	}
	last := stub.last()
	requireDebounceClaim(t, last, 3)
	for i, want := range []string{"第一条", "第二条", "第三条"} {
		got := strings.Index(last.content, want)
		if got < 0 {
			t.Fatalf("合并内容应包含 %q, got %q", want, last.content)
		}
		if i > 0 && got <= strings.Index(last.content, []string{"第一条", "第二条", "第三条"}[i-1]) {
			t.Fatalf("合并内容未按自然序号排序, got %q", last.content)
		}
	}
	if last.meta.ClientSeq != 3 || last.meta.ReplyToSeq != 3 || last.meta.ReplyToEventID != wantEventID {
		t.Fatalf("回复锚点应取最大序号: %+v", last.meta)
	}
}

func TestAIDebounce_TransferKeywordExempt(t *testing.T) {
	fixture, stub, session := newAuthorizedDebounceFixture(t, 3)
	triggerRegisteredDebounceEvent(t, fixture, debounceEvent(session, "我要转人工客服", 3))
	if stub.count() != 1 {
		t.Fatalf("转人工关键词应立即触发 1 次, got %d", stub.count())
	}
	if stub.last().content != "我要转人工客服" {
		t.Fatalf("豁免路径内容不应被合并改写, got %q", stub.last().content)
	}
	requireDebounceClaim(t, stub.last(), 1)
}

func TestAIDebounce_MediaExempt(t *testing.T) {
	svc, stub, session := newDebounceFixture(t, 3)
	svc.triggerAIWithDebounce(context.Background(), debounceEvent(session, "", 3))
	if stub.count() != 1 {
		t.Fatalf("媒体消息应立即触发 1 次, got %d", stub.count())
	}
}

func TestAIDebounce_DisabledByEnv(t *testing.T) {
	t.Setenv("AI_DEBOUNCE_SECONDS", "0")
	fixture, stub, session := newAuthorizedDebounceFixture(t, 0)
	svc, ctx := fixture.svc, fixture.ctx
	triggerRegisteredDebounceEvent(t, fixture, debounceEvent(session, "第一条", 0))
	if stub.count() != 1 {
		t.Fatalf("禁用防抖应立即触发第 1 次, got %d", stub.count())
	}
	if err := requireDebounceClaim(t, stub.last(), 1).consume(ctx); err != nil {
		t.Fatalf("完成首批次失败，错误 %v", err)
	}
	svc.ReleaseAIProcessingFlag(ctx, session+"-conv", inboxScopeForEvent(debounceEvent(session, "", 0)))
	triggerRegisteredDebounceEvent(t, fixture, debounceEvent(session, "第二条", 0))
	if stub.count() != 2 {
		t.Fatalf("释放锁后第二条应立即触发, got %d", stub.count())
	}
	requireDebounceClaim(t, stub.last(), 1)
}

func TestCoalescePending(t *testing.T) {
	got := coalescePending([]string{"第三条", "第二条", "第一条"})
	if got[0] != "第一条" || got[2] != "第三条" {
		t.Fatalf("应反转为时间序, got %v", got)
	}
	many := make([]string, aiDebounceMaxMessages+5)
	for i := range many {
		many[i] = fmt.Sprintf("m%d", i)
	}
	out := coalescePending(many)
	if len(out) != aiDebounceMaxMessages {
		t.Fatalf("应截断到 %d 条, got %d", aiDebounceMaxMessages, len(out))
	}
}

func TestAIDebounce_NewWindowAfterClose(t *testing.T) {
	fixture, stub, session := newAuthorizedDebounceFixture(t, 1)
	svc, ctx := fixture.svc, fixture.ctx
	triggerRegisteredDebounceEvent(t, fixture, debounceEvent(session, "第一窗口", 1))
	deadline := time.Now().Add(4 * time.Second)
	for stub.count() == 0 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if stub.count() != 1 {
		t.Fatalf("第一窗口应触发, got %d", stub.count())
	}
	if err := requireDebounceClaim(t, stub.last(), 1).consume(ctx); err != nil {
		t.Fatalf("完成首窗口批次失败，错误 %v", err)
	}

	svc.ReleaseAIProcessingFlag(ctx, session+"-conv", inboxScopeForEvent(debounceEvent(session, "", 1)))

	triggerRegisteredDebounceEvent(t, fixture, debounceEvent(session, "第二窗口", 1))
	deadline = time.Now().Add(4 * time.Second)
	for stub.count() < 2 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if stub.count() != 2 {
		t.Fatalf("第二窗口应独立触发, got %d", stub.count())
	}
	if !strings.Contains(stub.last().content, "第二窗口") {
		t.Fatalf("第二窗口内容错误: %q", stub.last().content)
	}
	requireDebounceClaim(t, stub.last(), 1)
}

func TestAIDebounce_AdaptiveSilentFirstMessageImmediate(t *testing.T) {
	fixture := newReplyIngressFixtureWithDB(t, testutil.NewTestDB, "douyin", "acc-adaptive", &model.ChannelRouteRule{})
	const conversation = "adaptive-silent"
	previousAt := time.Now().Add(-2 * time.Minute)
	previous := &model.MessageHub{
		TenantID: tenant.DefaultTenantID, Platform: fixture.scope.Platform, AccountID: fixture.scope.AccountID, ConversationID: conversation,
		MsgID: "mh:adp-old", Direction: "inbound", MsgType: "text", Content: "更早的一条", SenderID: "cust1",
		Status: "received", CreatedAt: previousAt, SentAt: previousAt,
	}
	if err := fixture.svc.hubRepo.Create(fixture.ctx, previous); err != nil {
		t.Fatalf("写入两分钟前的入站失败，错误 %v", err)
	}
	event := fixture.inbound("mh:adp-new", conversation, "你好，介绍下项目", time.Now())
	event.Extra["ai_debounce_seconds"] = 12
	started := time.Now()
	result, err := fixture.svc.HandleIngressMessage(fixture.ctx, event)
	if err != nil || result == nil || !result.Accepted || !result.QueuedForAI || result.Duplicate {
		t.Fatalf("静默后首条消息应通过入站校验，实际 %+v，错误 %v", result, err)
	}
	if elapsed := time.Since(started); elapsed >= 2*time.Second || fixture.trigger.called != 1 || fixture.trigger.lastEventID != event.EventID {
		t.Fatalf("静默后首条消息应跳过 12 秒合并窗立即触发一次 AI，实际 %d 次，事件 %q，耗时 %v", fixture.trigger.called, fixture.trigger.lastEventID, elapsed)
	}
	fixture.requireClaim(t, event.EventID)
}

func TestAIDebounce_StaleOccurredAtStillCoalesces(t *testing.T) {
	fixture := newReplyIngressFixtureWithDB(t, testutil.NewTestDB, "douyin", "acc-stale", &model.ChannelRouteRule{})
	trigger := &ingressIdentityTrigger{calls: make(chan ingressIdentityCall, 2)}
	fixture.svc.SetAITrigger(trigger)
	recovery := &fakeAIReplyRecoveryRecorder{}
	fixture.svc.SetAIReplyRecoveryRecorder(recovery)
	const conversation = "adaptive-backfill"
	now := time.Now()
	fixture.persistHistory(t, fixture.inbound("mh:stale-history", conversation, "刚落库的历史消息", now.Add(-2*time.Hour)))
	event := fixture.inbound("mh:stale-live", conversation, "补报的客户问题", now.Add(-2*time.Minute))
	event.Extra["ai_debounce_seconds"] = 1
	result, err := fixture.svc.HandleIngressMessage(fixture.ctx, event)
	if err != nil || result == nil || !result.Accepted || !result.QueuedForAI || result.Duplicate {
		t.Fatalf("补报消息应入队，实际 %+v，错误 %v", result, err)
	}
	if tasks := recovery.snapshot(); len(tasks) != 1 || tasks[0].Reason != aiReplyRecoveryReasonDebounceWindow || tasks[0].ConversationID != conversation {
		t.Fatalf("连续落库的消息应打开一次合并窗，实际补偿任务 %+v", tasks)
	}
	select {
	case <-trigger.calls:
		t.Fatal("补报的旧消息不得绕过合并窗立即触发 AI")
	case <-time.After(300 * time.Millisecond):
	}
	call := requireIngressIdentityCall(t, trigger, event.Channel, fixture.scope.AccountID)
	claim := replyMessageBatchClaimFromContext(call.ctx)
	hub, err := fixture.svc.findIngressEvent(fixture.ctx, event, event.EventID)
	if err != nil || hub == nil || call.conv != conversation || call.content != event.Content || claim == nil || claim.batch == nil ||
		len(claim.batch.MessageIDs) != 1 || claim.batch.MessageIDs[0] != strconv.FormatUint(uint64(hub.ID), 10) {
		t.Fatalf("窗口结束仅应认领回复期内的消息，实际回调 %+v，批次 %+v，错误 %v", call, claim, err)
	}
}
