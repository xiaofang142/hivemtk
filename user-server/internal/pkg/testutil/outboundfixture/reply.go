package outboundfixture

import (
	"context"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/sourcechannel"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/tracing"

	"gorm.io/gorm"
)

func Migrate(t testing.TB, database *gorm.DB) {
	t.Helper()
	schema := database.WithContext(tenant.WithSystemScope(context.Background()))
	if err := schema.AutoMigrate(
		&model.DelayedOutboundReply{}, &model.ReplyMessageScope{}, &model.ReplyMessageReceipt{}, &model.ReplyMessageBatch{},
		&model.ChannelGroup{}, &model.ChannelAccount{}, &model.AgentQualityPolicy{}, &model.ReplyDispatchDecision{},
		&model.ReplyGroupGrant{}, &model.MessageTrace{},
	); err != nil {
		t.Fatal(err)
	}
}

func HumanReply(t testing.TB, database *gorm.DB, reply *model.MessageHub) {
	t.Helper()
	source := inboundSource(t, reply)
	if err := database.Create(&source).Error; err != nil {
		t.Fatal(err)
	}
}

func HumanReplies(t testing.TB, database *gorm.DB, replies []model.MessageHub) {
	t.Helper()
	sources := make([]model.MessageHub, len(replies))
	for index := range replies {
		sources[index] = inboundSource(t, &replies[index])
	}
	if err := database.CreateInBatches(&sources, 150).Error; err != nil {
		t.Fatal(err)
	}
}

func inboundSource(t testing.TB, reply *model.MessageHub) model.MessageHub {
	t.Helper()
	if reply.TenantID == 0 || reply.Direction != "outbound" || reply.IsAIReply || reply.MsgID == "" {
		t.Fatal("人工回复需要租户和出站消息标识")
	}
	sourceID := "inbound-" + reply.MsgID
	correlationID := "human-" + reply.MsgID
	reply.MsgID = reply.GroupCode + "-out-" + correlationID
	reply.SenderID = reply.AccountID
	if reply.ReceiverID == "" {
		reply.ReceiverID = "customer"
	}
	if reply.ConversationID == "" {
		reply.ConversationID = reply.ReceiverID
	}
	turnID := tracing.BusinessTurnID(reply.TenantID, reply.GroupCode, reply.AccountID, reply.ConversationID, sourceID)
	receivedAt := time.Now().Add(-time.Minute)
	if !reply.CreatedAt.IsZero() && reply.CreatedAt.Before(receivedAt) {
		receivedAt = reply.CreatedAt.Add(-time.Second)
	}
	metadata := model.JSONMap{}
	for key, value := range reply.Extra {
		metadata[key] = value
	}
	if existing, ok := metadata["source_channel"].(string); !ok || strings.TrimSpace(existing) == "" {
		rawGroup := strings.ToLower(strings.TrimSpace(reply.GroupCode))
		canonicalGroup := sourcechannel.GroupCode(rawGroup)
		if canonicalGroup != "" && canonicalGroup != rawGroup {
			if rawChannel := sourcechannel.Normalize(rawGroup); rawChannel != "" && rawChannel != "sagex" {
				metadata["source_channel"] = rawChannel
			}
		}
	}
	reply.Extra = metadata
	metadata["turn_id"] = turnID
	metadata["source_message_id"] = sourceID
	metadata["source_direction"] = "inbound"
	metadata["account_namespace"] = "channel"
	metadata["correlation_id"] = correlationID
	metadata["origin"] = "human"
	metadata["canonical_outbound"] = true
	if reply.PushAttempts > 0 {
		metadata["outbound_protocol"] = 4
	}
	return model.MessageHub{
		TenantID: reply.TenantID, GroupCode: reply.GroupCode, AccountID: reply.AccountID, ConversationID: reply.ConversationID,
		MsgID: sourceID, Direction: "inbound", Status: "received", MsgType: "text", SenderID: reply.ReceiverID,
		SentAt: receivedAt, CreatedAt: receivedAt, IsGroup: reply.IsGroup, GroupID: reply.GroupID,
		Extra: model.JSONMap{"account_namespace": "channel", "turn_id": turnID, "ingress_entry": "gateway"},
	}
}
