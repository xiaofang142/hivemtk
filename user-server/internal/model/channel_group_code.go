package model

import (
	"strings"

	"hivemtk-user/internal/pkg/sourcechannel"

	"gorm.io/gorm"
)

func normalizedChannelGroupCode(_ *gorm.DB, groupCode string) string {
	if resolved := sourcechannel.GroupCode(groupCode); resolved != "" {
		return resolved
	}
	return strings.ToLower(strings.TrimSpace(groupCode))
}

func normalizedIntegrationGroupCode(groupCode string) string {
	return strings.ToLower(strings.TrimSpace(groupCode))
}

func (a *ChannelAccount) BeforeSave(db *gorm.DB) error {
	if a != nil {
		a.GroupCode = normalizedChannelGroupCode(db, a.GroupCode)
	}
	return nil
}

func (m *MessageHub) BeforeSave(db *gorm.DB) error {
	if m != nil {
		m.GroupCode = normalizedChannelGroupCode(db, m.GroupCode)
	}
	return nil
}

func (c *InboxConversation) BeforeSave(db *gorm.DB) error {
	if c != nil {
		c.GroupCode = normalizedChannelGroupCode(db, c.GroupCode)
	}
	return nil
}

func (e *WebhookEvent) BeforeSave(db *gorm.DB) error {
	if e != nil {
		e.GroupCode = normalizedChannelGroupCode(db, e.GroupCode)
	}
	return nil
}

func (b *ChannelAgentBinding) BeforeSave(db *gorm.DB) error {
	if b != nil {
		b.GroupCode = normalizedChannelGroupCode(db, b.GroupCode)
	}
	return nil
}

func (b *BridgeAccount) BeforeSave(db *gorm.DB) error {
	if b != nil {
		b.GroupCode = normalizedChannelGroupCode(db, b.GroupCode)
	}
	return nil
}

func (p *PlatformChannelAccount) BeforeSave(db *gorm.DB) error {
	if p != nil {
		p.GroupCode = normalizedChannelGroupCode(db, p.GroupCode)
	}
	return nil
}

func (r *DelayedOutboundReply) BeforeSave(db *gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedChannelGroupCode(db, r.GroupCode)
	}
	return nil
}

func (a *AIReplyRecovery) BeforeSave(db *gorm.DB) error {
	if a != nil {
		a.GroupCode = normalizedChannelGroupCode(db, a.GroupCode)
	}
	return nil
}
func (r *ReplyMessageScope) BeforeSave(db *gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedChannelGroupCode(db, r.GroupCode)
	}
	return nil
}
func (c *ConversationMembership) BeforeSave(db *gorm.DB) error {
	if c != nil {
		c.GroupCode = normalizedChannelGroupCode(db, c.GroupCode)
	}
	return nil
}
func (c *ConversationMessageDisposition) BeforeSave(db *gorm.DB) error {
	if c != nil {
		c.GroupCode = normalizedChannelGroupCode(db, c.GroupCode)
	}
	return nil
}
func (m *MessageTombstone) BeforeSave(db *gorm.DB) error {
	if m != nil {
		m.GroupCode = normalizedChannelGroupCode(db, m.GroupCode)
	}
	return nil
}
func (m *MessageTrace) BeforeSave(db *gorm.DB) error {
	if m != nil {
		m.GroupCode = normalizedChannelGroupCode(db, m.GroupCode)
	}
	return nil
}

func (r *ProfileBatch) BeforeSave(db *gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedChannelGroupCode(db, r.GroupCode)
	}
	return nil
}

func (r *IntegrationAccount) BeforeSave(db *gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedIntegrationGroupCode(r.GroupCode)
	}
	return nil
}

func (r *SyncLog) BeforeSave(db *gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedIntegrationGroupCode(r.GroupCode)
	}
	return nil
}

func (r *ExternalCustomer) BeforeSave(db *gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedIntegrationGroupCode(r.GroupCode)
	}
	return nil
}

func (r *ExternalOrder) BeforeSave(db *gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedIntegrationGroupCode(r.GroupCode)
	}
	return nil
}

func (r *ExternalProduct) BeforeSave(db *gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedIntegrationGroupCode(r.GroupCode)
	}
	return nil
}

func (r *ReachDeferredOutbound) BeforeSave(db *gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedChannelGroupCode(db, r.GroupCode)
	}
	return nil
}

func (r *TenantNotifySender) BeforeSave(db *gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedIntegrationGroupCode(r.GroupCode)
	}
	return nil
}

