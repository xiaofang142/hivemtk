package service

import (
	"testing"

	"hivemtk-user/internal/model"
)

func TestLeadMiningGateFollowsRuleEnabled(t *testing.T) {
	if gate := leadMiningGateFor(&model.LeadMiningRule{Enabled: true}); !gate.enabled {
		t.Fatalf("启用规则应放行: %+v", gate)
	}
	if gate := leadMiningGateFor(&model.LeadMiningRule{Enabled: false}); gate.enabled {
		t.Fatalf("停用规则不应放行: %+v", gate)
	}
	if gate := leadMiningGateFor(nil); gate.enabled {
		t.Fatalf("缺规则时不启用: %+v", gate)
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
