package repository

import (
	"context"
	"encoding/json"
	"errors"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var errInvalidCustomerOrigin = errors.New("客户来源与当前租户或客户不一致")

func CRMCustomerOrigins(ctx context.Context, customer *model.Customer) ([]model.Customer, error) {
	tid := tenant.WriteTenantID(ctx)
	if customer == nil || tid == 0 || customer.TenantID != tid || customer.ID == "" {
		return nil, errInvalidCustomerOrigin
	}
	if customer.CRMOrigins == "" || customer.CRMOrigins == "[]" {
		return []model.Customer{*customer}, nil
	}
	var origins []model.Customer
	if err := json.Unmarshal([]byte(customer.CRMOrigins), &origins); err != nil || len(origins) == 0 {
		return nil, errInvalidCustomerOrigin
	}
	for i := range origins {
		if origins[i].TenantID != tid || origins[i].ID == "" || origins[i].DeletedAt.Valid {
			return nil, errInvalidCustomerOrigin
		}
	}
	return origins, nil
}

func SaveCRMOrigins(ctx context.Context, primary, secondary *model.Customer) error {
	first, err := CRMCustomerOrigins(ctx, primary)
	if err != nil {
		return err
	}
	second, err := CRMCustomerOrigins(ctx, secondary)
	if err != nil {
		return err
	}
	if primary.CRMProjected || secondary.CRMProjected || primary.ID == secondary.ID {
		return errInvalidCustomerOrigin
	}
	origins := append(first, second...)
	seen := make(map[[3]string]bool, len(origins))
	for i := range origins {
		origin := &origins[i]
		key := [3]string{origin.ID, origin.SourceChannel, origin.SourceAccountID}
		if seen[key] {
			return errInvalidCustomerOrigin
		}
		seen[key] = true
		if origin.FirstTouchAt != nil && (primary.FirstTouchAt == nil || origin.FirstTouchAt.Before(*primary.FirstTouchAt)) {
			primary.FirstTouchAt = origin.FirstTouchAt
		}
		if origin.LastTouchAt != nil && (primary.LastTouchAt == nil || origin.LastTouchAt.After(*primary.LastTouchAt)) {
			primary.LastTouchAt = origin.LastTouchAt
		}
	}
	encoded, err := json.Marshal(origins)
	if err != nil {
		return err
	}
	primary.CRMOrigins = string(encoded)
	return nil
}

func (r *customerRepository) FindMergedOrigin(ctx context.Context, unifiedID string) (*model.Customer, error) {
	tid := tenant.WriteTenantID(ctx)
	if unifiedID == "" || tid == 0 || tenant.IsSystemScope(ctx) {
		return nil, errInvalidCustomerOrigin
	}
	match, err := json.Marshal([]map[string]string{{"unified_id": unifiedID}})
	if err != nil {
		return nil, err
	}
	var rows []model.Customer
	err = dbFromCtx(ctx).Where("tenant_id = ? AND crm_origins <> '[]'::jsonb AND crm_origins @> ?::jsonb", tid, string(match)).Limit(2).Find(&rows).Error
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	if len(rows) != 1 {
		return nil, errInvalidCustomerOrigin
	}
	return &rows[0], nil
}

func (r *customerRepository) UpdateInboundOrigin(ctx context.Context, id string, apply func(*model.Customer) error) (*model.Customer, error) {
	tid := tenant.WriteTenantID(ctx)
	if tid == 0 || id == "" || tenant.IsSystemScope(ctx) {
		return nil, errInvalidCustomerOrigin
	}
	var row model.Customer
	err := dbFromCtx(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND id = ?", tid, id).First(&row).Error; err != nil {
			return err
		}
		if err := apply(&row); err != nil {
			return err
		}
		return tx.Model(&row).Where("tenant_id = ?", tid).Select("name", "source_account_id", "source_channel", "source_conversation_id", "source_message_id", "first_touch_at", "last_touch_at", "custom_attributes", "crm_origins").Updates(&row).Error
	})
	return &row, err
}

func scopedCustomerSources(ctx context.Context, f CustomerScopeFilter) *gorm.DB {
	tid := tenant.WriteTenantID(ctx)
	database := dbFromCtx(ctx)
	standalone := database.Model(&model.Customer{}).Select("customers.*, 0::bigint AS origin_order").Where("customers.tenant_id = ? AND customers.crm_origins = '[]'::jsonb", tid)
	merged := database.Model(&model.Customer{}).
		Joins("CROSS JOIN LATERAL jsonb_array_elements(customers.crm_origins) WITH ORDINALITY AS origin(snapshot, position)").
		Joins(`CROSS JOIN LATERAL jsonb_populate_record(NULL::customers, origin.snapshot || jsonb_build_object(
			'id', customers.id, 'crm_origins', customers.crm_origins, 'deleted_at', NULL,
			'whats_app_phone', origin.snapshot->'whatsapp_phone', 'we_com_external_id', origin.snapshot->'wecom_external_id',
			'tik_tok_open_id', origin.snapshot->'tiktok_open_id', 'custom_attributes', NULL)) AS projected`).
		Select("projected.*, origin.position AS origin_order").
		Where("customers.tenant_id = ? AND customers.crm_origins <> '[]'::jsonb AND projected.tenant_id = customers.tenant_id", tid)
	rows := database.Model(&model.Customer{}).Table("(? UNION ALL ?) AS customers", standalone, merged)
	return applyCustomerScope(rows, f)
}

func scopedCustomerRows(ctx context.Context, f CustomerScopeFilter) *gorm.DB {
	database := dbFromCtx(ctx)
	if !f.RestrictedAccounts && len(f.AccountRules) == 0 && len(f.SourceAccountIDs) == 0 && len(f.Industries) == 0 && f.OwnerUserID == 0 && f.Keyword == "" && f.CompanyID == 0 && f.Tag == "" && f.BusinessType == "" && f.RequirementCategory == "" {
		return applyCustomerScope(database.Model(&model.Customer{}).Where("customers.tenant_id = ?", tenant.WriteTenantID(ctx)), f)
	}
	visible := scopedCustomerSources(ctx, f).Select("DISTINCT ON (customers.id) customers.*").Order("customers.id, customers.origin_order")
	return database.Model(&model.Customer{}).Table("(?) AS customers", visible)
}
