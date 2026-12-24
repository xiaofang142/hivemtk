package repository

import (
	"context"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func newInboxTailMessage(messageID, content string, sentAt time.Time) (*model.MessageHub, UpsertFromMessageInput) {
	message := newHub("qq", "inbox_tail_account", messageID, "inbound", "text", content, "pending")
	message.ConversationID = "inbox_tail_conversation"
	message.SentAt = sentAt
	return message, UpsertFromMessageInput{
		GroupCode:          message.GroupCode,
		AccountID:          message.AccountID,
		CustomerID:         "inbox_tail_customer",
		ConversationID:     message.ConversationID,
		LastMessageID:      message.ID,
		LastMessagePreview: message.Content,
		LastMessageAt:      message.SentAt,
		LastMessageFrom:    "customer",
	}
}

func TestCreateWithInboxTx_TailReferencesInsertedMessage(t *testing.T) {
	for _, testCase := range []struct {
		name          string
		suppliedRowID uint
	}{
		{name: "插入前主键为空"},
		{name: "调用方携带旧主键", suppliedRowID: 999},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			database := testutil.NewTestDB(t, &model.MessageHub{}, &model.InboxConversation{})
			messageRepository := &MessageHubRepository{db: database}
			inboxRepository := &InboxConversationRepository{db: database}
			message, input := newInboxTailMessage("first", "首条消息", time.Now().UTC().Truncate(time.Microsecond))
			input.LastMessageID = testCase.suppliedRowID

			if err := messageRepository.CreateWithInboxTx(context.Background(), message, inboxRepository, input); err != nil {
				t.Fatalf("消息与会话入库失败: %v", err)
			}
			var conversation model.InboxConversation
			if err := database.First(&conversation).Error; err != nil {
				t.Fatalf("读取会话失败: %v", err)
			}
			if message.ID == 0 || conversation.LastMessageID != message.ID {
				t.Fatalf("会话末条消息主键应为已插入 Hub 主键 %d，实际 %d", message.ID, conversation.LastMessageID)
			}
			var persistedMessage model.MessageHub
			if err := database.First(&persistedMessage, conversation.LastMessageID).Error; err != nil {
				t.Fatalf("会话末条消息应能定位真实 Hub 行: %v", err)
			}
			if persistedMessage.MsgID != message.MsgID || persistedMessage.ConversationID != conversation.ConversationID ||
				conversation.LastMessagePreview != persistedMessage.Content || conversation.LastMessageAt == nil ||
				!conversation.LastMessageAt.Equal(persistedMessage.SentAt) {
				t.Fatalf("会话末条消息的身份、预览或时间与 Hub 不一致")
			}
		})
	}
}

func TestCreateWithInboxTx_TailRemainsConsistentAcrossReorderingAndDuplicates(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.InboxConversation{})
	messageRepository := &MessageHubRepository{db: database}
	inboxRepository := &InboxConversationRepository{db: database}
	startedAt := time.Now().UTC().Truncate(time.Microsecond)
	var expectedTailID uint
	for _, arrival := range []struct {
		messageID    string
		content      string
		sentAt       time.Time
		advancesTail bool
		messageCount int
	}{
		{"first", "首条消息", startedAt, true, 1},
		{"latest", "最新消息", startedAt.Add(time.Minute), true, 2},
		{"older", "延迟到达的旧消息", startedAt.Add(-time.Minute), false, 3},
		{"latest", "重复消息不得更新预览", startedAt.Add(2 * time.Minute), false, 3},
	} {
		message, input := newInboxTailMessage(arrival.messageID, arrival.content, arrival.sentAt)
		if err := messageRepository.CreateWithInboxTx(context.Background(), message, inboxRepository, input); err != nil {
			t.Fatalf("写入 %s 失败: %v", arrival.messageID, err)
		}
		if arrival.advancesTail {
			expectedTailID = message.ID
		}
		var conversation model.InboxConversation
		if err := database.First(&conversation).Error; err != nil {
			t.Fatal(err)
		}
		var tailMessage model.MessageHub
		if err := database.First(&tailMessage, expectedTailID).Error; err != nil {
			t.Fatal(err)
		}
		if expectedTailID == 0 || conversation.LastMessageID != expectedTailID ||
			conversation.LastMessagePreview != tailMessage.Content || conversation.LastMessageAt == nil ||
			!conversation.LastMessageAt.Equal(tailMessage.SentAt) {
			t.Errorf("写入 %s 后末条消息不一致: 期望主键 %d，实际 %d", arrival.messageID, expectedTailID, conversation.LastMessageID)
		}
		var storedCount int64
		if err := database.Model(&model.MessageHub{}).Count(&storedCount).Error; err != nil {
			t.Fatal(err)
		}
		if storedCount != int64(arrival.messageCount) || conversation.TotalCount != arrival.messageCount || conversation.UnreadCount != arrival.messageCount {
			t.Errorf("写入 %s 后消息计数不一致: Hub=%d、总数=%d、未读=%d，期望 %d", arrival.messageID, storedCount, conversation.TotalCount, conversation.UnreadCount, arrival.messageCount)
		}
	}
}

func TestCreateWithInboxTx_InboxFailureRollsBackMessage(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.InboxConversation{})
	messageRepository := &MessageHubRepository{db: database}
	inboxRepository := &InboxConversationRepository{db: database}
	message, input := newInboxTailMessage("rollback", "回滚消息", time.Now())
	// customer_id 已在 v3.134.0 全库加宽到 128，用超出当前列宽的取值触发写入失败；
	// 仍用 65 会让「超长」这个前提消失，事务根本不会失败。
	input.CustomerID = strings.Repeat("x", 129)
	if err := messageRepository.CreateWithInboxTx(context.Background(), message, inboxRepository, input); err == nil {
		t.Fatal("会话字段超长应返回数据库错误")
	}
	for _, table := range []string{"message_hub", "inbox_conversations"} {
		var storedCount int64
		if err := database.Table(table).Count(&storedCount).Error; err != nil {
			t.Fatal(err)
		}
		if storedCount != 0 {
			t.Errorf("事务失败后 %s 不应保留记录，实际 %d", table, storedCount)
		}
	}
}
