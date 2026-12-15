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
)

type failingUpdateDraftRepo struct {
	crmAIDraftRepo
}

func (r *failingUpdateDraftRepo) UpdateReview(context.Context, string, string, *uint, string, string) error {
	return errors.New("draft update failed")
}

func TestCRMAISuggestionDraftConfirmPersistsOnceAndRollsBack(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })
	const tid = uint(9202)
	db := testutil.NewTestDB(t,
		&model.Customer{}, &model.AIInsightDraft{}, &model.FollowUpReminder{}, &model.FollowupRecord{},
		&model.SystemUser{}, &model.BusinessAccountAuthorization{}, &model.ChannelAccountAuthorization{},
		&model.Company{}, &model.CustomerCompanyRelation{}, &model.Contact{}, &model.Opportunity{},
	)
	if db == nil {
		t.Fatal("测试库不可用")
	}
	ctx := tenant.WithTenantID(context.Background(), tid)
	sys := tenant.WithSystemScope(context.Background())
	seed := []any{
		&model.Customer{TenantID: tid, ID: "ai-cust-a", UnifiedID: "ai-cust-a", Name: "甲", SourceAccountID: "acc-a", Industry: "电子", OwnerUserID: crmAIUintPtr(7)},
		&model.SystemUser{TenantID: tid, ID: 7, Username: "actor7", Password: "x", Role: model.SystemUserRoleAdmin, Enabled: true, Status: 1},
		&model.SystemUser{TenantID: tid, ID: 8, Username: "owner8", Password: "x", Role: model.SystemUserRoleAdmin, Enabled: true, Status: 1},
		&model.SystemUser{TenantID: tid, ID: 9, Username: "owner9", Password: "x", Role: "staff", Enabled: true, Status: 1},
	}
	for _, row := range seed {
		if err := db.WithContext(sys).Create(row).Error; err != nil {
			t.Fatalf("准备样本失败 %T: %v", row, err)
		}
	}
	scope := CustomerDataScope{
		UserID: 7, RestrictedAccounts: true, AccountIDs: []string{"acc-a"},
		AccountRules: []CustomerAccountRule{{AccountID: "acc-a", SourceAccountIDs: []string{"acc-a"}, Role: "writer"}},
	}
	res := &CustomerAIResult{
		CustomerID: "ai-cust-a", PromptVersion: customerAIPromptVersion, Model: "test-model",
		Suggestions: []AISuggestion{{
			Kind: "followup", Content: "安排报价回访", Confidence: 0.82, ConfidenceSource: "model_estimate", RuleScore: 1,
			PromptVersion: customerAIPromptVersion, Model: "test-model",
			Evidence: []AIEvidence{{Type: "customer_field", Ref: "industry", Source: "customers", Snippet: "电子", OccurredAt: time.Now().UTC().Format(time.RFC3339)}},
		}},
	}
	svc := NewCRMAISuggestionDraftService()
	draft, err := svc.CreateFromAnalysis(ctx, CRMAIDraftInput{CustomerID: "ai-cust-a", Scope: scope, Result: res, Operator: "actor7"})
	if err != nil {
		t.Fatalf("创建建议草稿失败: %v", err)
	}
	stored, err := repository.NewAIInsightDraftRepository().GetByDraftID(ctx, draft.DraftID)
	if err != nil {
		t.Fatal(err)
	}
	version := stored.UpdatedAt.UTC().Format(time.RFC3339)
	due := time.Now().Add(6 * time.Hour).Truncate(time.Second)
	input := CRMAIDraftConfirmInput{Scope: scope, ExpectedVersion: version, OwnerID: 8, DueAt: due, ActionKey: "draft-action-1"}
	first, err := svc.Confirm(ctx, draft.DraftID, 7, input)
	if err != nil || !first.Applied {
		t.Fatalf("首次确认应落地任务: %+v err=%v", first, err)
	}
	reminderID, _ := first.AppliedAction["reminder_id"].(string)
	if reminderID == "" || first.AppliedAction["owner_id"] == nil {
		t.Fatalf("确认结果缺任务编号或负责人: %+v", first.AppliedAction)
	}
	second, err := svc.Confirm(ctx, draft.DraftID, 7, input)
	if err != nil || second.Applied {
		t.Fatalf("重复确认应幂等回读: %+v err=%v", second, err)
	}
	if again, _ := second.AppliedAction["reminder_id"].(string); again != reminderID {
		t.Fatalf("重复确认任务编号应一致: %s != %s", again, reminderID)
	}
	var count int64
	if err := db.WithContext(sys).Model(&model.FollowUpReminder{}).Where("tenant_id = ? AND action_key = ?", tid, "draft-action-1").Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("唯一动作编号只应有一条提醒: count=%d err=%v", count, err)
	}
	var reminder model.FollowUpReminder
	if err := db.WithContext(sys).Where("tenant_id = ? AND id = ?", tid, reminderID).First(&reminder).Error; err != nil {
		t.Fatal(err)
	}
	if reminder.OwnerID != "8" || reminder.Status != "pending" || reminder.CustomerID != "ai-cust-a" || reminder.SourceAccountID != "acc-a" || !reminder.DueAt.Equal(due) {
		t.Fatalf("提醒归属/账号/截止时间异常: %+v", reminder)
	}

	draftOwnerDenied, _ := svc.CreateFromAnalysis(ctx, CRMAIDraftInput{CustomerID: "ai-cust-a", Scope: scope, Result: res, Operator: "actor7"})
	storedDenied, _ := repository.NewAIInsightDraftRepository().GetByDraftID(ctx, draftOwnerDenied.DraftID)
	deniedInput := CRMAIDraftConfirmInput{Scope: scope, ExpectedVersion: storedDenied.UpdatedAt.UTC().Format(time.RFC3339), OwnerID: 9, DueAt: due, ActionKey: "draft-action-denied"}
	if _, err := svc.Confirm(ctx, draftOwnerDenied.DraftID, 7, deniedInput); err == nil {
		t.Fatal("无权负责人必须被拒绝")
	}
	if err := db.WithContext(sys).Model(&model.FollowUpReminder{}).Where("tenant_id = ? AND action_key = ?", tid, "draft-action-denied").Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("拒绝负责人不得写任务: count=%d err=%v", count, err)
	}

	draftRevoked, _ := svc.CreateFromAnalysis(ctx, CRMAIDraftInput{CustomerID: "ai-cust-a", Scope: scope, Result: res, Operator: "actor7"})
	storedRevoked, _ := repository.NewAIInsightDraftRepository().GetByDraftID(ctx, draftRevoked.DraftID)
	revokedScope := CustomerDataScope{UserID: 7, RestrictedAccounts: true, AccountIDs: []string{"acc-b"}, AccountRules: []CustomerAccountRule{{AccountID: "acc-b", SourceAccountIDs: []string{"acc-b"}, Role: "writer"}}}
	if _, err := svc.Confirm(ctx, draftRevoked.DraftID, 7, CRMAIDraftConfirmInput{Scope: revokedScope, ExpectedVersion: storedRevoked.UpdatedAt.UTC().Format(time.RFC3339), OwnerID: 8, DueAt: due, ActionKey: "draft-action-revoked"}); err == nil {
		t.Fatal("撤权后确认必须拒绝")
	}
	if err := db.WithContext(sys).Model(&model.FollowUpReminder{}).Where("tenant_id = ? AND action_key = ?", tid, "draft-action-revoked").Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("撤权拒绝后不得写任务: count=%d err=%v", count, err)
	}

	draftRollback, _ := svc.CreateFromAnalysis(ctx, CRMAIDraftInput{CustomerID: "ai-cust-a", Scope: scope, Result: res, Operator: "actor7"})
	storedRollback, _ := repository.NewAIInsightDraftRepository().GetByDraftID(ctx, draftRollback.DraftID)
	rollbackSvc := &CRMAISuggestionDraftService{
		drafts: &failingUpdateDraftRepo{crmAIDraftRepo: repository.NewAIInsightDraftRepository()}, permission: NewCustomerPermissionService(),
		transact: repository.NewCustomerRepository().WithTransaction, now: time.Now,
	}
	if _, err := rollbackSvc.Confirm(ctx, draftRollback.DraftID, 7, CRMAIDraftConfirmInput{Scope: scope, ExpectedVersion: storedRollback.UpdatedAt.UTC().Format(time.RFC3339), OwnerID: 8, DueAt: due, ActionKey: "draft-action-rollback"}); err == nil {
		t.Fatal("状态回写失败应返回错误")
	}
	if err := db.WithContext(sys).Model(&model.FollowUpReminder{}).Where("tenant_id = ? AND action_key = ?", tid, "draft-action-rollback").Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("状态写回失败时任务必须回滚: count=%d err=%v", count, err)
	}
}
