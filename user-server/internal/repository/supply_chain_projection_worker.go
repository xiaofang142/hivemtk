package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrSupplyChainProjectionUnavailable = errors.New("supply-chain projection unavailable")
)

type SupplyChainProjectionProcessReport struct {
	TenantID  uint
	Processed int
	Succeeded int
	Retried   int
	Failed    int
}

type SupplyChainProjectionRepository interface {
	ProcessPendingSupplyChainProjectionEvents(context.Context, uint, time.Time, int) (SupplyChainProjectionProcessReport, error)
	RebuildSupplyChainProjections(context.Context, uint, time.Time) (int, error)
}

type supplyChainProjectionRepository struct {
	database *gorm.DB
}

func NewSupplyChainProjectionRepository() SupplyChainProjectionRepository {
	return NewSupplyChainProjectionRepositoryWithDB(nil)
}

func NewSupplyChainProjectionRepositoryWithDB(database *gorm.DB) SupplyChainProjectionRepository {
	return &supplyChainProjectionRepository{database: database}
}

const supplyChainProjectionMaxAttempts = 3

func (repository *supplyChainProjectionRepository) ProcessPendingSupplyChainProjectionEvents(ctx context.Context, tenantID uint, now time.Time, limit int) (SupplyChainProjectionProcessReport, error) {
	report := SupplyChainProjectionProcessReport{TenantID: tenantID}
	if repository == nil || repository.database == nil || !supplyChainMatchRunTenantContext(ctx, tenantID) || now.IsZero() || limit <= 0 {
		return report, ErrSupplyChainProjectionUnavailable
	}
	if limit > 500 {
		limit = 500
	}
	for report.Processed < limit {
		var eventID uint64
		var event model.SupplyChainProjectionEvent
		err := repository.database.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
			query := transaction.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
				Where("tenant_id = ? AND status IN ? AND attempts < ?", tenantID,
					[]string{"pending", "retryable_failed"}, supplyChainProjectionMaxAttempts).
				Order("id ASC").Limit(1)
			if err := query.First(&event).Error; err != nil {
				return err
			}
			eventID = event.ID
			if processErr := applySupplyChainProjectionEvent(transaction, tenantID, &event, now); processErr != nil {
				attempts := event.Attempts + 1
				status := "failed"
				if attempts < supplyChainProjectionMaxAttempts && !errors.Is(processErr, errSupplyChainProjectionInvalid) {
					status = "retryable_failed"
				}
				message := processErr.Error()
				if len(message) > 480 {
					message = message[:480]
				}
				return transaction.Model(&model.SupplyChainProjectionEvent{}).
					Where("tenant_id = ? AND id = ?", tenantID, event.ID).
					Updates(map[string]any{"status": status, "attempts": attempts, "last_error": message}).Error
			}
			return transaction.Model(&model.SupplyChainProjectionEvent{}).
				Where("tenant_id = ? AND id = ?", tenantID, event.ID).
				Updates(map[string]any{"status": "succeeded", "attempts": event.Attempts + 1, "last_error": ""}).Error
		})
		if errors.Is(err, gorm.ErrRecordNotFound) {
			break
		}
		if err != nil {
			return report, err
		}
		report.Processed++
		var updated model.SupplyChainProjectionEvent
		if err := repository.database.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, eventID).First(&updated).Error; err != nil {
			return report, err
		}
		switch updated.Status {
		case "succeeded":
			report.Succeeded++
		case "retryable_failed":
			report.Retried++
		default:
			report.Failed++
		}
	}
	return report, nil
}

var errSupplyChainProjectionInvalid = errors.New("supply-chain projection invalid")

