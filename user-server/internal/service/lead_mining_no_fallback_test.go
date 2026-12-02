package service

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/model"
)

type explicitLeadAgentReader struct {
	agent *model.AIAgent
	err   error
}

func (r *explicitLeadAgentReader) Get(context.Context, uint) (*model.AIAgent, error) {
	return r.agent, r.err
}

func TestLeadMiningConfigResolver_EmptyExplicitFieldsNeverInheritLegacy(t *testing.T) {
	resolver := NewLeadMiningConfigResolverWithDeps(&lmRuleRepoStub{rows: map[string]*model.LeadMiningRule{
		"account": {Scope: "account", ScopeID: 91, Enabled: true},
	}}, &explicitLeadAgentReader{agent: &model.AIAgent{ID: 9, Status: 1, AgentType: "lead_mining"}})
	snapshot, err := resolver.Resolve(context.Background(), LeadRuleTarget{ChannelAccountID: 91}, 9)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Model != "" || snapshot.Requirement != "" || snapshot.MinIntentScore != 50 || len(snapshot.Keywords) != 0 {
		t.Fatalf("显式空字段不得继承旧全局配置：%+v", snapshot)
	}
}

func TestLeadMiningConfigFromSnapshot_OnlyUsesExplicitExecutionFields(t *testing.T) {
	snapshot := &LeadMiningConfigSnapshot{
		Enabled: true, RuleScope: "account", LeadAgentID: 9, Keywords: []string{"明确账号词"},
		Model: "explicit-model", Requirement: "hidden-global-requirement", MinIntentScore: 99,
	}
	config := leadMiningConfigFromSnapshot(snapshot)
	if config.Model != "explicit-model" || len(config.Keywords) != 1 || config.Keywords[0] != "明确账号词" || !config.Enabled {
		t.Fatalf("明确执行配置必须保留：%+v", config)
	}
	if config.Requirement != "" || len(config.Tags) != 0 || len(config.Channels) != 0 || config.MinIntentScore != 50 {
		t.Fatalf("执行配置不得包含已下线的全局参数：%+v", config)
	}
	config.Keywords[0] = "调用方修改"
	if snapshot.Keywords[0] != "明确账号词" {
		t.Fatal("执行配置不得修改冻结快照")
	}
	if empty := leadMiningConfigFromSnapshot(nil); empty.Enabled || len(empty.Keywords) != 0 || empty.Model != "" {
		t.Fatalf("缺快照不得生成启用配置：%+v", empty)
	}
}

func TestLeadMiningConfigResolver_RejectsUnavailableAgentBindings(t *testing.T) {
	for _, scenario := range []struct {
		name   string
		reader LeadMiningAgentReader
		id     uint
	}{
		{name: "missing_binding", reader: &explicitLeadAgentReader{}, id: 0},
		{name: "missing_reader", id: 9},
		{name: "deleted_agent", reader: &explicitLeadAgentReader{}, id: 9},
		{name: "disabled_agent", reader: &explicitLeadAgentReader{agent: &model.AIAgent{ID: 9, AgentType: "lead_mining"}}, id: 9},
		{name: "wrong_agent_type", reader: &explicitLeadAgentReader{agent: &model.AIAgent{ID: 9, Status: 1, AgentType: "sales"}}, id: 9},
		{name: "wrong_agent_id", reader: &explicitLeadAgentReader{agent: &model.AIAgent{ID: 10, Status: 1, AgentType: "lead_mining"}}, id: 9},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			resolver := NewLeadMiningConfigResolverWithDeps(&lmRuleRepoStub{rows: map[string]*model.LeadMiningRule{
				"account": {Scope: "account", Enabled: true},
			}}, scenario.reader)
			snapshot, err := resolver.Resolve(context.Background(), LeadRuleTarget{ChannelAccountID: 91}, scenario.id)
			if snapshot != nil || !errors.Is(err, ErrLeadAgentNotConfigured) {
				t.Fatalf("无效绑定不得启用发掘：snapshot=%+v err=%v", snapshot, err)
			}
		})
	}
}
