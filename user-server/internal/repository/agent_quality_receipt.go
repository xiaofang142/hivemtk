package repository

import (
	"context"
	"errors"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrAgentQualityReceiptInvalid = errors.New("入站资格收据无效")

type AgentQualityReceiptRepository struct {
	db *gorm.DB
}

func NewAgentQualityReceiptRepository(db *gorm.DB) *AgentQualityReceiptRepository {
	return &AgentQualityReceiptRepository{db: db}
}

func (r *AgentQualityReceiptRepository) RecordTx(ctx context.Context, tx *gorm.DB, hub *model.MessageHub, receipts []model.AgentQualityReceipt) error {
	tenantID, ok := tenant.FromContext(ctx)
	if r == nil || r.db == nil || tx == nil || hub == nil || !ok || tenantID == 0 || tenant.IsSystemScope(ctx) || hub.TenantID != tenantID || hub.ID == 0 || hub.CreatedAt.IsZero() || len(receipts) == 0 {
		return ErrAgentQualityReceiptInvalid
	}
	for index := range receipts {
		receipt := &receipts[index]
		if receipt.TenantID != tenantID || (receipt.HubID != 0 && receipt.HubID != hub.ID) || receipt.GroupCode != hub.GroupCode ||
			(receipt.Module != "lead" && receipt.Module != "reply" && receipt.Module != "profile") ||
			(receipt.Eligibility != "eligible" && receipt.Eligibility != "excluded" && receipt.Eligibility != "unknown") {
			return ErrAgentQualityReceiptInvalid
		}
		receipt.HubID, receipt.ReceivedAt = hub.ID, hub.CreatedAt
	}
	return tx.WithContext(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "tenant_id"}, {Name: "hub_id"}, {Name: "module"}}, DoNothing: true}).Create(&receipts).Error
}
