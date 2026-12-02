package service

import (
	"context"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

// AutoReplyService 自动回复智能体模块的独立启停闸门（FR-017/018，T048）。
//
// 启停键：channel_accounts.auto_reply_agent_id（非空且账号启用=开启）。
// 本服务只管「该不该触发自动回复」与「往共享上下文写/读交叉引用备注」，
// 不直接调线索发现模块；实际回复仍由既有 AITrigger/SmartCSOrchestrator 链路完成。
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

// Enabled 判断该渠道账号是否启用自动回复模块。
func (s *AutoReplyService) Enabled(ctx context.Context, platform, accountID string, scopes ...AccountMessageScope) bool {
	if s == nil || len(scopes) != 1 || scopes[0].Platform != platform || scopes[0].AccountID != accountID {
		return false
	}
	gate := s.gate
	if gate == nil {
		gate = NewAccountMessageGate()
	}
	decision, err := gate.Decide(ctx, scopes[0], AccountMessageReply)
	return err == nil && decision.Enabled
}

// EnabledForAccount 按数字账号 ID 判断（管理端/装配点用）；无租户上下文时 fail-closed 返回 false。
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

// RecordNote 写一条自动回复侧备注到共享上下文（T051：转人工/情感等事件）。
func (s *AutoReplyService) RecordNote(ctx context.Context, accountID uint, convID, note string, scopes ...ConversationContextScope) error {
	if s == nil || s.ctxSvc == nil {
		return errConversationContextUnavailable
	}
	return s.ctxSvc.AddNote(ctx, accountID, convID, ContextNoteNamespaceAutoReply, note, scopes...)
}

// ReferLeadNotes 读取线索发现智能体写入的备注（T051：被对方交叉引用）。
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
