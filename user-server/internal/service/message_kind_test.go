package service

import (
	"testing"

	"hivemtk-user/internal/model"
)

func TestIsPlaceholderOnlyMessage(t *testing.T) {
	cases := []struct {
		name string
		ev   *model.MessageEvent
		want bool
	}{
		{"nil", nil, false},
		{"image", &model.MessageEvent{Content: "[图片]", MsgType: "text"}, true},
		{"emoji", &model.MessageEvent{Content: " [动画表情] "}, true},
		{"text", &model.MessageEvent{Content: "多少钱"}, false},
		{"bracket text", &model.MessageEvent{Content: "[图片] 多少钱"}, false},
		{"image with url", &model.MessageEvent{Content: "[图片]", MsgType: "image", MediaURL: "https://x/1.jpg"}, false},
	}
	for _, tc := range cases {
		if got := isPlaceholderOnlyMessage(tc.ev); got != tc.want {
			t.Fatalf("%s: got %v want %v", tc.name, got, tc.want)
		}
	}
}

func TestIsNonTextMessage(t *testing.T) {
	for _, typ := range []string{"image", "video", "voice", "file", "sticker"} {
		if !isNonTextMessage(&model.MessageEvent{MsgType: typ}) {
			t.Fatalf("%s must be non-text", typ)
		}
	}
	for _, typ := range []string{"", "text"} {
		if isNonTextMessage(&model.MessageEvent{MsgType: typ}) {
			t.Fatalf("%s must be text", typ)
		}
	}
}

func TestIsPlaceholderOnlyMessage_RespectsMediaSource(t *testing.T) {
	cases := []struct {
		name    string
		msgType string
		bridge  any
		want    bool
	}{
		{name: "官方图片等待下载", msgType: "image", want: false},
		{name: "官方视频等待下载", msgType: "video", want: false},
		{name: "官方语音等待下载", msgType: "voice", want: false},
		{name: "官方音频等待下载", msgType: "audio", want: false},
		{name: "官方文件等待下载", msgType: "file", want: false},
		{name: "官方文档等待下载", msgType: "document", want: false},
		{name: "官方本地图片等待下载", msgType: "user_local_image", want: false},
		{name: "官方本地视频等待下载", msgType: "user_local_video", want: false},
		{name: "官方贴纸等待下载", msgType: "sticker", want: false},
		{name: "官方表情等待下载", msgType: "emoji", want: false},
		{name: "官方媒体类型含空格", msgType: " MEDIA ", want: false},
		{name: "显式非桥接媒体", msgType: "image", bridge: false, want: false},
		{name: "空桥接标记媒体", msgType: "image", bridge: "", want: false},
		{name: "桥接空图片", msgType: "image", bridge: true, want: true},
		{name: "旧式桥接空图片", msgType: "image", bridge: "wecom", want: true},
		{name: "桥接空文档", msgType: "document", bridge: true, want: true},
		{name: "未知来源文本占位", msgType: "text", want: true},
		{name: "未知消息类型占位", msgType: "unknown", want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			event := &model.MessageEvent{
				Content: "[图片]", MsgType: tc.msgType,
				Extra: model.JSONMap{"bridge": tc.bridge},
			}
			if got := isPlaceholderOnlyMessage(event); got != tc.want {
				t.Fatalf("媒体占位过滤结果不符：期望 %v，实际 %v，类型 %q，桥接标记 %#v", tc.want, got, tc.msgType, tc.bridge)
			}
		})
	}
}

func TestIsNonTextMessage_ResolvesOfficialMediaAliases(t *testing.T) {
	for _, msgType := range []string{"document", "user_local_image", "user_local_video"} {
		if !isNonTextMessage(&model.MessageEvent{MsgType: msgType}) {
			t.Fatalf("官方媒体类型 %q 应按中台类型识别为非文本", msgType)
		}
	}
}