func applySupplyChainProjectionEvent(transaction *gorm.DB, tenantID uint, event *model.SupplyChainProjectionEvent, now time.Time) error {
	if event == nil || event.TenantID != tenantID || strings.TrimSpace(event.AggregateID) == "" || event.AggregateRevision == 0 {
		return errSupplyChainProjectionInvalid
	}
	switch event.Kind {
	case "item_index":
		return applySupplyChainItemIndexEvent(transaction, tenantID, event)
	case "customer_profile":
		return applySupplyChainCustomerProfileEvent(transaction, tenantID, event)
	default:
		return fmt.Errorf("%w: unsupported kind %s", errSupplyChainProjectionInvalid, event.Kind)
	}
}

func applySupplyChainItemIndexEvent(transaction *gorm.DB, tenantID uint, event *model.SupplyChainProjectionEvent) error {
	itemID := strings.TrimSpace(event.AggregateID)
	var item model.SupplyChainItem
	if err := transaction.Where("tenant_id = ? AND id = ?", tenantID, itemID).First(&item).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("%w: item missing", errSupplyChainProjectionInvalid)
		}
		return err
	}
	var revision model.SupplyChainItemRevision
	if err := transaction.Where("tenant_id = ? AND item_id = ? AND revision = ?", tenantID, itemID, event.AggregateRevision).First(&revision).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("%w: revision missing", errSupplyChainProjectionInvalid)
		}
		return err
	}
	var facts []model.SupplyChainKnowledgeFact
	if err := transaction.Where("tenant_id = ? AND item_id = ? AND item_revision = ?", tenantID, itemID, event.AggregateRevision).
		Order("id ASC").Find(&facts).Error; err != nil {
		return err
	}
	var existing model.SupplyChainItemProjection
	err := transaction.Where("tenant_id = ? AND item_id = ?", tenantID, itemID).First(&existing).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if err == nil && existing.Revision > event.AggregateRevision {
		return nil
	}
	projection := model.SupplyChainItemProjection{
		TenantID: tenantID, ItemID: itemID, Revision: event.AggregateRevision,
		CustomerID: item.CustomerID, Role: item.Role, SourceAccountID: item.SourceAccountID,
		Status: item.Status, ValidFrom: item.ValidFrom, ValidUntil: item.ValidUntil,
		ContentHash: revision.ContentHash, ModelVersion: revision.ModelVersion,
		EvidenceCount: uint(len(facts)),
	}
	if transaction.Migrator().HasTable(&model.Customer{}) {
		ctx := supplyChainProjectionContext(transaction)
		customer, resolveErr := resolveSupplyChainCustomerForItem(ctx, transaction, tenantID, item.ID, item.CustomerID, item.SourceAccountID)
		if resolveErr == nil && customer != nil {
			projection.CustomerID = customer.ID
		} else if resolveErr != nil {
			if errors.Is(resolveErr, ErrSupplyChainCustomerDeleted) || errors.Is(resolveErr, ErrSupplyChainCustomerResolutionInvalid) {
				if err := transaction.Where("tenant_id = ? AND item_id = ?", tenantID, itemID).Delete(&model.SupplyChainItemProjection{}).Error; err != nil {
					return err
				}
				return nil
			}
			if !errors.Is(resolveErr, ErrSupplyChainNotificationDetailForbidden) && !errors.Is(resolveErr, gorm.ErrRecordNotFound) {
				return resolveErr
			}
		}
	}
	specifications := map[string]any{}
	_ = json.Unmarshal([]byte(revision.SpecificationsJSON), &specifications)
	projection.SpecificationText = supplyChainProjectionFlattenJSON(specifications)
	price := map[string]any{}
	_ = json.Unmarshal([]byte(revision.PriceJSON), &price)
	projection.PriceStatus = strings.TrimSpace(supplyChainProjectionJSONString(price["status"]))
	projection.Currency = strings.TrimSpace(supplyChainProjectionJSONString(price["currency"]))
	projection.MinAmount = strings.TrimSpace(supplyChainProjectionJSONString(price["min_amount"]))
	projection.MaxAmount = strings.TrimSpace(supplyChainProjectionJSONString(price["max_amount"]))
	projection.Unit = strings.TrimSpace(supplyChainProjectionJSONString(price["unit"]))
	if projection.PriceStatus == "" {
		projection.PriceStatus = strings.TrimSpace(supplyChainProjectionJSONString(price["kind"]))
	}
	if projection.PriceStatus == "" && strings.TrimSpace(supplyChainProjectionJSONString(price["raw"])) != "" {
		projection.PriceStatus = "raw"
	}
	priceText := supplyChainProjectionFlattenJSON(price)
	location := map[string]any{}
	_ = json.Unmarshal([]byte(revision.LocationRemoteJSON), &location)
	projection.LocationText = supplyChainProjectionFlattenJSON(location)
	timeWindow := map[string]any{}
	_ = json.Unmarshal([]byte(revision.TimeWindowJSON), &timeWindow)
	timeText := supplyChainProjectionFlattenJSON(timeWindow)
	keywords := []string{
		revision.Title, revision.ProductServiceType, revision.Description,
		projection.SpecificationText, priceText, projection.LocationText, timeText,
	}
	for _, fact := range facts {
		keywords = append(keywords, fact.Field, fact.Value)
	}
	projection.KeywordText = strings.ToLower(strings.Join(supplyChainProjectionNonEmpty(keywords), " "))
	if err := transaction.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "tenant_id"}, {Name: "item_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"revision", "customer_id", "role", "source_account_id", "status", "valid_from", "valid_until",
			"content_hash", "model_version", "keyword_text", "specification_text", "location_text",
			"price_status", "currency", "min_amount", "max_amount", "unit", "evidence_count", "updated_at",
		}),
	}).Create(&projection).Error; err != nil {
		return err
	}
	return nil
}

