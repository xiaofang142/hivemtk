package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

func (s *FollowupRecordService) createPlan(ctx context.Context, record *model.FollowupRecord) (*Reminder, error) {
	if record.NextFollowupAt == nil || record.NextFollowupAt.IsZero() {
		return nil, ErrFollowupInvalid
	}
	title := strings.TrimSpace(record.NextAction)
	if title == "" {
		title = "客户回访"
	}
	if runes := []rune(title); len(runes) > 200 {
		title = string(runes[:200])
	}
	plan := &model.FollowUpReminder{
		ID: generateReminderID(), CustomerID: record.CustomerID, SourceAccountID: record.SourceAccountID,
		OwnerID: fmt.Sprint(record.OwnerID), PlanRecordID: record.RecordID, Type: string(ReminderCustom),
		Title: title, Description: record.NextAction, DueAt: *record.NextFollowupAt, Status: "pending", Channel: record.Channel,
	}
	if err := s.reminders.Create(ctx, plan); err != nil {
		return nil, err
	}
	return rowToReminder(plan), nil
}

func (s *FollowupRecordService) ScheduleScoped(ctx context.Context, scope CustomerDataScope, customerID, account string, owner uint, title string, due time.Time) (*Reminder, error) {
	if due.IsZero() || strings.TrimSpace(title) == "" {
		return nil, ErrFollowupInvalid
	}
	var plan *Reminder
	err := repository.NewCustomerRepository().WithTransaction(ctx, func(tx context.Context) error {
		record := &model.FollowupRecord{CustomerID: customerID, OwnerID: owner, SourceAccountID: account, NextAction: title, NextFollowupAt: &due}
		if err := s.validateRecord(tx, scope, record); err != nil {
			return err
		}
		var err error
		plan, err = s.createPlan(tx, record)
		return err
	})
	return plan, err
}

func followupAdmin(scope CustomerDataScope, owners []model.SystemUser) bool {
	if !scope.AllAccounts || scope.UserID == 0 {
		return false
	}
	for _, owner := range owners {
		if owner.ID == scope.UserID {
			return owner.Role == model.SystemUserRoleAdmin || owner.Role == "super_admin"
		}
	}
	return false
}

func canManageOtherFollowups(ctx context.Context, scope CustomerDataScope) (bool, error) {
	if !scope.AllAccounts || scope.UserID == 0 {
		return false, nil
	}
	owners, err := repository.FollowupOwners(ctx, scope.UserID)
	return followupAdmin(scope, owners), err
}

func (s *FollowupRecordService) authorizedPlan(ctx context.Context, scope CustomerDataScope, id string) (*model.FollowUpReminder, error) {
	if !validFollowupScope(ctx, scope) {
		return nil, ErrFollowupForbidden
	}
	plan, err := s.reminders.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if plan == nil || plan.TenantID != tenant.WriteTenantID(ctx) {
		return nil, ErrFollowupForbidden
	}
	if plan.OwnerID != fmt.Sprint(scope.UserID) {
		admin, err := canManageOtherFollowups(ctx, scope)
		if err != nil {
			return nil, err
		}
		if !admin {
			return nil, ErrFollowupForbidden
		}
	}
	origins, err := s.origins(ctx, scope, plan.CustomerID, true)
	if err != nil {
		return nil, err
	}
	origin, allowed := origins.match(plan.SourceAccountID)
	if !allowed {
		return nil, ErrFollowupForbidden
	}
	plan.SourceAccountID = origin.SourceAccountID
	if plan.Status != "pending" {
		return nil, ErrFollowupProcessed
	}
	return plan, nil
}

func (s *FollowupRecordService) RescheduleScoped(ctx context.Context, scope CustomerDataScope, reminderID string, due time.Time) error {
	if due.IsZero() {
		return ErrFollowupInvalid
	}
	return s.changePlan(ctx, scope, reminderID, &due)
}

func (s *FollowupRecordService) CancelScoped(ctx context.Context, scope CustomerDataScope, reminderID string) error {
	return s.changePlan(ctx, scope, reminderID, nil)
}

func (s *FollowupRecordService) changePlan(ctx context.Context, scope CustomerDataScope, id string, due *time.Time) error {
	return repository.NewCustomerRepository().WithTransaction(ctx, func(tx context.Context) error {
		plan, err := s.authorizedPlan(tx, scope, id)
		if err != nil {
			return err
		}
		if plan.PlanRecordID != "" {
			if err := repository.SetFollowupPlanDate(tx, plan, due); err != nil {
				return err
			}
		}
		if due == nil {
			plan.Status = "canceled"
		} else {
			plan.DueAt = *due
		}
		return s.reminders.Update(tx, plan)
	})
}

