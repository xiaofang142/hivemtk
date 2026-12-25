package edition

import "testing"

// 开源版公开支持企业微信、飞书与全部国外渠道，仅隐藏其余国内渠道。
func TestDomesticChannelCodes_CoverHiddenChinaMarketChannels(t *testing.T) {
	hidden := []string{
		"douyin", "xiaohongshu", "kuaishou", "xianyu",
		"weixin", "personal_wx", "qq", "dingtalk",
		"jd", "bilibili", "weibo", "pdd", "taobao",
		"douyin_shop", "kuaishou_shop", "wecom_listener",
	}
	for _, code := range hidden {
		if !IsDomesticGroupCode(code) {
			t.Errorf("%q 应归为隐藏的国内渠道（开源版需过滤）", code)
		}
	}
	visible := []string{
		"wecom", "feishu",
		"tiktok", "telegram", "whatsapp", "shopee", "walmart_us",
		"sms", "email", "card", "web", "web_embed",
	}
	for _, code := range visible {
		if IsDomesticGroupCode(code) {
			t.Errorf("%q 应对开源版可见，不应被过滤", code)
		}
	}
}
