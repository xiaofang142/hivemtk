package service

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"

	"gorm.io/gorm"
)

func r55SeedGate(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := db.Create(&model.TelegramGroupGate{
		AccountID: 1, ChatID: "-100", ChatTitle: "三人行 — 泛技术交流",
		Mode: TGGateModeMuteUnlock, Enabled: true, VerifyTTLMin: 10,
	}).Error; err != nil {
		t.Fatalf("种门控: %v", err)
	}
}

func r55SeedMember(t *testing.T, db *gorm.DB, userID string, approved bool) {
	t.Helper()
	m := &model.TelegramGroupMember{
		AccountID: 1, ChatID: "-100", UserID: userID, Username: "u" + userID, FullName: "U" + userID,
		JoinMode: TGGateModeMuteUnlock, VerifyToken: "tok-" + userID,
	}
	if approved {
		m.JoinStatus = model.TGMemberApproved
		m.Authorized = true
		m.VerifyToken = ""
	} else {
		m.JoinStatus = model.TGMemberRestricted
	}
	if err := db.Create(m).Error; err != nil {
		t.Fatalf("种台账 %s: %v", userID, err)
	}
}

func r55SeedPrivateShapedGate(t *testing.T, db *gorm.DB, chatID string) {
	t.Helper()
	if err := db.Create(&model.TelegramGroupGate{
		AccountID: 1, ChatID: chatID, ChatTitle: "私聊形状的门控",
		Mode: TGGateModeMuteUnlock, Enabled: true, VerifyTTLMin: 10,
	}).Error; err != nil {
		t.Fatalf("种私聊形状门控: %v", err)
	}
	if err := db.Create(&model.TelegramGroupMember{
		AccountID: 1, ChatID: chatID, UserID: chatID, Username: "p" + chatID, FullName: "P",
		JoinMode: TGGateModeMuteUnlock, JoinStatus: model.TGMemberRestricted, VerifyToken: "tok-" + chatID,
	}).Error; err != nil {
		t.Fatalf("种私聊形状台账: %v", err)
	}
}

func (f *replyIngressFixture) inboundGroup(msgID, groupID, senderID, content string, sentAt time.Time) *model.MessageEvent {
	event := f.inbound(msgID, groupID, content, sentAt)
	event.SenderID = senderID
	event.IsGroup = true
	event.GroupID = groupID
	return event
}

func TestRecheck_SystemEventRowDoesNotTriggerAI(t *testing.T) {
	f := newReplyIngressFixtureWithDB(t, testutil.NewTestDB, "telegram", "9")
	now := time.Now()

	convEventOnly := "r55-conv-event-only"
	convStalePlusEvent := "r55-conv-stale-event"
	convLiveText := "r55-conv-live-text"

	seedJoin := func(msgID, conversationID, senderID, content string) {
		t.Helper()
		hub := &model.MessageHub{
			MsgID: msgID, GroupCode: f.scope.GroupCode, AccountID: f.scope.AccountID, Direction: "inbound",
			MsgType: "event", SenderID: senderID, ConversationID: conversationID, Content: content,
			IsGroup: true, GroupID: conversationID, SentAt: now.Add(-2 * time.Second),
		}
		normalizeHubBeforePersist(hub)
		if err := f.svc.hubRepo.Create(f.ctx, hub); err != nil {
			t.Fatalf("创建入群事件 %s 失败，错误 %v", msgID, err)
		}
	}
	seedJoin("r55-ev1", convEventOnly, "683825379", "[入群事件] 用户 Dark (@) 加入群组 三人行")
	stale := f.inboundGroup("r55-old", convStalePlusEvent, "8948222221", "六分钟前的问话", now.Add(-6*time.Minute))
	f.registerInbound(t, stale)
	seedJoin("r55-ev2", convStalePlusEvent, "7803919906", "[入群事件] 用户 虾 (@) 加入群组 三人行")
	live := f.inboundGroup("r55-txt", convLiveText, "8948222221", "群主在吗 作者在吗", now.Add(-2*time.Second))
	f.registerInbound(t, live)

	tr := f.trigger
	if _, err := f.svc.hubRepo.GetLastInboundByConversation(f.ctx, convEventOnly); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("只有入群事件时不应查到客户消息，实际错误 %v", err)
	}
	f.svc.RecheckUnrepliedAndTrigger(f.ctx, convEventOnly, "")
	if tr.called != 0 {
		t.Errorf("会话里只有系统事件行时不得补触发 AI，实际调用 %d 次（内容=%q）", tr.called, tr.lastContent)
	}

	if last, err := f.svc.hubRepo.GetLastInboundByConversation(f.ctx, convStalePlusEvent); err != nil || last == nil || last.MsgID != stale.EventID {
		t.Fatalf("入群事件后最后一条客户消息应仍是旧问话，实际 %+v，错误 %v", last, err)
	}
	if unreplied, inWindow, err := f.svc.hubRepo.HasUnrepliedCustomerMessage(f.ctx, convStalePlusEvent, InboxReplyWindow); err != nil || !unreplied || inWindow {
		t.Fatalf("入群事件不得刷新旧问话的回复窗口，未回复 %v，窗口内 %v，错误 %v", unreplied, inWindow, err)
	}
	f.svc.RecheckUnrepliedAndTrigger(f.ctx, convStalePlusEvent, "")
	if tr.called != 0 {
		t.Errorf("事件行不得把超窗的旧问话拖回窗口内，实际调用 %d 次（内容=%q）", tr.called, tr.lastContent)
	}

	f.svc.RecheckUnrepliedAndTrigger(f.ctx, convLiveText, "")
	if tr.called != 1 {
		t.Fatalf("正对照失效：窗口内的真实客户问话应补触发 1 次，实际 %d 次 ⇒ 上面两个 0 次没有判据意义", tr.called)
	}
	if tr.lastContent != "群主在吗 作者在吗" {
		t.Errorf("补触发内容应为文本问话，实际 %q", tr.lastContent)
	}
	f.requireClaim(t, live.EventID)
}

