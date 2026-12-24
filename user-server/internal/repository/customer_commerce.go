package repository

import (
	"context"
	"encoding/json"
	"errors"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var errCommerceTenantRequired = errors.New("交易查询缺少租户上下文")

func commerceRows(ctx context.Context) (*gorm.DB, error) {
	tenantID, bound := tenant.FromContext(ctx)
	if !bound || tenant.IsSystemScope(ctx) {
		return nil, errCommerceTenantRequired
	}
	return dbFromCtx(ctx).Where("tenant_id = ?", tenantID), nil
}

func CRMOpportunityCustomers(ctx context.Context, opportunities []model.Opportunity, clues []model.Clue) ([]model.Customer, error) {
	query, err := commerceRows(ctx)
	if err != nil {
		return nil, err
	}
	customerIDs, oneIDs := map[string]bool{}, map[string]bool{}
	for _, row := range opportunities {
		customerIDs[row.CustomerID], oneIDs[row.OneID] = true, true
	}
	for _, clue := range clues {
		customerIDs[clue.CustomerID], oneIDs[clue.OneID] = true, true
	}
	delete(customerIDs, "")
	delete(oneIDs, "")
	if len(customerIDs)+len(oneIDs) == 0 {
		return nil, nil
	}
	ids, err := json.Marshal(customerIDs)
	if err != nil {
		return nil, err
	}
	identities, err := json.Marshal(oneIDs)
	if err != nil {
		return nil, err
	}
	var rows []model.Customer
	err = query.Select("tenant_id", "id", "unified_id", "source_account_id", "source_channel", "industry", "owner_user_id", "crm_origins").
		Where("merged_into_id IS NULL OR merged_into_id = ''").
		Where(`id IN (SELECT jsonb_object_keys(?::jsonb)) OR unified_id IN (SELECT jsonb_object_keys(?::jsonb))
			OR (crm_origins <> '[]'::jsonb AND EXISTS (SELECT 1 FROM jsonb_array_elements(crm_origins) AS origin
			WHERE jsonb_exists(?::jsonb, origin->>'id') OR jsonb_exists(?::jsonb, origin->>'unified_id')))`,
			string(ids), string(identities), string(ids), string(identities)).Find(&rows).Error
	return rows, err
}

func CRMOpportunityCandidates(ctx context.Context, customerIDs, oneIDs []string, all bool) ([]model.Opportunity, []model.Clue, error) {
	query, err := commerceRows(ctx)
	if err != nil {
		return nil, nil, err
	}
	if !all {
		clues := dbFromCtx(ctx).Model(&model.Clue{}).Select("id").Where("tenant_id = ?", tenant.WriteTenantID(ctx)).
			Where("customer_id IN ? OR one_id IN ?", customerIDs, oneIDs)
		query = query.Where("customer_id IN ? OR one_id IN ? OR clue_id IN (?)", customerIDs, oneIDs, clues)
	}
	var rows []model.Opportunity
	if err := query.Select("id", "code", "customer_id", "one_id", "clue_id", "stage", "status", "amount", "currency", "created_at").
		Order("created_at DESC, id DESC").Find(&rows).Error; err != nil {
		return nil, nil, err
	}
	clueIDs := make(map[string]bool)
	for _, row := range rows {
		if row.ClueID != "" {
			clueIDs[row.ClueID] = true
		}
	}
	var clues []model.Clue
	if len(clueIDs) > 0 {
		keys, err := json.Marshal(clueIDs)
		if err != nil {
			return nil, nil, err
		}
		err = dbFromCtx(ctx).Select("id", "customer_id", "one_id", "source_account_id", "source_channel").
			Where("tenant_id = ? AND id IN (SELECT jsonb_object_keys(?::jsonb))", tenant.WriteTenantID(ctx), string(keys)).Find(&clues).Error
		if err != nil {
			return nil, nil, err
		}
	}
	return rows, clues, err
}

func CRMOrderBindings(ctx context.Context, oneIDs []string) ([]model.CustomerChannel, error) {
	query, err := commerceRows(ctx)
	if err != nil {
		return nil, err
	}
	var bindings []model.CustomerChannel
	err = query.Where("one_id IN ? AND channel_user_id <> '' AND account_id <> '' AND group_code <> '' AND is_group = ?", oneIDs, false).
		Where(`NOT EXISTS (SELECT 1 FROM customer_channels AS other WHERE other.tenant_id = customer_channels.tenant_id
			AND other.group_code = customer_channels.group_code AND other.account_id = customer_channels.account_id
			AND other.channel_user_id = customer_channels.channel_user_id AND other.deleted_at IS NULL AND other.one_id <> customer_channels.one_id)`).
		Find(&bindings).Error
	return bindings, err
}

type TelegramBuyer struct {
	AccountID string
	UserID    string
	OneID     string
}

func telegramBuyers(database *gorm.DB, tenantID uint, accounts []string) *gorm.DB {
	sessions := database.Model(&model.CustomerSession{}).Select("account_id, user_id, one_id").
		Scopes(groupCodeScope("telegram")).
		Where("tenant_id = ? AND account_id <> '' AND one_id <> '' AND user_id <> ''", tenantID)
	channels := database.Model(&model.CustomerChannel{}).Select("account_id, channel_user_id AS user_id, one_id").
		Scopes(groupCodeScope("telegram")).
		Where("tenant_id = ? AND NOT is_group AND account_id <> '' AND one_id <> '' AND channel_user_id <> ''", tenantID)
	if len(accounts) != 0 {
		sessions = sessions.Where("account_id IN ?", accounts)
		channels = channels.Where("account_id IN ?", accounts)
	}
	ranked := database.Table("(? UNION ?) AS buyers", sessions, channels).
		Select(`account_id, user_id, one_id, COUNT(*) OVER (PARTITION BY account_id, user_id) AS customers,
			COUNT(*) OVER (PARTITION BY account_id, one_id) AS users`)
	return database.Table("(?) AS verified", ranked).Where("customers = 1 AND users = 1")
}

func CRMTelegramBuyers(ctx context.Context, oneIDs, accounts []string) ([]TelegramBuyer, error) {
	tenantID, bound := tenant.FromContext(ctx)
	if !bound || tenant.IsSystemScope(ctx) {
		return nil, errCommerceTenantRequired
	}
	if len(accounts) == 0 || len(oneIDs) == 0 {
		return nil, nil
	}
	var buyers []TelegramBuyer
	err := telegramBuyers(dbFromCtx(ctx), tenantID, accounts).Where("one_id IN ?", oneIDs).Scan(&buyers).Error
	return buyers, err
}

func CRMPlatformOrderPage(ctx context.Context, buyers []TelegramBuyer, offset, size int) ([]model.Order, int64, error) {
	query, err := commerceRows(ctx)
	if err != nil || len(buyers) == 0 {
		return nil, 0, err
	}
	identities := make([][]any, 0, len(buyers))
	for _, buyer := range buyers {
		identities = append(identities, []any{buyer.AccountID, buyer.UserID})
	}
	query = query.Model(&model.Order{}).Where("tg_id > 0 AND (account_id, CAST(tg_id AS text)) IN ?", identities)
	var total int64
	if err := query.Count(&total).Error; err != nil || int64(offset) >= total || size == 0 {
		return nil, total, err
	}
	var rows []model.Order
	err = query.Order("create_time DESC, id DESC").Offset(offset).Limit(size).Find(&rows).Error
	return rows, total, err
}

type CRMOrderSource struct {
	Platform  string
	AccountID string
	UserID    string
	Name      string
	Phone     string
}

func CRMExternalOrderPage(ctx context.Context, sources []CRMOrderSource, offset, size int) ([]model.ExternalOrder, int64, error) {
	query, err := commerceRows(ctx)
	if err != nil || len(sources) == 0 {
		return nil, 0, err
	}
	conditions := make([]clause.Expression, 0, len(sources))
	for _, source := range sources {
		scopeSQL, scopeArgs := integrationGroupCodeScopeSQLWithAlias("", source.Platform)
		vars := append([]any{}, scopeArgs...)
		vars = append(vars, source.AccountID, source.UserID)
		conditions = append(conditions, clause.Expr{
			SQL:  "(" + scopeSQL + " AND source_account_id = ? AND user_id = ?)",
			Vars: vars,
		})
	}
	query = query.Model(&model.ExternalOrder{}).Where(clause.Or(conditions...))
	var total int64
	if err := query.Count(&total).Error; err != nil || int64(offset) >= total {
		return nil, total, err
	}
	var rows []model.ExternalOrder
	err = query.Select("order_id", "group_code AS platform", "source_account_id", "status", "total_amount", "pay_amount", "order_time", "pay_time", "created_at", "items").
		Order("COALESCE(order_time, created_at) DESC, id DESC").Offset(offset).Limit(size).Find(&rows).Error
	return rows, total, err
}

func CRMUnverifiedOrderCount(ctx context.Context, sources []CRMOrderSource) (int64, error) {
	query, err := commerceRows(ctx)
	if err != nil || len(sources) == 0 {
		return 0, err
	}
	conditions := make([]clause.Expression, 0, len(sources))
	for _, source := range sources {
		scopeSQL, scopeArgs := integrationGroupCodeScopeSQLWithAlias("", source.Platform)
		vars := append([]any{}, scopeArgs...)
		vars = append(vars, source.AccountID, source.Phone, source.Phone, source.Name, source.Name, channelgroup.LegacyChannelGroupCode(source.Platform))
		conditions = append(conditions, clause.Expr{
			SQL: "(" + scopeSQL + " AND source_account_id = ? AND ((CAST(? AS text) <> '' AND user_phone = ?) OR (CAST(? AS text) <> '' AND user_name = ?)) AND " +
				"(source_account_id = '' OR COALESCE(user_id, '') = '' OR NOT EXISTS (" +
				"SELECT 1 FROM customer_channels AS binding WHERE binding.tenant_id = external_orders.tenant_id " +
				"AND binding.group_code = ? AND binding.account_id = external_orders.source_account_id " +
				"AND binding.channel_user_id = external_orders.user_id AND binding.deleted_at IS NULL AND binding.is_group = FALSE)))",
			Vars: vars,
		})
	}
	var total int64
	err = query.Model(&model.ExternalOrder{}).Where(clause.Or(conditions...)).Count(&total).Error
	return total, err
}
