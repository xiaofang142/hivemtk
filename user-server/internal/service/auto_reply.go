package service

import (
	"context"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

type AutoReplyService struct {
	ctxSvc *ConversationContextService
	gate   *AccountMessageGate
}

func NewAutoReplyService() *AutoReplyService {
	return &AutoReplyService{ctxSvc: NewConversationContextService()}
}

func NewAutoReplyServiceWithCtx(ctxSvc *ConversationContextService) *AutoReplyService {
	return &AutoReplyService{ctxSvc: ctxSvc}
}

func (s *AutoReplyService) Enabled(ctx context.Context, platform, accountID string, scopes ...AccountMessageScope) bool {
	if s == nil || len(scopes) != 1 || !sameServiceGroupCode(scopes[0].GroupCode, platform) || scopes[0].AccountID != accountID {
		return false
	}
	gate := s.gate
	if gate == nil {
		gate = NewAccountMessageGate()
	}
	decision, err := gate.Decide(ctx, scopes[0], AccountMessageReply)
	return err == nil && decision.Enabled
}

func (s *AutoReplyService) EnabledForAccount(ctx context.Context, accountID uint) bool {
	return enabledForAccount(ctx, accountID, repository.NewChannelAccountRepository())
}

func enabledForAccount(ctx context.Context, accountID uint, repo repository.ChannelAccountRepository) bool {
	if accountID == 0 {
		return false
	}
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 || tenant.IsSystemScope(ctx) {
		return false
	}
	if repo == nil || !repo.Available() {
		return false
	}
	acc, err := repo.GetByID(ctx, tid, accountID)
	if err != nil || acc == nil || acc.ID == 0 || acc.ID != accountID || acc.TenantID != tid {
		return false
	}
	return acc.Status == 1 && acc.PrivateReplyEnabled && acc.AutoReplyAgentID != nil && *acc.AutoReplyAgentID > 0
}

func (s *AutoReplyService) RecordNote(ctx context.Context, accountID uint, convID, note string, scopes ...ConversationContextScope) error {
	if s == nil || s.ctxSvc == nil {
		return errConversationContextUnavailable
	}
	return s.ctxSvc.AddNote(ctx, accountID, convID, ContextNoteNamespaceAutoReply, note, scopes...)
}

func (s *AutoReplyService) ReferLeadNotes(ctx context.Context, accountID uint, convID string, scopes ...ConversationContextScope) []string {
	if s == nil || s.ctxSvc == nil {
		return nil
	}
	notes, err := s.ctxSvc.CrossReferenceNotes(ctx, accountID, convID, ContextNoteNamespaceAutoReply, scopes...)
	if err != nil {
		logger.Warnf("[auto-reply] 读取线索侧交叉引用失败 account=%d conv=%s: %v", accountID, convID, err)
		return nil
	}
	return notes
}
