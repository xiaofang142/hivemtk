package service

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

const (
	customerImportMaxBytes = 10 << 20
	customerImportMaxRows  = 10000
)

type CustomerImportRow struct {
	Name                string
	Phone               string
	Email               string
	Industry            string
	SourceAccountID     string
	SourceChannel       string
	OwnerUserID         uint
	Tags                string
	CompanyID           string
	BusinessType        string
	RequirementCategory string
}

type CustomerImportResult struct {
	JobID   string   `json:"job_id"`
	Total   int      `json:"total"`
	Created int      `json:"created"`
	Updated int      `json:"updated"`
	Skipped int      `json:"skipped"`
	Denied  int      `json:"denied"`
	Errors  []string `json:"errors,omitempty"`
}

type ImportPrecheckBrief struct {
	JobID         string                   `json:"job_id"`
	TotalRows     int                      `json:"total_rows"`
	ValidRows     int                      `json:"valid_rows"`
	InvalidRows   int                      `json:"invalid_rows"`
	DuplicateRows int                      `json:"duplicate_rows"`
	DeniedRows    int                      `json:"denied_rows"`
	Mapping       map[string]string        `json:"mapping"`
	Errors        []ImportPrecheckRowError `json:"errors"`
}

type CustomerExportRow struct {
	ID                  string `json:"id"`
	Name                string `json:"name"`
	Phone               string `json:"phone"`
	Email               string `json:"email"`
	Industry            string `json:"industry"`
	SourceAccountID     string `json:"source_account_id"`
	OwnerUserID         string `json:"owner_user_id,omitempty"`
	Tags                string `json:"tags,omitempty"`
	BusinessType        string `json:"business_type,omitempty"`
	RequirementCategory string `json:"requirement_category,omitempty"`
	SourceChannel       string `json:"source_channel,omitempty"`
	CompanyID           string `json:"company_id,omitempty"`
}

type CustomerExportResult struct {
	JobID           string              `json:"job_id"`
	Rows            []CustomerExportRow `json:"rows"`
	Total           int64               `json:"total"`
	SensitiveMasked bool                `json:"sensitive_masked"`
}

type CustomerImportExportService struct {
	permission *CustomerPermissionService
	customers  repository.CustomerRepository
	scopeRepo  repository.CRMCustomerRepository
}

func NewCustomerImportExportService() *CustomerImportExportService {
	return &CustomerImportExportService{
		permission: NewCustomerPermissionService(),
		customers:  repository.NewCustomerRepository(),
		scopeRepo:  repository.NewCRMCustomerRepository(),
	}
}

func ParseCustomerCSV(r io.Reader) ([]CustomerImportRow, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	rows := make([]CustomerImportRow, 0)
	first := true
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("CSV 解析失败: %w", err)
		}
		if first {
			first = false
			if len(rec) > 0 && strings.TrimSpace(strings.ToLower(rec[0])) == "name" {
				continue
			}
		}
		if len(rec) == 0 || strings.TrimSpace(strings.Join(rec, "")) == "" {
			continue
		}
		get := func(i int) string {
			if i < len(rec) {
				return strings.TrimSpace(rec[i])
			}
			return ""
		}
		ownerID, _ := strconv.ParseUint(get(6), 10, 32)
		rows = append(rows, CustomerImportRow{
			Name: get(0), Phone: get(1), Email: get(2), Industry: get(3),
			SourceAccountID: get(4), SourceChannel: get(5),
			OwnerUserID: uint(ownerID), Tags: get(7),
		})
	}
	return rows, nil
}

func (row CustomerImportRow) fields() map[string]string {
	fields := map[string]string{"name": row.Name, "phone": row.Phone, "email": row.Email, "industry": row.Industry, "source_account_id": row.SourceAccountID, "source_channel": row.SourceChannel, "tags": row.Tags, "company_id": row.CompanyID, "business_type": row.BusinessType, "requirement_category": row.RequirementCategory}
	if row.OwnerUserID > 0 {
		fields["owner_user_id"] = strconv.FormatUint(uint64(row.OwnerUserID), 10)
	}
	for key, value := range fields {
		fields[key] = strings.TrimSpace(value)
	}
	return fields
}

func (s *CustomerImportExportService) Import(ctx context.Context, scope CustomerDataScope, rows []CustomerImportRow, _ string) (*CustomerImportResult, error) {
	return s.ImportCustomerRows(ctx, scope, rows, "update", nil)
}

