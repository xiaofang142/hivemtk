package service

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func xcrmTransferFixture(t *testing.T) (*gorm.DB, context.Context, CustomerDataScope) {
	t.Helper()
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })
	t.Setenv("IMPORT_JOB_DIR", t.TempDir())
	database := testutil.NewTestDB(t, &model.Customer{}, &model.CustomerImportJob{}, &model.CustomerCompanyRelation{}, &model.Company{}, &model.CustomerTagAssignment{}, &model.Dictionary{}, &model.DictionaryTransition{}, &model.OperationLog{}, &model.SystemUser{})
	ctx := tenant.WithTenantID(context.Background(), 7814)
	actor := model.SystemUser{TenantID: 7814, ID: 7, Username: "transfer-actor"}
	if err := database.WithContext(ctx).Create(&actor).Error; err != nil {
		t.Fatal(err)
	}
	return database.WithContext(ctx), ctx, CustomerDataScope{UserID: 7, RestrictedAccounts: true, AccountIDs: []string{"A", "B"}, AccountRules: []CustomerAccountRule{{AccountID: "A", Industries: []string{"ecommerce"}, Role: "writer"}, {AccountID: "B", Role: "viewer"}}}
}

func TestXCRM14ImportMatchesPrecheckAndOwnedHistory(t *testing.T) {
	database, ctx, scope := xcrmTransferFixture(t)
	jobs := NewCustomerImportJobService()
	contents := "姓名,手机号,行业,来源账号,负责人,业务类型,需求分类,标签\n新建,13000000001,电商,A,7,直销,索样,客户\n重复,13000000001,ecommerce,A,7,direct_sales,sample,客户\n只读,13000000002,电商,B,7,,,\n停用,13000000003,legacy_retail,A,7,,,\n非法,13000000004,电商,A,7x,,,\n"
	preview, err := PrecheckWithScope(ctx, nil, jobs, 7, "mixed.csv", strings.NewReader(contents), scope, NewSeedOnlyDictionaryService())
	if err != nil || preview.TotalRows != 5 || preview.ValidRows != 2 || preview.DuplicateRows != 1 || preview.DeniedRows != 1 || preview.InvalidRows != 3 {
		t.Fatalf("5 行中应有 2 行可处理、1 行重复、3 行无效（含 1 行越权），实际 %+v %v", preview, err)
	}
	job, err := jobs.GetScoped(ctx, scope, 7, preview.JobID)
	if err != nil || job.UpdatedAt.IsZero() || job.Status != "prechecked" {
		t.Fatalf("预检版本缺失 %+v %v", job, err)
	}
	confirmation := ImportExecutionConfirmation{Action: "execute", ExpectedUpdatedAt: job.UpdatedAt}
	if _, err := jobs.ExecuteScoped(ctx, scope, 7, preview.JobID); !errors.Is(err, ErrImportJobChanged) {
		t.Fatalf("未确认不能执行预检作业 %v", err)
	}
	result, err := jobs.ExecuteScoped(ctx, scope, 7, preview.JobID, confirmation)
	if err != nil || result.SuccessRows != 1 || result.SkippedRows != 1 || result.FailedRows != 3 || result.DeniedRows != preview.DeniedRows || result.DuplicateRows != preview.DuplicateRows || len(result.Errors) != 3 {
		t.Fatalf("执行统计和预检不一致 %+v %v", result, err)
	}
	var logs []model.OperationLog
	if err := database.Where("user_id = ? AND resource_id = ?", 7, preview.JobID).Order("id").Find(&logs).Error; err != nil || len(logs) != 2 || logs[0].Action != "customer_import_precheck" || logs[1].Action != "customer_import" || !strings.Contains(logs[1].Detail, "written=1") {
		t.Fatalf("预检及执行须记录同一批次 %+v %v", logs, err)
	}
	var customers []model.Customer
	if err := database.Find(&customers).Error; err != nil || len(customers) != 1 {
		t.Fatalf("仅应创建一人，实际 %+v %v", customers, err)
	}
	customer := customers[0]
	if customer.Name != "新建" || customer.OwnerUserID == nil || *customer.OwnerUserID != 7 || customer.Industry != "ecommerce" || customer.FirstTouchAt != nil || customer.LastTouchAt != nil || !json.Valid([]byte(customer.Tags)) || !strings.Contains(customer.Tags, "客户") {
		t.Fatalf("实际写入值或触达时间不符 %+v", customer)
	}
	var categories struct{ BusinessType, RequirementCategory string }
	if err := database.Model(&model.Customer{}).Where("id = ?", customer.ID).Scan(&categories).Error; err != nil || categories.BusinessType != "direct_sales" || categories.RequirementCategory != "sample" {
		t.Fatalf("业务分类未入库 %+v %v", categories, err)
	}
	other := uint(8)
	for i := 0; i < 20; i++ {
		if err := jobs.Create(ctx, &model.CustomerImportJob{CreatedBy: &other}); err != nil {
			t.Fatal(err)
		}
	}
	history, total, err := jobs.ListScoped(ctx, scope, 7, 1, 20)
	if err != nil || total != 1 || len(history) != 1 || history[0].JobID != preview.JobID {
		t.Fatalf("需先筛选本人的作业，再分页，实际 %+v %d %v", history, total, err)
	}
	content, _, err := jobs.ErrorReportCSVScoped(ctx, scope, 7, preview.JobID)
	if err != nil {
		t.Fatal(err)
	}
	report := xcrmReadCSV(t, content)
	if len(report) != 4 || report[1][0] != "4" || report[2][0] != "5" || report[3][0] != "6" || bytes.Contains(content, []byte("1300000")) {
		t.Fatalf("下载的错误报告行号或脱敏不符 %s", content)
	}
	if _, err := jobs.ExecuteScoped(ctx, scope, 7, preview.JobID, confirmation); !errors.Is(err, ErrImportJobChanged) {
		t.Fatal("已完成的作业不能重复执行")
	}
}

