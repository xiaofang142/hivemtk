package migrations

import (
	"context"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

// WeComUserIDColumnMigration v3.132.0：把 system_users 的企微 userid 收回到一列。
//
// 背景：v3.131.0 用原生 SQL 建了 wecom_user_id，但模型字段 WeComUserID 没有写
// column 标签，GORM 默认命名把它拆成 we_com，于是 AutoMigrate 又建了
// we_com_user_id。线上实测两列并存：人员管理保存的值落进迁移列，程序读写空列，
// 接口返回恒为空串，线索通知的企微通道因此永远报「负责人未配置身份」。
//
// 模型侧已显式声明 column:wecom_user_id。本迁移负责把存量数据并回正确列，
// 并删除误落的空列（只在确认该列全为空时删，非空则先搬值再删）。
type WeComUserIDColumnMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*WeComUserIDColumnMigration)(nil)

func NewWeComUserIDColumnMigration(db *gorm.DB) *WeComUserIDColumnMigration {
	return &WeComUserIDColumnMigration{db: db}
}

func (*WeComUserIDColumnMigration) Version() string { return "v3.132.0" }

func (*WeComUserIDColumnMigration) Name() string { return "企微 userid 列名收口" }

func (*WeComUserIDColumnMigration) Description() string {
	return "system_users: 确保 wecom_user_id 存在、把 we_com_user_id 的存量值并回、删除误落的 we_com_user_id"
}

func (m *WeComUserIDColumnMigration) Up(ctx context.Context) error {
	if m.db == nil {
		return fmt.Errorf("wecom user id column migration: db is nil")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))
	if !db.Migrator().HasTable("system_users") {
		return nil
	}
	if !db.Migrator().HasColumn("system_users", "wecom_user_id") {
		if err := db.Exec("ALTER TABLE system_users ADD COLUMN wecom_user_id VARCHAR(100) NOT NULL DEFAULT ''").Error; err != nil {
			return fmt.Errorf("补 wecom_user_id 列: %w", err)
		}
	}
	// 只有误落列真的存在才搬：列不存在时 ALTER 会报错，整条链会中断。
	if db.Migrator().HasColumn("system_users", "we_com_user_id") {
		if err := db.Exec(
			"UPDATE system_users SET wecom_user_id = we_com_user_id " +
				"WHERE we_com_user_id <> '' AND wecom_user_id = ''",
		).Error; err != nil {
			return fmt.Errorf("合并 we_com_user_id 存量值: %w", err)
		}
		if err := db.Exec("ALTER TABLE system_users DROP COLUMN IF EXISTS we_com_user_id").Error; err != nil {
			return fmt.Errorf("删除误落的 we_com_user_id 列: %w", err)
		}
	}
	return nil
}

// Down 不回滚：两列并存正是缺陷本身，重造误落列会让读写再次错位。
func (*WeComUserIDColumnMigration) Down(context.Context) error { return nil }
