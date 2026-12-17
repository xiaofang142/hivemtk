package service

import (
	"strconv"
	"testing"
	"time"

	"hivemtk-user/internal/cache"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestCS04_TakeoverStateChain_FullJourney(t *testing.T) {
	previousConfig := GlobalConfigParam()
	config := &ConfigParamService{cache: map[string]paramEntry{}, loaded: map[string]bool{}, nowFn: time.Now}
	for _, prefix := range []string{"", tenantCachePrefix(tenant.DefaultTenantID)} {
		config.cache[prefix+"bridge."+BridgeAIDebounceParam] = paramEntry{value: "0", expiresAt: time.Now().Add(time.Hour)}
	}
	SetGlobalForTest(config)
	t.Cleanup(func() { SetGlobalForTest(previousConfig) })
	fixture := newReplyIngressFixtureWithDB(t, testutil.NewTestDB, c01Channel, c01AccountA1,
		&model.ChannelRouteRule{}, &model.InboxConversation{},
		&model.CustomerSession{}, &model.SessionMessage{},
		&model.AgentStatus{}, &model.Customer{}, &model.UserBlacklist{},
		&model.AISuggestion{}, &model.QuickReply{}, &model.SessionTag{},
	)
	ingress, inner, ctx := fixture.svc, fixture.trigger, fixture.ctx
	ingress.cache = cache.GetGlobalCache()
	svc := NewCustomerSessionService()

	nonce := strconv.FormatInt(time.Now().UnixNano(), 10)
	conv := "cs04-conv-chain-" + nonce
	sender := "cs04-openid-chain-" + nonce
	sessionKey := c01Channel + ":" + sender

	t.Cleanup(func() {
		ingress.ReleaseAIProcessingFlag(ctx, conv, fixture.scope)
		if err := ingress.UnlockSessionForHuman(ctx, sessionKey); err != nil {
			t.Errorf("清理接管锁失败，错误 %v", err)
		}
	})

	ev1 := c01DouyinSampleEvent("cs04-evt-chain-1", conv, sender, c01AccountA1, c01Question)
	res1, err := ingress.HandleIngressMessage(ctx, ev1)
	if err != nil {
		t.Fatalf("拍1 入站失败: %v", err)
	}
	if !res1.Accepted || !res1.QueuedForAI {
		t.Fatalf("拍1 应 accepted+queued_for_ai，实际 %+v", res1)
	}
	if inner.called != 1 {
		t.Fatalf("拍1 AI 触发应恰 1 次，实际 %d", inner.called)
	}
	firstClaim := fixture.requireClaim(t, ev1.EventID)
	if err := firstClaim.consume(ctx); err != nil {
		t.Fatalf("拍1 消费首轮回复批次失败，错误 %v", err)
	}
	ingress.ReleaseAIProcessingFlag(ctx, conv, fixture.scope)
	sess, err := svc.CreateSession(ctx, &CreateSessionRequest{
		Platform:  model.Platform(c01Channel),
		AccountID: c01AccountA1,
		UserID:    sender,
		OneID:     sender,
	})
	if err != nil {
		t.Fatalf("建会话失败: %v", err)
	}
	if err := svc.sessionRepo.Update(ctx, &model.CustomerSession{
		ID: sess.ID, TenantID: sess.TenantID, SessionID: sessionKey, Platform: sess.Platform, AccountID: sess.AccountID,
		UserID: sess.UserID, OneID: sess.OneID, Status: sess.Status, Priority: sess.Priority,
		HandlerType: model.HandlerTypeAI, CreatedAt: sess.CreatedAt, UpdatedAt: sess.UpdatedAt,
	}); err != nil {
		t.Fatalf("对齐 session_id 失败: %v", err)
	}
	if got, _ := svc.GetSessionByID(ctx, sess.ID); got.HandlerType != model.HandlerTypeAI {
		t.Fatalf("拍1 会话应 AI 托管（编排器建立后的初态），实际 %v", got.HandlerType)
	}

	agent := &model.AgentStatus{AgentID: 7201, AgentName: "cs04-链坐席", Status: "online", MaxSessions: 5, ActiveSessions: 0}
	if err := svc.agentRepo.Create(ctx, agent); err != nil {
		t.Fatalf("登记坐席失败: %v", err)
	}
	if err := svc.TakeoverByAgent(ctx, &TakeoverRequest{SessionID: sess.ID, AgentID: 7201, Reason: "cs04 链-接管"}); err != nil {
		t.Fatalf("拍2 接管失败: %v", err)
	}
	got2, _ := svc.GetSessionByID(ctx, sess.ID)
	if got2.HandlerType != model.HandlerTypeHuman || got2.Status != model.SessionStatusHumanHandling || got2.AgentID != 7201 {
		t.Fatalf("拍2 接管态不符: handler=%v status=%v agent=%d", got2.HandlerType, got2.Status, got2.AgentID)
	}
	locked2, _ := ingress.IsSessionHumanLocked(ctx, sessionKey)
	if !locked2 {
		t.Fatal("拍2 人工锁应持有")
	}
	ag2, _ := svc.agentRepo.GetByAgentID(ctx, 7201)
	if ag2.ActiveSessions != 1 {
		t.Fatalf("拍2 坐席 ActiveSessions 应 1，实际 %d", ag2.ActiveSessions)
	}
	if err := svc.TakeoverByAgent(ctx, &TakeoverRequest{SessionID: sess.ID, AgentID: 7201, Reason: "cs04 链-重复接管"}); err != nil {
		t.Fatalf("拍2 重复接管应幂等成功，实际报错: %v", err)
	}
	ag2b, _ := svc.agentRepo.GetByAgentID(ctx, 7201)
	if ag2b.ActiveSessions != 1 {
		t.Errorf("拍2 重复接管后 ActiveSessions 应仍 1，实际 %d", ag2b.ActiveSessions)
	}

	ev3 := c01DouyinSampleEvent("cs04-evt-chain-3", conv, sender, c01AccountA1, "转人工了还有人吗")
	res3, err := ingress.HandleIngressMessage(ctx, ev3)
	if err != nil {
		t.Fatalf("拍3 入站失败: %v", err)
	}
	if !res3.Accepted || res3.QueuedForAI || !res3.HumanLocked {
		t.Fatalf("拍3 应 accepted+human_locked+不触发 AI，实际 %+v", res3)
	}
	if inner.called != 1 {
		t.Errorf("拍3 AI 触发应仍 1（锁拦截），实际 %d", inner.called)
	}
	lockedInbound, err := ingress.hubRepo.GetByEventIDInScope(ctx, ev3.Channel, c01AccountA1, conv, ev3.EventID)
	if err != nil || lockedInbound == nil || lockedInbound.Direction != "inbound" || lockedInbound.Status != "received" || lockedInbound.Content != ev3.Content {
		t.Fatalf("人工锁期客户消息必须完整持久化，实际 %+v，错误 %v", lockedInbound, err)
	}
	assertNoLockedReplyReceipt := func() {
		t.Helper()
		var receiptCount int64
		if err := fixture.database.WithContext(ctx).Model(&model.ReplyMessageReceipt{}).Where("tenant_id = ? AND hub_id = ?", lockedInbound.TenantID, lockedInbound.ID).Count(&receiptCount).Error; err != nil || receiptCount != 0 {
			t.Fatalf("人工锁期消息不应进入 AI 回复候选，收据 %d 条，错误 %v", receiptCount, err)
		}
	}
	assertNoLockedReplyReceipt()

	if _, err := svc.SendMessage(ctx, &SendMessageRequest{
		SessionID:  sessionKey,
		Content:    "您好，人工客服已上线，请问有什么可以帮您？",
		SenderType: "agent",
		SenderID:   "7201",
		SenderName: "cs04-链坐席",
	}); err != nil {
		t.Fatalf("拍4 坐席回复失败: %v", err)
	}
	got4, _ := svc.GetSessionByID(ctx, sess.ID)
	if got4.HumanReplyCount != 1 {
		t.Fatalf("拍4 human_reply_count 应 1，实际 %d", got4.HumanReplyCount)
	}
	if got4.FirstHumanReplyAt == nil {
		t.Error("拍4 FirstHumanReplyAt 应首次落值")
	}

	if err := svc.ReleaseToAI(ctx, &ReleaseToAIRequest{SessionID: sess.ID, AgentID: 7201}); err != nil {
		t.Fatalf("拍5 释放失败: %v", err)
	}
	got5, _ := svc.GetSessionByID(ctx, sess.ID)
	if got5.HandlerType != model.HandlerTypeAI || got5.Status != model.SessionStatusWaiting || got5.AgentID != 0 {
		t.Fatalf("拍5 释放态不符: handler=%v status=%v agent=%d", got5.HandlerType, got5.Status, got5.AgentID)
	}
	locked5, _ := ingress.IsSessionHumanLocked(ctx, sessionKey)
	if locked5 {
		t.Fatal("拍5 人工锁应解除")
	}
	ag5, _ := svc.agentRepo.GetByAgentID(ctx, 7201)
	if ag5.ActiveSessions != 0 {
		t.Fatalf("拍5 ActiveSessions 应归还为 0，实际 %d", ag5.ActiveSessions)
	}
	if err := svc.ReleaseToAI(ctx, &ReleaseToAIRequest{SessionID: sess.ID, AgentID: 7201}); err == nil {
		t.Error("拍5 重复释放应报错（会话已切回 AI）")
	}
	ag5b, _ := svc.agentRepo.GetByAgentID(ctx, 7201)
	if ag5b.ActiveSessions != 0 {
		t.Errorf("拍5 重复释放后 ActiveSessions 应仍 0，实际 %d", ag5b.ActiveSessions)
	}

	assertNoLockedReplyReceipt()
	if inner.called != 1 {
		t.Fatalf("人工回复和释放不得补答人工期消息，触发累计 %d 次", inner.called)
	}
	ev6 := c01DouyinSampleEvent("cs04-evt-chain-6", conv, sender, c01AccountA1, "还有问题要咨询")
	res6, err := ingress.HandleIngressMessage(ctx, ev6)
	if err != nil {
		t.Fatalf("拍6 入站失败: %v", err)
	}
	if !res6.Accepted || !res6.QueuedForAI {
		t.Fatalf("拍6 应恢复 queued_for_ai，实际 %+v", res6)
	}
	if inner.called != 2 {
		t.Errorf("拍6 AI 触发应累计 2（1→2 增量），实际 %d", inner.called)
	}
	newClaim := fixture.requireClaim(t, ev6.EventID)
	if inner.lastEventID != ev6.EventID || newClaim.batch.BatchID == firstClaim.batch.BatchID || newClaim.batch.MessageIDs[0] == strconv.FormatUint(uint64(lockedInbound.ID), 10) {
		t.Fatalf("拍6 应由解锁后的新入站触发独立回复批次，实际事件 %q，批次 %+v", inner.lastEventID, fixture.claim)
	}
	if err := fixture.claim.consume(ctx); err != nil {
		t.Fatalf("拍6 消费恢复后的回复批次失败，错误 %v", err)
	}
	assertNoLockedReplyReceipt()
	agEnd, _ := svc.agentRepo.GetByAgentID(ctx, 7201)
	if agEnd.ActiveSessions != 0 {
		t.Errorf("链尾坐席计数应 0（接管+1/释放-1 恰一对），实际 %d", agEnd.ActiveSessions)
	}
	if gotEnd, _ := svc.GetSessionByID(ctx, sess.ID); gotEnd.HumanReplyCount != 1 {
		t.Errorf("链尾 human_reply_count 应仍 1，实际 %d", gotEnd.HumanReplyCount)
	}
}