func (s *CustomerImportExportService) ImportCustomerRows(ctx context.Context, scope CustomerDataScope, rows []CustomerImportRow, strategy string, dictionaries crmBusinessDictReader) (*CustomerImportResult, error) {
	if scope.UserID == 0 || tenant.WriteTenantID(ctx) == 0 || tenant.IsSystemScope(ctx) {
		return nil, ErrImportJobForbidden
	}
	if len(rows) == 0 || len(rows) > customerImportMaxRows {
		return nil, ErrCustomerCSVInvalid
	}
	if strategy == "" {
		strategy = "update"
	}
	if normalizeDedupStrategy(strategy) != strategy {
		return nil, ErrCustomerImportMapping
	}
	jobs := NewCustomerImportJobService()
	jobs.custRepo = s.customers
	guard := &importRowGuard{scope: scope, actorID: scope.UserID, permission: s.permission, companyRepo: jobs.companyRepo, dictionaries: dictionaries}
	result := &CustomerImportResult{JobID: fmt.Sprintf("imp_%d", time.Now().UnixNano()), Total: len(rows)}
	job := &model.CustomerImportJob{JobID: result.JobID, EntityType: "customer", FileName: "customers.json", CreatedBy: &scope.UserID, TotalRows: len(rows), Status: "running", DedupStrategy: strategy}
	if err := jobs.repo.Create(ctx, job); err != nil {
		RecordCRMAction(ctx, scope, "customer_import", "customer_import_job", result.JobID, false, "JSON 批次创建失败")
		return nil, err
	}
	issues := make([]ImportPrecheckRowError, 0)
	batch := newCustomerImportBatch(jobs, guard, strategy, result.JobID)
	batch.legacyJSON = true
	for i, row := range rows {
		fields := row.fields()
		if fields["name"] == "" && fields["phone"] == "" && fields["email"] == "" {
			result.Skipped++
			continue
		}
		outcome := batch.write(ctx, fields, i+1)
		switch {
		case outcome.failed:
			issues = append(issues, outcome.issue)
			if outcome.denied {
				result.Denied++
			}
			result.Errors = append(result.Errors, fmt.Sprintf("第 %d 行：%s", i+1, outcome.issue.Message))
		case outcome.skipped:
			result.Skipped++
		case outcome.duplicate:
			result.Updated++
		default:
			result.Created++
		}
	}
	status := "completed"
	if len(issues) == len(rows) {
		status = "failed"
	}
	err := jobs.UpdateStatus(ctx, result.JobID, status, len(rows), result.Created+result.Updated, len(issues), result.Skipped, result.Updated, cjMustJSON(issues))
	RecordCRMAction(ctx, scope, "customer_import", "customer_import_job", result.JobID, err == nil && len(issues) == 0, fmt.Sprintf("json total=%d created=%d updated=%d skipped=%d denied=%d failed=%d strategy=%s", result.Total, result.Created, result.Updated, result.Skipped, result.Denied, len(issues), strategy))
	return result, err
}

func (s *CustomerImportExportService) Export(ctx context.Context, scope CustomerDataScope, base repository.CustomerScopeFilter, _ string) (*CustomerExportResult, error) {
	filter := s.permission.ToFilter(scope, base)
	jobID := fmt.Sprintf("exp_%d", time.Now().UnixNano())
	result, err := s.collectExport(ctx, scope, filter, jobID, 500)
	if err != nil {
		RecordCRMAction(ctx, scope, "customer_export", "customer_export_job", jobID, false, "json")
		return nil, err
	}
	RecordCRMAction(ctx, scope, "customer_export", "customer_export_job", jobID, !filter.DenyAll, fmt.Sprintf("json total=%d masked=%t", result.Total, result.SensitiveMasked))
	return result, nil
}

func (s *CustomerImportExportService) collectExport(ctx context.Context, scope CustomerDataScope, filter repository.CustomerScopeFilter, jobID string, pageSize int) (*CustomerExportResult, error) {
	masked := !scope.AllAccounts
	result := &CustomerExportResult{JobID: jobID, Rows: []CustomerExportRow{}, SensitiveMasked: masked}
	if filter.DenyAll || (!scope.AllAccounts && scope.RestrictedAccounts && len(filter.SourceAccountIDs) == 0) {
		return result, nil
	}
	if pageSize <= 0 || pageSize > 500 {
		pageSize = 500
	}
	filter.PageSize = pageSize
	for page := 1; ; page++ {
		filter.Page = page
		rows, total, err := s.scopeRepo.ListScoped(ctx, filter)
		if err != nil {
			return nil, fmt.Errorf("导出客户失败 page=%d: %w", page, err)
		}
		if page == 1 {
			result.Total = total
		}
		for _, c := range rows {
			row := CustomerExportRow{
				ID: c.ID, Name: c.Name, Industry: c.Industry,
				SourceAccountID: c.SourceAccountID, Tags: c.Tags,
				SourceChannel: c.SourceChannel, BusinessType: c.BusinessType, RequirementCategory: c.RequirementCategory,
			}
			if c.CompanyID != nil {
				row.CompanyID = strconv.FormatInt(*c.CompanyID, 10)
			}
			if c.OwnerUserID != nil {
				row.OwnerUserID = strconv.FormatUint(uint64(*c.OwnerUserID), 10)
			}
			if masked {
				row.Phone = maskPhone(c.Phone)
				row.Email = maskEmail(c.Email)
			} else {
				row.Phone = c.Phone
				row.Email = c.Email
			}
			result.Rows = append(result.Rows, row)
		}
		if len(rows) < pageSize || len(result.Rows) >= int(result.Total) {
			break
		}
	}
	if int64(len(result.Rows)) != result.Total {
		return nil, errors.New("客户结果已变化，请重试导出")
	}
	return result, nil
}

