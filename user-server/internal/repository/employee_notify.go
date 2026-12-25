package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	_db "hivemtk-user/internal/pkg/db"
)

type EmployeeNotifyRepository struct {
	db *gorm.DB
}

func NewEmployeeNotifyRepository() *EmployeeNotifyRepository {
	return NewEmployeeNotifyRepositoryWithDB(nil)
}

func NewEmployeeNotifyRepositoryWithDB(db *gorm.DB) *EmployeeNotifyRepository {
	if db == nil {
		db = _db.GetDB()
	}
	return &EmployeeNotifyRepository{db: db}
}

func (r *EmployeeNotifyRepository) dbFor(ctx context.Context) (*gorm.DB, error) {
	if r != nil && r.db != nil {
		return r.db.WithContext(ctx), nil
	}
	if db := _db.GetDB(); db != nil {
		return db.WithContext(ctx), nil
	}
	return nil, ErrLeadNotifyStoreUnavailable
}

func (r *EmployeeNotifyRepository) ListPreferences(ctx context.Context) ([]model.EmployeeNotifyPreference, error) {
	db, err := r.dbFor(ctx)
	if err != nil {
		return nil, err
	}
	tid, err := leadNotifyTenantID(ctx)
	if err != nil {
		return nil, err
	}
	var rows []model.EmployeeNotifyPreference
	err = db.Where("tenant_id = ?", tid).Order("user_id ASC").Find(&rows).Error
	return rows, err
}

func (r *EmployeeNotifyRepository) GetPreference(ctx context.Context, userID uint) (*model.EmployeeNotifyPreference, error) {
	db, err := r.dbFor(ctx)
	if err != nil {
		return nil, err
	}
	tid, err := leadNotifyTenantID(ctx)
	if err != nil {
		return nil, err
	}
	var row model.EmployeeNotifyPreference
	err = db.Where("tenant_id = ? AND user_id = ?", tid, userID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *EmployeeNotifyRepository) UpsertPreference(ctx context.Context, pref *model.EmployeeNotifyPreference) error {
	if pref == nil || pref.UserID == 0 {
		return errors.New("employee notify preference user required")
	}
	db, err := r.dbFor(ctx)
	if err != nil {
		return err
	}
	tid, err := leadNotifyTenantID(ctx)
	if err != nil {
		return err
	}
	pref.TenantID = tid
	pref.UpdatedAt = time.Now()
	return db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "user_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"channels", "event_types", "sender_bindings", "wecom_sender_id", "feishu_sender_id", "telegram_sender_id", "updated_by", "updated_at"}),
	}).Create(pref).Error
}

func (r *EmployeeNotifyRepository) ListTenantSenders(ctx context.Context) ([]model.TenantNotifySender, error) {
	db, err := r.dbFor(ctx)
	if err != nil {
		return nil, err
	}
	tid, err := leadNotifyTenantID(ctx)
	if err != nil {
		return nil, err
	}
	var rows []model.TenantNotifySender
	err = db.Where("tenant_id = ?", tid).Order("group_code ASC").Find(&rows).Error
	return rows, err
}

func (r *EmployeeNotifyRepository) GetTenantSender(ctx context.Context, channel string) (*model.TenantNotifySender, error) {
	db, err := r.dbFor(ctx)
	if err != nil {
		return nil, err
	}
	tid, err := leadNotifyTenantID(ctx)
	if err != nil {
		return nil, err
	}
	var row model.TenantNotifySender
	err = db.Scopes(groupCodeScope(strings.ToLower(strings.TrimSpace(channel)))).Where("tenant_id = ?", tid).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *EmployeeNotifyRepository) UpsertTenantSender(ctx context.Context, sender *model.TenantNotifySender) error {
	if sender == nil || strings.TrimSpace(sender.GroupCode) == "" || sender.PlatformAccountID == 0 {
		return errors.New("tenant notify sender invalid")
	}
	db, err := r.dbFor(ctx)
	if err != nil {
		return err
	}
	tid, err := leadNotifyTenantID(ctx)
	if err != nil {
		return err
	}
	sender.TenantID = tid
	sender.GroupCode = strings.ToLower(strings.TrimSpace(sender.GroupCode))
	sender.UpdatedAt = time.Now()
	return db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "group_code"}},
		DoUpdates: clause.AssignmentColumns([]string{"platform_account_id", "updated_by", "updated_at"}),
	}).Create(sender).Error
}