func TestXCRM14ImportUpdateRelationTimeAndRevocation(t *testing.T) {
	database, ctx, scope := xcrmTransferFixture(t)
	jobs := NewCustomerImportJobService()
	admin := CustomerDataScope{UserID: 7, AllAccounts: true, RestrictedAccounts: true}
	company := model.Company{TenantID: 7814, Name: "公司"}
	if err := database.Create(&company).Error; err != nil {
		t.Fatal(err)
	}
	touched := time.Unix(1700000000, 0)
	old := model.Customer{TenantID: 7814, Name: "原客户", Phone: "13000000005", Industry: "ecommerce", SourceAccountID: "A", FirstTouchAt: &touched, LastTouchAt: &touched}
	if err := database.Create(&old).Error; err != nil {
		t.Fatal(err)
	}
	contents := fmt.Sprintf("phone,name,source_account_id,company_id,industry\n13000000005,更新,A,%d,ecommerce\n", company.ID)
	preview, err := jobs.Precheck(ctx, "update.csv", strings.NewReader(contents), "customer", "update", "{}", &importRowGuard{scope: admin, actorID: 7, permission: jobs.permission, companyRepo: jobs.companyRepo})
	if err != nil || preview.ValidRows != 1 || preview.DuplicateRows != 1 {
		t.Fatalf("预检应提示更新一人 %+v %v", preview, err)
	}
	revoked := CustomerDataScope{UserID: 7, RestrictedAccounts: true}
	confirmation := ImportExecutionConfirmation{Action: "execute", ExpectedUpdatedAt: preview.UpdatedAt}
	if _, err := jobs.ExecuteScoped(ctx, revoked, 7, preview.JobID, confirmation); !errors.Is(err, ErrImportJobForbidden) {
		t.Fatalf("撤权后应拒绝执行 %v", err)
	}
	result, err := jobs.ExecuteScoped(ctx, admin, 7, preview.JobID, confirmation)
	if err != nil || result.UpdatedRows != 1 {
		t.Fatalf("应更新一人 %+v %v", result, err)
	}
	var actual model.Customer
	if err := database.First(&actual, "id = ?", old.ID).Error; err != nil || actual.Name != "更新" || actual.CompanyID == nil || *actual.CompanyID != company.ID || actual.FirstTouchAt == nil || !actual.FirstTouchAt.Equal(touched) || actual.LastTouchAt == nil || !actual.LastTouchAt.Equal(touched) {
		t.Fatalf("客户关系或实际触达错误 %+v %v", actual, err)
	}
	relations, err := jobs.companyRepo.ListRelationsByCompany(ctx, company.ID)
	if err != nil || len(relations) != 1 || !relations[0].IsPrimary || relations[0].CustomerID != old.ID {
		t.Fatalf("主公司反查错误 %+v %v", relations, err)
	}
	preview, err = jobs.Precheck(ctx, "move.csv", strings.NewReader("phone,source_account_id,industry\n13000000005,A,ecommerce\n"), "customer", "update", "{}", &importRowGuard{scope: scope, actorID: 7, permission: jobs.permission})
	if err != nil || preview.ValidRows != 1 {
		t.Fatalf("原账号应可改 %+v %v", preview, err)
	}
	if err := database.Model(&old).Update("source_account_id", "B").Error; err != nil {
		t.Fatal(err)
	}
	result, err = jobs.ExecuteScoped(ctx, scope, 7, preview.JobID, ImportExecutionConfirmation{Action: "execute", ExpectedUpdatedAt: preview.UpdatedAt})
	if err != nil || result.FailedRows != 1 || result.DeniedRows != 1 || result.UpdatedRows != 0 {
		t.Fatalf("不能将只读客户转到可写账号 %+v %v", result, err)
	}
}

