package service

import (
	"context"
	"encoding/json"
	"errors"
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

func TestImportJobRejectsAmbiguousMapping(t *testing.T) {
	for _, mapping := range []string{`{"电话":"phone","手机":"Phone"}`, `{"Phone":"phone"," phone ":"email"}`, `{"电话":""}`, `null`} {
		if _, err := parseMapping(mapping); err == nil {
			t.Errorf("未拒绝冲突或空映射 %s", mapping)
		}
		repo := &fakeCustomerImportJobRepo{job: &model.CustomerImportJob{Status: "prechecked", FilePath: "saved.csv", MappingJSON: mapping}}
		svc := &CustomerImportJobService{repo: repo, readCSVFileFn: func(string) ([][]string, error) { return [][]string{{"phone"}}, nil }}
		if _, err := svc.Execute(context.Background(), "imp_A"); err == nil || repo.job.Status != "prechecked" {
			t.Errorf("已有作业的无效映射不能回退为按默认表头执行 %s", mapping)
		}
	}
}

func TestCustomerDedupKey(t *testing.T) {
	if got := customerDedupKey(map[string]string{"phone": "138"}); got != "phone:138" {
		t.Fatalf("got %q", got)
	}
	if got := customerDedupKey(map[string]string{"email": "A@B.COM"}); got != "email:a@b.com" {
		t.Fatalf("got %q", got)
	}
	if got := customerDedupKey(map[string]string{}); got != "" {
		t.Fatalf("got %q", got)
	}
}

func TestImportJobCSVSizeBoundary(t *testing.T) {
	const limit = 10 << 20
	file := "phone\n" + strings.Repeat("1", limit-6)
	if rows, err := readCSV(strings.NewReader(file)); err != nil || len(rows) != 2 || len(rows[1][0]) != limit-6 {
		t.Fatalf("达到上限的 CSV 应完整读取: %v", err)
	}
	if rows, err := readCSV(strings.NewReader(file + "2")); err == nil || rows != nil {
		t.Fatal("超过上限时不能截断行后通过预检")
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
	headers := normalizeHeaders(rows[0])
	idx := map[string]int{}
	for i, h := range headers {
		idx[h] = i
	}
	rec := mapRow(headers, idx, map[string]string{}, rows[1])
	if rec["name"] != "张三" || rec["phone"] != "13800138000" {
		t.Fatalf("rec=%#v", rec)
	}
}

func TestImportJobCSVStoredRoundTripAtUploadLimit(t *testing.T) {
	t.Setenv("IMPORT_JOB_DIR", t.TempDir())
	const limit = 10 << 20
	value := strings.Repeat(`1"`, (limit-6)/2)
	rows, err := readCSV(strings.NewReader("phone\n" + value))
	if err != nil {
		t.Fatal(err)
	}
	svc := &CustomerImportJobService{}
	path, err := svc.saveImportFile("imp_test", "numbers.csv", rows)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := readCSVFile(path)
	if err != nil || len(saved) != 2 || saved[1][0] != value {
		t.Fatalf("转义后的已保存文件必须能完整读取: %v", err)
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
		job:        &model.CustomerImportJob{JobID: "imp_run_fail", Status: "pending", FilePath: "/no/such/file.csv"},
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
		job: &model.CustomerImportJob{JobID: "imp_read_fail", Status: "pending", FilePath: "/no/such/file.csv", TotalRows: 7},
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
		job: &model.CustomerImportJob{JobID: "imp_final_fail", Status: "pending", FilePath: "in-memory", DedupStrategy: "skip"},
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
		job: &model.CustomerImportJob{JobID: "imp_ok", Status: "pending", FilePath: "in-memory", DedupStrategy: "skip"},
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
