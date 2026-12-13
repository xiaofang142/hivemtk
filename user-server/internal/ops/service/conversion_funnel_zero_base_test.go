package service

import "testing"

func TestConversionFunnel_ZeroUpstreamStageYieldsNoBogusRate(t *testing.T) {
	stages := []FunnelStage{
		{Stage: "visit", Name: "访问", Count: 0},
		{Stage: "clue", Name: "线索", Count: 21},
		{Stage: "intent", Name: "意向", Count: 584},
		{Stage: "session", Name: "会话", Count: 224},
		{Stage: "opportunity", Name: "商机", Count: 21},
	}
	applyFunnelStageRates(stages)

	if stages[0].Rate != 100 {
		t.Fatalf("首段 rate 应为 100，实际 %v", stages[0].Rate)
	}
	for i := 1; i < len(stages); i++ {
		if stages[i-1].Count == 0 && stages[i].Rate != 0 {
			t.Fatalf("上游 %s 为 0 时 %s 的 rate 必须为 0（不可计算），实际 %v",
				stages[i-1].Stage, stages[i].Stage, stages[i].Rate)
		}
		if stages[i].Rate > 1000 {
			t.Fatalf("%s 的 rate=%v 明显超出合理范围，说明分母旁路问题复现", stages[i].Stage, stages[i].Rate)
		}
	}

	normal := []FunnelStage{
		{Stage: "visit", Name: "访问", Count: 10},
		{Stage: "clue", Name: "线索", Count: 40},
	}
	applyFunnelStageRates(normal)
	if normal[1].Rate != 400 {
		t.Fatalf("10→40 应得 rate=400（既有口径），实际 %v", normal[1].Rate)
	}
	if normal[1].DropRate != 0 {
		t.Fatalf("rate>100 时 drop_rate 应置 0，实际 %v", normal[1].DropRate)
	}
}
