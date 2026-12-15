package repository

import (
	"context"
	"errors"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

type CRMDedupeEntity struct {
	ID               int64
	CustomerID       string
	Name             string
	Role             string
	ChannelAccountID *uint
	ContactInfo      string
}

func ListCRMDedupeEntities(ctx context.Context, ids []string, kind string) ([]CRMDedupeEntity, error) {
	tid, ok := tenant.FromContext(ctx)
	if !ok {
		return nil, errors.New("档案查重缺少租户上下文")
	}
	var entity any
	switch kind {
	case "Contact":
		entity = &model.Contact{}
	case "Supplier":
		entity = &model.Supplier{}
	case "ServiceProvider":
		entity = &model.ServiceProvider{}
	default:
		return nil, errors.New("不支持该查重类型")
	}
	var rows []CRMDedupeEntity
	err := dbFromCtx(ctx).Model(entity).Select("id, customer_id, name, role, channel_account_id, contact_info").
		Where("tenant_id = ? AND customer_id IN ? AND deleted_at IS NULL", tid, ids).
		Order("id").Find(&rows).Error
	return rows, err
}
