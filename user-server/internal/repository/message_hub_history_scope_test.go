package repository

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

// 历史必须锁住租户、平台、来源账号，同时保留私聊双向和群内所有已采集成员。
func TestMessageHubHistory_AccountScope(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{})
	repo := NewMessageHubRepositoryWithDB(database)
	ctx := tenant.OnlyTenant(context.Background(), 51)
	now := time.Date(2026, 11, 25, 1, 0, 0, 0, time.UTC)
	for i, input := range []struct {
		tenant                               uint
		platform, account, direction, sender string
		group                                bool
	}{
		{51, "telegram", "11", "inbound", "peer", false},
		{51, "telegram", "11", "outbound", "self", false},
		{51, "telegram", "22", "inbound", "peer", false},
		{52, "telegram", "11", "inbound", "peer", false},
		{51, "qq", "11", "inbound", "peer", false},
		{51, "telegram", "11", "inbound", "member-a", true},
		{51, "telegram", "11", "inbound", "member-b", true},
		{51, "telegram", "11", "outbound", "self", true},
		{51, "telegram", "22", "inbound", "member-a", true},
		{52, "telegram", "11", "inbound", "member-a", true},
		{51, "qq", "11", "inbound", "member-a", true},
	} {
		row := model.MessageHub{TenantID: input.tenant, GroupCode: input.platform, AccountID: input.account,
			MsgID: fmt.Sprintf("scope-%d", i), ConversationID: "same", IsGroup: input.group,
			Direction: input.direction, SenderID: input.sender, ReceiverID: "peer", Content: fmt.Sprintf("content-%d", i), SentAt: now}
		if input.group {
			row.GroupID = "same-group"
		}
		if err := database.WithContext(tenant.OnlyTenant(context.Background(), input.tenant)).Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	t.Run("private", func(t *testing.T) {
		rows, err := repo.ListRecentByConversation(ctx, MessageHubHistoryScope{GroupCode: "telegram", AccountIDs: []string{"11"}}, "same", 20)
		if err != nil || len(rows) != 2 {
			t.Fatalf("私聊应仅含 A 的双向两条，实际 %d err=%v", len(rows), err)
		}
		if rows[0].MsgID != "scope-1" || rows[1].MsgID != "scope-0" {
			t.Fatalf("同时间应按 ID 稳定倒序，实际 %+v", rows)
		}
	})
	t.Run("group", func(t *testing.T) {
		rows, err := repo.ListRecentByGroup(ctx, MessageHubHistoryScope{GroupCode: "telegram", AccountIDs: []string{"11"}, IsGroup: true}, "same-group", 20)
		if err != nil || len(rows) != 3 {
			t.Fatalf("群历史应仅含 A 的全部三名成员，实际 %d err=%v", len(rows), err)
		}
	})
}

// 发送者兜底只能读同账号无明确会话的双向私聊，不能夹带其他会话或群。
func TestMessageHubHistory_SenderFallback(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{})
	repo := NewMessageHubRepositoryWithDB(database)
	ctx := tenant.OnlyTenant(context.Background(), 51)
	for i, input := range []struct {
		tid                                            uint
		account, conversation, group, sender, receiver string
	}{
		{51, "11", "", "", "peer", "self"},
		{51, "11", "", "", "self", "peer"},
		{51, "22", "", "", "peer", "self"},
		{51, "11", "other-conv", "", "peer", "self"},
		{51, "11", "", "group", "peer", "self"},
		{52, "11", "", "", "peer", "self"},
	} {
		row := model.MessageHub{TenantID: input.tid, GroupCode: "telegram", AccountID: input.account,
			MsgID: fmt.Sprintf("peer-%d", i), ConversationID: input.conversation, GroupID: input.group,
			IsGroup: input.group != "", SenderID: input.sender, ReceiverID: input.receiver, Direction: "inbound", SentAt: time.Now()}
		if i == 1 {
			row.Direction = "outbound"
		}
		if err := database.WithContext(tenant.OnlyTenant(context.Background(), input.tid)).Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	scope := MessageHubHistoryScope{GroupCode: "telegram", AccountIDs: []string{"11"}}
	rows, err := repo.ListRecentBySender(ctx, scope, "peer", 20)
	if err != nil || len(rows) != 2 || rows[0].Direction != "outbound" {
		t.Fatalf("兜底应只读同账号无会话的双向消息，实际 %+v err=%v", rows, err)
	}
	rows, err = repo.ListRecentBySender(ctx, scope, "peer", 1)
	if err != nil || len(rows) != 1 || rows[0].MsgID != "peer-1" {
		t.Fatalf("最近一条截取失败：%+v err=%v", rows, err)
	}
}

