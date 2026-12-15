package service

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

func xcrmFollowupFixture(t *testing.T, extraModels ...any) (context.Context, *gorm.DB, *FollowupRecordService, *FollowUpService, CustomerDataScope) {
	t.Helper()
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	models := []any{&model.Customer{}, &model.FollowupRecord{}, &model.FollowUpReminder{}, &model.Company{}, &model.CustomerCompanyRelation{}, &model.Contact{}, &model.Opportunity{}, &model.Clue{}, &model.SystemUser{}, &model.SalesEvent{}}
	database := testutil.NewTestDB(t, append(models, extraModels...)...)
	ctx := tenant.WithTenantID(context.Background(), 918)
	for _, row := range []any{
		&model.Customer{ID: "a", UnifiedID: "oa", TenantID: 918, SourceAccountID: "21", Industry: "shipping", OwnerUserID: ptrUintCRM(7)},
		&model.Customer{ID: "b", UnifiedID: "ob", TenantID: 918, SourceAccountID: "22"},
		&model.Company{TenantID: 918, ID: 1, Name: "已关联"}, &model.Company{TenantID: 918, ID: 2, Name: "未关联"},
		&model.CustomerCompanyRelation{TenantID: 918, CompanyID: 1, CustomerID: "a"},
		&model.Contact{TenantID: 918, ID: 3, CustomerID: "a", Name: "联系人甲", ChannelAccountID: ptrUintCRM(21)},
		&model.Contact{TenantID: 918, ID: 4, CustomerID: "a", Name: "账号乙", ChannelAccountID: ptrUintCRM(22)},
		&model.SystemUser{TenantID: 918, ID: 7, Username: "owner"}, &model.SystemUser{TenantID: 918, ID: 8, Username: "second"},
		&model.Opportunity{TenantID: 918, ID: "123", Code: "old", CustomerID: "a"},
		&model.Opportunity{TenantID: 918, ID: "opp_other", Code: "foreign", CustomerID: "b"},
		&model.FollowUpReminder{TenantID: 918, ID: "rem_other", CustomerID: "b", OwnerID: "7", DueAt: time.Now()},
	} {
		if err := database.WithContext(ctx).Create(row).Error; err != nil {
			t.Fatalf("准备跟进样本失败 %T: %v", row, err)
		}
	}
	reminders := NewFollowUpServiceWithStore(nil, repository.NewFollowUpReminderRepositoryWithDB(database))
	scope := CustomerDataScope{UserID: 7, RestrictedAccounts: true, AccountIDs: []string{"21"}, AccountRules: []CustomerAccountRule{{AccountID: "21", Industries: []string{"shipping"}, Role: "writer"}}}
	return ctx, database, NewFollowupRecordService(reminders), reminders, scope
}

