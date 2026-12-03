package email

import (
	"strings"
	"testing"
)

func TestSanitizeMailHeaderValueBlocksHeaderInjection(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"normal subject", "normal subject"},
		{"hello\r\nBcc: evil@example.com", "hello  Bcc: evil@example.com"},
		{"a\nb\rc", "a b c"},
		{"  spaced  ", "spaced"},
	}
	for _, tc := range cases {
		got := sanitizeMailHeaderValue(tc.in)
		if got != tc.want {
			t.Fatalf("sanitize(%q) = %q, want %q", tc.in, got, tc.want)
		}
		if strings.ContainsAny(got, "\r\n") {
			t.Fatalf("sanitize(%q) left a line break: %q", tc.in, got)
		}
	}
}
