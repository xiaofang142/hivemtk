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

func normalizedIntegrationGroupCode(groupCode, legacyCode string) string {
	if code := strings.ToLower(strings.TrimSpace(groupCode)); code != "" {
		return code
	}
	return strings.ToLower(strings.TrimSpace(legacyCode))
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

func (a *AIReplyRecovery) BeforeSave(*gorm.DB) error {
	if a != nil {
		a.GroupCode = normalizedChannelGroupCode(a.GroupCode, a.Platform)
	}
	return nil
}
func (r *ReplyMessageScope) BeforeSave(*gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedChannelGroupCode(r.GroupCode, r.Platform)
	}
	return nil
}
func (c *ConversationMembership) BeforeSave(*gorm.DB) error {
	if c != nil {
		c.GroupCode = normalizedChannelGroupCode(c.GroupCode, c.Platform)
	}
	return nil
}
func (c *ConversationMessageDisposition) BeforeSave(*gorm.DB) error {
	if c != nil {
		c.GroupCode = normalizedChannelGroupCode(c.GroupCode, c.Platform)
	}
	return nil
}
func (m *MessageTombstone) BeforeSave(*gorm.DB) error {
	if m != nil {
		m.GroupCode = normalizedChannelGroupCode(m.GroupCode, m.Platform)
	}
	return nil
}
func (m *MessageTrace) BeforeSave(*gorm.DB) error {
	if m != nil {
		m.GroupCode = normalizedChannelGroupCode(m.GroupCode, m.Channel)
	}
	return nil
}

func (r *ProfileBatch) BeforeSave(*gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedChannelGroupCode(r.GroupCode, r.Platform)
	}
	return nil
}

func (r *IntegrationAccount) BeforeSave(*gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedIntegrationGroupCode(r.GroupCode, r.Platform)
	}
	return nil
}

func (r *SyncLog) BeforeSave(*gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedIntegrationGroupCode(r.GroupCode, r.Platform)
	}
	return nil
}

func (r *ExternalCustomer) BeforeSave(*gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedIntegrationGroupCode(r.GroupCode, r.Platform)
	}
	return nil
}

func (r *ExternalOrder) BeforeSave(*gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedIntegrationGroupCode(r.GroupCode, r.Platform)
	}
	return nil
}

func (r *ExternalProduct) BeforeSave(*gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedIntegrationGroupCode(r.GroupCode, r.Platform)
	}
	return nil
}

func (r *ReachDeferredOutbound) BeforeSave(*gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedChannelGroupCode(r.GroupCode, r.Channel)
	}
	return nil
}

func (r *TenantNotifySender) BeforeSave(*gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedChannelGroupCode(r.GroupCode, r.Channel)
	}
	return nil
}

func (r *CustomerSession) BeforeSave(*gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedChannelGroupCode(r.GroupCode, string(r.Platform))
	}
	return nil
}

func (r *LeadMiningJudgement) BeforeSave(*gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedChannelGroupCode(r.GroupCode, r.Platform)
	}
	return nil
}

func (r *LeadMiningNotifyRoute) BeforeSave(*gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedChannelGroupCode(r.GroupCode, r.Channel)
	}
	return nil
}

func (r *ProfileEvidencePolicy) BeforeSave(*gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedChannelGroupCode(r.GroupCode, r.Platform)
	}
	return nil
}

func (r *ProfileTagReceipt) BeforeSave(*gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedChannelGroupCode(r.GroupCode, r.Platform)
	}
	return nil
}

func (r *AgentQualityReceipt) BeforeSave(*gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedChannelGroupCode(r.GroupCode, r.Platform)
	}
	return nil
}

func (r *ProfileTagEvidence) BeforeSave(*gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedChannelGroupCode(r.GroupCode, r.Platform)
	}
	return nil
}

func (r *ProfileTagSuggestion) BeforeSave(*gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedChannelGroupCode(r.GroupCode, r.Platform)
	}
	return nil
}

func (r *ProfileTagVocabulary) BeforeSave(*gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedChannelGroupCode(r.GroupCode, r.Platform)
	}
	return nil
}

func (r *AgentQualityPolicy) BeforeSave(*gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedChannelGroupCode(r.GroupCode, r.Platform)
	}
	return nil
}

func (r *ReplyGroupGrant) BeforeSave(*gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedChannelGroupCode(r.GroupCode, r.Platform)
	}
	return nil
}

