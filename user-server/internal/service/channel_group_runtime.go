package service

import (
	"context"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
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

var groupBusinessCapabilities = map[string]map[string]bool{
	channelgroup.CodeWeCom: {
		groupCapabilityWebhookXMLEnvelope:         true,
		groupCapabilityAIAccountGate:              true,
		groupCapabilityAIAgentSwitch:              true,
		groupCapabilityOwnsInboundAITrigger:       true,
		groupCapabilityGatewayGroupMention:        true,
		groupCapabilityMemberSessionLock:          true,
		groupCapabilityMemberMsgTypeAuthoritative: true,
		groupCapabilityWeComApplicationEligible:   true,
		groupCapabilityBusinessTurnClaim:          true,
		groupCapabilityWeComSettlement:            true,
	},
	channelgroup.CodeWeComCS: {
		groupCapabilityWebhookXMLEnvelope:         true,
		groupCapabilityAIAccountGate:              true,
		groupCapabilityAIAgentSwitch:              true,
		groupCapabilityAutoReplyTextOnly:          true,
		groupCapabilityMemberMsgTypeAuthoritative: true,
		groupCapabilityBusinessTurnClaim:          true,
		groupCapabilityWeComCSReplyReservation:    true,
	},
	channelgroup.CodeFeishu: {
		groupCapabilityAIAccountGate:       true,
		groupCapabilityAIAgentSwitch:       true,
		groupCapabilityPublishCustomerOnly: true,
		groupCapabilityGatewayGroupMention: true,
	},
	channelgroup.CodeTelegram: {
		groupCapabilityAIAccountGate:       true,
		groupCapabilityAIAgentSwitch:       true,
		groupCapabilityGatewayGroupMention: true,
	},
	channelgroup.CodeWhatsApp: {
		groupCapabilityAIAccountGate:       true,
		groupCapabilityAIAgentSwitch:       true,
		groupCapabilityGatewayGroupMention: true,
	},
	channelgroup.CodeSageX: {
		groupCapabilityAIAgentSwitch:       true,
		groupCapabilityPublishCustomerOnly: true,
		groupCapabilityGatewayGroupMention: true,
	},
}

var legacyChannelGroupCapabilityOverrides = map[string]map[string]bool{
	model.ChannelWeComListener: {
		groupCapabilityMemberSessionLock:          true,
		groupCapabilityMemberMsgTypeAuthoritative: true,
		groupCapabilityWeComApplicationEligible:   true,
		groupCapabilityAIAgentSwitch:              false,
		groupCapabilityPublishCustomerOnly:        false,
	},
	model.ChannelQQ: {
		groupCapabilityAIAccountGate:        true,
		groupCapabilityAIAgentSwitch:        true,
		groupCapabilityOwnsInboundAITrigger: true,
		groupCapabilityGatewayGroupMention:  true,
		groupCapabilityPublishCustomerOnly:  false,
	},
}

func channelGroupCodeOf(raw string) string {
	if mapped, ok := channelgroup.ResolveLegacyChannelGroupCode(raw); ok {
		return mapped
	}
	return ""
}

func channelGroupCodeOrNormalized(raw string) string {
	if mapped := channelGroupCodeOf(raw); mapped != "" {
		return mapped
	}
	return strings.ToLower(strings.TrimSpace(raw))
}

func groupHasCapability(groupCode, capability string) bool {
	groupCode = strings.ToLower(strings.TrimSpace(groupCode))
	if groupCode == "" {
		return false
	}
	if caps := groupBusinessCapabilities[groupCode]; caps != nil && caps[capability] {
		return true
	}
	for _, seed := range channelgroup.InitialSeeds() {
		if seed.Code != groupCode {
			continue
		}
		if enabled, ok := seed.Capabilities[capability]; ok {
			switch value := enabled.(type) {
			case bool:
				return value
			case string:
				return strings.EqualFold(strings.TrimSpace(value), "true")
			}
		}
	}
	return false
}

func legacyChannelGroupCapabilityOverride(channel, capability string) (bool, bool) {
	caps, ok := legacyChannelGroupCapabilityOverrides[channel]
	if !ok {
		return false, false
	}
	value, exists := caps[capability]
	return value, exists
}

func channelHasGroupCapability(rawChannel, capability string) bool {
	normalized := strings.ToLower(strings.TrimSpace(rawChannel))
	if normalized == "" {
		return false
	}
	if value, exists := legacyChannelGroupCapabilityOverride(normalized, capability); exists {
		return value
	}
	return groupHasCapability(channelGroupCodeOf(normalized), capability)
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
	return strings.ToLower(strings.TrimSpace(groupCode)), true
}

func (s *WebhookService) webhookGroupCode(ctx context.Context, channel WebhookChannel, accountID string) string {
	if groupCode, ok := s.resolveWebhookAccountGroupCode(ctx, channel, accountID); ok {
		return groupCode
	}
	return channelGroupCodeOrNormalized(string(channel))
}

func (s *WebhookService) webhookCapability(ctx context.Context, channel WebhookChannel, accountID, capability string) bool {
	normalized := strings.ToLower(strings.TrimSpace(string(channel)))
	if value, exists := legacyChannelGroupCapabilityOverride(normalized, capability); exists {
		return value
	}
	if groupCode, ok := s.resolveWebhookAccountGroupCode(ctx, channel, accountID); ok {
		return groupHasCapability(groupCode, capability)
	}
	return channelHasGroupCapability(normalized, capability)
}

func normalizeServiceGroupCode(code string) string {
	normalized := strings.ToLower(strings.TrimSpace(code))
	if normalized == "" {
		return ""
	}
	if channelgroup.KnownGroupCode(normalized) {
		return normalized
	}
	if mapped, ok := channelgroup.ResolveLegacyChannelGroupCode(normalized); ok {
		return mapped
	}
	return normalized
}

func groupEnabledForRunnable(ctx context.Context, groups repository.ChannelGroupRepository, groupCode string) (bool, error) {
	if groupCode == "" {
		return false, nil
	}
	if groups != nil && groups.Available() {
		group, err := groups.GetByCode(ctx, groupCode)
		if err != nil {
			return false, err
		}
		if group != nil {
			return group.Enabled, nil
		}
		return channelgroup.KnownGroupCode(groupCode), nil
	}
	return channelgroup.KnownGroupCode(groupCode), nil
}
