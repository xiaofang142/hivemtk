package repository

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestProfileReportReaderRepositoriesStayTenantScoped(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })
	const tid = uint(9401)
	db := testutil.NewTestDB(t, &model.FollowUpReminder{}, &model.FollowupRecord{}, &model.AIInsightDraft{})
	if db == nil {
		t.Fatal("测试库不可用")
	}
	sys := tenant.WithSystemScope(context.Background())
	due := time.Now().Add(time.Hour)
	seed := []any{
		&model.FollowUpReminder{TenantID: tid, ID: "rr-rem-1", CustomerID: "rr-c1", OwnerID: "7", ActionKey: "rr-action", Status: "pending", DueAt: due},
		&model.FollowUpReminder{TenantID: tid + 1, ID: "rr-rem-2", CustomerID: "rr-c2", OwnerID: "8", ActionKey: "rr-action-other", Status: "pending", DueAt: due},
		&model.FollowupRecord{TenantID: tid, RecordID: "rr-rec-1", CustomerID: "rr-c1", ReminderID: "rr-rem-1"},
		&model.AIInsightDraft{TenantID: tid, DraftID: "rr-draft-1", EntityType: "customer", EntityID: "rr-c1", Status: "applied"},
		&model.AIInsightDraft{TenantID: tid + 1, DraftID: "rr-draft-2", EntityType: "customer", EntityID: "rr-c1", Status: "applied"},
	}
	for _, row := range seed {
		if err := db.WithContext(sys).Create(row).Error; err != nil {
			t.Fatalf("准备样本失败 %T: %v", row, err)
		}
	}
	ctx := tenant.WithTenantID(context.Background(), tid)
	reminders := NewFollowUpReminderRepositoryWithDB(db)
	existing, err := reminders.GetByActionKey(ctx, "rr-action")
	if err != nil || existing == nil || existing.ID != "rr-rem-1" {
		t.Fatalf("按动作编号应读到本租户提醒: %+v err=%v", existing, err)
	}
	other, err := reminders.GetByActionKey(ctx, "rr-action-other")
	if err != nil || other != nil {
		t.Fatalf("跨租户动作编号不可见: %+v err=%v", other, err)
	}
	byCustomer, err := reminders.ListByCustomerIDs(ctx, []string{"rr-c1", "rr-c2"})
	if err != nil || len(byCustomer) != 1 || byCustomer[0].ID != "rr-rem-1" {
		t.Fatalf("任务按客户查询应限制租户: %+v err=%v", byCustomer, err)
	}
	records, err := NewFollowupRecordRepository().ListByCustomerIDs(ctx, []string{"rr-c1"})
	if err != nil || len(records) != 1 || records[0].RecordID != "rr-rec-1" {
		t.Fatalf("跟进记录按客户查询失败: %+v err=%v", records, err)
	}
	drafts, err := NewAIInsightDraftReportReader().ListByEntityIDs(ctx, "customer", []string{"rr-c1"})
	if err != nil || len(drafts) != 1 || drafts[0].DraftID != "rr-draft-1" {
		t.Fatalf("AI 结果来源应限制租户: %+v err=%v", drafts, err)
	}
}
