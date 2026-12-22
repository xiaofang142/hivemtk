package model

import "time"

type SupplyChainAgentRevision struct {
	ID                          uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	TenantID                    uint      `gorm:"not null;uniqueIndex:uq_supply_chain_agent_revision,priority:1" json:"tenant_id"`
	AgentID                     uint64    `gorm:"not null;uniqueIndex:uq_supply_chain_agent_revision,priority:2" json:"agent_id"`
	Version                     uint      `gorm:"not null;uniqueIndex:uq_supply_chain_agent_revision,priority:3" json:"version"`
	Name                        string    `gorm:"type:varchar(120);not null" json:"name"`
	Description                 string    `gorm:"type:varchar(1000);not null;default:''" json:"description"`
	ExtractionModel             string    `gorm:"type:varchar(128);not null;default:''" json:"extraction_model"`
	MatchingModel               string    `gorm:"type:varchar(128);not null;default:''" json:"matching_model"`
	BusinessPrompt              string    `gorm:"type:text;not null;default:''" json:"business_prompt"`
	MatchingPrompt              string    `gorm:"type:text;not null;default:''" json:"matching_prompt"`
	MatchingConditionsJSON      string    `gorm:"type:jsonb;not null;default:'{}'" json:"matching_conditions"`
	RecallRankingJSON           string    `gorm:"type:jsonb;not null;default:'{}'" json:"recall_ranking"`
	ReviewPolicyJSON            string    `gorm:"type:jsonb;not null;default:'{}'" json:"review_policy"`
	NotificationTemplateKey     string    `gorm:"type:varchar(64);not null;default:''" json:"notification_template_key"`
	NotificationTemplateVersion uint      `gorm:"not null;default:0" json:"notification_template_version"`
	Status                      string    `gorm:"type:varchar(16);not null;default:'disabled'" json:"status"`
	CreatedBy                   uint      `gorm:"not null;default:0" json:"created_by"`
	CreatedAt                   time.Time `gorm:"autoCreateTime" json:"created_at"`
}

func (SupplyChainAgentRevision) TableName() string { return "supply_chain_agent_revisions" }
