package service

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/timeutil"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

func ClassifyError(msg string) string {
	low := strings.ToLower(msg)
	switch {
	case low == "":
		return model.ErrClassUnknown
	case containsAny(low, "context length", "context_length", "maximum context", "too many tokens", "token limit"):
		return model.ErrClassContextLength
	case containsAny(low, "rate limit", "rate_limit", "ratelimit", "429", "too many requests", "限流"):
		return model.ErrClassRateLimit
	case containsAny(low, "timeout", "timed out", "deadline exceeded", "context deadline", "连接超时", "超时"):
		return model.ErrClassTimeout
	case containsAny(low, "unauthorized", "401", "invalid api key", "authentication", "forbidden", "403", "鉴权"):
		return model.ErrClassAuth
	case containsAny(low, "余额不足", "insufficient balance", "insufficient_llm_balance"):
		return model.ErrClassInsuffBalance
	case containsAny(low, "500", "502", "503", "504", "internal server error", "bad gateway", "service unavailable", "gateway timeout"):
		return model.ErrClassUpstream5xx
	case containsAny(low, "empty response", "empty_response", "空响应", "no content", "响应为空"):
		return model.ErrClassEmptyResponse
	default:
		return model.ErrClassUnknown
	}
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

type DailyAggWindow struct {
	From time.Time
	To   time.Time
}

type ReportService struct {
	repo  *repository.LLMUsageReportRepository
	nowFn func() time.Time
}

func NewReportService(repo *repository.LLMUsageReportRepository) *ReportService {
	return &ReportService{repo: repo, nowFn: time.Now}
}

func (s *ReportService) now() time.Time {
	if s.nowFn != nil {
		return s.nowFn()
	}
	return time.Now()
}

const advisoryLockKey = 830083

func (s *ReportService) AggregateDaily(ctx context.Context, from, to time.Time, resetStatDate string) error {
	locked, rows, err := s.repo.AggregateWindowLocked(ctx, advisoryLockKey, from, to, resetStatDate)
	if err != nil {
		return err
	}
	if !locked {
		return nil
	}
	logger.Infof("[Report] aggregated %d buckets into llm_usage_daily (%s ~ %s, reset=%q)", rows,
		from.Format("2006-01-02 15:04"), to.Format("2006-01-02 15:04"), resetStatDate)
	return nil
}

func (s *ReportService) recalcBusinessDay(ctx context.Context, day time.Time) error {
	dayStart := timeutil.StartOfBusinessDay(day)
	dayEnd := dayStart.AddDate(0, 0, 1)
	statDate := timeutil.BusinessDate(dayStart)
	return s.AggregateDaily(ctx, dayStart, dayEnd, statDate)
}

func (s *ReportService) RecalcAffectedDays(ctx context.Context, from, to time.Time) error {
	if to.Before(from) {
		from, to = to, from
	}
	for day := timeutil.StartOfBusinessDay(from); day.Before(to); day = day.AddDate(0, 0, 1) {
		if err := s.recalcBusinessDay(ctx, day); err != nil {
			return err
		}
	}
	return nil
}

func (s *ReportService) AggregateRecent(ctx context.Context) error {
	now := s.now()
	return s.RecalcAffectedDays(ctx, now.Add(-10*time.Minute), now)
}

func (s *ReportService) RunDailyRecalc(ctx context.Context) error {
	yesterday := timeutil.StartOfBusinessDay(s.now()).AddDate(0, 0, -1)
	return s.recalcBusinessDay(ctx, yesterday)
}

type ReportTotals struct {
	CallCount        int64   `json:"call_count"`
	ErrorCount       int64   `json:"error_count"`
	ErrorRate        float64 `json:"error_rate"`
	CacheHitRate     float64 `json:"cache_hit_rate"`
	PromptTokens     int64   `json:"prompt_tokens"`
	CompletionTokens int64   `json:"completion_tokens"`
	InputCostCents   int64   `json:"input_cost_cents"`
	OutputCostCents  int64   `json:"output_cost_cents"`
	TotalCostCents   int64   `json:"total_cost_cents"`
	AvgLatencyMs     int64   `json:"avg_latency_ms"`
	P50LatencyMs     int64   `json:"p50_latency_ms"`
	P95LatencyMs     int64   `json:"p95_latency_ms"`
}

func (s *ReportService) Overview(ctx context.Context, from, to time.Time, model_, scenario, channel, source string) (*ReportTotals, error) {
	out := &ReportTotals{}
	filter := repository.LLMUsageReportFilter{Model: model_, Scenario: scenario, Channel: channel, Source: source}
	row, err := s.repo.Totals(ctx, from, to, filter)
	if err != nil {
		return nil, err
	}
	out.CallCount = row.CallCount
	out.ErrorCount = row.ErrorCount
	out.PromptTokens = row.PromptTokens
	out.CompletionTokens = row.CompletionTokens
	out.TotalCostCents = row.TotalCostCents
	if row.CallCount > 0 {
		out.ErrorRate = float64(row.ErrorCount) / float64(row.CallCount)
		out.CacheHitRate = float64(row.CacheHitCount) / float64(row.CallCount)
		out.AvgLatencyMs = row.LatencySumMs / row.CallCount
	}
	if p50, p95, perr := s.repo.LatencyPercentiles(ctx, from, to, filter); perr == nil {
		out.P50LatencyMs = p50
		out.P95LatencyMs = p95
	}
	return out, nil
}

type TimeseriesPoint struct {
	StatDate         string  `json:"date"`
	CallCount        int64   `json:"call_count"`
	ErrorCount       int64   `json:"error_count"`
	ErrorRate        float64 `json:"error_rate"`
	PromptTokens     int64   `json:"prompt_tokens"`
	CompletionTokens int64   `json:"completion_tokens"`
	TotalCostCents   int64   `json:"total_cost_cents"`
	AvgLatencyMs     int64   `json:"avg_latency_ms"`
}

func (s *ReportService) Timeseries(ctx context.Context, from, to time.Time, model_, scenario, channel, source string) ([]TimeseriesPoint, error) {
	rows, err := s.repo.Timeseries(ctx, from, to, repository.LLMUsageReportFilter{
		Model: model_, Scenario: scenario, Channel: channel, Source: source,
	})
	if err != nil {
		return nil, err
	}
	out := make([]TimeseriesPoint, 0, len(rows))
	for _, r := range rows {
		p := TimeseriesPoint{
			StatDate:         r.StatDate,
			CallCount:        r.CallCount,
			ErrorCount:       r.ErrorCount,
			PromptTokens:     r.PromptTokens,
			CompletionTokens: r.CompletionTokens,
			TotalCostCents:   r.TotalCostCents,
			AvgLatencyMs:     r.AvgLatencyMs,
		}
		if p.CallCount > 0 {
			p.ErrorRate = float64(p.ErrorCount) / float64(p.CallCount)
		}
		out = append(out, p)
	}
	return out, nil
}

type BreakdownRow struct {
	Dim              string  `json:"dim"`
	CallCount        int64   `json:"call_count"`
	ErrorCount       int64   `json:"error_count"`
	ErrorRate        float64 `json:"error_rate"`
	CompletionTokens int64   `json:"completion_tokens"`
	TotalCostCents   int64   `json:"total_cost_cents"`
	P95LatencyMs     int64   `json:"p95_latency_ms"`
}

var breakdownCols = map[string]string{
	"model":       "model",
	"scenario":    "scenario",
	"channel":     "channel",
	"error_class": "error_class",
	"provider":    "provider",
}

func (s *ReportService) Breakdown(ctx context.Context, from, to time.Time, by, model_, scenario, channel, source string) ([]BreakdownRow, error) {
	col, ok := breakdownCols[by]
	if !ok {
		return nil, fmt.Errorf("by 参数仅支持 model|scenario|channel|error_class|provider")
	}
	rows, err := s.repo.Breakdown(ctx, col, from, to, repository.LLMUsageReportFilter{
		Model: model_, Scenario: scenario, Channel: channel, Source: source,
	})
	if err != nil {
		return nil, err
	}
	out := make([]BreakdownRow, 0, len(rows))
	for _, r := range rows {
		row := BreakdownRow{
			Dim:              r.Dim,
			CallCount:        r.CallCount,
			ErrorCount:       r.ErrorCount,
			CompletionTokens: r.CompletionTokens,
			TotalCostCents:   r.TotalCostCents,
			P95LatencyMs:     r.P95LatencyMs,
		}
		if row.CallCount > 0 {
			row.ErrorRate = float64(row.ErrorCount) / float64(row.CallCount)
		}
		if row.Dim == "" {
			row.Dim = "(未知)"
		}
		out = append(out, row)
	}
	return out, nil
}

type ErrorRow struct {
	TraceID    string    `json:"trace_id"`
	Scenario   string    `json:"scenario"`
	Provider   string    `json:"provider"`
	Model      string    `json:"model"`
	ErrorClass string    `json:"error_class"`
	ErrorMsg   string    `json:"error_msg"`
	LatencyMs  int64     `json:"latency_ms"`
	CreatedAt  time.Time `json:"created_at"`
}

func (s *ReportService) ErrorReport(ctx context.Context, from, to time.Time, errorClass string, filter dto.LLMUsageReportFilter, page, pageSize int) (map[string]any, error) {
	repositoryFilter := repository.LLMUsageReportFilter{
		Model: filter.Model, Scenario: filter.Scenario, Channel: filter.Channel, Source: filter.Source,
	}
	agg, err := s.repo.ErrorClassAgg(ctx, from, to, repositoryFilter)
	if err != nil {
		return nil, err
	}
	byClass := make([]BreakdownRow, 0, len(agg))
	for _, r := range agg {
		byClass = append(byClass, BreakdownRow{Dim: r.Dim, CallCount: r.CallCount, ErrorCount: r.ErrorCount})
	}
	total, rows, err := s.repo.FailedCalls(ctx, from, to, errorClass, repositoryFilter, page, pageSize)
	if err != nil {
		return nil, err
	}
	failed := make([]ErrorRow, 0, len(rows))
	for _, r := range rows {
		failed = append(failed, ErrorRow{
			TraceID:    r.TraceID,
			Scenario:   r.Scenario,
			Provider:   r.Provider,
			Model:      r.Model,
			ErrorClass: r.ErrorClass,
			ErrorMsg:   r.ErrorMsg,
			LatencyMs:  r.LatencyMs,
			CreatedAt:  r.CreatedAt,
		})
	}
	return map[string]any{"by_class": byClass, "total": total, "rows": failed,
		"page": page, "page_size": pageSize}, nil
}

type ProfileReportSource struct {
	Customer *model.Customer
	Stage    string
	Result   *CustomerAIResult
	Tasks    []ProfileReportTask
}

type ProfileReportTask struct {
	CustomerID       string     `json:"customer_id"`
	SourceAccountID  string     `json:"source_account_id"`
	Industry         string     `json:"industry"`
	Stage            string     `json:"stage"`
	TaskID           string     `json:"task_id"`
	ReminderID       string     `json:"reminder_id,omitempty"`
	FollowupRecordID string     `json:"followup_record_id,omitempty"`
	OwnerID          string     `json:"owner_id"`
	Title            string     `json:"title"`
	Status           string     `json:"status"`
	Result           string     `json:"result,omitempty"`
	Content          string     `json:"content,omitempty"`
	DueAt            *time.Time `json:"due_at,omitempty"`
	CompletedAt      *time.Time `json:"completed_at,omitempty"`
}

type ProfileReportInput struct {
	Accounts    []string
	Industries  []string
	Stages      []string
	Sources     []ProfileReportSource
	GeneratedAt time.Time
	Version     string
}

type ProfileReportEntry struct {
	CustomerID       string       `json:"customer_id"`
	SourceAccountID  string       `json:"source_account_id"`
	Industry         string       `json:"industry"`
	Stage            string       `json:"stage"`
	Content          string       `json:"content"`
	Confidence       float64      `json:"confidence"`
	ConfidenceSource string       `json:"confidence_source,omitempty"`
	RuleScore        float64      `json:"rule_score,omitempty"`
	PromptVersion    string       `json:"prompt_version,omitempty"`
	Evidence         []AIEvidence `json:"evidence"`
	Degraded         bool         `json:"degraded,omitempty"`
	DegradeReason    string       `json:"degrade_reason,omitempty"`
}

type ProfileReport struct {
	Version     string               `json:"version"`
	GeneratedAt time.Time            `json:"generated_at"`
	Filters     ProfileReportFilters `json:"filters"`
	Count       int                  `json:"count"`
	EntryCount  int                  `json:"entry_count"`
	TaskCount   int                  `json:"task_count"`
	Entries     []ProfileReportEntry `json:"entries"`
	Tasks       []ProfileReportTask  `json:"tasks"`
}

type ProfileReportFilters struct {
	Accounts   []string `json:"accounts,omitempty"`
	Industries []string `json:"industries,omitempty"`
	Stages     []string `json:"stages,omitempty"`
}

func BuildProfileReport(in ProfileReportInput) (*ProfileReport, error) {
	report := &ProfileReport{
		Version: in.Version, GeneratedAt: in.GeneratedAt,
		Filters: ProfileReportFilters{Accounts: in.Accounts, Industries: in.Industries, Stages: in.Stages},
		Entries: []ProfileReportEntry{}, Tasks: []ProfileReportTask{},
	}
	if report.Version == "" {
		report.Version = "v1"
	}
	if report.GeneratedAt.IsZero() {
		report.GeneratedAt = time.Now()
	}
	for _, src := range in.Sources {
		if src.Customer == nil {
			continue
		}
		c := src.Customer
		if len(in.Accounts) > 0 && !containsCRMString(in.Accounts, c.SourceAccountID) {
			continue
		}
		if len(in.Industries) > 0 && !containsCRMString(in.Industries, c.Industry) {
			continue
		}
		if len(in.Stages) > 0 && !containsCRMString(in.Stages, src.Stage) {
			continue
		}
		if src.Result != nil {
			for _, sug := range src.Result.Suggestions {
				degraded := strings.HasSuffix(sug.Kind, "_degraded") || sug.DegradeReason != "" || len(sug.Evidence) == 0
				report.Entries = append(report.Entries, ProfileReportEntry{
					CustomerID: c.ID, SourceAccountID: c.SourceAccountID, Industry: c.Industry, Stage: src.Stage,
					Content: sug.Content, Confidence: sug.Confidence, ConfidenceSource: sug.ConfidenceSource,
					RuleScore: sug.RuleScore, PromptVersion: sug.PromptVersion, Evidence: sug.Evidence,
					Degraded: degraded, DegradeReason: sug.DegradeReason,
				})
			}
		}
		for _, task := range src.Tasks {
			task.CustomerID, task.SourceAccountID, task.Industry, task.Stage = c.ID, c.SourceAccountID, c.Industry, src.Stage
			report.Tasks = append(report.Tasks, task)
		}
	}
	report.EntryCount = len(report.Entries)
	report.TaskCount = len(report.Tasks)
	report.Count = report.EntryCount + report.TaskCount
	return report, nil
}

type ProfileReportStore struct {
	mu        sync.Mutex
	snapshots map[string]*ProfileReportSnapshot
	nowFn     func() time.Time
}

type ProfileReportSaveInput struct {
	Report     *ProfileReport
	TenantID   uint
	OperatorID uint
	Scope      CustomerDataScope
	ExpiresAt  time.Time
	Format     string
}

type ProfileReportSnapshot struct {
	Key        string
	TenantID   uint
	OperatorID uint
	Scope      CustomerDataScope
	Version    string
	ExpiresAt  time.Time
	Content    []byte
	Format     string
	Masked     bool
}

var (
	ErrProfileReportForbidden = errors.New("无权下载该画像报告")
	ErrProfileReportExpired   = errors.New("画像报告已过期")
)

func NewProfileReportStore() *ProfileReportStore {
	return &ProfileReportStore{snapshots: map[string]*ProfileReportSnapshot{}}
}

func (s *ProfileReportStore) now() time.Time {
	if s.nowFn != nil {
		return s.nowFn()
	}
	return time.Now()
}

func (s *ProfileReportStore) Save(_ context.Context, in ProfileReportSaveInput) (*ProfileReportSnapshot, error) {
	if in.Report == nil {
		return nil, errors.New("报告内容为空")
	}
	format := strings.ToLower(strings.TrimSpace(in.Format))
	if format == "" {
		format = "csv"
	}
	if format != "csv" && format != "xlsx" {
		return nil, errors.New("仅支持 CSV 或 XLSX 格式")
	}
	masked := !in.Scope.AllAccounts
	var content []byte
	var err error
	if format == "xlsx" {
		content, err = ProfileReportXLSX(in.Report, masked)
	} else {
		content, err = ProfileReportCSV(in.Report, masked)
	}
	if err != nil {
		return nil, err
	}
	key := fmt.Sprintf("%d|%d|%s", in.TenantID, in.OperatorID, in.Report.Version)
	if format == "xlsx" {
		key += "|xlsx"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	snap := &ProfileReportSnapshot{
		Key: key, TenantID: in.TenantID, OperatorID: in.OperatorID, Scope: in.Scope,
		Version: in.Report.Version, ExpiresAt: in.ExpiresAt, Content: content,
		Format: format, Masked: masked,
	}
	s.snapshots[key] = snap
	return snap, nil
}

func (s *ProfileReportStore) Get(key string) (*ProfileReportSnapshot, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	snap, ok := s.snapshots[key]
	return snap, ok
}

type ProfileReportDownloadInput struct {
	Snapshot        *ProfileReportSnapshot
	TenantID        uint
	ActorID         uint
	CurrentAccounts []string
	CurrentScope    *CustomerDataScope
}

func profileReportIndustryAllowed(scope CustomerDataScope, industry string) bool {
	if industry == "" {
		return true
	}
	if len(scope.Industries) > 0 && !containsCRMString(scope.Industries, industry) {
		return false
	}
	if scope.AllAccounts || len(scope.AccountRules) == 0 {
		return true
	}
	for _, rule := range scope.AccountRules {
		if len(rule.Industries) == 0 || containsCRMString(rule.Industries, industry) {
			return true
		}
	}
	return false
}

func (s *ProfileReportStore) Download(_ context.Context, in ProfileReportDownloadInput) ([]byte, error) {
	snap := in.Snapshot
	if snap == nil || snap.TenantID != in.TenantID || snap.OperatorID != in.ActorID || in.TenantID == 0 || in.ActorID == 0 {
		return nil, ErrProfileReportForbidden
	}
	if !s.now().Before(snap.ExpiresAt) || len(snap.Content) == 0 {
		return nil, ErrProfileReportExpired
	}
	if !snap.Scope.AllAccounts {
		for _, acc := range snap.Scope.AccountIDs {
			if !containsCRMString(in.CurrentAccounts, acc) {
				return nil, ErrProfileReportForbidden
			}
		}
		for _, industry := range snap.Scope.Industries {
			if in.CurrentScope != nil && !profileReportIndustryAllowed(*in.CurrentScope, industry) {
				return nil, ErrProfileReportForbidden
			}
		}
	}
	if in.CurrentScope != nil {
		current := in.CurrentScope
		if snap.Scope.AllAccounts && !current.AllAccounts {
			return nil, ErrProfileReportForbidden
		}
		if !current.AllAccounts {
			for _, acc := range snap.Scope.AccountIDs {
				if !containsCRMString(current.AccountIDs, acc) {
					return nil, ErrProfileReportForbidden
				}
			}
		}
		for _, industry := range snap.Scope.Industries {
			if !profileReportIndustryAllowed(*current, industry) {
				return nil, ErrProfileReportForbidden
			}
		}
	}
	return snap.Content, nil
}

func profileReportCSVRows(report *ProfileReport, masked bool) [][]string {
	rows := make([][]string, 0, len(report.Entries)+len(report.Tasks))
	generated := report.GeneratedAt.UTC().Format(time.RFC3339)
	for _, e := range report.Entries {
		content := e.Content
		if masked {
			content = crmAuditDefaultMask(content)
		}
		refs := make([]string, 0, len(e.Evidence))
		for _, ev := range e.Evidence {
			refs = append(refs, fmt.Sprintf("%s:%s@%s", ev.Source, ev.Ref, ev.OccurredAt))
		}
		rows = append(rows, []string{
			"suggestion", e.CustomerID, e.SourceAccountID, e.Industry, e.Stage, content,
			fmt.Sprintf("%.4f", e.Confidence), e.ConfidenceSource, fmt.Sprintf("%.4f", e.RuleScore),
			strings.Join(refs, "|"), strconv.FormatBool(e.Degraded), report.Version, generated,
			"", "", "", "", "", "",
		})
	}
	for _, t := range report.Tasks {
		title, result := t.Title, t.Result
		if masked {
			title, result = crmAuditDefaultMask(title), crmAuditDefaultMask(result)
		}
		evidence := "followup_reminder:" + t.TaskID
		if t.FollowupRecordID != "" {
			evidence += "|followup_record:" + t.FollowupRecordID
		}
		dueAt, completedAt := "", ""
		if t.DueAt != nil {
			dueAt = t.DueAt.UTC().Format(time.RFC3339)
		}
		if t.CompletedAt != nil {
			completedAt = t.CompletedAt.UTC().Format(time.RFC3339)
		}
		rows = append(rows, []string{
			"task", t.CustomerID, t.SourceAccountID, t.Industry, t.Stage, title,
			"", "", "", evidence, "false", report.Version, generated,
			t.TaskID, t.OwnerID, t.Status, result, dueAt, completedAt,
		})
	}
	return rows
}

var profileReportHeaders = []string{
	"row_type", "customer_id", "source_account_id", "industry", "stage", "content",
	"confidence", "confidence_source", "rule_score", "evidence", "degraded", "version",
	"generated_at", "task_id", "task_owner_id", "task_status", "task_result", "due_at", "completed_at",
}

func ProfileReportCSV(report *ProfileReport, masked bool) ([]byte, error) {
	if report == nil {
		return nil, errors.New("报告为空")
	}
	var sb strings.Builder
	sb.WriteString("\xEF\xBB\xBF")
	cw := csv.NewWriter(&sb)
	_ = cw.Write(profileReportHeaders)
	for _, row := range profileReportCSVRows(report, masked) {
		_ = cw.Write(row)
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		return nil, err
	}
	return []byte(sb.String()), nil
}

func profileReportXLSXColumn(index int) string {
	name := ""
	for index >= 0 {
		name = string(rune('A'+index%26)) + name
		index = index/26 - 1
	}
	return name
}

func ProfileReportXLSX(report *ProfileReport, masked bool) ([]byte, error) {
	if report == nil {
		return nil, errors.New("报告为空")
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	write := func(name, content string) error {
		w, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = w.Write([]byte(content))
		return err
	}
	files := map[string]string{
		"[Content_Types].xml":        `<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/></Types>`,
		"_rels/.rels":                `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`,
		"xl/workbook.xml":            `<?xml version="1.0" encoding="UTF-8"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="profile_report" sheetId="1" r:id="rId1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`,
	}
	for name, content := range files {
		if err := write(name, content); err != nil {
			return nil, err
		}
	}
	var sheet strings.Builder
	sheet.WriteString(`<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	writeRow := func(r int, values []string) {
		sheet.WriteString(`<row r="` + strconv.Itoa(r) + `">`)
		for i, v := range values {
			ref := profileReportXLSXColumn(i) + strconv.Itoa(r)
			sheet.WriteString(`<c r="` + ref + `" t="inlineStr"><is><t>` + xmlEscapeCRM(v) + `</t></is></c>`)
		}
		sheet.WriteString(`</row>`)
	}
	writeRow(1, profileReportHeaders)
	for i, row := range profileReportCSVRows(report, masked) {
		writeRow(i+2, row)
	}
	sheet.WriteString(`</sheetData></worksheet>`)
	if err := write("xl/worksheets/sheet1.xml", sheet.String()); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, fmt.Errorf("生成 xlsx 失败: %w", err)
	}
	return buf.Bytes(), nil
}