func TestXCRM23RejectSpreadsheetBeforeSavingJob(t *testing.T) {
	_, ctx, scope := xcrmTransferFixture(t)
	jobs, dir := NewCustomerImportJobService(), os.Getenv("IMPORT_JOB_DIR")
	book := buildTestXLSX(t, [][]string{{"phone"}, {"13000000010"}})
	for _, input := range []struct {
		name    string
		content []byte
	}{{"import.xlsx", book}, {"renamed.csv", book}, {"fake.xlsx", []byte("phone\n13000000010\n")}, {"broken.csv", []byte("phone\n\"broken\n")}, {"empty.csv", []byte("phone\n")}} {
		if _, err := PrecheckWithScope(ctx, nil, jobs, 7, input.name, bytes.NewReader(input.content), scope); err == nil {
			t.Errorf("不应接受 %s", input.name)
		}
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatalf("格式非法不可留存文件 %v %v", files, err)
	}
	if _, total, err := jobs.List(ctx, 1, 20); err != nil || total != 0 {
		t.Fatalf("不应创建作业 %d %v", total, err)
	}
}

func xcrmReadCSV(t *testing.T, content []byte) [][]string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "download.csv")
	if err := os.WriteFile(path, content, 0600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	rows, err := csv.NewReader(file).ReadAll()
	if err != nil || len(rows) == 0 {
		t.Fatalf("下载文件不是 CSV %v", err)
	}
	rows[0][0] = strings.TrimPrefix(rows[0][0], "\uFEFF")
	return rows
}

func TestXCRM24RejectUnsupportedExportContracts(t *testing.T) {
	for _, entity := range []string{"company", "contact", "supplier", "service_provider", "customer,company"} {
		if _, err := NormalizeExportFields(entity, []string{"name"}); err == nil {
			t.Errorf("未实现的对象须拒绝 %s", entity)
		}
	}
	for _, raw := range []string{"entity_type=company", "entity_types[]=supplier", "entity_type=customer&entity_type=contact", "type=contact", "format=xlsx", "format=json&format=csv", "source_account_id[]=A", "source_account_id=A&source_account_id=B", "owner_user_id=unknown"} {
		params, err := url.ParseQuery(raw)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := customerFileQuery(t.Context(), params, nil); !errors.Is(err, ErrCustomerExportInvalid) {
			t.Errorf("不支持的请求不得放宽导出范围 %q: %v", raw, err)
		}
	}
}

