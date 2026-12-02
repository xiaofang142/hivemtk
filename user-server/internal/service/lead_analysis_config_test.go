package service

import "testing"

func TestApplyLeadMiningSnapshotToConfigOverlaysAnalysisFields(t *testing.T) {
	snapshot := &LeadMiningConfigSnapshot{
		Version:        "lm-v1",
		Enabled:        true,
		MinIntentScore: 77,
		Model:          "m2",
		Requirement:    "req",
		Keywords:       []string{"采购"},
	}

	config := applyLeadMiningSnapshotToConfig(nil, snapshot)
	if config.MinIntentScore != 77 || config.Model != "m2" || config.Requirement != "req" || len(config.Keywords) != 1 {
		t.Fatalf("快照字段未覆盖到配置：%+v", config)
	}
}

func TestApplyLeadMiningSnapshotToConfigReturnsConfigForNilSnapshot(t *testing.T) {
	if config := applyLeadMiningSnapshotToConfig(nil, nil); config == nil {
		t.Fatal("空快照下返回了空配置")
	}
}
