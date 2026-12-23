package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

type CRMAssistantReadOnlyExecutor struct {
	permission  *CustomerPermissionService
	crm360      *CRM360Service
	reminders   *repository.FollowUpReminderRepository
	supplyChain *SupplyChainAssistantToolset
}

func NewCRMAssistantReadOnlyExecutor() *CRMAssistantReadOnlyExecutor {
	return &CRMAssistantReadOnlyExecutor{
		permission: NewCustomerPermissionService(),
		crm360:     NewCRM360Service(),
		reminders:  repository.NewFollowUpReminderRepository(),
	}
}

func (e *CRMAssistantReadOnlyExecutor) SetSupplyChainAssistant(toolset *SupplyChainAssistantToolset) {
	if e != nil {
		e.supplyChain = toolset
	}
}

func crmAssistantScopeValid(ctx context.Context, scope CRMAssistantScope) bool {
	tid := tenant.WriteTenantID(ctx)
	return tid != 0 && !tenant.IsSystemScope(ctx) && tid == scope.TenantID && scope.EmployeeID != 0 && scope.UserID == scope.EmployeeID
}

func (e *CRMAssistantReadOnlyExecutor) scopedCustomers(ctx context.Context, scope CRMAssistantScope, call CRMAssistantToolCall, limit int) ([]*model.Customer, error) {
	filter := repository.CustomerScopeFilter{
		ExcludeMerged: true, Keyword: strings.TrimSpace(call.Ref),
		Page: 1, PageSize: limit,
	}
	if call.AccountID != "" {
		filter.SourceAccountIDs = []string{call.AccountID}
	}
	if call.Industry != "" {
		filter.Industries = []string{call.Industry}
	}
	base := e.permission.ToFilter(scope.CustomerDataScope, filter)
	if base.DenyAll {
		return []*model.Customer{}, nil
	}
	rows, _, err := e.permission.customers.ListScoped(ctx, base)
	if err != nil {
		return nil, err
	}
	out := make([]*model.Customer, 0, len(rows))
	for _, row := range rows {
		if !e.permission.CanAccess(scope.CustomerDataScope, row) {
			continue
		}
		if call.AccountID != "" && row.SourceAccountID != call.AccountID {
			continue
		}
		if call.Industry != "" && row.Industry != call.Industry {
			continue
		}
		out = append(out, row)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func crmAssistantEvidenceSnippet(values ...string) string {
	parts := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			parts = append(parts, value)
		}
	}
	return truncateCRMText(strings.Join(parts, " "), 200)
}