func (r *CustomerSession) BeforeSave(db *gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedChannelGroupCode(db, r.GroupCode)
	}
	return nil
}

func (r *LeadMiningJudgement) BeforeSave(db *gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedChannelGroupCode(db, r.GroupCode)
	}
	return nil
}

func (r *LeadMiningNotifyRoute) BeforeSave(db *gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedChannelGroupCode(db, r.GroupCode)
	}
	return nil
}

func (r *ProfileEvidencePolicy) BeforeSave(db *gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedChannelGroupCode(db, r.GroupCode)
	}
	return nil
}

func (r *ProfileTagReceipt) BeforeSave(db *gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedChannelGroupCode(db, r.GroupCode)
	}
	return nil
}

func (r *AgentQualityReceipt) BeforeSave(db *gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedChannelGroupCode(db, r.GroupCode)
	}
	return nil
}

func (r *ProfileTagEvidence) BeforeSave(db *gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedChannelGroupCode(db, r.GroupCode)
	}
	return nil
}

func (r *ProfileTagSuggestion) BeforeSave(db *gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedChannelGroupCode(db, r.GroupCode)
	}
	return nil
}

func (r *ProfileTagVocabulary) BeforeSave(db *gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedChannelGroupCode(db, r.GroupCode)
	}
	return nil
}

func (r *AgentQualityPolicy) BeforeSave(db *gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedChannelGroupCode(db, r.GroupCode)
	}
	return nil
}

func (r *ReplyGroupGrant) BeforeSave(db *gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedChannelGroupCode(db, r.GroupCode)
	}
	return nil
}

func (c *CustomerChannel) BeforeSave(db *gorm.DB) error {
	if c != nil {
		c.GroupCode = normalizedChannelGroupCode(db, c.GroupCode)
	}
	return nil
}

func (e *LeadNoticeEvent) BeforeSave(db *gorm.DB) error {
	if e != nil {
		e.GroupCode = normalizedIntegrationGroupCode(e.GroupCode)
	}
	return nil
}

func (o *LeadNotifyOutbox) BeforeSave(db *gorm.DB) error {
	if o != nil {
		o.GroupCode = normalizedIntegrationGroupCode(o.GroupCode)
	}
	return nil
}

func (d *LeadNotifyDelivery) BeforeSave(db *gorm.DB) error {
	if d != nil {
		d.GroupCode = normalizedIntegrationGroupCode(d.GroupCode)
	}
	return nil
}

func (t *IntegrationTemplate) BeforeSave(db *gorm.DB) error {
	if t != nil {
		t.GroupCode = normalizedIntegrationGroupCode(t.GroupCode)
	}
	return nil
}

func (p *ReachPipeline) BeforeSave(db *gorm.DB) error {
	if p != nil {
		if p.Channel != "" {
			p.Channel = sourcechannel.Normalize(p.Channel)
			p.GroupCode = normalizedChannelGroupCode(db, p.Channel)
		} else {
			p.GroupCode = normalizedChannelGroupCode(db, p.GroupCode)
		}
	}
	return nil
}

func (j *ReachJob) BeforeSave(db *gorm.DB) error {
	if j != nil {
		if j.Channel != "" {
			j.Channel = sourcechannel.Normalize(j.Channel)
			j.GroupCode = normalizedChannelGroupCode(db, j.Channel)
		} else {
			j.GroupCode = normalizedChannelGroupCode(db, j.GroupCode)
		}
	}
	return nil
}

func (s *LLMSessionState) BeforeSave(db *gorm.DB) error {
	if s != nil {
		s.GroupCode = normalizedChannelGroupCode(db, s.GroupCode)
	}
	return nil
}

func (u *LLMUsageDaily) BeforeSave(db *gorm.DB) error {
	if u != nil {
		u.GroupCode = normalizedChannelGroupCode(db, u.GroupCode)
	}
	return nil
}

func (a *AfterSale) BeforeSave(db *gorm.DB) error {
	if a != nil {
		a.GroupCode = normalizedChannelGroupCode(db, a.GroupCode)
	}
	return nil
}

func (r *ChannelRouteRule) BeforeSave(db *gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedChannelGroupCode(db, r.GroupCode)
	}
	return nil
}

func (e *ContactConsentEvent) BeforeSave(db *gorm.DB) error {
	if e != nil {
		e.GroupCode = normalizedChannelGroupCode(db, e.GroupCode)
	}
	return nil
}

func (p *ContactPreference) BeforeSave(db *gorm.DB) error {
	if p != nil {
		p.GroupCode = normalizedChannelGroupCode(db, p.GroupCode)
	}
	return nil
}

