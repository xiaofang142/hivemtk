package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

type crmOperationOutcome struct {
	Success     *bool    `json:"success"`
	Summary     string   `json:"summary"`
	AllAccounts bool     `json:"all_accounts"`
	AccountIDs  []string `json:"account_ids,omitempty"`
}

func RecordCRMAction(ctx context.Context, scope CustomerDataScope, action, resource, resourceID string, success bool, summary string) {
	tid := tenant.WriteTenantID(ctx)
	actor := OperatorFromContext(ctx)
	if actor.UserID == 0 {
		actor.UserID = scope.UserID
		actor.Username = scope.OperatorName
	}
	if tid == 0 || actor.UserID == 0 {
		return
	}
	if strings.TrimSpace(actor.Username) == "" {
		actor.Username = fmt.Sprintf("user-%d", actor.UserID)
	}
	encoded, err := json.Marshal(crmOperationOutcome{Success: &success, Summary: summary, AllAccounts: scope.AllAccounts, AccountIDs: scope.AccountIDs})
	if err != nil {
		return
	}
	entry := &model.OperationLog{TenantID: tid, UserID: actor.UserID, Username: actor.Username, Action: action, Module: "crm", Resource: resource, ResourceID: resourceID, Detail: string(encoded)}
	if err := repository.NewOperationLogRepository().Create(ctx, entry); err != nil {
		logger.Errorf("CRM audit failed, tenant=%d actor=%d action=%s resource=%s: %v", tid, actor.UserID, action, resource, err)
	}
}

func crmOperationDetail(log *model.OperationLog) string {
	if log.Module != "crm" {
		return ""
	}
	var outcome crmOperationOutcome
	if json.Unmarshal([]byte(log.Detail), &outcome) != nil || outcome.Success == nil {
		return ""
	}
	encoded, err := json.Marshal(outcome)
	if err != nil {
		return ""
	}
	return string(encoded)
}
