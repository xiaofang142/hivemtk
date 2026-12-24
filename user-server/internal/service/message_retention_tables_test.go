package service

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

func setupMessageRetentionSvcTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOff)
	t.Cleanup(func() { tenant.SetMode(previous) })
	db := testutil.NewTestDB(t,
		&model.MessageHub{}, &model.SessionMessage{}, &model.WebhookEvent{},
		&model.InboxConversation{}, &model.VisitorIngressOutbox{}, &model.RetentionArchive{})
	if db == nil {
		t.Fatal("测试库不可达")
	}
	return db
}

func messageRetentionSpecsForTest(t *testing.T, db *gorm.DB, enabled, dryRun bool, days int) []RetentionSpec {
	t.Helper()
	specs := messageRetentionTableSpecs(repository.NewMessageRetentionRepositoryWithDB(db))[:5]
	for index := range specs {
		specs[index].Enabled = func(context.Context) bool { return enabled }
		specs[index].DryRun = func(context.Context) bool { return dryRun }
		specs[index].Days = func(context.Context) int { return days }
	}
	return specs
}

func seedMessageRetentionSvcRows(t *testing.T, db *gorm.DB, old time.Time) {
	t.Helper()
	oldDeleted := old
	rows := []any{
		&model.MessageHub{TenantID: 1, GroupCode: "svc", AccountID: "acc", MsgID: "svc-hub-old", Direction: "inbound", Status: "pending", MsgType: "text", ConversationID: "conv-svc", IsRead: true, SentAt: old, CreatedAt: old},
		&model.MessageHub{TenantID: 1, GroupCode: "svc", AccountID: "acc", MsgID: "svc-hub-active", Direction: "outbound", Status: "pending", MsgType: "text", ConversationID: "conv-svc", SentAt: old, CreatedAt: old},
		&model.SessionMessage{TenantID: 1, SessionID: "conv-svc", SenderType: "customer", Content: "old", CreatedAt: old},
		&model.WebhookEvent{TenantID: 1, GroupCode: "svc", EventID: "svc-webhook-old", Processed: true, CreatedAt: old},
		&model.WebhookEvent{TenantID: 1, GroupCode: "svc", EventID: "svc-webhook-queued", Processed: false, CreatedAt: old},
		&model.InboxConversation{TenantID: 1, GroupCode: "svc", AccountID: "acc", CustomerID: "cust-svc", ConversationID: "conv-svc", CreatedAt: old, UpdatedAt: old, DeletedAt: gorm.DeletedAt{Time: oldDeleted, Valid: true}},
		&model.VisitorIngressOutbox{TenantID: 1, EventID: "svc-outbox-delivered", Status: model.VisitorIngressOutboxDelivered, EventJSON: "{}", NextAttemptAt: old, CreatedAt: old},
		&model.VisitorIngressOutbox{TenantID: 1, EventID: "svc-outbox-exhausted", Status: model.VisitorIngressOutboxExhausted, EventJSON: "{}", NextAttemptAt: old, CreatedAt: old},
		&model.VisitorIngressOutbox{TenantID: 1, EventID: "svc-outbox-pending", Status: model.VisitorIngressOutboxPending, EventJSON: "{}", NextAttemptAt: old, CreatedAt: old},
	}
	for _, row := range rows {
		if err := db.Create(row).Error; err != nil {
			t.Fatalf("写入 %T: %v", row, err)
		}
	}
}

func TestMessageRetentionTableSpecs_RegisteredTables(t *testing.T) {
	specs := messageRetentionTableSpecs(nil)
	if len(specs) != 6 {
		t.Fatalf("规格数 = %d, want 6", len(specs))
	}
	seen := map[string]RetentionSpec{}
	for _, spec := range specs {
		if spec.Model == nil || spec.TimeCol == "" || spec.Days == nil || spec.DefaultDays <= 0 || !spec.AutomaticDeletionApproved {
			t.Errorf("规格 %s 字段不完整: %+v", spec.Table, spec)
		}
		seen[spec.Table] = spec
	}
	for _, table := range []string{"message_hub", "session_messages", "inbox_conversations", "webhook_events", "visitor_ingress_outbox"} {
		spec, ok := seen[table]
		if !ok {
			t.Errorf("表 %s 未接入", table)
			continue
		}
		if spec.Enabled == nil || spec.DryRun == nil || spec.Count == nil || spec.Delete == nil {
			t.Errorf("表 %s 缺开关/dry-run/计数/删除实现", table)
		}
	}
	if archive, ok := seen["retention_archives"]; !ok || archive.TimeCol != "archived_at" || archive.Enabled != nil {
		t.Errorf("归档表规格错误: %+v", archive)
	}
}

