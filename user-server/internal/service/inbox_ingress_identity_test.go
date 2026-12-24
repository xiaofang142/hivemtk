package service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"hivemtk-user/internal/cache"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

type ingressIdentityCall struct {
	channel string
	account string
	conv    string
	content string
	ctx     context.Context
}

type ingressIdentityTrigger struct{ calls chan ingressIdentityCall }

func (tr *ingressIdentityTrigger) TriggerInboundAI(ctx context.Context, channel, accountID, conversationID, customerID, content, eventID string, opts ...TriggerInboundOption) {
	tr.calls <- ingressIdentityCall{channel: channel, account: accountID, conv: conversationID, content: content, ctx: ctx}
}

func ingressIdentityEvent(id, channel, account, content string) *model.MessageEvent {
	return &model.MessageEvent{
		EventID: id, GroupCode: channel, ConversationID: "shared-peer", SessionID: "shared-session",
		SenderID: "shared-peer", SenderName: "相同客户", SenderType: "customer", Content: content,
		MsgType: "text", Timestamp: time.Now(), Extra: map[string]any{"account_id": account},
	}
}

func requireIngressIdentityCall(t *testing.T, tr *ingressIdentityTrigger, channel, account string) ingressIdentityCall {
	t.Helper()
	select {
	case call := <-tr.calls:
		if call.channel != channel || call.account != account {
			t.Fatalf("期望渠道/账号 %s/%s，实际 %s/%s", channel, account, call.channel, call.account)
		}
		return call
	case <-time.After(2 * time.Second):
		t.Fatalf("期望渠道/账号 %s/%s 收到 AI 调用，实际未收到", channel, account)
		return ingressIdentityCall{}
	}
}

func TestIngressIdentity_AIProcessingIsolation(t *testing.T) {
	for _, tc := range []struct{ name, channel, account string }{
		{"异账号", model.ChannelPersonalWX, "account-B"},
		{"异分组", "telegram", "account-A"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("AI_DEBOUNCE_SECONDS", "0")
			database := setupInboxTestDB(t)
			memory := cache.NewMemoryCache()
			t.Cleanup(memory.Close)
			tr := &ingressIdentityTrigger{calls: make(chan ingressIdentityCall, 4)}
			svc := &InboxIngressService{hubRepo: repository.NewMessageHubRepositoryWithDB(database), cache: memory, aiTrigger: tr}
			ctx := tenant.WithTenantID(context.Background(), 501)
			for i, event := range []*model.MessageEvent{
				ingressIdentityEvent("lock-A", model.ChannelPersonalWX, "account-A", "第一个独立问题"),
				ingressIdentityEvent("lock-B", tc.channel, tc.account, "第二个独立问题"),
			} {
				if result, err := svc.HandleIngressMessage(ctx, event); err != nil || !result.Accepted {
					t.Fatalf("第 %d 条入站期望接收，实际 %+v err=%v", i, result, err)
				}
				requireIngressIdentityCall(t, tr, event.GroupCode, resolveAccountID(event))
			}
			third := ingressIdentityEvent("lock-C", tc.channel, tc.account, "同会话第三个问题")
			if _, err := svc.HandleIngressMessage(ctx, third); err != nil {
				t.Fatal(err)
			}
			select {
			case call := <-tr.calls:
				t.Fatalf("同一会话处理期间不应再次调用 AI，实际 %+v", call)
			default:
			}
		})
	}
}

func TestIngressIdentity_LastDirectionIsolation(t *testing.T) {
	for _, tc := range []struct{ name, channel, account string }{
		{"异账号", model.ChannelPersonalWX, "account-B"},
		{"异分组", "telegram", "account-A"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("AI_DEBOUNCE_SECONDS", "0")
			database := setupInboxTestDB(t)
			ctx := tenant.WithTenantID(context.Background(), 501)
			if err := database.Create(&model.MessageHub{
				TenantID: 501, GroupCode: tc.channel, AccountID: tc.account, ConversationID: "shared-peer",
				MsgID: "other-scope-outbound", Direction: "outbound", Status: "delivered", MsgType: "text",
				Content: "其他身份的回复", SenderID: "another-agent", SentAt: time.Now(),
			}).Error; err != nil {
				t.Fatal(err)
			}
			tr := &ingressIdentityTrigger{calls: make(chan ingressIdentityCall, 2)}
			svc := &InboxIngressService{hubRepo: repository.NewMessageHubRepositoryWithDB(database), aiTrigger: tr}
			event := ingressIdentityEvent("direction-A", model.ChannelPersonalWX, "account-A", "请问价格是多少")
			event.Timestamp = time.Now().Add(-time.Second)
			if _, err := svc.HandleIngressMessage(ctx, event); err != nil {
				t.Fatal(err)
			}
			requireIngressIdentityCall(t, tr, event.GroupCode, "account-A")
		})
	}
}

