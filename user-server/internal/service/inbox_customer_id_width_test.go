package service

import (
	"strings"
	"testing"

	"hivemtk-user/internal/model"
)

func TestInboxCustomerIDFitsColumnWidth(t *testing.T) {
	douyinPeerID := "MS4wLjABAAAA2dVYGXpJPURQkVvn6MUh7ywAwckBUhh8UpDubGUokv26CkabusecqUiNfu_hej3o"
	if len(douyinPeerID) <= inboxCustomerIDMaxLen {
		t.Fatalf("用例前提不成立：抖音 sec_uid 应超过 %d 字符，实际 %d", inboxCustomerIDMaxLen, len(douyinPeerID))
	}
	msg := &model.MessageHub{GroupCode: "douyin", AccountID: "12", Direction: "inbound",
		ConversationID: douyinPeerID, SenderID: douyinPeerID}

	got := inboxCustomerID(msg)
	if len(got) > inboxCustomerIDMaxLen {
		t.Fatalf("customer_id 必须放得进 varchar(%d)，实际 %d 字符", inboxCustomerIDMaxLen, len(got))
	}
	if got == douyinPeerID {
		t.Fatal("超长标识必须折叠，原样写回仍会 22001")
	}
	if cut := strings.IndexByte(got, '#'); cut <= 0 || !strings.HasPrefix(douyinPeerID, got[:cut]) {
		t.Fatalf("折叠值应为「原文前缀+摘要」且前缀可辨认，got %q", got)
	}
}

func TestInboxCustomerIDIsStableAndDistinct(t *testing.T) {
	long := strings.Repeat("MS4wLjAB", 12)
	first := inboxCustomerID(&model.MessageHub{GroupCode: "douyin", Direction: "inbound",
		ConversationID: long, SenderID: long})
	second := inboxCustomerID(&model.MessageHub{GroupCode: "douyin", Direction: "inbound",
		ConversationID: long, SenderID: long})
	if first != second {
		t.Fatalf("同一标识两次折叠必须一致，否则每次上报都会新建会话：%q vs %q", first, second)
	}

	sibling := long[:len(long)-1] + "X"
	other := inboxCustomerID(&model.MessageHub{GroupCode: "douyin", Direction: "inbound",
		ConversationID: sibling, SenderID: sibling})
	if other == first {
		t.Fatal("仅末位不同的标识必须映射到不同 customer_id，否则两个客户的消息会并成一个会话")
	}
}

func TestInboxCustomerIDLeavesShortIDs(t *testing.T) {
	msg := &model.MessageHub{GroupCode: "xiaohongshu", Direction: "inbound",
		ConversationID: "69e9cf360000000002001401", SenderID: "69e9cf360000000002001401"}
	if got := inboxCustomerID(msg); got != msg.SenderID {
		t.Fatalf("未超长标识不应被改写，got %q", got)
	}
}
