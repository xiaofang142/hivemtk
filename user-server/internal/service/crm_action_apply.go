package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

var ErrCRMActionOwnerForbidden = errors.New("目标负责人无权处理该客户或不可用")

func resolveCRMActionCustomer(ctx context.Context, scope CustomerDataScope, customerID string) (*model.Customer, error) {
	if customerID == "" || tenant.WriteTenantID(ctx) == 0 || tenant.IsSystemScope(ctx) {
		return nil, ErrFollowupForbidden
	}
	permission := NewCustomerPermissionService()
	customer, err := permission.GetByIDScoped(ctx, scope, customerID)
	if err != nil || customer == nil {
		return nil, ErrFollowupForbidden
	}
	if !permission.AllowsWrite(scope, customer.SourceAccountID, customer.Industry, custOwnerID(0, customer)) {
		return nil, ErrFollowupForbidden
	}
	return customer, nil
}

func validateCRMActionOwner(ctx context.Context, actorID, ownerID uint, customer *model.Customer) error {
	if ownerID == 0 || customer == nil {
		return ErrCRMActionOwnerForbidden
	}
	owners, err := repository.FollowupOwners(ctx, ownerID)
	if err != nil || len(owners) != 1 {
		return ErrCRMActionOwnerForbidden
	}
	if ownerID == actorID {
		return nil
	}
	permission := NewCustomerPermissionService()
	ownerScope, err := permission.Resolve(ctx, ownerID)
	if err != nil {
		return ErrCRMActionOwnerForbidden
	}
	visible, err := permission.GetByIDScoped(ctx, ownerScope, customer.ID)
	if err != nil || visible == nil {
		return ErrCRMActionOwnerForbidden
	}
	if !permission.AllowsWrite(ownerScope, visible.SourceAccountID, visible.Industry, custOwnerID(0, visible)) {
		return ErrCRMActionOwnerForbidden
	}
	return nil
}

func applyCRMFollowupAction(ctx context.Context, scope CustomerDataScope, actorID uint, customerID string, ownerID uint, title, content string, due time.Time, actionKey string) (map[string]any, error) {
	now := time.Now()
	if due.IsZero() || due.Before(now) {
		return nil, fmt.Errorf("%w: 截止时间无效或已过期", ErrAssistantVersionConflict)
	}
	if strings.TrimSpace(actionKey) == "" {
		return nil, ErrAssistantForbidden
	}
	customer, err := resolveCRMActionCustomer(ctx, scope, customerID)
	if err != nil {
		return nil, err
	}
	if ownerID == 0 {
		ownerID = actorID
	}
	if err := validateCRMActionOwner(ctx, actorID, ownerID, customer); err != nil {
		return nil, err
	}
	title = strings.TrimSpace(title)
	if title == "" {
		title = "AI跟进建议"
	}
	content = strings.TrimSpace(content)
	if content == "" {
		content = "来自已确认的客户行动清单"
	}
	runtime := NewFollowUpServiceWithStore(nil, repository.NewFollowUpReminderRepository())
	records := NewFollowupRecordService(runtime)
	reminder, err := records.ScheduleScopedAction(ctx, scope, customer.ID, customer.SourceAccountID, ownerID, title, due, actionKey)
	if err != nil {
		return nil, fmt.Errorf("写回跟进任务失败: %w", err)
	}
	return map[string]any{
		"applied": true, "type": "followup_suggestion", "customer_id": customer.ID,
		"reminder_id": reminder.ID, "owner_id": ownerID, "title": reminder.Title,
		"due_at": reminder.DueAt.UTC().Format(time.RFC3339), "action_key": actionKey,
	}, nil
}