func TestXCRM14LegacyJSONNameAndEmptyRow(t *testing.T) {
	database, ctx, scope := xcrmTransferFixture(t)
	scope.OnlyOwned = true
	row := CustomerImportRow{Name: "仅有姓名", SourceAccountID: "A", Industry: "电商"}
	result, err := NewCustomerImportExportService().Import(ctx, scope, []CustomerImportRow{row, {}}, "")
	if err != nil || result.Created != 1 || result.Skipped != 1 || len(result.Errors) != 0 {
		t.Fatalf("旧 JSON 应接受有姓名的客户并跳过空行 %+v %v", result, err)
	}
	var customer model.Customer
	if err := database.Where("name = ?", row.Name).First(&customer).Error; err != nil || customer.OwnerUserID == nil || *customer.OwnerUserID != scope.UserID {
		t.Fatalf("仅本人范围的新客户未绑定当前负责人 %+v %v", customer, err)
	}
	jobs := NewCustomerImportJobService()
	if _, err := jobs.PrecheckCustomerCSV(ctx, scope, "no-id.csv", strings.NewReader("name,source_account_id,industry\n仅有姓名,A,电商\n"), "customer", "skip", "", nil); !errors.Is(err, ErrCustomerCSVInvalid) {
		t.Fatalf("CSV 缺少身份列须拒绝 %v", err)
	}
	preview, err := jobs.PrecheckCustomerCSV(ctx, scope, "blank-id.csv", strings.NewReader("name,source_account_id,industry,phone\n仅有姓名,A,电商,\n"), "customer", "skip", "", nil)
	if err != nil || preview.InvalidRows != 1 || preview.ValidRows != 0 {
		t.Fatalf("CSV 必须有身份标识 %+v %v", preview, err)
	}
}

func TestXCRM14JSONHistoryAndMergedCustomerGuard(t *testing.T) {
	database, ctx, scope := xcrmTransferFixture(t)
	service := NewCustomerImportExportService()
	jobs := NewCustomerImportJobService()
	master := model.Customer{TenantID: 7814, SourceAccountID: "A", Industry: "ecommerce", Name: "原姓名", Phone: "13000000023", CRMOrigins: `[{"source_account_id":"A"},{"source_account_id":"B"}]`}
	if err := database.Create(&master).Error; err != nil {
		t.Fatal(err)
	}
	projected := model.Customer{CRMProjected: true, SourceAccountID: "A", Industry: "ecommerce"}
	if customerImportAllowed(&importRowGuard{scope: scope, permission: jobs.permission}, &projected) {
		t.Fatal("部分可见的合并主档不可写入")
	}
	rows := []CustomerImportRow{
		{Name: "不应写入", Phone: master.Phone, SourceAccountID: "A", Industry: "电商"},
		{Name: "新客户", Phone: "13000000024", SourceAccountID: "A", Industry: "电商", BusinessType: "直销", RequirementCategory: "索样"},
		{Name: "更名", Phone: "13000000024"},
	}
	result, err := service.Import(ctx, scope, rows, "伪造姓名")
	if err != nil || result.Created != 1 || result.Updated != 1 || result.Denied != 1 || result.JobID == "" {
		t.Fatalf("JSON 兼容写入错误 %+v %v", result, err)
	}
	job, err := jobs.GetScoped(ctx, scope, 7, result.JobID)
	if err != nil || job.TotalRows != 3 || job.FailedRows != 1 || job.SuccessRows != 2 || job.UpdatedRows != 1 || job.Status != "completed" {
		t.Fatalf("JSON 批次未保存 %+v %v", job, err)
	}
	var log model.OperationLog
	if err := database.Where("resource_id = ? AND action = ?", result.JobID, "customer_import").First(&log).Error; err != nil || log.Username == "伪造姓名" || strings.Contains(log.Detail, master.Phone) {
		t.Fatalf("JSON 批次审计错误 %+v %v", log, err)
	}
	preview, err := jobs.PrecheckCustomerCSV(ctx, scope, "merged.csv", strings.NewReader("phone,name\n"+master.Phone+",不应写入\n"), "customer", "update", "", nil)
	if err != nil || preview.DeniedRows != 1 || preview.ValidRows != 0 {
		t.Fatalf("CSV 预检未拒绝合并主档 %+v %v", preview, err)
	}
	if _, err := jobs.ExecuteScoped(ctx, scope, 7, preview.JobID, ImportExecutionConfirmation{Action: "execute", ExpectedUpdatedAt: preview.UpdatedAt}); !errors.Is(err, ErrImportPrecheckInvalid) {
		t.Fatalf("全部越权的预检不得执行 %v", err)
	}
	mixed, err := jobs.PrecheckCustomerCSV(ctx, scope, "mixed.csv", strings.NewReader("phone,name,source_account_id,industry\n"+master.Phone+",不应写入,A,ecommerce\n13000000025,应写入,A,ecommerce\n"), "customer", "update", "", nil)
	if err != nil || mixed.DeniedRows != 1 || mixed.ValidRows != 1 {
		t.Fatalf("混合批次应拒绝合并主档 %+v %v", mixed, err)
	}
	report, err := jobs.ExecuteScoped(ctx, scope, 7, mixed.JobID, ImportExecutionConfirmation{Action: "execute", ExpectedUpdatedAt: mixed.UpdatedAt})
	if err != nil || report.DeniedRows != 1 || report.UpdatedRows != 0 || report.SuccessRows != 1 || report.FailedRows != 1 {
		t.Fatalf("CSV 执行未拒绝合并主档 %+v %v", report, err)
	}
	var stored model.Customer
	if err := database.First(&stored, "id = ?", master.ID).Error; err != nil || stored.Name != master.Name {
		t.Fatalf("合并主档被改写 %+v %v", stored, err)
	}
}