func TestIngressIdentity_ContentWindowAccountIsolation(t *testing.T) {
	for _, account := range []string{"account-A", "account-B"} {
		t.Run(account, func(t *testing.T) {
			t.Setenv("AI_DEBOUNCE_SECONDS", "0")
			database := setupInboxTestDB(t)
			memory := cache.NewMemoryCache()
			t.Cleanup(memory.Close)
			tr := &ingressIdentityTrigger{calls: make(chan ingressIdentityCall, 4)}
			svc := &InboxIngressService{hubRepo: repository.NewMessageHubRepositoryWithDB(database), cache: memory, aiTrigger: tr}
			ctx := tenant.WithTenantID(context.Background(), 501)
			first := ingressIdentityEvent("wc-a0000000-0000-4000-8000-000000000001", model.ChannelPersonalWX, "account-A", "请问现在还有库存吗")
			if _, err := svc.HandleIngressMessage(ctx, first); err != nil {
				t.Fatal(err)
			}
			requireIngressIdentityCall(t, tr, first.GroupCode, "account-A")
			svc.ReleaseAIProcessingFlag(ctx, first.ConversationID, inboxScopeForEvent(first))
			second := ingressIdentityEvent("wc-a0000000-0000-4000-8000-000000000002", first.GroupCode, account, first.Content)
			result, err := svc.HandleIngressMessage(ctx, second)
			if err != nil {
				t.Fatal(err)
			}
			if account == "account-B" {
				requireIngressIdentityCall(t, tr, second.GroupCode, account)
			} else if result.QueuedForAI {
				t.Fatalf("同账号 OCR 内容回放应抑制 AI，实际 %+v", result)
			}
			select {
			case call := <-tr.calls:
				t.Fatalf("内容窗口不应产生额外 AI 调用，实际 %+v", call)
			default:
			}
			var count int64
			if err := database.Model(&model.MessageHub{}).Count(&count).Error; err != nil || count != 2 {
				t.Fatalf("两条消息均应留痕，实际 count=%d err=%v", count, err)
			}
		})
	}
}

