package service

import (
	"strings"
	"testing"

	agentcontext "hivemtk-user/internal/aiagent/context"
)

func TestSalesGenerateHistoryMessages_EmptyOrUnprovenView(t *testing.T) {
	tests := []struct {
		name string
		view *agentcontext.AgentConversationContext
	}{
		{name: "nil view"},
		{name: "empty view", view: &agentcontext.AgentConversationContext{}},
		{
			name: "unproven messages",
			view: &agentcontext.AgentConversationContext{Recent: []agentcontext.ContextMessage{
				{MessageID: "unknown", Content: "未确认可见性", Visibility: agentcontext.VisibilityUnknown},
				{MessageID: "missing", Content: "缺少可见性证明"},
			}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if messages := salesGenerateHistoryMessages(tt.view); len(messages) != 0 {
				t.Fatalf("空或无可见性证明的上下文不得提供历史：%+v", messages)
			}
		})
	}
}

func TestSalesGenerateHistoryMessages_PrivateHistoryStaysWithCurrentSender(t *testing.T) {
	view := &agentcontext.AgentConversationContext{
		Current: agentcontext.ContextMessage{SenderID: "current-customer"},
		Recent: []agentcontext.ContextMessage{
			{MessageID: "public", SenderID: "other-customer", Content: "公开报价", Visibility: agentcontext.VisibilityPublic},
			{MessageID: "own-private", SenderID: "current-customer", Content: "本人的私聊", Visibility: agentcontext.VisibilityPrivate},
			{MessageID: "other-private", SenderID: "other-customer", Content: "他人的私聊", Visibility: agentcontext.VisibilityPrivate},
		},
	}
	messages := salesGenerateHistoryMessages(view)
	if len(messages) != 2 || !strings.Contains(messages[0].Content, "[public]") || !strings.Contains(messages[1].Content, "[own-private]") {
		t.Fatalf("只允许公开消息及当前发送者的私有历史：%+v", messages)
	}
}
