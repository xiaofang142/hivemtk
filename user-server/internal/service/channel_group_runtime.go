package service

import (
	"context"
	"strings"

	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/sourcechannel"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

const (
	groupCapabilityWebhookXMLEnvelope         = "webhook_xml_envelope"
	groupCapabilityAIAccountGate              = "ai_account_gate"
	groupCapabilityAIAgentSwitch              = "ai_agent_switch"
	groupCapabilityPublishCustomerOnly        = "publish_customer_message_only"
	groupCapabilityOwnsInboundAITrigger       = "owns_inbound_ai_trigger"
	groupCapabilityGatewayGroupMention        = "gateway_group_requires_mention"
	groupCapabilityAutoReplyTextOnly          = "auto_reply_text_only"
	groupCapabilityMemberSessionLock          = "member_session_lock"
	groupCapabilityMemberMsgTypeAuthoritative = "member_msg_type_authoritative"
	groupCapabilityWeComApplicationEligible   = "wecom_application_reply_eligible"
	groupCapabilityBusinessTurnClaim          = "business_turn_claim"
	groupCapabilityWeComSettlement            = "wecom_settlement"
	groupCapabilityWeComCSReplyReservation    = "wecomcs_reply_reservation"
)

func normalizeServiceGroupCode(code string) string {
	return sourcechannel.GroupCode(code)
}

func normalizeKnownOrStoredGroupCode(code string) string {
	if resolved := normalizeServiceGroupCode(code); resolved != "" {
		return resolved
	}
	return channelgroup.Normalize(code)
}

func groupHasCapability(groupCode, capability string) bool {
	code := normalizeKnownOrStoredGroupCode(groupCode)
	if code == "" || capability == "" {
		return false
	}
	if snapshot := currentChannelGroupCapabilitySnapshot(); snapshot != nil {
		if capabilities, ok := snapshot.capabilities[code]; ok {
			return capabilities[capability]
		}
	}
	if seed, ok := channelgroup.SeedByCode(code); ok {
		if raw, exists := seed.Capabilities[capability]; exists {
			if value, valid := capabilityBoolValue(raw); valid {
				return value
			}
		}
	}
	return false
}

func channelHasGroupCapability(rawChannel, capability string) bool {
	return groupHasCapability(rawChannel, capability)
}

func (s *WebhookService) resolveWebhookAccountGroupCode(ctx context.Context, channel WebhookChannel, accountID string) (string, bool) {
	if s == nil || strings.TrimSpace(accountID) == "" {
		return "", false
	}
	channelAccountID := uint(0)
	if s.platformMappings != nil {
		if id, err := s.platformMappings.ChannelAccountIDFor(ctx, string(channel), parseUintAccountRef(accountID)); err == nil && id != 0 {
			channelAccountID = id
		}
	}
	if channelAccountID == 0 {
		channelAccountID = parseUintAccountRef(accountID)
	}
	if channelAccountID == 0 {
		return "", false
	}
	resolver := s.channelResolverFor()
	if resolver == nil {
		return "", false
	}
	groupCode, err := resolver.GroupCodeByAccountID(ctx, channelAccountID)
	if err != nil || strings.TrimSpace(groupCode) == "" {
		return "", false
	}
	return channelgroup.Normalize(groupCode), true
}

func (s *WebhookService) webhookGroupCode(ctx context.Context, channel WebhookChannel, accountID string) string {
	if groupCode, ok := s.resolveWebhookAccountGroupCode(ctx, channel, accountID); ok {
		return groupCode
	}
	return normalizeServiceGroupCode(string(channel))
}

func (s *WebhookService) webhookCapability(ctx context.Context, channel WebhookChannel, accountID, capability string) bool {
	if groupCode, ok := s.resolveWebhookAccountGroupCode(ctx, channel, accountID); ok {
		return groupHasCapability(groupCode, capability)
	}
	logger.Ctx(ctx).Warn().
		Str("channel", string(channel)).
		Str("account_id", strings.TrimSpace(accountID)).
		Str("capability", capability).
		Msg("[Webhook] account group unresolved; denying group capability")
	return false
}

func channelGroupStateTenantID(ctx context.Context) uint {
	if ctx == nil || tenant.IsSystemScope(ctx) {
		return 0
	}
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 {
		return 0
	}
	return tid
}

func channelGroupEffectiveEnabled(ctx context.Context, groups repository.ChannelGroupRepository, states repository.ChannelGroupStateRepository, tenantID uint, groupCode string) (bool, error) {
	code := normalizeKnownOrStoredGroupCode(groupCode)
	if code == "" {
		return false, nil
	}
	if tenant.IsSystemScope(ctx) {
		tenantID = 0
	}
	globalEnabled := false
	found := false
	if groups != nil && groups.Available() {
		group, err := groups.GetByCode(ctx, code)
		if err != nil {
			return false, err
		}
		if group != nil {
			found = true
			globalEnabled = group.Enabled
		}
	}
	if !found {
		globalEnabled = channelgroup.KnownGroupCode(code)
	}
	if !globalEnabled {
		return false, nil
	}
	if tenantID == 0 {
		return true, nil
	}
	if states == nil || !states.Available() {
		return true, nil
	}
	value, err := states.Get(ctx, tenantID, code)
	if err != nil {
		return false, err
	}
	return parseEnabledState(value), nil
}

func groupEnabledForRunnable(ctx context.Context, groups repository.ChannelGroupRepository, states repository.ChannelGroupStateRepository, tenantID uint, groupCode string) (bool, error) {
	if normalizeKnownOrStoredGroupCode(groupCode) == "" {
		return false, nil
	}
	if tenantID == 0 {
		tenantID = channelGroupStateTenantID(ctx)
	}
	return channelGroupEffectiveEnabled(ctx, groups, states, tenantID, groupCode)
}