func (c *CustomerDoNotContact) BeforeSave(db *gorm.DB) error {
	if c != nil {
		c.GroupCode = normalizedChannelGroupCode(db, c.GroupCode)
	}
	return nil
}

func (t *CustomerProfileTask) BeforeSave(db *gorm.DB) error {
	if t != nil {
		t.GroupCode = normalizedChannelGroupCode(db, t.GroupCode)
	}
	return nil
}

func (b *UserBlacklist) BeforeSave(db *gorm.DB) error {
	if b != nil {
		b.GroupCode = normalizedChannelGroupCode(db, b.GroupCode)
	}
	return nil
}

func (h *BridgeSelectorHealth) BeforeSave(db *gorm.DB) error {
	if h != nil {
		h.GroupCode = normalizedChannelGroupCode(db, h.GroupCode)
	}
	return nil
}

func (e *SupplyChainNotificationEvent) BeforeSave(db *gorm.DB) error {
	if e != nil {
		e.GroupCode = normalizedChannelGroupCode(db, e.GroupCode)
	}
	return nil
}

func (a *BusinessAccountAuthorization) BeforeSave(db *gorm.DB) error {
	if a != nil {
		a.GroupCode = normalizedChannelGroupCode(db, a.GroupCode)
	}
	return nil
}

func (t *BridgeLeadTask) BeforeSave(db *gorm.DB) error {
	if t != nil {
		t.GroupCode = normalizedChannelGroupCode(db, t.GroupCode)
	}
	return nil
}

func (h *AdapterAccountHealth) BeforeSave(db *gorm.DB) error {
	if h != nil {
		h.GroupCode = normalizedChannelGroupCode(db, h.GroupCode)
	}
	return nil
}

func (s *AgentQualitySample) BeforeSave(db *gorm.DB) error {
	if s != nil {
		s.GroupCode = normalizedChannelGroupCode(db, s.GroupCode)
	}
	return nil
}

func (e *BridgeFollowEvent) BeforeSave(db *gorm.DB) error {
	if e != nil {
		e.GroupCode = normalizedChannelGroupCode(db, e.GroupCode)
	}
	return nil
}

func (a *ChannelEventAudit) BeforeSave(db *gorm.DB) error {
	if a != nil {
		a.GroupCode = normalizedChannelGroupCode(db, a.GroupCode)
	}
	return nil
}

func (i *ChannelInteraction) BeforeSave(db *gorm.DB) error {
	if i != nil {
		i.GroupCode = normalizedChannelGroupCode(db, i.GroupCode)
	}
	return nil
}

func (r *CustomerProfileRun) BeforeSave(db *gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedChannelGroupCode(db, r.GroupCode)
	}
	return nil
}

func (s *LeadAnalysisScope) BeforeSave(db *gorm.DB) error {
	if s != nil {
		s.GroupCode = normalizedChannelGroupCode(db, s.GroupCode)
	}
	return nil
}

func (e *LeadDemandEvidence) BeforeSave(db *gorm.DB) error {
	if e != nil {
		e.GroupCode = normalizedChannelGroupCode(db, e.GroupCode)
	}
	return nil
}

func (p *ProfileSubjectProgress) BeforeSave(db *gorm.DB) error {
	if p != nil {
		p.GroupCode = normalizedChannelGroupCode(db, p.GroupCode)
	}
	return nil
}

func (r *ReachComplianceLog) BeforeSave(db *gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedChannelGroupCode(db, r.GroupCode)
	}
	return nil
}

func (r *ReplyDispatchDecision) BeforeSave(db *gorm.DB) error {
	if r != nil {
		r.GroupCode = normalizedChannelGroupCode(db, r.GroupCode)
	}
	return nil
}

func (c *AgentQualitySampleCandidate) BeforeSave(db *gorm.DB) error {
	if c != nil {
		c.GroupCode = normalizedChannelGroupCode(db, c.GroupCode)
	}
	return nil
}

func (m *MessageEvent) BeforeSave(db *gorm.DB) error {
	if m != nil {
		m.GroupCode = normalizedChannelGroupCode(db, m.GroupCode)
	}
	return nil
}

func (m *InboundMessage) BeforeSave(db *gorm.DB) error {
	if m != nil {
		m.GroupCode = normalizedChannelGroupCode(db, m.GroupCode)
	}
	return nil
}

func (m *SupplyChainContextMessage) BeforeSave(db *gorm.DB) error {
	if m != nil {
		m.GroupCode = normalizedChannelGroupCode(db, m.GroupCode)
	}
	return nil
}
