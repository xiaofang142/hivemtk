package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

// WeComAccountRepository 企业微信账号仓库
type WeComAccountRepository struct {
	db *gorm.DB
}

// NewWeComAccountRepository 创建企业微信账号仓库
func NewWeComAccountRepository() *WeComAccountRepository {
	return &WeComAccountRepository{
		db: _db.GetDB(),
	}
}

// SetDB 注入 db（用于测试）
func (r *WeComAccountRepository) SetDB(ctx context.Context, db *gorm.DB) {
	if db != nil {
		r.db = db
	}
}

// Create 创建账号
func (r *WeComAccountRepository) Create(ctx context.Context, account *model.WeComAccount) error {
	return r.db.WithContext(ctx).Create(account).Error
}

// GetByID 根据 ID 获取账号
func (r *WeComAccountRepository) GetByID(ctx context.Context, id uint) (*model.WeComAccount, error) {
	var account model.WeComAccount
	tenantID := tenant.WriteTenantID(ctx)
	if tenantID == 0 || id == 0 {
		return nil, ErrPlatformAccountIdentity
	}
	err := r.db.WithContext(ctx).Where("tenant_id = ?", tenantID).First(&account, id).Error
	return &account, err
}

func (r *WeComAccountRepository) UpdateApplication(ctx context.Context, account *model.WeComAccount, resetToken bool) error {
	if account == nil || account.ID == 0 || account.TenantID == 0 || account.TenantID != tenant.WriteTenantID(ctx) {
		return ErrPlatformAccountIdentity
	}
	fields := []string{"corp_id", "corp_secret", "agent_id", "agent_secret", "callback_token", "encoding_aes_key", "webhook_enabled", "ai_agent_enabled", "webhook_path", "status", "updated_at"}
	if resetToken {
		fields = append(fields, "access_token", "token_expires")
	}
	return _db.EnsureAffected(r.db.WithContext(ctx).Model(account).Where("tenant_id = ?", account.TenantID).Select(fields).Updates(account))
}

func (r *WeComAccountRepository) StoreApplicationToken(ctx context.Context, account *model.WeComAccount, token string, expires time.Time) error {
	if account == nil || account.ID == 0 || account.TenantID == 0 || account.TenantID != tenant.WriteTenantID(ctx) {
		return ErrPlatformAccountIdentity
	}
	return _db.EnsureAffected(r.db.WithContext(ctx).Model(&model.WeComAccount{}).
		Where("tenant_id = ? AND id = ? AND corp_id = ? AND agent_id = ? AND corp_secret = ? AND COALESCE(agent_secret, '') = ?", account.TenantID, account.ID, account.CorpID, account.AgentID, account.CorpSecret, account.AgentSecret).
		Updates(map[string]any{"access_token": token, "token_expires": expires}))
}

func (r *WeComAccountRepository) GetByMerchant(ctx context.Context) ([]*model.WeComAccount, error) {
	var accounts []*model.WeComAccount
	err := r.db.WithContext(ctx).
		Where("tenant_id = ?", tenant.WriteTenantID(ctx)).
		Find(&accounts).Error
	return accounts, err
}

// Update 整行回写账号。
//
// 走 db.SaveWholeRow：裸 Save 命中 0 行会回退成 INSERT。唯一调用方 UpdateAccount
// 是 Get 后改字段再回写，若账号在窗口期被删，裸 Save 会把它按原 id 插回——
// 而其回调配置（CallbackToken/EncodingAESKey）可能已被新账号占用。
func (r *WeComAccountRepository) Update(ctx context.Context, account *model.WeComAccount) error {
	if account == nil || account.ID == 0 {
		return errors.New("wecom account: 缺主键，不能整行回写")
	}
	return _db.SaveWholeRow(r.db.WithContext(ctx), account)
}

// UpdateToken 更新访问令牌。0 行 ⇒ ErrRecordNotFound（给已删账号刷令牌不该静默成功，
// 否则同步循环拿着失效 token 每 5 分钟失败一次却查不到原因）。
func (r *WeComAccountRepository) UpdateToken(ctx context.Context, id uint, token string, expires time.Time) error {
	return _db.EnsureAffected(r.db.WithContext(ctx).Model(&model.WeComAccount{}).Where("tenant_id = ? AND id = ?", tenant.WriteTenantID(ctx), id).
		Updates(map[string]any{
			"access_token":  token,
			"token_expires": expires,
		}))
}

// Delete 删除账号。0 行 ⇒ ErrRecordNotFound。
func (r *WeComAccountRepository) Delete(ctx context.Context, id uint) error {
	return _db.EnsureAffected(r.db.WithContext(ctx).Where("tenant_id = ?", tenant.WriteTenantID(ctx)).Delete(&model.WeComAccount{}, id))
}

// UpdateSyncTime 更新同步时间。0 行 ⇒ ErrRecordNotFound（同 UpdateToken）。
func (r *WeComAccountRepository) UpdateSyncTime(ctx context.Context, id uint) error {
	now := make(map[string]any)
	now["last_sync_at"] = gorm.Expr("NOW()")
	return _db.EnsureAffected(r.db.WithContext(ctx).Model(&model.WeComAccount{}).Where("id = ?", id).Updates(now))
}

// FindByRiskLevels 按风险等级列表筛选账号（私域独立部署：无 merchant_id）
func (r *WeComAccountRepository) FindByRiskLevels(ctx context.Context, riskLevels []string) ([]model.WeComAccount, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	if len(riskLevels) == 0 {
		return nil, nil
	}
	var accounts []model.WeComAccount
	err := r.db.WithContext(ctx).Where("tenant_id = ? AND risk_level IN ?", tenant.WriteTenantID(ctx), riskLevels).Find(&accounts).Error
	return accounts, err
}

