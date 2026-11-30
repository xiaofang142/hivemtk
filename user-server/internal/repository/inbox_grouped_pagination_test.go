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
			TenantID: 1, Platform: "qq", AccountID: "11", ConversationID: "same-group",
			CustomerID: "u1", Status: model.InboxStatusUnread, LastMessageSeq: &seq1,
			LastMessageAt: &now, LastActivityAt: &now,
		},
		{
			TenantID: 1, Platform: "qq", AccountID: "11", ConversationID: "same-group",
			CustomerID: "u2", Status: model.InboxStatusUnread, LastMessageSeq: &seq2,
			LastMessageAt: &now, LastActivityAt: &now,
		},
		{
			TenantID: 1, Platform: "qq", AccountID: "11", ConversationID: "single-1",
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