func (s *CustomerImportExportService) ExportByQuery(ctx context.Context, scope CustomerDataScope, keyword, industry string, ownerUserID uint, operatorName string) (*CustomerExportResult, error) {
	filter := repository.CustomerScopeFilter{
		Keyword: keyword, ExcludeMerged: true,
	}
	if industry != "" {
		filter.Industries = []string{industry}
	}
	if ownerUserID > 0 {
		filter.OwnerUserID = ownerUserID
	}
	return s.Export(ctx, scope, filter, operatorName)
}

func firstNonEmptyCRMValue(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

var crmImportAllowedFields = map[string]bool{
	"name": true, "phone": true, "email": true, "industry": true,
	"source_account_id": true, "source_channel": true, "owner_user_id": true,
	"tags": true, "profile_tags": true, "company_id": true, "company": true,
	"wechat_open_id": true, "douyin_open_id": true, "xiaohongshu_id": true,
	"whatsapp_phone": true, "telegram_chat_id": true,
	"business_type": true, "requirement_category": true,
}

func NormalizeImportFieldMapping(src map[string]string) map[string]string {
	out := make(map[string]string, len(src))
	for k, v := range src {
		k = strings.ReplaceAll(strings.ToLower(strings.TrimSpace(k)), " ", "_")
		v = strings.ToLower(strings.TrimSpace(v))
		if k == "" {
			continue
		}
		if crmImportAllowedFields[v] {
			if v == "company" {
				v = "company_id"
			}
			out[k] = v
		}
	}
	return out
}

func ParseCustomerFile(r io.Reader, fileName string) ([]CustomerImportRow, string, error) {
	data, err := io.ReadAll(io.LimitReader(r, customerImportMaxBytes+1))
	if err != nil {
		return nil, "", fmt.Errorf("读取导入文件失败: %w", err)
	}
	if len(data) > customerImportMaxBytes {
		return nil, "", fmt.Errorf("导入文件体积超限（上限 %d 字节）", customerImportMaxBytes)
	}
	var rows [][]string
	format := "csv"
	if isXLSXData(data) {
		format = "xlsx"
		rows, err = parseXLSXRows(data)
	} else {
		if _, zerr := zip.NewReader(bytes.NewReader(data), int64(len(data))); zerr != nil && bytes.HasPrefix(data, []byte("PK\x03\x04")) {
			return nil, "", fmt.Errorf("xlsx 文件损坏：不是有效的 Excel 工作簿")
		}
		rows, err = parseCSVRows(data)
	}
	if err != nil {
		return nil, format, err
	}
	if len(rows) > customerImportMaxRows+1 {
		return nil, format, fmt.Errorf("导入文件行数超限（上限 %d 行）", customerImportMaxRows)
	}
	if len(rows) == 0 {
		return nil, format, errors.New("导入文件为空或缺少表头")
	}
	columns, err := customerImportHeaders(rows[0], nil)
	if err != nil {
		return nil, format, err
	}
	out := make([]CustomerImportRow, 0, len(rows)-1)
	for _, rec := range rows[1:] {
		if isEmptyRow(rec) {
			continue
		}
		fields := customerImportRecord(rows[0], columns, rec)
		owner, err := cjParseUint(fields["owner_user_id"])
		if fields == nil || err != nil {
			return nil, format, ErrCustomerCSVInvalid
		}
		out = append(out, CustomerImportRow{
			Name: fields["name"], Phone: fields["phone"], Email: fields["email"],
			Industry: fields["industry"], SourceAccountID: fields["source_account_id"],
			SourceChannel: fields["source_channel"], OwnerUserID: owner,
			Tags: fields["tags"], CompanyID: fields["company_id"],
			BusinessType: fields["business_type"], RequirementCategory: fields["requirement_category"],
		})
	}
	return out, format, nil
}

func isXLSXData(data []byte) bool {
	if !bytes.HasPrefix(data, []byte("PK\x03\x04")) {
		return false
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return false
	}
	for _, f := range zr.File {
		if f.Name == "[Content_Types].xml" || strings.HasPrefix(f.Name, "xl/") {
			return true
		}
	}
	return false
}

func parseCSVRows(data []byte) ([][]string, error) {
	if len(data) >= 3 && data[0] == 0xEF && data[1] == 0xBB && data[2] == 0xBF {
		data = data[3:]
	}
	cr := csv.NewReader(bytes.NewReader(data))
	cr.FieldsPerRecord = -1
	cr.TrimLeadingSpace = true
	return cr.ReadAll()
}

func parseXLSXRows(data []byte) ([][]string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("xlsx  ZIP 损坏: %w", err)
	}
	var shared []string
	var sheetXML []byte
	foundSheet := false
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("xlsx 条目打不开: %w", err)
		}
		content, readErr := io.ReadAll(rc)
		_ = rc.Close()
		if readErr != nil {
			return nil, fmt.Errorf("xlsx 条目读取失败: %w", readErr)
		}
		switch filepath.Base(f.Name) {
		case "sharedStrings.xml":
			shared = parseXLSXSharedStrings(content)
		case "sheet1.xml":
			sheetXML, foundSheet = content, true
		}
	}
	if !foundSheet {
		return nil, errors.New("xlsx 缺少工作表 sheet1.xml")
	}
	return parseXLSXSheet(sheetXML, shared)
}

