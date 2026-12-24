package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestInboxReplyDuplicateWithoutDelayedTaskUsesPersistedState(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	database := testutil.NewTestDB(t, &model.SessionMessage{}, &model.DelayedOutboundReply{}, &model.MessageHub{})
	ctx := tenant.WithTenantID(context.Background(), 71)
	request := customerSessionBridgeReplyRequest()
	request.RequestID = "same-request"
	canonicalChannel := WebhookChannel(normalizeServiceGroupCode(string(ChannelDouyin)))
	correlationID := newOutboundCorrelation(canonicalChannel, request.AccountID, request.Hub.ConversationID, "human:"+request.SessionID+":"+request.RequestID)
	original := model.SessionMessage{TenantID: 71, SessionID: request.SessionID, Content: request.Content, SenderType: "agent", CorrelationID: correlationID}
	if err := database.WithContext(ctx).Create(&original).Error; err != nil {
		t.Fatal(err)
	}
	local := &faIM01Local{}
	dispatch := &faIM01Dispatch{}
	outbound := newFAIM01Svc(dispatch, local)
	verify := func(want string) {
		t.Helper()
		delivery, message, err := outbound.Reply(ctx, request)
		if err != nil || delivery == nil || delivery.Status != want || message == nil || message.ID != original.ID || local.calls != 0 || dispatch.calls != 0 {
			t.Fatalf("重复请求应返回原记录和 %s，实际结果=%+v 错误=%v 写入=%d 提交=%d", want, delivery, err, local.calls, dispatch.calls)
		}
	}
	verify(InboxReplyUnknown)
	hub := model.MessageHub{
		TenantID: 71, GroupCode: string(canonicalChannel), AccountID: request.AccountID, ConversationID: request.Hub.ConversationID,
		Direction: "outbound", ReceiverID: request.Hub.SenderID, MsgID: outboundHubMsgID(canonicalChannel, correlationID), Status: "pending",
	}
	if err := database.WithContext(ctx).Create(&hub).Error; err != nil {
		t.Fatal(err)
	}
	verify(InboxReplyQueued)
}
