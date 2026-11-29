package migrations

import (
	"context"
	"fmt"

	"hivemtk-user/internal/migration"

	"gorm.io/gorm"
)

type EnumOptimizeMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*EnumOptimizeMigration)(nil)

func NewEnumOptimizeMigration(db *gorm.DB) *EnumOptimizeMigration {
	return &EnumOptimizeMigration{db: db}
}

func (m *EnumOptimizeMigration) Version() string { return "v3.22.2" }

func (m *EnumOptimizeMigration) Name() string { return "高频 enum 改 PostgreSQL ENUM" }

func (m *EnumOptimizeMigration) Description() string {
	return "为 AgentType / AgentMode / ChannelType / KBType 等高频枚举创建 PostgreSQL 原生 ENUM"
}

func (m *EnumOptimizeMigration) createEnumIfNotExists(ctx context.Context, name string, values []string) error {

	var exists bool
	err := m.db.WithContext(ctx).Raw(
		`SELECT EXISTS (SELECT 1 FROM pg_type WHERE typname = ?)`,
		name,
	).Scan(&exists).Error
	if err != nil {
		return fmt.Errorf("检查 ENUM %s 是否存在失败: %w", name, err)
	}
	if exists {
		return nil
	}

	sql := fmt.Sprintf(`CREATE TYPE %q AS ENUM (`, name)
	for i, v := range values {
		if i > 0 {
			sql += ", "
		}
		sql += fmt.Sprintf(`'%s'`, v)
	}
	sql += `)`
	return m.db.WithContext(ctx).Exec(sql).Error
}

// ensureEnumValues 幂等补齐枚举 label。
//
// 为什么必须在 ALTER COLUMN ... USING 之前：存量库的 ai_agents.agent_type /
// channel_agent_bindings.channel_type 可能已经有代码写入的新值（lead_mining、qq、
// wecomcs…）。v3.22.2 首次执行时 CREATE TYPE 只有老词表，convert 的
// `USING col::text::enum` 会以 22P02 中止整条迁移链；枚举一旦建出，后续迁移没补
// 的值则永久拒写。这里在建/查枚举后逐值查 pg_enum，缺了才 ADD VALUE：
// 迁移执行器逐条 Exec（autocommit），ADD VALUE 不落事务块（PG 12 前不允许），
// 且新 label 在下一条语句（转换）前已提交可用。重入为空操作。
func (m *EnumOptimizeMigration) ensureEnumValues(ctx context.Context, name string, values []string) error {
	for _, v := range values {
		var present bool
		err := m.db.WithContext(ctx).Raw(
			`SELECT EXISTS (SELECT 1 FROM pg_enum e JOIN pg_type t ON t.oid = e.enumtypid
			 WHERE t.typname = ? AND e.enumlabel = ?)`,
			name, v,
		).Scan(&present).Error
		if err != nil {
			return fmt.Errorf("检查 ENUM %s 值 %s 失败: %w", name, v, err)
		}
		if present {
			continue
		}
		if err := m.db.WithContext(ctx).Exec(
			fmt.Sprintf(`ALTER TYPE %q ADD VALUE '%s'`, name, v),
		).Error; err != nil {
			return fmt.Errorf("ENUM %s ADD VALUE %s 失败: %w", name, v, err)
		}
	}
	return nil
}

func (m *EnumOptimizeMigration) alterColumnToEnum(ctx context.Context, table, column, enumType, defaultVal string) error {
	stmts := []string{
		fmt.Sprintf(`ALTER TABLE %q ALTER COLUMN %q DROP DEFAULT`, table, column),
		fmt.Sprintf(`ALTER TABLE %q ALTER COLUMN %q TYPE %q USING %q::text::%q`, table, column, enumType, column, enumType),
	}
	if defaultVal != "" {
		stmts = append(stmts, fmt.Sprintf(`ALTER TABLE %q ALTER COLUMN %q SET DEFAULT '%s'::%q`, table, column, defaultVal, enumType))
	}
	for _, sql := range stmts {
		if err := m.db.WithContext(ctx).Exec(sql).Error; err != nil {
			return fmt.Errorf("exec failed (%s): %w", sql, err)
		}
	}
	return nil
}