func (e *CRMAssistantReadOnlyExecutor) Execute(ctx context.Context, scope CRMAssistantScope, call CRMAssistantToolCall) ([]CRMAssistantEvidence, error) {
	if !crmAssistantScopeValid(ctx, scope) {
		return nil, ErrAssistantForbidden
	}
	if !crmAssistantReadOnlyTools[call.Name] {
		return nil, ErrAssistantToolDenied
	}
	if e == nil || e.permission == nil {
		return nil, errors.New("只读工具执行器未装配")
	}
	guard := crmAssistantScopeGuard{}
	if err := guard.AllowsAccount(ctx, scope, call.AccountID); err != nil {
		return nil, err
	}
	if err := guard.AllowsIndustry(ctx, scope, call.Industry); err != nil {
		return nil, err
	}
	if _, ok := supplyChainAssistantToolAliases[call.Name]; ok {
		if e.supplyChain == nil {
			return nil, ErrSupplyChainAssistantUnavailable
		}
		return e.supplyChain.Execute(ctx, scope, call)
	}
	switch call.Name {
	case "crm.query_customer":
		rows, err := e.scopedCustomers(ctx, scope, call, 20)
		if err != nil {
			return nil, err
		}
		out := make([]CRMAssistantEvidence, 0, len(rows))
		for _, row := range rows {
			out = append(out, CRMAssistantEvidence{
				Ref: "customer:" + row.ID, Source: "customers", AccountID: row.SourceAccountID,
				Snippet: crmAssistantEvidenceSnippet("客户", row.Name, "行业", row.Industry, "账号", row.SourceAccountID, "标签", row.Tags),
				Title:   row.Name, CustomerName: row.Name, CustomerID: row.ID,
			})
		}
		return out, nil
	case "crm.view_360":
		customerID := strings.TrimSpace(call.Ref)
		if customerID == "" {
			return []CRMAssistantEvidence{}, nil
		}
		customer, err := e.permission.GetByIDScoped(ctx, scope.CustomerDataScope, customerID)
		if err != nil || customer == nil {
			return nil, ErrAssistantForbidden
		}
		if call.AccountID != "" && customer.SourceAccountID != call.AccountID {
			return []CRMAssistantEvidence{}, nil
		}
		if call.Industry != "" && customer.Industry != call.Industry {
			return []CRMAssistantEvidence{}, nil
		}
		if e.crm360 == nil {
			return nil, errors.New("360 查询未装配")
		}
		view, err := e.crm360.View(ctx, scope.CustomerDataScope, customerID, CRM360ViewOptions{Section: "profile", Page: 1, PageSize: 1})
		if err != nil || view == nil {
			return nil, ErrAssistantForbidden
		}
		snippet := crmAssistantEvidenceSnippet("360客户", customer.Name, "行业", customer.Industry, "账号", customer.SourceAccountID, fmt.Sprintf("来源数 %d", len(view.Sources)))
		return []CRMAssistantEvidence{{
			Ref: "customer360:" + customer.ID, Source: "crm360", AccountID: customer.SourceAccountID, Snippet: snippet,
			Title: customer.Name, CustomerName: customer.Name, CustomerID: customer.ID,
		}}, nil
	case "crm.query_followup":
		customers, err := e.scopedCustomers(ctx, scope, CRMAssistantToolCall{AccountID: call.AccountID, Industry: call.Industry}, 200)
		if err != nil {
			return nil, err
		}
		if len(customers) == 0 {
			return []CRMAssistantEvidence{}, nil
		}
		byID := make(map[string]*model.Customer, len(customers))
		ids := make([]string, 0, len(customers))
		for _, customer := range customers {
			if call.Ref != "" && customer.ID != call.Ref && !strings.Contains(customer.Name, call.Ref) {
				continue
			}
			byID[customer.ID] = customer
			ids = append(ids, customer.ID)
		}
		if len(ids) == 0 {
			return []CRMAssistantEvidence{}, nil
		}
		reminders, err := e.reminders.ListByCustomerIDs(ctx, ids)
		if err != nil {
			return nil, err
		}
		operator := fmt.Sprint(scope.EmployeeID)
		out := make([]CRMAssistantEvidence, 0, len(reminders))
		for _, reminder := range reminders {
			if reminder == nil || reminder.TenantID != scope.TenantID || reminder.OwnerID != operator {
				continue
			}
			customer := byID[reminder.CustomerID]
			if customer == nil {
				continue
			}
			if call.Ref != "" && reminder.ID != call.Ref && reminder.CustomerID != call.Ref {
				continue
			}
			out = append(out, CRMAssistantEvidence{
				Ref: "followup:" + reminder.ID, Source: "follow_up_reminders", AccountID: customer.SourceAccountID,
				Snippet: crmAssistantEvidenceSnippet("任务", reminder.Title, "状态", reminder.Status, "负责人", reminder.OwnerID, "截止", reminder.DueAt.Format("2006-01-02")),
				Title:   reminder.Title, CustomerName: customer.Name, CustomerID: customer.ID, ItemState: reminder.Status,
			})
			if len(out) >= 20 {
				break
			}
		}
		return out, nil
	default:
		return nil, ErrAssistantToolDenied
	}
}

func truncateCRMText(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}
