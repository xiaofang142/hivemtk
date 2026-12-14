package service

import (
	"errors"
	"testing"

	"hivemtk-user/internal/model"
)

func TestLeadMiningGateFollowsRuleEnabled(t *testing.T) {
	for _, scenario := range []struct {
		name string
		rule *model.LeadMiningRule
	}{
		{"enabled", &model.LeadMiningRule{Scope: "agent", ScopeID: 9, Enabled: true}},
		{"disabled", &model.LeadMiningRule{Scope: "agent", ScopeID: 9}},
		{"missing", nil},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			rules := &lmRuleRepoStub{rows: map[string]*model.LeadMiningRule{"agent": scenario.rule}}
			rule, err := NewLeadRuleServiceWithRepo(rules).Resolve(t.Context(), LeadRuleTarget{AgentID: 9})
			if scenario.rule != nil && scenario.rule.Enabled {
				if err != nil || rule == nil || !rule.Enabled || rule.ScopeID != 9 {
					t.Fatalf("应选中启用的智能体规则，实际规则 %v，错误 %v", rule, err)
				}
			} else if rule != nil || !errors.Is(err, ErrLeadRuleNotFound) {
				t.Fatalf("规则缺失或停用时应停止，实际规则 %v，错误 %v", rule, err)
			}
		})
	}
}

func TestClassifyLeadStatusIgnoresScore(t *testing.T) {
	if got := classifyLeadStatus(&LeadJudgement{IsLead: true, IntentScore: 50}); got != "new" {
		t.Fatalf("判定为线索即入库，实际=%s", got)
	}
	if got := classifyLeadStatus(&LeadJudgement{IsLead: true, IntentScore: 5}); got != "new" {
		t.Fatalf("分数不再作为入库分水岭，实际=%s", got)
	}
}