func TestIngressIdentity_InstallationSequencePersistence(t *testing.T) {
	for _, path := range []string{"direct", "inbox", "history"} {
		t.Run(path, func(t *testing.T) {
			database := setupInboxTestDB(t)
			index := "ingress_identity_install_seq_" + path
			if err := database.Exec(`CREATE UNIQUE INDEX ` + index + ` ON message_hub
				(tenant_id, group_code, account_id, COALESCE(NULLIF(conversation_key, ''), conversation_id),
				COALESCE(NULLIF(installation_id, ''), ''), client_seq)
				WHERE client_seq IS NOT NULL AND deleted_at IS NULL`).Error; err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { database.Exec("DROP INDEX IF EXISTS " + index) })
			svc := &InboxIngressService{hubRepo: repository.NewMessageHubRepositoryWithDB(database)}
			if path == "inbox" {
				svc.inboxSvc = &InboxService{inboxRepo: repository.NewInboxConversationRepositoryWithDB(database)}
			}
			ctx := tenant.WithTenantID(context.Background(), 501)
			persist := func(id, installation string, seq int64) error {
				event := ingressIdentityEvent(id, model.ChannelPersonalWX, "account-A", "安装身份测试 "+id)
				event.InstallationID, event.ClientSeq = installation, seq
				if path == "history" {
					return svc.persistHistoryMessage(ctx, event, "inbound")
				}
				return svc.persistMessage(ctx, event)
			}
			for i, install := range []string{"install-A", "install-B", ""} {
				id := fmt.Sprintf("install-%d", i)
				if err := persist(id, install, 17); err != nil {
					t.Errorf("不同安装复用序号应成功，安装 %q 实际 %v", install, err)
					continue
				}
				var stored model.MessageHub
				if err := database.Where("msg_id = ?", id).First(&stored).Error; err != nil || stored.InstallationID != install || stored.ClientSeq == nil || *stored.ClientSeq != 17 {
					t.Errorf("安装身份应完整落库，期望 %q 实际 %q err=%v", install, stored.InstallationID, err)
				}
				collisionID := id + "-collision"
				if err := persist(collisionID, install, 17); err != nil {
					t.Errorf("同安装 %q 序号重用时必须顺延落库而非报错，实际 %v", install, err)
				}
				var shifted model.MessageHub
				if err := database.Where("msg_id = ?", collisionID).First(&shifted).Error; err != nil {
					t.Errorf("序号重用的消息没有落库，安装 %q", install)
				} else if shifted.ClientSeq == nil || *shifted.ClientSeq == 17 {
					t.Errorf("后到事件应顺延到空位序号，安装 %q 实际 %v", install, shifted.ClientSeq)
				} else if shifted.Content != "安装身份测试 "+collisionID {
					t.Errorf("顺延不得改写消息内容，安装 %q 实际 %q", install, shifted.Content)
				}
				if err := persist(id, install, 17); err != nil {
					t.Errorf("同消息重投应幂等，实际 %v", err)
				}
			}
			for _, id := range []string{"without-seq-1", "without-seq-2"} {
				if err := persist(id, "install-A", 0); err != nil {
					t.Fatal(err)
				}
				var stored model.MessageHub
				if err := database.Where("msg_id = ?", id).First(&stored).Error; err != nil || stored.ClientSeq != nil {
					t.Fatalf("缺失序号应落 NULL，实际 %+v err=%v", stored.ClientSeq, err)
				}
			}
			var count int64
			if err := database.Model(&model.MessageHub{}).Count(&count).Error; err != nil || count != 8 {
				t.Fatalf("三个安装各两条（含顺延）+ 两条无序号消息应落八行，实际 count=%d err=%v", count, err)
			}
		})
	}
}

func TestIngressIdentity_ProcessingReleaseAndIngestLocks(t *testing.T) {
	for _, mode := range []tenant.Mode{tenant.ModeOff, tenant.ModeOn} {
		t.Run(string(mode), func(t *testing.T) {
			previous := tenant.CurrentMode()
			tenant.SetMode(mode)
			t.Cleanup(func() { tenant.SetMode(previous) })
			memory := cache.NewMemoryCache()
			t.Cleanup(memory.Close)
			svc := &InboxIngressService{cache: memory}
			ctx := tenant.WithTenantID(context.Background(), 501)
			scope := repository.MessageHubConversationScope{GroupCode: model.ChannelPersonalWX, AccountID: "account-A"}
			const conv = "shared-peer"
			identities := []struct {
				ctx   context.Context
				scope repository.MessageHubConversationScope
				conv  string
			}{
				{ctx, scope, conv},
				{tenant.WithTenantID(context.Background(), 502), scope, conv},
				{ctx, repository.MessageHubConversationScope{GroupCode: "telegram", AccountID: scope.AccountID}, conv},
				{ctx, repository.MessageHubConversationScope{GroupCode: scope.GroupCode, AccountID: "account-B"}, conv},
				{ctx, scope, "another-peer"},
			}
			for _, id := range identities {
				if !svc.markAIProcessing(id.ctx, id.conv, id.scope) {
					t.Fatalf("不同完整身份应独立加锁，实际 %+v", id)
				}
			}
			if !svc.markAIProcessing(ctx, conv) {
				t.Fatal("旧签名的锁应保持独立兼容")
			}
			svc.ReleaseAIProcessingFlag(ctx, conv)
			if svc.markAIProcessing(ctx, conv, scope) {
				t.Fatal("缺失范围的释放不得删除明确账号的锁")
			}
			svc.ReleaseAIProcessingFlag(ctx, conv, scope)
			if !svc.markAIProcessing(ctx, conv, scope) {
				t.Fatal("完整范围释放后应能重新加锁")
			}
			for _, id := range identities[1:] {
				if svc.markAIProcessing(id.ctx, id.conv, id.scope) {
					t.Fatalf("释放一个身份不得释放另一个身份，实际 %+v", id)
				}
			}
			ok, err := svc.withIngestLock(ctx, conv, func() error {
				for _, id := range identities[1:] {
					executed := false
					acquired, err := svc.withIngestLock(id.ctx, id.conv, func() error { executed = true; return nil }, id.scope)
					if err != nil || !acquired || !executed {
						return fmt.Errorf("不同身份入库不得互相阻塞：acquired=%v executed=%v err=%v", acquired, executed, err)
					}
				}
				executed := false
				acquired, err := svc.withIngestLock(ctx, conv, func() error { executed = true; return nil }, scope)
				if err == nil || acquired || executed {
					return fmt.Errorf("同身份入库应串行：acquired=%v executed=%v err=%v", acquired, executed, err)
				}
				return nil
			}, scope)
			if err != nil || !ok {
				t.Fatalf("入库锁范围错误：acquired=%v err=%v", ok, err)
			}
			if ok, err := svc.withIngestLock(ctx, conv, func() error { return nil }, scope); err != nil || !ok {
				t.Fatalf("入库完成必须释放同一身份的锁：acquired=%v err=%v", ok, err)
			}
		})
	}
}

