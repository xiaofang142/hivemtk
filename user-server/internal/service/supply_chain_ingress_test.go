package service

import (
	"encoding/json"
	"testing"
	"time"

	"hivemtk-user/internal/model"
)

func TestSupplyChainIngressEligibility(t *testing.T) {
	occurredAt := time.Now().Add(-time.Minute)
	event := &model.MessageEvent{
		EventID:        "synthetic-event-1",
		GroupCode:      "wechat",
		SenderID:       "synthetic-sender-1",
		SenderType:     "customer",
		MsgType:        "text",
		Content:        "synthetic procurement request",
		ConversationID: "synthetic-conversation-1",
		Timestamp:      occurredAt,
		OccurredAt:     occurredAt,
	}
	hub := &model.MessageHub{
		ID:             17,
		TenantID:       4,
		GroupCode:      event.GroupCode,
		Direction:      "inbound",
		AccountID:      "synthetic-account-1",
		ConversationID: event.ConversationID,
		MsgID:          event.EventID,
		Content:        event.Content,
		Visibility:     model.VisibilityPrivate,
	}
	accountIDs, err := json.Marshal([]string{hub.AccountID})
	if err != nil {
		t.Fatal(err)
	}
	binding := &model.SupplyChainAccountBinding{
		TenantID:            hub.TenantID,
		ChannelAccountID:    hub.AccountID,
		AgentID:             3,
		AccountGroupID:      "auto-tenant-4-agent-3",
		AccountGroupVersion: 1,
		Enabled:             true,
		Version:             1,
	}
	authorization := &model.SupplyChainMatchScopeAuthorization{
		ID:                     "synthetic-scope-1",
		TenantID:               hub.TenantID,
		AgentID:                3,
		GrantedToGroupID:       binding.AccountGroupID,
		GroupVersion:           binding.AccountGroupVersion,
		ExplicitAccountIDsJSON: "[]",
		AccountIDsJSON:         string(accountIDs),
		Version:                1,
		Status:                 model.SupplyChainStatusActive,
	}

	tests := []struct {
		name          string
		trustedLive   bool
		backfill      bool
		binding       *model.SupplyChainAccountBinding
		authorization *model.SupplyChainMatchScopeAuthorization
		event         *model.MessageEvent
		hub           *model.MessageHub
		want          bool
	}{
		{name: "active tenant grant for trusted live inbound", trustedLive: true, binding: binding, authorization: authorization, event: event, hub: hub, want: true},
		{name: "untrusted event", binding: binding, authorization: authorization, event: event, hub: hub},
		{name: "historical backfill", trustedLive: true, backfill: true, binding: binding, authorization: authorization, event: event, hub: hub},
		{name: "disabled account binding", trustedLive: true, authorization: authorization, event: event, hub: hub},
		{name: "revoked match scope", trustedLive: true, binding: binding, authorization: func() *model.SupplyChainMatchScopeAuthorization {
			copy := *authorization
			copy.Status = model.SupplyChainStatusRevoked
			return &copy
		}(), event: event, hub: hub},
		{name: "expired match scope", trustedLive: true, binding: binding, authorization: func() *model.SupplyChainMatchScopeAuthorization {
			copy := *authorization
			expiredAt := time.Now().Add(-time.Second)
			copy.ExpiresAt = &expiredAt
			return &copy
		}(), event: event, hub: hub},
		{name: "scope not yet effective", trustedLive: true, binding: binding, authorization: func() *model.SupplyChainMatchScopeAuthorization {
			copy := *authorization
			effectiveAt := time.Now().Add(time.Minute)
			copy.EffectiveAt = &effectiveAt
			return &copy
		}(), event: event, hub: hub},
		{name: "scope excludes account", trustedLive: true, binding: binding, authorization: func() *model.SupplyChainMatchScopeAuthorization {
			copy := *authorization
			copy.AccountIDsJSON = `[]`
			return &copy
		}(), event: event, hub: hub},
		{name: "binding group differs from grant", trustedLive: true, binding: func() *model.SupplyChainAccountBinding {
			copy := *binding
			copy.AccountGroupID = "synthetic-other-group"
			return &copy
		}(), authorization: authorization, event: event, hub: hub},
		{name: "binding tenant differs from persisted message", trustedLive: true, binding: func() *model.SupplyChainAccountBinding { copy := *binding; copy.TenantID++; return &copy }(), authorization: authorization, event: event, hub: hub},
		{name: "message channel differs from event", trustedLive: true, binding: binding, authorization: authorization, event: event, hub: func() *model.MessageHub { copy := *hub; copy.GroupCode = "telegram"; return &copy }()},
		{name: "message conversation differs from event", trustedLive: true, binding: binding, authorization: authorization, event: event, hub: func() *model.MessageHub {
			copy := *hub
			copy.ConversationID = "synthetic-other-conversation"
			return &copy
		}()},
		{name: "message content differs from event", trustedLive: true, binding: binding, authorization: authorization, event: event, hub: func() *model.MessageHub { copy := *hub; copy.Content = "different synthetic content"; return &copy }()},
		{name: "missing event", trustedLive: true, binding: binding, authorization: authorization, hub: hub},
		{name: "missing persisted message", trustedLive: true, binding: binding, authorization: authorization, event: event},
		{name: "outbound event", trustedLive: true, binding: binding, authorization: authorization, event: func() *model.MessageEvent { copy := *event; copy.SenderType = "self"; return &copy }(), hub: func() *model.MessageHub { copy := *hub; copy.Direction = "outbound"; return &copy }()},
		{name: "AI reply", trustedLive: true, binding: binding, authorization: authorization, event: func() *model.MessageEvent { copy := *event; copy.IsAIReply = true; return &copy }(), hub: hub},
		{name: "unverified sender direction", trustedLive: true, binding: binding, authorization: authorization, event: func() *model.MessageEvent {
			copy := *event
			copy.Extra = map[string]any{"direction_observed": "unknown"}
			return &copy
		}(), hub: hub},
		{name: "unknown persisted visibility", trustedLive: true, binding: binding, authorization: authorization, event: event, hub: func() *model.MessageHub { copy := *hub; copy.Visibility = model.VisibilityUnknown; return &copy }()},
		{name: "untrusted event identity", trustedLive: true, binding: binding, authorization: authorization, event: func() *model.MessageEvent {
			copy := *event
			copy.Extra = map[string]any{"event_id_untrusted": true}
			return &copy
		}(), hub: hub},
		{name: "untrusted event time", trustedLive: true, binding: binding, authorization: authorization, event: func() *model.MessageEvent {
			copy := *event
			copy.Extra = map[string]any{"time_untrusted": true}
			return &copy
		}(), hub: hub},
		{name: "stale event", trustedLive: true, binding: binding, authorization: authorization, event: func() *model.MessageEvent {
			copy := *event
			copy.OccurredAt = time.Now().Add(-InboxAnalysisWindow - time.Minute)
			return &copy
		}(), hub: hub},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if test.want && !supplyChainIngressCandidate(test.event, test.hub, test.trustedLive, test.backfill, time.Now()) {
				t.Fatal("supplyChainIngressCandidate() rejected eligible synthetic live message")
			}
			if got := supplyChainIngressEligible(test.event, test.hub, test.trustedLive, test.backfill, test.binding, test.authorization, time.Now()); got != test.want {
				t.Fatalf("supplyChainIngressEligible() = %t, want %t", got, test.want)
			}
		})
	}
}