func parseXLSXSharedStrings(data []byte) []string {
	var doc struct {
		Items []struct {
			Text string `xml:"t"`
		} `xml:"si"`
	}
	_ = xml.Unmarshal(data, &doc)
	out := make([]string, 0, len(doc.Items))
	for _, item := range doc.Items {
		out = append(out, item.Text)
	}
	return out
}

func parseXLSXSheet(data []byte, shared []string) ([][]string, error) {
	var doc struct {
		Rows []struct {
			Cells []struct {
				Type string `xml:"t,attr"`
				V    string `xml:"v"`
				Is   struct {
					Text string `xml:"t"`
				} `xml:"is"`
			} `xml:"c"`
		} `xml:"sheetData>row"`
	}
	if err := xml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("xlsx 工作表 XML 损坏: %w", err)
	}
	rows := make([][]string, 0, len(doc.Rows))
	for _, r := range doc.Rows {
		cells := make([]string, 0, len(r.Cells))
		for _, c := range r.Cells {
			value := c.Is.Text
			if value == "" {
				value = c.V
			}
			if c.Type == "s" {
				if n, err := strconv.Atoi(c.V); err == nil && n >= 0 && n < len(shared) {
					value = shared[n]
				}
			}
			cells = append(cells, value)
		}
		rows = append(rows, cells)
	}
	return rows, nil
}

func PrecheckRows(scope CustomerDataScope, rows []CustomerImportRow) ImportPrecheckBrief {
	report := ImportPrecheckBrief{TotalRows: len(rows), Mapping: map[string]string{}, Errors: []ImportPrecheckRowError{}}
	permission := NewCustomerPermissionService()
	seen := make(map[string]int)
	for i, row := range rows {
		rowNum := i + 1
		fields := row.fields()
		for key, value := range fields {
			if value != "" {
				report.Mapping[key] = key
			}
		}
		if issues := validateCustomerRow(fields); len(issues) > 0 {
			report.InvalidRows++
			report.Errors = append(report.Errors, ImportPrecheckRowError{Row: rowNum, Message: strings.Join(issues, "，")})
			continue
		}
		if !permission.AllowsWrite(scope, fields["source_account_id"], fields["industry"], row.OwnerUserID) {
			report.DeniedRows++
			report.InvalidRows++
			report.Errors = append(report.Errors, ImportPrecheckRowError{Row: rowNum, Message: "越权：无权写入该客户"})
			continue
		}
		for _, key := range customerIdentityKeys(buildCustomerFromRecord(fields, 0)) {
			if prev, ok := seen[key]; ok {
				report.DuplicateRows++
				report.Errors = append(report.Errors, ImportPrecheckRowError{Row: rowNum, Message: fmt.Sprintf("重复：与第%d行相同", prev)})
				break
			}
			seen[key] = rowNum
		}
		report.ValidRows++
	}
	return report
}

func PrecheckWithScope(ctx context.Context, _ *CustomerImportExportService, jobs *CustomerImportJobService, actorID uint, fileName string, reader io.Reader, scope CustomerDataScope, dicts ...crmBusinessDictReader) (*ImportPrecheckBrief, error) {
	if jobs == nil {
		jobs = NewCustomerImportJobService()
	}
	if actorID != scope.UserID {
		return nil, ErrImportJobForbidden
	}
	var readerDict crmBusinessDictReader
	if len(dicts) > 0 {
		readerDict = dicts[0]
	}
	raw, err := jobs.PrecheckCustomerCSV(ctx, scope, fileName, reader, "customer", "skip", "{}", readerDict)
	if err != nil {
		return nil, err
	}
	brief := &ImportPrecheckBrief{
		JobID: raw.JobID, TotalRows: raw.TotalRows, ValidRows: raw.ValidRows,
		InvalidRows: raw.InvalidRows, DuplicateRows: raw.DuplicateRows,
		Mapping: raw.Mapping, DeniedRows: raw.DeniedRows,
		Errors: raw.Errors,
	}
	return brief, nil
}