type rejectedImportCompanyRelation struct{ repository.CompanyRepository }

func (rejectedImportCompanyRelation) UpsertRelation(context.Context, *model.CustomerCompanyRelation) error {
	return errors.New("公司关系写入失败")
}

func TestXCRM14DictRecheckRollbackAndRetry(t *testing.T) {
	database, ctx, scope := xcrmTransferFixture(t)
	scope.AllAccounts = true
	jobs := NewCustomerImportJobService()
	company := model.Company{TenantID: 7814, Name: "测试公司"}
	if err := database.Create(&company).Error; err != nil {
		t.Fatal(err)
	}
	contents := fmt.Sprintf("mobile,industry,source_account_id,tags,company_id\n13000000029,电商,A,客户,%d\n", company.ID)
	preview, err := jobs.PrecheckCustomerCSV(ctx, scope, "mapped.csv", strings.NewReader(contents), "customer", "error", `{"mobile":"phone"}`, nil)
	if err != nil || preview.ValidRows != 1 || len(preview.Mapping) != 1 || preview.Mapping["mobile"] != "phone" || len(preview.ResolvedMapping) != 5 || preview.ResolvedMapping["company_id"] != "company_id" {
		t.Fatalf("预检失败 %+v %v", preview, err)
	}
	dictionary := model.Dictionary{ParentCode: CRMDictIndustry, Code: "ecommerce", Name: "电商", Enabled: true}
	if err := database.Create(&dictionary).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Model(&dictionary).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	report, err := jobs.ExecuteScoped(ctx, scope, 7, preview.JobID, ImportExecutionConfirmation{Action: "execute", ExpectedUpdatedAt: preview.UpdatedAt})
	if err != nil || report.FailedRows != 1 || len(report.Errors) != 1 || report.Errors[0].Field != "industry" {
		t.Fatalf("预检后字典停用应阻止写入 %+v %v", report, err)
	}
	if err := database.Model(&dictionary).Update("enabled", true).Error; err != nil {
		t.Fatal(err)
	}
	companies := jobs.companyRepo
	jobs.companyRepo = rejectedImportCompanyRelation{companies}
	failed, err := jobs.GetScoped(ctx, scope, 7, preview.JobID)
	if err != nil || failed.Status != "failed" || !failed.UpdatedAt.After(preview.UpdatedAt) {
		t.Fatalf("首次失败应推进作业版本 %+v %v", failed, err)
	}
	retry := ImportExecutionConfirmation{Action: "retry", ExpectedUpdatedAt: failed.UpdatedAt}
	if _, err := jobs.ExecuteScoped(ctx, CustomerDataScope{UserID: 7, RestrictedAccounts: true}, 7, preview.JobID, retry); !errors.Is(err, ErrImportJobForbidden) {
		t.Fatalf("撤权后不得认领失败作业 %v", err)
	}
	if stored, err := jobs.GetScoped(ctx, scope, 7, preview.JobID); err != nil || stored.Status != "failed" || !stored.UpdatedAt.Equal(failed.UpdatedAt) || stored.ErrorReport != failed.ErrorReport {
		t.Fatalf("撤权重试改变了失败回执 %+v %v", stored, err)
	}
	report, err = jobs.ExecuteScoped(ctx, scope, 7, preview.JobID, retry)
	if err != nil || report.FailedRows != 1 || report.SuccessRows != 0 {
		t.Fatalf("关系写入失败必须整行回滚 %+v %v", report, err)
	}
	if row, err := repository.NewCustomerRepository().GetByPhone(ctx, "13000000029"); err != nil || row != nil {
		t.Fatalf("关系写入失败后残留客户 %+v %v", row, err)
	}
	jobs.companyRepo = companies
	rolledBack, err := jobs.GetScoped(ctx, scope, 7, preview.JobID)
	if err != nil || rolledBack.Status != "failed" || !rolledBack.UpdatedAt.After(failed.UpdatedAt) {
		t.Fatalf("回滚后应保存新失败版本 %+v %v", rolledBack, err)
	}
	if _, err := jobs.ExecuteScoped(ctx, scope, 7, preview.JobID, retry); !errors.Is(err, ErrImportJobChanged) {
		t.Fatalf("重试必须使用最新版本 %v", err)
	}
	report, err = jobs.ExecuteScoped(ctx, scope, 7, preview.JobID, ImportExecutionConfirmation{Action: "retry", ExpectedUpdatedAt: rolledBack.UpdatedAt})
	if err != nil || report.SuccessRows != 1 || report.UpdatedRows != 0 {
		t.Fatalf("失败批次重试应写入一行 %+v %v", report, err)
	}
	duplicate, err := jobs.PrecheckCustomerCSV(ctx, scope, "duplicate.csv", strings.NewReader("phone\n13000000029\n"), "customer", "error", "", nil)
	if err != nil || duplicate.InvalidRows != 1 || duplicate.DuplicateRows != 1 {
		t.Fatalf("重复策略预检错误 %+v %v", duplicate, err)
	}
	if _, err := jobs.ExecuteScoped(ctx, scope, 7, duplicate.JobID, ImportExecutionConfirmation{Action: "execute", ExpectedUpdatedAt: duplicate.UpdatedAt}); !errors.Is(err, ErrImportPrecheckInvalid) {
		t.Fatalf("全部重复且策略为 error 时不得认领作业 %v", err)
	}
	lateDuplicate, err := jobs.PrecheckCustomerCSV(ctx, scope, "late.csv", strings.NewReader("phone\n13000000030\n"), "customer", "error", "", nil)
	if err != nil || lateDuplicate.ValidRows != 1 || lateDuplicate.DuplicateRows != 0 {
		t.Fatalf("预检时不应重复 %+v %v", lateDuplicate, err)
	}
	if err := database.Create(&model.Customer{TenantID: 7814, Phone: "13000000030"}).Error; err != nil {
		t.Fatal(err)
	}
	report, err = jobs.ExecuteScoped(ctx, scope, 7, lateDuplicate.JobID, ImportExecutionConfirmation{Action: "execute", ExpectedUpdatedAt: lateDuplicate.UpdatedAt})
	if err != nil || report.FailedRows != 1 || report.DuplicateRows != 1 || report.SuccessRows != 0 {
		t.Fatalf("重复策略执行错误 %+v %v", report, err)
	}
}