func TestTriggerInboundAIGateGuardForTelegramGroups(t *testing.T) {
	const token = "560:AAA-funnel-token"
	ws, db := r49TGSetup(t, token, "gatebot")
	testutil.ResetSchema(t, db, &model.ChannelGroup{}, &model.ChannelAccount{}, &model.PlatformChannelAccount{}, &model.AIAgent{})
	seedPlatformReplyPolicy(t, db, 1, "telegram", "1", true, true)
	ctx := tenant.WithTenantID(context.Background(), 1)
	r49SeverTGAPI(t, ws)
	r55SeedGate(t, db)
	r55SeedMember(t, db, "701", false)
	r55SeedMember(t, db, "702", true)
	ws.SetSalesEngine(context.Background(), &SalesEngine{})
	if err := db.Model(&model.TelegramAccount{}).Where("id = 1").
		Update("ai_agent_enabled", true).Error; err != nil {
		t.Fatalf("开 AI 开关: %v", err)
	}
	if !ws.shouldTriggerAI(ctx, ChannelTelegram, "1") {
		t.Fatal("前置不成立：账号 AI 开关没生效，本用例的 0 次读数分不清被谁挡下")
	}

	oldOut := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("管道创建失败：%v", err)
	}
	os.Stdout = w
	logger.InitLogger(logger.LoggingConfig{Level: "info", Format: "json", Output: "stdout"})
	logger.GetLogger().Info().Msg("r55-funnel-capture-probe")
	var capBuf bytes.Buffer
	drainDone := make(chan struct{})
	utils.SafeGo(ctx, "telegram-gate-log-capture", func(context.Context) {
		defer close(drainDone)
		defer r.Close()
		_, _ = io.Copy(&capBuf, r)
	})
	t.Cleanup(func() {
		_ = w.Close()
		os.Stdout = oldOut
		logger.InitLogger(logger.DefaultConfig())
		<-drainDone
	})

	ws.TriggerInboundAI(ctx, string(ChannelTelegram), "1", "-100", "701", "有人吗", "r55-f-unverified",
		WithAccountNamespace(AccountNamespacePlatform), WithGroup("-100", "三人行 — 泛技术交流"))
	ws.TriggerInboundAI(ctx, string(ChannelTelegram), "1", "-100", "702", "群主在吗", "r55-f-verified",
		WithAccountNamespace(AccountNamespacePlatform), WithGroup("-100", "三人行 — 泛技术交流"))
	ws.TriggerInboundAI(ctx, string(ChannelTelegram), "1", "701", "701", "验证码呢", "r55-f-private", WithAccountNamespace(AccountNamespacePlatform))
	r55SeedPrivateShapedGate(t, db, "7031")
	ws.TriggerInboundAI(ctx, string(ChannelTelegram), "1", "7031", "7031", "在吗", "r55-f-private-gated", WithAccountNamespace(AccountNamespacePlatform))

	if closeErr := w.Close(); closeErr != nil {
		t.Fatalf("关闭写端失败：%v", closeErr)
	}
	os.Stdout = oldOut
	<-drainDone
	logged := capBuf.String()

	blocked := linesWith(logged, "TriggerInboundAI skipped: 门控群未验证成员")
	if len(blocked) != 1 {
		t.Errorf("门控挡下行应恰好 1 条（只有①），实际 %d 条：\n%s", len(blocked), logged)
	}
	reached := linesWith(logged, "smartOrchestrator 未注入")
	if len(reached) != 3 {
		t.Errorf("走到漏斗末端的应有 3 条（②已放行+③④私聊），实际 %d 条：\n%s", len(reached), logged)
	}
}

