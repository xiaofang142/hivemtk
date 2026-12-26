package migrations

import (
	"strings"

	"hivemtk-user/internal/pkg/channelgroup"
)

var migrationLegacyChannelGroupCodes = map[string]string{
	"douyin":          channelgroup.CodeSageX,
	"douyin_shop":     channelgroup.CodeSageX,
	"douyin_web":      channelgroup.CodeSageX,
	"xiaohongshu":     channelgroup.CodeSageX,
	"xhs":             channelgroup.CodeSageX,
	"xhs_web":         channelgroup.CodeSageX,
	"kuaishou":        channelgroup.CodeSageX,
	"kuaishou_web":    channelgroup.CodeSageX,
	"kuaishou_shop":   channelgroup.CodeSageX,
	"xianyu":          channelgroup.CodeSageX,
	"xianyu_web":      channelgroup.CodeSageX,
	"tiktok":          channelgroup.CodeSageX,
	"tiktok_web":      channelgroup.CodeSageX,
	"jd":              channelgroup.CodeSageX,
	"jd_web":          channelgroup.CodeSageX,
	"bilibili":        channelgroup.CodeSageX,
	"bilibili_web":    channelgroup.CodeSageX,
	"bili":            channelgroup.CodeSageX,
	"weibo":           channelgroup.CodeSageX,
	"weibo_web":       channelgroup.CodeSageX,
	"wb":              channelgroup.CodeSageX,
	"personal_wx":     channelgroup.CodeSageX,
	"wx_personal":     channelgroup.CodeSageX,
	"wechat_personal": channelgroup.CodeSageX,
	"qq":              channelgroup.CodeSageX,
	"pdd":             channelgroup.CodeSageX,
	"pdd_web":         channelgroup.CodeSageX,
	"pinduoduo":       channelgroup.CodeSageX,
	"taobao":          channelgroup.CodeSageX,
	"taobao_web":      channelgroup.CodeSageX,
	"tmall":           channelgroup.CodeSageX,
	"qianniu":         channelgroup.CodeSageX,
	"shopee":          channelgroup.CodeSageX,
	"shopee_web":      channelgroup.CodeSageX,
	"shopee_seller":   channelgroup.CodeSageX,
	"walmart_us":      channelgroup.CodeSageX,
	"walmart":         channelgroup.CodeSageX,
	"walmart_web":     channelgroup.CodeSageX,
	"wecom_listener":  channelgroup.CodeSageX,
	"telegram":        channelgroup.CodeTelegram,
	"tg":              channelgroup.CodeTelegram,
	"whatsapp":        channelgroup.CodeWhatsApp,
	"wecom":           channelgroup.CodeWeCom,
	"wecomcs":         channelgroup.CodeWeComCS,
	"wecom_cs":        channelgroup.CodeWeCom,
	"work_weixin":     channelgroup.CodeWeCom,
	"wechat_work":     channelgroup.CodeWeCom,
	"qywx":            channelgroup.CodeWeCom,
	"feishu":          channelgroup.CodeFeishu,
	"lark":            channelgroup.CodeFeishu,
	"dingtalk":        channelgroup.CodeDingTalk,
	"slack":           channelgroup.CodeSlack,
	"onebot":          channelgroup.CodeOneBot,
	"wecombot":        channelgroup.CodeWeComBot,
	"wechat":          channelgroup.CodeWechatOfficial,
	"weixin":          channelgroup.CodeWechatOfficial,
	"custom":          channelgroup.CodeCustom,
	"web":             channelgroup.CodeWeb,
	"web_embed":       channelgroup.CodeWeb,
	"sms":             channelgroup.CodeSMS,
	"email":           channelgroup.CodeEmail,
	"card":            channelgroup.CodeCard,
}

func resolveMigrationLegacyGroupCode(code string) (string, bool) {
	normalized := strings.ToLower(strings.TrimSpace(strings.Trim(strings.TrimSpace(code), "\"'")))
	if channelgroup.KnownGroupCode(normalized) {
		return normalized, true
	}
	mapped, ok := migrationLegacyChannelGroupCodes[normalized]
	return mapped, ok
}

func migrationLegacyGroupCode(code string) string {
	if mapped, ok := resolveMigrationLegacyGroupCode(code); ok {
		return mapped
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(code)), "sagex") {
		return channelgroup.CodeSageX
	}
	return channelgroup.CodeCustom
}