func TestXCRM20FollowupAssociations(t *testing.T) {
	ctx, database, records, _, scope := xcrmFollowupFixture(t)
	opportunity, err := (&OpportunityConvertService{}).newRow(time.Now(), "", OpportunityConversion{CustomerID: "a", OneID: "oa"}, OwnerAssignment{OwnerUserID: "8"})
	if err != nil {
		t.Fatal(err)
	}
	opportunity.TenantID = 918
	if err := database.WithContext(ctx).Create(opportunity).Error; err != nil {
		t.Fatal(err)
	}
	companyID, contactID := int64(1), int64(3)
	due := time.Now().Add(time.Hour).Truncate(time.Second)
	record := &model.FollowupRecord{CustomerID: "a", CompanyID: &companyID, ContactID: &contactID, OpportunityRef: opportunity.ID, Content: "报价沟通", Result: "已确认", NextAction: "发合同", NextFollowupAt: &due, OwnerID: 8, Source: "manual", SourceRef: "quote", CreatedBy: ptrUintCRM(92)}
	if err := records.CreateScoped(ctx, scope, record); err != nil {
		t.Fatal(err)
	}
	saved, err := records.GetScoped(ctx, scope, record.RecordID)
	if err != nil || saved.SourceAccountID != "21" || saved.OpportunityRef != opportunity.ID || *saved.CompanyID != 1 || *saved.ContactID != 3 || !saved.NextFollowupAt.Equal(due) || saved.OwnerID != 8 || saved.Content != record.Content || saved.Result != record.Result || saved.NextAction != record.NextAction || saved.Source != "manual" || saved.SourceRef != "quote" || *saved.CreatedBy != 7 {
		t.Fatalf("完整跟进应回查一致且使用登录身份，实际 %+v, %v", saved, err)
	}
	options, err := records.Options(ctx, scope, "a", "21")
	if err != nil || len(options.Companies) != 1 || len(options.Contacts) != 1 || len(options.Opportunities) != 2 || len(options.Owners) != 2 {
		t.Fatalf("选项只应包含可关联资源，实际 %+v, %v", options, err)
	}
	legacy := int64(123)
	numeric := &model.FollowupRecord{CustomerID: "a", OwnerID: 7, OpportunityID: &legacy, Content: "历史值"}
	if err := records.CreateScoped(ctx, scope, numeric); err != nil {
		t.Fatal(err)
	}
	found, err := records.GetScoped(ctx, scope, numeric.RecordID)
	if err != nil || found.OpportunityID == nil || *found.OpportunityID != legacy || found.OpportunityRef != "123" {
		t.Fatalf("历史商机编号应可回查，实际 %+v, %v", found, err)
	}
	unlinkedCompany, wrongContact := int64(2), int64(4)
	for _, denied := range []model.FollowupRecord{{CompanyID: &unlinkedCompany}, {ContactID: &wrongContact}, {OpportunityRef: "opp_other"}, {ReminderID: "rem_other"}, {SourceAccountID: "22"}, {OpportunityID: &legacy, OpportunityRef: opportunity.ID}} {
		denied.CustomerID, denied.OwnerID, denied.Content = "a", 7, "无效关联"
		if err := records.CreateScoped(ctx, scope, &denied); err == nil {
			t.Fatalf("应拒绝错误关联 %+v", denied)
		}
	}
	scope.AccountRules[0].Role = "viewer"
	if err := records.CreateScoped(ctx, scope, &model.FollowupRecord{CustomerID: "a", OwnerID: 7, Content: "只读"}); !errors.Is(err, ErrFollowupForbidden) {
		t.Fatalf("只读不应写入，实际 %v", err)
	}
}

