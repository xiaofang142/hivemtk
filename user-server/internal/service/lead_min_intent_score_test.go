package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
)

func TestLeadMinIntentScoreNormalizesConfiguredThreshold(t *testing.T) {
	cases := []struct {
		name       string
		configured int
		want       int
	}{
		{"空值", 0, leadMiningMinimumIntentScore},
		{"负数", -1, leadMiningMinimumIntentScore},
		{"低于口径", 45, leadMiningMinimumIntentScore},
		{"贴线", 49, leadMiningMinimumIntentScore},
		{"等于口径", 50, 50},
		{"上调", 70, 70},
		{"上限", 100, 100},
		{"越界", 101, 100},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := leadMinIntentScore(tc.configured); got != tc.want {
				t.Fatalf("配置=%d 归一=%d，want %d", tc.configured, got, tc.want)
			}
		})
	}
}

func TestLeadMiningGateAndStatusShareThreshold(t *testing.T) {
	if gate := leadMiningGateFor(&model.LeadMiningConfig{MinIntentScore: 45}, &model.LeadMiningRule{Enabled: true}, "qq"); gate.minIntentScore != 50 || !gate.enabled {
		t.Fatalf("DB 旧值 45 不得把阈值下探到 rubric 最低线以下: %+v", gate)
	}
	if gate := leadMiningGateFor(&model.LeadMiningConfig{MinIntentScore: 70}, &model.LeadMiningRule{Enabled: true}, "qq"); gate.minIntentScore != 70 {
		t.Fatalf("显式上调必须生效: %+v", gate)
	}
	if gate := leadMiningGateFor(nil, nil, "qq"); gate.minIntentScore != 50 || gate.enabled {
		t.Fatalf("缺配置时按最低线且不启用: %+v", gate)
	}
	cfg := &model.LeadMiningConfig{MinIntentScore: 45}
	if got := classifyLeadStatus(&LeadJudgement{IsLead: true, IntentScore: 50}, cfg); got != "new" {
		t.Fatalf("45 归一为 50 后 50 分应放行，实际=%s", got)
	}
	if got := classifyLeadStatus(&LeadJudgement{IsLead: true, IntentScore: 49}, cfg); got != "candidate" {
		t.Fatalf("49 分低于最低线应待审，实际=%s", got)
	}
}

func TestLeadMiningResolverDoesNotAdoptSubMinimumDBThreshold(t *testing.T) {
	resolver := NewLeadMiningConfigResolverWithDeps(
		&lmRuleRepoStub{rows: map[string]*model.LeadMiningRule{"account": {Scope: "account", Enabled: true}}},
		&explicitLeadAgentReader{agent: &model.AIAgent{ID: 9, Status: 1, AgentType: "lead_mining"}},
		&stubConfigReader{cfg: &model.LeadMiningConfig{MinIntentScore: 45}},
	)
	snapshot, err := resolver.Resolve(context.Background(), LeadRuleTarget{ChannelAccountID: 1}, 9)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.MinIntentScore != leadMiningMinimumIntentScore {
		t.Fatalf("DB 旧值不得进入执行快照: %+v", snapshot)
	}
}
