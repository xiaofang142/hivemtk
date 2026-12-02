package service

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

type leadScopeJudge struct{ histories [][]llm.ChatMessage }

func (j *leadScopeJudge) Judge(_ context.Context, _ *model.LeadMiningConfig, history []llm.ChatMessage) (*LeadJudgement, error) {
	j.histories = append(j.histories, history)
	return &LeadJudgement{IsLead: false, IntentScore: 10, Confidence: 0.9, Reason: "会话没有明确采购需求"}, nil
}

func disableLeadScopeCloud(t *testing.T) {
	t.Helper()
	d := llm.GetGlobalDispatcher()
	for _, name := range d.GetEnabledProviderNames() {
		original := *d.GetProvider(name)
		disabled := original
		disabled.Enabled = false
		d.AddProvider(disabled)
		t.Cleanup(func() { d.AddProvider(original) })
	}
	if enabled := d.GetEnabledProviderNames(); len(enabled) != 0 {
		t.Fatalf("隔离测试不得保留启用中的云端厂商：%v", enabled)
	}
}

func setupLeadHistoryTest(t *testing.T) {
	t.Helper()
	disableLeadScopeCloud(t)
	leadMiningMu.Lock()
	previous := leadMiningCapableChannels
	leadMiningCapableChannels = map[string]struct{}{"telegram": {}, "douyin": {}, "qq": {}, "personal_wx": {}}
	leadMiningMu.Unlock()
	t.Cleanup(func() {
		leadMiningMu.Lock()
		leadMiningCapableChannels = previous
		leadMiningMu.Unlock()
	})
}

