package main

import (
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
)

func seedGroupCode(platform string) string {
	switch platform {
	case model.PlatformDouyin, model.PlatformKuaishou, model.PlatformXiaohongshu, model.PlatformXianyu, model.PlatformTiktok:
		return channelgroup.CodeSageX
	case model.PlatformWeChat:
		return channelgroup.CodeWechatOfficial
	case model.PlatformWeb, model.PlatformWebEmbed:
		return channelgroup.CodeWeb
	}
	normalized := channelgroup.Normalize(platform)
	if channelgroup.KnownGroupCode(normalized) {
		return normalized
	}
	return channelgroup.CodeCustom
}
