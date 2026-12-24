package repository

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

func setupMessageRetentionTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOff)
	t.Cleanup(func() { tenant.SetMode(previous) })
	db := testutil.NewTestDB(t,
		&model.MessageHub{}, &model.SessionMessage{}, &model.WebhookEvent{},
		&model.InboxConversation{}, &model.CustomerSession{}, &model.RetentionArchive{})
	if db == nil {
		t.Fatal("测试库不可达")
	}
	return db
}

func seedRetentionHub(t *testing.T, db *gorm.DB, tenantID uint, conversationID, direction, status string, isRead bool, createdAt time.Time, label string) model.MessageHub {
	t.Helper()
	row := model.MessageHub{
		TenantID:       tenantID,
		GroupCode:      "retention-test",
		AccountID:      "acc",
		MsgID:          fmt.Sprintf("%s-%d-%s", label, tenantID, conversationID),
		Direction:      direction,
		Status:         status,
		MsgType:        "text",
		ConversationID: conversationID,
		IsRead:         isRead,
		SentAt:         createdAt,
		CreatedAt:      createdAt,
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatalf("写入 message_hub %s: %v", label, err)
	}
	return row
}

func seedRetentionSessionMessage(t *testing.T, db *gorm.DB, tenantID uint, sessionID string, createdAt time.Time, label string) model.SessionMessage {
	t.Helper()
	row := model.SessionMessage{
		TenantID: tenantID, SessionID: sessionID, SenderType: "customer",
		Content: label, CreatedAt: createdAt,
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatalf("写入 session_messages %s: %v", label, err)
	}
	return row
}

func seedRetentionInboxConversation(t *testing.T, db *gorm.DB, tenantID uint, customerID, conversationID string, createdAt time.Time, deletedAt *time.Time) model.InboxConversation {
	t.Helper()
	row := model.InboxConversation{
		TenantID: tenantID, GroupCode: "retention-test", AccountID: "acc-" + conversationID,
		CustomerID: customerID, ConversationID: conversationID,
		CreatedAt: createdAt, UpdatedAt: createdAt,
	}
	if deletedAt != nil {
		row.DeletedAt = gorm.DeletedAt{Time: *deletedAt, Valid: true}
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatalf("写入 inbox_conversations %s: %v", conversationID, err)
	}
	return row
}

func countRetentionRows(t *testing.T, db *gorm.DB, m any, where string, args ...any) int64 {
	t.Helper()
	var n int64
	q := db.Unscoped().Model(m)
	if where != "" {
		q = q.Where(where, args...)
	}
	if err := q.Count(&n).Error; err != nil {
		t.Fatalf("计数 %T: %v", m, err)
	}
	return n
}

