package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

const importScopeTenant = uint(6501)

func TestImportScopePagination(t *testing.T) {
	svc, ctx, _ := setupImportScopeFixture(t)
	createdAt := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	for index := range 48 {
		owner, tenantID := uint(7), importScopeTenant
		if index >= 23 {
			owner = 8
		}
		if index == 47 {
			owner, tenantID = 7, importScopeTenant+1
		}
		job := &model.CustomerImportJob{JobID: fmt.Sprintf("job_%d", index), CreatedBy: &owner, CreatedAt: createdAt}
		if err := svc.repo.Create(tenant.WithTenantID(ctx, tenantID), job); err != nil {
			t.Fatal(err)
		}
	}
	for _, check := range []struct {
		all                 bool
		actor               uint
		page, length, first int
		total               int64
	}{
		{false, 7, 1, 20, 22, 23}, {false, 7, 2, 3, 2, 23}, {false, 7, 3, 0, 0, 23},
		{false, 8, 2, 4, 26, 24}, {true, 7, 3, 7, 6, 47}, {false, 0, 1, 0, 0, 0},
	} {
		jobs, total, err := svc.ListScoped(ctx, CustomerDataScope{UserID: check.actor, AllAccounts: check.all}, check.actor, check.page, 20)
		if err != nil || total != check.total || len(jobs) != check.length {
			t.Errorf("%+v: total=%d rows=%d err=%v", check, total, len(jobs), err)
			continue
		}
		for offset, job := range jobs {
			if job.TenantID != importScopeTenant || job.JobID != fmt.Sprintf("job_%d", check.first-offset) {
				t.Errorf("%+v: offset=%d tenant=%d job=%s", check, offset, job.TenantID, job.JobID)
			}
		}
	}
}

type importJobPreviousRead struct {
	repository.CustomerImportJobRepository
	snapshot model.CustomerImportJob
}

func (r importJobPreviousRead) GetByJobID(context.Context, string) (*model.CustomerImportJob, error) {
	return &r.snapshot, nil
}

func TestImportJobConcurrentExecutionKeepsFirstResult(t *testing.T) {
	svc, ctx, _ := setupImportScopeFixture(t)
	preview, err := svc.PrecheckScoped(ctx, 7, "scope.csv", strings.NewReader("phone,name\n123,合成客户\n"), "customer", "skip", "{}")
	if err != nil || preview.ValidRows != 1 || preview.InvalidRows != 0 {
		t.Fatalf("应生成合法预检报告: preview=%+v err=%v", preview, err)
	}
	jobID := preview.JobID
	snapshot, err := svc.Get(ctx, jobID)
	if err != nil {
		t.Fatal(err)
	}
	scope := CustomerDataScope{UserID: 7, AllAccounts: true}
	confirmation := ImportExecutionConfirmation{Action: "execute", ExpectedUpdatedAt: snapshot.UpdatedAt}
	other := *svc
	other.repo = importJobPreviousRead{svc.repo, *snapshot}
	other.readCSVFileFn = func(string) ([][]string, error) {
		t.Fatal("重复执行已经处理的任务")
		return nil, nil
	}
	for _, status := range []string{"running", "completed", "failed"} {
		if err := svc.UpdateStatus(ctx, jobID, status, 1, 0, 1, 0, 0, "first result"); err != nil {
			t.Fatal(err)
		}
		latest, err := svc.Get(ctx, jobID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := other.ExecuteScoped(ctx, scope, 7, jobID, confirmation); !errors.Is(err, ErrImportJobChanged) {
			t.Fatalf("旧预检状态不应覆盖后续结果: status=%s err=%v", status, err)
		}
		if stored, err := svc.Get(ctx, jobID); err != nil || stored.Status != status || stored.ErrorReport != "first result" || !stored.UpdatedAt.Equal(latest.UpdatedAt) {
			t.Fatalf("status=%s stored=%+v err=%v", status, stored, err)
		}
	}
	failed, err := svc.Get(ctx, jobID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ExecuteScoped(ctx, scope, 7, jobID); !errors.Is(err, ErrImportJobChanged) {
		t.Fatalf("失败重试必须提供确认: err=%v", err)
	}
	if _, err := svc.ExecuteScoped(ctx, scope, 7, jobID, confirmation); !errors.Is(err, ErrImportJobChanged) {
		t.Fatalf("失败重试不得接受旧执行确认: err=%v", err)
	}
	other.repo = importJobPreviousRead{svc.repo, *failed}
	counter := &importCustomerCounter{CustomerRepository: svc.custRepo}
	svc.custRepo = counter
	retry := ImportExecutionConfirmation{Action: "retry", ExpectedUpdatedAt: failed.UpdatedAt}
	report, err := svc.ExecuteScoped(ctx, scope, 7, jobID, retry)
	if err != nil || report.Status != "failed" || report.FailedRows != 1 || report.SuccessRows != 0 || counter.writes.Load() != 1 {
		t.Fatalf("最新确认应执行一次重试并保存合成失败: report=%+v err=%v writes=%d", report, err, counter.writes.Load())
	}
	after, err := svc.Get(ctx, jobID)
	if err != nil || after.Status != "failed" || !after.UpdatedAt.After(failed.UpdatedAt) || after.ErrorReport == "first result" {
		t.Fatalf("重试应产生新失败版本: job=%+v err=%v", after, err)
	}
	if _, err := other.ExecuteScoped(ctx, scope, 7, jobID, retry); !errors.Is(err, ErrImportJobChanged) {
		t.Fatalf("重试需要读取最新失败记录，旧快照不得抢占: err=%v", err)
	}
	if _, err := svc.ExecuteScoped(ctx, scope, 7, jobID, retry); !errors.Is(err, ErrImportJobChanged) {
		t.Fatalf("迟到的重试确认必须拒绝: err=%v", err)
	}
	if stored, err := svc.Get(ctx, jobID); err != nil || stored.Status != after.Status || stored.ErrorReport != after.ErrorReport || !stored.UpdatedAt.Equal(after.UpdatedAt) || counter.writes.Load() != 1 {
		t.Fatalf("旧快照和旧确认不得覆盖重试结果: job=%+v err=%v writes=%d", stored, err, counter.writes.Load())
	}
}

func setupImportScopeFixture(t *testing.T) (*CustomerImportJobService, context.Context, string) {
	t.Helper()
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })

	db := testutil.NewTestDB(t, &model.Customer{}, &model.CustomerImportJob{}, &model.SystemUser{}, &model.OperationLog{})
	if db == nil {
		t.Fatal("真实 PostgreSQL 测试库不可达：导入作业权限不能跳过")
	}
	dir := t.TempDir()
	t.Setenv("IMPORT_JOB_DIR", dir)
	ctx := tenant.WithTenantID(context.Background(), importScopeTenant)
	admin := &model.SystemUser{TenantID: importScopeTenant, ID: 7, Username: "import-scope", Role: model.SystemUserRoleAdmin, DataScope: model.DataScopeAll}
	if err := db.WithContext(ctx).Create(admin).Error; err != nil {
		t.Fatal(err)
	}
	svc := &CustomerImportJobService{
		repo:       repository.NewCustomerImportJobRepository(),
		custRepo:   repository.NewCustomerRepository(),
		permission: NewCustomerPermissionService(),
	}
	return svc, ctx, dir
}