func (c *CustomerChannel) BeforeSave(*gorm.DB) error {
	if c != nil {
		c.GroupCode = normalizedChannelGroupCode(c.GroupCode, c.Channel)
	}
	return nil
}

func (e *LeadNoticeEvent) BeforeSave(*gorm.DB) error {
	if e != nil {
		e.GroupCode = normalizedChannelGroupCode(e.GroupCode, e.Channel)
	}
	return nil
}

func (o *LeadNotifyOutbox) BeforeSave(*gorm.DB) error {
	if o != nil {
		o.GroupCode = normalizedChannelGroupCode(o.GroupCode, o.Channel)
	}
	return nil
}

func (d *LeadNotifyDelivery) BeforeSave(*gorm.DB) error {
	if d != nil {
		d.GroupCode = normalizedChannelGroupCode(d.GroupCode, d.Channel)
	}
	return nil
}

func (t *IntegrationTemplate) BeforeSave(*gorm.DB) error {
	if t != nil {
		t.GroupCode = normalizedIntegrationGroupCode(t.GroupCode, t.Platform)
	}
	return nil
}

func (p *ReachPipeline) BeforeSave(*gorm.DB) error {
	if p != nil {
		p.GroupCode = normalizedChannelGroupCode(p.GroupCode, p.Channel)
	}
	return nil
}

func (j *ReachJob) BeforeSave(*gorm.DB) error {
	if j != nil {
		j.GroupCode = normalizedChannelGroupCode(j.GroupCode, j.Channel)
	}
	return nil
}

func (s *LLMSessionState) BeforeSave(*gorm.DB) error {
	if s != nil {
		s.GroupCode = normalizedChannelGroupCode(s.GroupCode, s.Platform)
	}
	return nil
}

func (u *LLMUsageDaily) BeforeSave(*gorm.DB) error {
	if u != nil {
		u.GroupCode = normalizedChannelGroupCode(u.GroupCode, u.Channel)
	}
	return nil
}

func (p *PlatformAccount) BeforeSave(*gorm.DB) error {
	if p != nil {
		p.GroupCode = normalizedChannelGroupCode(p.GroupCode, string(p.Platform))
	}
	return nil
}

func (a *AfterSale) BeforeSave(*gorm.DB) error {
	if a != nil {
		a.GroupCode = normalizedChannelGroupCode(a.GroupCode, a.Platform)
	}
	return nil
}

func (r *ChannelRouteRule) BeforeSave(*gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedChannelGroupCode(r.GroupCode, r.Channel)
	}
	return nil
}

func (e *ContactConsentEvent) BeforeSave(*gorm.DB) error {
	if e != nil {
		e.GroupCode = normalizedChannelGroupCode(e.GroupCode, e.ChannelScope)
	}
	return nil
}

func (p *ContactPreference) BeforeSave(*gorm.DB) error {
	if p != nil {
		p.GroupCode = normalizedChannelGroupCode(p.GroupCode, p.Channel)
	}
	return nil
}

func (c *CustomerDoNotContact) BeforeSave(*gorm.DB) error {
	if c != nil {
		c.GroupCode = normalizedChannelGroupCode(c.GroupCode, c.Channel)
	}
	return nil
}

func (t *CustomerProfileTask) BeforeSave(*gorm.DB) error {
	if t != nil {
		t.GroupCode = normalizedChannelGroupCode(t.GroupCode, t.Platform)
	}
	return nil
}

func (b *UserBlacklist) BeforeSave(*gorm.DB) error {
	if b != nil {
		b.GroupCode = normalizedChannelGroupCode(b.GroupCode, string(b.Platform))
	}
	return nil
}

func (h *BridgeSelectorHealth) BeforeSave(*gorm.DB) error {
	if h != nil {
		h.GroupCode = normalizedChannelGroupCode(h.GroupCode, h.Channel)
	}
	return nil
}

func (e *SupplyChainNotificationEvent) BeforeSave(*gorm.DB) error {
	if e != nil {
		e.GroupCode = normalizedChannelGroupCode(e.GroupCode, e.Channel)
	}
	return nil
}

func (a *BusinessAccountAuthorization) BeforeSave(*gorm.DB) error {
	if a != nil {
		a.GroupCode = normalizedChannelGroupCode(a.GroupCode, a.Channel)
	}
	return nil
}
