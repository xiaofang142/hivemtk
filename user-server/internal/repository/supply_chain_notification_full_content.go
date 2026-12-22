package repository

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"

	"hivemtk-user/internal/model"

	"gorm.io/gorm"
)

const supplyChainOutboxFullContentMaxItems = 100

type SupplyChainNotificationCustomerTag struct {
	Name     string
	Category string
	Source   string
}

type SupplyChainNotificationContentItem struct {
	Item     model.SupplyChainItem
	Revision model.SupplyChainItemRevision
	Evidence []model.SupplyChainItemEvidence
	Account  *SupplyChainNotificationAccountContext
}

func supplyChainOutboxTemplateVariableIsConcise(name string) bool {
	switch name {
	case "buyer_lead", "seller_lead", "buyer_evidence_url", "seller_evidence_url", "buyer_conversation_url", "seller_conversation_url":
		return true
	default:
		return false
	}
}

func supplyChainOutboxTemplateContentVariableFlags(revision *model.SupplyChainNotificationTemplateRevision) (bool, bool) {
	if revision == nil {
		return false, false
	}
	var rawVariables []map[string]json.RawMessage
	if err := json.Unmarshal([]byte(revision.VariableSchemaJSON), &rawVariables); err != nil {
		return false, false
	}
	concise := false
	legacy := false
	for _, raw := range rawVariables {
		name := supplyChainOutboxSchemaVariableName(raw)
		if supplyChainOutboxTemplateVariableIsConcise(name) {
			concise = true
			continue
		}
		if name == "detail_url" {
			continue
		}
		legacy = true
	}
	return concise, legacy
}

func supplyChainOutboxTemplateRequiresFullContent(revision *model.SupplyChainNotificationTemplateRevision) bool {
	if revision == nil {
		return false
	}
	concise, legacy := supplyChainOutboxTemplateContentVariableFlags(revision)
	if concise {
		return legacy
	}
	return strings.TrimSpace(revision.SensitivityPolicy) == "full_lead"
}

func supplyChainOutboxTemplateUsesConciseContent(revision *model.SupplyChainNotificationTemplateRevision) bool {
	concise, legacy := supplyChainOutboxTemplateContentVariableFlags(revision)
	return concise && !legacy
}

func supplyChainOutboxSchemaVariableName(raw map[string]json.RawMessage) string {
	for _, key := range []string{"name", "Name"} {
		value, exists := raw[key]
		if !exists {
			continue
		}
		var name string
		if err := json.Unmarshal(value, &name); err == nil {
			return strings.TrimSpace(name)
		}
	}
	return ""
}

func loadSupplyChainOutboxFullContent(ctx context.Context, database *gorm.DB, tenantID uint, dispatchContext *SupplyChainOutboxDispatchContext) error {
	if dispatchContext == nil || dispatchContext.Template == nil {
		return nil
	}
	if !supplyChainOutboxTemplateRequiresFullContent(dispatchContext.Template) {
		if supplyChainOutboxTemplateUsesConciseContent(dispatchContext.Template) {
			return loadSupplyChainOutboxConciseContent(ctx, database, tenantID, dispatchContext)
		}
		return nil
	}
	accountCache := make(map[string]*SupplyChainNotificationAccountContext)
	buyerCustomer, err := loadSupplyChainOutboxContentCustomer(ctx, database, tenantID, dispatchContext.BuyerItem)
	if err != nil {
		return err
	}
	dispatchContext.BuyerCustomer = buyerCustomer
	if buyerCustomer != nil {
		tags, tagErr := loadSupplyChainOutboxCustomerTags(ctx, database, tenantID, buyerCustomer)
		if tagErr != nil {
			return tagErr
		}
		dispatchContext.BuyerTags = tags
	}
	sellerCustomer, err := loadSupplyChainOutboxContentCustomer(ctx, database, tenantID, dispatchContext.SellerItem)
	if err != nil {
		return err
	}
	dispatchContext.SellerCustomer = sellerCustomer
	if sellerCustomer != nil {
		tags, tagErr := loadSupplyChainOutboxCustomerTags(ctx, database, tenantID, sellerCustomer)
		if tagErr != nil {
			return tagErr
		}
		dispatchContext.SellerTags = tags
	}
	buyerItems, buyerOmitted, err := loadSupplyChainOutboxSideContentItems(
		ctx, database, tenantID,
		dispatchContext.BuyerItem, dispatchContext.BuyerRevision, dispatchContext.BuyerEvidence, dispatchContext.BuyerAccount,
		buyerCustomer, model.SupplyChainRoleBuyer, accountCache,
	)
	if err != nil {
		return err
	}
	dispatchContext.BuyerItems = buyerItems
	dispatchContext.BuyerItemsOmitted = buyerOmitted
	sellerItems, sellerOmitted, err := loadSupplyChainOutboxSideContentItems(
		ctx, database, tenantID,
		dispatchContext.SellerItem, dispatchContext.SellerRevision, dispatchContext.SellerEvidence, dispatchContext.SellerAccount,
		sellerCustomer, model.SupplyChainRoleSeller, accountCache,
	)
	if err != nil {
		return err
	}
	dispatchContext.SellerItems = sellerItems
	dispatchContext.SellerItemsOmitted = sellerOmitted
	return nil
}

