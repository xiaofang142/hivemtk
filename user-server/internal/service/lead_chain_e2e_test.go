package service

import (
	"context"
	"encoding/json"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"github.com/stretchr/testify/require"
)

func TestLeadChain_GroupDemandProducesClueAndMaskedNotification(t *testing.T) {
	setupLeadHistoryTest(t)
	database := testutil.NewTestDB(t,
		&model.MessageHub{}, &model.LeadAnalysisScope{}, &model.LeadAnalysisReceipt{},
		&model.LeadAnalysisCycle{}, &model.LeadAnalysisEffect{}, &model.LeadMiningJudgement{},
		&model.LeadNotifyOutbox{}, &model.LeadNotifyDelivery{}, &model.Clue{}, &model.Customer{})

	ctx := tenant.OnlyTenant(context.Background(), 7)
	svc := &Service{
		channelResolver: NewChannelResolverWithRepos(nil, nil),
		judge: &fakeJudge{resp: &LeadJudgement{IsLead: true, IntentScore: 88, Confidence: 0.9,
			Reason: "明确求购", LeadRole: "demand", Summary: "求购帐篷 电话13812345678"}},
		cycleRepo: repository.NewLeadAnalysisCycleRepositoryWithDB(database),
		hubRepo:   repository.NewMessageHubRepositoryWithDB(database),
		custRepo:  newFakeCustRepo(),
		clueRepo:  newFakeClueRepo(),
		cfgRepo:   &fakeCfgRepo{cfg: &model.LeadMiningConfig{Enabled: true, MinIntentScore: 50}},
		hitsProvider: func(context.Context, DetectionInput) ([]model.LeadMiningHit, error) {
			return []model.LeadMiningHit{{ID: 1, Type: "keyword", Complete: true}}, nil
		},
		sharedContextReader: &stubSharedContextReader{conversation: &model.ConversationContext{
			TenantID: 7, ChannelAccountID: 91,
			MemberRoles: model.MemberRoles{"buyer": "demand"},
			Summary:     "之前聊过户外装备",
		}},
		messageGate: &AccountMessageGate{resolve: func(context.Context, AccountMessageScope) (*model.ChannelAccount, error) {
			return &model.ChannelAccount{ID: 91, TenantID: 7, ChannelID: 3, Status: 1,
				GroupLeadEnabled: true, GroupLeadMessageThreshold: 2, LeadMiningAgentID: uintPtr(9)}, nil
		}},
		ruleService: NewLeadRuleServiceWithRepo(&lmRuleRepoStub{rows: map[string]*model.LeadMiningRule{
			"account": {Scope: "account", ScopeID: 91, Enabled: true, Keywords: model.JSONStrings{"求购"}},
		}}),
	}
	svc.configResolver = NewLeadMiningConfigResolverWithDeps(svc.ruleService.repo,
		&explicitLeadAgentReader{agent: &model.AIAgent{ID: 9, Status: 1, AgentType: "lead_mining"}})
	svc.notifier = &leadProcessNotifier{repo: repository.NewLeadNotifyRepository(database)}

	first := cycleServiceMessage(t, database, ctx, 1, true)
	require.NoError(t, svc.processCycle(ctx, first))
	second := cycleServiceMessage(t, database, ctx, 2, true)
	require.NoError(t, svc.processCycle(ctx, second))

	var cycles []model.LeadAnalysisCycle
	require.NoError(t, database.WithContext(ctx).Find(&cycles).Error)
	require.Len(t, cycles, 1)
	require.Equal(t, "completed", cycles[0].Status)

	var judgements []model.LeadMiningJudgement
	require.NoError(t, database.WithContext(ctx).Find(&judgements).Error)
	require.Len(t, judgements, 1)
	require.True(t, judgements[0].Matched)
	require.Equal(t, 88, judgements[0].IntentScore)

	var result leadCycleResult
	require.NoError(t, json.Unmarshal([]byte(cycles[0].ResultJSON), &result))
	require.NotNil(t, result.Context.Conversation)
	require.Equal(t, "之前聊过户外装备", result.Context.Conversation.Summary)
	require.NotEmpty(t, result.Context.GroupRoleCounts)

	_, content := buildLeadNotifyCard(leadNotifyNames{
		Channel: "QQ", Account: "户外装备店", Customer: "张三", Summary: judgements[0].Summary,
	})
	masked, policy := maskLeadNotifySummary(content, "qq")
	require.NotContains(t, masked, "13812345678", "站内正文必须脱敏")
	require.Contains(t, masked, "客户：张三")
	require.Contains(t, masked, "渠道：QQ")
	require.Contains(t, policy, "phone")
}
