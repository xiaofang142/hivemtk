package service

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/mail"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"hivemtk-user/internal/identity"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/sourcechannel"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

type CustomerImportJobService struct {
	repo          repository.CustomerImportJobRepository
	custRepo      repository.CustomerRepository
	companyRepo   repository.CompanyRepository
	readCSVFileFn func(path string) ([][]string, error)
	permission    *CustomerPermissionService
}

type importRowGuard struct {
	scope        CustomerDataScope
	permission   *CustomerPermissionService
	companyRepo  repository.CompanyRepository
	actorID      uint
	dictionaries crmBusinessDictReader
}

func (g *importRowGuard) checkRow(ctx context.Context, rec map[string]string) error {
	ownerID, err := cjParseUint(rec["owner_user_id"])
	if err != nil || g.permission == nil || !g.permission.AllowsWrite(g.scope, rec["source_account_id"], rec["industry"], ownerID) {
		return ErrImportJobForbidden
	}
	if g.scope.OnlyOwned && ownerID != g.scope.UserID {
		return ErrImportJobForbidden
	}
	if rec["company_id"] != "" {
		id, err := cjParseInt64(rec["company_id"])
		if err != nil {
			return ErrImportJobForbidden
		}
		companyRepo := g.companyRepo
		if companyRepo == nil {
			companyRepo = repository.NewCompanyRepository()
		}
		comp, err := NewCompanyService(companyRepo).GetByIDScoped(ctx, g.scope, id)
		if err != nil || comp == nil || comp.DeletedAt != nil || comp.TenantID != tenant.WriteTenantID(ctx) {
			return ErrImportJobForbidden
		}
	}
	return nil
}

func NewCustomerImportJobService() *CustomerImportJobService {
	return &CustomerImportJobService{
		repo:        repository.NewCustomerImportJobRepository(),
		custRepo:    repository.NewCustomerRepository(),
		companyRepo: repository.NewCompanyRepository(),
		permission:  NewCustomerPermissionService(),
	}
}

type ImportTemplateColumn struct {
	Field       string `json:"field"`
	Label       string `json:"label"`
	Required    bool   `json:"required"`
	Description string `json:"description,omitempty"`
}

type ImportTemplate struct {
	EntityType string                 `json:"entity_type"`
	Columns    []ImportTemplateColumn `json:"columns"`
	SampleRow  map[string]string      `json:"sample_row"`
}

type ImportPrecheckRowError struct {
	Row     int    `json:"row"`
	Field   string `json:"field,omitempty"`
	Message string `json:"message"`
}

type ImportPrecheckReport struct {
	JobID           string                   `json:"job_id"`
	EntityType      string                   `json:"entity_type"`
	FileName        string                   `json:"file_name"`
	TotalRows       int                      `json:"total_rows"`
	ValidRows       int                      `json:"valid_rows"`
	InvalidRows     int                      `json:"invalid_rows"`
	DeniedRows      int                      `json:"denied_rows"`
	DuplicateRows   int                      `json:"duplicate_rows"`
	DedupStrategy   string                   `json:"dedup_strategy"`
	Mapping         map[string]string        `json:"mapping"`
	ResolvedMapping map[string]string        `json:"resolved_mapping,omitempty"`
	Errors          []ImportPrecheckRowError `json:"errors,omitempty"`
	GeneratedAt     time.Time                `json:"generated_at"`
	UpdatedAt       time.Time                `json:"updated_at,omitzero"`
}

type ImportExecutionConfirmation struct {
	Action            string    `json:"action"`
	ExpectedUpdatedAt time.Time `json:"expected_updated_at"`
}

type ImportExecuteReport struct {
	JobID         string                   `json:"job_id"`
	Status        string                   `json:"status"`
	TotalRows     int                      `json:"total_rows"`
	SuccessRows   int                      `json:"success_rows"`
	FailedRows    int                      `json:"failed_rows"`
	SkippedRows   int                      `json:"skipped_rows"`
	UpdatedRows   int                      `json:"updated_rows"`
	DeniedRows    int                      `json:"denied_rows"`
	DuplicateRows int                      `json:"duplicate_rows"`
	DedupStrategy string                   `json:"dedup_strategy"`
	Errors        []ImportPrecheckRowError `json:"errors,omitempty"`
	CompletedAt   time.Time                `json:"completed_at"`
}

