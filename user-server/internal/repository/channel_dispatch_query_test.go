package repository

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestChannelGroupRepository_GetByCode(t *testing.T) {
	db := testutil.NewTestDB(t, &model.ChannelGroup{})
	repo := NewChannelGroupRepositoryWithDB(db)
	ctx := context.Background()

	if err := db.Create(&model.ChannelGroup{TenantID: 0, Name: "wx", Code: "dispatch-wx", Enabled: true}).Error; err != nil {
		t.Fatalf("seed: %v", err)
	}

	got, err := repo.GetByCode(ctx, "dispatch-wx")
	if err != nil || got == nil || got.Code != "dispatch-wx" {
		t.Fatalf("命中失败: got=%+v err=%v", got, err)
	}
	missing, err := repo.GetByCode(ctx, "not-exist")
	if err != nil || missing != nil {
		t.Fatalf("未命中应 (nil,nil): got=%+v err=%v", missing, err)
	}
}

func TestInboxConversationRepository_FindLatestByPlatformAndPeer(t *testing.T) {
	db := testutil.NewTestDB(t, &model.InboxConversation{})
	repo := NewInboxConversationRepositoryWithDB(db)
	ctx := context.Background()

	// 同平台同会话两条，按 id DESC 应取最新；不同平台/租户不得混入。
	rows := []model.InboxConversation{
		{TenantID: 1, GroupCode: "wecom", AccountID: "1", CustomerID: "c1", ConversationID: "conv-1", Status: "open"},
		{TenantID: 1, GroupCode: "wecom", AccountID: "2", CustomerID: "c1", ConversationID: "conv-1", Status: "open"},
		{TenantID: 2, GroupCode: "wecom", AccountID: "9", CustomerID: "c1", ConversationID: "conv-1", Status: "open"},
		{TenantID: 1, GroupCode: "telegram", AccountID: "3", CustomerID: "c1", ConversationID: "conv-1", Status: "open"},
	}
	for i := range rows {
		if err := db.Create(&rows[i]).Error; err != nil {
			t.Fatalf("seed %d: %v", i, err)
		}
	}

	got, err := repo.FindLatestByPlatformAndPeer(ctx, 1, "wecom", "conv-1", "conv-1")
	if err != nil || got == nil || got.AccountID != "2" {
		t.Fatalf("会话键最新命中失败: got=%+v err=%v", got, err)
	}
	// 客户键分支：无 conversation_id 时按 customer_id 查，不得取到别租户/平台。
	got, err = repo.FindLatestByPlatformAndPeer(ctx, 1, "wecom", "", "c1")
	if err != nil || got == nil || got.TenantID != 1 || got.GroupCode != "wecom" {
		t.Fatalf("客户键命中失败: got=%+v err=%v", got, err)
	}
	// 反例：未命中返回 gorm.ErrRecordNotFound（由调用方 swallow），不返回别的会话。
	got, err = repo.FindLatestByPlatformAndPeer(ctx, 1, "wecom", "no-such", "no-such")
	if err == nil || got != nil {
		t.Fatalf("未命中应报错+nil: got=%+v err=%v", got, err)
	}
}
