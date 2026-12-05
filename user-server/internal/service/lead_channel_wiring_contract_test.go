package service

import (
	"testing"

	"hivemtk-user/internal/model"
)

var leadWiringRegistryFixture = []struct {
	name string
	mine bool
}{
	{"douyin", true}, {"xiaohongshu", true}, {"tiktok", true}, {"kuaishou", true},
	{"xianyu", true}, {"personal_wx", true}, {"telegram", true}, {"feishu", true},
	{"wecom", false},
}

func TestLeadChannelWiringMatrix_RegistryProjection(t *testing.T) {
	fixtureNames := make([]string, 0, len(leadWiringRegistryFixture))
	for _, spec := range leadWiringRegistryFixture {
		if spec.mine {
			fixtureNames = append(fixtureNames, spec.name)
		}
	}
	SetLeadMiningChannels(fixtureNames)
	projected := map[string]bool{}
	for _, name := range LeadMiningChannels() {
		projected[name] = true
	}
	if len(projected) == 0 {
		t.Fatal("发掘资格投影为空：注册渠道未接入发掘链")
	}
	for _, spec := range leadWiringRegistryFixture {
		if !spec.mine {
			continue
		}
		if !projected[spec.name] {
			t.Errorf("渠道 %s 在注册表声明发掘能力，但未投影到资格集合，接线断裂", spec.name)
		}
	}
}

func TestLeadChannelWiringContract_DispatchCases(t *testing.T) {
	cases := []struct {
		name       string
		direction  string
		isAI       bool
		senderType string
		duplicate  bool
		wantMine   bool
	}{
		{"客户真实入站", "inbound", false, "customer", false, true},
		{"AI 回声", "outbound", true, "agent", false, false},
		{"系统通知", "inbound", false, "system", false, false},
		{"重复事件", "inbound", false, "customer", true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hub := &model.MessageHub{Direction: tc.direction, IsAIReply: tc.isAI, SenderName: tc.senderType}
			got := leadChannelWiringAllowsMining(hub, tc.senderType, tc.duplicate)
			if got != tc.wantMine {
				t.Fatalf("%s: 期望发掘触发=%v，实际=%v", tc.name, tc.wantMine, got)
			}
		})
	}
}