type ImportProgress struct {
	JobID       string   `json:"job_id"`
	Status      string   `json:"status"`
	Cursor      int      `json:"cursor"`
	TotalRows   int      `json:"total_rows"`
	SuccessRows int      `json:"success_rows"`
	SkippedRows int      `json:"skipped_rows"`
	FailedRows  int      `json:"failed_rows"`
	UpdatedRows int      `json:"updated_rows"`
	Errors      []string `json:"errors,omitempty"`
}

type ImportDispatch struct {
	JobID  string `json:"job_id"`
	Status string `json:"status"`
}

func (s *CustomerImportExportService) DispatchImport(ctx context.Context, scope CustomerDataScope, actorID uint, jobs *CustomerImportJobService, jobID string) (*ImportDispatch, error) {
	if !scope.AllAccounts && scope.RestrictedAccounts && len(scope.AccountIDs) == 0 {
		return nil, ErrImportJobForbidden
	}
	j, err := jobs.GetScoped(ctx, scope, actorID, jobID)
	if err != nil {
		return nil, err
	}
	if !CustomerTransferSupported(j.EntityType, "csv", j.FileName) {
		return nil, ErrCustomerCSVOnly
	}
	switch j.Status {
	case "running", "queued", "completed":
		return &ImportDispatch{JobID: jobID, Status: j.Status}, nil
	}
	if j.FilePath == "" {
		return nil, errors.New("导入任务缺少文件路径，请重新预检")
	}
	j.Status = "queued"
	if j.SuccessRows == 0 && j.SkippedRows == 0 {
		j.FailedRows = 0
		j.ErrorReport = "[]"
	}
	if err := jobs.UpdateStatus(ctx, jobID, "queued", j.TotalRows, j.SuccessRows, j.FailedRows, j.SkippedRows, j.UpdatedRows, j.ErrorReport); err != nil {
		return nil, fmt.Errorf("标记导入排队失败: %w", err)
	}
	return &ImportDispatch{JobID: jobID, Status: "queued"}, nil
}

func (s *CustomerImportExportService) RunImportBatch(ctx context.Context, scope CustomerDataScope, actorID uint, jobID string, rows []CustomerImportRow, batchSize int, scopeResolver func() (CustomerDataScope, error)) (*ImportProgress, error) {
	if batchSize <= 0 {
		batchSize = 50
	}
	jobs := NewCustomerImportJobService()
	j, err := jobs.GetScoped(ctx, scope, actorID, jobID)
	if err != nil {
		return nil, err
	}
	if j.Status == "completed" {
		return importProgressFromJob(j), nil
	}
	if !CustomerTransferSupported(j.EntityType, "csv", j.FileName) {
		return nil, ErrCustomerCSVOnly
	}
	if scopeResolver != nil {
		refreshed, err := scopeResolver()
		if err != nil {
			return nil, err
		}
		if !refreshed.AllAccounts && refreshed.RestrictedAccounts && len(refreshed.AccountIDs) == 0 || !sameImportScope(scope, refreshed) {
			j.Status = "failed"
			statusErr := jobs.UpdateStatus(ctx, jobID, "failed", j.TotalRows, j.SuccessRows, j.FailedRows, j.SkippedRows, j.UpdatedRows, cjMustJSON([]ImportPrecheckRowError{{Message: "权限已撤销或收窄，作业停止"}}))
			RecordCRMAction(ctx, scope, "customer_import", "customer_import_job", jobID, false, "权限已撤销或收窄，作业停止")
			return nil, errors.Join(ErrImportJobForbidden, statusErr)
		}
		scope = refreshed
	}
	cursor := j.SuccessRows + j.SkippedRows + j.FailedRows
	if cursor < 0 || cursor > len(rows) {
		cursor = 0
	}
	progress := importProgressFromJob(j)
	progress.Cursor = cursor
	end := cursor + batchSize
	if end > len(rows) {
		end = len(rows)
	}
	guard := &importRowGuard{scope: scope, actorID: actorID, permission: s.permission, companyRepo: jobs.companyRepo}
	batch := newCustomerImportBatch(jobs, guard, normalizeDedupStrategy(j.DedupStrategy), jobID)
	var issues []ImportPrecheckRowError
	if cursor > 0 {
		_ = json.Unmarshal([]byte(j.ErrorReport), &issues)
	}
	for i := cursor; i < end; i++ {
		outcome := batch.write(ctx, rows[i].fields(), i+2)
		switch {
		case outcome.failed:
			progress.FailedRows++
			issues = append(issues, outcome.issue)
			progress.Errors = append(progress.Errors, fmt.Sprintf("第 %d 行：%s", i+2, outcome.issue.Message))
		case outcome.skipped:
			progress.SkippedRows++
		default:
			progress.SuccessRows++
			if outcome.duplicate {
				progress.UpdatedRows++
			}
		}
	}
	progress.Cursor = end
	if end >= len(rows) {
		progress.Status = "completed"
	} else {
		progress.Status = "running"
	}
	errReport := cjMustJSON(issues)
	if err := jobs.UpdateStatus(ctx, jobID, progress.Status, len(rows), progress.SuccessRows, progress.FailedRows, progress.SkippedRows, progress.UpdatedRows, errReport); err != nil {
		RecordCRMAction(ctx, scope, "customer_import", "customer_import_job", jobID, false, "批次状态保存失败")
		return progress, fmt.Errorf("写入导入批次结果失败: %w", err)
	}
	RecordCRMAction(ctx, scope, "customer_import", "customer_import_job", jobID, progress.FailedRows == 0, fmt.Sprintf("cursor=%d written=%d skipped=%d failed=%d", progress.Cursor, progress.SuccessRows, progress.SkippedRows, progress.FailedRows))
	return progress, nil
}