// FindHealthyAccounts 查询非排除登录状态且风险等级在指定范围内的账号
// excludeLoginStates: 需要排除的登录状态（如 banned/offline）
func (r *WeComAccountRepository) FindHealthyAccounts(ctx context.Context, riskLevels []string, excludeLoginStates []string) ([]model.WeComAccount, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	if len(riskLevels) == 0 {
		return nil, nil
	}
	q := r.db.WithContext(ctx).Model(&model.WeComAccount{}).Where("tenant_id = ? AND status = ? AND risk_level IN ?", tenant.WriteTenantID(ctx), 1, riskLevels)
	if len(excludeLoginStates) > 0 {
		q = q.Where("login_state NOT IN ?", excludeLoginStates)
	}
	var accounts []model.WeComAccount
	err := q.Find(&accounts).Error
	return accounts, err
}

// FindActiveAccounts 查找 status=1 且 login_state != banned 的账号（降级选号用）。
//
// 场景：SelectHealthyAccount 找不到健康账号时，降级返回任何已启用、未封禁的账号，
// 避免整体失败。返回的结果按 id ASC 排序，保证选号稳定。
func (r *WeComAccountRepository) FindActiveAccounts(ctx context.Context) ([]model.WeComAccount, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	var accounts []model.WeComAccount
	err := r.db.WithContext(ctx).Model(&model.WeComAccount{}).
		Where("tenant_id = ? AND status = ? AND login_state != ?", tenant.WriteTenantID(ctx), 1, "banned").
		Order("id ASC").
		Find(&accounts).Error
	return accounts, err
}

// WeComAccountHealthRepository 企业微信账号健康度仓库
type WeComAccountHealthRepository struct {
	db *gorm.DB
}

// NewWeComAccountHealthRepository 创建企业微信账号健康度仓库（绑定全局 DB）
func NewWeComAccountHealthRepository() *WeComAccountHealthRepository {
	return &WeComAccountHealthRepository{
		db: _db.GetDB(),
	}
}

// NewWeComAccountHealthRepositoryWithDB 创建指定数据库连接的健康度仓库
func NewWeComAccountHealthRepositoryWithDB(db *gorm.DB) *WeComAccountHealthRepository {
	return &WeComAccountHealthRepository{db: db}
}

// SetDB 注入 db（用于测试）
func (r *WeComAccountHealthRepository) SetDB(ctx context.Context, db *gorm.DB) {
	if db != nil {
		r.db = db
	}
}

// Create 创建健康度记录
func (r *WeComAccountHealthRepository) Create(ctx context.Context, rec *model.WeComAccountHealth) error {
	if r == nil || r.db == nil {
		return fmt.Errorf("health repo is nil")
	}
	return r.db.WithContext(ctx).Create(rec).Error
}

// GetLatestByAccountID 获取账号最新健康度记录
func (r *WeComAccountHealthRepository) GetLatestByAccountID(ctx context.Context, accountID uint) (*model.WeComAccountHealth, error) {
	if r == nil || r.db == nil {
		return nil, gorm.ErrRecordNotFound
	}
	var rec model.WeComAccountHealth
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND account_id = ?", tenant.WriteTenantID(ctx), accountID).
		Order("reported_at DESC, id DESC").
		First(&rec).Error
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

// ListByAccountIDPaged 分页列出账号健康度历史（按 reported_at DESC）
func (r *WeComAccountHealthRepository) ListByAccountIDPaged(ctx context.Context, accountID uint, page, pageSize int) ([]model.WeComAccountHealth, int64, error) {
	if r == nil || r.db == nil {
		return nil, 0, nil
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 200 {
		pageSize = 20
	}
	var total int64
	q := r.db.WithContext(ctx).Model(&model.WeComAccountHealth{}).Where("tenant_id = ? AND account_id = ?", tenant.WriteTenantID(ctx), accountID)
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var items []model.WeComAccountHealth
	err := q.Order("reported_at DESC, id DESC").
		Offset((page - 1) * pageSize).
		Limit(pageSize).
		Find(&items).Error
	return items, total, err
}

// UpdateFields 按 ID 更新指定字段（map 形式，支持 gorm.Expr）
// 服务于 WeComAccountHealthService.IncrementSentCount / syncAccountState 等场景
func (r *WeComAccountRepository) UpdateFields(ctx context.Context, id uint, fields map[string]any) error {
	if r == nil || r.db == nil {
		return fmt.Errorf("wecom account repo is nil")
	}
	if len(fields) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).Model(&model.WeComAccount{}).
		Where("tenant_id = ? AND id = ?", tenant.WriteTenantID(ctx), id).
		Updates(fields).Error
}

func (r *WeComAccountRepository) UpdateAllFields(ctx context.Context, fields map[string]any) (int64, error) {
	if r == nil || r.db == nil {
		return 0, fmt.Errorf("wecom account repo is nil")
	}
	if len(fields) == 0 {
		return 0, nil
	}
	res := r.db.WithContext(ctx).Model(&model.WeComAccount{}).
		Where("tenant_id = ?", tenant.WriteTenantID(ctx)).
		Updates(fields)
	if res.Error != nil {
		return 0, res.Error
	}
	return res.RowsAffected, nil
}

// ListAllOrderByIDDesc 列出所有账号（按 ID DESC 排序）
// 服务于 WeComAccountHealthService.GetHealthSummary / WeComIntegrationService.ListAccountsWithHealth
func (r *WeComAccountRepository) ListAllOrderByIDDesc(ctx context.Context) ([]model.WeComAccount, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	var accounts []model.WeComAccount
	err := r.db.WithContext(ctx).Where("tenant_id = ?", tenant.WriteTenantID(ctx)).Order("id DESC").Find(&accounts).Error
	return accounts, err
}