func (m *EnumOptimizeMigration) Up(ctx context.Context) error {
	if m.db == nil {
		return fmt.Errorf("db is nil")
	}

	enums := map[string][]string{
		// lead_mining 由 model.AgentTypeLeadMining 写入（service/lead_mining_agent.go）；
		// 枚举词表必须覆盖代码常量，否则升级转换 22P02、转换后新值永久拒写。
		"agent_type_enum": {"sales", "customer_service", "hybrid", "lead_mining"},
		"agent_mode_enum": {"passive", "active"},
		// qq/wecomcs/onebot/slack/wecombot/custom 与 model.ChannelType* 常量
		// （internal/model/ai_agent.go）及 capability_runtime 的平台批一致；
		// v3.92/v3.98 只补桥接/店铺渠道，漏的正是这批模型常量。
		"channel_type_enum": {"telegram", "wecom", "feishu", "whatsapp", "dingtalk",
			"douyin", "xiaohongshu", "kuaishou", "xianyu", "tiktok", "web", "web_embed",
			"qq", "wecomcs", "onebot", "slack", "wecombot", "custom"},
		"kb_type_enum":             {"faq", "rag", "sop"},
		"kb_owner_type_enum":       {"private", "shared"},
		"asset_bundle_scope_enum":  {"private", "shared", "official"},
		"asset_bundle_status_enum": {"draft", "active", "inactive", "archived"},
	}

	for name, values := range enums {
		if err := m.createEnumIfNotExists(ctx, name, values); err != nil {
			return fmt.Errorf("创建 ENUM %s 失败: %w", name, err)
		}
		// 已存在的枚举不会因 CREATE TYPE IF NOT EXISTS 扩容：老库（含 v3.22.2
		// 旧版执行中断/重试的库）在这里补齐代码要写的新值。
		if err := m.ensureEnumValues(ctx, name, values); err != nil {
			return fmt.Errorf("补齐 ENUM %s 值失败: %w", name, err)
		}
	}

	type tableCol struct {
		table      string
		column     string
		enumType   string
		defaultVal string
	}

	conversions := []tableCol{

		{"ai_agents", "agent_type", "agent_type_enum", "sales"},
		{"ai_agents", "agent_mode", "agent_mode_enum", "passive"},

		{"channel_agent_bindings", "channel_type", "channel_type_enum", ""},

		{"knowledge_bases", "type", "kb_type_enum", ""},
		{"knowledge_bases", "owner_type", "kb_owner_type_enum", ""},

		{"asset_bundles", "scope", "asset_bundle_scope_enum", ""},
		{"asset_bundles", "status", "asset_bundle_status_enum", "draft"},

		{"asset_bundle_items", "status", "asset_bundle_status_enum", "draft"},
	}

	for _, c := range conversions {

		var tableExists bool
		err := m.db.WithContext(ctx).Raw(
			`SELECT EXISTS (SELECT 1 FROM information_schema.tables WHERE table_schema = 'public' AND table_name = ?)`,
			c.table,
		).Scan(&tableExists).Error
		if err != nil {
			return fmt.Errorf("检查表 %s 是否存在失败: %w", c.table, err)
		}
		if !tableExists {
			continue
		}

		var colExists bool
		err = m.db.WithContext(ctx).Raw(
			`SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema = 'public' AND table_name = ? AND column_name = ?)`,
			c.table, c.column,
		).Scan(&colExists).Error
		if err != nil {
			return fmt.Errorf("检查列 %s.%s 失败: %w", c.table, c.column, err)
		}
		if !colExists {
			continue
		}

		var dataType string
		err = m.db.WithContext(ctx).Raw(
			`SELECT data_type FROM information_schema.columns WHERE table_schema = 'public' AND table_name = ? AND column_name = ?`,
			c.table, c.column,
		).Scan(&dataType).Error
		if err != nil {
			return fmt.Errorf("查询列 %s.%s 类型失败: %w", c.table, c.column, err)
		}
		if dataType == "USER-DEFINED" {

			continue
		}

		if err := m.alterColumnToEnum(ctx, c.table, c.column, c.enumType, c.defaultVal); err != nil {
			return fmt.Errorf("转换 %s.%s -> %s 失败: %w", c.table, c.column, c.enumType, err)
		}
	}

	return nil
}

func (m *EnumOptimizeMigration) Down(ctx context.Context) error {
	return nil
}