var customerImportColumns = []ImportTemplateColumn{
	{Field: "name", Label: "客户名称", Required: false},
	{Field: "phone", Label: "手机号", Required: false, Description: "手机号/邮箱/微信/抖音/小红书至少一个"},
	{Field: "email", Label: "邮箱", Required: false},
	{Field: "wechat_open_id", Label: "微信OpenID", Required: false},
	{Field: "douyin_open_id", Label: "抖音OpenID", Required: false},
	{Field: "xiaohongshu_id", Label: "小红书ID", Required: false},
	{Field: "whatsapp_phone", Label: "WhatsApp", Required: false},
	{Field: "telegram_chat_id", Label: "Telegram ChatID", Required: false},
	{Field: "tags", Label: "标签(逗号分隔)", Required: false},
	{Field: "profile_tags", Label: "画像标签(逗号分隔)", Required: false},
	{Field: "source_channel", Label: "来源渠道", Required: false},
	{Field: "source_account_id", Label: "来源账号ID", Required: false},
	{Field: "company_id", Label: "公司ID", Required: false},
	{Field: "industry", Label: "行业"},
	{Field: "owner_user_id", Label: "负责人ID"},
	{Field: "business_type", Label: "业务类型"},
	{Field: "requirement_category", Label: "需求分类"},
}

func (s *CustomerImportJobService) Create(ctx context.Context, j *model.CustomerImportJob) error {
	if !CustomerTransferSupported(j.EntityType, "csv", j.FileName) {
		return ErrCustomerCSVOnly
	}
	if j.DedupStrategy != "" && normalizeDedupStrategy(j.DedupStrategy) != strings.ToLower(strings.TrimSpace(j.DedupStrategy)) {
		return ErrCustomerImportMapping
	}
	if j.JobID == "" {
		j.JobID = fmt.Sprintf("imp_%d", time.Now().UnixNano())
	}
	if j.Status == "" {
		j.Status = "pending"
	}
	j.DedupStrategy = normalizeDedupStrategy(j.DedupStrategy)
	return s.repo.Create(ctx, j)
}

func (s *CustomerImportJobService) Get(ctx context.Context, jobID string) (*model.CustomerImportJob, error) {
	return s.repo.GetByJobID(ctx, jobID)
}

func (s *CustomerImportJobService) List(ctx context.Context, page, pageSize int) ([]model.CustomerImportJob, int64, error) {
	return s.repo.List(ctx, page, pageSize)
}

func (s *CustomerImportJobService) UpdateStatus(ctx context.Context, jobID, status string, total, success, failed, skipped, updated int, errReport string) error {
	return s.repo.UpdateStatus(ctx, jobID, status, total, success, failed, skipped, updated, errReport)
}

func (s *CustomerImportJobService) Template(entityType string) (*ImportTemplate, error) {
	entityType = strings.ToLower(strings.TrimSpace(entityType))
	if entityType == "" {
		entityType = "customer"
	}
	switch entityType {
	case "customer":
		return &ImportTemplate{
			EntityType: "customer",
			Columns:    customerImportColumns,
			SampleRow: map[string]string{
				"name": "张三", "phone": "13800138000", "email": "zhangsan@example.com",
				"wechat_open_id": "", "douyin_open_id": "", "xiaohongshu_id": "",
				"whatsapp_phone": "", "telegram_chat_id": "", "tags": "跨境,重点客户",
				"profile_tags":   "价格敏感,关注售后",
				"source_channel": "wechat", "source_account_id": "acc_001", "company_id": "",
				"industry": "ecommerce", "owner_user_id": "", "business_type": "direct_sales", "requirement_category": "quote",
			},
		}, nil
	default:
		return nil, fmt.Errorf("暂不支持的导入实体类型: %s", entityType)
	}
}

func (s *CustomerImportJobService) TemplateCSV(entityType string) ([]byte, string, error) {
	tpl, err := s.Template(entityType)
	if err != nil {
		return nil, "", err
	}
	headers := make([]string, 0, len(tpl.Columns))
	for _, c := range tpl.Columns {
		headers = append(headers, c.Field)
	}
	var b strings.Builder
	b.WriteString("\xEF\xBB\xBF")
	w := csv.NewWriter(&b)
	_ = w.Write(headers)
	sample := make([]string, 0, len(headers))
	for _, h := range headers {
		sample = append(sample, tpl.SampleRow[h])
	}
	_ = w.Write(sample)
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, "", err
	}
	return []byte(b.String()), fmt.Sprintf("%s_import_template.csv", tpl.EntityType), nil
}

