package edition

import "testing"

// 深审计 D-15：开源版只开放国外渠道。国内渠道码集合必须覆盖渠道目录里
// 全部大陆市场渠道；漏项会让它们在 opensource 版被当成国外渠道暴露。
func TestDomesticChannelCodes_CoverChinaMarketChannels(t *testing.T) {
	domestic := []string{
		"douyin", "xiaohongshu", "kuaishou", "xianyu",
		"wecom", "weixin", "personal_wx", "qq", "feishu", "dingtalk",
		"jd", "bilibili", "weibo", "pdd", "taobao",
		"douyin_shop", "kuaishou_shop",
	}
	for _, code := range domestic {
		if !IsDomesticChannel(code) {
			t.Errorf("%q 应归为国内渠道（开源版需过滤）", code)
		}
	}
	foreign := []string{
		"tiktok", "telegram", "whatsapp", "shopee", "walmart_us",
		"sms", "email", "card", "web", "web_embed",
	}
	for _, code := range foreign {
		if IsDomesticChannel(code) {
			t.Errorf("%q 不是国内渠道，不应被开源版过滤", code)
		}
	}
}
