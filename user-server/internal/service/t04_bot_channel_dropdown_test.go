package service

import (
	"testing"
)

func TestT04BotChannelsAreInUnifiedDropdownSource(t *testing.T) {
	want := map[string]string{
		"telegram":       "Telegram",
		"qq":             "QQ",
		"whatsapp":       "WhatsApp",
		"feishu":         "飞书",
		"wecom":          "企业微信自建应用",
		"wecom_listener": "企业微信",
	}
	got := make(map[string]string, len(PresetChannelCodes))
	for _, c := range PresetChannelCodes {
		if _, dup := got[c.Code]; dup {
			t.Fatalf("预设渠道码重复：%s（下拉会出现两个同名选项）", c.Code)
		}
		got[c.Code] = c.Name
	}
	for code, name := range want {
		if got[code] == "" {
			t.Errorf("机器人渠道 %s 未进入统一目录下拉源 PresetChannelCodes，引用处将无法用 ChannelSelect 关联", code)
			continue
		}
		if got[code] != name {
			t.Errorf("渠道 %s 的显示名 = %q，want %q（下拉文案与业务称呼要一致）", code, got[code], name)
		}
	}
}
