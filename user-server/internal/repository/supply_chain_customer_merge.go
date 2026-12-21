package repository

import (
	"context"
	"fmt"
	"strings"

	"hivemtk-user/internal/model"

	"gorm.io/gorm/clause"
)

func SyncSupplyChainCustomerMerge(ctx context.Context, primaryID string, secondaryID string) error {
	tx, tid, err := crmMergeTransaction(ctx)
	if err != nil {
		return err
	}
	primaryID = strings.TrimSpace(primaryID)
	secondaryID = strings.TrimSpace(secondaryID)
	if primaryID == "" || secondaryID == "" || primaryID == secondaryID {
		return nil
	}
	hasProjection := tx.Migrator().HasTable(&model.SupplyChainItemProjection{})
	hasProfile := tx.Migrator().HasTable(&model.SupplyChainCustomerProfileProjection{})
	hasEvents := tx.Migrator().HasTable(&model.SupplyChainProjectionEvent{})
	hasItems := tx.Migrator().HasTable(&model.SupplyChainItem{})
	if !hasProjection && !hasProfile && !hasEvents {
		return nil
	}
	customerSet := map[string]bool{primaryID: true, secondaryID: true}
	frontier := []string{primaryID, secondaryID}
	for depth := 0; depth < 32 && len(frontier) > 0; depth++ {
		var children []string
		if err := tx.Unscoped().Model(&model.Customer{}).
			Where("tenant_id = ? AND merged_into_id IN ?", tid, frontier).
			Pluck("id", &children).Error; err != nil {
			return err
		}
		next := make([]string, 0, len(children))
		for _, child := range children {
			child = strings.TrimSpace(child)
			if child == "" || customerSet[child] {
				continue
			}
			customerSet[child] = true
			next = append(next, child)
		}
		frontier = next
	}
	originIDs := make([]string, 0, len(customerSet))
	for customerID := range customerSet {
		if customerID == primaryID {
			continue
		}
		originIDs = append(originIDs, customerID)
	}
	if hasProjection && len(originIDs) > 0 {
		if err := tx.Model(&model.SupplyChainItemProjection{}).
			Where("tenant_id = ? AND customer_id IN ?", tid, originIDs).
			Update("customer_id", primaryID).Error; err != nil {
			return err
		}
	}
	if hasProfile && len(originIDs) > 0 {
		if err := tx.Where("tenant_id = ? AND customer_id IN ?", tid, originIDs).
			Delete(&model.SupplyChainCustomerProfileProjection{}).Error; err != nil {
			return err
		}
	}
	if hasEvents {
		allCustomerIDs := append([]string{primaryID}, originIDs...)
		var maxRevision uint
		if hasProjection {
			if err := tx.Model(&model.SupplyChainItemProjection{}).
				Where("tenant_id = ? AND customer_id IN ?", tid, allCustomerIDs).
				Select("COALESCE(MAX(revision), 0)").Scan(&maxRevision).Error; err != nil {
				return err
			}
		}
		if maxRevision == 0 && hasItems {
			if err := tx.Model(&model.SupplyChainItem{}).
				Where("tenant_id = ? AND customer_id IN ?", tid, allCustomerIDs).
				Select("COALESCE(MAX(current_revision), 0)").Scan(&maxRevision).Error; err != nil {
				return err
			}
		}
		if maxRevision == 0 {
			maxRevision = 1
		}
		event := model.SupplyChainProjectionEvent{
			TenantID: tid, EventKey: fmt.Sprintf("customer-profile-rebuild:%s", primaryID),
			Kind: "customer_profile", AggregateType: "customer", AggregateID: primaryID,
			AggregateRevision: maxRevision, Status: "pending",
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "tenant_id"}, {Name: "event_key"}},
			DoUpdates: clause.Assignments(map[string]any{
				"status": "pending", "attempts": 0, "last_error": "", "aggregate_revision": maxRevision,
			}),
		}).Create(&event).Error; err != nil {
			return err
		}
	}
	return nil
}

func InvalidateSupplyChainCustomer(ctx context.Context, customerID string) error {
	tx, tid, err := crmMergeTransaction(ctx)
	if err != nil {
		return err
	}
	customerID = strings.TrimSpace(customerID)
	if customerID == "" {
		return nil
	}
	hasProjection := tx.Migrator().HasTable(&model.SupplyChainItemProjection{})
	hasProfile := tx.Migrator().HasTable(&model.SupplyChainCustomerProfileProjection{})
	hasEvents := tx.Migrator().HasTable(&model.SupplyChainProjectionEvent{})
	hasItems := tx.Migrator().HasTable(&model.SupplyChainItem{})
	if hasProfile {
		if err := tx.Where("tenant_id = ? AND customer_id = ?", tid, customerID).
			Delete(&model.SupplyChainCustomerProfileProjection{}).Error; err != nil {
			return err
		}
	}
	if hasProjection {
		itemIDs := make([]string, 0)
		if hasItems {
			if err := tx.Model(&model.SupplyChainItem{}).
				Where("tenant_id = ? AND customer_id = ?", tid, customerID).
				Pluck("id", &itemIDs).Error; err != nil {
				return err
			}
		}
		query := tx.Where("tenant_id = ? AND customer_id = ?", tid, customerID)
		if len(itemIDs) > 0 {
			query = tx.Where("tenant_id = ? AND (customer_id = ? OR item_id IN ?)", tid, customerID, itemIDs)
		}
		if err := query.Delete(&model.SupplyChainItemProjection{}).Error; err != nil {
			return err
		}
	}
	if hasEvents {
		if err := tx.Where("tenant_id = ? AND kind = ? AND aggregate_id = ?", tid, "customer_profile", customerID).
			Delete(&model.SupplyChainProjectionEvent{}).Error; err != nil {
			return err
		}
	}
	return nil
}
