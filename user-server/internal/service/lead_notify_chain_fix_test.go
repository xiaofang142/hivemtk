package service

import (
	"context"
	"fmt"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type stubSharedContextReader struct {
	conversation *model.ConversationContext
	err          error
}

func (r *stubSharedContextReader) Get(context.Context, uint, string) (*model.ConversationContext, error) {
	if r.err != nil {
		return nil, r.err
	}
	return r.conversation, nil
}

func sharedContextFixture(t *testing.T, cfg *model.LeadMiningConfig, judgement *LeadJudgement) (*Service, *gorm.DB, context.Context) {
	t.Helper()
	svc, database, ctx := newLeadProcessFixture(t, cfg, &fakeJudge{resp: judgement})
	svc.sharedContextReader = &stubSharedContextReader{conversation: &model.ConversationContext{
		TenantID: 7, ChannelAccountID: 91, MemberRoles: model.MemberRoles{"buyer": "demand", "seller": "supply"},
		Summary: "早期聊过帐篷采购",
	}}
	return svc, database, ctx
}

func TestLeadJudge_GroupMessagesCarryRolePrefix(t *testing.T) {
	jctx := &LeadJudgeContext{
		IsGroup: true,
		Conversation: &model.ConversationContext{MemberRoles: model.MemberRoles{
			"buyer": "demand", "seller": "supply",
		}},
		Messages: []DetectionMessage{
			{MessageID: "hub:1", SenderID: "buyer", Content: `{"text":"想采购帐篷"}`, Role: "user"},
			{MessageID: "hub:2", SenderID: "nobody", Content: `{"text":"随便看看"}`, Role: "user"},
		},
	}
	out := leadJudgeMessagesWithEvidence(jctx)
	require.Len(t, out, 2)
	require.Contains(t, out[0].Content, "[demand:buyer]")
	require.Contains(t, out[1].Content, "[unknown:nobody]")
}

func TestLeadJudge_SingleChatHasNoRolePrefix(t *testing.T) {
	jctx := &LeadJudgeContext{
		IsGroup:  false,
		Messages: []DetectionMessage{{MessageID: "hub:1", SenderID: "buyer", Content: `{"text":"hi"}`, Role: "user"}},
	}
	out := leadJudgeMessagesWithEvidence(jctx)
	require.Len(t, out, 1)
	require.NotContains(t, out[0].Content, "[unknown:")
	require.Contains(t, out[0].Content, "[msg id=hub:1|sender=buyer]")
}

func TestAttachSharedContext_GroupRolesAndSummary(t *testing.T) {
	svc, _, ctx := sharedContextFixture(t,
		&model.LeadMiningConfig{Enabled: true, MinIntentScore: 50},
		&LeadJudgement{IsLead: false, IntentScore: 10, Reason: "仅了解产品"})

	jctx := &LeadJudgeContext{
		IsGroup:  true,
		GroupID:  "group",
		Messages: []DetectionMessage{{MessageID: "hub:1", SenderID: "buyer"}, {MessageID: "hub:2", SenderID: "buyer"}},
	}
	require.NoError(t, attachLeadSharedContext(ctx, svc.sharedContextReader, jctx,
		&model.MessageHub{GroupID: "group", ConversationID: "conv"}, repository.LeadAnalysisIdentity{CanonicalAccountID: 91}))
	require.Equal(t, "早期聊过帐篷采购", jctx.Conversation.Summary)
	require.Equal(t, map[string]int{"demand": 2}, jctx.GroupRoleCounts)
	require.False(t, jctx.GroupAggregateFailed)

	prompt := buildLeadJudgeSystemPrompt(jctx)
	require.Contains(t, prompt, "【会话历史摘要】早期聊过帐篷采购")
	require.Contains(t, prompt, "【群成员发言统计】demand=2")
	require.Contains(t, prompt, "群聊消息已按 [角色:发送者] 标注")
}

func TestAttachSharedContext_NoSharedContextIsNotFailure(t *testing.T) {
	reader := &stubSharedContextReader{conversation: &model.ConversationContext{TenantID: 0}}
	jctx := &LeadJudgeContext{IsGroup: true, Messages: []DetectionMessage{{SenderID: "a"}}}
	require.NoError(t, attachLeadSharedContext(tenant.WithTenantID(context.Background(), 7), reader, jctx,
		&model.MessageHub{GroupID: "g", ConversationID: "c"}, repository.LeadAnalysisIdentity{CanonicalAccountID: 91}))
	require.False(t, jctx.GroupAggregateFailed)
}

func TestAttachSharedContext_ReadErrorMarksGroupAggregateFailed(t *testing.T) {
	reader := &stubSharedContextReader{err: fmt.Errorf("db down")}
	jctx := &LeadJudgeContext{IsGroup: true, Messages: []DetectionMessage{{SenderID: "a"}}}
	require.NoError(t, attachLeadSharedContext(tenant.WithTenantID(context.Background(), 7), reader, jctx,
		&model.MessageHub{GroupID: "g", ConversationID: "c"}, repository.LeadAnalysisIdentity{CanonicalAccountID: 91}))
	require.True(t, jctx.GroupAggregateFailed)
	require.False(t, jctx.EvidenceComplete())
}

func TestLeadMiningConfigSnapshot_CarriesTagsAndRequirement(t *testing.T) {
	repo := &lmRuleRepoStub{rows: map[string]*model.LeadMiningRule{
		"account": {Scope: "account", ScopeID: 91, Enabled: true, Keywords: model.JSONStrings{"采购"}},
	}}
	resolver := NewLeadMiningConfigResolverWithDeps(repo,
		&explicitLeadAgentReader{agent: &model.AIAgent{ID: 9, Status: 1, AgentType: "lead_mining"}},
		&stubConfigReader{cfg: &model.LeadMiningConfig{Tags: model.JSONStrings{"高意向"}, Requirement: "要采购帐篷"}})
	snapshot, err := resolver.Resolve(context.Background(), LeadRuleTarget{ChannelAccountID: 91}, 9)
	require.NoError(t, err)
	require.Equal(t, []string{"高意向"}, snapshot.Tags)
	require.Equal(t, "要采购帐篷", snapshot.Requirement)

	jctx := &LeadJudgeContext{AgentSnapshot: snapshot}
	prompt := buildLeadJudgeSystemPrompt(jctx)
	require.Contains(t, prompt, "【期望标签】")
	require.Contains(t, prompt, "高意向")
	require.Contains(t, prompt, "【线索要求】")
	require.Contains(t, prompt, "要采购帐篷")
}

func TestLeadNotifyCard_MasksPII(t *testing.T) {
	_, content := buildLeadNotifyCard(leadNotifyNames{
		Channel: "小红书", Account: "帐篷店", Customer: "张三",
		Summary: "想买帐篷 电话13812345678 邮箱 a@b.com",
	})
	out, policy := maskLeadNotifySummary(content, "xiaohongshu")
	require.Contains(t, out, "客户：张三")
	require.Contains(t, out, "渠道：小红书")
	require.Contains(t, out, "账号：帐篷店")
	require.NotContains(t, out, "13812345678")
	require.NotContains(t, out, "a@b.com")
	require.Contains(t, policy, "phone")
	require.Contains(t, policy, "email")
}

func TestLeadNotificationClueID_PrefersMetadata(t *testing.T) {
	n := &model.Notification{Metadata: `{"schema_version":"hivemtk.lead_notify.v1","clue_id":"clue-abc"}`, Title: "发现新线索（已归档）"}
	require.Equal(t, "clue-abc", leadNotificationClueID(n))
	require.Equal(t, "", leadNotificationClueID(&model.Notification{Metadata: "not-json"}))
}

func TestLeadDemandKey_IgnoresSummaryWording(t *testing.T) {
	hub := model.MessageHub{GroupCode: "xiaohongshu", AccountID: "1", ConversationID: "conv", SenderID: "buyer"}
	base := leadDemandKeyFor(hub, "buyer", "", "demand")
	other := leadDemandKeyFor(hub, "buyer", "", "demand")
	require.Equal(t, base, other)
	require.NotEqual(t, base, leadDemandKeyFor(hub, "buyer", "", "supply"))
}

type stubConfigReader struct{ cfg *model.LeadMiningConfig }

func (r *stubConfigReader) GetSingleton(context.Context) (*model.LeadMiningConfig, error) {
	return r.cfg, nil
}

func TestGroupSenderBusinessRole(t *testing.T) {
	cases := []struct{ content, want string }{
		{"我需要货，求购一批帐篷", "demand"},
		{"我有货，现货充足，厂价直销", "supply"},
		{"可以做撮合，收佣金", "broker"},
		{"早上好", ""},
		{"已买到，不需要了", ""},
	}
	for _, c := range cases {
		got := groupSenderBusinessRole(&model.MessageHub{SenderID: "u1", MsgID: "m1", Content: c.content})
		if got != c.want {
			t.Fatalf("content=%q got=%q want=%q", c.content, got, c.want)
		}
	}
}
