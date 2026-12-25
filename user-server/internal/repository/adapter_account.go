package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrAdapterAccountNotFound = errors.New("adapter account not found")
var ErrAdapterAccountConflict = errors.New("该企业的适配器账号已配置")

type AdapterAccountRepository struct {
	db        *gorm.DB
	groupCode string
}

func NewAdapterAccountRepository(groupCode string) *AdapterAccountRepository {
	return &AdapterAccountRepository{db: _db.GetDB(), groupCode: groupCode}
}

func NewAdapterAccountRepositoryWithDB(groupCode string, db *gorm.DB) *AdapterAccountRepository {
	return &AdapterAccountRepository{db: db, groupCode: groupCode}
}

func (r *AdapterAccountRepository) SetDB(_ context.Context, db *gorm.DB) {
	if r != nil && db != nil {
		r.db = db
	}
}

func (r *AdapterAccountRepository) SetGroupCode(groupCode string) {
	if r != nil {
		r.groupCode = groupCode
	}
}

func (r *AdapterAccountRepository) GetDB(context.Context) *gorm.DB {
	if r == nil {
		return nil
	}
	return r.db
}

func (r *AdapterAccountRepository) GroupCode() string {
	if r == nil {
		return ""
	}
	return r.groupCode
}

func (r *AdapterAccountRepository) scoped(ctx context.Context) (*gorm.DB, error) {
	if r == nil || r.db == nil {
		return nil, gorm.ErrInvalidDB
	}
	if r.groupCode == "wecomcs" {
		tid, ok := tenant.FromContext(ctx)
		if !ok || tid == 0 || tenant.IsSystemScope(ctx) {
			return nil, ErrPlatformAccountIdentity
		}
	}
	q := r.db.WithContext(ctx).Model(&model.AdapterAccount{})
	if r.groupCode != "" {
		q = q.Where("group_code = ?", r.groupCode)
	}
	if tid, ok := tenant.FromContext(ctx); ok && tid != 0 && !tenant.IsSystemScope(ctx) {
		q = q.Where("tenant_id = ?", tid)
	} else if r.groupCode == "wecomcs" {
		tid, _ := tenant.FromContext(ctx)
		q = q.Where("tenant_id = ?", tid)
	}
	return q, nil
}

func (r *AdapterAccountRepository) bindAccount(acc *model.AdapterAccount) {
	if acc == nil {
		return
	}
	if r != nil && r.groupCode != "" {
		acc.GroupCode = r.groupCode
	}
	if acc.TenantID == 0 {
		acc.TenantID = tenant.DefaultTenantID
	}
}

func (r *AdapterAccountRepository) Create(ctx context.Context, acc *model.AdapterAccount) error {
	if r == nil || r.db == nil {
		return gorm.ErrInvalidDB
	}
	if acc == nil {
		return errors.New("adapter account is nil")
	}
	r.bindAccount(acc)
	if acc.GroupCode == "" {
		return errors.New("adapter account group code required")
	}
	return r.db.WithContext(ctx).Create(acc).Error
}

func (r *AdapterAccountRepository) GetByID(ctx context.Context, id uint) (*model.AdapterAccount, error) {
	q, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	var acc model.AdapterAccount
	if err := q.Where("id = ?", id).First(&acc).Error; err != nil {
		return nil, err
	}
	return &acc, nil
}

func (r *AdapterAccountRepository) GetByConfig(ctx context.Context, key, value string) (*model.AdapterAccount, error) {
	q, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	var acc model.AdapterAccount
	if err := q.Where("config ->> ? = ?", key, value).First(&acc).Error; err != nil {
		return nil, err
	}
	return &acc, nil
}

func (r *AdapterAccountRepository) GetByPhoneNumberID(ctx context.Context, phoneID string) (*model.AdapterAccount, error) {
	return r.GetByConfig(ctx, "phone_number_id", phoneID)
}

