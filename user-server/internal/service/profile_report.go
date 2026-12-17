package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

var ErrProfileReportInvalid = errors.New("画像报告筛选参数无效")

type ProfileReportScopeResolver interface {
	Resolve(ctx context.Context, userID uint) (CustomerDataScope, error)
}

type ProfileReportQuery struct {
	Accounts   []string `json:"accounts"`
	Industries []string `json:"industries"`
	Stages     []string `json:"stages"`
	Format     string   `json:"format"`
	Version    string   `json:"version"`
}

type ProfileReportExportResult struct {
	Report    *ProfileReport         `json:"report"`
	Key       string                 `json:"key"`
	Format    string                 `json:"format"`
	ExpiresAt time.Time              `json:"expires_at"`
	Masked    bool                   `json:"masked"`
	Snapshot  *ProfileReportSnapshot `json:"-"`
}

type ProfileReportDownloadResult struct {
	Content []byte
	Format  string
	Masked  bool
	Key     string
}

type profileReportTaskStore interface {
	ListByCustomerIDs(ctx context.Context, customerIDs []string) ([]*model.FollowUpReminder, error)
}

type profileReportRecordStore interface {
	ListByCustomerIDs(ctx context.Context, customerIDs []string) ([]model.FollowupRecord, error)
}

type ProfileReportService struct {
	permission  *CustomerPermissionService
	scopeReader ProfileReportScopeResolver
	drafts      repository.AIInsightDraftReportReader
	reminders   profileReportTaskStore
	records     profileReportRecordStore
	store       *ProfileReportStore
	stageOf     func(ctx context.Context, customerID string) string
	now         func() time.Time
	ttl         time.Duration
}

func NewProfileReportService() *ProfileReportService {
	reminderRepo := repository.NewFollowUpReminderRepository()
	recordRepo := repository.NewFollowupRecordRepository()
	svc := &ProfileReportService{
		permission: NewCustomerPermissionService(),
		drafts:     repository.NewAIInsightDraftReportReader(),
		reminders:  reminderRepo,
		store:      NewProfileReportStore(),
		now:        time.Now,
		ttl:        24 * time.Hour,
		stageOf: func(ctx context.Context, customerID string) string {
			return string(NewCustomerJourneyService().GetState(ctx, customerID).CurrentStage)
		},
	}
	svc.scopeReader = svc.permission
	if reader, ok := recordRepo.(profileReportRecordStore); ok {
		svc.records = reader
	}
	return svc
}