func TestLeadHistory_CanonicalAccountAliases(t *testing.T) {
	setupLeadHistoryTest(t)
	database := testutil.NewTestDB(t, &model.Channel{}, &model.ChannelAccount{},
		&model.MessageHub{}, &model.ConversationContext{}, &model.LeadMiningRule{}, &model.LeadMiningHit{}, &model.LeadMiningJudgement{})
	if err := database.Exec("CREATE UNIQUE INDEX IF NOT EXISTS uq_conv_ctx_tenant_account_conv ON conversation_contexts (tenant_id, channel_account_id, external_conversation_id)").Error; err != nil {
		t.Fatal(err)
	}
	ctx := tenant.OnlyTenant(context.Background(), 51)
	channel := model.Channel{TenantID: 51, Code: "telegram", Name: "TG", Type: "telegram"}
	if err := database.WithContext(ctx).Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	a := model.ChannelAccount{TenantID: 51, ChannelID: channel.ID, Name: "account-a", IdentifyCode: "cid_history_a"}
	b := model.ChannelAccount{TenantID: 51, ChannelID: channel.ID, Name: "account-b", IdentifyCode: "cid_history_b"}
	foreign := model.ChannelAccount{TenantID: 52, ChannelID: channel.ID, Name: "foreign", IdentifyCode: "cid_history_foreign"}
	for _, acc := range []*model.ChannelAccount{&a, &b, &foreign} {
		acc.DataScope = "{}"
		if err := database.WithContext(tenant.OnlyTenant(context.Background(), acc.TenantID)).Create(acc).Error; err != nil {
			t.Fatal(err)
		}
	}
	refs := []string{strconv.FormatUint(uint64(a.ID), 10), a.Name, a.IdentifyCode, b.Name}
	for i, ref := range refs {
		row := model.MessageHub{TenantID: 51, AccountID: ref, Platform: "telegram", MsgID: fmt.Sprintf("alias-%d", i),
			ConversationID: "same", SenderID: "peer", Direction: "inbound", Content: fmt.Sprintf("消息%d", i), SentAt: time.Now().Add(time.Duration(i) * time.Second)}
		if err := database.WithContext(ctx).Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	resolver := NewChannelResolverWithRepos(repository.NewChannelAccountRepositoryWithDB(database), repository.NewChannelRepositoryWithDB(database))
	s := &Service{
		hubRepo:         repository.NewMessageHubRepositoryWithDB(database),
		channelResolver: resolver,
		ruleService: NewLeadRuleServiceWithRepo(&lmRuleRepoStub{rows: map[string]*model.LeadMiningRule{
			"account": {Scope: "account", Enabled: true},
			"channel": {Scope: "channel", Enabled: true},
		}}),
	}
	hub := &model.MessageHub{TenantID: 51, Platform: "telegram", AccountID: a.Name, ConversationID: "same",
		SenderID: "peer", Direction: "inbound", Content: "A本轮消息", MsgID: "current-a"}
	history := s.fetchHistoryDB(ctx, hub)
	if len(history) != 3 {
		t.Fatalf("A的三种合法引用应合并，实际 %+v", history)
	}
	for i, message := range history {
		if message.Content != fmt.Sprintf("消息%d", i) {
			t.Fatalf("历史应按时间升序，实际 %+v", history)
		}
	}
	scope, err := s.historyScope(ctx, hub)
	if err != nil || scope.accountID != a.ID {
		t.Fatalf("真实账号解析失败：%+v err=%v", scope, err)
	}
	for _, ref := range refs[:3] {
		copy := *hub
		copy.AccountID = ref
		aliasScope, err := s.historyScope(ctx, &copy)
		if err != nil || aliasScope.accountID != scope.accountID || aliasScope.accountKey != scope.accountKey {
			t.Fatalf("同一账号别名应解析为相同规范作用域：%q %+v err=%v", ref, aliasScope, err)
		}
	}
	ctxRepo := repository.NewConversationContextRepositoryWithDB(database)
	for _, acc := range []model.ChannelAccount{a, b} {
		h := *hub
		h.AccountID = acc.Name
		saveCompactSummary(ctx, &h, acc.ID, &LeadJudgement{Summary: acc.Name})
	}
	for _, ref := range refs[:3] {
		h := *hub
		h.AccountID = ref
		scope, err := s.historyScope(ctx, &h)
		if err != nil {
			t.Fatal(err)
		}
		conv, err := leadScopedConversation(ctx, ctxRepo, scope.accountID, leadHistoryConversationID(&h))
		if err != nil || conv.Summary != "诉求:"+a.Name {
			t.Fatalf("账号别名应只读同账号摘要：%+v err=%v", conv, err)
		}
	}
	other := *hub
	other.AccountID = b.Name
	other.Content, other.MsgID = "B本轮消息", "current-b"
	alias := *hub
	alias.AccountID = refs[0]
	if aHistory, bHistory, aliasHistory := s.fetchHistoryDB(ctx, hub), s.fetchHistoryDB(ctx, &other), s.fetchHistoryDB(ctx, &alias); len(aHistory) != 3 || len(bHistory) != 1 || len(aliasHistory) != 3 || bHistory[0].Content != "消息3" {
		t.Fatalf("真实账号 A/B 应独立取证且合法别名共享 A 历史：A=%+v B=%+v alias=%+v", aHistory, bHistory, aliasHistory)
	}
	for _, ref := range []string{"", foreign.IdentifyCode} {
		copy := *hub
		copy.AccountID = ref
		if rows := s.fetchHistoryDB(ctx, &copy); len(rows) != 0 {
			t.Fatalf("无效归属 %q 不得取证，实际 %+v", ref, rows)
		}
	}
	wrongPlatform := *hub
	wrongPlatform.AccountID, wrongPlatform.Platform = a.IdentifyCode, "qq"
	if scope, err := s.historyScope(ctx, &wrongPlatform); err == nil || scope != nil {
		t.Fatalf("识别码错平台必须拒绝：%+v err=%v", scope, err)
	}
	if scope, err := s.historyScope(tenant.OnlyTenant(context.Background(), 52), hub); err == nil || scope != nil {
		t.Fatalf("消息与上下文跨租户必须拒绝：%+v err=%v", scope, err)
	}
	sibling := model.ChannelAccount{TenantID: 51, ChannelID: channel.ID, Name: "sibling-history",
		IdentifyCode: "cid_history_sibling", DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}
	if err := database.WithContext(ctx).Create(&sibling).Error; err != nil {
		t.Fatal(err)
	}
	ambiguous := *hub
	ambiguous.AccountID = sibling.IdentifyCode
	if scope, err := s.historyScope(ctx, &ambiguous); err != nil || scope == nil || scope.accountID != sibling.ID {
		t.Fatalf("同渠道独立账号码应只解析到自身：%+v err=%v", scope, err)
	}
	if rows := s.fetchHistoryDB(ctx, &ambiguous); len(rows) != 0 {
		t.Fatalf("同渠道他账号的识别码不得读出本账号历史：%+v", rows)
	}
	if err := database.WithContext(ctx).Model(&b).Update("name", refs[0]).Error; err != nil {
		t.Fatal(err)
	}
	ambiguous.AccountID = refs[0]
	if scope, err := s.historyScope(ctx, &ambiguous); err == nil || scope != nil {
		t.Fatalf("数值ID与他账号名称冲突必须拒绝：%+v err=%v", scope, err)
	}
	if history := s.fetchHistoryDB(ctx, hub); len(history) != 2 {
		t.Fatalf("合法名称读取不能合并歧义数值别名：%+v", history)
	}
	for _, groupID := range []string{"group-a", "group-b", hub.ConversationID} {
		group := *hub
		group.IsGroup, group.GroupID = true, groupID
		saveCompactSummary(ctx, &group, a.ID, &LeadJudgement{Summary: groupID})
		conv, err := ctxRepo.Get(ctx, a.ID, leadHistoryConversationID(&group))
		if err != nil || conv.Summary != "诉求:"+groupID {
			t.Fatalf("群摘要必须按群ID独立：%+v err=%v", conv, err)
		}
	}
	private, err := ctxRepo.Get(ctx, a.ID, leadHistoryConversationID(hub))
	if err != nil || private.Summary != "诉求:"+a.Name {
		t.Fatalf("群摘要不能覆盖私聊摘要：%+v err=%v", private, err)
	}
	if err := ctxRepo.Upsert(ctx, &model.ConversationContext{ChannelAccountID: a.ID,
		ExternalConversationID: "legacy", Summary: "旧键混合摘要"}); err != nil {
		t.Fatal(err)
	}
	for _, conversationID := range []string{"legacy", strings.Repeat("长", 128)} {
		h := *hub
		h.ConversationID = conversationID
		conv, err := ctxRepo.Get(ctx, a.ID, leadHistoryConversationID(&h))
		if err != nil || conv.Summary != "" {
			t.Fatalf("新作用域不得回读旧键摘要：%+v err=%v", conv, err)
		}
		saveCompactSummary(ctx, &h, a.ID, &LeadJudgement{Summary: "新摘要"})
		conv, err = ctxRepo.Get(ctx, a.ID, leadHistoryConversationID(&h))
		if err != nil || conv.Summary != "诉求:新摘要" {
			t.Fatalf("长外部会话ID也应可持久化摘要：%+v err=%v", conv, err)
		}
	}
}

func TestLeadHistory_ProcessDurableAccountAndConversationScopes(t *testing.T) {
	judge := &leadScopeJudge{}
	svc, database, ctx := newLeadProcessFixture(t, &model.LeadMiningConfig{MinIntentScore: 50}, judge)
	svc.messageGate = &AccountMessageGate{resolve: func(ctx context.Context, scope AccountMessageScope) (*model.ChannelAccount, error) {
		accountID := uint(91)
		if scope.AccountID == "42" {
			accountID = 92
		} else if scope.AccountID != "41" {
			return nil, ErrChannelIdentityInvalid
		}
		return &model.ChannelAccount{ID: accountID, TenantID: 7, ChannelID: 3, Status: 1,
			PrivateLeadEnabled: true, GroupLeadEnabled: true, PrivateLeadMessageThreshold: 2,
			GroupLeadMessageThreshold: 2, LeadMiningAgentID: uintPtr(9)}, nil
	}}
	sequence := 0
	persist := func(account, conversation, sender string, group bool) *model.MessageHub {
		t.Helper()
		sequence++
		canonical := "91"
		if account == "42" {
			canonical = "92"
		}
		hub := sampleHub("qq", sender, fmt.Sprintf("消息%d", sequence))
		hub.ID, hub.TenantID, hub.AccountID, hub.MsgID = 0, 7, account, fmt.Sprintf("scope-%d", sequence)
		hub.ConversationID, hub.IsGroup, hub.Visibility, hub.SentAt = conversation, group, "public", time.Now()
		if group {
			hub.GroupID = conversation
		}
		hub.Extra = model.JSONMap{"account_namespace": AccountNamespacePlatform, "analysis_eligible": true, "analysis_account_id": canonical}
		if err := svc.hubRepo.Create(ctx, hub); err != nil {
			t.Fatal(err)
		}
		return hub
	}
	for i, scope := range []struct {
		account      string
		conversation string
		group        bool
	}{
		{account: "41", conversation: "same"},
		{account: "42", conversation: "same"},
		{account: "41", conversation: "another"},
		{account: "41", conversation: "same", group: true},
		{account: "42", conversation: "same", group: true},
	} {
		first := persist(scope.account, scope.conversation, "member-a", scope.group)
		svc.process(ctx, first)
		svc.process(ctx, first, true)
		if len(judge.histories) != i {
			t.Fatalf("独立作用域必须各自累计阈值且重复回执不得提前触发：scope=%+v calls=%d", scope, len(judge.histories))
		}
		second := persist(scope.account, scope.conversation, "member-b", scope.group)
		svc.process(ctx, second)
		if len(judge.histories) != i+1 {
			t.Fatalf("账号/单群聊/会话作用域达到阈值应独立判定：scope=%+v calls=%d", scope, len(judge.histories))
		}
	}
	var scopes []model.LeadAnalysisScope
	if err := database.WithContext(ctx).Find(&scopes).Error; err != nil || len(scopes) != 5 {
		t.Fatalf("五个独立会话必须持久化五个作用域：%+v err=%v", scopes, err)
	}
	var completed int64
	if err := database.WithContext(ctx).Model(&model.LeadAnalysisCycle{}).Where("status = ?", "completed").Count(&completed).Error; err != nil || completed != 5 {
		t.Fatalf("五个独立会话均应完成有效判定周期：completed=%d err=%v", completed, err)
	}
}

func TestLeadHistory_ProcessLeadPoliciesAreIndependent(t *testing.T) {
	for _, tc := range []struct {
		name        string
		privateLead bool
		groupLead   bool
		reply       bool
	}{
		{name: "default_off"},
		{name: "reply_does_not_enable_lead", reply: true},
		{name: "private_only", privateLead: true},
		{name: "group_only", groupLead: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			judge := &fakeJudge{resp: &LeadJudgement{IntentScore: 10, Confidence: 0.9, Reason: "本次咨询尚未达到有效线索标准"}}
			svc, database, ctx := newLeadProcessFixture(t, nil, judge)
			svc.messageGate = &AccountMessageGate{resolve: func(context.Context, AccountMessageScope) (*model.ChannelAccount, error) {
				return &model.ChannelAccount{ID: 91, TenantID: 7, ChannelID: 3, Status: 1,
					PrivateLeadEnabled: tc.privateLead, GroupLeadEnabled: tc.groupLead,
					PrivateReplyEnabled: tc.reply, GroupReplyEnabled: tc.reply, AutoReplyAgentID: uintPtr(8),
					PrivateLeadMessageThreshold: 2, GroupLeadMessageThreshold: 2, LeadMiningAgentID: uintPtr(9)}, nil
			}}
			for _, group := range []bool{false, true} {
				for sequence := 1; sequence <= 2; sequence++ {
					hub := sampleHub("qq", "peer", "咨询报价")
					hub.ID, hub.TenantID, hub.AccountID = 0, 7, "41"
					hub.MsgID = fmt.Sprintf("policy-%t-%d", group, sequence)
					hub.ConversationID, hub.IsGroup, hub.Visibility, hub.SentAt = "same", group, "public", time.Now()
					if group {
						hub.GroupID = "same"
					}
					hub.Extra = model.JSONMap{"account_namespace": AccountNamespacePlatform, "analysis_eligible": true, "analysis_account_id": "91"}
					if err := svc.hubRepo.Create(ctx, hub); err != nil {
						t.Fatal(err)
					}
					svc.process(ctx, hub, true)
				}
			}
			want := 0
			if tc.privateLead {
				want++
			}
			if tc.groupLead {
				want++
			}
			var receipts int64
			if err := database.WithContext(ctx).Model(&model.LeadAnalysisReceipt{}).Count(&receipts).Error; err != nil || receipts != int64(want*2) || judge.calls != want {
				t.Fatalf("私聊、群聊及回复开关必须各自独立：calls=%d want=%d receipts=%d err=%v", judge.calls, want, receipts, err)
			}
			var completed int64
			if err := database.WithContext(ctx).Model(&model.LeadAnalysisCycle{}).Where("status = ?", "completed").Count(&completed).Error; err != nil || completed != int64(want) {
				t.Fatalf("已启用的线索场景必须完成有效判定周期：completed=%d want=%d err=%v", completed, want, err)
			}
		})
	}
}

