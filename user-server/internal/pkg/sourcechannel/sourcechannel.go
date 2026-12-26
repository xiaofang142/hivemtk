package sourcechannel

import (
	"sort"
	"strings"

	"hivemtk-user/internal/pkg/channelgroup"
)

const (
	PersonalWechat = "personal_wx"
	Wechat         = "wechat"
	Web            = "web"
	WebEmbed       = "web_embed"
)

var rawAliases = map[string]string{
	"xhs":                     "xiaohongshu",
	"xhs_web":                 "xiaohongshu",
	"xiaohongshu_web":         "xiaohongshu",
	"douyin_web":              "douyin",
	"kuaishou_web":            "kuaishou",
	"ks":                      "kuaishou",
	"xianyu_web":              "xianyu",
	"tiktok_web":              "tiktok",
	"jd_web":                  "jd",
	"jingdong":                "jd",
	"jd_chat":                 "jd",
	"bili":                    "bilibili",
	"bilibili_web":            "bilibili",
	"wb":                      "weibo",
	"weibo_web":               "weibo",
	"wx_personal":             "personal_wx",
	"wechat_personal":         "personal_wx",
	"personal_wechat":         "personal_wx",
	"pinduoduo":               "pdd",
	"pdd_web":                 "pdd",
	"taobao_web":              "taobao",
	"tmall":                   "taobao",
	"qianniu":                 "taobao",
	"jinritemai":              "douyin_shop",
	"feige":                   "douyin_shop",
	"douyin_shop_web":         "douyin_shop",
	"kwaixiaodian":            "kuaishou_shop",
	"kuaishou_shop_web":       "kuaishou_shop",
	"kuaishouxiao":            "kuaishou_shop",
	"shopee_web":              "shopee",
	"shopee_seller":           "shopee",
	"walmart":                 "walmart_us",
	"walmart_web":             "walmart_us",
	"tg":                      "telegram",
	"dt":                      "dingtalk",
	"wa":                      "whatsapp",
	"qqbot":                   "qq",
	"wechatwork":              "wecom",
	"webembed":                "web_embed",
	"lark":                    "feishu",
	"qywx":                    "wecom",
	"wechat_work":             "wecom",
	"work_weixin":             "wecom",
	"wecom_cs":                "wecom",
	"wework":                  "wecom",
	"weixin":                  "wechat",
	"individual_wechat":       "wechat",
	"wechat_official_account": "wechat_official",
	"抖音":                      "douyin",
	"抖音小店":                    "douyin_shop",
	"抖店":                      "douyin_shop",
	"抖店飞鸽":                    "douyin_shop",
	"小红书":                     "xiaohongshu",
	"个人微信":                    "personal_wx",
	"微信":                      "wechat",
	"微信公众号":                   "wechat",
	"企业微信":                    "wecom",
	"企微":                      "wecom",
	"企业微信客服":                  "wecomcs",
	"微信客服":                    "wecomcs",
	"飞书":                      "feishu",
	"钉钉":                      "dingtalk",
	"短信":                      "sms",
	"邮件":                      "email",
	"网页":                      "web",
	"网页客服":                    "web",
	"网页会话":                    "web_embed",
	"快手":                      "kuaishou",
	"闲鱼":                      "xianyu",
	"京东":                      "jd",
	"b站":                      "bilibili",
	"微博":                      "weibo",
	"拼多多":                     "pdd",
	"淘宝":                      "taobao",
	"天猫":                      "taobao",
	"淘宝/天猫":                   "taobao",
	"快手小店":                    "kuaishou_shop",
	"通用回调":                    "custom",
	"卡片":                      "card",
	"卡片消息":                    "card",
}

var canonicalRawChannels = []string{
	"douyin", "xiaohongshu", "kuaishou", "xianyu", "tiktok", "jd", "bilibili", "weibo",
	"personal_wx", "qq", "pdd", "taobao", "douyin_shop", "kuaishou_shop", "shopee", "walmart_us",
	"wecom", "wecomcs", "wecom_listener", "feishu", "telegram", "whatsapp", "dingtalk",
	"slack", "onebot", "wecombot", "wechat", "wechat_official", "custom", "web", "web_embed",
	"sms", "email", "card",
}

