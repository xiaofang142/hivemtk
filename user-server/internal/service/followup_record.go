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

var ErrFollowupForbidden = ErrCRMCustomerForbidden
var ErrFollowupInvalid = errors.New("跟进参数无效")

type FollowupRecordService struct {
	repo       repository.FollowupRecordRepository
	permission *CustomerPermissionService
	companies  repository.CompanyRepository
	contacts   repository.ContactRepository
	reminders  repository.FollowUpReminderStore
	runtime    *FollowUpService
}

func NewFollowupRecordService(runtimes ...*FollowUpService) *FollowupRecordService {
	s := &FollowupRecordService{repo: repository.NewFollowupRecordRepository(), permission: NewCustomerPermissionService(), companies: repository.NewCompanyRepository(), contacts: repository.NewContactRepository(), reminders: repository.NewFollowUpReminderRepository()}
	if len(runtimes) > 0 && runtimes[0].Persistent() {
		s.runtime = runtimes[0]
		s.reminders = s.runtime.store
	}
	return s
}

func (s *FollowupRecordService) Scope(ctx context.Context, userID uint) CustomerDataScope {
	scope, err := s.permission.Resolve(ctx, userID)
	if err != nil {
		return CustomerDataScope{UserID: userID, RestrictedAccounts: true}
	}
	return scope
}

type followupOrigins struct {
	all     []model.Customer
	visible []model.Customer
}

func validFollowupScope(ctx context.Context, scope CustomerDataScope) bool {
	_, bound := tenant.FromContext(ctx)
	return bound && !tenant.IsSystemScope(ctx) && scope.UserID != 0 && (scope.AllAccounts || scope.RestrictedAccounts || len(scope.AccountRules) > 0)
}

func (s *FollowupRecordService) origins(ctx context.Context, scope CustomerDataScope, id string, write bool) (followupOrigins, error) {
	var result followupOrigins
	if !validFollowupScope(ctx, scope) || id == "" {
		return result, ErrFollowupForbidden
	}
	customer, err := repository.FollowupCustomer(ctx, id)
	if err != nil {
		return result, err
	}
	if customer == nil || customer.MergedIntoID != "" {
		return result, ErrFollowupForbidden
	}
	result.all, err = repository.CRMCustomerOrigins(ctx, customer)
	if err != nil {
		return result, err
	}
	for _, origin := range result.all {
		if !s.permission.CanAccess(scope, &origin) {
			continue
		}
		var owner uint
		if origin.OwnerUserID != nil {
			owner = *origin.OwnerUserID
		}
		if write && !s.permission.AllowsWrite(scope, origin.SourceAccountID, origin.Industry, owner) {
			continue
		}
		result.visible = append(result.visible, origin)
	}
	return result, nil
}

func (origins followupOrigins) match(account string) (*model.Customer, bool) {
	if account == "" && len(origins.all) != 1 {
		return nil, false
	}
	for _, origin := range origins.visible {
		if account == "" || account == origin.SourceAccountID {
			return &origin, true
		}
	}
	return nil, false
}

func (origins followupOrigins) accounts() []string {
	accounts := []string{}
	for _, origin := range origins.visible {
		if origin.SourceAccountID == "" && len(origins.all) > 1 {
			continue
		}
		if !containsCRMString(accounts, origin.SourceAccountID) {
			accounts = append(accounts, origin.SourceAccountID)
		}
	}
	return accounts
}

func followupOwnerAllowed(scope CustomerDataScope, owner uint) bool {
	return (!scope.OnlyOwned || scope.UserID == owner) && (scope.OwnerUserID == 0 || scope.OwnerUserID == owner)
}

func normalizeOpportunity(record *model.FollowupRecord) error {
	record.OpportunityRef = strings.TrimSpace(record.OpportunityRef)
	if record.OpportunityID != nil {
		legacy := strconv.FormatInt(*record.OpportunityID, 10)
		if *record.OpportunityID <= 0 || record.OpportunityRef != "" && legacy != record.OpportunityRef {
			return ErrFollowupInvalid
		}
		record.OpportunityRef = legacy
	} else if id, err := strconv.ParseInt(record.OpportunityRef, 10, 64); err == nil && id > 0 && strconv.FormatInt(id, 10) == record.OpportunityRef {
		record.OpportunityID = &id
	}
	return nil
}

