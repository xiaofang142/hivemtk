package service

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
)

type fakeCustomerImportJobRepo struct {
	job                *model.CustomerImportJob
	failUpdate         error
	failUpdateStatus   error
	failUpdateStatusAt int
	updateStatusCalls  int
}

func (f *fakeCustomerImportJobRepo) failUpdateStatusOn(nth int, err error) {
	f.failUpdateStatus = err
	f.failUpdateStatusAt = nth
}

func (f *fakeCustomerImportJobRepo) Create(_ context.Context, j *model.CustomerImportJob) error {
	f.job = j
	return nil
}
func (f *fakeCustomerImportJobRepo) GetByJobID(_ context.Context, _ string) (*model.CustomerImportJob, error) {
	if f.job == nil {
		return nil, context.DeadlineExceeded
	}
	return f.job, nil
}
func (f *fakeCustomerImportJobRepo) List(_ context.Context, _, _ int) ([]model.CustomerImportJob, int64, error) {
	if f.job == nil {
		return nil, 0, nil
	}
	return []model.CustomerImportJob{*f.job}, 1, nil
}
func (f *fakeCustomerImportJobRepo) ListByCreator(ctx context.Context, creatorID uint, page, pageSize int) ([]model.CustomerImportJob, int64, error) {
	if f.job == nil || f.job.CreatedBy == nil || *f.job.CreatedBy != creatorID {
		return nil, 0, nil
	}
	return f.List(ctx, page, pageSize)
}
func (f *fakeCustomerImportJobRepo) FindCustomerMatches(context.Context, *model.Customer, bool) ([]model.Customer, error) {
	return nil, nil
}
func (f *fakeCustomerImportJobRepo) UpdateStatus(_ context.Context, _, status string, total, success, failed, skipped, updated int, errReport string) error {
	f.updateStatusCalls++
	if f.failUpdateStatus != nil && f.failUpdateStatusAt > 0 && f.updateStatusCalls == f.failUpdateStatusAt {
		return f.failUpdateStatus
	}
	if f.job != nil {
		f.job.Status = status
		f.job.TotalRows = total
		f.job.SuccessRows = success
		f.job.FailedRows = failed
		f.job.SkippedRows = skipped
		f.job.UpdatedRows = updated
		f.job.ErrorReport = errReport
	}
	return nil
}
func (f *fakeCustomerImportJobRepo) FinishExecution(ctx context.Context, job *model.CustomerImportJob, status string, total, success, failed, skipped, updated int, errReport string) error {
	return f.UpdateStatus(ctx, job.JobID, status, total, success, failed, skipped, updated, errReport)
}
func (f *fakeCustomerImportJobRepo) StartExecution(_ context.Context, j *model.CustomerImportJob) error {
	if f.failUpdate != nil {
		return f.failUpdate
	}
	f.job = j
	f.job.Status = "running"
	f.job.ErrorReport = "[]"
	return nil
}

func TestNormalizeDedupStrategy(t *testing.T) {
	cases := map[string]string{
		"": "skip", "skip": "skip", "update": "update", "error": "error", "SKIP": "skip", "unknown": "skip",
	}
	for in, want := range cases {
		if got := normalizeDedupStrategy(in); got != want {
			t.Fatalf("normalizeDedupStrategy(%q)=%q want=%q", in, got, want)
		}
	}
}

func TestParseMapping(t *testing.T) {
	m, err := parseMapping(`{"客户名":"name","手机号":"phone"}`)
	if err != nil {
		t.Fatalf("parseMapping: %v", err)
	}
	if m["客户名"] != "name" || m["手机号"] != "phone" {
		t.Fatalf("unexpected mapping: %#v", m)
	}
	if _, err := parseMapping(`{bad`); err == nil {
		t.Fatalf("expected error for bad json")
	}
}

func TestValidateCustomerRow(t *testing.T) {
	if errs := validateCustomerRow(map[string]string{"phone": "13800138000"}); len(errs) != 0 {
		t.Fatalf("expected no errs, got %v", errs)
	}
	errs := validateCustomerRow(map[string]string{})
	if len(errs) == 0 {
		t.Fatalf("expected missing identity error")
	}
	errs = validateCustomerRow(map[string]string{"email": "bad-email"})
	if len(errs) == 0 {
		t.Fatalf("expected email format error")
	}
}

func TestCustomerImportMatchesPhoneAndCaseInsensitiveEmailIndependently(t *testing.T) {
	keys := customerIdentityKeys(&model.Customer{Phone: "138", Email: "A@B.COM"})
	phone := customerIdentityKeys(&model.Customer{Phone: "138"})
	email := customerIdentityKeys(&model.Customer{Email: "a@b.com"})
	if len(keys) != 2 || len(phone) != 1 || len(email) != 1 || !slices.Contains(keys, phone[0]) || !slices.Contains(keys, email[0]) {
		t.Fatalf("combined=%q phone=%q email=%q", keys, phone, email)
	}
	if got := customerIdentityKeys(&model.Customer{}); len(got) != 0 {
		t.Fatalf("empty record matched %q", got)
	}
	if other := customerIdentityKeys(&model.Customer{WechatOpenID: "138"}); len(other) != 1 || slices.Contains(keys, other[0]) {
		t.Fatalf("platform identity must be distinct from phone: %q", other)
	}
}

