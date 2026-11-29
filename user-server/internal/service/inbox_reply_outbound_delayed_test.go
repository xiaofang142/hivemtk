package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
)

// TestInboxReplyDelayedStatus 回归免打扰人工回复：消息已成功进入
// reach_delayed_outbound（不是失败），旧接口却回 failed / “回复未送达”。
// 投递状态必须区分 delayed，前端才能告诉坐席“已排队、免打扰结束后发”。
func TestInboxReplyDelayedStatus(t *testing.T) {
	svc := &InboxReplyOutboundService{
		localSend: func(ctx context.Context, sessionID, content, senderID, senderName string) (*model.SessionMessage, error) {
			return &model.SessionMessage{ID: 1, SessionID: sessionID, Content: content}, nil
		},
		dispatch: func(ctx context.Context, ch WebhookChannel, accountID, eventID, content string, hub *model.MessageHub) (bool, string, error) {
			return false, "", ErrOutboundDelayed
		},
	}
	delivery, msg, err := svc.Reply(context.Background(), &InboxReplyRequest{
		Platform: model.PlatformTiktok, AccountID: "1", SessionID: "sess_tiktok_1_c1",
		Content: "hello", AgentID: 2, SenderName: "cs01",
		Hub: &model.MessageHub{TenantID: 1, Platform: "tiktok", AccountID: "1", ConversationID: "c1", SenderID: "u1"},
	})
	if err != nil {
		t.Fatalf("delayed 不是错误: %v", err)
	}
	if msg == nil || msg.ID == 0 {
		t.Fatal("本地受理消息必须已落库")
	}
	if delivery == nil || delivery.Status != InboxReplyDelayed {
		t.Fatalf("免打扰入队应返回 delayed，实际 %+v", delivery)
	}
}
