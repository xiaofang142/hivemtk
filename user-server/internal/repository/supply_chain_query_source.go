package repository

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type SupplyChainQuerySourceStore struct {
	database *gorm.DB
}

func NewSupplyChainQuerySourceStore() *SupplyChainQuerySourceStore {
	return &SupplyChainQuerySourceStore{}
}

func NewSupplyChainQuerySourceStoreWithDB(database *gorm.DB) *SupplyChainQuerySourceStore {
	return &SupplyChainQuerySourceStore{database: database}
}

func (store *SupplyChainQuerySourceStore) databaseFor(ctx context.Context) *gorm.DB {
	if store != nil && store.database != nil {
		return store.database
	}
	if _db.GetDB() == nil {
		return nil
	}
	return dbFromCtx(ctx)
}

func supplyChainQuerySourceTenantValid(ctx context.Context, tenantID uint) bool {
	if ctx == nil || tenantID == 0 || tenant.IsSystemScope(ctx) {
		return false
	}
	current, ok := tenant.FromContext(ctx)
	return ok && current != 0 && current == tenantID
}

func (store *SupplyChainQuerySourceStore) LoadSupplyChainQuerySourceMessage(
	ctx context.Context,
	tenantID uint,
	accountID string,
	sessionID string,
	messageID string,
) (*model.MessageHub, error) {
	database := store.databaseFor(ctx)
	if database == nil || !supplyChainQuerySourceTenantValid(ctx, tenantID) {
		return nil, ErrSupplyChainQueryScopeInvalid
	}
	accountID = strings.TrimSpace(accountID)
	sessionID = strings.TrimSpace(sessionID)
	messageID = strings.TrimSpace(messageID)
	if accountID == "" || sessionID == "" || messageID == "" {
		return nil, nil
	}
	numericID := messageID
	if trimmed, ok := strings.CutPrefix(messageID, "hub:"); ok {
		numericID = strings.TrimSpace(trimmed)
	}
	if parsed, err := strconv.ParseUint(numericID, 10, strconv.IntSize); err == nil &&
		parsed > 0 && strconv.FormatUint(parsed, 10) == numericID {
		var hub model.MessageHub
		err := database.WithContext(ctx).
			Where("tenant_id = ? AND id = ?", tenantID, uint(parsed)).
			First(&hub).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		canonical, valid, canonicalErr := canonicalizeSupplyChainMessageHub(ctx, database, tenantID, &hub)
		if canonicalErr != nil {
			return nil, canonicalErr
		}
		if !valid || canonical.AccountID != accountID {
			return nil, nil
		}
		return canonical, nil
	}
	queryAccountID := accountID
	if parsedAccountID, parseErr := strconv.ParseUint(accountID, 10, 32); parseErr == nil && parsedAccountID > 0 {
		var account model.ChannelAccount
		if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, uint(parsedAccountID)).First(&account).Error; err == nil {
			var channel model.Channel
			if err := database.WithContext(ctx).Where("id = ?", account.ChannelID).First(&channel).Error; err == nil {
				code := strings.ToLower(strings.TrimSpace(channel.Code))
				if _, platformChannel := platformAccountSources[code]; platformChannel {
					if platformAccountID, lookupErr := (&platformChannelAccountRepo{db: database}).
						PlatformAccountIDFor(ctx, code, uint(parsedAccountID)); lookupErr == nil {
						queryAccountID = strconv.FormatUint(uint64(platformAccountID), 10)
					}
				}
			}
		}
	}
	var rows []model.MessageHub
	err := database.WithContext(ctx).
		Where("tenant_id = ? AND account_id = ? AND conversation_id = ? AND msg_id = ? AND direction = ?",
			tenantID, queryAccountID, sessionID, messageID, "inbound").
		Limit(2).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	if len(rows) != 1 {
		return nil, nil
	}
	canonical, valid, canonicalErr := canonicalizeSupplyChainMessageHub(ctx, database, tenantID, &rows[0])
	if canonicalErr != nil {
		return nil, canonicalErr
	}
	if !valid || canonical.AccountID != accountID {
		return nil, nil
	}
	return canonical, nil
}

func (store *SupplyChainQuerySourceStore) LoadSupplyChainQuerySourceCustomers(
	ctx context.Context,
	tenantID uint,
	platform string,
	accountID string,
	conversationID string,
	messageID string,
) ([]*model.Customer, error) {
	database := store.databaseFor(ctx)
	if database == nil || !supplyChainQuerySourceTenantValid(ctx, tenantID) {
		return nil, ErrSupplyChainQueryScopeInvalid
	}
	platform = strings.TrimSpace(platform)
	accountID = strings.TrimSpace(accountID)
	conversationID = strings.TrimSpace(conversationID)
	messageID = strings.TrimSpace(messageID)
	if platform == "" || accountID == "" || conversationID == "" || messageID == "" {
		return nil, nil
	}
	var rows []*model.Customer
	err := database.WithContext(ctx).Model(&model.Customer{}).
		Where("tenant_id = ? AND (merged_into_id IS NULL OR merged_into_id = '')", tenantID).
		Where(`(
			(COALESCE(crm_origins::text, '') IN ('', '[]')
				AND source_account_id = ? AND source_conversation_id = ? AND source_message_id = ?)
			OR
			(jsonb_typeof(crm_origins) = 'array' AND EXISTS (
				SELECT 1 FROM jsonb_array_elements(crm_origins) AS origin
				WHERE origin->>'source_account_id' = ?
					AND origin->>'source_conversation_id' = ?
					AND origin->>'source_message_id' = ?
			))
		)`, accountID, conversationID, messageID, accountID, conversationID, messageID).
		Order("id ASC").Limit(50).Find(&rows).Error
	return rows, err
}

func (store *SupplyChainQuerySourceStore) LoadSupplyChainQueryCustomerByUnifiedID(
	ctx context.Context,
	tenantID uint,
	unifiedID string,
) (*model.Customer, error) {
	database := store.databaseFor(ctx)
	if database == nil || !supplyChainQuerySourceTenantValid(ctx, tenantID) {
		return nil, ErrSupplyChainQueryScopeInvalid
	}
	unifiedID = strings.TrimSpace(unifiedID)
	if unifiedID == "" {
		return nil, nil
	}
	var row model.Customer
	err := database.WithContext(ctx).
		Where("tenant_id = ? AND unified_id = ?", tenantID, unifiedID).
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}
