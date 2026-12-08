package migrations

import (
	"context"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"

	"gorm.io/gorm"
)

// CustomerDouyinOpenIDWidenMigration v3.133.0：customers.douyin_open_id 加宽到 VARCHAR(128)。
//
// 抖音 sec_uid 长 76 字符（MS4wLjABAAAA...），而 customers.douyin_open_id 是 VARCHAR(64)。
// 建档时 22001，Orchestrator 的 IdentifyOrCreate 报 best-effort 失败、不阻断 session，
// 于是这条链路静默断掉：客户档案建不出来，下游 dialogue_memories / intent_records /
// feedback_records / confidence_signals 全部写不进，AI 回复永远生成不出可下发的一条。
//
// 表现是「私信进来了、AI 也不回」，但日志里只有一行 warn（best-effort 不阻断），
// 不搜 22001 根本看不到。加宽而非哈希折叠：真实客户档案要能被人工按抖音 ID 反查，
// unified_id = "douyin:" + sec_uid 也要求原文完整。
type CustomerDouyinOpenIDWidenMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*CustomerDouyinOpenIDWidenMigration)(nil)

func NewCustomerDouyinOpenIDWidenMigration(db *gorm.DB) *CustomerDouyinOpenIDWidenMigration {
	return &CustomerDouyinOpenIDWidenMigration{db: db}
}

func (m *CustomerDouyinOpenIDWidenMigration) Version() string { return "v3.133.0" }

func (m *CustomerDouyinOpenIDWidenMigration) Name() string {
	return "customers.douyin_open_id 加宽到 VARCHAR(128)"
}

func (m *CustomerDouyinOpenIDWidenMigration) Description() string {
	return "幂等加宽 customers.douyin_open_id，容纳 76 字符的抖音 sec_uid，恢复客户建档与下游写入"
}

func (m *CustomerDouyinOpenIDWidenMigration) Up(ctx context.Context) error {
	if m.db == nil {
		return fmt.Errorf("customer douyin_open_id widen migration: db 未初始化")
	}
	migrator := m.db.WithContext(ctx).Migrator()
	if !migrator.HasTable(&model.Customer{}) {
		return nil
	}
	if !migrator.HasColumn(&model.Customer{}, "douyin_open_id") {
		return nil
	}
	if err := migrator.AlterColumn(&model.Customer{}, "DouyinOpenID"); err != nil {
		return fmt.Errorf("customers.douyin_open_id 加宽失败: %w", err)
	}
	return nil
}

func (m *CustomerDouyinOpenIDWidenMigration) Down(_ context.Context) error {
	declineColumnDrop(m.Version(), "customers.douyin_open_id")
	return nil
}