func TestXCRM15JSONExportMatchesSelectedColumns(t *testing.T) {
	database, ctx, scope := xcrmTransferFixture(t)
	scope.AccountRules[0].SourceAccountIDs = []string{"A", "old-a"}
	customers := []model.Customer{
		{TenantID: 7814, Name: "目标", SourceAccountID: "old-a", Industry: "ecommerce", BusinessType: "direct_sales", RequirementCategory: "sample", Phone: "13900000020", Email: "private@example.com"},
		{TenantID: 7814, Name: "其他", SourceAccountID: "B", Industry: "ecommerce", BusinessType: "direct_sales", RequirementCategory: "sample", Phone: "13900000021"},
	}
	if err := database.Create(&customers).Error; err != nil {
		t.Fatal(err)
	}
	params := url.Values{"fields": {"name,email"}, "source_account_id": {"A"}, "industry": {"电商"}, "business_type": {"直销"}, "requirement_category": {"索样"}}
	job, err := NewCustomerImportExportService().ExportCustomerFile(ctx, scope, params, NewSeedOnlyDictionaryService())
	if err != nil || job.Format != "json" {
		t.Fatalf("默认 JSON 导出失败 %v", err)
	}
	path := filepath.Join(t.TempDir(), "customers.json")
	if err := os.WriteFile(path, job.FileContent, 0600); err != nil {
		t.Fatal(err)
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		JobID  string `json:"job_id"`
		Rows   []map[string]string
		Total  int
		Masked bool `json:"sensitive_masked"`
	}
	if err := json.Unmarshal(contents, &result); err != nil || result.Total != 1 || !result.Masked || result.JobID != job.JobID || len(result.Rows) != 1 || len(result.Rows[0]) != 2 || result.Rows[0]["email"] != "p***@example.com" || result.Rows[0]["name"] != "目标" {
		t.Fatalf("JSON 导出行、列、脱敏或批次错误 %s %v", contents, err)
	}
}