func TestXCRM21ReminderLifecycle(t *testing.T) {
	ctx, database, records, reminders, scope := xcrmFollowupFixture(t)
	due := time.Now().Add(time.Hour).Truncate(time.Second)
	plan, err := records.ScheduleScoped(ctx, scope, "a", "21", 7, "回访", due)
	if err != nil {
		t.Fatal(err)
	}
	if err := records.RescheduleScoped(ctx, scope, plan.ID, due.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := records.CancelScoped(ctx, scope, plan.ID); err != nil {
		t.Fatal(err)
	}
	if _, total, err := records.ListScoped(ctx, scope, "a", "", 0, 1, 50); err != nil || total != 0 {
		t.Fatalf("排程、改期、取消均不计入实绩，实际 %d, %v", total, err)
	}
	first := &model.FollowupRecord{CustomerID: "a", OwnerID: 7, Content: "已回访", NextAction: "寄样", NextFollowupAt: &due}
	if err := records.CreateScoped(ctx, scope, first); err != nil {
		t.Fatal(err)
	}
	calendar, err := reminders.GetDailyCalendarWithError(ctx, "7", due)
	if err != nil {
		t.Fatal(err)
	}
	calendar, err = records.VisiblePlans(ctx, scope, calendar)
	if err != nil || len(calendar) != 1 || calendar[0].CustomerID != "a" || calendar[0].SourceAccountID != "21" || calendar[0].PlanRecordID != first.RecordID {
		t.Fatalf("日历应只有正式记录产生的计划，实际 %+v, %v", calendar, err)
	}
	reminderID := calendar[0].ID
	changed := due.Add(24 * time.Hour)
	if err := records.RescheduleScoped(ctx, scope, reminderID, changed); err != nil {
		t.Fatal(err)
	}
	if got, err := records.GetScoped(ctx, scope, first.RecordID); err != nil || !got.NextFollowupAt.Equal(changed) {
		t.Fatalf("改期应同步下次时间，实际 %+v, %v", got, err)
	}
	if err := records.CompleteScoped(ctx, scope, reminderID, FollowUpResultQuoted, "已寄样"); err != nil {
		t.Fatal(err)
	}
	if err := records.CreateScoped(ctx, scope, &model.FollowupRecord{CustomerID: "a", OwnerID: 7, ReminderID: reminderID, Content: "重复"}); err == nil {
		t.Fatal("提醒完成后不应再记一次实绩")
	}
	actual, total, err := records.ListScoped(ctx, scope, "a", reminderID, 0, 1, 50)
	if err != nil || total != 1 || actual[0].Content != "已寄样" || actual[0].Result != "quoted" || actual[0].SourceAccountID != "21" {
		t.Fatalf("完成结果应只记录一次，实际 %+v, %v", actual, err)
	}
	var count int64
	if err := database.WithContext(ctx).Model(&model.SalesEvent{}).Where("event_type = ?", model.SalesEventTypeFollowUp).Count(&count).Error; err != nil || count != 2 {
		t.Fatalf("两次跟进应只有两个实绩事件，实际 %d, %v", count, err)
	}
}

func TestXCRM21ScopedHistoryPageAndRollback(t *testing.T) {
	ctx, database, records, reminders, scope := xcrmFollowupFixture(t)
	var rows []model.FollowupRecord
	for index := range 52 {
		account := "21"
		if index == 51 {
			account = "22"
		}
		rows = append(rows, model.FollowupRecord{TenantID: 918, CustomerID: "a", SourceAccountID: account, RecordID: fmt.Sprintf("row-%d", index), OwnerID: 7})
	}
	if err := database.WithContext(ctx).Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	page, total, err := records.ListScoped(ctx, scope, "a", "", 0, 2, 50)
	if err != nil || total != 51 || len(page) != 1 || page[0].RecordID != "row-0" {
		t.Fatalf("按来源过滤后应有第 51 条，实际 %+v/%d, %v", page, total, err)
	}
	if _, err := records.GetScoped(ctx, scope, "row-51"); !errors.Is(err, ErrFollowupForbidden) {
		t.Fatalf("其他账号的跟进旧链接应拒绝，实际 %v", err)
	}
	plan, err := records.ScheduleScoped(ctx, scope, "a", "21", 7, "回访", time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	bad := &model.FollowupRecord{CustomerID: "a", OwnerID: 7, ReminderID: plan.ID, Content: "回访", EvidenceJSON: "not-json"}
	if err := records.CreateScoped(ctx, scope, bad); err == nil {
		t.Fatal("非法证据应使本次操作失败")
	}
	pending, err := reminders.ListPendingWithError(ctx, "7", 10)
	if err != nil {
		t.Fatal(err)
	}
	if pending, err := records.VisiblePlans(ctx, scope, pending); err != nil || len(pending) != 1 || pending[0].ID != plan.ID {
		t.Fatalf("记录保存失败时提醒应回滚，实际 %+v, %v", pending, err)
	}
}

func TestXCRM21ReminderOwnerAndTenant(t *testing.T) {
	ctx, database, records, reminders, scope := xcrmFollowupFixture(t)
	plan, err := records.ScheduleScoped(ctx, scope, "a", "21", 8, "回访", time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	staff := CustomerDataScope{UserID: 7, AllAccounts: true}
	if err := records.CancelScoped(ctx, staff, plan.ID); !errors.Is(err, ErrFollowupForbidden) {
		t.Fatalf("客户全量可见不能代替提醒负责人取消，实际 %v", err)
	}
	if err := records.CompleteScoped(ctx, staff, plan.ID, FollowUpResultContacted, ""); !errors.Is(err, ErrFollowupForbidden) {
		t.Fatalf("其他员工不可完成提醒，实际 %v", err)
	}
	if visible, err := records.VisiblePlans(ctx, staff, []*Reminder{plan}); err != nil || len(visible) != 0 {
		t.Fatalf("员工不应看到他人待办，实际 %+v, %v", visible, err)
	}
	if err := records.CancelScoped(tenant.WithTenantID(ctx, 919), CustomerDataScope{UserID: 8, AllAccounts: true}, plan.ID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("跨租户提醒应不可见，实际 %v", err)
	}
	if err := database.WithContext(ctx).Model(&model.SystemUser{}).Where("id = ?", 7).Update("role", model.SystemUserRoleAdmin).Error; err != nil {
		t.Fatal(err)
	}
	if err := records.CompleteScoped(ctx, staff, plan.ID, FollowUpResultContacted, "回访完成"); err != nil {
		t.Fatal(err)
	}
	if pending, err := reminders.ListPendingWithError(ctx, "8", 10); err != nil || len(pending) != 0 {
		t.Fatalf("管理员代办后原提醒应完成，实际 %+v, %v", pending, err)
	}
	rows, total, err := records.ListScoped(ctx, staff, "a", plan.ID, 8, 1, 10)
	if err != nil || total != 1 || len(rows) != 1 || rows[0].CreatedBy == nil || *rows[0].CreatedBy != 7 {
		t.Fatalf("管理员代办应保留原负责人和实际操作者，实际 %+v, %v", rows, err)
	}
}