func normalizeDedupStrategy(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "update":
		return "update"
	case "error":
		return "error"
	case "skip", "":
		return "skip"
	default:
		return "skip"
	}
}

func (s *CustomerImportJobService) Precheck(ctx context.Context, fileName string, reader io.Reader, entityType, dedupStrategy, mappingJSON string, guards ...*importRowGuard) (*ImportPrecheckReport, error) {
	var guard *importRowGuard
	if len(guards) > 0 {
		guard = guards[0]
	}
	return s.precheck(ctx, guard, fileName, reader, entityType, dedupStrategy, mappingJSON, true)
}

func (s *CustomerImportJobService) precheck(ctx context.Context, guard *importRowGuard, fileName string, reader io.Reader, entityType, dedupStrategy, mappingJSON string, allowHeaderOnly bool) (*ImportPrecheckReport, error) {
	if fileName == "" || !CustomerTransferSupported(entityType, "csv", fileName) {
		return nil, ErrCustomerCSVOnly
	}
	entityType = "customer"
	if dedupStrategy != "" && normalizeDedupStrategy(dedupStrategy) != strings.ToLower(strings.TrimSpace(dedupStrategy)) {
		return nil, ErrCustomerImportMapping
	}
	dedupStrategy = normalizeDedupStrategy(dedupStrategy)
	mapping, err := parseMapping(mappingJSON)
	if err != nil {
		return nil, err
	}

	rows, err := readCSV(reader)
	if err != nil {
		return nil, fmt.Errorf("解析CSV失败: %w", err)
	}
	fields, err := importFields(rows, mapping)
	if err != nil {
		return nil, err
	}
	jobID := fmt.Sprintf("imp_%d", time.Now().UnixNano())
	batch := newCustomerImportBatch(s, guard, dedupStrategy, jobID)
	report := &ImportPrecheckReport{
		JobID:           jobID,
		EntityType:      entityType,
		FileName:        fileName,
		DedupStrategy:   dedupStrategy,
		Mapping:         mapping,
		ResolvedMapping: resolvedImportMapping(rows[0], fields),
		GeneratedAt:     time.Now(),
	}

	for i, row := range rows[1:] {
		if isEmptyRow(row) {
			continue
		}
		report.TotalRows++
		outcome, err := batch.process(ctx, mapRow(fields, row), i+2, false)
		if err != nil {
			return nil, err
		}
		if outcome.duplicate {
			report.DuplicateRows++
		}
		if outcome.denied {
			report.DeniedRows++
		}
		if outcome.failed {
			report.InvalidRows++
		} else {
			report.ValidRows++
		}
		if outcome.issue.Message != "" {
			report.Errors = append(report.Errors, outcome.issue)
		}
	}
	if report.TotalRows == 0 && !allowHeaderOnly {
		return nil, ErrCustomerCSVInvalid
	}
	filePath, err := s.saveImportFile(jobID, fileName, rows)
	if err != nil {
		return nil, err
	}
	precheckJSON, _ := json.Marshal(report)
	job := &model.CustomerImportJob{
		TenantID:       tenant.WriteTenantID(ctx),
		JobID:          jobID,
		EntityType:     entityType,
		FileName:       fileName,
		FilePath:       filePath,
		Status:         "prechecked",
		TotalRows:      report.TotalRows,
		SuccessRows:    0,
		FailedRows:     report.InvalidRows,
		DedupStrategy:  dedupStrategy,
		MappingJSON:    cjMustJSON(mapping),
		PrecheckReport: string(precheckJSON),
		ErrorReport:    cjMustJSON(report.Errors),
	}
	if guard != nil && guard.actorID > 0 {
		job.CreatedBy = &guard.actorID
	}
	if err := s.repo.Create(ctx, job); err != nil {
		_ = os.Remove(filePath)
		return nil, err
	}
	report.UpdatedAt = job.UpdatedAt
	return report, nil
}