func TestIngressIdentity_EmptyAccountQueryIsNotWildcard(t *testing.T) {
	database := setupInboxTestDB(t)
	ctx := tenant.WithTenantID(context.Background(), 501)
	rows := []model.MessageHub{
		{TenantID: 501, GroupCode: model.ChannelPersonalWX, ConversationID: "shared-peer", MsgID: "empty-in", Direction: "inbound", MsgType: "text", Content: "旧空账号消息", SentAt: time.Now().Add(-time.Second)},
		{TenantID: 501, GroupCode: model.ChannelPersonalWX, AccountID: "account-A", ConversationID: "shared-peer", MsgID: "named-out", Direction: "outbound", MsgType: "text", Content: "另一账号回复", Status: "delivered", SentAt: time.Now()},
	}
	if err := database.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	repo := repository.NewMessageHubRepositoryWithDB(database)
	scope := repository.MessageHubConversationScope{GroupCode: model.ChannelPersonalWX}
	if unread, within, err := repo.HasUnrepliedCustomerMessage(ctx, "shared-peer", InboxReplyWindow, scope); err != nil || !unread || !within {
		t.Fatalf("显式空账号只能读取空账号消息：unread=%v within=%v err=%v", unread, within, err)
	}
	if last, err := repo.GetLastByConversationInScope(ctx, scope.GroupCode, "", "shared-peer"); err != nil || last == nil || last.MsgID != "empty-in" {
		t.Fatalf("显式空账号最后一行不得读到其他账号：last=%+v err=%v", last, err)
	}
}

