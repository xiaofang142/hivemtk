package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

var (
	ErrAssistantActionInvalid    = errors.New("行动清单参数无效")
	ErrAssistantActionExpired    = errors.New("行动草稿已过期")
	ErrAssistantActionNoEvidence = errors.New("行动清单缺少证据引用")
)

type CRMAssistantActionConfirmInput struct {
	RequestID    string    `json:"request_id"`
	SessionID    string    `json:"session_id"`
	BusinessType string    `json:"business_type"`
	CustomerID   string    `json:"customer_id"`
	OwnerID      uint      `json:"owner_id"`
	Title        string    `json:"title"`
	Content      string    `json:"content"`
	DueAt        time.Time `json:"due_at"`
	Evidence     []string  `json:"evidence"`
	ReviewNote   string    `json:"review_note"`
}

type CRMAssistantActionResult struct {
	RequestID  string    `json:"request_id"`
	DraftID    string    `json:"draft_id"`
	Status     string    `json:"status"`
	Applied    bool      `json:"applied"`
	Replay     bool      `json:"replay,omitempty"`
	ReminderID string    `json:"reminder_id"`
	CustomerID string    `json:"customer_id"`
	OwnerID    uint      `json:"owner_id"`
	DueAt      time.Time `json:"due_at"`
	ActionKey  string    `json:"action_key"`
}

type CRMAssistantActionService struct {
	guard      CRMAssistantScopeGuard
	permission *CustomerPermissionService
	drafts     *AIInsightDraftService
	audit      *CRMAssistantOperationAudit
	now        func() time.Time
	ttl        time.Duration
}

func NewCRMAssistantActionService() *CRMAssistantActionService {
	return &CRMAssistantActionService{
		guard:      crmAssistantScopeGuard{},
		permission: NewCustomerPermissionService(),
		drafts:     NewAIInsightDraftService(),
		audit:      NewCRMAssistantOperationAudit(),
		now:        time.Now,
		ttl:        24 * time.Hour,
	}
}

func (s *CRMAssistantActionService) SetNow(fn func() time.Time) {
	if fn != nil {
		s.now = fn
	}
}

func (s *CRMAssistantActionService) currentTime() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

func crmAssistantActionDraftID(scope CRMAssistantScope, requestID string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d|%d|%s", scope.TenantID, scope.EmployeeID, requestID)))
	return "crmact_" + hex.EncodeToString(sum[:])[:24]
}

func normalizeAssistantEvidence(values []string) []string {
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
	return out
}

func (s *CRMAssistantActionService) fail(ctx context.Context, scope CRMAssistantScope, requestID, action string, err error, detail map[string]any) (*CRMAssistantActionResult, error) {
	if detail == nil {
		detail = map[string]any{}
	}
	if err != nil {
		detail["reason"] = truncateCRMText(err.Error(), 200)
	}
	if s.audit != nil {
		s.audit.RecordAction(ctx, scope, requestID, action, false, detail)
	}
	return nil, err
}

