package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

type ReminderType string

const (
	ReminderFirstContact  ReminderType = "first_contact"
	ReminderQuoteFollowup ReminderType = "quote_followup"
	ReminderAfterSaleCare ReminderType = "after_sale_care"
	ReminderRepurchase    ReminderType = "repurchase"
	ReminderReactivation  ReminderType = "reactivation"
	ReminderCustom        ReminderType = "custom"
)

type ReminderPriority int

const (
	PriorityLow ReminderPriority = iota
	PriorityNormal
	PriorityHigh
	PriorityUrgent
)

type Reminder struct {
	ID              string           `json:"id"`
	TenantID        uint             `json:"tenant_id"`
	CustomerID      string           `json:"customer_id"`
	SourceAccountID string           `json:"source_account_id"`
	PlanRecordID    string           `json:"plan_record_id"`
	ActionKey       string           `json:"action_key,omitempty"`
	OneID           string           `json:"one_id"`
	OwnerID         string           `json:"owner_id"`
	Type            ReminderType     `json:"type"`
	Priority        ReminderPriority `json:"priority"`
	Title           string           `json:"title"`
	Description     string           `json:"description"`
	DueAt           time.Time        `json:"due_at"`
	CreatedAt       time.Time        `json:"created_at"`
	CompletedAt     *time.Time       `json:"completed_at,omitempty"`
	Status          string           `json:"status"`
	SOPName         string           `json:"sop_name,omitempty"`
	AutoHandle      bool             `json:"auto_handle"`
	Channel         string           `json:"channel,omitempty"`
}

type FollowUpService struct {
	mu        sync.RWMutex
	reminders map[string]*Reminder
	journey   *CustomerJourneyService
	stats     *SalesEventStatsService
	store     repository.FollowUpReminderStore
}

func NewFollowUpService(journey *CustomerJourneyService) *FollowUpService {
	return &FollowUpService{
		reminders: make(map[string]*Reminder),
		journey:   journey,
	}
}

func NewFollowUpServiceWithStore(journey *CustomerJourneyService, store repository.FollowUpReminderStore) *FollowUpService {
	return &FollowUpService{
		reminders: make(map[string]*Reminder),
		journey:   journey,
		store:     store,
	}
}

func (s *FollowUpService) SetStats(ctx context.Context, svc *SalesEventStatsService) {
	s.stats = svc
}

func (s *FollowUpService) Schedule(ctx context.Context, customerID, ownerID string, rType ReminderType, dueIn time.Duration, opts *ScheduleOptions) (*Reminder, error) {
	if opts == nil {
		opts = &ScheduleOptions{}
	}
	r := &Reminder{
		ID:              generateReminderID(),
		CustomerID:      customerID,
		SourceAccountID: opts.SourceAccountID,
		ActionKey:       opts.ActionKey,
		OneID:           opts.OneID,
		OwnerID:         ownerID,
		Type:            rType,
		Priority:        opts.Priority,
		Title:           opts.Title,
		Description:     opts.Description,
		DueAt:           time.Now().Add(dueIn),
		CreatedAt:       time.Now(),
		Status:          "pending",
		SOPName:         opts.SOPName,
		AutoHandle:      opts.AutoHandle,
		Channel:         opts.Channel,
	}
	if r.Title == "" {
		r.Title = string(rType)
	}
	if r.Priority == 0 {
		r.Priority = PriorityNormal
	}
	if id, ok := tenant.FromContext(ctx); ok && id > 0 {
		r.TenantID = id
	}
	if s.store != nil {
		if err := s.store.Create(ctx, reminderToRow(r)); err != nil {
			return nil, fmt.Errorf("提醒持久化失败：%w", err)
		}
		return r, nil
	}
	s.mu.Lock()
	s.reminders[r.ID] = r
	s.mu.Unlock()
	return r, nil
}

type ScheduleOptions struct {
	SourceAccountID string
	ActionKey       string
	OneID           string
	Priority        ReminderPriority
	Title           string
	Description     string
	Note            string
	SOPName         string
	AutoHandle      bool
	Channel         string
}