func loadSupplyChainOutboxConciseContent(ctx context.Context, database *gorm.DB, tenantID uint, dispatchContext *SupplyChainOutboxDispatchContext) error {
	buyerCustomer, err := loadSupplyChainOutboxContentCustomer(ctx, database, tenantID, dispatchContext.BuyerItem)
	if err != nil {
		return err
	}
	sellerCustomer, err := loadSupplyChainOutboxContentCustomer(ctx, database, tenantID, dispatchContext.SellerItem)
	if err != nil {
		return err
	}
	dispatchContext.BuyerCustomer = buyerCustomer
	dispatchContext.SellerCustomer = sellerCustomer
	return nil
}

func loadSupplyChainOutboxContentCustomer(ctx context.Context, database *gorm.DB, tenantID uint, item model.SupplyChainItem) (*model.Customer, error) {
	if strings.TrimSpace(item.CustomerID) == "" && strings.TrimSpace(item.ID) == "" {
		return nil, nil
	}
	customer, err := resolveSupplyChainCustomerForItem(ctx, database, tenantID, item.ID, item.CustomerID, item.SourceAccountID)
	if err == nil {
		if customer.TenantID != tenantID || customer.ID == "" || strings.TrimSpace(customer.Name) == "" || customer.MergedIntoID != "" || customer.DeletedAt.Valid {
			return nil, nil
		}
		return customer, nil
	}
	if errors.Is(err, ErrSupplyChainNotificationDetailUnavailable) {
		return nil, err
	}
	return nil, nil
}

type supplyChainOutboxTagKey struct {
	Name     string
	Category string
	Source   string
}

func loadSupplyChainOutboxCustomerTags(ctx context.Context, database *gorm.DB, tenantID uint, customer *model.Customer) ([]SupplyChainNotificationCustomerTag, error) {
	if customer == nil || strings.TrimSpace(customer.ID) == "" {
		return nil, nil
	}
	definitions := make(map[string]model.CustomerTag)
	if database.Migrator().HasTable(&model.CustomerTag{}) {
		var rows []model.CustomerTag
		if err := database.WithContext(ctx).Where("tenant_id = ?", tenantID).Order("name ASC").Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			name := strings.TrimSpace(row.Name)
			if name != "" {
				definitions[name] = row
			}
		}
	}
	collected := make(map[supplyChainOutboxTagKey]bool)
	if database.Migrator().HasTable(&model.CustomerTagAssignment{}) {
		var assignments []model.CustomerTagAssignment
		if err := database.WithContext(ctx).
			Where("tenant_id = ? AND customer_id = ?", tenantID, strings.TrimSpace(customer.ID)).
			Order("tag ASC, id ASC").Find(&assignments).Error; err != nil {
			return nil, err
		}
		for _, assignment := range assignments {
			name := strings.TrimSpace(assignment.Tag)
			if name == "" {
				continue
			}
			category := strings.TrimSpace(assignment.Category)
			source := strings.TrimSpace(assignment.Source)
			if definition, exists := definitions[name]; exists {
				if category == "" {
					category = strings.TrimSpace(string(definition.Category))
				}
				if source == "" {
					source = strings.TrimSpace(string(definition.Source))
				}
			}
			collected[supplyChainOutboxTagKey{Name: name, Category: category, Source: source}] = true
		}
	}
	for _, name := range model.GetCustomerTags(customer) {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		category := ""
		source := ""
		if definition, exists := definitions[name]; exists {
			category = strings.TrimSpace(string(definition.Category))
			source = strings.TrimSpace(string(definition.Source))
		}
		collected[supplyChainOutboxTagKey{Name: name, Category: category, Source: source}] = true
	}
	tags := make([]SupplyChainNotificationCustomerTag, 0, len(collected))
	for key := range collected {
		tags = append(tags, SupplyChainNotificationCustomerTag{Name: key.Name, Category: key.Category, Source: key.Source})
	}
	sort.Slice(tags, func(left, right int) bool {
		if tags[left].Name != tags[right].Name {
			return tags[left].Name < tags[right].Name
		}
		if tags[left].Category != tags[right].Category {
			return tags[left].Category < tags[right].Category
		}
		return tags[left].Source < tags[right].Source
	})
	return tags, nil
}

