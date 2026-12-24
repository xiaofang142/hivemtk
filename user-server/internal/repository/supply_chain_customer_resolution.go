package repository

import (
	"context"
	"errors"
	"strings"

	"hivemtk-user/internal/model"

	"gorm.io/gorm"
)

var (
	ErrSupplyChainCustomerDeleted           = errors.New("supply-chain customer deleted")
	ErrSupplyChainCustomerResolutionInvalid = errors.New("supply-chain customer resolution invalid")
)

const supplyChainCustomerMergeMaxDepth = 8

func ResolveSupplyChainCustomerByID(ctx context.Context, database *gorm.DB, tenantID uint, customerID string) (*model.Customer, error) {
	customer, err := resolveSupplyChainCustomerByIDLookup(ctx, database, tenantID, customerID)
	if err == nil {
		return customer, nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errors.Join(ErrSupplyChainNotificationDetailForbidden, gorm.ErrRecordNotFound)
	}
	return nil, err
}

func ResolveSupplyChainCustomerByIDFromContext(ctx context.Context, tenantID uint, customerID string) (*model.Customer, error) {
	if ctx == nil {
		return nil, ErrSupplyChainNotificationDetailForbidden
	}
	return ResolveSupplyChainCustomerByID(ctx, dbFromCtx(ctx), tenantID, customerID)
}

func ResolveSupplyChainCustomerForItem(ctx context.Context, database *gorm.DB, tenantID uint, itemID string, customerID string, sourceAccountID string) (*model.Customer, error) {
	return resolveSupplyChainCustomerForItem(ctx, database, tenantID, itemID, customerID, sourceAccountID)
}

func ResolveSupplyChainCustomerForItemFromContext(ctx context.Context, tenantID uint, itemID string, customerID string, sourceAccountID string) (*model.Customer, error) {
	if ctx == nil {
		return nil, ErrSupplyChainNotificationDetailForbidden
	}
	return resolveSupplyChainCustomerForItem(ctx, dbFromCtx(ctx), tenantID, itemID, customerID, sourceAccountID)
}

