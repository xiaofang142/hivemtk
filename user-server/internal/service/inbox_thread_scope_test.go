package service

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestInboxThreadScope_GroupAndPrivateRemainSeparate(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOff)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.InboxConversation{})
	messages := []model.MessageHub{
		{TenantID: 1, GroupCode: "douyin", AccountID: "029-a", MsgID: "group-1", ConversationID: "group-a", IsGroup: true, SenderID: "member-a", Direction: "inbound", MsgType: "text"},
		{TenantID: 1, GroupCode: "douyin", AccountID: "029-a", MsgID: "group-2", ConversationID: "group-a", IsGroup: true, SenderID: "member-b", Direction: "inbound", MsgType: "text"},
		{TenantID: 1, GroupCode: "douyin", AccountID: "029-a", MsgID: "other-group", ConversationID: "group-b", IsGroup: true, SenderID: "member-a", Direction: "inbound", MsgType: "text"},
		{TenantID: 1, GroupCode: "douyin", AccountID: "029-a", MsgID: "private-1", ConversationID: "private-old", SenderID: "member-a", Direction: "inbound", MsgType: "text"},
		{TenantID: 1, GroupCode: "douyin", AccountID: "029-a", MsgID: "private-2", ConversationID: "private-new", ReceiverID: "member-a", Direction: "outbound", MsgType: "text", Status: "delivered"},
		{TenantID: 1, GroupCode: "douyin", AccountID: "029-a", MsgID: "failed-group", ConversationID: "group-a", IsGroup: true, Direction: "outbound", MsgType: "text", Status: "send_failed"},
		{TenantID: 1, GroupCode: "douyin", AccountID: "029-b", MsgID: "other-account", ConversationID: "group-a", IsGroup: true, SenderID: "member-a", Direction: "inbound", MsgType: "text"},
		{TenantID: 2, GroupCode: "douyin", AccountID: "029-a", MsgID: "other-tenant", ConversationID: "group-a", IsGroup: true, SenderID: "member-a", Direction: "inbound", MsgType: "text"},
		{TenantID: 1, GroupCode: "douyin", AccountID: "029-a", MsgID: "legacy-1", ConversationID: "legacy-group", SenderID: "member-a", Direction: "inbound", MsgType: "text"},
		{TenantID: 1, GroupCode: "douyin", AccountID: "029-a", MsgID: "legacy-2", ConversationID: "legacy-group", SenderID: "member-b", Direction: "inbound", MsgType: "text"},
		{TenantID: 1, GroupCode: "douyin", AccountID: "029-a", MsgID: "group-id-1", ConversationID: "group-by-id", GroupID: "group-by-id", SenderID: "member-a", Direction: "inbound", MsgType: "text"},
		{TenantID: 1, GroupCode: "douyin", AccountID: "029-a", MsgID: "group-id-2", ConversationID: "group-by-id", ReceiverID: "member-a", Direction: "outbound", MsgType: "text", Status: "delivered"},
		{TenantID: 1, GroupCode: "telegram", AccountID: "029-a", MsgID: "other-platform", ConversationID: "group-a", IsGroup: true, SenderID: "member-a", Direction: "inbound", MsgType: "text"},
	}
	for index := range messages {
		messages[index].SentAt = time.Now().Add(time.Duration(index) * time.Millisecond)
		if err := database.Create(&messages[index]).Error; err != nil {
			t.Fatalf("创建会话隔离消息失败：%v", err)
		}
	}
	group := model.InboxConversation{TenantID: 1, GroupCode: "douyin", AccountID: "029-a", CustomerID: "group-a", ConversationID: "group-a", LastMessageID: messages[1].ID}
	private := model.InboxConversation{TenantID: 1, GroupCode: "douyin", AccountID: "029-a", CustomerID: "member-a", ConversationID: "private-new", LastMessageID: messages[4].ID}
	legacyA := model.InboxConversation{TenantID: 1, GroupCode: "douyin", AccountID: "029-a", CustomerID: "legacy-member-a", ConversationID: "legacy-group", LastMessageID: messages[8].ID}
	legacyB := model.InboxConversation{TenantID: 1, GroupCode: "douyin", AccountID: "029-a", CustomerID: "legacy-member-b", ConversationID: "legacy-group", LastMessageID: messages[9].ID}
	groupByID := model.InboxConversation{TenantID: 1, GroupCode: "douyin", AccountID: "029-a", CustomerID: "group-by-id", ConversationID: "group-by-id", LastMessageID: messages[11].ID}
	for _, conversation := range []*model.InboxConversation{&group, &private, &legacyA, &legacyB, &groupByID} {
		if err := database.Create(conversation).Error; err != nil {
			t.Fatalf("创建会话隔离收件箱失败：%v", err)
		}
	}
	tenant.SetMode(tenant.ModeOn)
	ctx := tenant.WithTenantID(context.Background(), 1)
	svc := NewInboxService()
	for _, sample := range []struct {
		name     string
		id       uint
		expected map[string]bool
	}{
		{"group", group.ID, map[string]bool{"group-1": true, "group-2": true}},
		{"private", private.ID, map[string]bool{"private-1": true, "private-2": true}},
		{"legacy-group", legacyA.ID, map[string]bool{"legacy-1": true, "legacy-2": true}},
		{"group-id", groupByID.ID, map[string]bool{"group-id-1": true, "group-id-2": true}},
	} {
		t.Run(sample.name, func(t *testing.T) {
			rows, total, err := svc.GetMessagesByConversation(ctx, sample.id, 1, 200)
			if err != nil || total != 2 || len(rows) != 2 {
				t.Fatalf("群单聊线程必须各自包含完整的两条可见消息：total=%d rows=%+v err=%v", total, rows, err)
			}
			for _, row := range rows {
				id, _ := row["msg_id"].(string)
				if !sample.expected[id] || row["account_id"] != "029-a" || row["source_state"] != "complete" {
					t.Fatalf("会话线程混入其他群、单聊、账号或租户消息：%+v", row)
				}
				delete(sample.expected, id)
			}
			if len(sample.expected) != 0 {
				t.Fatalf("会话线程遗漏消息：%v", sample.expected)
			}
		})
	}
}