func normalizeProfileReportFilter(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

func profileReportAccountAllowed(scope CustomerDataScope, account string) bool {
	if scope.AllAccounts {
		return true
	}
	if containsCRMString(scope.AccountIDs, account) {
		return true
	}
	for _, rule := range scope.AccountRules {
		if rule.AccountID == account || containsCRMString(rule.SourceAccountIDs, account) {
			return true
		}
	}
	return false
}

func profileReportIndustryAllowedForScope(scope CustomerDataScope, industry string) bool {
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

func (s *ProfileReportService) validateScope(ctx context.Context, scope CustomerDataScope, actorID uint) error {
	if actorID == 0 || scope.UserID == 0 || scope.UserID != actorID {
		return ErrProfileReportForbidden
	}
	if tenant.WriteTenantID(ctx) == 0 || tenant.IsSystemScope(ctx) {
		return ErrProfileReportForbidden
	}
	if !scope.AllAccounts {
		if scope.RestrictedAccounts && len(scope.AccountIDs) == 0 && len(scope.AccountRules) == 0 {
			return ErrProfileReportForbidden
		}
		if len(scope.AccountIDs) == 0 && len(scope.AccountRules) == 0 {
			return ErrProfileReportForbidden
		}
	}
	return nil
}

func (s *ProfileReportService) loadScopedCustomers(ctx context.Context, scope CustomerDataScope, accounts, industries []string) ([]*model.Customer, error) {
	filter := repository.CustomerScopeFilter{
		SourceAccountIDs: accounts,
		Industries:       industries,
		ExcludeMerged:    true,
	}
	base := s.permission.ToFilter(scope, filter)
	if base.DenyAll {
		return nil, ErrProfileReportForbidden
	}
	result := make([]*model.Customer, 0)
	for page := 1; ; page++ {
		base.Page, base.PageSize = page, 500
		rows, total, err := s.permission.customers.ListScoped(ctx, base)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			if s.permission.CanAccess(scope, row) {
				result = append(result, row)
			}
		}
		if len(rows) == 0 || int64(page)*500 >= total {
			return result, nil
		}
	}
}

func decodeProfileReportDraft(draft *model.AIInsightDraft) *CustomerAIResult {
	if draft == nil || draft.Status == "rejected" {
		return nil
	}
	result := &CustomerAIResult{
		CustomerID: draft.EntityID, Model: draft.ModelName,
		PromptVersion: draft.PromptVersion, Suggestions: []AISuggestion{},
	}
	var content struct {
		Suggestions []struct {
			Kind             string  `json:"kind"`
			Content          string  `json:"content"`
			Confidence       float64 `json:"confidence"`
			ConfidenceSource string  `json:"confidence_source"`
			RuleScore        float64 `json:"rule_score"`
		} `json:"suggestions"`
		PromptVersion string `json:"prompt_version"`
		Model         string `json:"model"`
	}
	_ = json.Unmarshal(draft.ContentJSON, &content)
	if result.PromptVersion == "" {
		result.PromptVersion = content.PromptVersion
	}
	if result.Model == "" {
		result.Model = content.Model
	}
	var evidence []AIEvidence
	if len(draft.EvidenceJSON) > 0 {
		_ = json.Unmarshal(draft.EvidenceJSON, &evidence)
	}
	if len(content.Suggestions) > 0 {
		for _, item := range content.Suggestions {
			suggestion := AISuggestion{
				Kind: item.Kind, Title: item.Kind, Content: item.Content,
				Confidence: item.Confidence, ConfidenceSource: item.ConfidenceSource,
				RuleScore: item.RuleScore, PromptVersion: result.PromptVersion, Model: result.Model,
				Evidence: append([]AIEvidence(nil), evidence...),
			}
			if suggestion.ConfidenceSource == "" {
				suggestion.ConfidenceSource = "model_estimate"
			}
			if len(suggestion.Evidence) == 0 && suggestion.Kind != "" {
				suggestion.Kind += "_degraded"
				suggestion.DegradeReason = "missing_evidence_ref"
			}
			result.Suggestions = append(result.Suggestions, suggestion)
		}
		return result
	}
	var action map[string]any
	if len(draft.ProposedActionJSON) > 0 {
		_ = json.Unmarshal(draft.ProposedActionJSON, &action)
	}
	kind := strings.TrimSpace(fmt.Sprint(action["type"]))
	if kind == "" || kind == "<nil>" || kind == "none" {
		kind = draft.InsightType
	}
	title := draft.Title
	if title == "" {
		title = kind
	}
	suggestion := AISuggestion{
		Kind: kind, Title: title, Content: title,
		Confidence: draft.Confidence, ConfidenceSource: "model_estimate",
		PromptVersion: result.PromptVersion, Model: result.Model,
		Evidence: append([]AIEvidence(nil), evidence...),
	}
	if len(suggestion.Evidence) == 0 {
		suggestion.Kind += "_degraded"
		suggestion.DegradeReason = "missing_evidence_ref"
	}
	result.Suggestions = append(result.Suggestions, suggestion)
	return result
}

func profileReportTaskAllowed(scope CustomerDataScope, reminder *model.FollowUpReminder) bool {
	if reminder == nil {
		return false
	}
	owner := reminder.OwnerID
	if scope.OnlyOwned && owner != fmt.Sprint(scope.UserID) {
		return false
	}
	if scope.OwnerUserID > 0 && owner != fmt.Sprint(scope.OwnerUserID) {
		return false
	}
	return true
}

func (s *ProfileReportService) Create(ctx context.Context, actorID uint, query ProfileReportQuery) (*ProfileReportExportResult, error) {
	if s == nil || s.scopeReader == nil || s.store == nil {
		return nil, errors.New("画像报告服务未装配")
	}
	scope, err := s.scopeReader.Resolve(ctx, actorID)
	if err != nil {
		return nil, ErrProfileReportForbidden
	}
	if err := s.validateScope(ctx, scope, actorID); err != nil {
		return nil, err
	}
	accounts := normalizeProfileReportFilter(query.Accounts)
	industries := normalizeProfileReportFilter(query.Industries)
	stages := normalizeProfileReportFilter(query.Stages)
	for _, account := range accounts {
		if !profileReportAccountAllowed(scope, account) {
			return nil, ErrProfileReportForbidden
		}
	}
	for _, industry := range industries {
		if !profileReportIndustryAllowedForScope(scope, industry) {
			return nil, ErrProfileReportForbidden
		}
	}
	format := strings.ToLower(strings.TrimSpace(query.Format))
	if format == "" {
		format = "csv"
	}
	if format != "csv" && format != "xlsx" {
		return nil, ErrProfileReportInvalid
	}
	customers, err := s.loadScopedCustomers(ctx, scope, accounts, industries)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(customers))
	for _, customer := range customers {
		ids = append(ids, customer.ID)
	}
	latestDraft := map[string]*model.AIInsightDraft{}
	if s.drafts != nil && len(ids) > 0 {
		drafts, err := s.drafts.ListByEntityIDs(ctx, "customer", ids)
		if err != nil {
			return nil, err
		}
		for i := range drafts {
			draft := &drafts[i]
			if _, exists := latestDraft[draft.EntityID]; exists {
				continue
			}
			if draft.Status == "rejected" {
				continue
			}
			latestDraft[draft.EntityID] = draft
		}
	}
	remindersByCustomer := map[string][]*model.FollowUpReminder{}
	if s.reminders != nil && len(ids) > 0 {
		reminders, err := s.reminders.ListByCustomerIDs(ctx, ids)
		if err != nil {
			return nil, err
		}
		for _, reminder := range reminders {
			if profileReportTaskAllowed(scope, reminder) {
				remindersByCustomer[reminder.CustomerID] = append(remindersByCustomer[reminder.CustomerID], reminder)
			}
		}
	}
	recordsByReminder := map[string]model.FollowupRecord{}
	if s.records != nil && len(ids) > 0 {
		records, err := s.records.ListByCustomerIDs(ctx, ids)
		if err != nil {
			return nil, err
		}
		for _, record := range records {
			if record.ReminderID == "" {
				continue
			}
			if _, exists := recordsByReminder[record.ReminderID]; !exists {
				recordsByReminder[record.ReminderID] = record
			}
		}
	}
	sources := make([]ProfileReportSource, 0, len(customers))
	for _, customer := range customers {
		stage := "stranger"
		if s.stageOf != nil {
			stage = s.stageOf(ctx, customer.ID)
		}
		if len(stages) > 0 && !containsCRMString(stages, stage) {
			continue
		}
		source := ProfileReportSource{Customer: customer, Stage: stage}
		if draft := latestDraft[customer.ID]; draft != nil {
			source.Result = decodeProfileReportDraft(draft)
		}
		for _, reminder := range remindersByCustomer[customer.ID] {
			task := ProfileReportTask{
				TaskID: reminder.ID, ReminderID: reminder.ID, OwnerID: reminder.OwnerID,
				Title: reminder.Title, Status: reminder.Status, DueAt: &reminder.DueAt,
				CompletedAt: reminder.CompletedAt,
			}
			if record, ok := recordsByReminder[reminder.ID]; ok {
				task.FollowupRecordID = record.RecordID
				task.Result = record.Result
				task.Content = record.Content
			}
			source.Tasks = append(source.Tasks, task)
		}
		sources = append(sources, source)
	}
	now := time.Now()
	if s.now != nil {
		now = s.now()
	}
	report, err := BuildProfileReport(ProfileReportInput{
		Accounts: accounts, Industries: industries, Stages: stages,
		Sources: sources, GeneratedAt: now, Version: query.Version,
	})
	if err != nil {
		return nil, err
	}
	expires := now.Add(s.ttl)
	snapshot, err := s.store.Save(ctx, ProfileReportSaveInput{
		Report: report, TenantID: tenant.WriteTenantID(ctx), OperatorID: actorID,
		Scope: scope, ExpiresAt: expires, Format: format,
	})
	if err != nil {
		return nil, err
	}
	summary := fmt.Sprintf("format=%s count=%d entries=%d tasks=%d accounts=%d industries=%d stages=%d", format, report.Count, report.EntryCount, report.TaskCount, len(accounts), len(industries), len(stages))
	RecordCRMAction(ctx, scope, "profile_report_export", "profile_report", snapshot.Key, true, summary)
	return &ProfileReportExportResult{
		Report: report, Key: snapshot.Key, Format: format, ExpiresAt: expires,
		Masked: snapshot.Masked, Snapshot: snapshot,
	}, nil
}

func (s *ProfileReportService) Download(ctx context.Context, actorID uint, key string) (*ProfileReportDownloadResult, error) {
	if s == nil || s.scopeReader == nil || s.store == nil {
		return nil, errors.New("画像报告服务未装配")
	}
	snapshot, ok := s.store.Get(key)
	if !ok || snapshot == nil {
		return nil, ErrProfileReportForbidden
	}
	scope, err := s.scopeReader.Resolve(ctx, actorID)
	if err != nil {
		return nil, ErrProfileReportForbidden
	}
	if err := s.validateScope(ctx, scope, actorID); err != nil {
		return nil, err
	}
	content, err := s.store.Download(ctx, ProfileReportDownloadInput{
		Snapshot: snapshot, TenantID: tenant.WriteTenantID(ctx), ActorID: actorID,
		CurrentAccounts: scope.AccountIDs, CurrentScope: &scope,
	})
	if err != nil {
		return nil, err
	}
	RecordCRMAction(ctx, scope, "profile_report_download", "profile_report", key, true, "download format="+snapshot.Format)
	return &ProfileReportDownloadResult{Content: content, Format: snapshot.Format, Masked: snapshot.Masked, Key: key}, nil
}
