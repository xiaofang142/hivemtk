package repository

import (
	"context"
	"strings"

	"gorm.io/gorm"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/sourcechannel"
)

type LeadMiningNotifyRouteRepository struct{}

func NewLeadMiningNotifyRouteRepository() *LeadMiningNotifyRouteRepository {
	return &LeadMiningNotifyRouteRepository{}
}

func (r *LeadMiningNotifyRouteRepository) db(ctx context.Context) *gorm.DB { return dbFromCtx(ctx) }

func (r *LeadMiningNotifyRouteRepository) Create(ctx context.Context, m *model.LeadMiningNotifyRoute) error {
	tid, err := leadNotifyTenantID(ctx)
	if err != nil {
		return err
	}
	if m.TenantID != 0 && m.TenantID != tid {
		return ErrLeadTenantRequired
	}
	m.TenantID = tid
	return r.db(ctx).Create(m).Error
}

func (r *LeadMiningNotifyRouteRepository) List(ctx context.Context, channel, accountID string) ([]model.LeadMiningNotifyRoute, error) {
	q, err := leadNotifyScoped(ctx, r.db(ctx))
	if err != nil {
		return nil, err
	}
	q = q.Model(&model.LeadMiningNotifyRoute{}).Where("deleted_at IS NULL")
	if channel != "" {
		q = q.Scopes(groupCodeScope(channel))
	}
	if accountID != "" {
		q = q.Where("account_id = ?", accountID)
	}
	var items []model.LeadMiningNotifyRoute
	err = q.Order("id desc").Find(&items).Error
	return items, err
}

func (r *LeadMiningNotifyRouteRepository) Delete(ctx context.Context, routeID string) error {
	q, err := leadNotifyScoped(ctx, r.db(ctx))
	if err != nil {
		return err
	}
	return q.Where("route_id = ?", strings.TrimSpace(routeID)).Delete(&model.LeadMiningNotifyRoute{}).Error
}

func (r *LeadMiningNotifyRouteRepository) ListEnabledByAccount(ctx context.Context, channel, accountID string) ([]model.LeadMiningNotifyRoute, error) {
	q, err := leadNotifyScoped(ctx, r.db(ctx))
	if err != nil {
		return nil, err
	}
	q = q.Model(&model.LeadMiningNotifyRoute{}).Where("deleted_at IS NULL AND enabled = true")
	if channel != "" {
		q = q.Where("(group_code = '' OR group_code = ?)", resolvedGroupCode(channel))
	}
	if accountID != "" {
		q = q.Where("(account_id = ? OR account_id = '')", accountID)
	}
	var items []model.LeadMiningNotifyRoute
	err = q.Order("id desc").Find(&items).Error
	return items, err
}

func (r *LeadMiningNotifyRouteRepository) ListByChannelAccount(ctx context.Context, channelAccountID uint, channel string) ([]model.LeadMiningNotifyRoute, error) {
	q, err := leadNotifyScoped(ctx, r.db(ctx))
	if err != nil {
		return nil, err
	}
	q = q.Model(&model.LeadMiningNotifyRoute{}).Where("deleted_at IS NULL AND enabled = true")
	q = q.Where("channel_account_id IN ?", []uint{channelAccountID, 0})
	if channel != "" {
		q = q.Where("(group_code = '' OR group_code = ?)", resolvedGroupCode(channel))
	}
	var items []model.LeadMiningNotifyRoute
	err = q.Order("priority ASC, id ASC").Find(&items).Error
	return items, err
}

func LeadNotifySourceGroupCode(raw string) string {
	return sourcechannel.GroupCode(raw)
}

func (r *LeadMiningNotifyRouteRepository) GetByRouteID(ctx context.Context, routeID string) (*model.LeadMiningNotifyRoute, error) {
	q, err := leadNotifyScoped(ctx, r.db(ctx))
	if err != nil {
		return nil, err
	}
	var route model.LeadMiningNotifyRoute
	if err := q.Where("route_id = ? AND deleted_at IS NULL", strings.TrimSpace(routeID)).First(&route).Error; err != nil {
		return nil, err
	}
	return &route, nil
}

func (r *LeadMiningNotifyRouteRepository) AppendDeliveryRecords(ctx context.Context, routeID, records string) error {
	q, err := leadNotifyScoped(ctx, r.db(ctx))
	if err != nil {
		return err
	}
	return _db.EnsureAffected(q.Model(&model.LeadMiningNotifyRoute{}).
		Where("route_id = ?", routeID).
		Update("delivery_records", gorm.Expr(
			"CASE WHEN jsonb_typeof(COALESCE(delivery_records, '[]'::jsonb)) = 'array' "+
				"THEN (COALESCE(delivery_records, '[]'::jsonb) || ?::jsonb) "+
				"ELSE ?::jsonb END",
			records, records,
		)))
}

func leadNotifyScoped(ctx context.Context, db *gorm.DB) (*gorm.DB, error) {
	tid, err := leadNotifyTenantID(ctx)
	if err != nil {
		return nil, err
	}
	return db.Where("tenant_id = ?", tid), nil
}