func loadSupplyChainOutboxSideContentItems(
	ctx context.Context,
	database *gorm.DB,
	tenantID uint,
	pairItem model.SupplyChainItem,
	pairRevision model.SupplyChainItemRevision,
	pairEvidence []model.SupplyChainItemEvidence,
	pairAccount *SupplyChainNotificationAccountContext,
	customer *model.Customer,
	role string,
	accountCache map[string]*SupplyChainNotificationAccountContext,
) ([]SupplyChainNotificationContentItem, int, error) {
	if strings.TrimSpace(pairItem.ID) == "" {
		return nil, 0, nil
	}
	items := []SupplyChainNotificationContentItem{{
		Item: pairItem, Revision: pairRevision,
		Evidence: append([]model.SupplyChainItemEvidence(nil), pairEvidence...), Account: pairAccount,
	}}
	canonicalCustomerID := strings.TrimSpace(pairItem.CustomerID)
	if customer != nil && strings.TrimSpace(customer.ID) != "" {
		canonicalCustomerID = strings.TrimSpace(customer.ID)
	}
	originIDs, err := supplyChainCustomerOriginIDs(ctx, database, tenantID, canonicalCustomerID)
	if err != nil {
		return nil, 0, err
	}
	if len(originIDs) == 0 {
		originIDs = []string{canonicalCustomerID}
	}
	baseQuery := database.WithContext(ctx).Model(&model.SupplyChainItem{}).
		Where("tenant_id = ? AND role = ? AND status = ? AND id <> ?", tenantID, role, model.SupplyChainStatusActive, pairItem.ID).
		Where("customer_id IN ?", originIDs)
	var otherCount int64
	if err := baseQuery.Count(&otherCount).Error; err != nil {
		return nil, 0, err
	}
	total := 1 + int(otherCount)
	omitted := 0
	if total > supplyChainOutboxFullContentMaxItems {
		omitted = total - supplyChainOutboxFullContentMaxItems
	}
	limit := supplyChainOutboxFullContentMaxItems - 1
	if int(otherCount) < limit {
		limit = int(otherCount)
	}
	if limit < 0 {
		limit = 0
	}
	if limit == 0 {
		return items, omitted, nil
	}
	var otherItems []model.SupplyChainItem
	if err := baseQuery.Order("id ASC").Limit(limit).Find(&otherItems).Error; err != nil {
		return nil, 0, err
	}
	for _, item := range otherItems {
		contentItem, loadErr := loadSupplyChainOutboxContentItem(ctx, database, tenantID, item, accountCache)
		if loadErr != nil {
			return nil, 0, loadErr
		}
		items = append(items, contentItem)
	}
	return items, omitted, nil
}

func loadSupplyChainOutboxContentItem(
	ctx context.Context,
	database *gorm.DB,
	tenantID uint,
	item model.SupplyChainItem,
	accountCache map[string]*SupplyChainNotificationAccountContext,
) (SupplyChainNotificationContentItem, error) {
	contentItem := SupplyChainNotificationContentItem{Item: item}
	visibleRevision := SupplyChainItemVisibleRevision(item)
	if visibleRevision > 0 {
		var revision model.SupplyChainItemRevision
		err := database.WithContext(ctx).
			Where("tenant_id = ? AND item_id = ? AND revision = ?", tenantID, item.ID, visibleRevision).
			First(&revision).Error
		if err == nil {
			contentItem.Revision = revision
			if err := database.WithContext(ctx).
				Where("tenant_id = ? AND item_id = ? AND item_revision = ?", tenantID, item.ID, visibleRevision).
				Order("occurred_at ASC, id ASC").Find(&contentItem.Evidence).Error; err != nil {
				return SupplyChainNotificationContentItem{}, err
			}
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return SupplyChainNotificationContentItem{}, err
		}
	}
	accountID := strings.TrimSpace(item.SourceAccountID)
	if accountID != "" {
		if cached, exists := accountCache[accountID]; exists {
			contentItem.Account = cached
		} else {
			accountContext, err := loadSupplyChainNotificationAccountContext(ctx, database, tenantID, accountID)
			if err == nil {
				contentItem.Account = accountContext
				accountCache[accountID] = accountContext
			} else if !errors.Is(err, ErrSupplyChainWorkerRuntimeNotFound) {
				return SupplyChainNotificationContentItem{}, err
			} else {
				accountCache[accountID] = nil
			}
		}
	}
	return contentItem, nil
}