func (s *CustomerImportJobService) Execute(ctx context.Context, jobID string) (*ImportExecuteReport, error) {
	job, err := s.repo.GetByJobID(ctx, jobID)
	if err != nil {
		return nil, err
	}
	return s.executeJob(ctx, job, nil, nil)
}

func validateImportConfirmation(job *model.CustomerImportJob, confirmation *ImportExecutionConfirmation, mapping map[string]string) (*ImportPrecheckReport, error) {
	if confirmation == nil {
		if job.Status == "prechecked" && job.PrecheckReport == "" {
			return nil, nil
		}
		return nil, ErrImportJobChanged
	}
	if confirmation.ExpectedUpdatedAt.IsZero() || !job.UpdatedAt.Equal(confirmation.ExpectedUpdatedAt) {
		return nil, ErrImportJobChanged
	}
	if !(confirmation.Action == "execute" && job.Status == "prechecked" || confirmation.Action == "retry" && job.Status == "failed") {
		return nil, ErrImportJobChanged
	}
	var checked ImportPrecheckReport
	if err := json.Unmarshal([]byte(job.PrecheckReport), &checked); err != nil || checked.JobID != job.JobID || checked.FileName != job.FileName ||
		checked.EntityType != "customer" || checked.EntityType != job.EntityType || checked.DedupStrategy != job.DedupStrategy ||
		checked.Mapping == nil || !maps.Equal(checked.Mapping, mapping) || checked.TotalRows != job.TotalRows || checked.TotalRows > customerImportMaxRows ||
		checked.ValidRows <= 0 || checked.InvalidRows < 0 || checked.ValidRows+checked.InvalidRows != checked.TotalRows ||
		checked.DuplicateRows < 0 || checked.DuplicateRows > checked.TotalRows || checked.DeniedRows < 0 || checked.DeniedRows > checked.InvalidRows ||
		checked.DedupStrategy != normalizeDedupStrategy(checked.DedupStrategy) {
		return nil, ErrImportPrecheckInvalid
	}
	expectedFailures := checked.InvalidRows
	if job.Status == "failed" {
		expectedFailures = checked.TotalRows
	}
	if job.SuccessRows != 0 || job.UpdatedRows != 0 || job.SkippedRows != 0 || job.FailedRows != expectedFailures {
		return nil, ErrImportJobChanged
	}
	return &checked, nil
}

func (s *CustomerImportJobService) executeJob(ctx context.Context, job *model.CustomerImportJob, guard *importRowGuard, confirmation *ImportExecutionConfirmation) (*ImportExecuteReport, error) {
	jobID := job.JobID
	if job.FilePath == "" {
		return nil, ErrCustomerImportState
	}
	if !CustomerTransferSupported(job.EntityType, "csv", job.FileName) {
		return nil, ErrCustomerCSVOnly
	}
	mapping, err := parseMapping(job.MappingJSON)
	if err != nil {
		return nil, fmt.Errorf("任务字段映射无效，请重新预检: %w", err)
	}
	checked, err := validateImportConfirmation(job, confirmation, mapping)
	if err != nil {
		return nil, err
	}
	if err := s.repo.StartExecution(ctx, job); err != nil {
		if repository.IsRecordNotFound(err) {
			return nil, ErrImportJobChanged
		}
		return nil, fmt.Errorf("标记导入任务执行中失败: %w", err)
	}

	readCSV := readCSVFile
	if s.readCSVFileFn != nil {
		readCSV = s.readCSVFileFn
	}
	rows, err := readCSV(job.FilePath)
	var fields []string
	if err == nil {
		fields, err = importFields(rows, mapping)
	}
	if err == nil && checked != nil {
		total := 0
		for _, row := range rows[1:] {
			if !isEmptyRow(row) {
				total++
			}
		}
		if total != checked.TotalRows || (checked.ResolvedMapping != nil && !maps.Equal(checked.ResolvedMapping, resolvedImportMapping(rows[0], fields))) {
			err = ErrImportPrecheckInvalid
		}
	}
	if err != nil {
		readErr := fmt.Errorf("读取导入文件失败: %w", err)
		report := cjMustJSON([]ImportPrecheckRowError{{Row: 0, Message: "读取客户 CSV 失败，请重新预检"}})
		if statusErr := s.repo.FinishExecution(ctx, job, "failed", job.TotalRows, 0, job.TotalRows, 0, 0, report); statusErr != nil {
			logger.Errorf("[ImportJob] job=%s 读取失败后标记 failed 失败: %v（原始错误: %v）", jobID, statusErr, err)
		}
		return nil, readErr
	}
	strategy := normalizeDedupStrategy(job.DedupStrategy)
	batch := newCustomerImportBatch(s, guard, strategy, jobID)
	report := &ImportExecuteReport{
		JobID: jobID, Status: "running", DedupStrategy: strategy,
	}

	for i, row := range rows[1:] {
		rowNum := i + 2
		if isEmptyRow(row) {
			continue
		}
		report.TotalRows++
		outcome := batch.write(ctx, mapRow(fields, row), rowNum)
		if outcome.duplicate {
			report.DuplicateRows++
		}
		if outcome.denied {
			report.DeniedRows++
		}
		switch {
		case outcome.failed:
			report.FailedRows++
			report.Errors = append(report.Errors, outcome.issue)
		case outcome.skipped:
			report.SkippedRows++
		default:
			report.SuccessRows++
			if outcome.duplicate {
				report.UpdatedRows++
			}
		}
	}

	report.Status = "completed"
	if report.FailedRows > 0 && report.SuccessRows+report.SkippedRows == 0 {
		report.Status = "failed"
	}
	report.CompletedAt = time.Now()
	errJSON := cjMustJSON(report.Errors)
	if err := s.repo.FinishExecution(ctx, job, report.Status, report.TotalRows, report.SuccessRows, report.FailedRows, report.SkippedRows, report.UpdatedRows, errJSON); err != nil {
		logger.Errorf("[ImportJob] job=%s 写入执行结果失败: %v", jobID, err)
		return report, fmt.Errorf("写入导入结果失败: %w", err)
	}
	return report, nil
}

