package service

import (
	"testing"

	"hivemtk-user/internal/pkg/channelgroup"
)

func TestT04BotChannelsAreInUnifiedDropdownSource(t *testing.T) {
	want := map[string]string{
		channelgroup.CodeTelegram: "Telegram API",
		channelgroup.CodeSageX:    "SageX 采集与桥接",
		channelgroup.CodeWhatsApp: "WhatsApp Cloud API",
		channelgroup.CodeFeishu:   "飞书开放平台",
		channelgroup.CodeWeCom:    "企业微信自建应用",
	}
	got := make(map[string]string, len(channelgroup.InitialSeeds()))
	for _, seed := range channelgroup.InitialSeeds() {
		if _, dup := got[seed.Code]; dup {
			t.Fatalf("渠道分组码重复：%s（下拉会出现两个同名选项）", seed.Code)
		}
		got[seed.Code] = seed.Name
	}
	for code, name := range want {
		if got[code] == "" {
			t.Errorf("机器人渠道 %s 未进入统一目录下拉源，引用处将无法在渠道下拉中关联", code)
			continue
		}
		if got[code] != name {
			t.Errorf("渠道分组 %s 的显示名 = %q，want %q", code, got[code], name)
		}
	}
	for legacy, groupCode := range map[string]string{
		"qq":             channelgroup.CodeSageX,
		"wecom_listener": channelgroup.CodeSageX,
	} {
		if got := channelgroup.LegacyChannelGroupCode(legacy); got != groupCode {
			t.Errorf("旧机器人渠道码 %s 应映射到 %s，实际 %s", legacy, groupCode, got)
		}
	}
}