// 缺账号/平台/租户和系统作用域均须显式拒绝，不能省略查询谓词。
func TestMessageHubHistory_RejectIncompleteScope(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{})
	repo := NewMessageHubRepositoryWithDB(database)
	ctx := tenant.OnlyTenant(context.Background(), 51)
	valid := MessageHubHistoryScope{GroupCode: "telegram", AccountIDs: []string{"11"}}
	for _, tc := range []struct {
		name  string
		ctx   context.Context
		scope MessageHubHistoryScope
	}{
		{"no-tenant", context.Background(), valid},
		{"system", tenant.WithSystemScope(ctx), valid},
		{"no-platform", ctx, MessageHubHistoryScope{AccountIDs: []string{"11"}}},
		{"no-account", ctx, MessageHubHistoryScope{GroupCode: "telegram"}},
		{"blank-account", ctx, MessageHubHistoryScope{GroupCode: "telegram", AccountIDs: []string{"11", " "}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if rows, err := repo.ListRecentByConversation(tc.ctx, tc.scope, "same", 20); !errors.Is(err, ErrMessageHubHistoryScope) || len(rows) != 0 {
				t.Fatalf("不完整作用域应拒绝，实际 %+v err=%v", rows, err)
			}
		})
	}
}

func TestMessageHubHistory_RecentCustomerMessagesKeepsTriggerScopeAndAuthor(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{})
	repository := NewMessageHubRepositoryWithDB(database)
	ctx := tenant.OnlyTenant(context.Background(), 51)
	occurredAt := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	rows := []model.MessageHub{
		{TenantID: 51, GroupCode: "telegram", AccountID: "11", ConversationID: "private", Direction: "inbound", SenderID: "customer", ReceiverID: "agent", Content: "older", MsgID: "context-private-1", SentAt: occurredAt.Add(-2 * time.Minute), OccurredAt: timePointer(occurredAt.Add(-2 * time.Minute))},
		{TenantID: 51, GroupCode: "telegram", AccountID: "11", ConversationID: "private", Direction: "outbound", SenderID: "agent", ReceiverID: "customer", Content: "reply", MsgID: "context-private-2", SentAt: occurredAt.Add(-time.Minute), OccurredAt: timePointer(occurredAt.Add(-time.Minute))},
		{TenantID: 51, GroupCode: "telegram", AccountID: "11", ConversationID: "private", Direction: "inbound", SenderID: "customer", ReceiverID: "agent", Content: "trigger", MsgID: "context-private-3", SentAt: occurredAt, OccurredAt: timePointer(occurredAt)},
		{TenantID: 51, GroupCode: "telegram", AccountID: "22", ConversationID: "private", Direction: "inbound", SenderID: "customer", Content: "other account", MsgID: "context-private-4", SentAt: occurredAt},
		{TenantID: 52, GroupCode: "telegram", AccountID: "11", ConversationID: "private", Direction: "inbound", SenderID: "customer", Content: "other tenant", MsgID: "context-private-5", SentAt: occurredAt},
		{TenantID: 51, GroupCode: "wechat", AccountID: "11", ConversationID: "private", Direction: "inbound", SenderID: "customer", Content: "other platform", MsgID: "context-private-6", SentAt: occurredAt},
		{TenantID: 51, GroupCode: "telegram", AccountID: "11", ConversationID: "other conversation", Direction: "inbound", SenderID: "customer", Content: "other conversation", MsgID: "context-private-7", SentAt: occurredAt},
	}
	for index := range rows {
		if err := database.WithContext(tenant.OnlyTenant(context.Background(), rows[index].TenantID)).Create(&rows[index]).Error; err != nil {
			t.Fatal(err)
		}
	}
	privateMessages, err := repository.ListRecentCustomerMessages(ctx, &rows[2], 20)
	if err != nil || len(privateMessages) != 3 {
		t.Fatalf("私聊上下文必须仅含同租户、平台、账号、会话和客户的双向消息: count=%d error=%v", len(privateMessages), err)
	}
	if privateMessages[0].ID != rows[2].ID || privateMessages[1].ID != rows[1].ID || privateMessages[2].ID != rows[0].ID {
		t.Fatalf("历史查询应按最新优先稳定排序且只包含允许来源: %+v", privateMessages)
	}

	groupOrigin := model.MessageHub{TenantID: 51, GroupCode: "telegram", AccountID: "11", ConversationID: "group-conversation", GroupID: "group-1", IsGroup: true, Direction: "inbound", SenderID: "member-a", Content: "group trigger", MsgID: "context-group-trigger", SentAt: occurredAt, OccurredAt: timePointer(occurredAt)}
	groupRows := []model.MessageHub{
		{TenantID: 51, GroupCode: "telegram", AccountID: "11", ConversationID: groupOrigin.ConversationID, GroupID: groupOrigin.GroupID, IsGroup: true, Direction: "inbound", SenderID: "member-a", Content: "same author history", MsgID: "context-group-same-author", SentAt: occurredAt.Add(-time.Minute)},
		{TenantID: 51, GroupCode: "telegram", AccountID: "11", ConversationID: groupOrigin.ConversationID, GroupID: groupOrigin.GroupID, IsGroup: true, Direction: "inbound", SenderID: "member-b", Content: "other author", MsgID: "context-group-other-author", SentAt: occurredAt.Add(-2 * time.Minute)},
		{TenantID: 51, GroupCode: "telegram", AccountID: "11", ConversationID: groupOrigin.ConversationID, GroupID: groupOrigin.GroupID, IsGroup: true, Direction: "outbound", SenderID: "agent", Content: "group outbound", MsgID: "context-group-outbound", SentAt: occurredAt.Add(-3 * time.Minute)},
	}
	for index := range groupRows {
		if err := database.WithContext(ctx).Create(&groupRows[index]).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := database.WithContext(ctx).Create(&groupOrigin).Error; err != nil {
		t.Fatal(err)
	}
	groupMessages, err := repository.ListRecentCustomerMessages(ctx, &groupOrigin, 20)
	if err != nil || len(groupMessages) != 2 {
		t.Fatalf("群上下文必须仅含触发者入站消息: count=%d error=%v", len(groupMessages), err)
	}
	for _, message := range groupMessages {
		if message.SenderID != groupOrigin.SenderID || message.Direction != "inbound" {
			t.Fatalf("群上下文混入其他作者或方向: %+v", message)
		}
	}
}