func projectFollowup(record *model.FollowupRecord, origins followupOrigins) bool {
	origin, visible := origins.match(record.SourceAccountID)
	if !visible {
		return false
	}
	record.SourceAccountID = origin.SourceAccountID
	if record.OpportunityRef == "" && record.OpportunityID != nil {
		record.OpportunityRef = strconv.FormatInt(*record.OpportunityID, 10)
	}
	return true
}

func (s *FollowupRecordService) ListScoped(ctx context.Context, scope CustomerDataScope, customerID, reminderID string, ownerID uint, page, pageSize int) ([]model.FollowupRecord, int64, error) {
	if !validFollowupScope(ctx, scope) {
		return nil, 0, ErrFollowupForbidden
	}
	if ownerID == 0 {
		ownerID = scope.OwnerUserID
		if scope.OnlyOwned {
			ownerID = scope.UserID
		}
	}
	if !followupOwnerAllowed(scope, ownerID) || !scope.AllAccounts && scope.RestrictedAccounts && len(scope.AccountIDs) == 0 {
		return []model.FollowupRecord{}, 0, nil
	}
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = repository.FollowupRecordDefaultPageSize
	}
	pageSize = min(pageSize, repository.FollowupRecordMaxPageSize)
	if customerID != "" {
		origins, err := s.origins(ctx, scope, customerID, false)
		if err != nil {
			return nil, 0, err
		}
		accounts := origins.accounts()
		if len(accounts) == 0 {
			return []model.FollowupRecord{}, 0, nil
		}
		if len(origins.all) == 1 {
			accounts = append(accounts, "")
		}
		rows, total, err := s.repo.ListAccounts(ctx, customerID, reminderID, ownerID, accounts, page, pageSize)
		for i := range rows {
			projectFollowup(&rows[i], origins)
		}
		return rows, total, err
	}
	var visible int64
	result := []model.FollowupRecord{}
	cache := make(map[string]followupOrigins)
	for batch := 1; ; batch++ {
		rows, total, err := s.repo.List(ctx, "", reminderID, ownerID, batch, repository.FollowupRecordMaxPageSize)
		if err != nil {
			return nil, 0, err
		}
		for _, record := range rows {
			origins, exists := cache[record.CustomerID]
			if !exists {
				origins, err = s.origins(ctx, scope, record.CustomerID, false)
				if err != nil && !errors.Is(err, ErrFollowupForbidden) {
					return nil, 0, err
				}
				cache[record.CustomerID] = origins
			}
			if !projectFollowup(&record, origins) {
				continue
			}
			if visible/int64(pageSize) == int64(page-1) {
				result = append(result, record)
			}
			visible++
		}
		if len(rows) < repository.FollowupRecordMaxPageSize || int64(batch)*repository.FollowupRecordMaxPageSize >= total {
			break
		}
	}
	return result, visible, nil
}

func (s *FollowupRecordService) GetScoped(ctx context.Context, scope CustomerDataScope, recordID string) (*model.FollowupRecord, error) {
	if !validFollowupScope(ctx, scope) {
		return nil, ErrFollowupForbidden
	}
	record, err := s.repo.GetByRecordID(ctx, recordID)
	if err != nil {
		return nil, err
	}
	origins, err := s.origins(ctx, scope, record.CustomerID, false)
	if err != nil {
		return nil, err
	}
	if !followupOwnerAllowed(scope, record.OwnerID) || !projectFollowup(record, origins) {
		return nil, ErrFollowupForbidden
	}
	return record, nil
}

