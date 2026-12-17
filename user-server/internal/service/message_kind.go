package service

import (
	"strings"

	"hivemtk-user/internal/model"
)

const syntheticContentExtraKey = "synthetic_content"

var placeholderOnlyContents = map[string]struct{}{
	"[图片]": {}, "[表情]": {}, "[动画表情]": {}, "[语音]": {}, "[视频]": {},
	"[文件]": {}, "[撤回]": {}, "[位置]": {}, "[链接]": {}, "[音乐]": {},
	"[红包]": {}, "[转账]": {}, "[名片]": {}, "[小程序]": {}, "[聊天记录]": {},
	"[拍一拍]": {}, "[视频号]": {}, "[直播]": {}, "[接龙]": {}, "[卡券]": {},
	"[礼物]": {}, "[骰子]": {}, "[石头剪刀布]": {}, "[强提醒]": {}, "[群公告]": {},
	"[系统消息]": {}, "[未知消息]": {},
}

func isPlaceholderOnlyMessage(event *model.MessageEvent) bool {
	if event == nil || event.Channel == model.ChannelWeComCS || event.Channel == model.ChannelWeCom || event.Channel == model.ChannelWeComListener || strings.TrimSpace(event.MediaURL) != "" {
		return false
	}
	_, placeholder := placeholderOnlyContents[strings.TrimSpace(event.Content)]
	if !placeholder || !isNonTextMessage(event) {
		return placeholder
	}
	switch bridge := event.Extra["bridge"].(type) {
	case bool:
		return bridge
	case string:
		return strings.TrimSpace(bridge) != ""
	}
	return false
}

func isNonTextMessage(event *model.MessageEvent) bool {
	if event == nil {
		return false
	}
	if event.Extra[syntheticContentExtraKey] == true {
		return true
	}
	if event.Channel == model.ChannelWeComCS || event.Channel == model.ChannelWeCom || event.Channel == model.ChannelWeComListener {
		return event.MsgType != model.MsgTypeText
	}
	switch InboundHubMsgType(event.MsgType) {
	case model.MsgTypeImage, model.MsgTypeVideo, model.MsgTypeAudio, model.MsgTypeFile:
		return true
	}
	return strings.EqualFold(strings.TrimSpace(event.MsgType), "media")
}
