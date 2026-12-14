package repository

import (
	"context"
	"errors"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

var ErrLeadTenantRequired = errors.New("线索域访问缺少已确认的租户上下文")

type LeadMiningRuleRepository interface {
	List(ctx context.Context) ([]model.LeadMiningRule, error)
	GetByScope(ctx context.Context, scope string, scopeID uint) (*model.LeadMiningRule, error)
	Create(ctx context.Context, m *model.LeadMiningRule) error
	Update(ctx context.Context, id int64, updates map[string]any) error
	Delete(ctx context.Context, id int64) error
}

type leadMiningRuleRepo struct {
	db *gorm.DB
}

func NewLeadMiningRuleRepository() LeadMiningRuleRepository {
	return &leadMiningRuleRepo{db: _db.GetDB()}
}

func NewLeadMiningRuleRepositoryWithDB(db *gorm.DB) LeadMiningRuleRepository {
	return &leadMiningRuleRepo{db: db}
}

func (r *AIAgentRepository) CreateRuleAgent(ctx context.Context, agent *model.AIAgent) error {
	row := struct {
		Agent  *model.AIAgent `gorm:"embedded"`
		Status int            `gorm:"column:status"`
	}{Agent: agent, Status: agent.Status}
	return r.db.WithContext(ctx).Table(agent.TableName()).Create(&row).Error
}

func (r *leadMiningRuleRepo) scoped(ctx context.Context) (*gorm.DB, uint, error) {
	if r == nil || r.db == nil {
		return nil, 0, ErrChannelStoreUnavailable
	}
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 {
		if tenant.IsMultiTenant() {
			return nil, 0, ErrLeadTenantRequired
		}
		tid = tenant.DefaultTenantID
	}
	return r.db.WithContext(ctx).Where("tenant_id = ?", tid), tid, nil
}

func (r *leadMiningRuleRepo) List(ctx context.Context) ([]model.LeadMiningRule, error) {
	q, _, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	var items []model.LeadMiningRule
	err = q.Order("scope ASC, scope_id ASC, id ASC").Find(&items).Error
	return items, err
}

func (r *leadMiningRuleRepo) GetByScope(ctx context.Context, scope string, scopeID uint) (*model.LeadMiningRule, error) {
	q, _, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	var m model.LeadMiningRule
	err = q.Where("scope = ? AND scope_id = ?", scope, scopeID).First(&m).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &m, nil
}

func (r *leadMiningRuleRepo) Create(ctx context.Context, m *model.LeadMiningRule) error {
	_, tid, err := r.scoped(ctx)
	if err != nil {
		return err
	}
	if m == nil {
		return errors.New("规则为空")
	}
	m.TenantID = tid
	row := struct {
		Rule    *model.LeadMiningRule `gorm:"embedded"`
		Enabled bool                  `gorm:"column:enabled"`
	}{Rule: m, Enabled: m.Enabled}
	return r.db.WithContext(ctx).Table(m.TableName()).Create(&row).Error
}

func (r *leadMiningRuleRepo) Update(ctx context.Context, id int64, updates map[string]any) error {
	q, _, err := r.scoped(ctx)
	if err != nil {
		return err
	}
	res := q.Model(&model.LeadMiningRule{}).Where("id = ?", id).Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *leadMiningRuleRepo) Delete(ctx context.Context, id int64) error {
	q, _, err := r.scoped(ctx)
	if err != nil {
		return err
	}
	return q.Where("id = ?", id).Delete(&model.LeadMiningRule{}).Error
}