func TestXCRM15ExportFileSelectionAcrossPages(t *testing.T) {
	database, ctx, scope := xcrmTransferFixture(t)
	customers := make([]model.Customer, 0, 508)
	for i := 0; i < 508; i++ {
		customers = append(customers, model.Customer{TenantID: 7814, SourceAccountID: "A", Industry: "ecommerce", Name: fmt.Sprintf("客户,%04d", i), Phone: fmt.Sprintf("1390000%04d", i)})
	}
	customers[503].SourceAccountID = "B"
	customers[504].SourceAccountID = "C"
	customers[505].Industry = "finance"
	customers[506].MergedIntoID = "merged"
	customers[507].Name = "不匹配"
	if err := database.CreateInBatches(&customers, 100).Error; err != nil {
		t.Fatal(err)
	}
	service := NewCustomerImportExportService()
	params := url.Values{"entity_type": {"customer"}, "format": {"csv"}, "keyword": {"客户"}, "source_account_id": {"A"}, "fields": {"name,phone"}}
	job, err := service.ExportCustomerFile(ctx, scope, params, nil)
	if err != nil || job.Exported != 503 || !job.Masked {
		t.Fatalf("导出总数或脱敏不符 %+v %v", job, err)
	}
	rows := xcrmReadCSV(t, job.FileContent)
	if len(rows) != 504 || strings.Join(rows[0], ",") != "name,phone" {
		t.Fatalf("导出行列不符 %d %v", len(rows), rows[0])
	}
	seen := map[string]string{}
	for _, row := range rows[1:] {
		seen[row[0]] = row[1]
	}
	for i := 0; i < 503; i++ {
		if seen[customers[i].Name] != fmt.Sprintf("139****%04d", i) {
			t.Fatalf("导出客户缺失或电话未脱敏 %d", i)
		}
	}
	var audit model.OperationLog
	if err := database.Where("user_id = ? AND resource_id = ?", 7, job.JobID).First(&audit).Error; err != nil || !strings.Contains(audit.Detail, "503") || strings.Contains(audit.Detail, "1390000") || audit.Username == "spoof" {
		t.Fatalf("审计数量或操作者不符 %+v %v", audit, err)
	}
	params.Set("source_account_id", "C")
	denied, err := service.ExportCustomerFile(ctx, scope, params, nil)
	if !errors.Is(err, ErrExportJobForbidden) && (err != nil || denied.Exported != 0) {
		t.Fatalf("无权账号不得扩大导出范围 %+v %v", denied, err)
	}
	for _, format := range []string{"xlsx", "ods"} {
		params.Set("format", format)
		if _, err := service.ExportCustomerFile(ctx, scope, params, nil); err == nil {
			t.Fatalf("未实现的格式 %s 须拒绝", format)
		}
	}
}