func resolveSupplyChainCustomerByIDLookup(ctx context.Context, database *gorm.DB, tenantID uint, customerID string) (*model.Customer, error) {
	if database == nil || tenantID == 0 {
		return nil, ErrSupplyChainNotificationDetailForbidden
	}
	customerID = strings.TrimSpace(customerID)
	if customerID == "" {
		return nil, gorm.ErrRecordNotFound
	}
	resolved, err := resolveSupplyChainCustomerChain(ctx, database, tenantID, customerID)
	if err == nil {
		return resolved, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	var candidates []model.Customer
	if err := database.WithContext(ctx).Unscoped().
		Where("tenant_id = ? AND unified_id LIKE ?", tenantID, "%:"+customerID).
		Order("created_at DESC").Limit(20).Find(&candidates).Error; err != nil {
		return nil, errors.Join(ErrSupplyChainNotificationDetailUnavailable, err)
	}
	var deletedErr error
	for index := range candidates {
		candidate := candidates[index]
		unifiedID := strings.TrimSpace(candidate.UnifiedID)
		separator := strings.Index(unifiedID, ":")
		if separator < 0 || !strings.EqualFold(strings.TrimSpace(unifiedID[separator+1:]), customerID) {
			continue
		}
		resolved, chainErr := resolveSupplyChainCustomerChain(ctx, database, tenantID, candidate.ID)
		if chainErr == nil {
			return resolved, nil
		}
		if errors.Is(chainErr, ErrSupplyChainCustomerDeleted) {
			deletedErr = chainErr
			continue
		}
		if errors.Is(chainErr, gorm.ErrRecordNotFound) {
			continue
		}
		return nil, chainErr
	}
	if deletedErr != nil {
		return nil, deletedErr
	}
	return nil, gorm.ErrRecordNotFound
}

func resolveSupplyChainCustomerChain(ctx context.Context, database *gorm.DB, tenantID uint, customerID string) (*model.Customer, error) {
	currentID := strings.TrimSpace(customerID)
	if currentID == "" {
		return nil, gorm.ErrRecordNotFound
	}
	visited := make(map[string]bool)
	for depth := 0; depth <= supplyChainCustomerMergeMaxDepth; depth++ {
		if currentID == "" || visited[currentID] {
			return nil, errors.Join(ErrSupplyChainNotificationDetailForbidden, ErrSupplyChainCustomerResolutionInvalid, errors.New("supply-chain customer merge cycle"))
		}
		visited[currentID] = true
		var customer model.Customer
		err := database.WithContext(ctx).Unscoped().Where("id = ?", currentID).First(&customer).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if depth == 0 {
				return nil, gorm.ErrRecordNotFound
			}
			return nil, errors.Join(ErrSupplyChainNotificationDetailForbidden, ErrSupplyChainCustomerResolutionInvalid, errors.New("supply-chain merged customer target missing"))
		}
		if err != nil {
			return nil, errors.Join(ErrSupplyChainNotificationDetailUnavailable, err)
		}
		if customer.ID != currentID || customer.TenantID != tenantID {
			return nil, errors.Join(ErrSupplyChainNotificationDetailForbidden, ErrSupplyChainCustomerResolutionInvalid, errors.New("supply-chain customer tenant mismatch"))
		}
		mergedIntoID := strings.TrimSpace(customer.MergedIntoID)
		if mergedIntoID == "" {
			if customer.DeletedAt.Valid {
				return nil, errors.Join(ErrSupplyChainNotificationDetailForbidden, ErrSupplyChainCustomerDeleted)
			}
			if strings.TrimSpace(customer.Name) == "" {
				return nil, errors.Join(ErrSupplyChainNotificationDetailForbidden, ErrSupplyChainCustomerResolutionInvalid, errors.New("supply-chain canonical customer name empty"))
			}
			return &customer, nil
		}
		if visited[mergedIntoID] {
			return nil, errors.Join(ErrSupplyChainNotificationDetailForbidden, ErrSupplyChainCustomerResolutionInvalid, errors.New("supply-chain customer merge cycle"))
		}
		currentID = mergedIntoID
	}
	return nil, errors.Join(ErrSupplyChainNotificationDetailForbidden, ErrSupplyChainCustomerResolutionInvalid, errors.New("supply-chain customer merge depth exceeded"))
}

