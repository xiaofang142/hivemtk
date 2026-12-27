package service

import (
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/sourcechannel"
)

func sameServiceGroupCode(left, right string) bool {
	leftGroup := normalizeKnownOrStoredGroupCode(left)
	rightGroup := normalizeKnownOrStoredGroupCode(right)
	return leftGroup != "" && leftGroup == rightGroup
}

func canonicalOutboundGroupForChannel(channel WebhookChannel) string {
	return normalizeServiceGroupCode(string(channel))
}

func quietHoursProbeSourceMatches(hub *model.MessageHub, channel WebhookChannel, accountID string) bool {
	return hub != nil && sameServiceGroupCode(hub.GroupCode, string(channel)) && hub.AccountID == accountID
}

func canonicalOutboundSource(hub *model.MessageHub, channel WebhookChannel) *model.MessageHub {
	if hub == nil {
		return nil
	}
	rawGroup := strings.TrimSpace(hub.GroupCode)
	canonicalGroup := normalizeServiceGroupCode(rawGroup)
	if canonicalGroup == "" {
		canonicalGroup = normalizeServiceGroupCode(string(channel))
	}
	if canonicalGroup == "" {
		return hub
	}
	sourceRaw := ""
	if rawGroup != "" && rawGroup != canonicalGroup {
		sourceRaw = sourcechannel.Normalize(rawGroup)
	}
	if sourceRaw == "" {
		channelRaw := sourcechannel.Normalize(string(channel))
		if channelRaw != "" && channelRaw != canonicalGroup {
			sourceRaw = channelRaw
		}
	}
	existingSource, _ := hub.Extra["source_channel"].(string)
	needsSource := sourceRaw != "" && strings.TrimSpace(existingSource) == ""
	if canonicalGroup == hub.GroupCode && !needsSource {
		return hub
	}
	copied := *hub
	copied.GroupCode = canonicalGroup
	if needsSource {
		copied.Extra = cloneJSONMap(hub.Extra)
		if copied.Extra == nil {
			copied.Extra = model.JSONMap{}
		}
		copied.Extra["source_channel"] = sourceRaw
	}
	return &copied
}

func sourceChannelForDelayedRecord(channel WebhookChannel, extra model.JSONMap) string {
	if raw, ok := extra["source_channel"].(string); ok {
		if normalized := sourcechannel.Normalize(raw); normalized != "" {
			return normalized
		}
	}
	return sourcechannel.Normalize(string(channel))
}

func delayedReplayChannel(rec *model.DelayedOutboundReply) WebhookChannel {
	if rec == nil {
		return ""
	}
	canonical := normalizeServiceGroupCode(rec.GroupCode)
	if canonical == "" {
		return ""
	}
	sourceRaw := ""
	if raw, ok := rec.HubExtra["source_channel"].(string); ok {
		sourceRaw = sourcechannel.Normalize(raw)
	}
	if sourceRaw == "" {
		sourceRaw = sourcechannel.Normalize(rec.GroupCode)
	}
	if sourceRaw != "" && sameServiceGroupCode(sourceRaw, canonical) {
		return WebhookChannel(sourceRaw)
	}
	return WebhookChannel(canonical)
}
