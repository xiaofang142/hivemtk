package repository

import (
	"fmt"

	"hivemtk-user/internal/model"

	"gorm.io/gorm"
)

func appendSupplyChainRevisionDerivedState(
	transaction *gorm.DB,
	tenantID uint,
	item *model.SupplyChainItem,
	revisionNumber uint,
	evidence []model.SupplyChainItemEvidence,
) error {
	if transaction == nil || item == nil || item.TenantID != tenantID || revisionNumber == 0 || len(evidence) == 0 {
		return ErrSupplyChainDraftRepositoryUnavailable
	}
	facts := make([]model.SupplyChainKnowledgeFact, 0, len(evidence))
	for _, row := range evidence {
		if row.TenantID != tenantID || row.ItemID != item.ID || row.ItemRevision != revisionNumber || row.ID == "" || row.SupportedField == "" {
			return ErrSupplyChainDraftRepositoryUnavailable
		}
		facts = append(facts, model.SupplyChainKnowledgeFact{
			TenantID: tenantID, CustomerID: item.CustomerID, ItemID: item.ID, ItemRevision: revisionNumber,
			EvidenceID: row.ID, Field: row.SupportedField, Value: row.QuoteReference, SourceType: row.SourceType,
		})
	}
	if err := transaction.Create(&facts).Error; err != nil {
		return err
	}
	itemIndexEvent := model.SupplyChainProjectionEvent{
		TenantID: tenantID, EventKey: fmt.Sprintf("item-index:%s:%d", item.ID, revisionNumber),
		Kind: "item_index", AggregateType: "item", AggregateID: item.ID, AggregateRevision: revisionNumber, Status: "pending",
	}
	customerProfileEvent := model.SupplyChainProjectionEvent{
		TenantID: tenantID, EventKey: fmt.Sprintf("customer-profile:%s:%s:%d", item.CustomerID, item.ID, revisionNumber),
		Kind: "customer_profile", AggregateType: "customer", AggregateID: item.CustomerID, AggregateRevision: revisionNumber, Status: "pending",
	}
	if err := transaction.Create(&itemIndexEvent).Error; err != nil {
		return err
	}
	return transaction.Create(&customerProfileEvent).Error
}
