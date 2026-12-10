package service

import (
	"encoding/json"
	"testing"

	"hivemtk-user/internal/model"
)

func TestLeadSemanticTermsExpandsCaseInsensitively(t *testing.T) {
	cases := []struct {
		name    string
		keyword string
		want    []string
	}{
		{"中文键", "需求", []string{"需求", "想买", "采购"}},
		{"英文键大小写混合", "Price", []string{"Price", "价格", "预算"}},
		{"英文键全大写", "PRICE", []string{"PRICE", "报价", "多少钱"}},
		{"英文键反向扩展", "purchase", []string{"purchase", "采购", "下单"}},
		{"未登记关键词只保留自身", "自定义词", []string{"自定义词"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			terms := leadSemanticTerms(tc.keyword)
			for _, want := range tc.want {
				if !containsString(terms, want) {
					t.Fatalf("关键词 %q 的扩展词 %v 缺少 %q", tc.keyword, terms, want)
				}
			}
		})
	}
}

func TestLeadSemanticDetectorMatchesJSONPayload(t *testing.T) {
	payload, err := json.Marshal(leadAnalysisMessagePayload{MessageID: "hub:1", Text: "这个火锅底料怎么卖，预算 500 元"})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name        string
		rule        *model.LeadMiningRule
		wantHit     bool
		wantReason  bool
		wantKeyword string
	}{
		{"大小写英文关键词经同义词命中", &model.LeadMiningRule{SemanticKeywords: model.JSONStrings{"Price"}}, true, false, "Price"},
		{"中文字面命中", &model.LeadMiningRule{SemanticKeywords: model.JSONStrings{"预算"}}, true, false, "预算"},
		{"未配置语义关键词为完整空结论", &model.LeadMiningRule{}, false, true, ""},
		{"关键词与文本无关", &model.LeadMiningRule{SemanticKeywords: model.JSONStrings{"招聘"}}, false, false, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hit := NewLeadSemanticDetector().Detect(DetectionInput{Rule: tc.rule,
				Messages: []DetectionMessage{{MessageID: "hub:1", Role: "user", Content: string(payload)}}})
			if !hit.Complete || hit.Degraded {
				t.Fatalf("本地语义检测必须给出完整结论: %+v", hit)
			}
			if got := len(hit.EvidenceMessageIDs) > 0; got != tc.wantHit {
				t.Fatalf("命中=%t，want %t，payload=%+v", got, tc.wantHit, hit.Payload)
			}
			if tc.wantReason && hit.Reason == "" {
				t.Fatal("未配置关键词必须说明原因")
			}
			if tc.wantKeyword != "" {
				matched, _ := hit.Payload["matched"].([]map[string]any)
				if len(matched) == 0 || matched[0]["keyword"] != tc.wantKeyword {
					t.Fatalf("命中证据必须记录配置关键词 %q: %+v", tc.wantKeyword, matched)
				}
			}
		})
	}
}
