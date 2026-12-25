package service

import (
	"encoding/json"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

func supplyChainIngressEligible(
	event *model.MessageEvent,
	hub *model.MessageHub,
	trustedLive bool,
	backfill bool,
	binding *model.SupplyChainAccountBinding,
	authorization *model.SupplyChainMatchScopeAuthorization,
	now time.Time,
) bool {
	if !supplyChainIngressCandidate(event, hub, trustedLive, backfill, now) || binding == nil || authorization == nil {
		return false
	}
	if hub.ID == 0 || hub.TenantID == 0 || hub.TenantID != binding.TenantID || hub.TenantID != authorization.TenantID {
		return false
	}
	if hub.Direction != "inbound" || hub.AccountID == "" || hub.AccountID == "default" ||
		hub.MsgID != event.EventID || !sameServiceGroupCode(hub.GroupCode, event.GroupCode) ||
		hub.ConversationID != event.ConversationID || hub.Content != event.Content ||
		hub.Visibility == model.VisibilityUnknown || hubIsBridgeHistoryRow(hub) {
		return false
	}
	if binding.ChannelAccountID != hub.AccountID || !binding.Enabled || binding.AccountGroupID == "" ||
		binding.AccountGroupID != authorization.GrantedToGroupID ||
		binding.AccountGroupVersion == 0 || binding.AccountGroupVersion != authorization.GroupVersion ||
		authorization.AgentID == 0 || binding.AgentID != authorization.AgentID {
		return false
	}
	if authorization.Status != model.SupplyChainStatusActive || authorization.ID == "" || authorization.Version == 0 ||
		authorization.GrantedToGroupID != repository.SupplyChainAgentAutoGroupID(authorization.TenantID, authorization.AgentID) {
		return false
	}
	if authorization.EffectiveAt != nil && now.Before(*authorization.EffectiveAt) {
		return false
	}
	if authorization.ExpiresAt != nil && !now.Before(*authorization.ExpiresAt) {
		return false
	}
	var accountIDs []string
	if err := json.Unmarshal([]byte(authorization.AccountIDsJSON), &accountIDs); err != nil {
		return false
	}
	for _, accountID := range accountIDs {
		if accountID == hub.AccountID {
			return true
		}
	}
	return false
}

func supplyChainIngressCandidate(event *model.MessageEvent, hub *model.MessageHub, trustedLive, backfill bool, now time.Time) bool {
	if !trustedLive || backfill || event == nil || hub == nil || hub.Direction != "inbound" {
		return false
	}
	if event.SenderType != "customer" && event.SenderType != "user" {
		return false
	}
	if senderType, _ := event.Extra["sender_type"].(string); senderType == "system" {
		return false
	}
	if event.EventType != "" && event.EventType != model.EventTypeMessageReceived {
		return false
	}
	if event.IsAIReply || event.EventID == "" || event.SenderID == "" || event.ConversationID == "" || event.Content == "" {
		return false
	}
	if inboundDirectionUnverified(event) || event.OccurredAt.IsZero() ||
		event.OccurredAt.Before(now.Add(-InboxAnalysisWindow)) ||
		event.OccurredAt.After(now.Add(InboxBackfillFutureTolerance)) {
		return false
	}
	for _, key := range []string{"event_id_untrusted", "time_untrusted", "history_only", "backfill", "is_backfill"} {
		if event.Extra != nil && event.Extra[key] == true {
			return false
		}
	}
	return true
}
