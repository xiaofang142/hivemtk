package service

import (
	"context"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils/logger"
)

type LeadDiscoveryService struct {
	mining *Service
	ctxSvc *ConversationContextService
	gate   *AccountMessageGate
}

func NewLeadDiscoveryService(mining *Service) *LeadDiscoveryService {
	return &LeadDiscoveryService{mining: mining, ctxSvc: NewConversationContextService()}
}

func NewLeadDiscoveryServiceWithCtx(mining *Service, ctxSvc *ConversationContextService) *LeadDiscoveryService {
	return &LeadDiscoveryService{mining: mining, ctxSvc: ctxSvc}
}

func (s *LeadDiscoveryService) Enabled(ctx context.Context, platform, accountID string, scopes ...AccountMessageScope) bool {
	if s == nil || len(scopes) != 1 || !sameServiceGroupCode(scopes[0].GroupCode, platform) || scopes[0].AccountID != accountID {
		return false
	}
	decision, err := s.messageGate().Decide(ctx, scopes[0], AccountMessageLead)
	return err == nil && decision.Enabled
}

func (s *LeadDiscoveryService) messageGate() *AccountMessageGate {
	if s != nil {
		if s.gate != nil {
			return s.gate
		}
		if s.mining != nil && s.mining.messageGate != nil {
			return s.mining.messageGate
		}
	}
	return NewAccountMessageGate()
}

func (s *LeadDiscoveryService) Process(ctx context.Context, hub *model.MessageHub) {
	if s == nil || hub == nil || s.mining == nil {
		return
	}
	decision, err := s.messageGate().Decide(ctx,
		messagePolicyScope(hub.GroupCode, hub.AccountID, hub.IsGroup, hub.Extra), AccountMessageLead)
	if err != nil || !decision.Enabled || decision.Account == nil {
		return
	}
	ctx = withLeadAccountDecision(ctx, hub, decision)
	accountID, conversationID := decision.Account.ID, leadHistoryConversationID(hub)
	if s.ctxSvc != nil && s.ctxSvc.repo != nil && conversationID != "" {
		err := mutateConversationContextCAS(ctx,
			func() (*model.ConversationContext, error) {
				return leadScopedConversation(ctx, s.ctxSvc.repo, accountID, conversationID)
			},
			func(c *model.ConversationContext) error { return s.ctxSvc.repo.Upsert(ctx, c) },
			func(c *model.ConversationContext) (bool, error) {
				changed := false
				if hub.IsGroup && hub.SenderID != "" {
					if c.MemberRoles == nil {
						c.MemberRoles = model.MemberRoles{}
					}
					if c.MemberRoles[hub.SenderID] == "" || c.MemberRoles[hub.SenderID] == "unknown" {
						c.MemberRoles[hub.SenderID] = resolveGroupMemberRole(hub.SenderID, "member", "")
						changed = true
					}
					if role := groupSenderBusinessRole(hub); role != "" && c.MemberRoles[hub.SenderID] != role {
						c.MemberRoles[hub.SenderID] = role
						changed = true
					}
				}
				ownNote := contextNotePrefix + ContextNoteNamespaceLeadMining + ":线索发现链路已介入"
				hasNote := false
				for _, tag := range c.Tags {
					if tag == ownNote {
						hasNote = true
					}
					if strings.HasPrefix(tag, contextNotePrefix+ContextNoteNamespaceAutoReply+":") {
						logger.Ctx(ctx).Debug().Uint("account_id", accountID).Str("conversation_id", conversationID).
							Msg("[lead-discovery] 已读取自动回复共享备注")
					}
				}
				if !hasNote {
					c.Tags = append(c.Tags, ownNote)
					changed = true
				}
				return changed, nil
			})
		if err != nil {
			logger.Warnf("[lead-discovery] 更新共享上下文失败 account=%d conv=%s: %v", accountID, conversationID, err)
		}
	}
	s.mining.Enqueue(hub)
}

func (s *LeadDiscoveryService) RecordNote(ctx context.Context, accountID uint, convID, note string, scopes ...ConversationContextScope) error {
	if s == nil || s.ctxSvc == nil {
		return errConversationContextUnavailable
	}
	return s.ctxSvc.AddNote(ctx, accountID, convID, ContextNoteNamespaceLeadMining, note, scopes...)
}

func (s *LeadDiscoveryService) ReferAutoReplyNotes(ctx context.Context, accountID uint, convID string, scopes ...ConversationContextScope) []string {
	if s == nil || s.ctxSvc == nil {
		return nil
	}
	notes, err := s.ctxSvc.CrossReferenceNotes(ctx, accountID, convID, ContextNoteNamespaceLeadMining, scopes...)
	if err != nil {
		logger.Warnf("[lead-discovery] 读取自动回复侧交叉引用失败 account=%d conv=%s: %v", accountID, convID, err)
		return nil
	}
	return notes
}

func groupSenderBusinessRole(hub *model.MessageHub) string {
	if hub == nil || strings.TrimSpace(hub.Content) == "" {
		return ""
	}
	axes := ClassifyLeadSemanticAxes([]DetectionMessage{{MessageID: hub.MsgID, Content: hub.Content, SenderID: hub.SenderID}})
	for _, role := range []string{"broker", "supply", "demand"} {
		if len(axes.Intent[role]) > 0 {
			return role
		}
	}
	return ""
}
