package migrations

import (
	"context"
	"fmt"
	"strings"

	"gorm.io/gorm"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

type EmployeeNotifySenderBindingMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*EmployeeNotifySenderBindingMigration)(nil)

func NewEmployeeNotifySenderBindingMigration(db *gorm.DB) *EmployeeNotifySenderBindingMigration {
	return &EmployeeNotifySenderBindingMigration{db: db}
}

func (*EmployeeNotifySenderBindingMigration) Version() string { return "v3.160.0" }

func (*EmployeeNotifySenderBindingMigration) Name() string { return "employee_notify_sender_binding" }

func (*EmployeeNotifySenderBindingMigration) Description() string {
	return "员工通知偏好增加发送平台账号字段并按租户默认发送账号回填"
}

func (m *EmployeeNotifySenderBindingMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("employee notify sender binding migration: db is nil")
	}
	return m.db.WithContext(tenant.WithSystemScope(ctx)).Transaction(func(tx *gorm.DB) error {
		if err := tx.AutoMigrate(&model.EmployeeNotifyPreference{}); err != nil {
			return err
		}
		columns := []struct {
			column  string
			channel string
		}{
			{column: "wecom_sender_id", channel: model.LeadNotifyChannelWeCom},
			{column: "feishu_sender_id", channel: model.LeadNotifyChannelFeishu},
			{column: "telegram_sender_id", channel: model.LeadNotifyChannelTelegram},
		}
		for _, item := range columns {
			if !tx.Migrator().HasColumn("employee_notify_preferences", item.column) {
				continue
			}
			statement := fmt.Sprintf(
				"UPDATE employee_notify_preferences AS p SET %s = s.platform_account_id FROM tenant_notify_senders AS s WHERE s.tenant_id = p.tenant_id AND LOWER(TRIM(s.group_code)) = ? AND s.platform_account_id > 0",
				item.column,
			)
			if err := tx.Exec(statement, strings.ToLower(item.channel)).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (*EmployeeNotifySenderBindingMigration) Down(context.Context) error { return nil }