func (r *EmployeeNotifyRepository) DeleteTenantSender(ctx context.Context, channel string) error {
	db, err := r.dbFor(ctx)
	if err != nil {
		return err
	}
	tid, err := leadNotifyTenantID(ctx)
	if err != nil {
		return err
	}
	return db.Scopes(groupCodeScope(strings.ToLower(strings.TrimSpace(channel)))).Where("tenant_id = ?", tid).Delete(&model.TenantNotifySender{}).Error
}

func notificationGroupSupportsSender(code string) bool {
	seed, ok := channelgroup.SeedByCode(code)
	if !ok {
		return false
	}
	raw, ok := seed.Capabilities[channelgroup.CapabilityNotifySender]
	if !ok {
		return false
	}
	switch value := raw.(type) {
	case bool:
		return value
	case string:
		return strings.EqualFold(strings.TrimSpace(value), "true")
	default:
		return false
	}
}

func (r *EmployeeNotifyRepository) ClearSenderReferences(ctx context.Context, channel string, accountID uint) error {
	normalized, ok := channelgroup.ResolveLegacyChannelGroupCode(channel)
	if !ok || !notificationGroupSupportsSender(normalized) || accountID == 0 {
		return errors.New("employee notify sender reference invalid")
	}
	db, err := r.dbFor(ctx)
	if err != nil {
		return err
	}
	tid, err := leadNotifyTenantID(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Scopes(groupCodeScope(normalized)).Where("tenant_id = ? AND platform_account_id = ?", tid, accountID).Delete(&model.TenantNotifySender{}).Error; err != nil {
			return err
		}
		var preferences []model.EmployeeNotifyPreference
		if err := tx.Where("tenant_id = ?", tid).Find(&preferences).Error; err != nil {
			return err
		}
		for i := range preferences {
			if model.EmployeeNotifySenderBinding(&preferences[i], normalized) != accountID {
				continue
			}
			model.SetEmployeeNotifySenderBinding(&preferences[i], normalized, 0)
			preferences[i].UpdatedAt = time.Now()
			if err := tx.Save(&preferences[i]).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *EmployeeNotifyRepository) ListWeComAccounts(ctx context.Context) ([]model.AdapterAccount, error) {
	db, err := r.dbFor(ctx)
	if err != nil {
		return nil, err
	}
	tid, err := leadNotifyTenantID(ctx)
	if err != nil {
		return nil, err
	}
	var rows []model.AdapterAccount
	err = db.Where("tenant_id = ? AND group_code = ?", tid, "wecom").Order("id ASC").Find(&rows).Error
	return rows, err
}

func (r *EmployeeNotifyRepository) ListFeishuAccounts(ctx context.Context) ([]model.AdapterAccount, error) {
	db, err := r.dbFor(ctx)
	if err != nil {
		return nil, err
	}
	tid, err := leadNotifyTenantID(ctx)
	if err != nil {
		return nil, err
	}
	var rows []model.AdapterAccount
	err = db.Where("tenant_id = ? AND group_code = ?", tid, "feishu").Order("id ASC").Find(&rows).Error
	return rows, err
}

func (r *EmployeeNotifyRepository) ListTelegramAccounts(ctx context.Context) ([]model.AdapterAccount, error) {
	db, err := r.dbFor(ctx)
	if err != nil {
		return nil, err
	}
	tid, err := leadNotifyTenantID(ctx)
	if err != nil {
		return nil, err
	}
	var rows []model.AdapterAccount
	err = db.Where("tenant_id = ? AND group_code = ?", tid, "telegram").Order("id ASC").Find(&rows).Error
	return rows, err
}

func (r *EmployeeNotifyRepository) ListGroupGatePolicys(ctx context.Context) ([]model.GroupGatePolicy, error) {
	db, err := r.dbFor(ctx)
	if err != nil {
		return nil, err
	}
	tid, err := leadNotifyTenantID(ctx)
	if err != nil {
		return nil, err
	}
	var rows []model.GroupGatePolicy
	err = db.Where("tenant_id = ?", tid).Order("id ASC").Find(&rows).Error
	return rows, err
}

func (r *EmployeeNotifyRepository) ListAuthorizedGroupGateMembers(ctx context.Context) ([]model.GroupGateMember, error) {
	db, err := r.dbFor(ctx)
	if err != nil {
		return nil, err
	}
	tid, err := leadNotifyTenantID(ctx)
	if err != nil {
		return nil, err
	}
	var rows []model.GroupGateMember
	err = db.Where("tenant_id = ? AND authorized = ?", tid, true).Order("id ASC").Find(&rows).Error
	return rows, err
}
