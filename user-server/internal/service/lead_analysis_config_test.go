package service

import "testing"

func TestLeadMiningConfigFromSnapshot_PreservesExplicitAnalysisFields(t *testing.T) {
	snapshot := &LeadMiningConfigSnapshot{
		Version:        "lm-v1",
		Enabled:        true,
		RuleScope:      "account",
		MinIntentScore: 77,
		Model:          "m2",
		Requirement:    "req",
		Keywords:       []string{"采购"},
	}

	config := leadMiningConfigFromSnapshot(snapshot)
	if !config.Enabled || config.Scope != "account" || config.Model != "m2" || len(config.Keywords) != 1 || config.Keywords[0] != "采购" {
		t.Fatalf("明确绑定的分析字段必须进入执行配置：%+v", config)
	}
	if config.MinIntentScore != leadMiningMinimumIntentScore || config.Requirement != "" {
		t.Fatalf("执行配置不得重新引入已下线的阈值或全局要求：%+v", config)
	}
	config.Keywords[0] = "调用方修改"
	if snapshot.Keywords[0] != "采购" {
		t.Fatal("执行配置不得修改冻结快照的关键词")
	}
}

func TestLeadMiningConfigFromSnapshot_NilSnapshotRemainsDisabled(t *testing.T) {
	config := leadMiningConfigFromSnapshot(nil)
	if config == nil || config.Enabled || config.MinIntentScore != leadMiningMinimumIntentScore || config.Scope != "" || config.Model != "" || len(config.Keywords) != 0 {
		t.Fatalf("空快照只能返回未启用的固定默认配置：%+v", config)
	}
}