var reminderCounter int64

func generateReminderID() string {
	return fmt.Sprintf("rem_%d_%d", time.Now().UnixNano(), atomic.AddInt64(&reminderCounter, 1))
}

func (s *FollowUpService) Complete(ctx context.Context, reminderID string) error {
	return s.CompleteWithResult(ctx, reminderID, FollowUpResultContacted, "")
}

type FollowUpResult string

const (
	FollowUpResultContacted  FollowUpResult = "contacted"
	FollowUpResultInterested FollowUpResult = "interested"
	FollowUpResultQuoted     FollowUpResult = "quoted"
	FollowUpResultConverted  FollowUpResult = "converted"
	FollowUpResultRejected   FollowUpResult = "rejected"
	FollowUpResultLost       FollowUpResult = "lost"
	FollowUpResultNoResponse FollowUpResult = "no_response"
)

var FollowUpResultInfo = map[FollowUpResult]struct {
	TargetStage JourneyStage
	Weight      int
	IsPositive  bool
}{
	FollowUpResultContacted:  {StageContact, 1, true},
	FollowUpResultInterested: {StageInterested, 3, true},
	FollowUpResultQuoted:     {StageQuoted, 5, true},
	FollowUpResultConverted:  {StageWon, 10, true},
	FollowUpResultRejected:   {StageLost, -2, false},
	FollowUpResultLost:       {StageLost, -5, false},
	FollowUpResultNoResponse: {StageSleeping, -1, false},
}

