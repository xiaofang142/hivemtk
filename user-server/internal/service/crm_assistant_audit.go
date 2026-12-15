package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

type CRMAssistantOperationAudit struct {
	logs repository.OperationLogRepository
}

func NewCRMAssistantOperationAudit() *CRMAssistantOperationAudit {
	return &CRMAssistantOperationAudit{logs: repository.NewOperationLogRepository()}
}

func crmAssistantAuditOperator(scope CRMAssistantScope) string {
	if strings.TrimSpace(scope.OperatorName) != "" {
		return truncateCRMText(strings.TrimSpace(scope.OperatorName), 50)
	}
	return fmt.Sprintf("user-%d", scope.EmployeeID)
}

func (a *CRMAssistantOperationAudit) write(ctx context.Context, scope CRMAssistantScope, action, resource, resourceID string, detail map[string]any) {
	if a == nil || a.logs == nil || scope.TenantID == 0 || scope.EmployeeID == 0 {
		return
	}
	detail["session_id"] = scope.SessionID
	detail["operator_id"] = scope.EmployeeID
	detail["tenant_id"] = scope.TenantID
	encoded, err := json.Marshal(detail)
	if err != nil {
		return
	}
	entry := &model.OperationLog{
		TenantID: scope.TenantID, UserID: scope.EmployeeID, Username: crmAssistantAuditOperator(scope),
		Action: action, Module: "crm_assistant", Resource: resource, ResourceID: resourceID,
		Detail: string(encoded),
	}
	if err := a.logs.Create(ctx, entry); err != nil {
		logger.Errorf("CRM assistant audit failed, tenant=%d actor=%d action=%s resource=%s: %v", scope.TenantID, scope.EmployeeID, action, resource, err)
	}
}

func (a *CRMAssistantOperationAudit) RecordToolCall(ctx context.Context, scope CRMAssistantScope, record CRMAssistantToolRecord) {
	a.write(ctx, scope, "assistant_tool_call", "tool_call", scope.SessionID, map[string]any{
		"name": record.Name, "allowed": record.Allowed, "reason": truncateCRMText(record.Reason, 200),
		"evidence_refs": []string{record.EvidenceRef},
	})
}

func (a *CRMAssistantOperationAudit) RecordAnswer(ctx context.Context, scope CRMAssistantScope, answer *CRMAssistantAnswer) {
	if answer == nil {
		return
	}
	refs := make([]string, 0, len(answer.Evidence))
	for _, evidence := range answer.Evidence {
		refs = append(refs, evidence.Ref)
	}
	allowed, denied := 0, 0
	for _, call := range answer.ToolCalls {
		if call.Allowed {
			allowed++
		} else {
			denied++
		}
	}
	a.write(ctx, scope, "assistant_answer", "answer", scope.SessionID, map[string]any{
		"status": answer.Status, "evidence_refs": refs, "evidence_count": len(refs),
		"tool_calls_allowed": allowed, "tool_calls_denied": denied,
		"answer_excerpt": truncateCRMText(strings.TrimSpace(answer.Text), 500),
	})
}

func (a *CRMAssistantOperationAudit) RecordAction(ctx context.Context, scope CRMAssistantScope, requestID, action string, success bool, detail map[string]any) {
	if detail == nil {
		detail = map[string]any{}
	}
	detail["request_id"] = requestID
	detail["action"] = action
	detail["success"] = success
	a.write(ctx, scope, "assistant_action_"+action, "assistant_action", requestID, detail)
}
