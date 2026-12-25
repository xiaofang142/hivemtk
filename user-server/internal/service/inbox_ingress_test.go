package service

import (
	"context"
	"strconv"
	"testing"
	"time"

	"hivemtk-user/internal/cache"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func newAuthorizedReplyIngressFixture(t *testing.T, platform, accountID string, models ...any) *replyIngressFixture {
	t.Helper()
	models = append(models, &model.AIAgent{}, &model.ChannelRouteRule{})
	if platform == model.ChannelWhatsApp {
		models = append(models, &model.AdapterAccount{})
	}
	fixture := newReplyIngressFixtureWithDB(t, testutil.NewTestDB, platform, accountID, models...)
	if platform == model.ChannelWhatsApp {
		id, err := strconv.ParseUint(accountID, 10, 64)
		if err != nil || id == 0 {
			t.Fatalf("WhatsApp 平台账号必须为有效主键，实际 %q", accountID)
		}
		account := model.AdapterAccount{GroupCode: "whatsapp", ID: uint(id), TenantID: tenant.WriteTenantID(fixture.ctx), AccountName: accountID, Status: 1}
		if err := fixture.database.WithContext(fixture.ctx).Create(&account).Error; err != nil {
			t.Fatalf("创建 WhatsApp 平台账号失败，错误 %v", err)
		}
	}
	decision, err := NewAccountMessageGate().Decide(fixture.ctx, AccountMessageScope{
		Namespace: defaultAccountNamespace(platform), GroupCode: platform, AccountID: accountID,
	}, AccountMessageReply)
	if err != nil || !decision.Enabled || decision.Account == nil {
		t.Fatalf("回复夹具必须解析到启用的真实账号，实际 %+v，错误 %v", decision, err)
	}
	agent := model.AIAgent{
		ID: decision.AgentID, TenantID: tenant.WriteTenantID(fixture.ctx), AgentCode: "authorized-ingress-reply",
		Name: "入站回复测试", Persona: "处理测试咨询", Status: 1,
	}
	if err := fixture.database.WithContext(fixture.ctx).Create(&agent).Error; err != nil {
		t.Fatalf("创建真实回复智能体失败，错误 %v", err)
	}
	policy := model.AgentQualityPolicy{
		TenantID: agent.TenantID, GroupCode: platform, AccountID: decision.Account.ID, Module: "reply",
		AgentID: agent.ID, Version: 1, Mode: "enforce", IsCurrent: true,
	}
	if err := fixture.database.WithContext(fixture.ctx).Create(&policy).Error; err != nil {
		t.Fatalf("创建强制回复授权策略失败，错误 %v", err)
	}
	return fixture
}

func TestInboxIngress_NormalizeEvent_Defaults(t *testing.T) {
	_mc1 := cache.NewMemoryCache()
	defer _mc1.Close()
	svc := NewInboxIngressService()
	svc.cache = _mc1

	event := &model.MessageEvent{
		GroupCode: model.ChannelWeb,
		SenderID:  "user-001",
		Content:   "hi",
	}
	if err := svc.NormalizeEvent(context.Background(), event); err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if event.EventID == "" {
		t.Fatal("EventID should be auto-assigned")
	}
	if event.SessionID == "" {
		t.Fatal("SessionID should be derived")
	}
	if event.MsgType != model.MsgTypeText {
		t.Fatalf("MsgType default = text, got %q", event.MsgType)
	}
	if event.Timestamp.IsZero() {
		t.Fatal("Timestamp should be set")
	}
}

func TestInboxIngress_NormalizeEvent_RejectsEmptyChannel(t *testing.T) {
	_mc2 := cache.NewMemoryCache()
	defer _mc2.Close()
	svc := NewInboxIngressService()
	svc.cache = _mc2
	err := svc.NormalizeEvent(context.Background(), &model.MessageEvent{SenderID: "x"})
	if err == nil {
		t.Fatal("expected error for empty channel")
	}
}

func TestInboxIngress_NormalizeEvent_EmptySenderFallsBack(t *testing.T) {
	_mc3 := cache.NewMemoryCache()
	defer _mc3.Close()
	svc := NewInboxIngressService()
	svc.cache = _mc3
	ev := &model.MessageEvent{GroupCode: model.ChannelWeb}
	if err := svc.NormalizeEvent(context.Background(), ev); err != nil {
		t.Fatalf("空 sender_id 应走兜底而非报错，实际: %v", err)
	}
	if ev.SenderID == "" {
		t.Fatal("空 sender_id 兜底后不应为空")
	}
}

func TestInboxIngress_HumanLockCycle(t *testing.T) {
	ctx := context.Background()
	c := cache.NewMemoryCache()
	defer c.Close()
	svc := NewInboxIngressService()
	svc.cache = c

	sessionID := "sess-lock-test"
	locked, err := svc.IsSessionHumanLocked(ctx, sessionID)
	if err != nil {
		t.Fatalf("check lock: %v", err)
	}
	if locked {
		t.Fatal("session should not be locked initially")
	}

	if err := svc.LockSessionForHuman(ctx, sessionID, "test"); err != nil {
		t.Fatalf("lock: %v", err)
	}
	locked, _ = svc.IsSessionHumanLocked(ctx, sessionID)
	if !locked {
		t.Fatal("session should be locked after LockSessionForHuman")
	}

	if err := svc.UnlockSessionForHuman(ctx, sessionID); err != nil {
		t.Fatalf("unlock: %v", err)
	}
	locked, _ = svc.IsSessionHumanLocked(ctx, sessionID)
	if locked {
		t.Fatal("session should be unlocked after UnlockSessionForHuman")
	}
}

func TestInboxIngress_AIProcessingLockSerializes(t *testing.T) {
	ctx := context.Background()
	c := cache.NewMemoryCache()
	defer c.Close()
	svc := NewInboxIngressService()
	svc.cache = c

	sessionID := "sess-ai-lock"

	ok1, err := svc.tryAcquireAILock(ctx, sessionID)
	if err != nil {
		t.Fatalf("acquire1: %v", err)
	}
	if !ok1 {
		t.Fatal("first acquire should succeed")
	}

	ok2, _ := svc.tryAcquireAILock(ctx, sessionID)
	if ok2 {
		t.Fatal("second acquire should fail (key exists)")
	}

	svc.ReleaseAILock(ctx, sessionID)
	ok3, _ := svc.tryAcquireAILock(ctx, sessionID)
	if !ok3 {
		t.Fatal("acquire after release should succeed")
	}
	svc.ReleaseAILock(ctx, sessionID)
}

func TestInboxIngress_PendingQueue(t *testing.T) {
	ctx := context.Background()
	c := cache.NewMemoryCache()
	defer c.Close()
	svc := NewInboxIngressService()
	svc.cache = c

	sessionID := "sess-pending"

	if err := svc.AppendPendingMessage(ctx, sessionID, "msg-1"); err != nil {
		t.Fatalf("append1: %v", err)
	}
	if err := svc.AppendPendingMessage(ctx, sessionID, "msg-2"); err != nil {
		t.Fatalf("append2: %v", err)
	}
	if err := svc.AppendPendingMessage(ctx, sessionID, "msg-3"); err != nil {
		t.Fatalf("append3: %v", err)
	}

	items, err := svc.PopPendingMessages(ctx, sessionID)
	if err != nil {
		t.Fatalf("pop: %v", err)
	}
	if len(items) != 3 {
		t.Fatalf("expected 3 pending, got %d", len(items))
	}

	items2, _ := svc.PopPendingMessages(ctx, sessionID)
	if len(items2) != 0 {
		t.Fatalf("expected empty after first pop, got %d", len(items2))
	}
}

func TestInboxIngress_HandleIngressMessage_HumanLockedBypassesAI(t *testing.T) {
	ctx := context.Background()
	c := cache.NewMemoryCache()
	defer c.Close()
	svc := NewInboxIngressService()
	svc.cache = c

	sessionID := "sess-h-lock-bypass"
	if err := svc.LockSessionForHuman(ctx, sessionID, "test"); err != nil {
		t.Fatalf("lock: %v", err)
	}

	event := &model.MessageEvent{
		SessionID: sessionID,
		GroupCode: model.ChannelTelegram,
		SenderID:  "tg-user-1",
		Content:   "我被锁住了",
	}
	result, err := svc.HandleIngressMessage(ctx, event)
	if err != nil {
		t.Fatalf("handle: %v", err)
	}
	if !result.Accepted {
		t.Fatal("should be accepted")
	}
	if !result.HumanLocked {
		t.Fatal("should flag human_locked")
	}
	if result.QueuedForAI {
		t.Fatal("should not be queued for AI when human-locked")
	}
}

func TestInboxIngress_HandleIngressMessage_TriggersAITrigger(t *testing.T) {
	t.Setenv("AI_DEBOUNCE_SECONDS", "0")
	fixture := newAuthorizedReplyIngressFixture(t, model.ChannelWhatsApp, "41")
	ctx, svc, trigger := fixture.ctx, fixture.svc, fixture.trigger

	event := &model.MessageEvent{
		GroupCode:  model.ChannelWhatsApp,
		SenderID:   "wa-1",
		SenderType: "customer",
		Content:    "hi",
		EventID:    "evt-test-1",
		Timestamp:  time.Now(),
		Extra:      map[string]interface{}{"account_id": "41"},
	}
	result, err := svc.HandleIngressMessage(ctx, event)
	if err != nil {
		t.Fatalf("handle: %v", err)
	}
	if !result.Accepted || !result.QueuedForAI {
		t.Fatalf("expected accepted+queued_for_ai, got %+v", result)
	}
	if result.HumanLocked {
		t.Fatal("should not be human_locked")
	}
	if trigger.called != 1 {
		t.Fatalf("aiTrigger should be invoked once, got %d", trigger.called)
	}
	if trigger.lastChannel != model.ChannelWhatsApp {
		t.Fatalf("channel mismatch: got %q", trigger.lastChannel)
	}
	if trigger.lastAccount != "41" {
		t.Fatalf("account mismatch: got %q", trigger.lastAccount)
	}
	if trigger.lastContent != "hi" {
		t.Fatalf("content mismatch: got %q", trigger.lastContent)
	}
	if trigger.lastEventID != "evt-test-1" {
		t.Fatalf("eventID mismatch: got %q", trigger.lastEventID)
	}
	fixture.requireClaim(t, event.EventID)
	if trigger.lastMeta.ReplyAuthorization == nil || !trigger.lastMeta.ReplyAuthorization.Enforced || !trigger.lastMeta.ReplyAuthorization.Allowed {
		t.Fatalf("有效入站必须经过强制授权，实际 %+v", trigger.lastMeta)
	}
}

func TestInboxIngress_AuthorizedAccountStillRejectsUnknownDirectionAndHistory(t *testing.T) {
	t.Setenv("AI_DEBOUNCE_SECONDS", "0")
	fixture := newAuthorizedReplyIngressFixture(t, "douyin", "direction-history")
	unknown := fixture.inbound("unknown-direction", "unknown-conversation", "未确认方向的消息", time.Now())
	unknown.SenderType = "unknown"
	history := fixture.inbound("old-inbound", "history-conversation", "超过回复期的消息", time.Now().Add(-time.Hour))
	for _, event := range []*model.MessageEvent{unknown, history} {
		result, err := fixture.svc.HandleIngressMessage(fixture.ctx, event)
		if err != nil || result == nil || !result.Accepted || result.QueuedForAI || fixture.trigger.called != 0 {
			t.Fatalf("授权账号的未知方向及历史消息仍不得触发，实际 %+v，次数 %d，错误 %v", result, fixture.trigger.called, err)
		}
	}
	live := fixture.inbound("known-live", "live-conversation", "可信的新咨询", time.Now())
	result, err := fixture.svc.HandleIngressMessage(fixture.ctx, live)
	if err != nil || result == nil || !result.QueuedForAI || fixture.trigger.called != 1 {
		t.Fatalf("同账号合法新消息必须触发一次，实际 %+v，次数 %d，错误 %v", result, fixture.trigger.called, err)
	}
	fixture.requireClaim(t, live.EventID)
}

func TestInboxIngress_HandleIngressMessage_QueuesWhileAIBusy(t *testing.T) {
	ctx := context.Background()
	c := cache.NewMemoryCache()
	defer c.Close()
	svc := NewInboxIngressService()
	svc.cache = c

	first := &model.MessageEvent{
		GroupCode:  model.ChannelWeb,
		SenderID:   "user-x",
		SenderType: "customer",
		Content:    "first",
	}
	r1, err := svc.HandleIngressMessage(ctx, first)
	if err != nil {
		t.Fatalf("first handle: %v", err)
	}
	_ = r1.SessionID

	second := &model.MessageEvent{
		GroupCode:  model.ChannelWeb,
		SenderID:   "user-x",
		SenderType: "customer",
		Content:    "second",
	}
	r2, err := svc.HandleIngressMessage(ctx, second)
	if err != nil {
		t.Fatalf("second handle: %v", err)
	}
	if !r2.QueuedForAI {
		t.Fatalf("second message should be queued, got %+v", r2)
	}
	if r2.Reason == "" {
		t.Fatal("reason should be set for queued message")
	}
}

func TestInboxIngress_IsSessionAIBusy(t *testing.T) {
	ctx := context.Background()
	c := cache.NewMemoryCache()
	defer c.Close()
	svc := NewInboxIngressService()
	svc.cache = c

	sessionID := "sess-ai-busy-check"
	busy, _ := svc.IsSessionAIBusy(ctx, sessionID)
	if busy {
		t.Fatal("should not be busy initially")
	}

	svc.tryAcquireAILock(ctx, sessionID)
	busy, _ = svc.IsSessionAIBusy(ctx, sessionID)
	if !busy {
		t.Fatal("should be busy after lock")
	}
}

func TestInboxIngress_EndToEndScenario(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	c := cache.NewMemoryCache()

	defer c.Close()
	svc := NewInboxIngressService()
	svc.cache = c

	r1, err := svc.HandleIngressMessage(ctx, &model.MessageEvent{
		GroupCode:  model.ChannelTelegram,
		SenderID:   "tg-customer-1",
		SenderType: "customer",
		Content:    "你好",
	})
	if err != nil {
		t.Fatalf("scenario step1: %v", err)
	}
	if !r1.QueuedForAI {
		t.Fatal("first message should trigger AI")
	}

	r2, err := svc.HandleIngressMessage(ctx, &model.MessageEvent{
		GroupCode:  model.ChannelTelegram,
		SenderID:   "tg-customer-1",
		SenderType: "customer",
		Content:    "在线吗",
	})
	if err != nil {
		t.Fatalf("scenario step2: %v", err)
	}
	if !r2.QueuedForAI {
		t.Fatal("second message should be queued (AI lock held)")
	}

	if err := svc.LockSessionForHuman(ctx, r1.SessionID, "用户要求转人工"); err != nil {
		t.Fatalf("scenario step3 lock: %v", err)
	}

	r4, err := svc.HandleIngressMessage(ctx, &model.MessageEvent{
		GroupCode:  model.ChannelTelegram,
		SenderID:   "tg-customer-1",
		SenderType: "customer",
		Content:    "我要找活人",
	})
	if err != nil {
		t.Fatalf("scenario step4: %v", err)
	}
	if !r4.HumanLocked {
		t.Fatal("after human lock, message should be human-locked")
	}

	if err := svc.UnlockSessionForHuman(ctx, r1.SessionID); err != nil {
		t.Fatalf("scenario step5 unlock: %v", err)
	}
	svc.ReleaseAILock(ctx, r1.SessionID)
	r5, err := svc.HandleIngressMessage(ctx, &model.MessageEvent{
		GroupCode:  model.ChannelTelegram,
		SenderID:   "tg-customer-1",
		SenderType: "customer",
		Content:    "我又来了",
	})
	if err != nil {
		t.Fatalf("scenario step5: %v", err)
	}
	if r5.HumanLocked {
		t.Fatal("after unlock, message should not be human-locked")
	}
	if !r5.QueuedForAI {
		t.Fatal("after unlock, AI should be triggered again")
	}
}