func TestMessageRetentionCleaner_DryRunCountsWithoutDeletingOrArchiving(t *testing.T) {
	db := setupMessageRetentionSvcTestDB(t)
	now := time.Now()
	seedMessageRetentionSvcRows(t, db, now.AddDate(0, 0, -400))
	specs := messageRetentionSpecsForTest(t, db, true, true, 365)
	cleaner := NewRetentionCleaner(repository.NewRetentionCleanupRepoWithDB(db), specs)
	results := cleaner.RunOnce(context.Background())
	if len(results) != 5 {
		t.Fatalf("结果数 = %d, want 5", len(results))
	}
	wantMatched := map[string]int64{
		"message_hub": 1, "session_messages": 1, "webhook_events": 1,
		"inbox_conversations": 1, "visitor_ingress_outbox": 2,
	}
	for _, result := range results {
		if result.Err != nil || result.Skipped != "" {
			t.Errorf("%s: Err=%v Skipped=%q", result.Table, result.Err, result.Skipped)
		}
		if result.Deleted != 0 {
			t.Errorf("%s dry-run 删除了 %d 行", result.Table, result.Deleted)
		}
		if want := wantMatched[result.Table]; result.Matched != want {
			t.Errorf("%s dry-run 命中 = %d, want %d", result.Table, result.Matched, want)
		}
	}
	var archives int64
	if err := db.Model(&model.RetentionArchive{}).Count(&archives).Error; err != nil || archives != 0 {
		t.Errorf("dry-run 不得归档: n=%d err=%v", archives, err)
	}
	var hub int64
	if err := db.Model(&model.MessageHub{}).Count(&hub).Error; err != nil || hub != 2 {
		t.Errorf("dry-run 不得删除 message_hub: n=%d err=%v", hub, err)
	}
}

func TestMessageRetentionCleaner_DisabledTenantSkips(t *testing.T) {
	db := setupMessageRetentionSvcTestDB(t)
	seedMessageRetentionSvcRows(t, db, time.Now().AddDate(0, 0, -400))
	specs := messageRetentionSpecsForTest(t, db, false, false, 365)
	results := NewRetentionCleaner(repository.NewRetentionCleanupRepoWithDB(db), specs).RunOnce(context.Background())
	for _, result := range results {
		if result.Skipped != "按租户关闭" || result.Deleted != 0 || result.Matched != 0 || result.Err != nil {
			t.Errorf("%s 关闭后仍执行: %+v", result.Table, result)
		}
	}
	var hub int64
	if err := db.Model(&model.MessageHub{}).Count(&hub).Error; err != nil || hub != 2 {
		t.Errorf("关闭后不得删除: n=%d err=%v", hub, err)
	}
}

func TestMessageRetentionCleaner_EnabledRealRunDeletesAndArchives(t *testing.T) {
	db := setupMessageRetentionSvcTestDB(t)
	now := time.Now()
	seedMessageRetentionSvcRows(t, db, now.AddDate(0, 0, -400))
	specs := messageRetentionSpecsForTest(t, db, true, false, 365)
	results := NewRetentionCleaner(repository.NewRetentionCleanupRepoWithDB(db), specs).RunOnce(context.Background())
	byTable := map[string]RetentionTableResult{}
	for _, result := range results {
		byTable[result.Table] = result
	}
	for _, table := range []string{"message_hub", "session_messages", "webhook_events", "inbox_conversations"} {
		if result := byTable[table]; result.Err != nil || result.Deleted != 1 {
			t.Errorf("%s: %+v, want Deleted=1 无错误", table, result)
		}
	}
	if result := byTable["visitor_ingress_outbox"]; result.Err != nil || result.Deleted != 2 {
		t.Errorf("visitor_ingress_outbox: %+v, want Deleted=2（仅终态行）", result)
	}
	if n := countMessageRetentionRows(t, db, &model.VisitorIngressOutbox{}, "event_id = ?", "svc-outbox-pending"); n != 1 {
		t.Errorf("未终态 outbox 被误删 = %d, want 1", n)
	}
	if n := countMessageRetentionRows(t, db, &model.MessageHub{}, "msg_id = ?", "svc-hub-active"); n != 1 {
		t.Errorf("出站 pending 被误删 = %d, want 1", n)
	}
	if n := countMessageRetentionRows(t, db, &model.WebhookEvent{}, "event_id = ?", "svc-webhook-queued"); n != 1 {
		t.Errorf("未处理 webhook 被误删 = %d, want 1", n)
	}
	if n := countMessageRetentionRows(t, db, &model.RetentionArchive{}, ""); n != 6 {
		t.Errorf("归档行数 = %d, want 6", n)
	}
}

func TestMessageRetentionArchiveSpec_DeletesExpiredArchives(t *testing.T) {
	db := setupMessageRetentionSvcTestDB(t)
	now := time.Now()
	for _, archivedAt := range []time.Time{now.AddDate(0, 0, -200), now.Add(-time.Hour)} {
		if err := db.Create(&model.RetentionArchive{TenantID: 1, SourceTable: "message_hub", SourceID: 1, RowData: `{}`, ArchivedAt: archivedAt}).Error; err != nil {
			t.Fatal(err)
		}
	}
	specs := messageRetentionTableSpecs(repository.NewMessageRetentionRepositoryWithDB(db))[5:]
	specs[0].Days = func(context.Context) int { return 90 }
	results := NewRetentionCleaner(repository.NewRetentionCleanupRepoWithDB(db), specs).RunOnce(context.Background())
	if len(results) != 1 || results[0].Err != nil || results[0].Deleted != 1 {
		t.Fatalf("归档清理结果 = %+v, want Deleted=1", results)
	}
	if n := countMessageRetentionRows(t, db, &model.RetentionArchive{}, ""); n != 1 {
		t.Errorf("归档剩余 = %d, want 1（近期归档保留）", n)
	}
}

func countMessageRetentionRows(t *testing.T, db *gorm.DB, m any, where string, args ...any) int64 {
	t.Helper()
	var n int64
	query := db.Unscoped().Model(m)
	if where != "" {
		query = query.Where(where, args...)
	}
	if err := query.Count(&n).Error; err != nil {
		t.Fatalf("计数 %T: %v", m, err)
	}
	return n
}
