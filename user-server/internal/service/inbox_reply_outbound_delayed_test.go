package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

func TestInboxReplyDelayedStatus(t *testing.T) {
	svc := &InboxReplyOutboundService{
		localSend: func(ctx context.Context, sessionID, content, senderID, senderName string) (*model.SessionMessage, error) {
			return &model.SessionMessage{ID: 1, SessionID: sessionID, Content: content}, nil
		},
		dispatch: func(ctx context.Context, ch WebhookChannel, accountID, eventID, content string, hub *model.MessageHub) (bool, string, error) {
			return false, "", ErrOutboundDelayed
		},
	}
	ctx := tenant.WithTenantID(context.Background(), 1)
	delivery, msg, err := svc.Reply(ctx, &InboxReplyRequest{
		GroupCode: model.PlatformTiktok, AccountID: "1", SessionID: "sess_tiktok_1_c1",
		Content: "hello", AgentID: 2, SenderName: "cs01",
		Hub: &model.MessageHub{
			TenantID: 1, GroupCode: "tiktok", AccountID: "1", ConversationID: "c1", SenderID: "u1",
			Direction: "inbound", Visibility: model.VisibilityPublic, AudienceJSON: model.JSONStrings{"u1"},
			VisibilityEvidence: model.JSONMap{"source": "channel_ingress"},
		},
	})
	if err != nil {
		t.Fatalf("delayed 不是错误: %v", err)
	}
	if msg == nil || msg.ID == 0 {
		t.Fatalf("本地受理消息必须已落库，实际投递结果 %+v", delivery)
	}
	if delivery == nil || delivery.Status != InboxReplyDelayed || delivery.Channel != normalizeServiceGroupCode(string(ChannelTiktok)) {
		t.Fatalf("免打扰入队应返回 delayed，实际 %+v", delivery)
	}
}
