package service

import "testing"

func TestContentHashMsgIDCrossLanguageContract(t *testing.T) {
	const anchor = "mh:00550fed"

	if got := ContentHashMsgID("douyin", "c1", "你好"); got != anchor {
		t.Fatalf("cross-language anchor mismatch: ContentHashMsgID('douyin','c1','你好') = %q, want %q", got, anchor)
	}

	if got := ContentHashMsgID("douyin", "TOTALLY_DIFFERENT_CONV", "你好"); got != anchor {
		t.Fatalf("conversationID leaked into hash: got %q want %q (conv must be ignored)", got, anchor)
	}

	if got := ContentHashMsgID("douyin", "c1", "  你好  "); got != anchor {
		t.Fatalf("TrimSpace not applied: got %q want %q", got, anchor)
	}

	if got := ContentHashMsgID("douyin", "c1", "你好吗"); got == anchor {
		t.Fatalf("different content produced identical hash %q (collision)", got)
	}

	a := ContentHashMsgID("douyin", "c1", "你好")
	b := ContentHashMsgID("douyin", "c1", "你好")
	if a != b {
		t.Fatalf("hash not deterministic: %q vs %q", a, b)
	}

	mixed := ContentHashMsgID("xiaohongshu", "conv9", "在吗？我们家的面霜限时8折🥰")
	if len(mixed) != 11 || mixed[:3] != "mh:" {
		t.Fatalf("mixed UTF-8 content produced malformed hash: %q", mixed)
	}
	if mixed == anchor {
		t.Fatalf("mixed content accidentally collided with anchor %q", anchor)
	}
}

func TestContentHashWithSenderDistinguishesSender(t *testing.T) {
	base := ContentHashWithSender("douyin", "customer_123", "你好")
	self := ContentHashWithSender("douyin", "account_abc", "你好")
	if base == self {
		t.Fatalf("sender must affect hash: customer vs self produced identical %q", base)
	}
	if base == ContentHashMsgID("douyin", "c1", "你好") {
		t.Fatalf("ContentHashWithSender must differ from ContentHashMsgID on same content")
	}
	if ContentHashWithSender("douyin", "account_abc", "你好") != self {
		t.Fatalf("ContentHashWithSender not deterministic")
	}
}