func importScopeCreateJob(t *testing.T, svc *CustomerImportJobService, ctx context.Context, dir, rows string, creator uint) string {
	t.Helper()
	path := filepath.Join(dir, "scope.csv")
	if err := os.WriteFile(path, []byte(rows), 0600); err != nil {
		t.Fatalf("写导入文件失败: %v", err)
	}
	jobID := "imp_scope_" + strings.ReplaceAll(rows, "\n", "_")[:8]
	job := &model.CustomerImportJob{
		TenantID: importScopeTenant, JobID: jobID, Status: "prechecked",
		FilePath: path, TotalRows: 1, DedupStrategy: "skip", MappingJSON: "{}",
		CreatedBy: &creator,
	}
	if err := svc.repo.Create(ctx, job); err != nil {
		t.Fatalf("准备作业失败: %v", err)
	}
	return jobID
}

func TestImportScope_OtherActorCannotAccess(t *testing.T) {
	svc, ctx, dir := setupImportScopeFixture(t)
	jobID := importScopeCreateJob(t, svc, ctx, dir, "name,source_account_id\nA,acct-a\n", 7)
	scope := CustomerDataScope{UserID: 8, RestrictedAccounts: true, AccountIDs: []string{"acct-a"}}
	if _, err := svc.ExecuteScoped(ctx, scope, 8, jobID); !errors.Is(err, ErrImportJobForbidden) {
		t.Fatalf("他人作业执行应拒绝，实际 err=%v", err)
	}
	if _, err := svc.ErrorReportScoped(ctx, scope, 8, jobID); !errors.Is(err, ErrImportJobForbidden) {
		t.Fatalf("他人作业报告应拒绝，实际 err=%v", err)
	}
	if _, _, err := svc.ErrorReportCSVScoped(ctx, scope, 8, jobID); !errors.Is(err, ErrImportJobForbidden) {
		t.Fatalf("他人作业下载应拒绝，实际 err=%v", err)
	}
}

func TestImportScope_EmptyScopeRejects(t *testing.T) {
	svc, ctx, dir := setupImportScopeFixture(t)
	jobID := importScopeCreateJob(t, svc, ctx, dir, "name,source_account_id\nB,acct-b\n", 7)
	scope := CustomerDataScope{UserID: 7, RestrictedAccounts: true}
	if _, err := svc.ExecuteScoped(ctx, scope, 7, jobID); !errors.Is(err, ErrImportJobForbidden) {
		t.Fatalf("空授权执行应拒绝，实际 err=%v", err)
	}
}

func TestImportScope_RowAccountBoundary(t *testing.T) {
	svc, ctx, _ := setupImportScopeFixture(t)
	scope := CustomerDataScope{UserID: 7, RestrictedAccounts: true, AccountIDs: []string{"acct-a"}}
	contents := "name,phone,source_account_id\nAllowed,13000000001,acct-a\nForbidden,13000000002,acct-b\n"
	preview, err := svc.PrecheckCustomerCSV(ctx, scope, "mixed.csv", strings.NewReader(contents), "customer", "skip", "{}", nil)
	if err != nil || preview.ValidRows != 1 || preview.InvalidRows != 1 || preview.DeniedRows != 1 {
		t.Fatalf("预检应拒绝越权行: %+v err=%v", preview, err)
	}
	report, err := svc.ExecuteScoped(ctx, scope, 7, preview.JobID, ImportExecutionConfirmation{Action: "execute", ExpectedUpdatedAt: preview.UpdatedAt})
	if err != nil {
		t.Fatalf("执行应成功（越权行计失败），实际 err=%v", err)
	}
	if report.SuccessRows != 1 || report.FailedRows != 1 || report.DeniedRows != 1 {
		t.Fatalf("期望 1 成功 1 失败，实际 success=%d failed=%d errs=%+v", report.SuccessRows, report.FailedRows, report.Errors)
	}
}