func (s *CustomerImportExportService) ImportProgressFromJob(ctx context.Context, scope CustomerDataScope, actorID uint, jobID string) (*ImportProgress, error) {
	jobs := NewCustomerImportJobService()
	j, err := jobs.GetScoped(ctx, scope, actorID, jobID)
	if err != nil {
		return nil, err
	}
	return importProgressFromJob(j), nil
}

func importProgressFromJob(j *model.CustomerImportJob) *ImportProgress {
	p := &ImportProgress{
		JobID: j.JobID, Status: j.Status, TotalRows: j.TotalRows,
		SuccessRows: j.SuccessRows, SkippedRows: j.SkippedRows,
		FailedRows: j.FailedRows, UpdatedRows: j.UpdatedRows,
	}
	p.Cursor = j.SuccessRows + j.SkippedRows + j.FailedRows
	return p
}

func sameImportScope(a, b CustomerDataScope) bool {
	if a.RestrictedAccounts != b.RestrictedAccounts || !reflect.DeepEqual(a.AccountRules, b.AccountRules) || !reflect.DeepEqual(a.WriteAccountIDs, b.WriteAccountIDs) {
		return false
	}
	if a.AllAccounts != b.AllAccounts || a.UserID != b.UserID || a.OnlyOwned != b.OnlyOwned || a.OwnerUserID != b.OwnerUserID {
		return false
	}
	if len(a.AccountIDs) != len(b.AccountIDs) || len(a.Industries) != len(b.Industries) {
		return false
	}
	for i := range a.AccountIDs {
		if a.AccountIDs[i] != b.AccountIDs[i] {
			return false
		}
	}
	for i := range a.Industries {
		if a.Industries[i] != b.Industries[i] {
			return false
		}
	}
	return true
}

type ExportFieldSpec struct {
	Field string `json:"field"`
	Label string `json:"label"`
}

type ExportQuery struct {
	EntityType          string   `json:"entity_type"`
	Keyword             string   `json:"keyword"`
	Industries          []string `json:"industries"`
	SourceAccountID     string   `json:"source_account_id"`
	OwnerUserID         uint     `json:"owner_user_id"`
	Fields              []string `json:"fields"`
	BusinessType        string   `json:"business_type"`
	RequirementCategory string   `json:"requirement_category"`
	CompanyID           int64    `json:"company_id"`
	Tag                 string   `json:"tag"`
}

var ExportContract = map[string][]ExportFieldSpec{
	"customer": {
		{Field: "id", Label: "客户ID"}, {Field: "name", Label: "客户名称"},
		{Field: "phone", Label: "手机号"}, {Field: "email", Label: "邮箱"},
		{Field: "industry", Label: "行业"}, {Field: "source_account_id", Label: "来源账号"},
		{Field: "owner_user_id", Label: "负责人"}, {Field: "tags", Label: "标签"},
		{Field: "business_type", Label: "业务类型"}, {Field: "requirement_category", Label: "需求分类"},
		{Field: "company_id", Label: "公司ID"}, {Field: "source_channel", Label: "来源渠道"},
	},
}

