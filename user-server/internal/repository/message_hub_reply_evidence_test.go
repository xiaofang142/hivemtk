package repository

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestHasUnrepliedCustomerMessageFollowActionEvidence(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{})
	repository := NewMessageHubRepositoryWithDB(database)
	now := time.Now()
	scenarios := []struct {
		name           string
		inboundAge     time.Duration
		reply          *model.MessageHub
		wantUnreplied  bool
		wantWithinTime bool
	}{
		{name: "pending_follow_action", inboundAge: time.Minute, wantUnreplied: true, wantWithinTime: true},
		{name: "follow_action_after_expired_inbound", inboundAge: 10 * time.Minute, wantUnreplied: true},
		{name: "text_reply_before_follow_action", inboundAge: time.Minute, reply: &model.MessageHub{MsgType: "text", Content: "received", Status: "sent"}},
		{name: "media_reply_before_follow_action", inboundAge: time.Minute, reply: &model.MessageHub{MsgType: "image", MediaURL: "https://example.invalid/reply.png", Status: "sent"}},
		{name: "ai_reply_before_follow_action", inboundAge: time.Minute, reply: &model.MessageHub{MsgType: "card", IsAIReply: true, Status: "sent"}},
		{name: "other_account_reply_before_follow_action", inboundAge: time.Minute, reply: &model.MessageHub{AccountID: "14", MsgType: "text", Content: "another account", Status: "sent"}, wantUnreplied: true, wantWithinTime: true},
	}
	for _, scenario := range scenarios {
		t.Run(scenario.name, func(t *testing.T) {
			conversationID := "reply-evidence-" + scenario.name
			inbound := model.MessageHub{GroupCode: "xiaohongshu", AccountID: "13", ConversationID: conversationID, MsgID: "inbound", Direction: "inbound", MsgType: "text", Content: "question", SentAt: now.Add(-scenario.inboundAge)}
			if err := database.Create(&inbound).Error; err != nil {
				t.Fatal(err)
			}
			if scenario.reply != nil {
				reply := *scenario.reply
				reply.GroupCode = inbound.GroupCode
				if reply.AccountID == "" {
					reply.AccountID = inbound.AccountID
				}
				reply.ConversationID = conversationID
				reply.MsgID = "reply"
				reply.Direction = "outbound"
				reply.SentAt = now.Add(-20 * time.Second)
				if err := database.Create(&reply).Error; err != nil {
					t.Fatal(err)
				}
			}
			followAction := model.MessageHub{GroupCode: inbound.GroupCode, AccountID: inbound.AccountID, ConversationID: conversationID, MsgID: "follow", Direction: "outbound", MsgType: "follow_user", Status: "pending", SentAt: now.Add(-10 * time.Second)}
			if err := database.Create(&followAction).Error; err != nil {
				t.Fatal(err)
			}
			unreplied, withinTime, err := repository.HasUnrepliedCustomerMessage(context.Background(), conversationID, 5*time.Minute, MessageHubConversationScope{GroupCode: inbound.GroupCode, AccountID: inbound.AccountID})
			if err != nil {
				t.Fatal(err)
			}
			if unreplied != scenario.wantUnreplied || withinTime != scenario.wantWithinTime {
				t.Fatalf("未回复=%t 窗口内=%t，期望 %t %t", unreplied, withinTime, scenario.wantUnreplied, scenario.wantWithinTime)
			}
		})
	}
}