func applySupplyChainCustomerProfileEvent(transaction *gorm.DB, tenantID uint, event *model.SupplyChainProjectionEvent) error {
	originalCustomerID := strings.TrimSpace(event.AggregateID)
	customerID := originalCustomerID
	if transaction.Migrator().HasTable(&model.Customer{}) {
		ctx := supplyChainProjectionContext(transaction)
		customer, resolveErr := ResolveSupplyChainCustomerByID(ctx, transaction, tenantID, originalCustomerID)
		if resolveErr == nil && customer != nil {
			customerID = customer.ID
		} else if resolveErr != nil {
			if errors.Is(resolveErr, ErrSupplyChainCustomerDeleted) || errors.Is(resolveErr, ErrSupplyChainCustomerResolutionInvalid) {
				if err := transaction.Where("tenant_id = ? AND customer_id = ?", tenantID, originalCustomerID).
					Delete(&model.SupplyChainCustomerProfileProjection{}).Error; err != nil {
					return err
				}
				return nil
			}
			if !errors.Is(resolveErr, ErrSupplyChainNotificationDetailForbidden) && !errors.Is(resolveErr, gorm.ErrRecordNotFound) {
				return resolveErr
			}
		}
	}
	if customerID != originalCustomerID {
		if err := transaction.Where("tenant_id = ? AND customer_id = ?", tenantID, originalCustomerID).
			Delete(&model.SupplyChainCustomerProfileProjection{}).Error; err != nil {
			return err
		}
	}
	var projections []model.SupplyChainItemProjection
	if err := transaction.Where("tenant_id = ? AND customer_id = ?", tenantID, customerID).
		Order("item_id ASC").Find(&projections).Error; err != nil {
		return err
	}
	profile := model.SupplyChainCustomerProfileProjection{
		TenantID: tenantID, CustomerID: customerID,
		ItemCount: uint(len(projections)),
	}
	keywords := make([]string, 0, len(projections))
	itemIDs := make([]string, 0, len(projections))
	for _, projection := range projections {
		itemIDs = append(itemIDs, projection.ItemID)
		keywords = append(keywords, projection.KeywordText)
		switch projection.Role {
		case model.SupplyChainRoleBuyer:
			profile.BuyerCount++
		case model.SupplyChainRoleSeller:
			profile.SellerCount++
		}
		if projection.Status == model.SupplyChainStatusActive {
			profile.ActiveCount++
		}
	}
	profile.KeywordText = strings.Join(supplyChainProjectionNonEmpty(keywords), " ")
	summary, err := json.Marshal(map[string]any{
		"item_count": profile.ItemCount, "buyer_count": profile.BuyerCount,
		"seller_count": profile.SellerCount, "active_count": profile.ActiveCount,
		"item_ids": itemIDs, "rebuild_revision": event.AggregateRevision,
	})
	if err != nil {
		return err
	}
	profile.SummaryJSON = string(summary)
	return transaction.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "tenant_id"}, {Name: "customer_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"item_count", "buyer_count", "seller_count", "active_count", "keyword_text", "summary_json", "updated_at",
		}),
	}).Create(&profile).Error
}

