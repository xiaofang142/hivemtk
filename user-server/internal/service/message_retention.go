package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

var (
	ErrMessageRetentionNotReady = errors.New("message retention repository not ready")
	ErrMessagePurgeTarget       = errors.New("exactly one of conversation_id, customer_id, session_id is required")
	ErrMessagePurgeReason       = errors.New("real purge requires a reason")
)

type MessagePurgeRequest struct {
	ConversationID string
	CustomerID     string
	SessionID      string
	DryRun         *bool
	Reason         string
}

type MessageRetentionService struct {
	repo  *repository.MessageRetentionRepository
	audit repository.OperationLogRepository
}

func NewMessageRetentionService() *MessageRetentionService {
	svc := &MessageRetentionService{}
	if repository.DBReady() {
		svc.repo = repository.NewMessageRetentionRepository()
		svc.audit = repository.NewOperationLogRepository()
	}
	return svc
}

func (s *MessageRetentionService) Purge(ctx context.Context, req MessagePurgeRequest) (repository.MessagePurgeResult, error) {
	var empty repository.MessagePurgeResult
	if s == nil || s.repo == nil {
		return empty, ErrMessageRetentionNotReady
	}
	targets := 0
	if strings.TrimSpace(req.ConversationID) != "" {
		targets++
	}
	if strings.TrimSpace(req.CustomerID) != "" {
		targets++
	}
	if strings.TrimSpace(req.SessionID) != "" {
		targets++
	}
	if targets != 1 {
		return empty, ErrMessagePurgeTarget
	}
	dryRun := true
	if req.DryRun != nil {
		dryRun = *req.DryRun
	}
	if !dryRun && strings.TrimSpace(req.Reason) == "" {
		return empty, ErrMessagePurgeReason
	}
	customerID := ""
	if req.CustomerID != "" {
		customerID = normalizeInboxCustomerID(req.CustomerID)
	}
	result, err := s.repo.Purge(ctx, repository.MessagePurgeTarget{
		ConversationID: strings.TrimSpace(req.ConversationID),
		CustomerID:     customerID,
		SessionID:      strings.TrimSpace(req.SessionID),
	}, dryRun, retentionBatchLimit)
	if err != nil {
		return result, err
	}
	s.writePurgeAudit(ctx, req, customerID, result)
	return result, nil
}

func (s *MessageRetentionService) writePurgeAudit(ctx context.Context, req MessagePurgeRequest, customerID string, result repository.MessagePurgeResult) {
	if s.audit == nil {
		return
	}
	resourceID := messagePurgeResourceID(req, customerID)
	op := OperatorFromContext(ctx)
	detail, _ := json.Marshal(map[string]any{
		"conversation_id":     req.ConversationID,
		"customer_id":         customerID,
		"session_id":          req.SessionID,
		"dry_run":             result.DryRun,
		"reason":              req.Reason,
		"conversation_ids":    result.ConversationIDs,
		"message_hub":         result.MessageHub,
		"session_messages":    result.SessionMessages,
		"inbox_conversations": result.InboxConversations,
		"protected_messages":  result.ProtectedMessages,
		"archived":            result.Archived,
	})
	if err := s.audit.Create(ctx, &model.OperationLog{
		UserID:     op.UserID,
		Username:   op.Username,
		Action:     "purge",
		Module:     "inbox",
		Resource:   "message",
		ResourceID: resourceID,
		Detail:     string(detail),
	}); err != nil {
		logger.Warnf("[message_retention] 清理审计写入失败: target=%s err=%v", resourceID, err)
	}
}

func messagePurgeResourceID(req MessagePurgeRequest, customerID string) string {
	switch {
	case strings.TrimSpace(req.ConversationID) != "":
		return "conversation:" + strings.TrimSpace(req.ConversationID)
	case customerID != "":
		return "customer:" + customerID
	default:
		return "session:" + strings.TrimSpace(req.SessionID)
	}
}
