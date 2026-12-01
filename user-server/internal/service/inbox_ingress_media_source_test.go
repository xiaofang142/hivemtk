package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestInboxIngress_OfficialMediaPersistsBeforeDownload(t *testing.T) {
	cases := []struct {
		channel  string
		msgType  string
		wantType string
		content  string
		refKey   string
	}{
		{channel: "dingtalk", msgType: "image", wantType: "image", content: "[图片]", refKey: "media_download_code"},
		{channel: "wechat", msgType: "voice", wantType: "audio", content: "[语音]", refKey: "media_id"},
		{channel: "telegram", msgType: "file", wantType: "file", content: "[文件]", refKey: "file_id"},
		{channel: "qq", msgType: "image", wantType: "image", content: "[图片]", refKey: "attachment_url"},
		{channel: "feishu", msgType: "video", wantType: "video", content: "[视频]", refKey: "file_key"},
		{channel: "whatsapp", msgType: "sticker", wantType: "image", content: "[表情]", refKey: "media_id"},
		{channel: "whatsapp", msgType: "document", wantType: "file", content: "[文件]", refKey: "media_id"},
	}
	for _, tc := range cases {
		t.Run(tc.channel, func(t *testing.T) {
			db := testutil.NewTestDBOrSkip(t, &model.MessageHub{})
			svc := NewInboxIngressService()
			trigger := &fakeAITrigger{}
			svc.SetAITrigger(trigger)
			event := &model.MessageEvent{
				Channel: tc.channel, SenderID: "official-media-peer", SenderType: "customer",
				EventID: "official-media-" + tc.channel, ConversationID: "official-media-" + tc.channel,
				Content: tc.content, MsgType: tc.msgType,
				Extra: model.JSONMap{"account_id": "13", tc.refKey: "pending-download-reference"},
			}
			result, err := svc.HandleIngressMessage(context.Background(), event)
			if err != nil || result == nil || !result.Accepted || result.QueuedForAI {
				t.Fatalf("官方媒体应接受并仅落库：结果 %+v，错误 %v", result, err)
			}
			var row model.MessageHub
			if err := db.Where("msg_id = ?", event.EventID).First(&row).Error; err != nil {
				t.Fatalf("媒体下载前必须保留记录：%v", err)
			}
			if row.MsgType != tc.wantType || row.Extra[tc.refKey] != "pending-download-reference" || row.MediaURL != "" {
				t.Fatalf("媒体类型应为 %q 且保留下载引用：实际类型 %q，引用 %#v，地址 %q", tc.wantType, row.MsgType, row.Extra[tc.refKey], row.MediaURL)
			}
			if trigger.called != 0 || row.Status != "received" || row.Direction != "inbound" {
				t.Fatalf("媒体消息不得触发 AI：触发次数 %d，状态 %q，方向 %q", trigger.called, row.Status, row.Direction)
			}
		})
	}
}

func TestInboxIngress_BridgeMediaPlaceholderRemainsFiltered(t *testing.T) {
	db := testutil.NewTestDBOrSkip(t, &model.MessageHub{})
	svc := NewInboxIngressService()
	trigger := &fakeAITrigger{}
	svc.SetAITrigger(trigger)
	event := &model.MessageEvent{
		Channel: model.ChannelXHS, SenderID: "bridge-media-peer", SenderType: "customer",
		EventID: "bridge-media-placeholder", ConversationID: "bridge-media-placeholder",
		Content: "[图片]", MsgType: "image", Extra: model.JSONMap{"account_id": "13", "bridge": true},
	}
	result, err := svc.HandleIngressMessage(context.Background(), event)
	if err != nil || result == nil || !result.Accepted || result.QueuedForAI {
		t.Fatalf("桥接空占位应接受并跳过：结果 %+v，错误 %v", result, err)
	}
	var count int64
	if err := db.Model(&model.MessageHub{}).Where("msg_id = ?", event.EventID).Count(&count).Error; err != nil {
		t.Fatalf("查询桥接占位记录失败：%v", err)
	}
	if count != 0 || trigger.called != 0 {
		t.Fatalf("桥接空占位不得落库或触发 AI：记录数 %d，触发次数 %d", count, trigger.called)
	}
}
