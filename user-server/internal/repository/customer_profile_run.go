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

type CustomerProfileRunRepository interface {
	GetByConversation(ctx context.Context, channelAccountID uint, conversationID string) (*model.CustomerProfileRun, error)
	ListByConversationPrefix(ctx context.Context, channelAccountID uint, prefix string) ([]model.CustomerProfileRun, error)
	Upsert(ctx context.Context, run *model.CustomerProfileRun) error
}

type customerProfileRunRepo struct {
	db *gorm.DB
}

func NewCustomerProfileRunRepository() CustomerProfileRunRepository {
	return &customerProfileRunRepo{db: _db.GetDB()}
}

func NewCustomerProfileRunRepositoryWithDB(db *gorm.DB) CustomerProfileRunRepository {
	return &customerProfileRunRepo{db: db}
}

func (r *customerProfileRunRepo) scoped(ctx context.Context) (*gorm.DB, uint, error) {
	if r == nil || r.db == nil {
		return nil, 0, gorm.ErrInvalidDB
	}
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 {
		if tenant.IsMultiTenant() {
			return nil, 0, ErrCustomerProfileTenantRequired
		}
		tid = tenant.DefaultTenantID
	}
	return r.db.WithContext(ctx).Where("tenant_id = ?", tid), tid, nil
}

func (r *customerProfileRunRepo) GetByConversation(ctx context.Context, channelAccountID uint, conversationID string) (*model.CustomerProfileRun, error) {
	q, _, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	var run model.CustomerProfileRun
	err = q.Where("channel_account_id = ? AND conversation_id = ?", channelAccountID, conversationID).First(&run).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &run, nil
}

func (r *customerProfileRunRepo) ListByConversationPrefix(ctx context.Context, channelAccountID uint, prefix string) ([]model.CustomerProfileRun, error) {
	q, _, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	var runs []model.CustomerProfileRun
	if err := q.Where("channel_account_id = ? AND conversation_id LIKE ?", channelAccountID, prefix+"%").Order("id ASC").Find(&runs).Error; err != nil {
		return nil, err
	}
	return runs, nil
}

func (r *customerProfileRunRepo) Upsert(ctx context.Context, run *model.CustomerProfileRun) error {
	_, tid, err := r.scoped(ctx)
	if err != nil {
		return err
	}
	if run == nil {
		return errors.New("运行记录为空")
	}
	run.TenantID = tid
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "tenant_id"}, {Name: "channel_account_id"}, {Name: "conversation_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"group_code", "is_group", "customer_id", "agent_id", "last_message_id",
			"message_count", "status", "tags", "summary", "error", "last_run_at", "updated_at",
		}),
	}).Create(run).Error
}
