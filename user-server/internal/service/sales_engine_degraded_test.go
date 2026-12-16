package service

import "testing"

func TestIsDegradedReplyCandidate(t *testing.T) {
	fallback := (&SalesEngine{}).emptyReplyFallback()
	cases := []struct {
		name      string
		candidate string
		want      bool
	}{
		{name: "empty fallback", candidate: fallback, want: true},
		{name: "unavailable fallback", candidate: "抱歉，AI 服务暂时不可用，请稍后再试或联系人工客服。", want: true},
		{name: "normal answer", candidate: "企业版报价可在官网查看", want: false},
		{name: "normal empty", candidate: "   ", want: false},
	}
	for _, tc := range cases {
		if got := isDegradedReplyCandidate(tc.candidate, fallback); got != tc.want {
			t.Fatalf("%s: got %v want %v", tc.name, got, tc.want)
		}
	}
}