func TestIngressIdentity_RecheckScopeIsolation(t *testing.T) {
	for _, tc := range []struct {
		name    string
		tenant  uint
		channel string
		account string
	}{
		{"异账号", 501, model.ChannelPersonalWX, "account-B"},
		{"异分组", 501, "telegram", "account-A"},
		{"异租户", 502, model.ChannelPersonalWX, "account-A"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			database := testutil.NewTestDB(t, &model.MessageHub{}, &model.DelayedOutboundReply{}, &model.TenantConfigParam{})
			ctx := tenant.WithTenantID(context.Background(), 501)
			otherCtx := tenant.WithTenantID(context.Background(), tc.tenant)
			scope := repository.MessageHubConversationScope{GroupCode: model.ChannelPersonalWX, AccountID: "account-A"}
			otherScope := repository.MessageHubConversationScope{GroupCode: tc.channel, AccountID: tc.account}
			const conv = "shared-peer"
			now := time.Now()
			rows := []model.MessageHub{
				{TenantID: 501, GroupCode: scope.GroupCode, AccountID: scope.AccountID, ConversationID: conv, MsgID: "target-in", Direction: "inbound", MsgType: "text", Content: "目标账号未回复问题", SenderID: conv, SentAt: now.Add(-4 * time.Second)},
				{TenantID: tc.tenant, GroupCode: tc.channel, AccountID: tc.account, ConversationID: conv, MsgID: "other-in", Direction: "inbound", MsgType: "text", Content: "其他账号问题", SenderID: conv, SentAt: now.Add(-2 * time.Second)},
				{TenantID: tc.tenant, GroupCode: tc.channel, AccountID: tc.account, ConversationID: conv, MsgID: "other-out", Direction: "outbound", MsgType: "text", Content: "其他账号已回复", Status: "delivered", SentAt: now.Add(-time.Second)},
			}
			if err := database.Create(&rows).Error; err != nil {
				t.Fatal(err)
			}
			if err := database.Create(&model.DelayedOutboundReply{
				TenantID: tc.tenant, GroupCode: tc.channel, AccountID: tc.account, ConversationID: conv,
				SenderID: conv, Content: "其他账号延迟回复", SendAt: now.Add(time.Minute), Status: model.DelayedStatusPending,
			}).Error; err != nil {
				t.Fatal(err)
			}
			memory := cache.NewMemoryCache()
			t.Cleanup(memory.Close)
			tr := &ingressIdentityTrigger{calls: make(chan ingressIdentityCall, 4)}
			svc := &InboxIngressService{
				hubRepo: repository.NewMessageHubRepositoryWithDB(database), cache: memory, aiTrigger: tr,
				pendingOutbound: repository.NewDelayedOutboundRepository(database),
			}
			if !svc.markAIProcessing(otherCtx, conv, otherScope) {
				t.Fatal("设置其他身份处理锁失败")
			}
			svc.RecheckUnrepliedAndTrigger(ctx, conv, "", scope)
			if call := requireIngressIdentityCall(t, tr, normalizeServiceGroupCode(scope.GroupCode), scope.AccountID); call.content != rows[0].Content {
				t.Fatalf("补触发不得混入其他身份内容：%q", call.content)
			}
			svc.ReleaseAIProcessingFlag(ctx, conv, scope)
			svc.RecheckUnrepliedAndTrigger(ctx, conv, "", scope)
			select {
			case call := <-tr.calls:
				t.Fatalf("同一条入站预算应封顶，实际 %+v", call)
			default:
			}
			if svc.markAIProcessing(otherCtx, conv, otherScope) {
				t.Fatal("目标账号补触发不得释放其他身份处理锁")
			}
		})
	}
}

func TestIngressIdentity_RecheckPendingInSameScope(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.DelayedOutboundReply{}, &model.TenantConfigParam{})
	ctx := tenant.WithTenantID(context.Background(), 501)
	scope := repository.MessageHubConversationScope{GroupCode: model.ChannelPersonalWX, AccountID: "account-A"}
	const conv = "shared-peer"
	if err := database.Create(&model.MessageHub{
		TenantID: 501, GroupCode: scope.GroupCode, AccountID: scope.AccountID, ConversationID: conv,
		MsgID: "pending-in", Direction: "inbound", MsgType: "text", Content: "目标账号问题", SenderID: conv, SentAt: time.Now(),
	}).Error; err != nil {
		t.Fatal(err)
	}
	pending := &model.DelayedOutboundReply{
		TenantID: 501, GroupCode: scope.GroupCode, AccountID: scope.AccountID, ConversationID: conv,
		SenderID: conv, Content: "已排队回复", SendAt: time.Now().Add(time.Minute), Status: model.DelayedStatusPending,
	}
	if err := database.Create(pending).Error; err != nil {
		t.Fatal(err)
	}
	memory := cache.NewMemoryCache()
	t.Cleanup(memory.Close)
	tr := &ingressIdentityTrigger{calls: make(chan ingressIdentityCall, 2)}
	svc := &InboxIngressService{
		hubRepo: repository.NewMessageHubRepositoryWithDB(database), cache: memory, aiTrigger: tr,
		pendingOutbound: repository.NewDelayedOutboundRepository(database),
	}
	svc.RecheckUnrepliedAndTrigger(ctx, conv, "", scope)
	select {
	case call := <-tr.calls:
		t.Fatalf("同身份待投回复应抑制重新生成，实际 %+v", call)
	default:
	}
	if err := database.Model(pending).Update("status", model.DelayedStatusSuperseded).Error; err != nil {
		t.Fatal(err)
	}
	svc.RecheckUnrepliedAndTrigger(ctx, conv, "", scope)
	requireIngressIdentityCall(t, tr, normalizeServiceGroupCode(scope.GroupCode), scope.AccountID)
}