func (repository *supplyChainProjectionRepository) RebuildSupplyChainProjections(ctx context.Context, tenantID uint, now time.Time) (int, error) {
	if repository == nil || repository.database == nil || !supplyChainMatchRunTenantContext(ctx, tenantID) || now.IsZero() {
		return 0, ErrSupplyChainProjectionUnavailable
	}
	count := 0
	err := repository.database.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		var items []model.SupplyChainItem
		if err := transaction.Where("tenant_id = ?", tenantID).Order("id ASC").Find(&items).Error; err != nil {
			return err
		}
		customerRevision := make(map[string]uint)
		for _, item := range items {
			if item.CurrentRevision == 0 {
				continue
			}
			event := model.SupplyChainProjectionEvent{
				TenantID: tenantID, EventKey: fmt.Sprintf("item-index:%s:%d", item.ID, item.CurrentRevision),
				Kind: "item_index", AggregateType: "item", AggregateID: item.ID,
				AggregateRevision: item.CurrentRevision, Status: "pending",
			}
			if err := transaction.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "event_key"}},
				DoUpdates: clause.Assignments(map[string]any{"status": "pending", "attempts": 0, "last_error": ""}),
			}).Create(&event).Error; err != nil {
				return err
			}
			count++
			if item.CurrentRevision > customerRevision[item.CustomerID] {
				customerRevision[item.CustomerID] = item.CurrentRevision
			}
		}
		customers := make([]string, 0, len(customerRevision))
		for customerID := range customerRevision {
			customers = append(customers, customerID)
		}
		sort.Strings(customers)
		for _, customerID := range customers {
			event := model.SupplyChainProjectionEvent{
				TenantID: tenantID, EventKey: fmt.Sprintf("customer-profile-rebuild:%s", customerID),
				Kind: "customer_profile", AggregateType: "customer", AggregateID: customerID,
				AggregateRevision: customerRevision[customerID], Status: "pending",
			}
			if err := transaction.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "event_key"}},
				DoUpdates: clause.Assignments(map[string]any{"status": "pending", "attempts": 0, "last_error": "", "aggregate_revision": customerRevision[customerID]}),
			}).Create(&event).Error; err != nil {
				return err
			}
			count++
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return count, nil
}

func supplyChainProjectionContext(transaction *gorm.DB) context.Context {
	if transaction != nil && transaction.Statement != nil && transaction.Statement.Context != nil {
		return transaction.Statement.Context
	}
	return context.Background()
}

func supplyChainProjectionFlattenJSON(values map[string]any) string {
	if len(values) == 0 {
		return ""
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		value := strings.TrimSpace(supplyChainProjectionJSONString(values[key]))
		if value == "" {
			continue
		}
		parts = append(parts, key+"="+value)
	}
	return strings.Join(parts, " ")
}

func supplyChainProjectionJSONString(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(typed)
	default:
		encoded, err := json.Marshal(typed)
		if err != nil {
			return ""
		}
		return string(encoded)
	}
}

func supplyChainProjectionNonEmpty(values []string) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			result = append(result, value)
		}
	}
	return result
}
