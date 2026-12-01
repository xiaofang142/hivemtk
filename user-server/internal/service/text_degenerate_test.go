package service

import (
	"fmt"
	"strings"
	"testing"
)

func TestLooksDegenerateText(t *testing.T) {
	normal := make([]string, 0, 40)
	for i := 0; i < 40; i++ {
		normal = append(normal, fmt.Sprintf("第%d条说明：这是内容各不相同的正常回答，用来验证长文本不会被误判。", i))
	}
	repeatedSentence := strings.Repeat("HiveMTK 支持多渠道接入和智能客服。", 40)
	repeatedChunk := strings.Repeat("智能体客服多渠道消息接入统一收件箱", 80)

	cases := []struct {
		name string
		text string
		want bool
	}{
		{name: "empty", text: "", want: false},
		{name: "short", text: "你好，请问有什么可以帮您？", want: false},
		{name: "long but varied", text: strings.Join(normal, ""), want: false},
		{name: "repeated sentences", text: repeatedSentence, want: true},
		{name: "repeated chunks without punctuation", text: repeatedChunk, want: true},
		{name: "over hard limit", text: strings.Repeat("正常内容", 1200), want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := looksDegenerateText(tc.text); got != tc.want {
				t.Fatalf("looksDegenerateText()=%v want %v (runes=%d)", got, tc.want, len([]rune(tc.text)))
			}
		})
	}
}
