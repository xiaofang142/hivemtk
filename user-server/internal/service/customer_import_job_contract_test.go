package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

func TestCustomerImportJob_ListScopedFiltersCreatorBeforePagination(t *testing.T) {
	svc, ctx, _ := setupImportScopeFixture(t)
	createdAt := time.Date(2026, 12, 15, 4, 0, 0, 0, time.UTC)
	for index := range 48 {
		creator := uint(8)
		tenantID := importScopeTenant
		if index%2 == 1 {
			creator = 7
		}
		if index == 47 {
			tenantID++
		}
		if err := svc.repo.Create(tenant.WithTenantID(ctx, tenantID), &model.CustomerImportJob{
			TenantID: tenantID, JobID: fmt.Sprintf("job_%02d", index),
			CreatedBy: &creator, CreatedAt: createdAt,
		}); err != nil {
			t.Fatal(err)
		}
	}
	for _, check := range []struct {
		actor              uint
		admin              bool
		page, count, first int
		total              int64
	}{
		{7, false, 1, 20, 45, 23}, {7, false, 2, 3, 5, 23}, {7, false, 3, 0, 0, 23},
		{8, false, 2, 4, 6, 24}, {7, true, 1, 20, 46, 47}, {7, true, 3, 7, 6, 47}, {0, false, 1, 0, 0, 0},
	} {
		items, total, err := svc.ListScoped(ctx, CustomerDataScope{UserID: check.actor, AllAccounts: check.admin}, check.actor, check.page, 20)
		if err != nil || total != check.total || len(items) != check.count {
			t.Errorf("%+v: total=%d rows=%d err=%v", check, total, len(items), err)
			continue
		}
		step := 2
		if check.admin {
			step = 1
		}
		for offset, item := range items {
			if item.TenantID != importScopeTenant || item.JobID != fmt.Sprintf("job_%02d", check.first-step*offset) {
				t.Errorf("%+v: offset=%d tenant=%d job=%s", check, offset, item.TenantID, item.JobID)
			}
		}
	}
}

type importJobSnapshotBarrier struct {
	repository.CustomerImportJobRepository
	reads atomic.Int32
	ready chan struct{}
}

