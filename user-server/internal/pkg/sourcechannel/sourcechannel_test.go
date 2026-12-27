package sourcechannel

import (
	"slices"
	"testing"
)

func TestNormalizeSourceChannel(t *testing.T) {
	cases := map[string]string{
		"":                     "",
		"  DOUYIN  ":           "douyin",
		"xhs":                  "xiaohongshu",
		"xiaohongshu_web":      "xiaohongshu",
		"personal_wechat":      "personal_wx",
		"wx_personal":          "personal_wx",
		"wecom_cs":             "wecom",
		"weixin":               "wechat",
		"wechat_official":      "wechat_official",
		"wecomcs":              "wecomcs",
		"wecom_listener":       "wecom_listener",
		"web_embed":            "web_embed",
		"TG":                   "telegram",
		"WeCom":                "wecom",
		"lark":                 "feishu",
		"wa":                   "whatsapp",
		"ks":                   "kuaishou",
		"pdd_web":              "pdd",
		"pinduoduo":            "pdd",
		"webembed":             "web_embed",
		"XHS_WEB":              "xiaohongshu",
		"抖音":                   "douyin",
		"小红书":                  "xiaohongshu",
		"企业微信客服":               "wecomcs",
		"custom":               "custom",
		"line_channel_unknown": "line_channel_unknown",
	}
	for input, want := range cases {
		if got := Normalize(input); got != want {
			t.Errorf("Normalize(%q)=%q want %q", input, got, want)
		}
		if got := Normalize(want); got != want {
			t.Errorf("Normalize idempotent(%q)=%q want %q", want, got, want)
		}
	}
}

func TestSourceChannelGroup(t *testing.T) {
	cases := map[string]string{
		"":                     "",
		"douyin":               "sagex",
		"douyin_web":           "sagex",
		"xiaohongshu":          "sagex",
		"xhs":                  "sagex",
		"personal_wx":          "sagex",
		"wx_personal":          "sagex",
		"qq":                   "sagex",
		"kuaishou":             "sagex",
		"wecom_listener":       "sagex",
		"wechat":               "wechat_official",
		"weixin":               "wechat_official",
		"wechat_official":      "wechat_official",
		"wecom":                "wecom",
		"wecom_cs":             "wecom",
		"qywx":                 "wecom",
		"wecomcs":              "wecomcs",
		"telegram":             "telegram",
		"tg":                   "telegram",
		"whatsapp":             "whatsapp",
		"feishu":               "feishu",
		"lark":                 "feishu",
		"dingtalk":             "dingtalk",
		"custom":               "custom",
		"web":                  "web",
		"web_embed":            "web",
		"telegram_unknown":     "",
		"line_channel_unknown": "",
	}
	for input, want := range cases {
		if got := GroupCode(input); got != want {
			t.Errorf("GroupCode(%q)=%q want %q", input, got, want)
		}
	}
}

func TestSourceChannelEqualAndGroupMatches(t *testing.T) {
	if !GroupMatches("douyin", "sagex") || !GroupMatches("xhs", "xiaohongshu") || !GroupMatches("weixin", "wechat_official") || !GroupMatches("wecom_cs", "wecom") {
		t.Fatal("known aliases must match their canonical group")
	}
	if !GroupMatches("douyin", "qq") || !GroupMatches("personal_wx", "qq") {
		t.Fatal("channels in the same group must match on group comparison")
	}
	if Equal("douyin", "qq") || Equal("personal_wx", "qq") || Equal("douyin", "sagex") {
		t.Fatal("different raw channels must not match on exact source comparison")
	}
	if !Equal("xhs", "xiaohongshu") || !Equal("weixin", "wechat") || !Equal("wecom_cs", "wecom") {
		t.Fatal("source aliases must match after exact normalization")
	}
	if GroupMatches("douyin", "wechat") || GroupMatches("custom", "sagex") || GroupMatches("", "custom") || GroupMatches("", "") || Equal("", "") {
		t.Fatal("distinct groups or empty values must not match")
	}
	if GroupMatches("line_channel_unknown", "line_channel_unknown") || GroupMatches("line_channel_unknown", "telegram_unknown") {
		t.Fatal("unknown channels must fail closed and never match")
	}
	if !IsPersonalWechat("wx_personal") || IsPersonalWechat("wechat") {
		t.Fatal("personal wechat classification mismatch")
	}
	if !IsWebVisitor("web_embed") || !IsWebVisitor("web") || IsWebVisitor("wechat") {
		t.Fatal("web visitor classification mismatch")
	}
}

func TestSourceChannelGroupMembers(t *testing.T) {
	sagex := GroupMembers("douyin")
	for _, member := range []string{"douyin", "xiaohongshu", "xhs", "personal_wx", "wx_personal", "qq", "weixin", "wechat", "wecom_cs", "sagex"} {
		if member == "weixin" || member == "wechat" || member == "wecom_cs" {
			if slices.Contains(sagex, member) {
				t.Errorf("sagex members must not contain %q: %v", member, sagex)
			}
			continue
		}
		if !slices.Contains(sagex, member) {
			t.Errorf("sagex members missing %q: %v", member, sagex)
		}
	}
	wechatOfficial := GroupMembers("wechat")
	for _, member := range []string{"wechat", "weixin", "wechat_official"} {
		if !slices.Contains(wechatOfficial, member) {
			t.Errorf("wechat_official members missing %q: %v", member, wechatOfficial)
		}
	}
	if slices.Contains(wechatOfficial, "wecom") || slices.Contains(wechatOfficial, "wecom_cs") {
		t.Errorf("wechat_official members must not include wecom aliases: %v", wechatOfficial)
	}
	if got := GroupMembers("custom"); !slices.Contains(got, "custom") || slices.Contains(got, "sagex") || slices.Contains(got, "wechat") {
		t.Errorf("custom members=%v", got)
	}
	if got := GroupMembers(""); got != nil {
		t.Errorf("empty members=%v want nil", got)
	}
	if got := GroupMembers("line_channel_unknown"); len(got) != 0 {
		t.Errorf("unknown members=%v want empty", got)
	}
}