func (s *CustomerImportJobService) ErrorReport(ctx context.Context, jobID string) ([]ImportPrecheckRowError, error) {
	job, err := s.repo.GetByJobID(ctx, jobID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(job.ErrorReport) == "" {
		return []ImportPrecheckRowError{}, nil
	}
	var errs []ImportPrecheckRowError
	if err := json.Unmarshal([]byte(job.ErrorReport), &errs); err != nil {
		return []ImportPrecheckRowError{{Row: 0, Message: job.ErrorReport}}, nil
	}
	return errs, nil
}

func (s *CustomerImportJobService) ErrorReportCSV(ctx context.Context, jobID string) ([]byte, string, error) {
	errs, err := s.ErrorReport(ctx, jobID)
	if err != nil {
		return nil, "", err
	}
	var b strings.Builder
	b.WriteString("\xEF\xBB\xBF")
	w := csv.NewWriter(&b)
	_ = w.Write([]string{"row", "field", "message"})
	for _, e := range errs {
		_ = w.Write([]string{fmt.Sprintf("%d", e.Row), e.Field, e.Message})
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, "", err
	}
	filename := fmt.Sprintf("customer_import_%s_errors.csv", strings.ReplaceAll(jobID, "/", "_"))
	return []byte(b.String()), filename, nil
}

func (s *CustomerImportJobService) saveImportFile(jobID, fileName string, rows [][]string) (savedPath string, returnErr error) {
	dir := os.Getenv("IMPORT_JOB_DIR")
	if dir == "" {
		dir = filepath.Join(".", "data", "customer_imports")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	base := filepath.Base(fileName)
	if base == "" || base == "." {
		base = "import.csv"
	}
	path := filepath.Join(dir, fmt.Sprintf("%s_%s", jobID, base))
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	defer func() {
		if err := f.Close(); err != nil {
			returnErr = errors.Join(returnErr, fmt.Errorf("关闭导入文件失败: %w", err))
			savedPath = ""
		}
		if returnErr != nil {
			_ = os.Remove(path)
		}
	}()
	w := csv.NewWriter(f)
	for _, row := range rows {
		if err := w.Write(row); err != nil {
			return "", err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return "", err
	}
	return path, nil
}

func readCSV(r io.Reader) ([][]string, error) {
	content, err := io.ReadAll(io.LimitReader(r, customerImportMaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(content) > customerImportMaxBytes {
		return nil, ErrCustomerCSVInvalid
	}
	content = bytes.TrimPrefix(content, []byte("\xEF\xBB\xBF"))
	if bytes.HasPrefix(content, []byte("PK\x03\x04")) || bytes.IndexByte(content, 0) >= 0 || !utf8.Valid(content) {
		return nil, ErrCustomerCSVOnly
	}
	parser := csv.NewReader(bytes.NewReader(content))
	parser.TrimLeadingSpace = true
	rows, err := parser.ReadAll()
	if err != nil || len(rows) > customerImportMaxRows+1 {
		return nil, ErrCustomerCSVInvalid
	}
	return rows, nil
}

func readCSVFile(path string) (rows [][]string, returnErr error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err := f.Close(); err != nil {
			returnErr = errors.Join(returnErr, fmt.Errorf("关闭导入文件失败: %w", err))
			rows = nil
		}
	}()
	return readCSV(f)
}

func normalizeImportHeader(header string) string {
	header = strings.TrimSpace(strings.TrimPrefix(header, "\xEF\xBB\xBF"))
	return strings.ReplaceAll(strings.ToLower(header), " ", "_")
}

func isImportField(field string) bool {
	for _, column := range customerImportColumns {
		if column.Field == field {
			return true
		}
	}
	return false
}

func parseMapping(mappingJSON string) (map[string]string, error) {
	mapping := map[string]string{}
	mappingJSON = strings.TrimSpace(mappingJSON)
	if mappingJSON == "" || mappingJSON == "{}" {
		return mapping, nil
	}
	if !json.Valid([]byte(mappingJSON)) || mappingJSON[0] != '{' {
		return nil, ErrCustomerImportMapping
	}
	decoder := json.NewDecoder(strings.NewReader(mappingJSON))
	if _, err := decoder.Token(); err != nil {
		return nil, ErrCustomerImportMapping
	}
	targets := make(map[string]bool)
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return nil, ErrCustomerImportMapping
		}
		source := normalizeImportHeader(key.(string))
		var target string
		if err := decoder.Decode(&target); err != nil {
			return nil, ErrCustomerImportMapping
		}
		target = strings.ToLower(strings.TrimSpace(target))
		if source == "" || mapping[source] != "" || targets[target] {
			return nil, ErrCustomerImportMapping
		}
		if !isImportField(target) || isImportField(source) && source != target {
			return nil, ErrCustomerImportMapping
		}
		mapping[source] = target
		targets[target] = true
	}
	return mapping, nil
}

func importFields(rows [][]string, mapping map[string]string) ([]string, error) {
	if len(rows) == 0 {
		return nil, ErrCustomerCSVInvalid
	}
	aliases := customerImportAliases()
	fields := make([]string, len(rows[0]))
	sources := make(map[string]bool, len(fields))
	targets := make(map[string]bool, len(fields))
	for index, header := range rows[0] {
		source := normalizeImportHeader(header)
		if source == "" || sources[source] || strings.ContainsRune(source, utf8.RuneError) {
			return nil, ErrCustomerCSVInvalid
		}
		sources[source] = true
		field := firstNonEmptyCRMValue(mapping[source], aliases[source], source)
		if !isImportField(field) || targets[field] {
			return nil, ErrCustomerImportMapping
		}
		targets[field] = true
		fields[index] = field
	}
	for source := range mapping {
		if !sources[source] {
			return nil, ErrCustomerImportMapping
		}
	}
	for _, field := range importIdentityFields {
		if targets[field] {
			return fields, nil
		}
	}
	return nil, ErrCustomerCSVInvalid
}

func mapRow(fields, row []string) map[string]string {
	if len(fields) != len(row) {
		return nil
	}
	record := make(map[string]string, len(fields))
	for index, field := range fields {
		record[field] = strings.TrimSpace(row[index])
	}
	return record
}

func isEmptyRow(row []string) bool {
	for _, c := range row {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}

var importIdentityFields = []string{"phone", "email", "wechat_open_id", "douyin_open_id", "xiaohongshu_id", "whatsapp_phone", "telegram_chat_id"}

func validateCustomerRow(rec map[string]string) []string {
	return validateCustomerFields(rec, false)
}

func validateCustomerFields(rec map[string]string, allowNameOnly bool) []string {
	var errs []string
	hasID := false
	for _, field := range importIdentityFields {
		if rec[field] != "" {
			hasID = true
			break
		}
	}
	if !hasID && !(allowNameOnly && rec["name"] != "") {
		errs = append(errs, "至少需要一个身份标识(phone/email/wechat_open_id/douyin_open_id/xiaohongshu_id/whatsapp_phone/telegram_chat_id)")
	}
	if email := rec["email"]; email != "" {
		if addr, err := mail.ParseAddress(email); err != nil || addr.Address != email {
			errs = append(errs, "邮箱格式不合法")
		}
	}
	if value := rec["owner_user_id"]; value != "" {
		if owner, err := cjParseUint(value); err != nil || owner == 0 {
			errs = append(errs, "owner_user_id 必须是正整数")
		}
	}
	if rec["company_id"] != "" {
		if id, err := cjParseInt64(rec["company_id"]); err != nil || id <= 0 {
			errs = append(errs, "company_id 必须是正整数")
		}
	}
	if rec["telegram_chat_id"] != "" {
		if id, err := cjParseInt64(rec["telegram_chat_id"]); err != nil || id == 0 {
			errs = append(errs, "telegram_chat_id 必须是非零整数")
		}
	}
	return errs
}

func buildCustomerFromRecord(rec map[string]string, tenantID uint) *model.Customer {
	c := &model.Customer{TenantID: tenantID}
	applyCustomerRecord(c, rec)
	return c
}

func applyCustomerRecord(c *model.Customer, rec map[string]string) {
	if v := rec["name"]; v != "" {
		c.Name = v
	}
	if v := rec["phone"]; v != "" {
		c.Phone = v
		c.PhoneHash = identity.PhoneHash(v)
	}
	if v := rec["email"]; v != "" {
		c.Email = v
	}
	if v := rec["wechat_open_id"]; v != "" {
		c.WechatOpenID = v
	}
	if v := rec["douyin_open_id"]; v != "" {
		c.DouyinOpenID = v
	}
	if v := rec["xiaohongshu_id"]; v != "" {
		c.XiaohongshuID = v
	}
	if v := rec["whatsapp_phone"]; v != "" {
		c.WhatsAppPhone = v
	}
	if v := rec["telegram_chat_id"]; v != "" {
		if n, err := cjParseInt64(v); err == nil {
			c.TelegramChatID = n
		}
	}
	c.Industry = firstNonEmptyCRMValue(rec["industry"], c.Industry)
	c.BusinessType = firstNonEmptyCRMValue(rec["business_type"], c.BusinessType)
	c.RequirementCategory = firstNonEmptyCRMValue(rec["requirement_category"], c.RequirementCategory)
	if owner, err := cjParseUint(rec["owner_user_id"]); err == nil && owner != 0 {
		c.OwnerUserID = &owner
	}
	tags := append(model.ParseCRMTags(c.Tags), customerImportTags(rec)...)
	c.Tags = cjMustJSON(model.UniqueCRMTags(tags))
	if v := rec["source_channel"]; v != "" {
		c.SourceChannel = sourcechannel.Normalize(v)
	}
	if v := rec["source_account_id"]; v != "" {
		c.SourceAccountID = v
	}
	if v := rec["company_id"]; v != "" {
		if n, err := cjParseInt64(v); err == nil {
			c.CompanyID = &n
		}
	}
}

func customerImportTags(rec map[string]string) []string {
	return model.UniqueCRMTags(append(model.ParseCRMTags(rec["tags"]), model.ParseCRMTags(rec["profile_tags"])...))
}

func cjParseInt64(s string) (int64, error) {
	return strconv.ParseInt(strings.TrimSpace(s), 10, 64)
}

func cjMustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "[]"
	}
	return string(b)
}

var ErrImportJobForbidden = errors.New("无权访问该导入作业")
var ErrImportJobChanged = errors.New("导入任务状态已变化，请刷新任务列表并重新确认")
var ErrImportPrecheckInvalid = errors.New("导入任务预检报告无效或没有有效行，请重新预检")

func (s *CustomerImportJobService) jobOwnedBy(scope CustomerDataScope, j *model.CustomerImportJob, actorID uint) bool {
	if j == nil || actorID == 0 || scope.UserID != actorID {
		return false
	}
	if scope.AllAccounts {
		return true
	}
	return actorID > 0 && j.CreatedBy != nil && *j.CreatedBy == actorID
}

func (s *CustomerImportJobService) GetScoped(ctx context.Context, scope CustomerDataScope, actorID uint, jobID string) (*model.CustomerImportJob, error) {
	if tenant.IsSystemScope(ctx) || tenant.WriteTenantID(ctx) == 0 || actorID == 0 || actorID != scope.UserID {
		return nil, ErrImportJobForbidden
	}
	j, err := s.repo.GetByJobID(ctx, jobID)
	if err != nil {
		return nil, err
	}
	if !s.jobOwnedBy(scope, j, actorID) {
		return nil, ErrImportJobForbidden
	}
	return j, nil
}

func (s *CustomerImportJobService) ListScoped(ctx context.Context, scope CustomerDataScope, actorID uint, page, pageSize int) ([]model.CustomerImportJob, int64, error) {
	if tenant.IsSystemScope(ctx) || tenant.WriteTenantID(ctx) == 0 || actorID != scope.UserID {
		return nil, 0, ErrImportJobForbidden
	}
	if actorID == 0 {
		return []model.CustomerImportJob{}, 0, nil
	}
	if scope.AllAccounts {
		return s.repo.List(ctx, page, pageSize)
	}
	return s.repo.ListByCreator(ctx, actorID, page, pageSize)
}

func (s *CustomerImportJobService) ErrorReportScoped(ctx context.Context, scope CustomerDataScope, actorID uint, jobID string) ([]ImportPrecheckRowError, error) {
	if _, err := s.GetScoped(ctx, scope, actorID, jobID); err != nil {
		return nil, err
	}
	return s.ErrorReport(ctx, jobID)
}

func (s *CustomerImportJobService) ErrorReportCSVScoped(ctx context.Context, scope CustomerDataScope, actorID uint, jobID string) ([]byte, string, error) {
	if _, err := s.GetScoped(ctx, scope, actorID, jobID); err != nil {
		return nil, "", err
	}
	return s.ErrorReportCSV(ctx, jobID)
}

func (s *CustomerImportJobService) ExecuteScoped(ctx context.Context, scope CustomerDataScope, actorID uint, jobID string, confirmations ...ImportExecutionConfirmation) (report *ImportExecuteReport, executionErr error) {
	defer func() {
		if errors.Is(executionErr, ErrImportJobChanged) {
			return
		}
		summary := "客户 CSV 执行失败"
		if report != nil {
			summary = fmt.Sprintf("csv total=%d written=%d updated=%d skipped=%d failed=%d denied=%d strategy=%s", report.TotalRows, report.SuccessRows, report.UpdatedRows, report.SkippedRows, report.FailedRows, report.DeniedRows, report.DedupStrategy)
		}
		RecordCRMAction(ctx, scope, "customer_import", "customer_import_job", jobID, executionErr == nil && report != nil && report.FailedRows == 0, summary)
	}()
	job, err := s.GetScoped(ctx, scope, actorID, jobID)
	if err != nil {
		return nil, err
	}
	if !scope.AllAccounts && scope.RestrictedAccounts && len(scope.AccountIDs) == 0 {
		return nil, ErrImportJobForbidden
	}
	guard := &importRowGuard{scope: scope, permission: s.permission, companyRepo: s.companyRepo, actorID: actorID}
	if guard.permission == nil {
		guard.permission = NewCustomerPermissionService()
	}
	if len(confirmations) != 1 {
		return nil, ErrImportJobChanged
	}
	return s.executeJob(ctx, job, guard, &confirmations[0])
}

func cjParseUint(v string) (uint, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, nil
	}
	n, err := strconv.ParseUint(v, 10, 64)
	return uint(n), err
}

func (s *CustomerImportJobService) PrecheckScoped(ctx context.Context, actorID uint, fileName string, reader io.Reader, entityType, dedupStrategy, mappingJSON string) (*ImportPrecheckReport, error) {
	return s.precheckCustomerCSV(ctx, s.Scope(ctx, actorID), fileName, reader, entityType, dedupStrategy, mappingJSON, nil, true)
}

func (s *CustomerImportJobService) Scope(ctx context.Context, userID uint) CustomerDataScope {
	perm := s.permission
	if perm == nil {
		perm = NewCustomerPermissionService()
	}
	scope, _ := perm.Resolve(ctx, userID)
	return scope
}