func (s *CRMAssistantActionService) Confirm(ctx context.Context, scope CRMAssistantScope, input CRMAssistantActionConfirmInput) (*CRMAssistantActionResult, error) {
	if s == nil || s.guard == nil {
		return nil, ErrAssistantForbidden
	}
	if err := s.guard.OwnsSession(ctx, scope); err != nil {
		return nil, err
	}
	if tenant.WriteTenantID(ctx) != scope.TenantID || tenant.IsSystemScope(ctx) {
		return nil, ErrAssistantForbidden
	}
	requestID := strings.TrimSpace(input.RequestID)
	if requestID == "" || len(requestID) > 128 {
		return s.fail(ctx, scope, requestID, "confirm", ErrAssistantActionInvalid, nil)
	}
	businessType := strings.ToLower(strings.TrimSpace(input.BusinessType))
	if businessType == "" {
		businessType = "followup"
	}
	if businessType != "followup" {
		return s.fail(ctx, scope, requestID, "confirm", errors.New("不支持的行动业务类型"), map[string]any{"business_type": businessType})
	}
	evidence := normalizeAssistantEvidence(input.Evidence)
	if len(evidence) == 0 {
		return s.fail(ctx, scope, requestID, "confirm", ErrAssistantActionNoEvidence, nil)
	}
	customerID := strings.TrimSpace(input.CustomerID)
	if customerID == "" {
		return s.fail(ctx, scope, requestID, "confirm", ErrAssistantActionInvalid, nil)
	}
	now := s.currentTime()
	due := input.DueAt
	if due.IsZero() {
		due = now.Add(24 * time.Hour)
	}
	if !due.After(now) {
		return s.fail(ctx, scope, requestID, "confirm", ErrAssistantActionExpired, map[string]any{"due_at": due.UTC().Format(time.RFC3339)})
	}
	ownerID := input.OwnerID
	if ownerID == 0 {
		ownerID = scope.EmployeeID
	}
	customer, err := resolveCRMActionCustomer(ctx, scope.CustomerDataScope, customerID)
	if err != nil {
		return s.fail(ctx, scope, requestID, "confirm", ErrAssistantForbidden, map[string]any{"customer_id": customerID})
	}
	if err := validateCRMActionOwner(ctx, scope.EmployeeID, ownerID, customer); err != nil {
		return s.fail(ctx, scope, requestID, "confirm", err, map[string]any{"owner_id": ownerID})
	}
	if s.drafts == nil {
		return s.fail(ctx, scope, requestID, "confirm", errors.New("洞察草稿服务未装配"), nil)
	}
	draftID := crmAssistantActionDraftID(scope, requestID)
	expiresAt := now.Add(s.ttl)
	actionKey := fmt.Sprintf("crm_assistant:%d:%d:%s", scope.TenantID, scope.EmployeeID, requestID)
	if existing, err := s.drafts.Get(ctx, draftID); err == nil && existing != nil {
		if existing.TenantID != scope.TenantID || existing.EntityID != customerID {
			return s.fail(ctx, scope, requestID, "confirm", ErrAssistantActionInvalid, map[string]any{"draft_id": draftID})
		}
		var proposed map[string]any
		_ = json.Unmarshal(existing.ProposedActionJSON, &proposed)
		if raw, ok := proposed["expires_at"].(string); ok && raw != "" {
			if parsed, parseErr := time.Parse(time.RFC3339, raw); parseErr == nil && !now.Before(parsed) {
				return s.fail(ctx, scope, requestID, "confirm", ErrAssistantActionExpired, map[string]any{"draft_id": draftID})
			}
		}
		if existing.Status == "applied" || existing.Status == "confirmed" {
			var applied map[string]any
			if err := json.Unmarshal(existing.AppliedActionJSON, &applied); err != nil {
				return s.fail(ctx, scope, requestID, "confirm", err, map[string]any{"draft_id": draftID})
			}
			reminderID, _ := applied["reminder_id"].(string)
			if reminderID == "" {
				return s.fail(ctx, scope, requestID, "confirm", errors.New("既有行动结果缺少任务编号"), map[string]any{"draft_id": draftID})
			}
			if s.audit != nil {
				s.audit.RecordAction(ctx, scope, requestID, "confirm", true, map[string]any{
					"draft_id": draftID, "reminder_id": reminderID, "owner_id": ownerID, "replay": true,
					"evidence_count": len(evidence), "business_type": businessType,
				})
			}
			return &CRMAssistantActionResult{
				RequestID: requestID, DraftID: draftID, Status: existing.Status, Applied: true, Replay: true,
				ReminderID: reminderID, CustomerID: customerID, OwnerID: ownerID, DueAt: due, ActionKey: actionKey,
			}, nil
		}
		if existing.Status != "draft" {
			return s.fail(ctx, scope, requestID, "confirm", fmt.Errorf("草稿状态为%s，不可确认", existing.Status), map[string]any{"draft_id": draftID})
		}
	} else {
		title := strings.TrimSpace(input.Title)
		if title == "" {
			title = "助手建议跟进：" + customerID
		}
		content := strings.TrimSpace(input.Content)
		if content == "" {
			content = "来自员工助手行动清单 " + requestID
		}
		evidenceItems := make([]map[string]string, 0, len(evidence))
		for _, ref := range evidence {
			evidenceItems = append(evidenceItems, map[string]string{"type": "assistant_evidence", "ref": ref, "source": "crm_assistant"})
		}
		evidenceJSON, _ := json.Marshal(evidenceItems)
		contentJSON, _ := json.Marshal(map[string]any{
			"request_id": requestID, "business_type": businessType, "evidence": evidence,
			"generated_at": now.UTC().Format(time.RFC3339),
		})
		actionJSON, _ := json.Marshal(map[string]any{
			"type": "followup_suggestion", "customer_id": customerID, "owner_id": ownerID,
			"title": title, "content": content, "due_at": due.UTC().Format(time.RFC3339),
			"action_key": actionKey, "expires_at": expiresAt.UTC().Format(time.RFC3339),
		})
		draft := &model.AIInsightDraft{
			DraftID: draftID, EntityType: "customer", EntityID: customerID, InsightType: "assistant_action",
			Title: title, ContentJSON: contentJSON, EvidenceJSON: evidenceJSON,
			SourceRefsJSON: json.RawMessage("[]"), ProposedActionJSON: actionJSON,
			AppliedActionJSON: json.RawMessage("{}"), Status: "draft",
			GeneratedBy: crmAssistantAuditOperator(scope), ModelName: "crm_assistant", PromptVersion: "crm-assistant-v1",
			Confidence: 0.5,
		}
		if err := s.drafts.Create(ctx, draft); err != nil {
			return s.fail(ctx, scope, requestID, "confirm", err, map[string]any{"draft_id": draftID})
		}
	}
	reviewNote := strings.TrimSpace(input.ReviewNote)
	if reviewNote == "" {
		reviewNote = "员工助手行动清单确认"
	}
	confirmResult, err := s.drafts.Confirm(ctx, draftID, scope.EmployeeID, reviewNote)
	if err != nil || confirmResult == nil || !confirmResult.Applied {
		if err == nil {
			err = errors.New("行动清单未生成任务")
		}
		return s.fail(ctx, scope, requestID, "confirm", err, map[string]any{"draft_id": draftID})
	}
	reminderID, _ := confirmResult.AppliedAction["reminder_id"].(string)
	if reminderID == "" {
		return s.fail(ctx, scope, requestID, "confirm", errors.New("行动结果缺少任务编号"), map[string]any{"draft_id": draftID})
	}
	if s.audit != nil {
		s.audit.RecordAction(ctx, scope, requestID, "confirm", true, map[string]any{
			"draft_id": draftID, "reminder_id": reminderID, "owner_id": ownerID,
			"evidence_count": len(evidence), "business_type": businessType,
		})
	}
	return &CRMAssistantActionResult{
		RequestID: requestID, DraftID: draftID, Status: "applied", Applied: true,
		ReminderID: reminderID, CustomerID: customerID, OwnerID: ownerID, DueAt: due, ActionKey: actionKey,
	}, nil
}
