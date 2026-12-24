package model

import (
	"strings"

	"hivemtk-user/internal/pkg/channelgroup"

	"gorm.io/gorm"
)

func normalizedChannelGroupCode(groupCode, legacyCode string) string {
	if code := strings.ToLower(strings.TrimSpace(groupCode)); code != "" {
		return code
	}
	if legacy := strings.TrimSpace(legacyCode); legacy != "" {
		return channelgroup.LegacyChannelGroupCode(legacy)
	}
	return ""
}

func (m *MessageHub) BeforeSave(*gorm.DB) error {
	if m != nil {
		m.GroupCode = normalizedChannelGroupCode(m.GroupCode, m.Platform)
	}
	return nil
}

func (c *InboxConversation) BeforeSave(*gorm.DB) error {
	if c != nil {
		c.GroupCode = normalizedChannelGroupCode(c.GroupCode, c.Platform)
	}
	return nil
}

func (e *WebhookEvent) BeforeSave(*gorm.DB) error {
	if e != nil {
		e.GroupCode = normalizedChannelGroupCode(e.GroupCode, e.Platform)
	}
	return nil
}

func (b *ChannelAgentBinding) BeforeSave(*gorm.DB) error {
	if b != nil {
		b.GroupCode = normalizedChannelGroupCode(b.GroupCode, b.ChannelType)
	}
	return nil
}

func (b *BridgeAccount) BeforeSave(*gorm.DB) error {
	if b != nil {
		b.GroupCode = normalizedChannelGroupCode(b.GroupCode, b.Channel)
	}
	return nil
}

func (p *PlatformChannelAccount) BeforeSave(*gorm.DB) error {
	if p != nil {
		p.GroupCode = normalizedChannelGroupCode(p.GroupCode, p.Platform)
	}
	return nil
}

func (r *DelayedOutboundReply) BeforeSave(*gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedChannelGroupCode(r.GroupCode, r.Platform)
	}
	return nil
}