func TestArchiveAndDeleteBeforeBatch_ProtectsActiveOutboundUnreadAndLastMessage(t *testing.T) {
	db := setupMessageRetentionTestDB(t)
	repo := NewMessageRetentionRepositoryWithDB(db)
	ctx := tenant.ContextWithDefault(context.Background())
	now := time.Now().Truncate(time.Microsecond)
	cutoff := now.AddDate(0, 0, -365)
	old := cutoff.Add(-time.Hour)

	seedRetentionHub(t, db, 1, "conv-a", "inbound", "pending", true, old, "inbound-read")
	seedRetentionHub(t, db, 1, "conv-a", "inbound", "pending", false, old, "inbound-unread")
	seedRetentionHub(t, db, 1, "conv-a", "outbound", "pending", true, old, "outbound-pending")
	seedRetentionHub(t, db, 1, "conv-a", "outbound", "inflight", true, old, "outbound-inflight")
	seedRetentionHub(t, db, 1, "conv-a", "outbound", "committing", true, old, "outbound-committing")
	seedRetentionHub(t, db, 1, "conv-a", "outbound", "unknown", true, old, "outbound-unknown")
	delivered := seedRetentionHub(t, db, 1, "conv-a", "outbound", "delivered", true, old, "outbound-delivered")
	seedRetentionHub(t, db, 1, "conv-a", "outbound", "failed", true, old, "outbound-failed")
	seedRetentionHub(t, db, 1, "conv-a", "inbound", "pending", true, now.Add(-time.Hour), "inbound-new")
	seedRetentionHub(t, db, 2, "conv-a", "inbound", "pending", true, old, "other-tenant")

	seedRetentionInboxConversation(t, db, 1, "cust-a", "conv-a", now, nil)
	if err := db.Model(&model.InboxConversation{}).Where("tenant_id = ? AND conversation_id = ?", 1, "conv-a").
		Update("last_message_id", delivered.ID).Error; err != nil {
		t.Fatal(err)
	}

	deleted, err := repo.ArchiveAndDeleteBeforeBatch(ctx, model.MessageHub{}, "created_at", cutoff, 100)
	if err != nil {
		t.Fatalf("归档删除失败: %v", err)
	}
	if deleted != 2 {
		t.Fatalf("删除行数 = %d, want 2（仅已读入站与 failed）", deleted)
	}
	for _, label := range []string{"outbound-pending", "outbound-inflight", "outbound-committing", "outbound-unknown", "inbound-unread", "outbound-delivered"} {
		var n int64
		if err := db.Unscoped().Model(&model.MessageHub{}).
			Where("tenant_id = ? AND msg_id LIKE ?", 1, label+"-%").Count(&n).Error; err != nil {
			t.Fatal(err)
		}
		if n != 1 {
			t.Errorf("%s 被误删 = %d, want 保留 1", label, n)
		}
	}
	if n := countRetentionRows(t, db, &model.MessageHub{}, "tenant_id = ?", 1); n != 7 {
		t.Errorf("租户1剩余 = %d, want 7（5 保护 + 最后消息 + 窗内）", n)
	}
	if n := countRetentionRows(t, db, &model.MessageHub{}, "tenant_id = ?", 2); n != 1 {
		t.Errorf("租户2被误删 = %d, want 1", n)
	}
	if n := countRetentionRows(t, db, &model.RetentionArchive{}, "source_table = ?", "message_hub"); n != 2 {
		t.Errorf("归档行数 = %d, want 2", n)
	}
	var archives []model.RetentionArchive
	if err := db.Where("source_table = ?", "message_hub").Order("id").Find(&archives).Error; err != nil {
		t.Fatal(err)
	}
	for _, archive := range archives {
		if archive.TenantID != 1 || !strings.Contains(archive.RowData, "\"direction\"") {
			t.Errorf("归档内容不完整: tenant=%d payload=%s", archive.TenantID, archive.RowData)
		}
	}
}

func TestArchiveAndDeleteBeforeBatch_WebhookOnlyProcessed(t *testing.T) {
	db := setupMessageRetentionTestDB(t)
	repo := NewMessageRetentionRepositoryWithDB(db)
	ctx := tenant.ContextWithDefault(context.Background())
	now := time.Now().Truncate(time.Microsecond)
	cutoff := now.AddDate(0, 0, -30)
	old := cutoff.Add(-time.Hour)

	for _, row := range []model.WebhookEvent{
		{TenantID: 1, GroupCode: "p", EventID: "done-old", Processed: true, CreatedAt: old},
		{TenantID: 1, GroupCode: "p", EventID: "queued-old", Processed: false, CreatedAt: old},
		{TenantID: 1, GroupCode: "p", EventID: "dead-old", Processed: false, DeadLetteredAt: &old, CreatedAt: old},
		{TenantID: 1, GroupCode: "p", EventID: "done-new", Processed: true, CreatedAt: now.Add(-time.Hour)},
	} {
		row := row
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("写入 webhook_events %s: %v", row.EventID, err)
		}
	}

	deleted, err := repo.ArchiveAndDeleteBeforeBatch(ctx, model.WebhookEvent{}, "created_at", cutoff, 100)
	if err != nil || deleted != 1 {
		t.Fatalf("删除 = %d err=%v, want 1 条已处理旧事件", deleted, err)
	}
	for _, eventID := range []string{"queued-old", "dead-old", "done-new"} {
		var n int64
		if err := db.Model(&model.WebhookEvent{}).Where("event_id = ?", eventID).Count(&n).Error; err != nil || n != 1 {
			t.Errorf("%s 被误删或计数失败: n=%d err=%v", eventID, n, err)
		}
	}
	if n := countRetentionRows(t, db, &model.RetentionArchive{}, "source_table = ?", "webhook_events"); n != 1 {
		t.Errorf("归档行数 = %d, want 1", n)
	}
}

