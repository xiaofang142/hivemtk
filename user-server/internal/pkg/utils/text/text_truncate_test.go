package text

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// S085-01 回归：按字节上限截断必须回退到 rune 边界，不能把 CJK 字符切半。
func TestTruncateUTF8Bytes(t *testing.T) {
	cases := []struct {
		name  string
		in    string
		limit int
		want  string
	}{
		{"under limit", "你好", 200, "你好"},
		// 67 个中文 = 201 字节；200 字节处落在第 67 个字符中间，必须回退到 198。
		{"cjk boundary", strings.Repeat("中", 67), 200, strings.Repeat("中", 66)},
		{"ascii", strings.Repeat("a", 250), 200, strings.Repeat("a", 200)},
		{"zero limit", "abc", 0, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := TruncateUTF8Bytes(tc.in, tc.limit)
			if got != tc.want {
				t.Fatalf("TruncateUTF8Bytes(%d bytes, %d) = %q, want %q", len(tc.in), tc.limit, got, tc.want)
			}
			if !utf8.ValidString(got) {
				t.Fatalf("result is not valid UTF-8: %q", got)
			}
			if len(got) > tc.limit {
				t.Fatalf("result %d bytes exceeds limit %d", len(got), tc.limit)
			}
		})
	}
}
