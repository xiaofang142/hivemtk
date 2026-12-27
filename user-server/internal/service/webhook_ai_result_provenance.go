package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/tracing"
)

type webhookAIResultRuleEvidence struct {
	Availability string `json:"availability"`
	Reason       string `json:"reason"`
}

type webhookAIResultProvenance struct {
	Version            int                         `json:"version"`
	TenantID           uint                        `json:"tenant_id"`
	CanonicalAccountID uint                        `json:"canonical_account_id"`
	Namespace          string                      `json:"namespace"`
	GroupCode          string                      `json:"group_code"`
	AccountID          string                      `json:"account_id"`
	ConversationID     string                      `json:"conversation_id"`
	IsGroup            bool                        `json:"is_group"`
	ScopeID            string                      `json:"scope_id"`
	BatchID            string                      `json:"batch_id"`
	BatchCapture       string                      `json:"batch_capture"`
	CountedHubIDs      []string                    `json:"counted_hub_ids"`
	GenerationHubID    uint                        `json:"generation_hub_id"`
	GenerationMsgID    string                      `json:"generation_msg_id"`
	GenerationCapture  string                      `json:"generation_capture"`
	AgentID            uint                        `json:"agent_id"`
	AgentIDSource      string                      `json:"agent_id_source"`
	TriggerHashSHA256  string                      `json:"trigger_hash_sha256"`
	TriggerHashSource  string                      `json:"trigger_hash_source"`
	RuleEvidence       webhookAIResultRuleEvidence `json:"rule_evidence"`
}

func captureWebhookAIResultProvenance(ctx context.Context, req webhookReplyRequest) webhookAIResultProvenance {
	provenance := webhookAIResultProvenance{
		Version: 1, BatchCapture: "not_captured", CountedHubIDs: []string{}, GenerationCapture: "not_captured",
		AgentIDSource: "not_captured", TriggerHashSource: "not_captured",
		RuleEvidence: webhookAIResultRuleEvidence{Availability: "not_captured", Reason: "selected_rule_snapshot_unavailable"},
	}
	if ctx == nil || tenant.IsSystemScope(ctx) {
		return provenance
	}
	tenantID, bound := tenant.FromContext(ctx)
	if !bound || tenantID == 0 {
		return provenance
	}
	provenance.TenantID = tenantID
	provenance.GroupCode, provenance.AccountID = string(req.channel), req.accountID
	if req.agent != nil && req.agent.AgentID > 0 {
		provenance.AgentID, provenance.AgentIDSource = req.agent.AgentID, "generation_request"
	}
	hub := req.hub
	if hub == nil {
		return provenance
	}
	if hub.GroupCode != "" {
		provenance.GroupCode = hub.GroupCode
	}
	if hub.TenantID != tenantID || normalizeServiceGroupCode(hub.GroupCode) != normalizeServiceGroupCode(string(req.channel)) || hub.AccountID != req.accountID ||
		hub.Direction != "inbound" || hub.ConversationID == "" || hub.MsgID == "" {
		provenance.GenerationCapture = "scope_mismatch"
		return provenance
	}
	provenance.ConversationID, provenance.IsGroup = hub.ConversationID, hub.IsGroup
	if hub.IsGroup {
		provenance.ConversationID = hub.GroupID
	}
	provenance.GenerationHubID, provenance.GenerationMsgID = hub.ID, hub.MsgID
	if hub.ID > 0 {
		provenance.GenerationCapture = "captured"
	}
	scope := webhookMessagePolicyScope(req.channel, req.accountID, req.payload, hub)
	namespace := strings.ToLower(strings.TrimSpace(scope.Namespace))
	if namespace == AccountNamespaceChannel || namespace == AccountNamespacePlatform {
		provenance.Namespace = namespace
	}
	if policy, present := ctx.Value(accountReplyContextKey{}).(accountReplyPolicy); present && policy.decision.Account != nil &&
		policy.decision.Account.TenantID == tenantID && policy.decision.Account.ID > 0 &&
		policy.scope.CanonicalAccountID == policy.decision.Account.ID && accountReplyScopesMatch(scope, policy.scope) &&
		(policy.scope.ConversationID == "" || policy.scope.ConversationID == scope.ConversationID) {
		provenance.CanonicalAccountID = policy.decision.Account.ID
	}
	triggerContent, triggerSource := "", "not_captured"
	if incoming := req.incoming; incoming != nil {
		if normalizeServiceGroupCode(string(incoming.GroupCode)) == normalizeServiceGroupCode(hub.GroupCode) && incoming.AccountID == hub.AccountID && incoming.MessageID == hub.MsgID &&
			incoming.ConversationID == hub.ConversationID {
			triggerContent, triggerSource = incoming.Content, "incoming.content"
		}
	} else if req.payload != nil && req.payload.ChatID == hub.ConversationID {
		triggerContent, triggerSource = req.payload.Content, "payload.content"
	}
	if triggerContent != "" {
		digest := sha256.Sum256([]byte(triggerContent))
		provenance.TriggerHashSHA256, provenance.TriggerHashSource = hex.EncodeToString(digest[:]), triggerSource
	}
	claim := replyMessageBatchClaimFromContext(ctx)
	if claim == nil || claim.batch == nil {
		return provenance
	}
	identity, batch := claim.identity, claim.batch
	if batch.TenantID != tenantID || identity.CanonicalAccountID == 0 || provenance.Namespace == "" || identity.Namespace != provenance.Namespace ||
		normalizeServiceGroupCode(identity.GroupCode) != normalizeServiceGroupCode(hub.GroupCode) || identity.AccountID != hub.AccountID || identity.IsGroup != hub.IsGroup ||
		identity.ConversationID == "" || identity.ConversationID != provenance.ConversationID ||
		(provenance.CanonicalAccountID != 0 && identity.CanonicalAccountID != provenance.CanonicalAccountID) {
		provenance.BatchCapture = "scope_mismatch"
		return provenance
	}
	if batch.BatchID == "" || batch.ScopeID == "" {
		return provenance
	}
	provenance.CanonicalAccountID = identity.CanonicalAccountID
	provenance.ScopeID, provenance.BatchID, provenance.BatchCapture = batch.ScopeID, batch.BatchID, "captured"
	provenance.CountedHubIDs = append([]string{}, batch.MessageIDs...)
	return provenance
}

func recordWebhookAIResult(ctx context.Context, provenance webhookAIResultProvenance, started time.Time, outcome, status string, accepted bool, evidence outboundEvidence, decisionErr error) {
	completed := time.Now()
	tracing.RecordNode(ctx, tracing.NodeSpan{
		Node: tracing.NodeAIResult, Status: status, MsgID: provenance.GenerationMsgID,
		StartedAt: &started, CompletedAt: &completed, DurationMeasured: true,
		DurationMs: completed.Sub(started).Milliseconds(), Error: tracing.ErrStr(decisionErr),
		Input: map[string]any{"provenance": provenance},
		Output: map[string]any{"outcome": outcome, "send_accepted": accepted, "enqueued": evidence.enqueued,
			"quiet_hours_deferred": evidence.quietHoursDeferred, "platform_delivery_confirmed": false},
		Expected: "每次生成都明确安全出口；决策与平台交付分离",
	})
}