func TestArchiveAndDeleteBeforeBatch_InboxOnlySoftDeleted(t *testing.T) {
	db := setupMessageRetentionTestDB(t)
	repo := NewMessageRetentionRepositoryWithDB(db)
	ctx := tenant.ContextWithDefault(context.Background())
	now := time.Now().Truncate(time.Microsecond)
	cutoff := now.AddDate(0, 0, -365)
	old := cutoff.Add(-time.Hour)
	oldDeleted := old
	recentDeleted := now.Add(-time.Hour)

	seedRetentionInboxConversation(t, db, 1, "cust-active", "conv-active", old, nil)
	seedRetentionInboxConversation(t, db, 1, "cust-deleted", "conv-deleted", old, &oldDeleted)
	seedRetentionInboxConversation(t, db, 1, "cust-recent", "conv-recent", old, &recentDeleted)

	deleted, err := repo.ArchiveAndDeleteBeforeBatch(ctx, model.InboxConversation{}, "deleted_at", cutoff, 100)
	if err != nil || deleted != 1 {
		t.Fatalf("删除 = %d err=%v, want 1 条过期软删会话", deleted, err)
	}
	var survivors []string
	if err := db.Unscoped().Model(&model.InboxConversation{}).Order("conversation_id").Pluck("conversation_id", &survivors).Error; err != nil {
		t.Fatal(err)
	}
	if strings.Join(survivors, ",") != "conv-active,conv-recent" {
		t.Fatalf("存活会话 = %v, want 活跃 + 近期软删", survivors)
	}
}

func TestArchiveAndDeleteBeforeBatch_RejectsUnapprovedModelAndMissingTenant(t *testing.T) {
	db := setupMessageRetentionTestDB(t)
	repo := NewMessageRetentionRepositoryWithDB(db)
	if _, err := repo.ArchiveAndDeleteBeforeBatch(tenant.ContextWithDefault(context.Background()), model.APILog{}, "created_at", time.Now(), 10); err == nil {
		t.Error("未登记模型必须拒绝")
	}
	if _, err := repo.ArchiveAndDeleteBeforeBatch(context.Background(), model.MessageHub{}, "created_at", time.Now(), 10); err == nil {
		t.Error("缺租户上下文必须拒绝")
	}
	systemCtx := tenant.WithSystemScope(tenant.ContextWithDefault(context.Background()))
	if _, err := repo.ArchiveAndDeleteBeforeBatch(systemCtx, model.MessageHub{}, "created_at", time.Now(), 10); err == nil {
		t.Error("系统作用域必须拒绝")
	}
	if _, err := repo.CountBefore(tenant.ContextWithDefault(context.Background()), model.MessageHub{}, "sent_at", time.Now()); err == nil {
		t.Error("错时间列必须拒绝")
	}
}

