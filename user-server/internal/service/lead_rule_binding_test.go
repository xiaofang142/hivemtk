package service

import (
	"errors"
	"testing"

	"hivemtk-user/internal/model"
)

func TestLeadRuleBinding_DisabledRuleBlocksBothResolvers(t *testing.T) {
	for _, scenario := range []struct {
		name     string
		fallback string
	}{
		{"account_enabled", "account"},
		{"channel_enabled", "channel"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			rules := &lmRuleRepoStub{rows: map[string]*model.LeadMiningRule{
				"agent":           {Scope: "agent", ScopeID: 9, Enabled: false},
				scenario.fallback: {Scope: scenario.fallback, Enabled: true},
			}}
			target := LeadRuleTarget{AgentID: 9, ChannelAccountID: 91, ChannelID: 3}
			rule, err := NewLeadRuleServiceWithRepo(rules).Resolve(t.Context(), target)
			if rule != nil || !errors.Is(err, ErrLeadRuleNotFound) {
				t.Errorf("绑定的智能体规则关闭后应阻止规则回退，实际规则 %v，错误 %v", rule, err)
			}
			reader := &explicitLeadAgentReader{agent: &model.AIAgent{ID: 9, Status: 1, AgentType: string(model.AgentTypeLeadMining)}}
			resolver := NewLeadMiningConfigResolverWithDeps(rules, reader)
			snapshot, err := resolver.Resolve(t.Context(), target, reader.agent.ID)
			if snapshot != nil || !errors.Is(err, ErrLeadRuleNotFound) {
				t.Errorf("绑定的智能体规则关闭后应阻止生成配置快照，实际快照 %v，错误 %v", snapshot, err)
			}
		})
	}
}

func TestLeadRuleBinding_PreservesLegacyPriority(t *testing.T) {
	for _, scenario := range []struct {
		name           string
		agentID        uint
		agentRule      *model.LeadMiningRule
		accountEnabled bool
		wantScope      string
	}{
		{"unbound_account", 0, &model.LeadMiningRule{Scope: "agent", ScopeID: 9}, true, "account"},
		{"unbound_channel", 0, nil, false, "channel"},
		{"missing_agent_rule", 9, nil, true, "account"},
		{"enabled_agent_rule", 9, &model.LeadMiningRule{Scope: "agent", ScopeID: 9, Enabled: true}, true, "agent"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			rules := &lmRuleRepoStub{rows: map[string]*model.LeadMiningRule{
				"agent":   scenario.agentRule,
				"account": {Scope: "account", ScopeID: 91, Enabled: scenario.accountEnabled},
				"channel": {Scope: "channel", ScopeID: 3, Enabled: true},
			}}
			target := LeadRuleTarget{AgentID: scenario.agentID, ChannelAccountID: 91, ChannelID: 3}
			rule, err := NewLeadRuleServiceWithRepo(rules).Resolve(t.Context(), target)
			if err != nil || rule == nil || rule.Scope != scenario.wantScope || !rule.Enabled {
				t.Fatalf("期望使用启用的 %s 规则，实际规则 %v，错误 %v", scenario.wantScope, rule, err)
			}
		})
	}
}