func resolveSupplyChainCustomerForItem(ctx context.Context, database *gorm.DB, tenantID uint, itemID string, customerID string, sourceAccountID string) (*model.Customer, error) {
	if database == nil || tenantID == 0 {
		return nil, ErrSupplyChainNotificationDetailForbidden
	}
	customerID = strings.TrimSpace(customerID)
	if customerID != "" {
		customer, err := resolveSupplyChainCustomerByIDLookup(ctx, database, tenantID, customerID)
		if err == nil {
			return customer, nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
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
	var deletedErr error
	resolveCandidates := func(candidates []model.Customer) (*model.Customer, bool, error) {
		for index := range candidates {
			resolved, chainErr := resolveSupplyChainCustomerChain(ctx, database, tenantID, candidates[index].ID)
			if chainErr == nil {
				return resolved, true, nil
			}
			if errors.Is(chainErr, ErrSupplyChainCustomerDeleted) {
				deletedErr = chainErr
				continue
			}
			if errors.Is(chainErr, gorm.ErrRecordNotFound) {
				continue
			}
			return nil, false, chainErr
		}
		return nil, false, nil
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
		var candidates []model.Customer
		if err := database.WithContext(ctx).Unscoped().
			Where("tenant_id = ? AND source_account_id = ? AND source_conversation_id = ? AND source_message_id = ?",
				tenantID, accountID, strings.TrimSpace(canonical.ConversationID), strings.TrimSpace(canonical.MsgID)).
			Order("created_at DESC").Limit(20).Find(&candidates).Error; err != nil {
			return nil, errors.Join(ErrSupplyChainNotificationDetailUnavailable, err)
		}
		resolved, found, resolveErr := resolveCandidates(candidates)
		if resolveErr != nil {
			return nil, resolveErr
		}
		if found {
			return resolved, nil
		}
		if !canonical.IsGroup && strings.TrimSpace(canonical.ConversationID) != "" {
			candidates = nil
			if err := database.WithContext(ctx).Unscoped().
				Where("tenant_id = ? AND source_account_id = ? AND source_conversation_id = ?",
					tenantID, accountID, strings.TrimSpace(canonical.ConversationID)).
				Order("created_at DESC").Limit(20).Find(&candidates).Error; err != nil {
				return nil, errors.Join(ErrSupplyChainNotificationDetailUnavailable, err)
			}
			resolved, found, resolveErr := resolveUniqueSupplyChainConversationCustomer(ctx, database, tenantID, candidates)
			if resolveErr != nil {
				return nil, resolveErr
			}
			if found {
				return resolved, nil
			}
		}
		if strings.TrimSpace(canonical.GroupCode) != "" && strings.TrimSpace(canonical.SenderID) != "" {
			unifiedID := strings.ToLower(strings.TrimSpace(canonical.GroupCode)) + ":" + strings.TrimSpace(canonical.SenderID)
			candidates = nil
			if err := database.WithContext(ctx).Unscoped().
				Where("tenant_id = ? AND unified_id = ?", tenantID, unifiedID).
				Order("created_at DESC").Limit(20).Find(&candidates).Error; err != nil {
				return nil, errors.Join(ErrSupplyChainNotificationDetailUnavailable, err)
			}
			resolved, found, resolveErr := resolveCandidates(candidates)
			if resolveErr != nil {
				return nil, resolveErr
			}
			if found {
				return resolved, nil
			}
		}
	}
	if deletedErr != nil {
		return nil, deletedErr
	}
	return nil, ErrSupplyChainNotificationDetailForbidden
}

func resolveUniqueSupplyChainConversationCustomer(
	ctx context.Context,
	database *gorm.DB,
	tenantID uint,
	candidates []model.Customer,
) (*model.Customer, bool, error) {
	var resolved *model.Customer
	for index := range candidates {
		candidate, err := resolveSupplyChainCustomerChain(ctx, database, tenantID, candidates[index].ID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, ErrSupplyChainCustomerDeleted) {
				continue
			}
			return nil, false, err
		}
		if resolved == nil {
			resolved = candidate
			continue
		}
		if resolved.ID != candidate.ID {
			return nil, false, nil
		}
	}
	return resolved, resolved != nil, nil
}

func supplyChainCustomerOriginIDs(ctx context.Context, database *gorm.DB, tenantID uint, canonicalID string) ([]string, error) {
	canonicalID = strings.TrimSpace(canonicalID)
	if database == nil || tenantID == 0 || canonicalID == "" {
		return nil, nil
	}
	var rows []model.Customer
	if err := database.WithContext(ctx).Unscoped().
		Select("id", "tenant_id", "merged_into_id").
		Where("tenant_id = ? AND merged_into_id IS NOT NULL AND merged_into_id <> ''", tenantID).
		Find(&rows).Error; err != nil {
		return nil, errors.Join(ErrSupplyChainNotificationDetailUnavailable, err)
	}
	childrenByParent := make(map[string][]string)
	for _, row := range rows {
		parentID := strings.TrimSpace(row.MergedIntoID)
		childID := strings.TrimSpace(row.ID)
		if parentID == "" || childID == "" || childID == parentID {
			continue
		}
		if row.TenantID != tenantID {
			continue
		}
		childrenByParent[parentID] = append(childrenByParent[parentID], childID)
	}
	originIDs := []string{canonicalID}
	seen := map[string]bool{canonicalID: true}
	queue := []string{canonicalID}
	for len(queue) > 0 {
		currentID := queue[0]
		queue = queue[1:]
		for _, childID := range childrenByParent[currentID] {
			if seen[childID] {
				continue
			}
			seen[childID] = true
			originIDs = append(originIDs, childID)
			queue = append(queue, childID)
		}
	}
	return originIDs, nil
}