func (r *AdapterAccountRepository) GetActiveByCorpOpenKfID(ctx context.Context, corpID, openKfID string) (*model.AdapterAccount, error) {
	q, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	var acc model.AdapterAccount
	if err := q.Where("status = 1 AND config ->> 'corp_id' = ? AND config ->> 'open_kfid' = ?", corpID, openKfID).First(&acc).Error; err != nil {
		return nil, err
	}
	return &acc, nil
}

func (r *AdapterAccountRepository) List(ctx context.Context) ([]model.AdapterAccount, error) {
	q, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	var accs []model.AdapterAccount
	if err := q.Order("id ASC").Find(&accs).Error; err != nil {
		return nil, err
	}
	return accs, nil
}

func (r *AdapterAccountRepository) GetAll(ctx context.Context) ([]*model.AdapterAccount, error) {
	q, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	var accs []*model.AdapterAccount
	if err := q.Order("id DESC").Find(&accs).Error; err != nil {
		return nil, err
	}
	return accs, nil
}

func (r *AdapterAccountRepository) ListAll(ctx context.Context) ([]model.AdapterAccount, error) {
	q, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	var accs []model.AdapterAccount
	if err := q.Order("id DESC").Limit(200).Find(&accs).Error; err != nil {
		return nil, err
	}
	return accs, nil
}

func (r *AdapterAccountRepository) ListAllOrderByIDDesc(ctx context.Context) ([]model.AdapterAccount, error) {
	q, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	var accs []model.AdapterAccount
	if err := q.Order("id DESC").Find(&accs).Error; err != nil {
		return nil, err
	}
	return accs, nil
}

func (r *AdapterAccountRepository) ListActive(ctx context.Context) ([]*model.AdapterAccount, error) {
	q, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	var accs []*model.AdapterAccount
	if err := q.Where("status = ?", 1).Order("id ASC").Find(&accs).Error; err != nil {
		return nil, err
	}
	return accs, nil
}

func (r *AdapterAccountRepository) Update(ctx context.Context, acc *model.AdapterAccount) error {
	if r == nil || r.db == nil {
		return gorm.ErrInvalidDB
	}
	if acc == nil || acc.ID == 0 {
		return errors.New("adapter account id required")
	}
	if acc.GroupCode == "" {
		r.bindAccount(acc)
	}
	return saveWholeRow(r.db.WithContext(ctx), acc)
}

