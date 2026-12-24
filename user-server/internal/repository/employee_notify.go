package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"hivemtk-user/internal/model"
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
		DoUpdates: clause.AssignmentColumns([]string{"channels", "event_types", "wecom_sender_id", "feishu_sender_id", "telegram_sender_id", "updated_by", "updated_at"}),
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
	err = db.Where("tenant_id = ?", tid).Order("channel ASC").Find(&rows).Error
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
	err = db.Scopes(legacyColumnGroupScope("channel", strings.ToLower(strings.TrimSpace(channel)))).Where("tenant_id = ?", tid).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *EmployeeNotifyRepository) UpsertTenantSender(ctx context.Context, sender *model.TenantNotifySender) error {
	if sender == nil || strings.TrimSpace(sender.Channel) == "" || sender.PlatformAccountID == 0 {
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
	sender.Channel = strings.ToLower(strings.TrimSpace(sender.Channel))
	sender.UpdatedAt = time.Now()
	return db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "channel"}},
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
	return db.Scopes(legacyColumnGroupScope("channel", strings.ToLower(strings.TrimSpace(channel)))).Where("tenant_id = ?", tid).Delete(&model.TenantNotifySender{}).Error
}

var employeeNotifySenderColumns = map[string]string{
	model.LeadNotifyChannelWeCom:    "wecom_sender_id",
	model.LeadNotifyChannelFeishu:   "feishu_sender_id",
	model.LeadNotifyChannelTelegram: "telegram_sender_id",
}

func (r *EmployeeNotifyRepository) ClearSenderReferences(ctx context.Context, channel string, accountID uint) error {
	normalized := strings.ToLower(strings.TrimSpace(channel))
	column, ok := employeeNotifySenderColumns[normalized]
	if !ok || accountID == 0 {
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
		if err := tx.Scopes(legacyColumnGroupScope("channel", normalized)).Where("tenant_id = ? AND platform_account_id = ?", tid, accountID).Delete(&model.TenantNotifySender{}).Error; err != nil {
			return err
		}
		return tx.Model(&model.EmployeeNotifyPreference{}).
			Where("tenant_id = ? AND "+column+" = ?", tid, accountID).
			Updates(map[string]any{column: 0, "updated_at": time.Now()}).Error
	})
}

func (r *EmployeeNotifyRepository) ListWeComAccounts(ctx context.Context) ([]model.WeComAccount, error) {
	db, err := r.dbFor(ctx)
	if err != nil {
		return nil, err
	}
	tid, err := leadNotifyTenantID(ctx)
	if err != nil {
		return nil, err
	}
	var rows []model.WeComAccount
	err = db.Where("tenant_id = ?", tid).Order("id ASC").Find(&rows).Error
	return rows, err
}

func (r *EmployeeNotifyRepository) ListFeishuAccounts(ctx context.Context) ([]model.FeishuAccount, error) {
	db, err := r.dbFor(ctx)
	if err != nil {
		return nil, err
	}
	tid, err := leadNotifyTenantID(ctx)
	if err != nil {
		return nil, err
	}
	var rows []model.FeishuAccount
	err = db.Where("tenant_id = ?", tid).Order("id ASC").Find(&rows).Error
	return rows, err
}

func (r *EmployeeNotifyRepository) ListTelegramAccounts(ctx context.Context) ([]model.TelegramAccount, error) {
	db, err := r.dbFor(ctx)
	if err != nil {
		return nil, err
	}
	tid, err := leadNotifyTenantID(ctx)
	if err != nil {
		return nil, err
	}
	var rows []model.TelegramAccount
	err = db.Where("tenant_id = ?", tid).Order("id ASC").Find(&rows).Error
	return rows, err
}

func (r *EmployeeNotifyRepository) ListTelegramGroupGates(ctx context.Context) ([]model.TelegramGroupGate, error) {
	db, err := r.dbFor(ctx)
	if err != nil {
		return nil, err
	}
	tid, err := leadNotifyTenantID(ctx)
	if err != nil {
		return nil, err
	}
	var rows []model.TelegramGroupGate
	err = db.Where("tenant_id = ?", tid).Order("id ASC").Find(&rows).Error
	return rows, err
}

func (r *EmployeeNotifyRepository) ListAuthorizedTelegramGroupMembers(ctx context.Context) ([]model.TelegramGroupMember, error) {
	db, err := r.dbFor(ctx)
	if err != nil {
		return nil, err
	}
	tid, err := leadNotifyTenantID(ctx)
	if err != nil {
		return nil, err
	}
	var rows []model.TelegramGroupMember
	err = db.Where("tenant_id = ? AND authorized = ?", tid, true).Order("id ASC").Find(&rows).Error
	return rows, err
}