func (s *FollowupRecordService) CreateScoped(ctx context.Context, scope CustomerDataScope, record *model.FollowupRecord) error {
	if record == nil || strings.TrimSpace(record.Content) == "" {
		return ErrFollowupInvalid
	}
	record.ID, record.RecordID, record.CreatedBy, record.UpdatedBy = 0, fmt.Sprintf("fr_%d", time.Now().UnixNano()), &scope.UserID, nil
	record.CreatedAt, record.UpdatedAt, record.DeletedAt = time.Time{}, time.Time{}, nil
	record.ReminderID = strings.TrimSpace(record.ReminderID)
	var completed *Reminder
	err := repository.NewCustomerRepository().WithTransaction(ctx, func(tx context.Context) error {
		if err := s.validateRecord(tx, scope, record); err != nil {
			return err
		}
		if record.ReminderID != "" {
			plan, err := s.authorizedPlan(tx, scope, record.ReminderID)
			if err != nil {
				return err
			}
			if plan.CustomerID != record.CustomerID || plan.SourceAccountID != record.SourceAccountID || plan.OwnerID != fmt.Sprint(record.OwnerID) {
				return ErrFollowupForbidden
			}
			completed = rowToReminder(plan)
			now := time.Now()
			plan.Status, plan.CompletedAt = "done", &now
			plan.Description += "\n[完成结果] " + record.Result + " | " + record.Content
			if err := s.reminders.Update(tx, plan); err != nil {
				return err
			}
		}
		if err := s.repo.Create(tx, record); err != nil {
			return err
		}
		if record.NextFollowupAt != nil {
			if _, err := s.createPlan(tx, record); err != nil {
				return err
			}
		}
		if s.runtime != nil {
			result := FollowUpResult(record.Result)
			if _, ok := FollowUpResultInfo[result]; !ok {
				result = FollowUpResultContacted
			}
			channel := []rune(record.Channel)
			return repository.CreateFollowupEvent(tx, &model.SalesEvent{
				EventType: model.SalesEventTypeFollowUp, CustomerID: record.CustomerID, OwnerID: fmt.Sprint(record.OwnerID),
				OpportunityID: record.OpportunityRef, Channel: string(channel[:min(len(channel), 30)]), Result: string(result), OccurredAt: record.CreatedAt,
			})
		}
		return nil
	})
	if err == nil && completed != nil {
		s.runtime.touchJourney(ctx, completed, FollowUpResult(record.Result), record.Content)
	}
	return err
}

func (s *FollowupRecordService) UpdateScoped(ctx context.Context, scope CustomerDataScope, record *model.FollowupRecord) error {
	if record == nil || record.RecordID == "" {
		return ErrFollowupInvalid
	}
	return repository.NewCustomerRepository().WithTransaction(ctx, func(tx context.Context) error {
		old, err := s.GetScoped(tx, scope, record.RecordID)
		if err != nil {
			return err
		}
		if record.CustomerID != "" && record.CustomerID != old.CustomerID || record.SourceAccountID != "" && record.SourceAccountID != old.SourceAccountID || record.ReminderID != "" && record.ReminderID != old.ReminderID || record.OwnerID != 0 && record.OwnerID != old.OwnerID {
			return ErrFollowupForbidden
		}
		record.ID, record.TenantID, record.CreatedBy, record.CreatedAt, record.UpdatedBy = old.ID, old.TenantID, old.CreatedBy, old.CreatedAt, &scope.UserID
		record.CustomerID, record.SourceAccountID, record.ReminderID, record.OwnerID = old.CustomerID, old.SourceAccountID, old.ReminderID, old.OwnerID
		if record.Content == "" {
			record.Content = old.Content
		}
		if record.FollowupType == "" {
			record.FollowupType = old.FollowupType
		}
		if record.EvidenceJSON == "" {
			record.EvidenceJSON = old.EvidenceJSON
		}
		if record.CompanyID == nil {
			record.CompanyID = old.CompanyID
		}
		if record.ContactID == nil {
			record.ContactID = old.ContactID
		}
		if record.OpportunityID == nil && record.OpportunityRef == "" {
			record.OpportunityID, record.OpportunityRef = old.OpportunityID, old.OpportunityRef
		}
		if record.NextFollowupAt == nil {
			record.NextFollowupAt = old.NextFollowupAt
		}
		if record.Source == "" {
			record.Source = old.Source
		}
		if record.SourceRef == "" {
			record.SourceRef = old.SourceRef
		}
		if record.Channel == "" {
			record.Channel = old.Channel
		}
		if record.Result == "" {
			record.Result = old.Result
		}
		if record.NextAction == "" {
			record.NextAction = old.NextAction
		}
		if err := s.validateRecord(tx, scope, record); err != nil {
			return err
		}
		if record.NextFollowupAt != nil && (old.NextFollowupAt == nil || !record.NextFollowupAt.Equal(*old.NextFollowupAt) || record.NextAction != old.NextAction) {
			plans, err := repository.FollowupPlans(tx, old.CustomerID, old.RecordID)
			if err != nil {
				return err
			}
			if len(plans) == 0 {
				if _, err := s.createPlan(tx, record); err != nil {
					return err
				}
			} else {
				plan, err := s.authorizedPlan(tx, scope, plans[0].ID)
				if err != nil {
					return err
				}
				plan.DueAt, plan.Description = *record.NextFollowupAt, record.NextAction
				if err := s.reminders.Update(tx, plan); err != nil {
					return err
				}
			}
		}
		return s.repo.Update(tx, record)
	})
}
