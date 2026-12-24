package service

import (
	"testing"

	"hivemtk-user/internal/model"
)

func TestHubBelongsToConversation(t *testing.T) {
	conv := &model.InboxConversation{GroupCode: "wecom", AccountID: "9", CustomerID: "cust-A", ConversationID: "conv-A"}

	cases := []struct {
		name string
		msg  *model.MessageHub
		want bool
	}{
		{"同会话消息", &model.MessageHub{GroupCode: "wecom", AccountID: "9", ConversationID: "conv-A"}, true},
		{"跨会话消息", &model.MessageHub{GroupCode: "wecom", AccountID: "9", ConversationID: "conv-B"}, false},
		{"跨账号消息", &model.MessageHub{GroupCode: "wecom", AccountID: "10", ConversationID: "conv-A"}, false},
		{"跨平台消息", &model.MessageHub{GroupCode: "telegram", AccountID: "9", ConversationID: "conv-A"}, false},
	}
	for _, c := range cases {
		if got := hubBelongsToConversation(c.msg, conv); got != c.want {
			t.Errorf("%s: want %v, got %v", c.name, c.want, got)
		}
	}

	noConv := &model.InboxConversation{GroupCode: "wecom", AccountID: "9", CustomerID: "cust-A"}
	if !hubBelongsToConversation(&model.MessageHub{GroupCode: "wecom", AccountID: "9", SenderID: "cust-A"}, noConv) {
		t.Error("无会话键时应按客户回落判定（发送方）")
	}
	if hubBelongsToConversation(&model.MessageHub{GroupCode: "wecom", AccountID: "9", SenderID: "cust-B"}, noConv) {
		t.Error("无会话键时别的客户的消息不应通过")
	}
}