func TestPurge_DryRunThenRealByConversation(t *testing.T) {
	db := setupMessageRetentionTestDB(t)
	repo := NewMessageRetentionRepositoryWithDB(db)
	ctx := tenant.ContextWithDefault(context.Background())
	now := time.Now().Truncate(time.Microsecond)
	old := now.AddDate(0, 0, -400)

	seedRetentionHub(t, db, 1, "conv-purge", "inbound", "pending", true, old, "purge-inbound")
	seedRetentionHub(t, db, 1, "conv-purge", "inbound", "pending", false, old, "purge-unread")
	seedRetentionHub(t, db, 1, "conv-purge", "outbound", "pending", true, old, "purge-pending")
	seedRetentionHub(t, db, 1, "conv-purge", "outbound", "delivered", true, old, "purge-delivered")
	seedRetentionHub(t, db, 1, "conv-keep", "inbound", "pending", true, old, "keep-inbound")
	seedRetentionHub(t, db, 2, "conv-purge", "inbound", "pending", true, old, "other-tenant")
	seedRetentionSessionMessage(t, db, 1, "conv-purge", old, "session-purge")
	seedRetentionSessionMessage(t, db, 1, "conv-keep", old, "session-keep")
	seedRetentionInboxConversation(t, db, 1, "cust-purge", "conv-purge", old, nil)
	seedRetentionInboxConversation(t, db, 1, "cust-keep", "conv-keep", old, nil)

	dry, err := repo.Purge(ctx, MessagePurgeTarget{ConversationID: "conv-purge"}, true, 100)
	if err != nil {
		t.Fatalf("dry-run: %v", err)
	}
	if !dry.DryRun || dry.MessageHub != 3 || dry.ProtectedMessages != 1 || dry.SessionMessages != 1 || dry.InboxConversations != 1 || dry.Archived != 0 {
		t.Fatalf("dry-run 计数不符: %+v", dry)
	}
	if n := countRetentionRows(t, db, &model.MessageHub{}, "tenant_id = ?", 1); n != 5 {
		t.Fatalf("dry-run 不得删除，剩余 = %d, want 5", n)
	}
	if n := countRetentionRows(t, db, &model.RetentionArchive{}, ""); n != 0 {
		t.Fatalf("dry-run 不得归档，实际 = %d", n)
	}

	real, err := repo.Purge(ctx, MessagePurgeTarget{ConversationID: "conv-purge"}, false, 2)
	if err != nil {
		t.Fatalf("real: %v", err)
	}
	if real.MessageHub != 3 || real.SessionMessages != 1 || real.InboxConversations != 1 || real.Archived != 5 {
		t.Fatalf("实际清理计数不符: %+v", real)
	}
	if n := countRetentionRows(t, db, &model.MessageHub{}, "tenant_id = ? AND conversation_id = ? AND status = ?", 1, "conv-purge", "pending"); n != 1 {
		t.Errorf("出站 pending 被误删 = %d, want 保留 1", n)
	}
	if n := countRetentionRows(t, db, &model.MessageHub{}, "tenant_id = ? AND conversation_id = ?", 1, "conv-keep"); n != 1 {
		t.Errorf("其他会话被误删 = %d, want 1", n)
	}
	if n := countRetentionRows(t, db, &model.MessageHub{}, "tenant_id = ?", 2); n != 1 {
		t.Errorf("其他租户被误删 = %d, want 1", n)
	}
	if n := countRetentionRows(t, db, &model.SessionMessage{}, "session_id = ?", "conv-keep"); n != 1 {
		t.Errorf("其他会话 session_messages 被误删 = %d, want 1", n)
	}
	if n := countRetentionRows(t, db, &model.InboxConversation{}, "conversation_id = ?", "conv-keep"); n != 1 {
		t.Errorf("其他收件箱会话被误删 = %d, want 1", n)
	}
	if n := countRetentionRows(t, db, &model.RetentionArchive{}, ""); n != 5 {
		t.Errorf("归档行数 = %d, want 5（3 hub + 1 session + 1 inbox）", n)
	}
}

func TestPurge_ByCustomerMapsCustomerSessions(t *testing.T) {
	db := setupMessageRetentionTestDB(t)
	repo := NewMessageRetentionRepositoryWithDB(db)
	ctx := tenant.ContextWithDefault(context.Background())
	now := time.Now().Truncate(time.Microsecond)
	old := now.AddDate(0, 0, -400)

	seedRetentionInboxConversation(t, db, 1, "cust-map", "conv-map", old, nil)
	for _, session := range []model.CustomerSession{
		{TenantID: 1, SessionID: "sess_douyin_acc_cust-map", GroupCode: "retention-test", AccountID: "acc", UserID: "cust-map", OneID: "retention-test:cust-map", LastMessageAt: &now},
		{TenantID: 1, SessionID: "sess-unrelated", GroupCode: "retention-test", AccountID: "acc", UserID: "cust-other", OneID: "retention-test:cust-other", LastMessageAt: &now},
	} {
		row := session
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("写入 customer_sessions %s: %v", row.SessionID, err)
		}
	}
	seedRetentionSessionMessage(t, db, 1, "sess_douyin_acc_cust-map", old, "mapped-session")
	seedRetentionSessionMessage(t, db, 1, "sess-unrelated", old, "unrelated-session")

	result, err := repo.Purge(ctx, MessagePurgeTarget{CustomerID: "cust-map"}, false, 100)
	if err != nil {
		t.Fatalf("按客户清理: %v", err)
	}
	if result.SessionMessages != 1 {
		t.Fatalf("session_messages 清理数 = %d, want 1（经 customer_session 映射补齐）", result.SessionMessages)
	}
	if n := countRetentionRows(t, db, &model.SessionMessage{}, "session_id = ?", "sess-unrelated"); n != 1 {
		t.Errorf("其他客户的会话消息被误删 = %d, want 1", n)
	}
}

