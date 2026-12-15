package repository

import (
	"context"
	"strings"

	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type CRMEntityAccountFilter struct {
	RestrictedAccounts bool
	AccountIDs         []uint
	AllowUnassigned    bool
	Keyword            string
	Tag                string
}

func applyCRMEntityAccounts(q *gorm.DB, filters []CRMEntityAccountFilter) *gorm.DB {
	for _, filter := range filters {
		if keyword := strings.TrimSpace(filter.Keyword); keyword != "" {
			pattern := "%" + keyword + "%"
			q = q.Where("name ILIKE ? OR role ILIKE ? OR remark ILIKE ?", pattern, pattern, pattern)
		}
		if tag := strings.TrimSpace(filter.Tag); tag != "" {
			q = q.Where("EXISTS (SELECT 1 FROM jsonb_array_elements_text(COALESCE(NULLIF(tags, ''), '[]')::jsonb) AS label WHERE lower(label) = lower(?))", tag)
		}
		if !filter.RestrictedAccounts {
			continue
		}
		if filter.AllowUnassigned {
			if len(filter.AccountIDs) == 0 {
				q = q.Where("channel_account_id IS NULL")
			} else {
				q = q.Where("channel_account_id IS NULL OR channel_account_id IN ?", filter.AccountIDs)
			}
		} else if len(filter.AccountIDs) == 0 {
			q = q.Where("1 = 0")
		} else {
			q = q.Where("channel_account_id IN ?", filter.AccountIDs)
		}
	}
	return q
}

func updateCRMEntity(ctx context.Context, entity any, id int64, row any) error {
	updated := dbFromCtx(ctx).Model(entity).
		Where("id = ? AND tenant_id = ? AND deleted_at IS NULL", id, tenant.WriteTenantID(ctx)).
		Select("name", "customer_id", "channel_account_id", "contact_info", "role", "remark", "tags", "source", "source_ref", "updated_by", "updated_at").
		Updates(row)
	return crmEntityWriteResult(updated)
}

func deleteCRMEntity(ctx context.Context, entity any, id int64) error {
	deleted := dbFromCtx(ctx).Model(entity).
		Where("id = ? AND tenant_id = ? AND deleted_at IS NULL", id, tenant.WriteTenantID(ctx)).
		Update("deleted_at", gorm.Expr("now()"))
	return crmEntityWriteResult(deleted)
}

func crmEntityWriteResult(result *gorm.DB) error {
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}
