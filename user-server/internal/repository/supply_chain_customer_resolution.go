package repository

import (
	"context"
	"errors"
	"strings"

	"hivemtk-user/internal/model"

	"gorm.io/gorm"
)

func ResolveSupplyChainCustomerForItem(ctx context.Context, database *gorm.DB, tenantID uint, itemID string, customerID string, sourceAccountID string) (*model.Customer, error) {
	return resolveSupplyChainCustomerForItem(ctx, database, tenantID, itemID, customerID, sourceAccountID)
}

func resolveSupplyChainCustomerForItem(ctx context.Context, database *gorm.DB, tenantID uint, itemID string, customerID string, sourceAccountID string) (*model.Customer, error) {
	if database == nil || tenantID == 0 {
		return nil, ErrSupplyChainNotificationDetailForbidden
	}
	customerID = strings.TrimSpace(customerID)
	if customerID != "" {
		var customer model.Customer
		err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, customerID).First(&customer).Error
		if err == nil {
			if customer.TenantID == tenantID && customer.MergedIntoID == "" && strings.TrimSpace(customer.Name) != "" {
				return &customer, nil
			}
			return nil, ErrSupplyChainNotificationDetailForbidden
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.Join(ErrSupplyChainNotificationDetailUnavailable, err)
		}
		var candidates []model.Customer
		if err := database.WithContext(ctx).
			Where("tenant_id = ? AND unified_id LIKE ? AND merged_into_id = ?", tenantID, "%:"+customerID, "").
			Order("created_at DESC").Limit(20).Find(&candidates).Error; err != nil {
			return nil, errors.Join(ErrSupplyChainNotificationDetailUnavailable, err)
		}
		for _, candidate := range candidates {
			unifiedID := strings.TrimSpace(candidate.UnifiedID)
			separator := strings.Index(unifiedID, ":")
			if separator < 0 || !strings.EqualFold(strings.TrimSpace(unifiedID[separator+1:]), customerID) {
				continue
			}
			if candidate.TenantID == tenantID && candidate.MergedIntoID == "" && strings.TrimSpace(candidate.Name) != "" {
				return &candidate, nil
			}
		}
	}
	if strings.TrimSpace(itemID) == "" {
		return nil, ErrSupplyChainNotificationDetailForbidden
	}
	var evidenceRows []model.SupplyChainItemEvidence
	if err := database.WithContext(ctx).
		Where("tenant_id = ? AND item_id = ? AND source_type = ? AND system_message_id > 0", tenantID, strings.TrimSpace(itemID), "system_message").
		Order("item_revision DESC").Order("id DESC").Limit(5).
		Find(&evidenceRows).Error; err != nil {
		return nil, errors.Join(ErrSupplyChainNotificationDetailUnavailable, err)
	}
	for _, evidence := range evidenceRows {
		var hub model.MessageHub
		if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, evidence.SystemMessageID).First(&hub).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				continue
			}
			return nil, errors.Join(ErrSupplyChainNotificationDetailUnavailable, err)
		}
		canonical, valid, canonicalErr := canonicalizeSupplyChainMessageHub(ctx, database, tenantID, &hub)
		if canonicalErr != nil {
			return nil, errors.Join(ErrSupplyChainNotificationDetailUnavailable, canonicalErr)
		}
		if !valid || canonical == nil {
			continue
		}
		accountID := strings.TrimSpace(canonical.AccountID)
		if accountID == "" {
			accountID = strings.TrimSpace(sourceAccountID)
		}
		var customer model.Customer
		err := database.WithContext(ctx).
			Where("tenant_id = ? AND source_account_id = ? AND source_conversation_id = ? AND source_message_id = ? AND merged_into_id = ?",
				tenantID, accountID, strings.TrimSpace(canonical.ConversationID), strings.TrimSpace(canonical.MsgID), "").
			Order("created_at DESC").First(&customer).Error
		if err == nil && customer.TenantID == tenantID && customer.MergedIntoID == "" && strings.TrimSpace(customer.Name) != "" {
			return &customer, nil
		}
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.Join(ErrSupplyChainNotificationDetailUnavailable, err)
		}
		unifiedID := strings.ToLower(strings.TrimSpace(canonical.Platform)) + ":" + strings.TrimSpace(canonical.SenderID)
		if strings.TrimSpace(canonical.Platform) != "" && strings.TrimSpace(canonical.SenderID) != "" {
			err = database.WithContext(ctx).
				Where("tenant_id = ? AND unified_id = ? AND merged_into_id = ?", tenantID, unifiedID, "").
				Order("created_at DESC").First(&customer).Error
			if err == nil && customer.TenantID == tenantID && customer.MergedIntoID == "" && strings.TrimSpace(customer.Name) != "" {
				return &customer, nil
			}
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, errors.Join(ErrSupplyChainNotificationDetailUnavailable, err)
			}
		}
	}
	return nil, ErrSupplyChainNotificationDetailForbidden
}
