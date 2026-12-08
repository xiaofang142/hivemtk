package migrations

import (
	"context"
	"fmt"

	"hivemtk-user/internal/migration"

	"gorm.io/gorm"
)

// CustomerIDWidenAllTablesMigration v3.134.0：把全库 customer_id 从 VARCHAR(64) 放宽到 VARCHAR(128)。
//
// 为什么必须放宽：抖音 sec_uid 长 76 字符，群聊会话标识（"group:" + 64 位 hash）长 70+。
// 这些值经 inboxCustomerID 归一后进 customer_id 列，而全库 39 张表都是 VARCHAR(64)，
// 每次写入 22001。最要命的是 Orchestrator 的 IdentifyOrCreate 与下游
// dialogue_memories / intent_records / feedback_records 都只是 warn 后继续，
// 于是「私信进得来、AI 一个字也不回」——日志里只有零散的 22001，主流程看不见。
//
// 为什么可以放宽而不冲突 v3.22.0：v3.22.0 把全库 customer_id 收敛为 64，
// 已在 2026-10-19 完成（migration_records 可查），迁移链按版本记录只执行一次，
// 不会重跑覆盖。放宽后新值一律 128，收敛口径随之失效——这正是本轮要的：
// 64 的上界本身容不下抖音与群聊标识，是缺陷不是契约。
//
// 只改列宽不动数据：ALTER COLUMN TYPE 对已有值零改写，全部现存行仍原样可读。
// 逐表判定存在性和当前宽度，已是 128 或更宽的表跳过，可重复执行。
type CustomerIDWidenAllTablesMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*CustomerIDWidenAllTablesMigration)(nil)

func NewCustomerIDWidenAllTablesMigration(db *gorm.DB) *CustomerIDWidenAllTablesMigration {
	return &CustomerIDWidenAllTablesMigration{db: db}
}

func (m *CustomerIDWidenAllTablesMigration) Version() string { return "v3.134.0" }

func (m *CustomerIDWidenAllTablesMigration) Name() string {
	return "全库 customer_id 加宽到 VARCHAR(128)"
}

func (m *CustomerIDWidenAllTablesMigration) Description() string {
	return "把 public schema 下所有 character_maximum_length=64 的 customer_id 放宽到 128，" +
		"容纳抖音 sec_uid（76 字符）与群聊会话标识（70+ 字符）"
}

func (m *CustomerIDWidenAllTablesMigration) Up(ctx context.Context) error {
	if m.db == nil {
		return fmt.Errorf("customer_id widen migration: db 未初始化")
	}
	db := m.db.WithContext(ctx)
	var tables []string
	if err := db.Raw(`
		SELECT table_name FROM information_schema.columns
		WHERE table_schema = 'public' AND column_name = 'customer_id'
		  AND character_maximum_length IS NOT NULL AND character_maximum_length < 128
		ORDER BY table_name`).Scan(&tables).Error; err != nil {
		return fmt.Errorf("扫描 customer_id 列失败: %w", err)
	}
	for _, table := range tables {
		stmt := fmt.Sprintf(`ALTER TABLE "public".%s ALTER COLUMN customer_id TYPE varchar(128)`, quoteIdent(table))
		if err := db.Exec(stmt).Error; err != nil {
			return fmt.Errorf("加宽 %s.customer_id 失败: %w", table, err)
		}
	}
	// sender_id 也装抖音 sec_uid：session_messages / unified_messages 是 varchar(50)，
	// 比 customer_id 还窄，写不进去时回执落库整体失败，AI 回复同样出不来。
	for _, table := range []string{"session_messages", "unified_messages"} {
		if !db.Migrator().HasTable(table) || !db.Migrator().HasColumn(table, "sender_id") {
			continue
		}
		stmt := fmt.Sprintf(`ALTER TABLE "public".%s ALTER COLUMN sender_id TYPE varchar(128)`, quoteIdent(table))
		if err := db.Exec(stmt).Error; err != nil {
			return fmt.Errorf("加宽 %s.sender_id 失败: %w", table, err)
		}
	}
	return nil
}

func (m *CustomerIDWidenAllTablesMigration) Down(_ context.Context) error {
	declineColumnDrop(m.Version(), "public.*.customer_id")
	return nil
}
