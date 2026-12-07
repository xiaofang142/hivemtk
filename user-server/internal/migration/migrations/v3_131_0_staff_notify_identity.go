package migrations

import (
	"context"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

// StaffNotifyIdentityMigration v3.131.0：员工外部 IM 通知标识 + 线索规则归位到智能体。
//
// 背景：线索通知的收件人固定为「渠道账号负责人」，负责人是 system_users 里的一名员工。
// 这名员工在企微/飞书/TG 里的身份（企微 userid、飞书 open_id、TG chat_id）此前无处可存，
// 只能写进「线索通知路由」的 target 里，导致同一个人在每个账号上都要重填一遍。
// 本迁移给 system_users 补三列，让通知标识只维护一次。
//
// 另一半：发掘规则此前同时存在于「账号级配置」与「线索治理」两页，配置分叉。
// 迁到 agent 粒度前先把 account 粒度存量行复制成对应智能体的 agent 规则（幂等：
// 智能体已有规则则不覆盖），随后 account/channel 两级继续作为回退保留，不删数据。
type StaffNotifyIdentityMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*StaffNotifyIdentityMigration)(nil)

func NewStaffNotifyIdentityMigration(db *gorm.DB) *StaffNotifyIdentityMigration {
	return &StaffNotifyIdentityMigration{db: db}
}

func (*StaffNotifyIdentityMigration) Version() string { return "v3.131.0" }

func (*StaffNotifyIdentityMigration) Name() string {
	return "员工通知标识与线索规则归位"
}

func (*StaffNotifyIdentityMigration) Description() string {
	return "system_users 补 wecom_user_id/feishu_open_id/telegram_chat_id 三列；" +
		"把账号级线索规则复制为所绑智能体的 agent 规则（幂等，不覆盖已有 agent 规则，不删存量行）"
}

func (m *StaffNotifyIdentityMigration) Up(ctx context.Context) error {
	if m.db == nil {
		return fmt.Errorf("staff notify identity migration: db is nil")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))

	if db.Migrator().HasTable("system_users") {
		for _, col := range []string{"wecom_user_id", "feishu_open_id", "telegram_chat_id"} {
			if db.Migrator().HasColumn("system_users", col) {
				continue
			}
			if err := db.Exec(fmt.Sprintf(
				"ALTER TABLE system_users ADD COLUMN IF NOT EXISTS %s VARCHAR(100) NOT NULL DEFAULT ''", col,
			)).Error; err != nil {
				return fmt.Errorf("system_users 补列 %s: %w", col, err)
			}
		}
	}

	if !db.Migrator().HasTable("lead_mining_rules") || !db.Migrator().HasTable("channel_accounts") {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		// 账号级规则 → 该账号所绑智能体的 agent 规则。
		// INSERT ... SELECT ... WHERE NOT EXISTS 保证重复执行不会产生第二行，
		// 也不会覆盖用户后来在智能体页改过的规则。
		return tx.Exec(`
			INSERT INTO lead_mining_rules
				(tenant_id, scope, scope_id, keywords, semantic_keywords, system_description, enabled, created_at, updated_at)
			SELECT r.tenant_id, 'agent', a.lead_mining_agent_id,
			       r.keywords, r.semantic_keywords, r.system_description, r.enabled, now(), now()
			FROM lead_mining_rules r
			JOIN channel_accounts a
			  ON a.tenant_id = r.tenant_id AND a.id = r.scope_id
			WHERE r.scope = 'account'
			  AND a.lead_mining_agent_id IS NOT NULL
			  AND a.lead_mining_agent_id > 0
			  AND NOT EXISTS (
			      SELECT 1 FROM lead_mining_rules x
			      WHERE x.tenant_id = r.tenant_id
			        AND x.scope = 'agent'
			        AND x.scope_id = a.lead_mining_agent_id
			  )
		`).Error
	})
}

// Down 是空操作：三列由 model.SystemUser 声明、AutoMigrate 持有，降级删列
// 等于销毁在用的员工通知身份且当前进程不会补回（全链路迁移测试会判成
// 「Down 删掉了不属于它的列」）。规则行的复制同理——删除会让线上智能体失去判据。
func (m *StaffNotifyIdentityMigration) Down(context.Context) error {
	return nil
}