func Normalize(raw string) string {
	normalized := strings.ToLower(strings.TrimSpace(raw))
	if normalized == "" {
		return ""
	}
	if alias, ok := rawAliases[normalized]; ok {
		return alias
	}
	return normalized
}

var sourceChannelGroupCodes = map[string]string{
	"douyin":          channelgroup.CodeSageX,
	"xiaohongshu":     channelgroup.CodeSageX,
	"kuaishou":        channelgroup.CodeSageX,
	"xianyu":          channelgroup.CodeSageX,
	"tiktok":          channelgroup.CodeSageX,
	"jd":              channelgroup.CodeSageX,
	"bilibili":        channelgroup.CodeSageX,
	"weibo":           channelgroup.CodeSageX,
	"personal_wx":     channelgroup.CodeSageX,
	"qq":              channelgroup.CodeSageX,
	"pdd":             channelgroup.CodeSageX,
	"taobao":          channelgroup.CodeSageX,
	"douyin_shop":     channelgroup.CodeSageX,
	"kuaishou_shop":   channelgroup.CodeSageX,
	"shopee":          channelgroup.CodeSageX,
	"walmart_us":      channelgroup.CodeSageX,
	"wecom_listener":  channelgroup.CodeSageX,
	"wecom":           channelgroup.CodeWeCom,
	"wecomcs":         channelgroup.CodeWeComCS,
	"feishu":          channelgroup.CodeFeishu,
	"telegram":        channelgroup.CodeTelegram,
	"whatsapp":        channelgroup.CodeWhatsApp,
	"dingtalk":        channelgroup.CodeDingTalk,
	"slack":           channelgroup.CodeSlack,
	"onebot":          channelgroup.CodeOneBot,
	"wecombot":        channelgroup.CodeWeComBot,
	"wechat":          channelgroup.CodeWechatOfficial,
	"wechat_official": channelgroup.CodeWechatOfficial,
	"custom":          channelgroup.CodeCustom,
	"web":             channelgroup.CodeWeb,
	"web_embed":       channelgroup.CodeWeb,
	"sms":             channelgroup.CodeSMS,
	"email":           channelgroup.CodeEmail,
	"card":            channelgroup.CodeCard,
}

func GroupCode(raw string) string {
	normalized := Normalize(raw)
	if normalized == "" {
		return ""
	}
	if mapped, ok := sourceChannelGroupCodes[normalized]; ok {
		return mapped
	}
	if channelgroup.KnownGroupCode(normalized) {
		return normalized
	}
	return normalized
}

func IsKnown(raw string) bool {
	normalized := Normalize(raw)
	if normalized == "" {
		return false
	}
	_, ok := sourceChannelGroupCodes[normalized]
	if ok {
		return true
	}
	return channelgroup.KnownGroupCode(normalized)
}

func Equal(left, right string) bool {
	normalizedLeft := Normalize(left)
	normalizedRight := Normalize(right)
	return normalizedLeft != "" && normalizedLeft == normalizedRight
}

func GroupMatches(left, right string) bool {
	normalizedLeft := Normalize(left)
	normalizedRight := Normalize(right)
	if normalizedLeft == "" || normalizedRight == "" {
		return false
	}
	return GroupCode(normalizedLeft) == GroupCode(normalizedRight)
}

func IsPersonalWechat(raw string) bool {
	return Normalize(raw) == PersonalWechat
}

func IsWebVisitor(raw string) bool {
	normalized := Normalize(raw)
	return normalized == Web || normalized == WebEmbed
}

func GroupMembers(raw string) []string {
	group := GroupCode(raw)
	if group == "" {
		return nil
	}
	members := make(map[string]struct{})
	add := func(value string) {
		value = strings.ToLower(strings.TrimSpace(value))
		if value != "" {
			members[value] = struct{}{}
		}
	}
	add(raw)
	add(Normalize(raw))
	for alias := range rawAliases {
		if GroupCode(alias) == group {
			add(alias)
		}
	}
	for _, channel := range canonicalRawChannels {
		if GroupCode(channel) == group {
			add(channel)
		}
	}
	if channelgroup.KnownGroupCode(group) {
		add(group)
	}
	result := make([]string, 0, len(members))
	for member := range members {
		result = append(result, member)
	}
	sort.Strings(result)
	return result
}
