package repository

import (
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/sourcechannel"
	"hivemtk-user/internal/pkg/tracing"

	"gorm.io/gorm"
)

func seedHumanReplySource(t *testing.T, database *gorm.DB, reply *model.MessageHub) {
	t.Helper()
	if reply.TenantID == 0 || reply.Direction != "outbound" || reply.IsAIReply {
		t.Fatal("人工回复夹具需要租户和人工出站记录")
	}
	sourceID := "inbound-" + reply.MsgID
	correlationID := "human-" + reply.MsgID
	reply.MsgID = reply.GroupCode + "-out-" + correlationID
	reply.SenderID = reply.AccountID
	if reply.ReceiverID == "" {
		reply.ReceiverID = "customer"
	}
	turnID := tracing.BusinessTurnID(reply.TenantID, reply.GroupCode, reply.AccountID, reply.ConversationID, sourceID)
	receivedAt := time.Now().Add(-time.Minute)
	source := model.MessageHub{
		TenantID: reply.TenantID, GroupCode: reply.GroupCode, AccountID: reply.AccountID, ConversationID: reply.ConversationID,
		MsgID: sourceID, Direction: "inbound", Status: "received", MsgType: "text", SenderID: reply.ReceiverID,
		SentAt: receivedAt, CreatedAt: receivedAt,
		Extra: model.JSONMap{"account_namespace": "channel", "turn_id": turnID, "ingress_entry": "gateway"},
	}
	if err := database.Create(&source).Error; err != nil {
		t.Fatalf("准备人工回复的入站来源失败：%v", err)
	}
	if reply.Extra == nil {
		reply.Extra = model.JSONMap{}
	}
	reply.Extra["turn_id"] = turnID
	reply.Extra["source_message_id"] = sourceID
	reply.Extra["source_direction"] = source.Direction
	reply.Extra["account_namespace"] = "channel"
	reply.Extra["correlation_id"] = correlationID
	reply.Extra["origin"] = "human"
	reply.Extra["canonical_outbound"] = true
	if rawChannel := sourcechannel.Normalize(reply.GroupCode); rawChannel != "" && rawChannel != "sagex" && sourcechannel.GroupCode(rawChannel) == "sagex" {
		reply.Extra["source_channel"] = rawChannel
	}
	if reply.PushAttempts > 0 {
		reply.Extra["outbound_protocol"] = 4
	}
}