func TestPurge_ByConversationMapsBridgeSessionWithinSameAccount(t *testing.T) {
	db := setupMessageRetentionTestDB(t)
	repo := NewMessageRetentionRepositoryWithDB(db)
	ctx := tenant.ContextWithDefault(context.Background())
	now := time.Now().Truncate(time.Microsecond)
	old := now.AddDate(0, 0, -400)

	seedRetentionInboxConversation(t, db, 1, "cust-bridge", "conv-bridge", old, nil)
	for _, session := range []model.CustomerSession{
		{TenantID: 1, SessionID: "sess_bridge_same_account", GroupCode: "retention-test", AccountID: "acc-conv-bridge", UserID: "cust-bridge", LastMessageAt: &now},
		{TenantID: 1, SessionID: "sess_bridge_other_account", GroupCode: "retention-test", AccountID: "acc-other", UserID: "cust-bridge", LastMessageAt: &now},
	} {
		row := session
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("写入 customer_sessions %s: %v", row.SessionID, err)
		}
	}
	seedRetentionSessionMessage(t, db, 1, "sess_bridge_same_account", old, "same-account")
	seedRetentionSessionMessage(t, db, 1, "sess_bridge_other_account", old, "other-account")

	result, err := repo.Purge(ctx, MessagePurgeTarget{ConversationID: "conv-bridge"}, false, 100)
	if err != nil {
		t.Fatalf("按会话清理: %v", err)
	}
	if result.SessionMessages != 1 {
		t.Fatalf("session_messages 清理数 = %d, want 1（只映射同平台同账号会话）", result.SessionMessages)
	}
	if n := countRetentionRows(t, db, &model.SessionMessage{}, "session_id = ?", "sess_bridge_other_account"); n != 1 {
		t.Errorf("同客户其他账号的会话消息被误删 = %d, want 1", n)
	}
}

func TestPurge_ByCustomerOnlyTouchesCustomer(t *testing.T) {
	db := setupMessageRetentionTestDB(t)
	repo := NewMessageRetentionRepositoryWithDB(db)
	ctx := tenant.ContextWithDefault(context.Background())
	now := time.Now().Truncate(time.Microsecond)
	old := now.AddDate(0, 0, -400)

	seedRetentionHub(t, db, 1, "conv-c1", "inbound", "pending", true, old, "c1-a")
	seedRetentionHub(t, db, 1, "conv-c2", "inbound", "pending", true, old, "c2-a")
	seedRetentionHub(t, db, 1, "conv-other", "inbound", "pending", true, old, "other-a")
	seedRetentionInboxConversation(t, db, 1, "cust-1", "conv-c1", old, nil)
	seedRetentionInboxConversation(t, db, 1, "cust-1", "conv-c2", old, nil)
	seedRetentionInboxConversation(t, db, 1, "cust-2", "conv-other", old, nil)

	result, err := repo.Purge(ctx, MessagePurgeTarget{CustomerID: "cust-1"}, false, 100)
	if err != nil {
		t.Fatalf("按客户清理: %v", err)
	}
	if result.ConversationIDs != 2 || result.MessageHub != 2 || result.InboxConversations != 2 {
		t.Fatalf("按客户清理计数不符: %+v", result)
	}
	if n := countRetentionRows(t, db, &model.MessageHub{}, "tenant_id = ? AND conversation_id = ?", 1, "conv-other"); n != 1 {
		t.Errorf("其他客户消息被误删 = %d, want 1", n)
	}
	if n := countRetentionRows(t, db, &model.InboxConversation{}, "customer_id = ?", "cust-2"); n != 1 {
		t.Errorf("其他客户会话被误删 = %d, want 1", n)
	}
}
