package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

func setupMessagePurgeServiceTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOff)
	t.Cleanup(func() { tenant.SetMode(previous) })
	db := testutil.NewTestDB(t,
		&model.MessageHub{}, &model.SessionMessage{}, &model.InboxConversation{}, &model.CustomerSession{},
		&model.RetentionArchive{}, &model.OperationLog{})
	if db == nil {
		t.Fatal("测试库不可达")
	}
	return db
}

func newMessageRetentionServiceForTest(db *gorm.DB) *MessageRetentionService {
	return &MessageRetentionService{
		repo:  repository.NewMessageRetentionRepositoryWithDB(db),
		audit: repository.NewOperationLogRepositoryWithDB(db),
	}
}

func seedMessagePurgeServiceRows(t *testing.T, db *gorm.DB, old time.Time) {
	t.Helper()
	rows := []any{
		&model.MessageHub{TenantID: 1, GroupCode: "svc", AccountID: "acc", MsgID: "purge-inbound", Direction: "inbound", Status: "pending", MsgType: "text", ConversationID: "conv-svc", IsRead: true, SentAt: old, CreatedAt: old},
		&model.MessageHub{TenantID: 1, GroupCode: "svc", AccountID: "acc", MsgID: "purge-outbound", Direction: "outbound", Status: "pending", MsgType: "text", ConversationID: "conv-svc", SentAt: old, CreatedAt: old},
		&model.InboxConversation{TenantID: 1, GroupCode: "svc", AccountID: "acc", CustomerID: "cust-svc", ConversationID: "conv-svc", CreatedAt: old, UpdatedAt: old},
	}
	for _, row := range rows {
		if err := db.Create(row).Error; err != nil {
			t.Fatalf("写入 %T: %v", row, err)
		}
	}
}

func TestMessageRetentionService_PurgeDefaultsToDryRunAndAudits(t *testing.T) {
	db := setupMessagePurgeServiceTestDB(t)
	ctx := tenant.ContextWithDefault(context.Background())
	seedMessagePurgeServiceRows(t, db, time.Now().AddDate(0, 0, -400))
	svc := newMessageRetentionServiceForTest(db)

	result, err := svc.Purge(ctx, MessagePurgeRequest{ConversationID: "conv-svc"})
	if err != nil {
		t.Fatalf("默认 dry-run: %v", err)
	}
	if !result.DryRun || result.MessageHub != 1 || result.ProtectedMessages != 1 {
		t.Fatalf("默认必须是 dry-run 且只报数: %+v", result)
	}
	if n := countMessageRetentionRows(t, db, &model.MessageHub{}, ""); n != 2 {
		t.Fatalf("dry-run 删除了消息: 剩余 = %d, want 2", n)
	}
	if n := countMessageRetentionRows(t, db, &model.OperationLog{}, "action = ?", "purge"); n != 1 {
		t.Fatalf("dry-run 未写审计: %d", n)
	}

	if _, err := svc.Purge(ctx, MessagePurgeRequest{ConversationID: "conv-svc", DryRun: boolPtr(false)}); !errors.Is(err, ErrMessagePurgeReason) {
		t.Fatalf("真实清理缺原因必须拒绝，err=%v", err)
	}
	if n := countMessageRetentionRows(t, db, &model.MessageHub{}, ""); n != 2 {
		t.Fatalf("被拒绝的清理删除了消息: %d", n)
	}

	result, err = svc.Purge(ctx, MessagePurgeRequest{ConversationID: "conv-svc", DryRun: boolPtr(false), Reason: "customer request"})
	if err != nil {
		t.Fatalf("真实清理: %v", err)
	}
	if result.DryRun || result.MessageHub != 1 || result.InboxConversations != 1 || result.Archived != 2 {
		t.Fatalf("真实清理计数不符: %+v", result)
	}
	if n := countMessageRetentionRows(t, db, &model.MessageHub{}, "msg_id = ?", "purge-outbound"); n != 1 {
		t.Errorf("出站 pending 被误删 = %d, want 1", n)
	}
	if n := countMessageRetentionRows(t, db, &model.OperationLog{}, "action = ?", "purge"); n != 2 {
		t.Errorf("真实清理审计 = %d, want 2", n)
	}
}

func TestMessageRetentionService_PurgeRejectsBadRequests(t *testing.T) {
	db := setupMessagePurgeServiceTestDB(t)
	ctx := tenant.ContextWithDefault(context.Background())
	svc := newMessageRetentionServiceForTest(db)
	if _, err := svc.Purge(ctx, MessagePurgeRequest{}); !errors.Is(err, ErrMessagePurgeTarget) {
		t.Errorf("无目标必须拒绝: %v", err)
	}
	if _, err := svc.Purge(ctx, MessagePurgeRequest{ConversationID: "a", CustomerID: "b"}); !errors.Is(err, ErrMessagePurgeTarget) {
		t.Errorf("多目标必须拒绝: %v", err)
	}
	if _, err := (&MessageRetentionService{}).Purge(ctx, MessagePurgeRequest{ConversationID: "a"}); !errors.Is(err, ErrMessageRetentionNotReady) {
		t.Errorf("仓储缺失必须拒绝: %v", err)
	}
}