func (s *FollowupRecordService) CompleteScoped(ctx context.Context, scope CustomerDataScope, reminderID string, result FollowUpResult, note string) error {
	if _, valid := FollowUpResultInfo[result]; !valid {
		return ErrFollowupInvalid
	}
	plan, err := s.authorizedPlan(ctx, scope, reminderID)
	if err != nil {
		return err
	}
	owner, err := strconv.ParseUint(plan.OwnerID, 10, strconv.IntSize)
	if err != nil || owner == 0 {
		return ErrFollowupForbidden
	}
	if strings.TrimSpace(note) == "" {
		note = plan.Title
	}
	if strings.TrimSpace(note) == "" {
		note = string(result)
	}
	return s.CreateScoped(ctx, scope, &model.FollowupRecord{CustomerID: plan.CustomerID, OwnerID: uint(owner), SourceAccountID: plan.SourceAccountID,
		Content: note, Result: string(result), Channel: plan.Channel, Source: "reminder", SourceRef: reminderID, ReminderID: reminderID})
}

func (s *FollowupRecordService) VisiblePlans(ctx context.Context, scope CustomerDataScope, plans []*Reminder) ([]*Reminder, error) {
	if !validFollowupScope(ctx, scope) {
		return nil, ErrFollowupForbidden
	}
	visible := make([]*Reminder, 0, len(plans))
	cache := make(map[string]followupOrigins)
	operator := fmt.Sprint(scope.UserID)
	var checked, admin bool
	for _, plan := range plans {
		if plan == nil || plan.TenantID != tenant.WriteTenantID(ctx) {
			continue
		}
		if plan.OwnerID != operator {
			if !checked {
				var err error
				admin, err = canManageOtherFollowups(ctx, scope)
				if err != nil {
					return nil, err
				}
				checked = true
			}
			if !admin {
				continue
			}
		}
		origins, found := cache[plan.CustomerID]
		if !found {
			var err error
			origins, err = s.origins(ctx, scope, plan.CustomerID, false)
			if err != nil && !errors.Is(err, ErrFollowupForbidden) {
				return nil, err
			}
			cache[plan.CustomerID] = origins
		}
		if origin, ok := origins.match(plan.SourceAccountID); ok {
			plan.SourceAccountID = origin.SourceAccountID
			visible = append(visible, plan)
		}
	}
	return visible, nil
}

func (s *FollowupRecordService) ScheduleScopedAction(ctx context.Context, scope CustomerDataScope, customerID, account string, owner uint, title string, due time.Time, actionKey string) (*Reminder, error) {
	if due.IsZero() || strings.TrimSpace(title) == "" || strings.TrimSpace(actionKey) == "" {
		return nil, ErrFollowupInvalid
	}
	var plan *Reminder
	err := repository.NewCustomerRepository().WithTransaction(ctx, func(tx context.Context) error {
		if reader, ok := s.reminders.(interface {
			GetByActionKey(context.Context, string) (*model.FollowUpReminder, error)
		}); ok {
			existing, err := reader.GetByActionKey(tx, actionKey)
			if err != nil {
				return err
			}
			if existing != nil {
				if existing.CustomerID != customerID || existing.OwnerID != fmt.Sprint(owner) {
					return ErrFollowupForbidden
				}
				plan = rowToReminder(existing)
				return nil
			}
		}
		record := &model.FollowupRecord{CustomerID: customerID, OwnerID: owner, SourceAccountID: account, NextAction: title, NextFollowupAt: &due}
		if err := s.validateRecord(tx, scope, record); err != nil {
			return err
		}
		planRow := &model.FollowUpReminder{
			ID: generateReminderID(), CustomerID: customerID, SourceAccountID: record.SourceAccountID,
			OwnerID: fmt.Sprint(owner), Type: string(ReminderCustom), Title: truncateCRMText(title, 200),
			Description: title, DueAt: due, Status: "pending", ActionKey: actionKey,
		}
		if err := s.reminders.Create(tx, planRow); err != nil {
			return err
		}
		plan = rowToReminder(planRow)
		return nil
	})
	return plan, err
}
