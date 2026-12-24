package repository

// web_embed 会话定位读侧与失败轨迹写回（2026-11-05 五层审计下沉后的回归）。
// 原查询/写回在 service 侧用 dbUtil.GetDB() 直写；下沉到仓储后行为口径必须保持不变。

import (
	"context"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func setupWebEmbedRepoTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db := testutil.NewTestDB(t, &model.CustomerSession{}, &model.SessionMessage{}, &model.MessageHub{})
	for _, table := range []string{"session_messages", "customer_sessions", "message_hub"} {
		if err := db.Exec("DELETE FROM " + table).Error; err != nil {
			t.Fatalf("清空 %s: %v", table, err)
		}
	}
	return db
}

// 出站直投只认「会话键 + 渠道账号」同时命中的那一条：同账号下有多个访客，
// 回退到"最近一条未结束会话"会把 A 访客的回复投给 B 访客。
func TestFindDeliverableWebEmbedSession_RequiresSessionAndAccount(t *testing.T) {
	db := setupWebEmbedRepoTestDB(t)
	repo := &MessageHubRepository{db: db}
	ctx := context.Background()
	now := time.Now()

	older := &model.CustomerSession{
		SessionID: "sess-old", GroupCode: model.PlatformWebEmbed, AccountID: "acc-1",
		Status: model.SessionStatusWaiting, LastMessageAt: &now,
	}
	if err := db.Create(older).Error; err != nil {
		t.Fatalf("seed older: %v", err)
	}
	newerAt := now.Add(time.Minute)
	newer := &model.CustomerSession{
		SessionID: "sess-new", GroupCode: model.PlatformWebEmbed, AccountID: "acc-1",
		Status: model.SessionStatusHumanHandling, LastMessageAt: &newerAt,
	}
	if err := db.Create(newer).Error; err != nil {
		t.Fatalf("seed newer: %v", err)
	}
	other := &model.CustomerSession{
		SessionID: "sess-other", GroupCode: model.PlatformWebEmbed, AccountID: "acc-2",
		Status: model.SessionStatusHumanHandling, LastMessageAt: &newerAt,
	}
	if err := db.Create(other).Error; err != nil {
		t.Fatalf("seed other: %v", err)
	}

	// 1) 精确命中：按 chat session_id + 账号取，不受排序影响
	got, err := repo.FindDeliverableWebEmbedSession(ctx, "sess-old", "acc-1")
	if err != nil || got == nil || got.SessionID != "sess-old" {
		t.Fatalf("精确命中失败: got=%+v err=%v", got, err)
	}

	// 2) 会话键未命中：不得回退到该账号最近会话
	if got, err := repo.FindDeliverableWebEmbedSession(ctx, "missing", "acc-1"); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("会话键未命中必须 not found，got=%+v err=%v", got, err)
	}

	// 3) 会话键为空：不得回退
	if got, err := repo.FindDeliverableWebEmbedSession(ctx, "", "acc-1"); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("会话键为空必须 not found，got=%+v err=%v", got, err)
	}

	// 4) 会话属于其他账号：不得跨账号投递
	if got, err := repo.FindDeliverableWebEmbedSession(ctx, "sess-other", "acc-1"); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("跨账号会话必须 not found，got=%+v err=%v", got, err)
	}

	// 5) 账号为空：不得只凭会话键命中
	if got, err := repo.FindDeliverableWebEmbedSession(ctx, "sess-old", ""); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("账号为空必须 not found，got=%+v err=%v", got, err)
	}
}

func TestUpdateHubExtra_PreservesStatus(t *testing.T) {
	db := setupWebEmbedRepoTestDB(t)
	repo := &MessageHubRepository{db: db}
	ctx := context.Background()

	hub := &model.MessageHub{
		GroupCode: "web_embed", AccountID: "acc-1", MsgID: "msg-1",
		Direction: "outbound", Status: "pending", Content: "hi",
	}
	if err := db.Create(hub).Error; err != nil {
		t.Fatalf("seed hub: %v", err)
	}

	if err := repo.UpdateHubExtra(ctx, hub.ID, model.JSONMap{"web_embed_error": "boom"}); err != nil {
		t.Fatalf("UpdateHubExtra: %v", err)
	}

	var got model.MessageHub
	if err := db.First(&got, hub.ID).Error; err != nil {
		t.Fatalf("回读 hub: %v", err)
	}
	if got.Status != "pending" {
		t.Fatalf("失败轨迹写回不得改 status，得到 %q", got.Status)
	}
	if got.Extra["web_embed_error"] != "boom" {
		t.Fatalf("extra 未写回: %+v", got.Extra)
	}
}