func (r *importJobSnapshotBarrier) GetByJobID(ctx context.Context, id string) (*model.CustomerImportJob, error) {
	job, err := r.CustomerImportJobRepository.GetByJobID(ctx, id)
	if r.reads.Add(1) == 2 {
		close(r.ready)
	}
	select {
	case <-r.ready:
		return job, err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

type importCustomerCounter struct {
	repository.CustomerRepository
	lookups atomic.Int32
	writes  atomic.Int32
}

type importMatchCounter struct {
	repository.CustomerImportJobRepository
	counter *importCustomerCounter
}

func (r *importMatchCounter) FindCustomerMatches(ctx context.Context, candidate *model.Customer, lock bool) ([]model.Customer, error) {
	r.counter.lookups.Add(1)
	return r.CustomerImportJobRepository.FindCustomerMatches(ctx, candidate, lock)
}

func (r *importCustomerCounter) Create(context.Context, *model.Customer) error {
	if r.writes.Add(1) == 1 {
		return context.DeadlineExceeded
	}
	return errors.New("synthetic failure 2")
}

func TestCustomerImportJob_ExecutionClaimHasSingleWinner(t *testing.T) {
	svc, ctx, _ := setupImportScopeFixture(t)
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	counter := &importCustomerCounter{CustomerRepository: svc.custRepo}
	svc.custRepo = counter
	svc.repo = &importMatchCounter{CustomerImportJobRepository: svc.repo, counter: counter}
	report, err := svc.PrecheckScoped(ctx, 7, "sample.csv", strings.NewReader("phone\n123\n"), "customer", "skip", "{}")
	if err != nil || report.ValidRows != 1 || counter.lookups.Load() != 1 || counter.writes.Load() != 0 {
		t.Fatalf("预检应查询一次且不得写入客户: %+v err=%v lookups=%d writes=%d", report, err, counter.lookups.Load(), counter.writes.Load())
	}
	counter.lookups.Store(0)
	scope := CustomerDataScope{UserID: 7, AllAccounts: true}
	for round, action := range []string{"execute", "retry"} {
		before, err := svc.Get(ctx, report.JobID)
		if err != nil {
			t.Fatal(err)
		}
		worker := *svc
		worker.repo = &importJobSnapshotBarrier{CustomerImportJobRepository: svc.repo, ready: make(chan struct{})}
		confirmation := ImportExecutionConfirmation{Action: action, ExpectedUpdatedAt: before.UpdatedAt}
		results := make(chan error, 2)
		for range 2 {
			go func() {
				_, err := worker.ExecuteScoped(ctx, scope, 7, report.JobID, confirmation)
				results <- err
			}()
		}
		var winners, conflicts int
		for range 2 {
			err := <-results
			if err == nil {
				winners++
			} else if errors.Is(err, ErrImportJobChanged) {
				conflicts++
			} else {
				t.Errorf("%s: %v", action, err)
			}
		}
		wantCalls := int32(round + 1)
		if winners != 1 || conflicts != 1 || counter.lookups.Load() != wantCalls || counter.writes.Load() != wantCalls {
			t.Errorf("%s: winners=%d conflicts=%d lookups=%d writes=%d", action, winners, conflicts, counter.lookups.Load(), counter.writes.Load())
		}
		after, err := svc.Get(ctx, report.JobID)
		wantIssue := []string{"客户或关联数据写入超时，请重试", "客户或关联数据写入失败，请检查数据后重试"}[round]
		if err != nil || after.Status != "failed" || after.TotalRows != 1 || after.SuccessRows != 0 || after.FailedRows != 1 || !after.UpdatedAt.After(before.UpdatedAt) || after.ErrorReport != cjMustJSON([]ImportPrecheckRowError{{Row: 2, Message: wantIssue}}) {
			t.Fatalf("%s: job=%+v err=%v", action, after, err)
		}
		if _, err := svc.ExecuteScoped(ctx, scope, 7, report.JobID, confirmation); !errors.Is(err, ErrImportJobChanged) {
			t.Fatalf("未拒绝迟到的 %s: %v", action, err)
		}
		if stored, err := svc.Get(ctx, report.JobID); err != nil || !stored.UpdatedAt.Equal(after.UpdatedAt) || stored.ErrorReport != after.ErrorReport || counter.writes.Load() != wantCalls {
			t.Fatalf("迟到请求覆盖结果: %+v err=%v", stored, err)
		}
		t.Logf("%s: winners=%d conflicts=%d lookups=%d writes=%d status=%s failed=%d", action, winners, conflicts, counter.lookups.Load(), counter.writes.Load(), after.Status, after.FailedRows)
	}
}

func TestCustomerImportJob_ExecuteRejectsUnconfirmedStates(t *testing.T) {
	for _, status := range []string{"pending", "running", "completed", "failed", "unknown", ""} {
		t.Run(status, func(t *testing.T) {
			job := &model.CustomerImportJob{JobID: "imp_state", Status: status, FilePath: "sample.csv"}
			svc := &CustomerImportJobService{repo: &fakeCustomerImportJobRepo{job: job}, readCSVFileFn: func(string) ([][]string, error) {
				t.Error("不允许读取文件")
				return nil, errors.New("unexpected read")
			}}
			if _, err := svc.Execute(context.Background(), job.JobID); err == nil || job.Status != status {
				t.Fatalf("status=%q err=%v", job.Status, err)
			}
		})
	}
}

func TestCustomerImportJob_PrecheckRejectsInvalidHeadersAndMapping(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("IMPORT_JOB_DIR", dir)
	tests := []struct {
		name, headers, mapping string
	}{
		{name: "重复表头", headers: "phone,Phone", mapping: "{}"},
		{name: "未知表头", headers: "phone,custom", mapping: "{}"},
		{name: "映射来源不存在", headers: "phone", mapping: `{"mobile":"phone"}`},
		{name: "缺少客户标识", headers: "name", mapping: "{}"},
		{name: "重复映射目标", headers: "phone,alias", mapping: `{"alias":"phone"}`},
		{name: "空映射值", headers: "phone", mapping: `{"phone":""}`},
		{name: "空列名", headers: "phone,", mapping: "{}"},
		{name: "归一化重复", headers: `phone,"Source Channel",source_channel`, mapping: "{}"},
		{name: "非法目标", headers: "phone,alias", mapping: `{"alias":"nickname"}`},
		{name: "内置列改名", headers: "phone,name", mapping: `{"name":"tags"}`},
		{name: "相同来源", headers: "phone,alias", mapping: `{"Alias":"name"," alias ":"tags"}`},
		{name: "转义同键", headers: "phone,alias", mapping: `{"alias":"name","\u0061lias":"tags"}`},
		{name: "空对象以外的空值", headers: "phone", mapping: "null"},
		{name: "多个对象", headers: "phone", mapping: "{} {}"},
		{name: "两个别名映射到同一列", headers: "phone,a,b", mapping: `{"a":"name","b":" Name "}`},
		{name: "引号未闭合", headers: `phone,"name`, mapping: "{}"},
		{name: "数据行多列", headers: "phone\n123,456", mapping: "{}"},
		{name: "数据行少列", headers: "phone,name\n123", mapping: "{}"},
		{name: "别名重复", headers: "手机号,phone\n123,456", mapping: "{}"},
		{name: "映射与别名冲突", headers: "手机号,mobile\n123,456", mapping: `{"mobile":"phone"}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			repo := &fakeCustomerImportJobRepo{}
			svc := &CustomerImportJobService{repo: repo, custRepo: &importCustomerCounter{}}
			if _, err := svc.Precheck(context.Background(), "invalid.csv", strings.NewReader(test.headers+"\n"), "customer", "skip", test.mapping); err == nil || repo.job != nil {
				t.Fatal("无效表头或映射不应生成预检任务")
			}
		})
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("无效文件不应保存: files=%d err=%v", len(entries), err)
	}
}

func TestCustomerImportJob_CSVSizeLimit(t *testing.T) {
	contents := "phone\n" + strings.Repeat("1", (10<<20)-6)
	if _, err := readCSV(strings.NewReader(contents)); err != nil {
		t.Fatalf("10 MiB: %v", err)
	}
	if _, err := readCSV(strings.NewReader(contents + "1")); err == nil {
		t.Fatal("超过 10 MiB 不得截断后继续")
	}
}

func TestCustomerImportJob_MappedCSV(t *testing.T) {
	t.Setenv("IMPORT_JOB_DIR", t.TempDir())
	svc := &CustomerImportJobService{repo: &fakeCustomerImportJobRepo{}, custRepo: &importCustomerCounter{}}
	contents := "\uFEFF\r\n \"Mobile No\",\"客户,\"\"名\"\"\"\r\n123,小李\n"
	guard := &importRowGuard{scope: CustomerDataScope{UserID: 7, AllAccounts: true}, actorID: 7, permission: NewCustomerPermissionService()}
	report, err := svc.Precheck(tenant.WithTenantID(context.Background(), importScopeTenant), "mapped.csv", strings.NewReader(contents), "customer", "skip", `{" Mobile No ":" Phone ","客户,\"名\"":"name"}`, guard)
	if err != nil || report.ValidRows != 1 || report.Mapping["mobile_no"] != "phone" {
		t.Fatalf("预检报告=%+v err=%v", report, err)
	}
}

func TestCustomerImportJob_NoValidRowsCannotExecute(t *testing.T) {
	svc, ctx, _ := setupImportScopeFixture(t)
	for index, contents := range []string{"phone\n", "phone,name\n,invalid\n"} {
		report, err := svc.PrecheckScoped(ctx, 7, "invalid.csv", strings.NewReader(contents), "customer", "skip", "{}")
		if err != nil || report.ValidRows != 0 || report.InvalidRows != index {
			t.Fatalf("应保留预检报告: %+v err=%v", report, err)
		}
		before, err := svc.Get(ctx, report.JobID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.ExecuteScoped(ctx, CustomerDataScope{UserID: 7, AllAccounts: true}, 7, report.JobID, ImportExecutionConfirmation{Action: "execute", ExpectedUpdatedAt: before.UpdatedAt}); !errors.Is(err, ErrImportPrecheckInvalid) {
			t.Error("无有效行不应执行")
		}
		if job, err := svc.Get(ctx, report.JobID); err != nil || job.Status != "prechecked" || !job.UpdatedAt.Equal(before.UpdatedAt) || job.ErrorReport != before.ErrorReport {
			t.Errorf("任务不应被抢占: job=%+v err=%v", job, err)
		}
	}
}

func TestCustomerImportJob_StoredColumnsCheckedBeforeRowProcessing(t *testing.T) {
	for _, test := range []struct {
		name, mapping string
		rows          [][]string
	}{
		{"缺少来源", `{"mobile":"phone"}`, [][]string{{"phone"}, {"123"}}},
		{"同名来源", "{}", [][]string{{"phone", " PHONE "}, {"123", "456"}}},
		{"映射损坏", "null", [][]string{{"phone"}, {"123"}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			job := &model.CustomerImportJob{JobID: "imp_stored", Status: "prechecked", FilePath: "saved.csv", MappingJSON: test.mapping, TotalRows: 1}
			counter := &importCustomerCounter{}
			repo := &importMatchCounter{CustomerImportJobRepository: &fakeCustomerImportJobRepo{job: job}, counter: counter}
			svc := &CustomerImportJobService{repo: repo, custRepo: counter, readCSVFileFn: func(string) ([][]string, error) {
				return test.rows, nil
			}}
			if _, err := svc.Execute(context.Background(), job.JobID); err == nil || counter.lookups.Load() != 0 || counter.writes.Load() != 0 || job.Status == "running" {
				t.Fatalf("无效任务进入行处理: status=%s lookups=%d writes=%d err=%v", job.Status, counter.lookups.Load(), counter.writes.Load(), err)
			}
		})
	}
}
