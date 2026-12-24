package repository

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/pkg/tracing"

	"gorm.io/gorm"
)

func quietHoursReplayDB(t *testing.T) *gorm.DB {
	t.Helper()
	return testutil.NewTestDB(t, &model.MessageHub{}, &model.DelayedOutboundReply{}, &model.ReplyMessageScope{}, &model.ReplyMessageReceipt{}, &model.ReplyMessageBatch{})
}

func seedQuietHoursReplySource(t *testing.T, database *gorm.DB, task *model.DelayedOutboundReply, age time.Duration) model.MessageHub {
	t.Helper()
	ctx := tenant.OnlyTenant(context.Background(), task.TenantID)
	sourceID := "in-" + task.CorrelationID
	sentAt := time.Now().Add(-age).Truncate(time.Microsecond)
	turnID := tracing.BusinessTurnID(task.TenantID, task.GroupCode, task.AccountID, task.ConversationID, sourceID)
	source := model.MessageHub{
		TenantID: task.TenantID, GroupCode: task.GroupCode, AccountID: task.AccountID, ConversationID: task.ConversationID,
		MsgID: sourceID, Direction: "inbound", Status: "received", MsgType: "text", SenderID: task.SenderID,
		SentAt: sentAt, CreatedAt: sentAt, IsGroup: task.IsGroup, GroupID: task.GroupID,
		Extra: model.JSONMap{"account_namespace": "channel", "turn_id": turnID},
	}
	if err := database.WithContext(ctx).Create(&source).Error; err != nil {
		t.Fatal(err)
	}
	task.Origin = "human"
	if task.HubExtra == nil {
		task.HubExtra = model.JSONMap{}
	}
	for key, value := range (model.JSONMap{
		"account_namespace": "channel", "turn_id": turnID, "source_message_id": sourceID, "source_direction": "inbound",
		"canonical_outbound": true, "origin": task.Origin, "correlation_id": task.CorrelationID,
	}) {
		task.HubExtra[key] = value
	}
	row := model.MessageHub{
		TenantID: task.TenantID, GroupCode: task.GroupCode, AccountID: task.AccountID, ConversationID: task.ConversationID,
		MsgID: task.GroupCode + "-out-" + task.CorrelationID, Direction: "outbound", Status: "pending", MsgType: "text",
		SenderID: task.AccountID, ReceiverID: task.SenderID, Content: task.Content, IsGroup: task.IsGroup, GroupID: task.GroupID,
		SentAt: time.Now(), Extra: task.HubExtra,
	}
	if err := database.WithContext(ctx).Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	return row
}