func (r *AdapterAccountRepository) Delete(ctx context.Context, id uint) error {
	if r == nil || r.db == nil {
		return gorm.ErrInvalidDB
	}
	q, err := r.scoped(ctx)
	if err != nil {
		return err
	}
	res := q.Where("id = ?", id).Delete(&model.AdapterAccount{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrAdapterAccountNotFound
	}
	return nil
}

func (r *AdapterAccountRepository) DeleteByID(ctx context.Context, id uint) error {
	return r.Delete(ctx, id)
}

func (r *AdapterAccountRepository) FindByID(ctx context.Context, id uint) (*model.AdapterAccount, error) {
	return r.GetByID(ctx, id)
}

func (r *AdapterAccountRepository) GetFirst(ctx context.Context) (*model.AdapterAccount, error) {
	q, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	var acc model.AdapterAccount
	if err := q.Order("id ASC").First(&acc).Error; err != nil {
		return nil, err
	}
	return &acc, nil
}

func (r *AdapterAccountRepository) GetFirstEnabled(ctx context.Context) (*model.AdapterAccount, error) {
	q, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	var acc model.AdapterAccount
	query := q.Where("status = ?", 1)
	if r.groupCode == "feishu" {
		query = query.Where("webhook_enabled = ?", true)
	}
	if err := query.Order("id ASC").First(&acc).Error; err != nil {
		return nil, err
	}
	return &acc, nil
}

func (r *AdapterAccountRepository) GetFirstActive(ctx context.Context) (*model.AdapterAccount, error) {
	q, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	var acc model.AdapterAccount
	query := q.Where("status = ? AND COALESCE(config ->> 'app_id', '') <> '' AND COALESCE(config ->> 'app_secret', '') <> ''", 1)
	if err := query.Order("id ASC").First(&acc).Error; err != nil {
		return nil, err
	}
	return &acc, nil
}

func (r *AdapterAccountRepository) UpdateToken(ctx context.Context, id uint, token string, expires *time.Time) error {
	q, err := r.scoped(ctx)
	if err != nil {
		return err
	}
	updates := map[string]any{"access_token": token}
	if expires != nil {
		updates["token_expires"] = *expires
	} else {
		updates["token_expires"] = nil
	}
	res := q.Where("id = ?", id).Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *AdapterAccountRepository) StoreApplicationToken(ctx context.Context, account *model.AdapterAccount, token string, expires time.Time) error {
	if account == nil || account.ID == 0 || account.TenantID == 0 {
		return ErrPlatformAccountIdentity
	}
	q, err := r.scoped(ctx)
	if err != nil {
		return err
	}
	res := q.Where("id = ? AND tenant_id = ? AND config ->> 'corp_id' = ? AND (config ->> 'agent_id')::bigint = ? AND config ->> 'corp_secret' = ? AND COALESCE(config ->> 'agent_secret', '') = ?",
		account.ID, account.TenantID, account.CorpID, account.AgentID, account.CorpSecret, account.AgentSecret).
		Updates(map[string]any{"access_token": token, "token_expires": expires})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	account.AccessToken = token
	account.TokenExpires = &expires
	return nil
}

func (r *AdapterAccountRepository) UpdateApplication(ctx context.Context, account *model.AdapterAccount, resetToken bool) error {
	if account == nil || account.ID == 0 {
		return ErrPlatformAccountIdentity
	}
	if resetToken {
		account.AccessToken = ""
		account.TokenExpires = nil
	}
	return r.Update(ctx, account)
}

func (r *AdapterAccountRepository) UpdateCredentials(ctx context.Context, acc *model.AdapterAccount) error {
	if acc == nil || acc.ID == 0 {
		return ErrAdapterAccountNotFound
	}
	if r == nil || r.db == nil {
		return gorm.ErrInvalidDB
	}
	q, err := r.scoped(ctx)
	if err != nil {
		return err
	}
	updates := map[string]any{
		"config":     gorm.Expr("config || ?::jsonb", buildAdapterConfigJSON(acc)),
		"updated_at": time.Now(),
	}
	if acc.LifecycleStatus != "" {
		if acc.Status == 0 && acc.LifecycleStatus == "active" {
			acc.Status = 1
		}
		updates["status"] = acc.Status
	}
	res := q.Where("id = ?", acc.ID).Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrAdapterAccountNotFound
	}
	return nil
}

func (r *AdapterAccountRepository) UpdateFields(ctx context.Context, id uint, fields map[string]any) error {
	if len(fields) == 0 {
		return nil
	}
	q, err := r.scoped(ctx)
	if err != nil {
		return err
	}
	return q.Where("id = ?", id).Updates(fields).Error
}

func (r *AdapterAccountRepository) UpdateAllFields(ctx context.Context, fields map[string]any) (int64, error) {
	if len(fields) == 0 {
		return 0, nil
	}
	q, err := r.scoped(ctx)
	if err != nil {
		return 0, err
	}
	res := q.Updates(fields)
	if res.Error != nil {
		return 0, res.Error
	}
	return res.RowsAffected, nil
}

func (r *AdapterAccountRepository) UpdateSyncTime(ctx context.Context, id uint) error {
	q, err := r.scoped(ctx)
	if err != nil {
		return err
	}
	res := q.Where("id = ?", id).Updates(map[string]any{"last_sync_at": gorm.Expr("NOW()")})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *AdapterAccountRepository) UpdateSyncCursor(ctx context.Context, id uint, cursor string) error {
	q, err := r.scoped(ctx)
	if err != nil {
		return err
	}
	res := q.Where("id = ? AND status = ?", id, 1).Updates(map[string]any{"sync_cursor": cursor, "cursor_updated_at": gorm.Expr("now()")})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *AdapterAccountRepository) GetByMerchant(ctx context.Context) ([]*model.AdapterAccount, error) {
	q, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	var accs []*model.AdapterAccount
	if err := q.Find(&accs).Error; err != nil {
		return nil, err
	}
	return accs, nil
}