func (s *FollowUpService) fetchReminder(ctx context.Context, reminderID string) (*Reminder, error) {
	if s.store != nil {
		row, err := s.store.GetByID(ctx, reminderID)
		if err != nil {
			return nil, fmt.Errorf("提醒 %s 不存在", reminderID)
		}
		return rowToReminder(row), nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.reminders[reminderID]
	if !ok {
		return nil, fmt.Errorf("提醒 %s 不存在", reminderID)
	}
	if id, ok := tenant.FromContext(ctx); ok && id > 0 && r.TenantID != id {
		return nil, fmt.Errorf("提醒 %s 不存在", reminderID)
	}
	copy := *r
	return &copy, nil
}

func (s *FollowUpService) persistReminder(ctx context.Context, r *Reminder) error {
	if s.store != nil {
		return s.store.Update(ctx, reminderToRow(r))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if current := s.reminders[r.ID]; current == nil || current.Status != "pending" {
		return repository.ErrReminderProcessed
	}
	s.reminders[r.ID] = r
	return nil
}

func authorizeReminderOperator(r *Reminder, operatorID string, isAdmin bool) error {
	if isAdmin {
		return nil
	}
	if operatorID == "" || r.OwnerID != operatorID {
		return fmt.Errorf("%w：跟进提醒 %s 属于他人", ErrFollowUpForbidden, r.ID)
	}
	return nil
}

var ErrFollowUpForbidden = errors.New("无权操作该提醒")
var ErrFollowupProcessed = repository.ErrReminderProcessed

func (s *FollowUpService) Persistent() bool { return s != nil && s.store != nil }

func (s *FollowUpService) CompleteWithResult(ctx context.Context, reminderID string, result FollowUpResult, note string) error {
	return s.completeWithResult(ctx, reminderID, "", false, result, note)
}

func (s *FollowUpService) CompleteWithResultFor(ctx context.Context, reminderID, operatorID string, isAdmin bool, result FollowUpResult, note string) error {
	if operatorID == "" && !isAdmin {
		return ErrFollowUpForbidden
	}
	return s.completeWithResult(ctx, reminderID, operatorID, isAdmin, result, note)
}

func (s *FollowUpService) completeWithResult(ctx context.Context, reminderID, operatorID string, isAdmin bool, result FollowUpResult, note string) (err error) {
	withOperator := operatorID != "" || isAdmin
	r, err := s.fetchReminder(ctx, reminderID)
	if err != nil {
		return err
	}
	if withOperator {
		if err := authorizeReminderOperator(r, operatorID, isAdmin); err != nil {
			return err
		}
	}
	if r.Status != "pending" {
		return fmt.Errorf("提醒 %s 已处理", reminderID)
	}
	now := time.Now()
	r.CompletedAt = &now
	r.Status = "done"
	r.Description = r.Description + "\n[完成结果] " + string(result) + " | " + note
	if err := s.persistReminder(ctx, r); err != nil {
		return fmt.Errorf("提醒完成状态持久化失败：%w", err)
	}
	s.touchJourney(ctx, r, result, note)

	if s.stats != nil {
		s.stats.RecordFollowUp(ctx, FollowUpEvent{
			CustomerID: r.CustomerID,
			OwnerID:    r.OwnerID,
			Result:     string(result),
			OccurredAt: now,
		})
	}

	return nil
}

func (s *FollowUpService) touchJourney(ctx context.Context, reminder *Reminder, result FollowUpResult, note string) {
	if s == nil || s.journey == nil {
		return
	}
	s.journey.Touch(ctx, reminder.CustomerID, "followup")
	if info, ok := FollowUpResultInfo[result]; ok {
		_, _ = s.journey.Transition(ctx, reminder.CustomerID, info.TargetStage, "followup", reminder.OwnerID,
			"跟进完成自动推进: "+string(result)+" | "+note, map[string]any{
				"reminder_id": reminder.ID, "result": string(result), "note": note,
			})
	}
}

func (s *FollowUpService) Cancel(ctx context.Context, reminderID string) error {
	return s.cancel(ctx, reminderID, "", false)
}

func (s *FollowUpService) CancelFor(ctx context.Context, reminderID, operatorID string, isAdmin bool) error {
	if operatorID == "" && !isAdmin {
		return ErrFollowUpForbidden
	}
	return s.cancel(ctx, reminderID, operatorID, isAdmin)
}

func (s *FollowUpService) cancel(ctx context.Context, reminderID, operatorID string, isAdmin bool) error {
	withOperator := operatorID != "" || isAdmin
	r, err := s.fetchReminder(ctx, reminderID)
	if err != nil {
		return err
	}
	if withOperator {
		if err := authorizeReminderOperator(r, operatorID, isAdmin); err != nil {
			return err
		}
	}
	if r.Status != "pending" {
		return fmt.Errorf("提醒 %s 已处理", reminderID)
	}
	r.Status = "canceled"
	return s.persistReminder(ctx, r)
}

func (s *FollowUpService) ListPending(ctx context.Context, ownerID string, limit int) []*Reminder {
	reminders, err := s.ListPendingWithError(ctx, ownerID, limit)
	if err != nil {
		logger.Errorf("[followup] ListPending 读取失败 owner=%q: %v", ownerID, err)
	}
	return reminders
}

func (s *FollowUpService) ListPendingWithError(ctx context.Context, ownerID string, limit int) ([]*Reminder, error) {
	if s.store != nil {
		rows, err := s.store.ListPending(ctx, ownerID, limit)
		if err != nil {
			return nil, err
		}
		out := make([]*Reminder, 0, len(rows))
		for _, row := range rows {
			out = append(out, rowToReminder(row))
		}
		return out, nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	tenantID, hasTenant := tenant.FromContext(ctx)
	pending := make([]*Reminder, 0)
	for _, r := range s.reminders {
		if r.Status != "pending" {
			continue
		}
		if hasTenant && r.TenantID != tenantID {
			continue
		}
		if ownerID != "" && r.OwnerID != ownerID {
			continue
		}
		pending = append(pending, r)
	}
	sort.Slice(pending, func(i, j int) bool {
		if pending[i].Priority != pending[j].Priority {
			return pending[i].Priority > pending[j].Priority
		}
		return pending[i].DueAt.Before(pending[j].DueAt)
	})
	if limit > 0 && len(pending) > limit {
		pending = pending[:limit]
	}
	return pending, nil
}

func (s *FollowUpService) ListOverdue(ctx context.Context, ownerID string) []*Reminder {
	reminders, err := s.ListOverdueWithError(ctx, ownerID)
	if err != nil {
		logger.Errorf("[followup] ListOverdue 读取失败 owner=%q: %v", ownerID, err)
	}
	return reminders
}

func (s *FollowUpService) ListOverdueWithError(ctx context.Context, ownerID string) ([]*Reminder, error) {
	if s.store != nil {
		rows, err := s.store.ListOverdue(ctx, ownerID, time.Now())
		if err != nil {
			return nil, err
		}
		out := make([]*Reminder, 0, len(rows))
		for _, row := range rows {
			out = append(out, rowToReminder(row))
		}
		return out, nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	tenantID, hasTenant := tenant.FromContext(ctx)
	now := time.Now()
	overdue := make([]*Reminder, 0)
	for _, r := range s.reminders {
		if r.Status != "pending" {
			continue
		}
		if hasTenant && r.TenantID != tenantID {
			continue
		}
		if ownerID != "" && r.OwnerID != ownerID {
			continue
		}
		if r.DueAt.Before(now) {
			overdue = append(overdue, r)
		}
	}
	return overdue, nil
}

func (s *FollowUpService) GetDailyCalendar(ctx context.Context, ownerID string, date time.Time) []*Reminder {
	reminders, err := s.GetDailyCalendarWithError(ctx, ownerID, date)
	if err != nil {
		logger.Errorf("[followup] GetDailyCalendar 读取失败 owner=%q: %v", ownerID, err)
	}
	return reminders
}

func (s *FollowUpService) GetDailyCalendarWithError(ctx context.Context, ownerID string, date time.Time) ([]*Reminder, error) {
	dayStart := time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, date.Location())
	dayEnd := dayStart.AddDate(0, 0, 1)
	if s.store != nil {
		rows, err := s.store.ListRange(ctx, ownerID, dayStart, dayEnd)
		if err != nil {
			return nil, err
		}
		out := make([]*Reminder, 0, len(rows))
		for _, row := range rows {
			out = append(out, rowToReminder(row))
		}
		return out, nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	tenantID, hasTenant := tenant.FromContext(ctx)
	cal := make([]*Reminder, 0)
	for _, r := range s.reminders {
		if r.Status != "pending" {
			continue
		}
		if hasTenant && r.TenantID != tenantID {
			continue
		}
		if ownerID != "" && r.OwnerID != ownerID {
			continue
		}
		if !r.DueAt.Before(dayStart) && r.DueAt.Before(dayEnd) {
			cal = append(cal, r)
		}
	}
	sort.Slice(cal, func(i, j int) bool {
		return cal[i].DueAt.Before(cal[j].DueAt)
	})
	return cal, nil
}

func (s *FollowUpService) GetWeeklyCalendar(ctx context.Context, ownerID string, startOfWeek time.Time) map[string][]*Reminder {
	weekStart := time.Date(startOfWeek.Year(), startOfWeek.Month(), startOfWeek.Day(), 0, 0, 0, 0, startOfWeek.Location())
	result := make(map[string][]*Reminder)
	var all []*Reminder
	if s.store != nil {
		weekEnd := weekStart.AddDate(0, 0, 7)
		rows, err := s.store.ListRange(ctx, ownerID, weekStart, weekEnd)
		if err != nil {
			logger.Errorf("[followup] GetWeeklyCalendar 读取失败 owner=%q: %v", ownerID, err)
			rows = nil
		}
		all = make([]*Reminder, 0, len(rows))
		for _, row := range rows {
			all = append(all, rowToReminder(row))
		}
	} else {
		s.mu.RLock()
		tenantID, hasTenant := tenant.FromContext(ctx)
		for _, r := range s.reminders {
			if r.Status != "pending" {
				continue
			}
			if hasTenant && r.TenantID != tenantID {
				continue
			}
			if ownerID != "" && r.OwnerID != ownerID {
				continue
			}
			all = append(all, r)
		}
		s.mu.RUnlock()
	}
	for i := 0; i < 7; i++ {
		dayStart := weekStart.AddDate(0, 0, i)
		dayEnd := dayStart.Add(24 * time.Hour)
		key := dayStart.Format("2006-01-02")
		result[key] = []*Reminder{}
		for _, r := range all {
			if !r.DueAt.Before(dayStart) && r.DueAt.Before(dayEnd) {
				result[key] = append(result[key], r)
			}
		}
	}
	return result
}

func reminderToRow(r *Reminder) *model.FollowUpReminder {
	return &model.FollowUpReminder{
		TenantID: r.TenantID, ID: r.ID, CustomerID: r.CustomerID, OneID: r.OneID,
		SourceAccountID: r.SourceAccountID, PlanRecordID: r.PlanRecordID, ActionKey: r.ActionKey,
		OwnerID: r.OwnerID, Type: string(r.Type), Priority: int(r.Priority),
		Title: r.Title, Description: r.Description, DueAt: r.DueAt,
		CreatedAt: r.CreatedAt, CompletedAt: r.CompletedAt, Status: r.Status,
		SOPName: r.SOPName, AutoHandle: r.AutoHandle, Channel: r.Channel,
	}
}

func rowToReminder(row *model.FollowUpReminder) *Reminder {
	return &Reminder{
		TenantID: row.TenantID, ID: row.ID, CustomerID: row.CustomerID, OneID: row.OneID,
		SourceAccountID: row.SourceAccountID, PlanRecordID: row.PlanRecordID, ActionKey: row.ActionKey,
		OwnerID: row.OwnerID, Type: ReminderType(row.Type), Priority: ReminderPriority(row.Priority),
		Title: row.Title, Description: row.Description, DueAt: row.DueAt,
		CreatedAt: row.CreatedAt, CompletedAt: row.CompletedAt, Status: row.Status,
		SOPName: row.SOPName, AutoHandle: row.AutoHandle, Channel: row.Channel,
	}
}

func (s *FollowUpService) AutoScheduleByJourney(ctx context.Context, customerID, ownerID string) (*Reminder, error) {
	if s.journey == nil {
		return nil, fmt.Errorf("journey service not configured")
	}
	state := s.journey.GetState(ctx, customerID)
	meta := StageMetas[state.CurrentStage]
	if meta == nil || meta.DefaultFollowup == 0 {
		return nil, nil
	}
	rType := ReminderType(meta.RecommendedSOP)
	if rType == "" {
		rType = ReminderCustom
	}
	return s.Schedule(ctx, customerID, ownerID, rType, meta.DefaultFollowup, &ScheduleOptions{
		Title:       "阶段跟进: " + meta.Label,
		Description: meta.Description,
		Priority:    PriorityNormal,
		SOPName:     meta.RecommendedSOP,
		AutoHandle:  meta.AllowAIHandle,
	})
}

func (s *FollowUpService) ScheduleForStage(ctx context.Context, customerID, ownerID string, toStage JourneyStage) (*Reminder, error) {
	meta := StageMetas[toStage]
	if meta == nil || meta.DefaultFollowup == 0 {
		return nil, nil
	}
	var rType ReminderType
	switch toStage {
	case StageQuoted:
		rType = ReminderQuoteFollowup
	case StageWon:
		rType = ReminderAfterSaleCare
	case StageAfterSale:
		rType = ReminderRepurchase
	case StageRepurchase, StageSleeping:
		rType = ReminderReactivation
	default:
		rType = ReminderFirstContact
	}
	return s.Schedule(ctx, customerID, ownerID, rType, meta.DefaultFollowup, &ScheduleOptions{
		Title:       "跟进: " + meta.Label,
		Description: meta.Description,
		Priority:    PriorityNormal,
		SOPName:     meta.RecommendedSOP,
		AutoHandle:  meta.AllowAIHandle,
	})
}
