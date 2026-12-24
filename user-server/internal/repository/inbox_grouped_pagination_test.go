package repository

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
)

// TestInboxGroupedPagination_FoldsBeforePage 群聊同一会话多行不能跨页重复成多张卡。
func TestInboxGroupedPagination_FoldsBeforePage(t *testing.T) {
	db := setupHubFullTestDB(t)
	r := NewInboxConversationRepositoryWithDB(db)
	ctx := context.Background()

	seq1, seq2, seqSingle := int64(10), int64(11), int64(2)
	now := time.Now()
	rows := []*model.InboxConversation{
		{
			TenantID: 1, GroupCode: "qq", AccountID: "11", ConversationID: "same-group",
			CustomerID: "u1", Status: model.InboxStatusUnread, LastMessageSeq: &seq1,
			LastMessageAt: &now, LastActivityAt: &now,
		},
		{
			TenantID: 1, GroupCode: "qq", AccountID: "11", ConversationID: "same-group",
			CustomerID: "u2", Status: model.InboxStatusUnread, LastMessageSeq: &seq2,
			LastMessageAt: &now, LastActivityAt: &now,
		},
		{
			TenantID: 1, GroupCode: "qq", AccountID: "11", ConversationID: "single-1",
			CustomerID: "u3", Status: model.InboxStatusUnread, LastMessageSeq: &seqSingle,
			LastMessageAt: &now, LastActivityAt: &now,
		},
	}
	for _, row := range rows {
		if err := db.Create(row).Error; err != nil {
			t.Fatalf("seed: %v", err)
		}
	}

	page1, total, err := r.ListByQuery(ctx, InboxConversationQuery{
		Grouped: true, Page: 1, PageSize: 1,
		OrderBy: "seq_desc",
	})
	if err != nil {
		t.Fatalf("grouped page1: %v", err)
	}
	if total != 2 {
		t.Fatalf("折叠后应为 2 张卡（1 群 + 1 单聊），实际 total=%d", total)
	}
	if len(page1) != 1 {
		t.Fatalf("每页应只返回 1 张卡，实际 %d", len(page1))
	}
	if page1[0].ConversationType != "group" || page1[0].ConversationID != "same-group" {
		t.Fatalf("第一张卡应为群代表卡，实际 %+v", page1[0])
	}
	if len(page1[0].ConversationIDs) != 1 {
		t.Fatalf("服务端折叠应聚合会话 ID，实际 %v", page1[0].ConversationIDs)
	}

	page2, total2, err := r.ListByQuery(ctx, InboxConversationQuery{
		Grouped: true, Page: 2, PageSize: 1,
		OrderBy: "seq_desc",
	})
	if err != nil {
		t.Fatalf("grouped page2: %v", err)
	}
	if total2 != 2 || len(page2) != 1 || page2[0].ConversationType == "group" {
		t.Fatalf("第二页应是剩下的单聊卡，实际 total=%d list=%+v", total2, page2)
	}
}

// TestInboxGroupedPagination_EffectiveSeqBeatsDerived 派生序号不得盖过真实客户端序号，
// 且同一稳定群键的不同通知标题必须折叠成一张卡、代表卡取真实序号最高的那条。
func TestInboxGroupedPagination_EffectiveSeqBeatsDerived(t *testing.T) {
	db := setupHubFullTestDB(t)
	r := NewInboxConversationRepositoryWithDB(db)
	ctx := context.Background()

	derivedSeq, realSeq, oldSeq := int64(20800), int64(573), int64(100)
	oldTime := time.Now().Add(-2 * time.Hour)
	newTime := time.Now().Add(-time.Hour)
	legacyConv, stableConv := "群A", "0|qq|g:ranker_group"
	legacyRows := []*model.InboxConversation{
		{TenantID: 1, GroupCode: "qq", AccountID: "11", ConversationID: legacyConv, CustomerID: "u1",
			Status: model.InboxStatusUnread, LastMessageSeq: &derivedSeq, LastMessageAt: &oldTime},
		{TenantID: 1, GroupCode: "qq", AccountID: "11", ConversationID: legacyConv, CustomerID: "u2",
			Status: model.InboxStatusUnread, LastMessageSeq: &derivedSeq, LastMessageAt: &oldTime},
	}
	newRow := &model.InboxConversation{TenantID: 1, GroupCode: "qq", AccountID: "11",
		ConversationID: stableConv, CustomerID: "u3", Status: model.InboxStatusUnread,
		LastMessageSeq: &realSeq, LastMessageAt: &newTime}
	for _, row := range append(legacyRows, newRow) {
		if err := db.Create(row).Error; err != nil {
			t.Fatalf("seed inbox: %v", err)
		}
	}
	hubs := []*model.MessageHub{
		{TenantID: 1, GroupCode: "qq", AccountID: "11", ConversationID: stableConv, MsgID: "hub-old",
			Direction: "inbound", Status: "received", MsgType: "text", SenderID: "u1",
			SentAt: oldTime, OccurredAt: &oldTime, ClientSeq: &oldSeq, SeqDerived: false,
			ConversationKey: stableConv, GroupID: "grp-1", IsGroup: true,
			Extra: model.JSONMap{"group_name": legacyConv}},
		{TenantID: 1, GroupCode: "qq", AccountID: "11", ConversationID: stableConv, MsgID: "hub-new",
			Direction: "inbound", Status: "received", MsgType: "text", SenderID: "u3",
			SentAt: newTime, OccurredAt: &newTime, ClientSeq: &realSeq, SeqDerived: false,
			ConversationKey: stableConv, GroupID: "grp-1", IsGroup: true,
			Extra: model.JSONMap{"group_name": "新标题"}},
		{TenantID: 1, GroupCode: "qq", AccountID: "11", ConversationID: legacyConv, MsgID: "hub-derived",
			Direction: "inbound", Status: "received", MsgType: "text", SenderID: "u2",
			SentAt: oldTime, OccurredAt: &oldTime, ClientSeq: &derivedSeq, SeqDerived: true,
			GroupID: "grp-1", IsGroup: true, Extra: model.JSONMap{"group_name": legacyConv}},
	}
	for _, hub := range hubs {
		if err := db.Create(hub).Error; err != nil {
			t.Fatalf("seed hub: %v", err)
		}
	}

	list, total, err := r.ListByQuery(ctx, InboxConversationQuery{
		Grouped: true, Page: 1, PageSize: 20, OrderBy: "seq_desc",
	})
	if err != nil {
		t.Fatalf("grouped list: %v", err)
	}
	if total != 1 || len(list) != 1 {
		t.Fatalf("同一稳定群键应折叠为 1 张卡，实际 total=%d len=%d", total, len(list))
	}
	card := list[0]
	if card.ConversationID != stableConv {
		t.Fatalf("代表卡应取真实序号最高的稳定会话，实际 %q", card.ConversationID)
	}
	if card.LastMessageSeq == nil || *card.LastMessageSeq != realSeq {
		t.Fatalf("代表卡序号应为真实 %d，实际 %v", realSeq, card.LastMessageSeq)
	}
	if card.GroupName != "新标题" {
		t.Fatalf("展示名应取最新通知标题，实际 %q", card.GroupName)
	}
}