func TestReadCSVAndMapRow(t *testing.T) {
	csvData := "\xEF\xBB\xBFname,phone,email\n张三,13800138000,zs@example.com\n"
	rows, err := readCSV(strings.NewReader(csvData))
	if err != nil {
		t.Fatalf("readCSV: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows=%d", len(rows))
	}
	fields, err := importFields(rows, nil)
	if err != nil {
		t.Fatal(err)
	}
	rec := mapRow(fields, rows[1])
	if rec["name"] != "张三" || rec["phone"] != "13800138000" {
		t.Fatalf("rec=%#v", rec)
	}
}

func TestTemplateCSV(t *testing.T) {
	svc := &CustomerImportJobService{}
	b, name, err := svc.TemplateCSV("customer")
	if err != nil {
		t.Fatalf("TemplateCSV: %v", err)
	}
	if name != "customer_import_template.csv" {
		t.Fatalf("name=%q", name)
	}
	if !strings.Contains(string(b), "phone") || !strings.Contains(string(b), "name") {
		t.Fatalf("csv missing headers: %s", string(b))
	}
}

func TestErrorReportCSV(t *testing.T) {
	repo := &fakeCustomerImportJobRepo{job: &model.CustomerImportJob{
		JobID:       "imp_test",
		ErrorReport: `[{"row":2,"field":"email","message":"邮箱格式不合法"}]`,
	}}
	svc := &CustomerImportJobService{repo: repo}
	b, name, err := svc.ErrorReportCSV(context.Background(), "imp_test")
	if err != nil {
		t.Fatalf("ErrorReportCSV: %v", err)
	}
	if !strings.Contains(name, "imp_test") {
		t.Fatalf("name=%q", name)
	}
	text := string(b)
	if !strings.Contains(text, "row,field,message") || !strings.Contains(text, "邮箱格式不合法") {
		t.Fatalf("csv=%s", text)
	}
	var errs []ImportPrecheckRowError
	if err := json.Unmarshal([]byte(repo.job.ErrorReport), &errs); err != nil || len(errs) != 1 {
		t.Fatalf("errs=%v err=%v", errs, err)
	}
}

func TestImportJobExecute_RunningStatusWriteFailureAborts(t *testing.T) {
	dbErr := errors.New("db down")
	repo := &fakeCustomerImportJobRepo{
		job:        &model.CustomerImportJob{JobID: "imp_run_fail", Status: "prechecked", FilePath: "/no/such/file.csv"},
		failUpdate: dbErr,
	}
	called := false
	svc := &CustomerImportJobService{repo: repo, readCSVFileFn: func(string) ([][]string, error) {
		called = true
		return [][]string{{"phone"}, {"13800138000"}}, nil
	}}
	report, err := svc.Execute(context.Background(), "imp_run_fail")
	if err == nil || !strings.Contains(err.Error(), "标记导入任务执行中失败") {
		t.Fatalf("want running-status error, got report=%+v err=%v", report, err)
	}
	if called {
		t.Fatal("CSV reading must not start when running-status write failed")
	}
	if report != nil {
		t.Fatalf("no report should be returned when running-status write failed, got %+v", report)
	}
}

func TestImportJobExecute_ReadFailureStatusWriteFailureKeepsRootError(t *testing.T) {
	repo := &fakeCustomerImportJobRepo{
		job: &model.CustomerImportJob{JobID: "imp_read_fail", Status: "prechecked", FilePath: "/no/such/file.csv", TotalRows: 7},
	}
	repo.failUpdateStatusOn(1, errors.New("status db down"))
	svc := &CustomerImportJobService{repo: repo, readCSVFileFn: func(string) ([][]string, error) {
		return nil, errors.New("csv open failed")
	}}
	_, err := svc.Execute(context.Background(), "imp_read_fail")
	if err == nil || !strings.Contains(err.Error(), "读取导入文件失败") || !strings.Contains(err.Error(), "csv open failed") {
		t.Fatalf("want root read error preserved, got %v", err)
	}
}

func TestImportJobExecute_FinalStatusWriteFailureReturnsError(t *testing.T) {
	repo := &fakeCustomerImportJobRepo{
		job: &model.CustomerImportJob{JobID: "imp_final_fail", Status: "prechecked", FilePath: "in-memory", DedupStrategy: "skip"},
	}
	repo.failUpdateStatusOn(1, errors.New("final status db down"))
	svc := &CustomerImportJobService{repo: repo, readCSVFileFn: func(string) ([][]string, error) {
		return [][]string{{"phone"}}, nil
	}}
	report, err := svc.Execute(context.Background(), "imp_final_fail")
	if err == nil || !strings.Contains(err.Error(), "写入导入结果失败") {
		t.Fatalf("want final-status error, got report=%+v err=%v", report, err)
	}
	if report == nil || report.Status != "completed" {
		t.Fatalf("report should still be returned for reference, got %+v", report)
	}
}

func TestImportJobExecute_HappyPathStatusTransitions(t *testing.T) {
	repo := &fakeCustomerImportJobRepo{
		job: &model.CustomerImportJob{JobID: "imp_ok", Status: "prechecked", FilePath: "in-memory", DedupStrategy: "skip"},
	}
	svc := &CustomerImportJobService{repo: repo, readCSVFileFn: func(string) ([][]string, error) {
		return [][]string{{"phone"}}, nil
	}}
	report, err := svc.Execute(context.Background(), "imp_ok")
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if report.Status != "completed" || repo.job.Status != "completed" {
		t.Fatalf("report=%+v job.Status=%q", report, repo.job.Status)
	}
	if repo.updateStatusCalls != 1 {
		t.Fatalf("UpdateStatus calls=%d want 1", repo.updateStatusCalls)
	}
}