func TestMessageHubHistory_InboundCustomerMessagesExcludeOutboundAndPreserveLimit(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{})
	repository := NewMessageHubRepositoryWithDB(database)
	ctx := tenant.OnlyTenant(context.Background(), 53)
	occurredAt := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	rows := []model.MessageHub{
		{TenantID: 53, GroupCode: "wechat", AccountID: "11", ConversationID: "private", Direction: "inbound", SenderID: "customer", ReceiverID: "agent", Content: "old inbound", MsgID: "inbound-1", SentAt: occurredAt.Add(-time.Hour), OccurredAt: timePointer(occurredAt.Add(-time.Hour))},
		{TenantID: 53, GroupCode: "wechat", AccountID: "11", ConversationID: "private", Direction: "outbound", SenderID: "agent", ReceiverID: "customer", Content: "bot reply", MsgID: "outbound-1", SentAt: occurredAt.Add(-30 * time.Minute), OccurredAt: timePointer(occurredAt.Add(-30 * time.Minute))},
		{TenantID: 53, GroupCode: "wechat", AccountID: "11", ConversationID: "private", Direction: "inbound", SenderID: "customer", ReceiverID: "agent", Content: "trigger", MsgID: "inbound-2", SentAt: occurredAt, OccurredAt: timePointer(occurredAt)},
	}
	for index := range rows {
		if err := database.WithContext(ctx).Create(&rows[index]).Error; err != nil {
			t.Fatal(err)
		}
	}
	for index := 0; index < 100; index++ {
		row := model.MessageHub{TenantID: 53, GroupCode: "wechat", AccountID: "11", ConversationID: "private", Direction: "outbound", SenderID: "agent", ReceiverID: "customer", Content: "filler", MsgID: fmt.Sprintf("outbound-filler-%d", index), SentAt: occurredAt.Add(time.Duration(index+1) * time.Second), OccurredAt: timePointer(occurredAt.Add(time.Duration(index+1) * time.Second))}
		if err := database.WithContext(ctx).Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	messages, err := repository.ListRecentCustomerInboundMessages(ctx, &rows[2], 2)
	if err != nil || len(messages) != 2 {
		t.Fatalf("inbound-only history must not let outbound messages occupy the window: count=%d err=%v", len(messages), err)
	}
	if messages[0].ID != rows[2].ID || messages[1].ID != rows[0].ID {
		t.Fatalf("unexpected inbound-only ordering: %+v", messages)
	}
	groupOrigin := model.MessageHub{TenantID: 53, GroupCode: "wechat", AccountID: "11", ConversationID: "group", GroupID: "g1", IsGroup: true, Direction: "inbound", SenderID: "member", ReceiverID: "group", Content: "group trigger", MsgID: "group-inbound", SentAt: occurredAt, OccurredAt: timePointer(occurredAt)}
	if err := database.WithContext(ctx).Create(&groupOrigin).Error; err != nil {
		t.Fatal(err)
	}
	groupOther := model.MessageHub{TenantID: 53, GroupCode: "wechat", AccountID: "11", ConversationID: "group", GroupID: "g1", IsGroup: true, Direction: "inbound", SenderID: "other", ReceiverID: "group", Content: "other member", MsgID: "group-other", SentAt: occurredAt.Add(-time.Minute), OccurredAt: timePointer(occurredAt.Add(-time.Minute))}
	if err := database.WithContext(ctx).Create(&groupOther).Error; err != nil {
		t.Fatal(err)
	}
	groupMessages, err := repository.ListRecentCustomerInboundMessages(ctx, &groupOrigin, 20)
	if err != nil || len(groupMessages) != 1 || groupMessages[0].ID != groupOrigin.ID {
		t.Fatalf("group inbound context must stay scoped to trigger sender: %+v err=%v", groupMessages, err)
	}
}