func (r *AdapterAccountRepository) FindByRiskLevels(ctx context.Context, riskLevels []string) ([]model.AdapterAccount, error) {
	if len(riskLevels) == 0 {
		return nil, nil
	}
	q, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	var accs []model.AdapterAccount
	if err := q.Where("risk_level IN ?", riskLevels).Find(&accs).Error; err != nil {
		return nil, err
	}
	return accs, nil
}

func (r *AdapterAccountRepository) FindHealthyAccounts(ctx context.Context, riskLevels []string, excludeLoginStates []string) ([]model.AdapterAccount, error) {
	if len(riskLevels) == 0 {
		return nil, nil
	}
	q, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	query := q.Where("status = ? AND risk_level IN ?", 1, riskLevels)
	if len(excludeLoginStates) > 0 {
		query = query.Where("login_state NOT IN ?", excludeLoginStates)
	}
	var accs []model.AdapterAccount
	if err := query.Find(&accs).Error; err != nil {
		return nil, err
	}
	return accs, nil
}

func (r *AdapterAccountRepository) FindActiveAccounts(ctx context.Context) ([]model.AdapterAccount, error) {
	q, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	var accs []model.AdapterAccount
	if err := q.Where("status = ? AND login_state <> ?", 1, "banned").Order("id ASC").Find(&accs).Error; err != nil {
		return nil, err
	}
	return accs, nil
}

func (r *AdapterAccountRepository) ConsumeQuotaAtomic(ctx context.Context, id uint, count int) (bool, error) {
	if r == nil || r.db == nil {
		return false, fmt.Errorf("adapter account repo is nil")
	}
	if id == 0 || count <= 0 {
		return false, nil
	}
	q, err := r.scoped(ctx)
	if err != nil {
		return false, err
	}
	res := q.Where("id = ? AND status = 1 AND login_state <> ? AND daily_msg_used + ? <= daily_msg_quota", id, "banned", count).
		Updates(map[string]any{
			"daily_msg_used": gorm.Expr("daily_msg_used + ?", count),
			"total_sent":     gorm.Expr("total_sent + ?", count),
			"last_active_at": time.Now(),
		})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

func (r *AdapterAccountRepository) ReleaseApplicationQuota(ctx context.Context, id uint) error {
	q, err := r.scoped(ctx)
	if err != nil {
		return err
	}
	return q.Where("id = ?", id).Updates(map[string]any{
		"daily_msg_used": gorm.Expr("GREATEST(daily_msg_used - 1, 0)"),
		"total_sent":     gorm.Expr("GREATEST(total_sent - 1, 0)"),
	}).Error
}

func (r *AdapterAccountRepository) ListConfigured(ctx context.Context) ([]model.AdapterAccount, error) {
	q, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	var accounts []model.AdapterAccount
	if err := q.Order("id ASC").Find(&accounts).Error; err != nil {
		return nil, err
	}
	return accounts, nil
}

func (r *AdapterAccountRepository) GetConfigured(ctx context.Context, id uint) (*model.AdapterAccount, error) {
	acc, err := r.GetByID(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrAdapterAccountNotFound
	}
	return acc, err
}

var adapterAccountRealColumns = map[string]bool{
	"status": true, "ai_agent_enabled": true, "webhook_enabled": true, "account_name": true,
	"owner_user_id": true, "last_sync_at": true, "last_error_at": true, "last_error_msg": true,
	"login_state": true, "risk_level": true, "daily_msg_quota": true, "daily_msg_used": true,
	"quota_reset_at": true, "weight": true, "last_active_at": true, "total_sent": true,
	"total_received": true, "error_count": true, "polling_owner": true, "polling_heartbeat_at": true,
	"sync_cursor": true, "cursor_updated_at": true, "last_online_at": true,
	"access_token": true, "token_expires": true,
}

func (r *AdapterAccountRepository) UpdateConfiguration(ctx context.Context, id uint, changes map[string]any) (*model.AdapterAccount, error) {
	q, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	realUpdates := map[string]any{}
	configUpdates := map[string]any{}
	for key, value := range changes {
		if adapterAccountRealColumns[key] {
			realUpdates[key] = value
		} else {
			configUpdates[key] = value
		}
	}
	if len(configUpdates) > 0 {
		payload, merr := json.Marshal(configUpdates)
		if merr != nil {
			return nil, merr
		}
		realUpdates["config"] = gorm.Expr("COALESCE(config, '{}'::jsonb) || ?::jsonb", string(payload))
	}
	realUpdates["updated_at"] = time.Now()
	res := q.Where("id = ?", id).Updates(realUpdates)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, ErrAdapterAccountNotFound
	}
	var account model.AdapterAccount
	if err := r.db.WithContext(ctx).Where("group_code = ? AND id = ?", r.groupCode, id).First(&account).Error; err != nil {
		return nil, err
	}
	return &account, nil
}