func ingressIdentityCallKey(call ingressIdentityCall) string {
	return fmt.Sprintf("%d/%s/%s/%s", tenant.WriteTenantID(call.ctx), call.channel, call.account, call.conv)
}

func requireIngressIdentityContents(t *testing.T, tr *ingressIdentityTrigger, wanted map[string]string) {
	t.Helper()
	deadline := time.NewTimer(4 * time.Second)
	defer deadline.Stop()
	for len(wanted) > 0 {
		select {
		case call := <-tr.calls:
			key := ingressIdentityCallKey(call)
			content, ok := wanted[key]
			if !ok || call.content != content {
				t.Fatalf("身份或合并内容错误：key=%q content=%q want=%q", key, call.content, content)
			}
			delete(wanted, key)
		case <-deadline.C:
			t.Fatalf("缺少完整身份 AI 回调：%v", wanted)
		}
	}
	select {
	case call := <-tr.calls:
		t.Fatalf("不应重复触发 AI：%+v", call)
	default:
	}
}

func TestIngressIdentity_BatchMergesOnlySameIdentity(t *testing.T) {
	memory := cache.NewMemoryCache()
	t.Cleanup(memory.Close)
	tr := &ingressIdentityTrigger{calls: make(chan ingressIdentityCall, 8)}
	svc := &InboxIngressService{cache: memory, aiTrigger: tr}
	ctx := tenant.WithTenantID(context.Background(), 501)
	events := []*model.MessageEvent{
		ingressIdentityEvent("batch-A1", model.ChannelPersonalWX, "account-A", "A第一条"),
		ingressIdentityEvent("batch-B1", model.ChannelPersonalWX, "account-B", "B第一条"),
		ingressIdentityEvent("batch-A2", model.ChannelPersonalWX, "account-A", "A第二条"),
		ingressIdentityEvent("batch-B2", model.ChannelPersonalWX, "account-B", "B第二条"),
		ingressIdentityEvent("batch-channel", "telegram", "account-A", "另一渠道"),
		ingressIdentityEvent("batch-conv", model.ChannelPersonalWX, "account-A", "另一会话"),
	}
	events[5].ConversationID = "another-peer"
	if result, err := svc.HandleIngressBatch(ctx, events); err != nil || !result.TriggeredAI {
		t.Fatalf("批量入站失败：result=%+v err=%v", result, err)
	}
	requireIngressIdentityContents(t, tr, map[string]string{
		"501/personal_wx/account-A/shared-peer":  "A第一条\nA第二条",
		"501/personal_wx/account-B/shared-peer":  "B第一条\nB第二条",
		"501/telegram/account-A/shared-peer":     "另一渠道",
		"501/personal_wx/account-A/another-peer": "另一会话",
	})
}

func TestIngressIdentity_DebounceWindowsDoNotMixIdentity(t *testing.T) {
	memory := cache.NewMemoryCache()
	t.Cleanup(memory.Close)
	tr := &ingressIdentityTrigger{calls: make(chan ingressIdentityCall, 8)}
	svc := &InboxIngressService{cache: memory, aiTrigger: tr}
	ctx, cancel := context.WithCancel(tenant.WithTenantID(context.Background(), 501))
	defer cancel()
	wanted := make(map[string]string)
	for _, id := range []struct {
		ctx     context.Context
		channel string
		account string
	}{
		{ctx, model.ChannelPersonalWX, "account-A"},
		{ctx, model.ChannelPersonalWX, "account-B"},
		{ctx, "telegram", "account-A"},
		{tenant.WithTenantID(context.Background(), 502), model.ChannelPersonalWX, "account-A"},
	} {
		key := fmt.Sprintf("%d/%s/%s/shared-peer", tenant.WriteTenantID(id.ctx), id.channel, id.account)
		for i := 1; i <= 2; i++ {
			event := ingressIdentityEvent(fmt.Sprintf("%s-%d", key, i), id.channel, id.account, fmt.Sprintf("%s第%d条", key, i))
			event.Extra["ai_debounce_seconds"] = 1
			svc.triggerAIWithDebounce(id.ctx, event)
		}
		wanted[key] = key + "第1条\n" + key + "第2条"
	}
	cancel()
	requireIngressIdentityContents(t, tr, wanted)
}
