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
