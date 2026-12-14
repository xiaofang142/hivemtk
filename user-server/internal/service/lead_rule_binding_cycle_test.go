//go:build integration

package service

import (
	"errors"
	"testing"

	"hivemtk-user/internal/model"
)

func TestLeadRuleBinding_DisabledRuleStopsNewCycles(t *testing.T) {
	mining, judge, database, ctx := cycleServiceFixture(t)
	rules := mining.ruleService.repo.(*lmRuleRepoStub).rows
	rules["agent"] = &model.LeadMiningRule{Scope: "agent", ScopeID: 9, Enabled: false}
	rules["channel"] = &model.LeadMiningRule{Scope: "channel", ScopeID: 3, Enabled: true}
	for _, id := range []uint{1, 2} {
		message := cycleServiceMessage(t, database, ctx, id, true)
		if err := mining.processCycle(ctx, message); err != nil && !errors.Is(err, ErrLeadRuleNotFound) {
			t.Fatalf("停用期间应跳过发掘，实际错误 %v", err)
		}
	}
	var receipts int64
	if err := database.WithContext(ctx).Model(&model.LeadAnalysisReceipt{}).Count(&receipts).Error; err != nil {
		t.Fatalf("回读分析收据失败 %v", err)
	}
	if receipts != 0 || len(judge.contexts) != 0 {
		t.Fatalf("绑定规则关闭后不应新增收据或判定，实际收据 %d，判定 %d", receipts, len(judge.contexts))
	}
	rules["agent"].Enabled = true
	for _, id := range []uint{3, 4} {
		if err := mining.processCycle(ctx, cycleServiceMessage(t, database, ctx, id, true)); err != nil {
			t.Fatalf("重新启用规则后发掘失败 %v", err)
		}
	}
	if len(judge.contexts) != 1 || judge.contexts[0].AgentSnapshot == nil || judge.contexts[0].AgentSnapshot.RuleScope != "agent" {
		t.Fatalf("重新启用后应按智能体规则判定一次，实际判定 %d 次", len(judge.contexts))
	}
}
