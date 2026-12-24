package service

import (
	"context"
	"errors"
	"strconv"
	"strings"

	agentcontext "hivemtk-user/internal/aiagent/context"
	"hivemtk-user/internal/model"
)

func ensureIncomingDisposition(
	ctx context.Context,
	svc *ConversationDispositionService,
	in *IncomingContext,
	blind string,
) (*model.ConversationMessageDisposition, error) {
	if svc == nil || in == nil {
		return nil, errors.New("逐消息处置服务或入站上下文为空")
	}
	accountID, err := strconv.ParseUint(strings.TrimSpace(in.AccountID), 10, 64)
	if err != nil || accountID == 0 {
		return nil, errors.New("渠道账号 ID 无效")
	}
	conversationID := strings.TrimSpace(in.ConversationID)
	if in.IsGroup {
		conversationID = strings.TrimSpace(in.GroupID)
	} else if conversationID == "" {
		conversationID = strings.TrimSpace(in.SenderID)
	}
	if conversationID == "" {
		return nil, ErrConversationDispositionScope
	}
	messageID := strings.TrimSpace(in.MessageID)
	if messageID == "" {
		messageID = strings.TrimSpace(in.PlatformMsgID)
	}
	if messageID == "" {
		return nil, ErrConversationDispositionScope
	}
	return svc.Ensure(ctx, model.ConversationMessageDisposition{
		GroupCode:            string(in.GroupCode),
		ChannelAccountID:     uint(accountID),
		ConversationID:       conversationID,
		MessageID:            messageID,
		MessageCursor:        messageID,
		BusLLMSessionIDBlind: strings.TrimSpace(blind),
		Status:               model.ConversationDispositionPending,
		GroupID:              in.GroupID,
	})
}

func incomingDispositionRef(in *IncomingContext) (ConversationDispositionRef, error) {
	if in == nil {
		return ConversationDispositionRef{}, ErrConversationDispositionScope
	}
	accountID, err := strconv.ParseUint(strings.TrimSpace(in.AccountID), 10, 64)
	if err != nil || accountID == 0 {
		return ConversationDispositionRef{}, ErrConversationDispositionScope
	}
	conversationID := strings.TrimSpace(in.ConversationID)
	if in.IsGroup {
		conversationID = strings.TrimSpace(in.GroupID)
	} else if conversationID == "" {
		conversationID = strings.TrimSpace(in.SenderID)
	}
	messageID := strings.TrimSpace(in.MessageID)
	if messageID == "" {
		messageID = strings.TrimSpace(in.PlatformMsgID)
	}
	if conversationID == "" || messageID == "" {
		return ConversationDispositionRef{}, ErrConversationDispositionScope
	}
	return ConversationDispositionRef{
		GroupCode: string(in.GroupCode), ChannelAccountID: uint(accountID),
		ConversationID: conversationID, MessageID: messageID,
	}, nil
}

func markIncomingDisposition(
	ctx context.Context,
	svc *ConversationDispositionService,
	in *IncomingContext,
	transition DispositionTransition,
) error {
	if svc == nil || in == nil {
		return nil
	}
	ref, err := incomingDispositionRef(in)
	if err != nil {
		return err
	}
	_, err = svc.TransitionCurrent(ctx, ref, transition)
	return err
}

func incomingDispositionBlind(in *IncomingContext, view *agentcontext.AgentConversationContext) string {
	if view != nil && view.LLMConversation.ScopeHash != "" {
		return view.LLMConversation.ScopeHash
	}
	if in == nil {
		return ""
	}
	accountID, err := strconv.ParseUint(strings.TrimSpace(in.AccountID), 10, 64)
	if err != nil || accountID == 0 {
		return ""
	}
	scope := agentcontext.ConversationScope{
		TenantID: 0, GroupCode: string(in.GroupCode), ChannelAccountID: uint(accountID),
		ConversationID: in.ConversationID, StablePeerID: in.SenderID,
		IsGroup: in.IsGroup, GroupID: in.GroupID, BusLLMSessionID: in.BusLLMSessionID,
	}
	identity, err := agentcontext.DeriveScopeIdentity(scope)
	if err != nil {
		return ""
	}
	return identity.ScopeHash
}