func TestRecheck_TGGroupChitchatDoesNotLeakThroughFunnel(t *testing.T) {
	f := newReplyIngressFixtureWithDB(t, testutil.NewTestDB, "telegram", "9", &model.ChannelRouteRule{})
	f.addReplyAccount(t, "douyin", "9")
	now := time.Now()
	conv := func(name string) string { return "r60-conv-" + name }

	sentAt := now.Add(-2 * time.Second)
	chitchat := f.inboundGroup("r60-chitchat", conv("chitchat"), "88001", "Quinn", sentAt)
	f.registerInbound(t, chitchat)
	imageQuestion := f.inboundGroup("r60-image-question", conv("image"), "88001", "能帮忙看下吗？", now.Add(-3*time.Second))
	f.registerInbound(t, imageQuestion)
	image := f.inboundGroup("r60-image", conv("image"), "88001", "[图片]", sentAt)
	f.persistImageWithoutReply(t, image)
	private := f.inbound("r60-private", conv("private"), "Quinn", sentAt)
	private.SenderID = "88001"
	f.registerInbound(t, private)
	question := f.inboundGroup("r60-question", conv("question"), "88001", "群主在吗 作者在吗", sentAt)
	f.registerInbound(t, question)
	douyin := f.inboundGroup("r60-dy", conv("dy-group"), "88002", "Quinn", sentAt)
	douyin.GroupCode = "douyin"
	f.registerInbound(t, douyin)

	svc, ctx, tr := f.svc, f.ctx, f.trigger
	svc.RecheckUnrepliedAndTrigger(ctx, conv("chitchat"), "")
	if tr.called != 0 {
		t.Errorf("群里被判为闲聊的正文不得从补触发漏斗回锅，实际调用 %d 次（内容=%q）", tr.called, tr.lastContent)
	}
	f.requirePendingReceipt(t, chitchat)
	svc.RecheckUnrepliedAndTrigger(ctx, conv("image"), "")
	if tr.called != 0 {
		t.Errorf("群里的图片行不得补触发 AI，实际调用 %d 次（内容=%q）", tr.called, tr.lastContent)
	}
	f.requirePendingReceipt(t, imageQuestion)
	svc.RecheckUnrepliedAndTrigger(ctx, conv("private"), "")
	if tr.called != 1 {
		t.Fatalf("私聊客户的未回复补触发不该被群闸挡掉：期望 1 次，实际 %d 次 ⇒ ①② 的 0 次分不清被谁挡下", tr.called)
	}
	if tr.lastConv != conv("private") {
		t.Errorf("第 ③ 条腿应补触发私聊会话，实际 conv=%q", tr.lastConv)
	}
	telegramClaim := f.requireClaim(t, private.EventID)
	svc.RecheckUnrepliedAndTrigger(ctx, conv("dy-group"), "")
	if tr.called != 2 {
		t.Fatalf("非 TG 的群消息不该被这道只切 telegram 的闸挡掉：期望累计 2 次，实际 %d 次（conv=%q）", tr.called, tr.lastConv)
	}
	if tr.lastConv != conv("dy-group") {
		t.Errorf("第 ⑤ 条腿应补触发抖音群会话，实际 conv=%q", tr.lastConv)
	}
	douyinClaim := f.requireClaim(t, douyin.EventID)
	if telegramClaim.identity.Namespace != AccountNamespacePlatform || douyinClaim.identity.Namespace != AccountNamespaceChannel ||
		telegramClaim.identity.CanonicalAccountID == douyinClaim.identity.CanonicalAccountID {
		t.Fatalf("同号的 Telegram 和抖音应映射到不同渠道账号，实际 %+v 和 %+v", telegramClaim.identity, douyinClaim.identity)
	}
	svc.RecheckUnrepliedAndTrigger(ctx, conv("question"), "")
	if tr.called != 3 {
		t.Fatalf("正对照失效：窗口内的真实群问话应补触发，累计期望 3 次，实际 %d 次", tr.called)
	}
	if tr.lastContent != "群主在吗 作者在吗" {
		t.Errorf("第 ④ 条腿补触发内容应为群问话，实际 %q", tr.lastContent)
	}
	groupClaim := f.requireClaim(t, question.EventID)
	if groupClaim.identity.CanonicalAccountID != telegramClaim.identity.CanonicalAccountID || groupClaim.identity.ConversationID != question.GroupID {
		t.Fatalf("群问话应按原 Telegram 账号和群 ID 认领，实际 %+v", groupClaim.identity)
	}
}
