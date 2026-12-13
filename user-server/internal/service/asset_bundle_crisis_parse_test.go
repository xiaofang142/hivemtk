package service

import (
	"testing"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
)

func TestMerchantCrisisThresholdRoundTrip(t *testing.T) {
	for _, threshold := range []string{"", "0", "2", "3", "4", "5"} {
		t.Run("threshold_"+threshold, func(t *testing.T) {
			bundle, err := BuildBundleFromMerchantForm(dto.MerchantFormSaveRequest{
				AssetID:         "crisis-round-trip",
				Title:           "阈值回显",
				CrisisThreshold: threshold,
				ToneLevel:       "medium",
				CensorshipLevel: "strict",
			})
			if err != nil {
				t.Fatalf("构建商户资产包失败：%v", err)
			}
			parsed := ParseBundleToMerchantForm(bundle)
			if parsed.CrisisThreshold != threshold {
				t.Fatalf("危机感阈值期望 %q，实际 %q", threshold, parsed.CrisisThreshold)
			}
			if parsed.ToneLevel != "medium" || parsed.CensorshipLevel != "strict" {
				t.Fatalf("相邻配置期望语气等级 medium、反审查尺度 strict，实际 %+v", parsed)
			}
		})
	}
}

func TestMerchantCrisisThresholdStaysOnItsLine(t *testing.T) {
	tests := []struct {
		name      string
		content   string
		threshold string
	}{
		{name: "empty_line", content: "- 危机感触发阈值: \n- 语气词等级: medium"},
		{name: "empty_crlf", content: "- 危机感触发阈值:\t \r\n- 语气词等级: medium"},
		{name: "empty_last_line", content: "- 危机感触发阈值:"},
		{name: "empty_last_line_whitespace", content: "- 危机感触发阈值: \t "},
		{name: "empty_before_annotation", content: "- 危机感触发阈值:（达到此分数强制转人工）\n- 语气词等级: medium"},
		{name: "annotation", content: "- 危机感触发阈值: 4（达到此分数强制转人工）\n- 语气词等级: medium", threshold: "4"},
		{name: "chinese_colon", content: "- 危机感触发阈值：\t5\r\n- 语气词等级: medium", threshold: "5"},
		{name: "empty_chinese_colon", content: "- 危机感触发阈值：\t\r\n- 语气词等级: medium"},
		{name: "crlf_annotation", content: "- 危机感触发阈值:\t2 （达到此分数强制转人工）\r\n- 语气词等级: medium", threshold: "2"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			parsed := ParseBundleToMerchantForm(&model.AssetBundle{
				Messages: []model.AssetBundleMessage{{Role: "system", Content: test.content}},
			})
			if parsed.CrisisThreshold != test.threshold {
				t.Fatalf("危机感阈值期望 %q，实际 %q", test.threshold, parsed.CrisisThreshold)
			}
		})
	}
}
