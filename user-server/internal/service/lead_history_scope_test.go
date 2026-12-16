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

	"github.com/stretchr/testify/require"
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
	scope, err := s.historyScope(ctx, hub)
	if err != nil || scope.accountID != a.ID {
		t.Fatalf("真实账号解析失败：%+v err=%v", scope, err)
	}
	require.ElementsMatch(t, refs[:3], scope.AccountIDs)
	for _, ref := range refs[:3] {
		copy := *hub
		copy.AccountID = ref
		aliasScope, err := s.historyScope(ctx, &copy)
		if err != nil || aliasScope.accountID != scope.accountID || aliasScope.accountKey != scope.accountKey {
			t.Fatalf("同一账号别名应解析为相同规范作用域：%q %+v err=%v", ref, aliasScope, err)
		}
	}
	ctxRepo := repository.NewConversationContextRepositoryWithDB(database)
	contexts := NewConversationContextServiceWithRepo(ctxRepo)
	privateScope := ConversationContextScope{Platform: hub.Platform}
	for _, acc := range []model.ChannelAccount{a, b} {
		require.NoError(t, contexts.SetSummary(ctx, acc.ID, hub.ConversationID, acc.Name, privateScope))
	}
	for _, ref := range refs[:3] {
		h := *hub
		h.AccountID = ref
		scope, err := s.historyScope(ctx, &h)
		if err != nil {
			t.Fatal(err)
		}
		conv, err := leadScopedConversation(ctx, ctxRepo, scope.accountID, leadHistoryConversationID(&h))
		if err != nil || conv.Summary != a.Name {
			t.Fatalf("账号别名应只读同账号摘要：%+v err=%v", conv, err)
		}
	}
	other := *hub
	other.AccountID = b.Name
	other.Content, other.MsgID = "B本轮消息", "current-b"
	otherScope, err := s.historyScope(ctx, &other)
	require.NoError(t, err)
	require.Equal(t, b.ID, otherScope.accountID)
	require.NotEqual(t, scope.accountKey, otherScope.accountKey)
	otherContext, err := contexts.Snapshot(ctx, b.ID, hub.ConversationID, privateScope)
	require.NoError(t, err)
	require.Equal(t, b.Name, otherContext.Summary)
	for _, ref := range []string{"", foreign.IdentifyCode} {
		copy := *hub
		copy.AccountID = ref
		invalid, err := s.historyScope(ctx, &copy)
		require.Error(t, err, "无效归属 %q 不得解析规范账号", ref)
		require.Nil(t, invalid)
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
	siblingContext, err := contexts.Snapshot(ctx, sibling.ID, hub.ConversationID, privateScope)
	require.NoError(t, err)
	require.Empty(t, siblingContext.Summary)
	if err := database.WithContext(ctx).Model(&b).Update("name", refs[0]).Error; err != nil {
		t.Fatal(err)
	}
	ambiguous.AccountID = refs[0]
	if scope, err := s.historyScope(ctx, &ambiguous); err == nil || scope != nil {
		t.Fatalf("数值ID与他账号名称冲突必须拒绝：%+v err=%v", scope, err)
	}
	remaining, err := s.historyScope(ctx, hub)
	require.NoError(t, err)
	require.ElementsMatch(t, refs[1:3], remaining.AccountIDs)
	for _, groupID := range []string{"group-a", "group-b", hub.ConversationID} {
		group := *hub
		group.IsGroup, group.GroupID = true, groupID
		require.NoError(t, contexts.SetSummary(ctx, a.ID, group.ConversationID, groupID,
			ConversationContextScope{Platform: group.Platform, IsGroup: true, GroupID: group.GroupID}))
		conv, err := ctxRepo.Get(ctx, a.ID, leadHistoryConversationID(&group))
		if err != nil || conv.Summary != groupID {
			t.Fatalf("群摘要必须按群ID独立：%+v err=%v", conv, err)
		}
	}
	private, err := ctxRepo.Get(ctx, a.ID, leadHistoryConversationID(hub))
	if err != nil || private.Summary != a.Name {
		t.Fatalf("群摘要不能覆盖私聊摘要：%+v err=%v", private, err)
	}
	if err := ctxRepo.Upsert(ctx, &model.ConversationContext{ChannelAccountID: a.ID,
		ExternalConversationID: "legacy", Summary: "旧键混合摘要"}); err != nil {
		t.Fatal(err)
	}
	for _, conversationID := range []string{"legacy", strings.Repeat("长", 128)} {
		h := *hub
		h.ConversationID = conversationID
		before, err := contexts.Snapshot(ctx, a.ID, h.ConversationID, privateScope)
		require.NoError(t, err)
		require.Empty(t, before.Summary)
		require.NoError(t, contexts.SetSummary(ctx, a.ID, h.ConversationID, "新摘要", privateScope))
		after, err := contexts.Snapshot(ctx, a.ID, h.ConversationID, privateScope)
		require.NoError(t, err)
		require.Equal(t, "新摘要", after.Summary)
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
	empty := *a
	empty.AccountID = ""
	invalid, err := s.historyScope(ctx, &empty)
	require.Error(t, err)
	require.Nil(t, invalid)
	scope, err := s.historyScope(ctx, a)
	if err != nil || scope.accountID != 0 || len(scope.AccountIDs) != 1 || scope.AccountIDs[0] != a.AccountID {
		t.Fatalf("解析失败只能显式降级到精确原始账号，实际 %+v err=%v", scope, err)
	}
	if conv, err := leadScopedConversation(ctx, nil, scope.accountID, a.ConversationID); err == nil || conv != nil {
		t.Fatalf("解析失败不得读取账号0的共享上下文：%+v err=%v", conv, err)
	}
	invalid, err = s.historyScope(context.Background(), a)
	require.Error(t, err)
	require.Nil(t, invalid)
	other, err := s.historyScope(ctx, &b)
	require.NoError(t, err)
	require.Zero(t, other.accountID)
	require.Equal(t, []string{b.AccountID}, other.AccountIDs)
	require.NotEqual(t, scope.accountKey, other.accountKey)
	var shared int64
	if err := database.Model(&model.ConversationContext{}).Count(&shared).Error; err != nil || shared != 0 {
		t.Fatalf("raw-source-only 账号不得读写共享摘要：rows=%d err=%v", shared, err)
	}
}

func TestLeadHistory_FrozenCycleKeepsBidirectionalAccountHistory(t *testing.T) {
	for _, group := range []bool{false, true} {
		t.Run(fmt.Sprintf("group_%t", group), func(t *testing.T) {
			svc, judge, database, ctx := cycleServiceFixture(t)
			first := cycleServiceMessage(t, database, ctx, 1, group)
			second := cycleServiceMessage(t, database, ctx, 2, group)
			outbound := *first
			outbound.ID, outbound.MsgID = 3, "account-a-outbound"
			outbound.Direction, outbound.SenderID, outbound.Content = "outbound", "self", "人工发出"
			outbound.SentAt = first.SentAt.Add(-time.Minute)
			outbound.CreatedAt = first.CreatedAt.Add(-time.Minute)
			require.NoError(t, svc.hubRepo.Create(ctx, &outbound))
			sibling := *first
			sibling.ID, sibling.AccountID, sibling.MsgID, sibling.Content = 4, "42", "account-b-inbound", "其他账号消息"
			sibling.Extra = model.JSONMap{"account_namespace": AccountNamespacePlatform, "analysis_eligible": true, "analysis_account_id": "92"}
			require.NoError(t, svc.hubRepo.Create(ctx, &sibling))
			require.NoError(t, svc.processCycle(ctx, first))
			require.Empty(t, judge.contexts)
			require.NoError(t, svc.processCycle(ctx, second))
			require.Len(t, judge.contexts, 1)
			frozen := judge.contexts[0]
			require.Len(t, frozen.Evidence.Messages, 3)
			require.Equal(t, []string{outbound.MsgID, first.MsgID, second.MsgID}, frozen.Evidence.RealMessageIDs())
			require.Equal(t, "assistant", frozen.Messages[0].Role)
			require.Equal(t, "self", frozen.Messages[0].SenderID)
			require.Equal(t, first.SenderID, frozen.Messages[1].SenderID)
			require.Equal(t, second.SenderID, frozen.Messages[2].SenderID)
			for _, row := range frozen.Evidence.Messages {
				require.Equal(t, first.AccountID, row.AccountID)
				require.NotEqual(t, sibling.ID, row.ID)
			}
			var receipts []model.LeadAnalysisReceipt
			require.NoError(t, database.WithContext(ctx).Find(&receipts).Error)
			require.Len(t, receipts, 2)
			for _, receipt := range receipts {
				require.Equal(t, "consumed", receipt.State)
				require.NotEqual(t, outbound.ID, receipt.HubID)
				require.NotEqual(t, sibling.ID, receipt.HubID)
			}
		})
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

func TestLeadHistoryScope_PlatformNamespaceMapping(t *testing.T) {
	setupLeadHistoryTest(t)
	database := testutil.NewTestDB(t,
		&model.Channel{},
		&model.ChannelAccount{},
		&model.MessageHub{},
		&model.ConversationContext{},
		&model.PlatformChannelAccount{},
	)
	ctx := tenant.OnlyTenant(context.Background(), 51)
	channel := model.Channel{TenantID: 51, Code: "wecomcs_history_scope_51", Name: "微信客服", Type: "wecomcs", Enabled: true}
	require.NoError(t, database.WithContext(ctx).Create(&channel).Error)
	agentID := uint(70)
	account := model.ChannelAccount{
		TenantID:          51,
		ChannelID:         channel.ID,
		Name:              "客服-小花",
		IdentifyCode:      "cid_history_wecomcs",
		LeadMiningAgentID: &agentID,
		DataScope:         "{}",
	}
	require.NoError(t, database.WithContext(ctx).Create(&account).Error)
	mapping := model.PlatformChannelAccount{
		TenantID:          51,
		Platform:          "wecomcs",
		PlatformAccountID: 2,
		ChannelAccountID:  account.ID,
	}
	require.NoError(t, database.WithContext(ctx).Create(&mapping).Error)
	svc := &Service{
		hubRepo: repository.NewMessageHubRepositoryWithDB(database),
		channelResolver: NewChannelResolverWithRepos(
			repository.NewChannelAccountRepositoryWithDB(database),
			repository.NewChannelRepositoryWithDB(database),
		),
		platformAccounts: repository.NewPlatformChannelAccountRepositoryWithDB(database),
	}

	mappedHub := &model.MessageHub{
		TenantID:       51,
		Platform:       "wecomcs",
		AccountID:      "2",
		ConversationID: "conv-platform",
		Extra:          model.JSONMap{"account_namespace": AccountNamespacePlatform},
	}
	scope, err := svc.historyScope(ctx, mappedHub)
	require.NoError(t, err)
	require.Equal(t, account.ID, scope.accountID)
	require.Equal(t, channel.ID, scope.channelID)
	require.Equal(t, agentID, scope.leadMiningAgentID)
	require.Equal(t, fmt.Sprintf("id:%d", account.ID), scope.accountKey)
	require.Equal(t, []string{"2"}, scope.AccountIDs)

	hintHub := &model.MessageHub{
		TenantID:       51,
		Platform:       "wecomcs",
		AccountID:      "3",
		ConversationID: "conv-hint",
		Extra: model.JSONMap{
			"account_namespace":   AccountNamespacePlatform,
			"analysis_account_id": strconv.FormatUint(uint64(account.ID), 10),
		},
	}
	hintScope, err := svc.historyScope(ctx, hintHub)
	require.NoError(t, err)
	require.Equal(t, account.ID, hintScope.accountID)
	require.Equal(t, channel.ID, hintScope.channelID)
	require.Equal(t, fmt.Sprintf("id:%d", account.ID), hintScope.accountKey)

	unmappedHub := &model.MessageHub{
		TenantID:       51,
		Platform:       "wecomcs",
		AccountID:      "4",
		ConversationID: "conv-unmapped",
		Extra:          model.JSONMap{"account_namespace": AccountNamespacePlatform},
	}
	unmappedScope, err := svc.historyScope(ctx, unmappedHub)
	require.NoError(t, err)
	require.Zero(t, unmappedScope.accountID)
	require.Equal(t, "raw:4", unmappedScope.accountKey)
	require.Equal(t, []string{"4"}, unmappedScope.AccountIDs)

	otherChannel := model.Channel{TenantID: 51, Code: "qq_history_scope_51", Name: "QQ", Type: "qq", Enabled: true}
	require.NoError(t, database.WithContext(ctx).Create(&otherChannel).Error)
	otherAccount := model.ChannelAccount{
		TenantID:     51,
		ChannelID:    otherChannel.ID,
		Name:         "其他渠道账号",
		IdentifyCode: "cid_history_other",
		DataScope:    "{}",
	}
	require.NoError(t, database.WithContext(ctx).Create(&otherAccount).Error)
	untrustedHub := &model.MessageHub{
		TenantID:       51,
		Platform:       "wecomcs",
		AccountID:      "5",
		ConversationID: "conv-untrusted",
		Extra: model.JSONMap{
			"account_namespace":   AccountNamespacePlatform,
			"analysis_account_id": strconv.FormatUint(uint64(otherAccount.ID), 10),
		},
	}
	untrustedScope, err := svc.historyScope(ctx, untrustedHub)
	require.NoError(t, err)
	require.Zero(t, untrustedScope.accountID)
	require.Equal(t, "raw:5", untrustedScope.accountKey)

	foreignChannel := model.Channel{TenantID: 52, Code: "wecomcs_history_scope_foreign", Name: "跨租户渠道", Type: "wecomcs", Enabled: true}
	require.NoError(t, database.WithContext(ctx).Create(&foreignChannel).Error)
	foreignAccount := model.ChannelAccount{
		TenantID:     52,
		ChannelID:    foreignChannel.ID,
		Name:         "跨租户账号",
		IdentifyCode: "cid_history_foreign",
		DataScope:    "{}",
	}
	require.NoError(t, database.WithContext(ctx).Create(&foreignAccount).Error)
	crossTenantHub := &model.MessageHub{
		TenantID:       51,
		Platform:       "wecomcs",
		AccountID:      "6",
		ConversationID: "conv-cross",
		Extra: model.JSONMap{
			"account_namespace":   AccountNamespacePlatform,
			"analysis_account_id": strconv.FormatUint(uint64(foreignAccount.ID), 10),
		},
	}
	crossScope, err := svc.historyScope(ctx, crossTenantHub)
	require.NoError(t, err)
	require.Zero(t, crossScope.accountID)
	require.Equal(t, "raw:6", crossScope.accountKey)
}