func NormalizeExportFields(entityType string, requested []string) ([]string, error) {
	specs, ok := ExportContract[entityType]
	if !ok {
		return nil, fmt.Errorf("暂不支持的导出实体类型: %s", entityType)
	}
	allowed := make(map[string]bool, len(specs))
	for _, s := range specs {
		allowed[s.Field] = true
	}
	if len(requested) == 0 {
		out := make([]string, 0, len(specs))
		for _, s := range specs {
			out = append(out, s.Field)
		}
		return out, nil
	}
	out := make([]string, 0, len(requested))
	seen := make(map[string]bool)
	for _, f := range requested {
		f = strings.ToLower(strings.TrimSpace(f))
		if allowed[f] && !seen[f] {
			seen[f] = true
			out = append(out, f)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("没有可导出的合法字段")
	}
	return out, nil
}

func (s *CustomerImportExportService) ToCustomerFilter(scope CustomerDataScope, q ExportQuery) (repository.CustomerScopeFilter, error) {
	if q.EntityType != "" && q.EntityType != "customer" || q.CompanyID < 0 {
		return repository.CustomerScopeFilter{}, ErrCustomerExportInvalid
	}
	filter := repository.CustomerScopeFilter{
		Keyword: q.Keyword, Industries: append([]string{}, q.Industries...),
		BusinessType: q.BusinessType, RequirementCategory: q.RequirementCategory, CompanyID: q.CompanyID, Tag: q.Tag,
		ExcludeMerged: true,
	}
	if q.SourceAccountID != "" {
		filter.SourceAccountIDs = crmSearchAccountRefs(scope, q.SourceAccountID)
	}
	if q.OwnerUserID > 0 {
		filter.OwnerUserID = q.OwnerUserID
	}
	return s.permission.ToFilter(scope, filter), nil
}

func ExportRowsXLSX(rows []CustomerExportRow, fields []string, masked bool) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	write := func(name, content string) {
		w, err := zw.Create(name)
		if err == nil {
			_, _ = w.Write([]byte(content))
		}
	}
	write("[Content_Types].xml", `<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/></Types>`)
	write("_rels/.rels", `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`)
	write("xl/workbook.xml", `<?xml version="1.0" encoding="UTF-8"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="export" sheetId="1" r:id="rId1"/></sheets></workbook>`)
	write("xl/_rels/workbook.xml.rels", `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`)

	all := []string{"id", "name", "phone", "email", "industry", "source_account_id", "owner_user_id", "tags"}
	chosen := make([]string, 0, len(fields))
	for _, f := range fields {
		for _, a := range all {
			if f == a {
				chosen = append(chosen, f)
			}
		}
	}
	if len(chosen) == 0 {
		chosen = all
	}
	var sheet strings.Builder
	sheet.WriteString(`<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	writeRow := func(r int, values []string) {
		sheet.WriteString(`<row r="` + strconv.Itoa(r) + `">`)
		for i, v := range values {
			ref := string(rune('A'+i)) + strconv.Itoa(r)
			sheet.WriteString(`<c r="` + ref + `" t="inlineStr"><is><t>` + xmlEscapeCRM(v) + `</t></is></c>`)
		}
		sheet.WriteString(`</row>`)
	}
	writeRow(1, chosen)
	for i, row := range rows {
		values := make([]string, 0, len(chosen))
		for _, f := range chosen {
			v := ""
			switch f {
			case "id":
				v = row.ID
			case "name":
				v = row.Name
			case "phone":
				v = row.Phone
				if masked {
					v = maskPhone(v)
				}
			case "email":
				v = row.Email
				if masked {
					v = maskEmail(v)
				}
			case "industry":
				v = row.Industry
			case "source_account_id":
				v = row.SourceAccountID
			case "owner_user_id":
				v = row.OwnerUserID
			case "tags":
				v = row.Tags
			}
			values = append(values, v)
		}
		writeRow(i+2, values)
	}
	sheet.WriteString(`</sheetData></worksheet>`)
	write("xl/worksheets/sheet1.xml", sheet.String())
	if err := zw.Close(); err != nil {
		return nil, fmt.Errorf("生成 xlsx 失败: %w", err)
	}
	return buf.Bytes(), nil
}

func xmlEscapeCRM(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	return s
}

func (s *CustomerImportExportService) ExportByContract(ctx context.Context, scope CustomerDataScope, q ExportQuery, operatorName string) (*CustomerExportResult, []string, error) {
	fields, err := NormalizeExportFields(q.EntityType, q.Fields)
	if err != nil {
		return nil, nil, err
	}
	filter, err := s.ToCustomerFilter(scope, q)
	if err != nil {
		return nil, nil, err
	}
	result, err := s.Export(ctx, scope, filter, operatorName)
	if err != nil {
		return nil, nil, err
	}
	return result, fields, nil
}

type ExportJobSnapshot struct {
	JobID       string            `json:"job_id"`
	TenantID    uint              `json:"tenant_id"`
	Query       ExportQuery       `json:"query"`
	Fields      []string          `json:"fields"`
	Masked      bool              `json:"masked"`
	Scope       CustomerDataScope `json:"scope"`
	OperatorID  uint              `json:"operator_id"`
	Operator    string            `json:"operator"`
	Status      string            `json:"status"`
	Exported    int               `json:"exported"`
	CreatedAt   time.Time         `json:"created_at"`
	ExpiresAt   time.Time         `json:"expires_at"`
	FileContent []byte            `json:"-"`
	Format      string            `json:"format"`
}

type ExportJobStore struct {
	jobs map[string]*ExportJobSnapshot
}

func NewExportJobStore() *ExportJobStore {
	return &ExportJobStore{jobs: make(map[string]*ExportJobSnapshot)}
}

func (st *ExportJobStore) Save(j *ExportJobSnapshot) { st.jobs[j.JobID] = j }
func (st *ExportJobStore) Get(jobID string) (*ExportJobSnapshot, bool) {
	j, ok := st.jobs[jobID]
	return j, ok
}

func (st *ExportJobStore) CleanupExpired(now time.Time) int {
	n := 0
	for _, j := range st.jobs {
		if j.Status != "expired" && !now.Before(j.ExpiresAt) {
			j.FileContent = nil
			j.Status = "expired"
			n++
		}
	}
	return n
}

var ErrExportJobForbidden = errors.New("无权访问该导出作业")
var ErrExportJobExpired = errors.New("导出文件已过期，请重新生成")

var ErrCustomerExportInvalid = errors.New("仅支持客户 CSV 或 JSON，请检查筛选条件及所选字段")

func (s *CustomerImportExportService) CreateExportJob(ctx context.Context, scope CustomerDataScope, actorID uint, _ string, q ExportQuery, format string, store *ExportJobStore, pageSize int) (result *ExportJobSnapshot, exportErr error) {
	jobID := fmt.Sprintf("exp_%d", time.Now().UnixNano())
	defer func() {
		summary := "导出请求未完成"
		if result != nil {
			summary = fmt.Sprintf("format=%s total=%d masked=%t fields=%s account_filter=%t owner_filter=%t company_filter=%t industry_filter=%t business_filter=%t requirement_filter=%t tag_filter=%t keyword_filter=%t", format, result.Exported, result.Masked, strings.Join(result.Fields, ","), q.SourceAccountID != "", q.OwnerUserID > 0, q.CompanyID > 0, len(q.Industries) > 0, q.BusinessType != "", q.RequirementCategory != "", q.Tag != "", q.Keyword != "")
		}
		RecordCRMAction(ctx, scope, "customer_export", "customer_export_job", jobID, exportErr == nil, summary)
	}()
	if format == "" {
		format = "json"
	}
	if q.EntityType == "" {
		q.EntityType = "customer"
	}
	if !CustomerTransferSupported(q.EntityType, format, "") || (format != "csv" && format != "json") {
		return nil, ErrCustomerExportInvalid
	}
	if actorID == 0 || actorID != scope.UserID || tenant.WriteTenantID(ctx) == 0 || tenant.IsSystemScope(ctx) || (!scope.AllAccounts && scope.RestrictedAccounts && len(scope.AccountIDs) == 0) {
		return nil, ErrExportJobForbidden
	}
	fields, err := NormalizeExportFields(q.EntityType, q.Fields)
	if err != nil {
		return nil, ErrCustomerExportInvalid
	}
	filter, err := s.ToCustomerFilter(scope, q)
	if err != nil {
		return nil, err
	}
	if filter.DenyAll {
		return nil, ErrExportJobForbidden
	}
	if scope.AllAccounts && q.SourceAccountID != "" {
		account, err := s.permission.customerListFilter(ctx, scope, nil, map[string]string{"source_account_id": q.SourceAccountID}, 1, 1)
		if err != nil {
			return nil, err
		}
		if len(account.SourceAccountIDs) == 0 {
			return nil, ErrExportJobForbidden
		}
		filter.SourceAccountIDs = account.SourceAccountIDs
	}
	exported, err := s.collectExport(ctx, scope, filter, jobID, pageSize)
	if err != nil {
		return nil, err
	}
	content, err := exported.fileContent(format, fields)
	if err != nil {
		return nil, err
	}
	job := &ExportJobSnapshot{
		JobID: jobID, TenantID: tenant.WriteTenantID(ctx), Query: q, Fields: fields,
		Masked: exported.SensitiveMasked, Scope: scope, OperatorID: actorID, Operator: scope.OperatorName,
		Status: "completed", Exported: len(exported.Rows), CreatedAt: time.Now(),
		ExpiresAt: time.Now().Add(24 * time.Hour), FileContent: content, Format: format,
	}
	if store != nil {
		store.Save(job)
	}
	return job, nil
}

func (s *CustomerImportExportService) DownloadExportJob(ctx context.Context, scope CustomerDataScope, actorID uint, store *ExportJobStore, jobID string) (*ExportJobSnapshot, []byte, error) {
	if store == nil {
		return nil, nil, ErrExportJobForbidden
	}
	j, ok := store.Get(jobID)
	if !ok || j == nil {
		return nil, nil, ErrExportJobForbidden
	}
	if j.TenantID == 0 || j.TenantID != tenant.WriteTenantID(ctx) || actorID == 0 || actorID != scope.UserID {
		return nil, nil, ErrExportJobForbidden
	}
	if !scope.AllAccounts && (j.OperatorID != actorID || !sameImportScope(scope, j.Scope)) {
		return nil, nil, ErrExportJobForbidden
	}
	if !time.Now().Before(j.ExpiresAt) || len(j.FileContent) == 0 {
		return nil, nil, ErrExportJobExpired
	}
	filter, err := s.ToCustomerFilter(scope, j.Query)
	if err != nil {
		return nil, nil, err
	}
	if !scope.AllAccounts && (len(filter.SourceAccountIDs) == 0 || filter.DenyAll) {
		return nil, nil, ErrExportJobForbidden
	}
	return j, j.FileContent, nil
}
