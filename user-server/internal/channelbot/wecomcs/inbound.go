package wecomcs

import (
	"strconv"

	"hivemtk-user/internal/channelbot/core"
	"hivemtk-user/internal/model"
)

func (m SyncMsg) ToInbound(accountID string) *core.InboundMessage {
	if m.Origin != 3 || m.ExternalUserID == "" {
		return nil
	}
	msgType := model.MsgTypeText
	content := m.Text.Content
	switch m.MsgType {
	case "image":
		msgType = model.MsgTypeImage
		if content == "" {
			content = "[图片]"
		}
	case "voice":
		msgType = model.MsgTypeAudio
		content = "[语音]"
	case "video":
		msgType = model.MsgTypeVideo
		content = "[视频]"
	case "file":
		msgType = model.MsgTypeFile
		content = "[文件]"
	case "link":
		msgType = model.MsgTypeLink
		content = "[链接]"
	case "miniprogram":
		msgType = model.MsgTypeCard
		content = "[小程序]"
	case "location":
		msgType = model.MsgTypeLocation
		content = "[位置]"
	case "text":
	default:
		msgType = model.MsgTypeCard
		content = "[未知消息]"
	}
	extra := map[string]any{"open_kfid": m.OpenKfID, "msg_type": m.MsgType}
	if m.Image.MediaID != "" {
		extra["media_id"] = m.Image.MediaID
	}
	return &core.InboundMessage{
		GroupCode:      model.ChannelWeComCS,
		AccountID:      accountID,
		MessageID:      m.MsgID,
		ConversationID: m.ExternalUserID,
		SenderID:       m.ExternalUserID,
		Content:        content,
		MsgType:        msgType,
		IsGroup:        false,
		Timestamp:      m.SendTime,
		Extra:          extra,
	}
}

func (m SyncMsg) EventID() string {
	if m.MsgID == "" {
		return ""
	}
	return model.ChannelWeComCS + "_" + m.MsgID
}

func (m SyncMsg) ConversationKey() string { return m.ExternalUserID }

func (m SyncMsg) String() string {
	return model.ChannelWeComCS + ":" + m.MsgID + "@" + strconv.FormatInt(m.SendTime, 10)
}
