package repository

import (
	"context"
	"errors"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type LeadNoticeEventRepository interface {
	Create(context.Context, *model.LeadNoticeEvent) (bool, error)
	ByDemand(context.Context, uint, string, string, string) (*model.LeadNoticeEvent, error)
	UpdateStatus(context.Context, uint, string, string) error
}

type leadNoticeEventRepo struct{ db *gorm.DB }

func NewLeadNoticeEventRepository() LeadNoticeEventRepository {
	return NewLeadNoticeEventRepositoryWithDB(_db.GetDB())
}

func NewLeadNoticeEventRepositoryWithDB(db *gorm.DB) LeadNoticeEventRepository {
	return &leadNoticeEventRepo{db: db}
}

func (r *leadNoticeEventRepo) Create(ctx context.Context, event *model.LeadNoticeEvent) (bool, error) {
	tenantID := tenant.WriteTenantID(ctx)
	if r == nil || r.db == nil || event == nil || tenantID == 0 || tenant.IsSystemScope(ctx) || event.TenantID != tenantID ||
		event.DemandID == "" || event.EventID == "" || event.EventType == "" || event.Channel == "" || event.RecipientDigest == "" {
		return false, ErrLeadTenantRequired
	}
	if !r.db.Migrator().HasTable(&model.LeadNoticeEvent{}) {
		return false, nil
	}
	result := dbFromCtx(ctx).WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(event)
	return result.RowsAffected == 1, result.Error
}

func (r *leadNoticeEventRepo) ByDemand(ctx context.Context, tenantID uint, demandID, eventType, channel string) (*model.LeadNoticeEvent, error) {
	if r == nil || r.db == nil || tenantID == 0 || tenant.WriteTenantID(ctx) != tenantID || tenant.IsSystemScope(ctx) {
		return nil, ErrLeadTenantRequired
	}
	if !r.db.Migrator().HasTable(&model.LeadNoticeEvent{}) {
		return nil, nil
	}
	var event model.LeadNoticeEvent
	err := dbFromCtx(ctx).WithContext(ctx).Scopes(legacyColumnGroupScope("channel", channel)).Where("tenant_id = ? AND demand_id = ? AND event_type = ?", tenantID, demandID, eventType).Take(&event).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &event, nil
}

func (r *leadNoticeEventRepo) UpdateStatus(ctx context.Context, tenantID uint, eventID, status string) error {
	if r == nil || r.db == nil || tenantID == 0 || tenant.WriteTenantID(ctx) != tenantID || tenant.IsSystemScope(ctx) || eventID == "" || status == "" {
		return ErrLeadTenantRequired
	}
	if !r.db.Migrator().HasTable(&model.LeadNoticeEvent{}) {
		return nil
	}
	result := dbFromCtx(ctx).WithContext(ctx).Model(&model.LeadNoticeEvent{}).Where("tenant_id = ? AND event_id = ?", tenantID, eventID).Update("status", status)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	return nil
}
