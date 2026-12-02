package service

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/cache"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestInboundMediaMessagesPersistWithoutAI(t *testing.T) {
	t.Setenv("AI_DEBOUNCE_SECONDS", "0")
	db := testutil.NewTestDB(t, &model.MessageHub{})
	svc := NewInboxIngressService()
	memory := cache.NewMemoryCache()
	t.Cleanup(func() { memory.Close() })
	svc.cache = memory
	tr := &fakeAITrigger{}
	svc.SetAITrigger(tr)

	imgEv := &model.MessageEvent{
		EventID:        "mt-ai-1",
		Channel:        "douyin",
		ConversationID: "conv-mt",
		SenderID:       "cust-mt",
		SenderType:     "customer",
		MsgType:        "image",
		Content:        "[图片]",
		MediaURL:       "https://cdn.example.com/img-1.png",
		Extra:          map[string]any{"account_id": "acc1"},
		Timestamp:      time.Now(),
	}
	result, err := svc.HandleIngressMessage(context.Background(), imgEv)
	if err != nil || !result.Accepted || result.QueuedForAI {
		t.Fatalf("图片应接收落库且不触发 AI: result=%+v error=%v", result, err)
	}
	if tr.called != 0 {
		t.Fatalf("图片消息不得触发 AI，实际 %d 次", tr.called)
	}
	var stored model.MessageHub
	if err := db.Where("msg_id = ?", imgEv.EventID).First(&stored).Error; err != nil || stored.MediaURL != imgEv.MediaURL || stored.MsgType != "image" {
		t.Fatalf("图片类型与媒体地址必须落库: stored=%+v error=%v", stored, err)
	}

	tr.called = 0
	txtEv := &model.MessageEvent{
		EventID:        "mt-ai-2",
		Channel:        "douyin",
		ConversationID: "conv-mt-txt",
		SenderID:       "cust-mt",
		SenderType:     "customer",
		Content:        "在吗，看下这个",
		Extra:          map[string]any{"account_id": "acc1"},
		Timestamp:      time.Now(),
	}
	result, err = svc.HandleIngressMessage(context.Background(), txtEv)
	if err != nil || !result.Accepted || !result.QueuedForAI || tr.called != 1 {
		t.Fatalf("文本消息仍须触发一次 AI: result=%+v calls=%d error=%v", result, tr.called, err)
	}
	if tr.lastContent != "在吗，看下这个" {
		t.Fatalf("文本消息 content 必须逐字节不变: %q", tr.lastContent)
	}

	tr.called = 0
	noURLEv := &model.MessageEvent{
		EventID:        "mt-ai-3",
		Channel:        "douyin",
		ConversationID: "conv-mt-nourl",
		SenderID:       "cust-mt",
		SenderType:     "customer",
		MsgType:        "audio",
		Content:        "[语音]",
		Extra:          map[string]any{"account_id": "acc1"},
		Timestamp:      time.Now(),
	}
	result, err = svc.HandleIngressMessage(context.Background(), noURLEv)
	if err != nil || !result.Accepted || result.QueuedForAI || tr.called != 0 {
		t.Fatalf("无媒体地址的占位消息不得触发 AI: result=%+v calls=%d error=%v", result, tr.called, err)
	}
	var officialMedia model.MessageHub
	if err := db.Where("msg_id = ?", noURLEv.EventID).First(&officialMedia).Error; err != nil || officialMedia.MsgType != "audio" || officialMedia.MediaURL != "" {
		t.Fatalf("官方渠道待下载媒体必须保留: stored=%+v error=%v", officialMedia, err)
	}
	bridgePlaceholder := *noURLEv
	bridgePlaceholder.EventID = "mt-ai-4"
	bridgePlaceholder.ConversationID = "conv-mt-bridge-placeholder"
	bridgePlaceholder.SessionID = ""
	bridgePlaceholder.Extra = map[string]any{"account_id": "acc1", "bridge": true}
	result, err = svc.HandleIngressMessage(context.Background(), &bridgePlaceholder)
	if err != nil || !result.Accepted || result.QueuedForAI || tr.called != 0 {
		t.Fatalf("桥接占位消息不得触发 AI: result=%+v calls=%d error=%v", result, tr.called, err)
	}
	var count int64
	if err := db.Model(&model.MessageHub{}).Where("msg_id = ?", bridgePlaceholder.EventID).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("无媒体地址的桥接占位消息不得落库: count=%d error=%v", count, err)
	}
}

// AppendMediaContextToContent 单元口径：类型词表、混合图文正文、大小写与空白容错。
func TestAppendMediaContextToContent(t *testing.T) {
	cases := []struct {
		name, content, msgType, mediaURL, want string
	}{
		{"文本零破坏", "你好", "text", "https://f/a.png", "你好"},
		{"空类型零破坏", "你好", "", "https://f/a.png", "你好"},
		{"图片", "[图片]", "image", "https://f/a.png", "[图片]\n[图片] https://f/a.png"},
		{"语音", "[语音]", "audio", "https://f/a.mp3", "[语音]\n[语音] https://f/a.mp3"},
		{"视频", "[视频]", "video", "https://f/a.mp4", "[视频]\n[视频] https://f/a.mp4"},
		{"文件", "[文件]", "file", "https://f/a.pdf", "[文件]\n[文件] https://f/a.pdf"},
		{"混合图文正文保留", "看下这款", "image", "https://f/a.png", "看下这款\n[图片] https://f/a.png"},
		{"类型大小写不敏感", "[图片]", "Image", "https://f/a.png", "[图片]\n[图片] https://f/a.png"},
		{"URL 空白去除", "[图片]", "image", "  https://f/a.png  ", "[图片]\n[图片] https://f/a.png"},
		{"未知类型兜底", "[merge_forward]", "merge_forward", "https://f/a", "[merge_forward]\n[merge_forward] https://f/a"},
	}
	for _, tc := range cases {
		if got := AppendMediaContextToContent(tc.content, tc.msgType, tc.mediaURL); got != tc.want {
			t.Errorf("%s: AppendMediaContextToContent(%q,%q,%q) = %q, want %q",
				tc.name, tc.content, tc.msgType, tc.mediaURL, got, tc.want)
		}
	}

	if got := AppendMediaContextToContent("[图片]", "image", "   "); got != "[图片]" {
		t.Errorf("纯空白 URL 应视为空: %q", got)
	}
	// 幂等防御（对抗性复核 2026-10-24）：正文已含同一 URL 时不再追加，防双重拼接。
	if got := AppendMediaContextToContent("看这张 [图片] https://f/a.png", "image", "https://f/a.png"); got != "看这张 [图片] https://f/a.png" {
		t.Errorf("正文已含 URL 不得重复追加: %q", got)
	}
	// 不同 URL 仍正常追加（不是「有 URL 就不拼」的粗判）
	if got := AppendMediaContextToContent("看这张 https://f/old.png", "image", "https://f/new.png"); got != "看这张 https://f/old.png\n[图片] https://f/new.png" {
		t.Errorf("不同 URL 必须正常追加: %q", got)
	}
}