func (r *AdapterAccountRepository) DeleteConfigured(ctx context.Context, id uint) error {
	return r.Delete(ctx, id)
}

func (r *AdapterAccountRepository) ExistsByConfig(ctx context.Context, key, value string) (bool, error) {
	q, err := r.scoped(ctx)
	if err != nil {
		return false, err
	}
	var count int64
	if err := q.Where("config ->> ? = ?", key, value).Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func (r *AdapterAccountRepository) CreateLinked(ctx context.Context, account *model.AdapterAccount) (*model.ChannelAccount, error) {
	tenantID, err := platformAccountTenant(ctx)
	if err != nil {
		return nil, err
	}
	if account == nil {
		return nil, errors.New("adapter account is nil")
	}
	account.TenantID = tenantID
	account.GroupCode = r.groupCode
	var linked *model.ChannelAccount
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		catalog := tx.WithContext(tenant.WithSystemScope(ctx))
		now := time.Now()
		if err := catalog.Model(&model.Channel{}).Clauses(clause.OnConflict{DoNothing: true}).Create(map[string]any{
			"tenant_id": ChannelGlobalTenantID, "code": model.ChannelWeComCS, "type": "dm", "enabled": true, "name": "企业微信客服", "created_at": now, "updated_at": now,
		}).Error; err != nil {
			return err
		}
		var channel model.Channel
		if err := catalog.Clauses(clause.Locking{Strength: "UPDATE"}).Where("code = ? AND tenant_id IN ?", model.ChannelWeComCS, []uint{ChannelGlobalTenantID, tenantID}).Take(&channel).Error; err != nil {
			return err
		}
		var existing int64
		if err := tx.Model(&model.AdapterAccount{}).
			Where("tenant_id = ? AND group_code = ? AND config ->> 'corp_id' = ? AND config ->> 'open_kfid' = ?", tenantID, r.groupCode, account.CorpID, account.OpenKfID).
			Count(&existing).Error; err != nil {
			return err
		}
		if existing > 0 {
			return ErrAdapterAccountConflict
		}
		if err := tx.Create(account).Error; err != nil {
			return err
		}
		linked, err = NewPlatformChannelAccountRepositoryWithDB(tx).Resolve(ctx, model.ChannelWeComCS, strconv.FormatUint(uint64(account.ID), 10))
		return err
	})
	return linked, err
}

func buildAdapterConfigJSON(acc *model.AdapterAccount) string {
	return adapterConfigJSON(acc)
}

func adapterConfigJSON(acc *model.AdapterAccount) string {
	if acc == nil {
		return "{}"
	}
	probe := *acc
	probe.Config = nil
	_ = probe.BeforeSave(nil)
	payload := map[string]any{}
	if probe.Config != nil {
		payload = map[string]any(probe.Config)
	}
	encoded, err := jsonMarshal(payload)
	if err != nil || len(encoded) == 0 {
		return "{}"
	}
	return string(encoded)
}

func jsonMarshal(v any) ([]byte, error) {
	return json.Marshal(v)
}

func parseUintAccountID(raw string) (uint, bool) {
	id, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || id == 0 {
		return 0, false
	}
	return uint(id), true
}
