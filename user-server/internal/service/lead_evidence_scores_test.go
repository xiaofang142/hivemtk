package service

import (
	"reflect"
	"testing"

	"hivemtk-user/internal/model"
)

func TestComputeLeadEvidenceScoresDeterministicAndBounded(t *testing.T) {
	rule := &model.LeadMiningRule{Keywords: model.JSONStrings{"采购", "报价"}, SemanticKeywords: model.JSONStrings{"需求"}}
	messages := []DetectionMessage{
		{MessageID: "m1", Content: "我们急需采购一批设备，请尽快报价"},
		{MessageID: "m2", Content: "预算大概多少？"},
	}
	hits := []model.LeadMiningHit{
		{Type: "keyword", Complete: true, Payload: model.JSONPayload{"match_count": 2}},
		{Type: "semantic", Complete: true, Payload: model.JSONPayload{"match_count": 1}},
		{Type: "llm", Complete: true, Payload: model.JSONPayload{"score": 70}},
	}
	first := computeLeadEvidenceScores(rule, messages, hits)
	second := computeLeadEvidenceScores(rule, messages, hits)
	if !reflect.DeepEqual(first, second) {
		t.Fatal("同一证据必须得到可复现的子分")
	}
	for name, value := range map[string]int{"fit": first.Fit, "intent": first.Intent, "urgency": first.Urgency} {
		if value < 0 || value > 100 {
			t.Fatalf("%s 子分越界: %d", name, value)
		}
	}
	if first.Intent < 70 || first.Fit <= 40 || first.Urgency == 0 || len(first.Sources) < 3 {
		t.Fatalf("三路证据必须进入子分与来源: %+v", first)
	}
	if sorted := mergeTags(first.Sources, nil); !reflect.DeepEqual(sorted, first.Sources) {
		t.Fatalf("来源必须确定排序: %v", first.Sources)
	}
}

func TestMergeLeadEvidenceScoresKeepsStrongestSide(t *testing.T) {
	merged := mergeLeadEvidenceScores(
		&LeadEvidenceScores{Fit: 20, Intent: 80, Urgency: 0, Sources: []string{"llm:score=80"}},
		&LeadEvidenceScores{Fit: 60, Intent: 30, Urgency: 45, Sources: []string{"keyword:matches=2"}},
	)
	if merged.Fit != 60 || merged.Intent != 80 || merged.Urgency != 45 || len(merged.Sources) != 2 {
		t.Fatalf("归并子分必须逐维取强并保留来源: %+v", merged)
	}
	if nilSide := mergeLeadEvidenceScores(nil, merged); !reflect.DeepEqual(nilSide, merged) {
		t.Fatalf("单侧为空时必须保留另一侧: %+v", nilSide)
	}
}
