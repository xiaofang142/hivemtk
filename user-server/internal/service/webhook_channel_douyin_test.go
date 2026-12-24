package service

import (
	"context"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"hivemtk-user/internal/event"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil/inboundfixture"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

func newDouyinGenericTestService(t *testing.T, models ...any) (*WebhookService, context.Context) {
	t.Helper()
	t.Setenv("AI_DEBOUNCE_SECONDS", "0")
	models = append(models, &model.InboxConversation{}, &model.WebhookEvent{}, &model.IntegrationAccount{},
		&model.ChannelRouteRule{}, &model.ReplyMessageScope{}, &model.ReplyMessageReceipt{}, &model.ReplyMessageBatch{},
		&model.DelayedOutboundReply{})
	inboundfixture.NewTestDB(t, models...)
	ctx := customEditionContext(tenant.WithTenantID(context.Background(), uint(501)))
	ingress := NewInboxIngressService()
	ingress.cache = newIsolatedCacheForTest(t)
	ingress.SetInboxService(&InboxService{inboxRepo: repository.NewInboxConversationRepository(), hubRepo: ingress.hubRepo})
	webhook := &WebhookService{
		eventRepo: repository.NewWebhookEventRepository(), messageHubRepo: ingress.hubRepo,
		inboxConvRepo: repository.NewInboxConversationRepository(), replyAuthorization: NewReplyAuthorizationServiceDefault(),
		stopCh: make(chan struct{}),
	}
	webhook.SetIngressSvc(ingress)
	return webhook, ctx
}

type douyinReplayFixture struct {
	ctx           context.Context
	database      *gorm.DB
	webhook       *WebhookService
	trigger       *stubAITrigger
	channel       WebhookChannel
	accountID     string
	canonicalID   uint
	callbackCalls atomic.Int64
}

type douyinReplayState struct {
	Sources         []model.MessageHub
	QualityReceipts []model.AgentQualityReceipt
	Conversations   []model.InboxConversation
	Scopes          []model.ReplyMessageScope
	Receipts        []model.ReplyMessageReceipt
	Batches         []model.ReplyMessageBatch
	IngressCalls    int
	CallbackCalls   int64
}

func newDouyinReplayFixture(t *testing.T, accountID string) *douyinReplayFixture {
	t.Helper()
	return newDouyinFamilyReplayFixture(t, ChannelDouyin, accountID)
}

func newDouyinFamilyReplayFixture(t *testing.T, channel WebhookChannel, accountID string) *douyinReplayFixture {
	t.Helper()
	t.Setenv("AI_DEBOUNCE_SECONDS", "0")
	inbound := newAuthorizedReplyIngressFixture(t, string(channel), accountID, &model.InboxConversation{}, &model.WebhookEvent{})
	decision, err := NewAccountMessageGate().Decide(inbound.ctx, AccountMessageScope{
		Namespace: AccountNamespaceChannel, GroupCode: string(channel), AccountID: accountID,
	}, AccountMessageReply)
	if err != nil || !decision.Enabled || decision.Account == nil || decision.AgentID == 0 || decision.Threshold != 1 {
		t.Fatalf("重放夹具必须绑定真实启用账号、agent 和单条阈值，实际 %+v，错误 %v", decision, err)
	}
	inbound.svc.SetInboxService(&InboxService{inboxRepo: repository.NewInboxConversationRepository(), hubRepo: inbound.svc.hubRepo})
	fixture := &douyinReplayFixture{ctx: inbound.ctx, database: inbound.database.WithContext(inbound.ctx),
		trigger: &stubAITrigger{}, channel: channel, accountID: accountID, canonicalID: decision.Account.ID}
	inbound.svc.SetAITrigger(fixture.trigger)
	fixture.webhook = &WebhookService{
		eventRepo: repository.NewWebhookEventRepository(), messageHubRepo: inbound.svc.hubRepo,
		inboxConvRepo: repository.NewInboxConversationRepository(), replyAuthorization: NewReplyAuthorizationServiceDefault(),
		agentBindingSvc: NewChannelAgentBindingService(), salesEngine: &SalesEngine{},
	}
	fixture.webhook.SetIngressSvc(inbound.svc)
	SetSalesEngineHandleFault(func(*SalesRequest) error {
		fixture.callbackCalls.Add(1)
		return errors.New("抖音重放测试禁止回调生成")
	})
	t.Cleanup(func() { SetSalesEngineHandleFault(nil) })
	return fixture
}

func (fixture *douyinReplayFixture) dispatch(t *testing.T, payload *ParsedPayload, raw []byte) (*model.MessageHub, *tgDispatchExtra, []event.CustomerMessagePayload) {
	t.Helper()
	storedEvent := &model.WebhookEvent{TenantID: tenant.WriteTenantID(fixture.ctx), GroupCode: string(fixture.channel), AccountID: fixture.accountID,
		EventID: payload.EventID, EventType: "message", RawData: string(raw)}
	if err := fixture.webhook.eventRepo.Create(fixture.ctx, storedEvent); err != nil {
		t.Fatalf("持久化重放投递失败，错误 %v", err)
	}
	var hub *model.MessageHub
	var extra *tgDispatchExtra
	var dispatchErr error
	dispatches := 0
	fixture.webhook.dispatchChannelFn = func(ctx context.Context, channel WebhookChannel, accountID string, parsed *ParsedPayload, body []byte, _ map[string]string) (*model.MessageHub, *tgDispatchExtra, error) {
		dispatches++
		hub, extra, dispatchErr = fixture.webhook.dispatchDouyin(ctx, channel, accountID, parsed, body)
		return hub, extra, dispatchErr
	}
	drain := batchKCaptureCustomerMessages(t)
	fixture.webhook.handleJob(fixture.ctx, &webhookJob{event: storedEvent, raw: raw, channel: fixture.channel, account: fixture.accountID, payload: payload})
	notices := drain()
	if dispatchErr != nil || dispatches != 1 || !storedEvent.Processed {
		t.Fatalf("真实分发必须无错完成一次，实际分发 %d、处理状态 %t、错误 %v", dispatches, storedEvent.Processed, dispatchErr)
	}
	return hub, extra, notices
}

func (fixture *douyinReplayFixture) snapshot(t *testing.T) douyinReplayState {
	t.Helper()
	state := douyinReplayState{IngressCalls: fixture.trigger.count(), CallbackCalls: fixture.callbackCalls.Load()}
	for _, table := range []struct {
		rows  any
		order string
	}{
		{rows: &state.Sources, order: "id"}, {rows: &state.QualityReceipts, order: "id"},
		{rows: &state.Conversations, order: "id"}, {rows: &state.Scopes, order: "scope_id"},
		{rows: &state.Receipts, order: "hub_id"}, {rows: &state.Batches, order: "batch_id"},
	} {
		if err := fixture.database.Where("tenant_id = ?", tenant.WriteTenantID(fixture.ctx)).Order(table.order).Find(table.rows).Error; err != nil {
			t.Fatalf("读取重放前后持久状态失败，错误 %v", err)
		}
	}
	return state
}

func (fixture *douyinReplayFixture) requireState(t *testing.T, messages, receipts, batches, triggers int) douyinReplayState {
	t.Helper()
	state := fixture.snapshot(t)
	scopes := 0
	if receipts > 0 {
		scopes = 1
	}
	if len(state.Sources) != messages || len(state.QualityReceipts) != messages*3 || len(state.Conversations) != 1 ||
		len(state.Scopes) != scopes || len(state.Receipts) != receipts || len(state.Batches) != batches || state.IngressCalls != triggers || state.CallbackCalls != 0 {
		t.Fatalf("应有消息 %d、资格快照 %d、会话 1、回复收据 %d、批次 %d、入箱触发 %d、回调生成 0，实际 %+v",
			messages, messages*3, receipts, batches, triggers, state)
	}
	conversation := state.Conversations[0]
	if conversation.TotalCount != messages || conversation.UnreadCount != messages || conversation.AccountID != fixture.accountID {
		t.Fatalf("会话只应累计真实新消息，实际 %+v", conversation)
	}
	for _, source := range state.Sources {
		if source.ID == 0 || source.TenantID != tenant.WriteTenantID(fixture.ctx) || source.GroupCode != normalizeServiceGroupCode(string(fixture.channel)) || source.AccountID != fixture.accountID ||
			source.MsgID == "" || len(source.MsgID) > 100 || source.Direction != "inbound" || source.ConversationID == "" || source.CreatedAt.IsZero() || source.SentAt.IsZero() ||
			source.OccurredAt == nil || !source.OccurredAt.Equal(source.SentAt) || source.Extra["account_namespace"] != AccountNamespaceChannel {
			t.Fatalf("每条来源必须有真实租户、账号、限长消息键、会话及可信时间，实际 %+v", source)
		}
	}
	for _, quality := range state.QualityReceipts {
		if quality.Module == "reply" && (quality.AccountID != fixture.canonicalID || quality.PolicyVersion != 1 || quality.Mode != "enforce" ||
			quality.AgentID == 0) {
			t.Fatalf("回复资格必须绑定同一真实账号的当前强制策略，实际 %+v", quality)
		}
	}
	for _, batch := range state.Batches {
		if batch.Status != "running" || batch.LeaseToken == "" || !batch.LeaseUntil.After(batch.CreatedAt) {
			t.Fatalf("认领批次必须有真实活动租约，实际 %+v", batch)
		}
	}
	return state
}

func (fixture *douyinReplayFixture) requireUnchanged(t *testing.T, before douyinReplayState) {
	t.Helper()
	if after := fixture.snapshot(t); !reflect.DeepEqual(before, after) {
		t.Fatalf("重复分发不得改写来源、时间、extra、收据、会话未读、批次、lease 或触发次数，之前 %+v，之后 %+v", before, after)
	}
}

func (fixture *douyinReplayFixture) requireClaim(t *testing.T, source model.MessageHub) {
	t.Helper()
	claim := requireDebounceClaim(t, fixture.trigger.last(), 1)
	if claim.identity.CanonicalAccountID != fixture.canonicalID || claim.identity.GroupCode != normalizeServiceGroupCode(string(fixture.channel)) || claim.identity.Namespace != AccountNamespaceChannel ||
		claim.identity.AccountID != fixture.accountID || claim.identity.ConversationID != source.ConversationID ||
		claim.batch.MessageIDs[0] != strconv.FormatUint(uint64(source.ID), 10) {
		t.Fatalf("认领必须绑定同一 canonical 账号且恰含该持久来源，实际 %+v", claim)
	}
	batchKRequireReplyBatch(t, fixture.ctx, fixture.database, string(fixture.channel), fixture.accountID, source.MsgID)
}

func (fixture *douyinReplayFixture) requireReplyQuality(t *testing.T, source model.MessageHub, eligibility string) {
	t.Helper()
	var receipt model.AgentQualityReceipt
	if err := fixture.database.Where("tenant_id = ? AND hub_id = ? AND module = ?", source.TenantID, source.ID, "reply").Take(&receipt).Error; err != nil ||
		receipt.AccountID != fixture.canonicalID || receipt.Eligibility != eligibility || receipt.AgentID == 0 || receipt.Mode != "enforce" || receipt.PolicyVersion != 1 {
		t.Fatalf("来源必须保留真实账号的 %s 回复资格，实际 %+v，错误 %v", eligibility, receipt, err)
	}
}

func TestDispatchDouyinGeneric_MsgIDStable(t *testing.T) {
	fixture := newDouyinReplayFixture(t, "7")
	p1 := &ParsedPayload{EventID: "evt-dy-g1", Sender: "user_001", ChatID: "generic-stable", Content: "你们产品多少钱"}
	hub1, _, notices := fixture.dispatch(t, p1, []byte("{not-json"))
	if hub1 == nil || len(notices) != 1 {
		t.Fatalf("首条通用消息必须入箱并通知一次，实际 hub=%+v，通知 %+v", hub1, notices)
	}
	if !strings.HasPrefix(hub1.MsgID, "dy_7_generic_") || !strings.Contains(hub1.MsgID, "mh:") {
		t.Errorf("MsgID 应为「平台_账号_generic_内容哈希」形态 dy_7_generic_mh:*，实际 %q", hub1.MsgID)
	}

	wantSuffix := ContentHashMsgID("douyin", "user_001", "你们产品多少钱")
	if hub1.MsgID != "dy_7_generic_"+wantSuffix {
		t.Errorf("MsgID expected dy_7_generic_%s, got %s", wantSuffix, hub1.MsgID)
	}
	before := fixture.requireState(t, 1, 1, 1, 1)
	if before.Sources[0].MsgID != hub1.MsgID || before.Sources[0].Content != p1.Content {
		t.Fatalf("首条分发必须对应原始正文的持久来源，实际 %+v", before.Sources)
	}
	fixture.requireClaim(t, before.Sources[0])
	p2 := &ParsedPayload{EventID: "evt-dy-g2", Sender: p1.Sender, ChatID: p1.ChatID, Content: p1.Content}
	hub2, extra2, notices := fixture.dispatch(t, p2, []byte("{not-json"))
	if hub2 != nil || extra2 != nil || len(notices) != 0 {
		t.Fatalf("相同内容重推应返回 nil 并保持零通知增量，实际 hub=%+v extra=%+v 通知 %+v", hub2, extra2, notices)
	}
	fixture.requireUnchanged(t, before)
	third, _, notices := fixture.dispatch(t, &ParsedPayload{EventID: "evt-dy-g3", Sender: p1.Sender, ChatID: p1.ChatID, Content: "请说明产品交付方式"}, []byte("{not-json"))
	if third == nil || third.MsgID == hub1.MsgID || len(notices) != 1 {
		t.Fatalf("不同内容必须有独立新键并恢复通知，实际 hub=%+v，通知 %+v", third, notices)
	}
	after := fixture.requireState(t, 2, 2, 1, 1)
	if !reflect.DeepEqual(before.Sources[0], after.Sources[0]) || after.Sources[1].MsgID != third.MsgID || after.Sources[1].ID == before.Sources[0].ID {
		t.Fatalf("不同事件必须新增独立来源且保留首条，实际 %+v", after.Sources)
	}
}

// TestDispatchDouyinGeneric_DifferentContentDifferentID 不同内容 → 不同 ID
func TestDispatchDouyinGeneric_DifferentContentDifferentID(t *testing.T) {
	svc, ctx := newDouyinGenericTestService(t)
	defer svc.Stop(ctx)

	p1 := &ParsedPayload{EventID: "evt-dy-c1", Sender: "user_002", Content: "内容甲"}
	h1, _, _ := svc.dispatchDouyin(ctx, ChannelDouyin, "7", p1, []byte("{not-json"))
	p2 := &ParsedPayload{EventID: "evt-dy-c2", Sender: "user_002", Content: "内容乙"}
	h2, _, _ := svc.dispatchDouyin(ctx, ChannelDouyin, "7", p2, []byte("{not-json"))

	if h1 == nil || h2 == nil {
		t.Fatal("expected both hubs")
	}
	if h1.MsgID == h2.MsgID {
		t.Errorf("不同内容不应共享 MsgID: %s", h1.MsgID)
	}
}

func TestDispatchDouyinGeneric_EmptyContentStable(t *testing.T) {
	fixture := newDouyinReplayFixture(t, "7")
	p1 := &ParsedPayload{EventID: "evt-dy-e1", Sender: "user_003", ChatID: "generic-empty"}
	h1, _, notices := fixture.dispatch(t, p1, []byte("{not-json"))
	if h1 == nil || len(notices) != 1 {
		t.Fatalf("空内容首次投递仍应留存并保留一次授权通知，实际 hub=%+v，通知 %+v", h1, notices)
	}
	if h1.Content != "[douyin generic event]" {
		t.Errorf("expected fallback content, got %q", h1.Content)
	}
	if expected := "dy_7_generic_" + ContentHashMsgID("douyin", p1.Sender, "[douyin generic event]"); h1.MsgID != expected {
		t.Fatalf("空内容应按固定占位文案生成稳定键，应为 %q，实际 %q", expected, h1.MsgID)
	}
	before := fixture.snapshot(t)
	if len(before.Sources) != 1 || before.Sources[0].MsgID != h1.MsgID || before.Sources[0].Content != h1.Content {
		t.Fatalf("空内容必须保留原始占位来源，实际 %+v", before.Sources)
	}
	h2, extra2, notices := fixture.dispatch(t, &ParsedPayload{EventID: "evt-dy-e2", Sender: p1.Sender, ChatID: p1.ChatID}, []byte("{not-json"))
	if h2 != nil || extra2 != nil || len(notices) != 0 {
		t.Fatalf("空内容重复投递必须返回 nil 且不重复通知，实际 hub=%+v extra=%+v 通知 %+v", h2, extra2, notices)
	}
	fixture.requireUnchanged(t, before)
	fixture.requireState(t, 1, 0, 0, 0)
	fixture.requireReplyQuality(t, before.Sources[0], "excluded")
	third, _, notices := fixture.dispatch(t, &ParsedPayload{EventID: "evt-dy-e3", Sender: p1.Sender, ChatID: p1.ChatID, Content: "现在请介绍产品价格"}, []byte("{not-json"))
	if third == nil || third.MsgID == h1.MsgID || len(notices) != 1 {
		t.Fatalf("空内容之后的有效新文本必须独立入箱并通知，实际 hub=%+v，通知 %+v", third, notices)
	}
	after := fixture.requireState(t, 2, 1, 1, 1)
	if !reflect.DeepEqual(before.Sources[0], after.Sources[0]) || after.Sources[1].MsgID != third.MsgID {
		t.Fatalf("有效新文本不得改写空内容来源，实际 %+v", after.Sources)
	}
	fixture.requireClaim(t, after.Sources[1])
}

func TestDispatchDouyinGeneric_SyntheticContentDoesNotQualifyForReply(t *testing.T) {
	for _, channel := range []WebhookChannel{ChannelDouyin, ChannelTiktok} {
		for _, content := range []struct {
			name string
			text string
		}{
			{name: "empty"}, {name: "whitespace", text: " \t\n　"},
		} {
			t.Run(string(channel)+"/"+content.name, func(t *testing.T) {
				fixture := newDouyinFamilyReplayFixture(t, channel, "7")
				payload := &ParsedPayload{EventID: "synthetic-first", Sender: "synthetic-customer", ChatID: "synthetic-conversation", Content: content.text}
				first, _, notices := fixture.dispatch(t, payload, []byte("{not-json"))
				placeholder := "[" + string(channel) + " generic event]"
				prefix := "dy"
				if channel == ChannelTiktok {
					prefix = "tt"
				}
				wantID := prefix + "_7_generic_" + ContentHashMsgID(string(channel), payload.Sender, placeholder)
				if first == nil || first.Content != placeholder || first.MsgID != wantID || len(notices) != 1 {
					t.Fatalf("合成占位必须按原平台稳定键留存并通知一次，实际 hub=%+v，通知 %+v", first, notices)
				}
				before := fixture.requireState(t, 1, 0, 0, 0)
				fixture.requireReplyQuality(t, before.Sources[0], "excluded")
				if before.Sources[0].Content != placeholder || before.Sources[0].MsgType != model.MsgTypeText || before.Sources[0].Extra["synthetic_content"] != true {
					t.Fatalf("持久来源必须区分适配器合成正文，实际 %+v", before.Sources[0])
				}
				replay, extra, notices := fixture.dispatch(t, &ParsedPayload{EventID: "synthetic-replay", Sender: payload.Sender, ChatID: payload.ChatID, Content: content.text}, []byte("{not-json"))
				if replay != nil || extra != nil || len(notices) != 0 {
					t.Fatalf("合成占位重投必须返回 nil 且不重复通知，实际 hub=%+v extra=%+v 通知 %+v", replay, extra, notices)
				}
				fixture.requireUnchanged(t, before)
				valid, _, notices := fixture.dispatch(t, &ParsedPayload{EventID: "synthetic-followup", Sender: payload.Sender, ChatID: payload.ChatID, Content: "请介绍产品价格"}, []byte("{not-json"))
				if valid == nil || valid.MsgID == first.MsgID || len(notices) != 1 {
					t.Fatalf("占位后的真实文本必须独立入箱并通知一次，实际 hub=%+v，通知 %+v", valid, notices)
				}
				after := fixture.requireState(t, 2, 1, 1, 1)
				if !reflect.DeepEqual(before.Sources[0], after.Sources[0]) || after.Sources[1].MsgID != valid.MsgID {
					t.Fatalf("真实文本不得改写合成来源，实际 %+v", after.Sources)
				}
				fixture.requireReplyQuality(t, after.Sources[1], "eligible")
				fixture.requireClaim(t, after.Sources[1])
			})
		}
	}
}

func TestDispatchDouyinGeneric_LiteralPlaceholderTextRemainsEligible(t *testing.T) {
	for _, channel := range []WebhookChannel{ChannelDouyin, ChannelTiktok} {
		t.Run(string(channel), func(t *testing.T) {
			fixture := newDouyinFamilyReplayFixture(t, channel, "7")
			content := "[" + string(channel) + " generic event]"
			hub, _, notices := fixture.dispatch(t, &ParsedPayload{EventID: "literal-placeholder", Sender: "literal-customer", ChatID: "literal-conversation", Content: content}, []byte("{not-json"))
			if hub == nil || hub.Content != content || len(notices) != 1 {
				t.Fatalf("用户输入的同字面文本必须入箱并通知一次，实际 hub=%+v，通知 %+v", hub, notices)
			}
			state := fixture.requireState(t, 1, 1, 1, 1)
			if state.Sources[0].Content != content || state.Sources[0].Extra["synthetic_content"] == true {
				t.Fatalf("不得把用户原文标记为合成内容，实际 %+v", state.Sources[0])
			}
			fixture.requireReplyQuality(t, state.Sources[0], "eligible")
			fixture.requireClaim(t, state.Sources[0])
		})
	}
}

// TestDispatchDouyinStructured_MissingMessageIDStable /
// TestDispatchDouyinStructured_ExplicitMessageIDUnchanged 已随批G 删除：两条的夹具是
// 飞书式外壳 {"event_type":"im.message.receive_v1","data":{...}} —— 抖音官方报文里
// 根本没有这些键（审计 §16.1），它们 certifies 的是「解不出的结构化分支退化成内容哈希」
// 与「平台 message_id 原样进 MsgID」两条旧契约。后者已被批G 有意替换：官方
// server_message_id 是 88 字符 base64，原样拼会顶破 msg_id varchar(100)（插入失败还会被吞掉），
// 现在键取 sha1 前缀、原文进 Extra.server_message_id。两条新契约的正向断言在
// webhook_batchg_douyin_test.go 的 _MsgIDDeterministicAndWithinColumnLimit 与
// _MissingServerMessageIDFallsBackToContentKey。