func TestLeadHistory_DBAccountScope(t *testing.T) {
	setupLeadHistoryTest(t)
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.ConversationContext{})
	ctx := tenant.OnlyTenant(context.Background(), 51)
	a := sampleHub("douyin", "peer", "A消息")
	a.ID, a.TenantID, a.AccountID, a.MsgID = 0, 51, "unknown-a", "a"
	a.SentAt = time.Now()
	b := *a
	b.AccountID, b.MsgID, b.Content = "unknown-b", "b", "B消息"
	if err := database.WithContext(ctx).Create(a).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Create(&b).Error; err != nil {
		t.Fatal(err)
	}
	s := &Service{hubRepo: repository.NewMessageHubRepositoryWithDB(database)}
	history := s.fetchHistoryDB(ctx, a)
	if len(history) != 1 || history[0].Content != "A消息" {
		t.Fatalf("A历史不得包含B，实际 %+v", history)
	}
	empty := *a
	empty.AccountID = ""
	if rows := s.fetchHistoryDB(ctx, &empty); len(rows) != 0 {
		t.Fatalf("空账号必须拒绝取证，实际 %+v", rows)
	}
	scope, err := s.historyScope(ctx, a)
	if err != nil || scope.accountID != 0 || len(scope.AccountIDs) != 1 || scope.AccountIDs[0] != a.AccountID {
		t.Fatalf("解析失败只能显式降级到精确原始账号，实际 %+v err=%v", scope, err)
	}
	if conv, err := leadScopedConversation(ctx, nil, scope.accountID, a.ConversationID); err == nil || conv != nil {
		t.Fatalf("解析失败不得读取账号0的共享上下文：%+v err=%v", conv, err)
	}
	if rows := s.fetchHistoryDB(context.Background(), a); len(rows) != 0 {
		t.Fatalf("缺租户上下文不能读取历史：%+v", rows)
	}
	outbound := *a
	outbound.ID, outbound.MsgID = 0, "a-out"
	outbound.Direction, outbound.SenderID, outbound.ReceiverID, outbound.Content = "outbound", "self", "peer", "人工发出"
	if err := database.WithContext(ctx).Create(&outbound).Error; err != nil {
		t.Fatal(err)
	}
	if history := s.fetchHistoryDB(ctx, a); len(history) != 2 || history[0].Content != a.Content || history[1].Content != outbound.Content || history[1].Role != "assistant" {
		t.Fatalf("私聊应按稳定正序包含客户与人工双方：%+v", history)
	}
	for _, account := range []string{a.AccountID, b.AccountID} {
		for i, sender := range []string{"member-a", "member-b", "self"} {
			row := *a
			row.ID, row.AccountID, row.SenderID, row.SenderName = 0, account, sender, sender
			row.IsGroup, row.GroupID = true, "shared-group"
			row.MsgID, row.Content = fmt.Sprintf("%s-group-%d", account, i), fmt.Sprintf("%s-%d", account, i)
			if i == 2 {
				row.Direction = "outbound"
			}
			if err := database.WithContext(ctx).Create(&row).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	group := *a
	group.IsGroup, group.GroupID = true, "shared-group"
	history = s.fetchHistoryDB(ctx, &group)
	if len(history) != 3 {
		t.Fatalf("群应只含来源账号的全部已采集成员：%+v", history)
	}
	for i, sender := range []string{"member-a", "member-b", "self"} {
		if history[i].Content != fmt.Sprintf("[%s] %s-%d", sender, a.AccountID, i) {
			t.Fatalf("群成员及人工消息应保持稳定正序：%+v", history)
		}
	}
	customers := newFakeCustRepo()
	svc := &Service{custRepo: customers, channelResolver: NewChannelResolverWithRepos(nil, nil)}
	first, err := svc.resolveCustomerForHub(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.resolveCustomerForHub(ctx, &b)
	if err != nil || first.UnifiedID != second.UnifiedID || len(customers.byID) != 1 {
		t.Fatalf("历史取证边界不应改变既有客户身份解析：A=%+v B=%+v customers=%+v err=%v", first, second, customers.byID, err)
	}
	var shared int64
	if err := database.Model(&model.ConversationContext{}).Count(&shared).Error; err != nil || shared != 0 {
		t.Fatalf("raw-source-only 账号不得读写共享摘要：rows=%d err=%v", shared, err)
	}
}

func TestLeadHistoryScope_GlobalPresetChannel(t *testing.T) {
	setupLeadHistoryTest(t)
	database := testutil.NewTestDB(t, &model.Channel{}, &model.ChannelAccount{},
		&model.MessageHub{}, &model.ConversationContext{})
	var channelID uint
	if err := database.Raw(`INSERT INTO channels (tenant_id, name, code, type, enabled)
		VALUES (0, 'Telegram', 'telegram', 'group', true) RETURNING id`).Scan(&channelID).Error; err != nil {
		t.Fatal(err)
	}
	ctx := tenant.OnlyTenant(context.Background(), 61)
	acc := model.ChannelAccount{TenantID: 61, ChannelID: channelID, Name: "account-global", IdentifyCode: "cid_global_scope", DataScope: "{}"}
	if err := database.WithContext(ctx).Create(&acc).Error; err != nil {
		t.Fatal(err)
	}
	svc := &Service{channelResolver: NewChannelResolverWithRepos(
		repository.NewChannelAccountRepositoryWithDB(database),
		repository.NewChannelRepositoryWithDB(database),
	)}
	hub := &model.MessageHub{TenantID: 61, Platform: "telegram", AccountID: acc.IdentifyCode,
		ConversationID: "conv-global", SenderID: "peer", Direction: "inbound", MsgID: "m-global"}
	scope, err := svc.historyScope(ctx, hub)
	if err != nil {
		t.Fatalf("全局预设渠道应可自证，got err=%v", err)
	}
	if scope.accountID != acc.ID || scope.channelID != channelID {
		t.Fatalf("作用域未命中全局渠道账号: %+v", scope)
	}
}
