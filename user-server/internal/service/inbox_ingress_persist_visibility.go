package service

import (
	"context"
	"strconv"
	"strings"

	agentcontext "hivemtk-user/internal/aiagent/context"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

type hubIngressVisibility struct {
	Visibility string
	Audience   []string
	Evidence   model.JSONMap
}

func hubIngressVisibilityFromEvent(event *model.MessageEvent) hubIngressVisibility {
	result := hubIngressVisibility{
		Visibility: model.VisibilityUnknown,
		Audience:   []string{},
		Evidence:   model.JSONMap{},
	}
	if event == nil {
		return result
	}

	if event.IsGroup {
		groupID := strings.TrimSpace(event.GroupID)
		if groupID == "" {
			return result
		}
		result.Visibility = model.VisibilityMember
		result.Audience = []string{groupID}
		result.Evidence = model.JSONMap{
			"source":   "channel_ingress",
			"is_group": true,
			"group_id": groupID,
		}
		return result
	}

	peer := strings.TrimSpace(event.SenderID)
	if peer == "" {
		peer = strings.TrimSpace(event.ConversationID)
	}
	if peer == "" {
		return result
	}
	result.Visibility = model.VisibilityPublic
	result.Audience = []string{peer}
	result.Evidence = model.JSONMap{"source": "channel_ingress"}
	return result
}

func hubIngressBusLLMSessionID(ctx context.Context, accountID string, event *model.MessageEvent) string {
	if event != nil {
		if v := strings.TrimSpace(event.BusLLMSessionID); v != "" {
			return v
		}
	}
	if event == nil {
		return ""
	}
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 || tenant.IsSystemScope(ctx) {
		return ""
	}
	account, err := strconv.ParseUint(strings.TrimSpace(accountID), 10, 64)
	if err != nil || account == 0 {
		return ""
	}
	identity, err := agentcontext.DeriveScopeIdentity(agentcontext.ConversationScope{
		TenantID:         tid,
		GroupCode:        normalizeServiceGroupCode(event.GroupCode),
		ChannelAccountID: uint(account),
		ConversationID:   event.ConversationID,
		IsGroup:          event.IsGroup,
		GroupID:          event.GroupID,
		StablePeerID:     event.SenderID,
	})
	if err != nil {
		return ""
	}
	return identity.BusLLMSessionID
}

func hubIngressAuthorityExtraFromEvent(ctx context.Context, accountID string, event *model.MessageEvent) model.JSONMap {
	result := model.JSONMap{}
	if event == nil {
		return result
	}
	if v := hubIngressBusLLMSessionID(ctx, accountID, event); v != "" {
		result["llm_session_id"] = v
	}
	if v := strings.TrimSpace(event.EventID); v != "" {
		result["correlation_id"] = v
		result["llm_correlation_id"] = v
	}
	return result
}
