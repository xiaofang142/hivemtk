// v3_120_0_browser_session_inflight_unique.go 浏览器会话并发闸的库级兜底。
//
// 为什么需要它：TaskService.RunTask 的并发闸是「先 CountRunningByUser 再 Create」，
// 在 READ COMMITTED 下并发请求（同一任务双击、两个任务同时触发、重试扫描撞上手工执行）
// 会同时读到 0，各自插一条 created 会话。同一条 Host 连接上两个会话在逻辑级交织：
// 帧串行 ≠ 会话串行，写互踩且平台风控节奏被打乱（两条写步还会抢同一个文本台账键）。
// 应用层计数只能缩小窗口，真正可靠的收口是 DB 部分唯一索引。
package migrations

import (
	"context"
	"fmt"

	"hivemtk-user/internal/browser_automation/model"
	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

// BrowserSessionInflightUniqueMigration v3.120.0：
// browser_sessions 加部分唯一索引 (tenant_id, user_id)
// WHERE status IN ('created','active') AND deleted_at IS NULL。
//
// 索引谓词只覆盖「在途」两态：completed/failed/stopped 是历史事实，软删行也不占槽位，
// 同一用户跑完一轮可以立刻开下一轮。键位以用户为粒度（而不是 task_id）：并发闸的
// 语义本来就是「每用户同时 1 个 running session」（v1 单 Host），用户级唯一同时蕴含
// 任务级唯一。
//
// 执行顺序（同一个事务）：
//  1. 存量并发重复行收口：每个 (tenant_id,user_id) 只保留 id 最大的一条在途会话，
//     其余置 failed（reason 自证是迁移收口，不是平台跑失败），否则建索引直接 23505；
//  2. 建部分唯一索引。
//
// 幂等：索引已存在直接返回；第 1 步在索引存在时匹配 0 行。
type BrowserSessionInflightUniqueMigration struct {
	db           *gorm.DB
	createdIndex bool
}

var _ migration.Migration = (*BrowserSessionInflightUniqueMigration)(nil)

// NewBrowserSessionInflightUniqueMigration 构造迁移。
func NewBrowserSessionInflightUniqueMigration(db *gorm.DB) *BrowserSessionInflightUniqueMigration {
	return &BrowserSessionInflightUniqueMigration{db: db}
}

// Version 版本号（接在现网最新 v3.119.0 之后）。
func (*BrowserSessionInflightUniqueMigration) Version() string { return "v3.120.0" }

// Name 迁移名。
func (*BrowserSessionInflightUniqueMigration) Name() string {
	return "浏览器会话在途唯一约束（每用户至多一条 created/active）"
}

// Description 描述。
func (*BrowserSessionInflightUniqueMigration) Description() string {
	return "browser_sessions 加部分唯一索引 " + model.InflightSessionUniqueIndex +
		" ON (tenant_id, user_id) WHERE status IN ('created','active') AND deleted_at IS NULL；" +
		"先把存量并发重复在途会话收口为 failed（保留 id 最大一条，幂等可重入）"
}

// Up 建索引（含存量收口）。
func (m *BrowserSessionInflightUniqueMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("browser session inflight unique migration: db is nil")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))
	if !db.Migrator().HasTable("browser_sessions") {
		return nil
	}
	if db.Migrator().HasIndex("browser_sessions", model.InflightSessionUniqueIndex) {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		// 1) 历史并发重复行：每个用户只留最新一条在途会话。
		//    收口文案必须自证「是并发闸收口」——否则运维会把它读成平台执行失败。
		merged := tx.Exec(`
			WITH ranked AS (
				SELECT id,
				       ROW_NUMBER() OVER (PARTITION BY tenant_id, user_id ORDER BY id DESC) AS rn
				FROM browser_sessions
				WHERE status IN ('created', 'active') AND deleted_at IS NULL
			)
			UPDATE browser_sessions AS s
			SET status = 'failed',
			    error_msg = '并发重复在途会话收口（v3.120.0 唯一索引前置清理，保留最新一条）',
			    completed_at = NOW(),
			    duration_ms = GREATEST(
			        CAST(EXTRACT(EPOCH FROM (NOW() - COALESCE(s.started_at, s.created_at))) * 1000 AS BIGINT),
			        0
			    )
			FROM ranked AS r
			WHERE s.id = r.id AND r.rn > 1
		`)
		if merged.Error != nil {
			return fmt.Errorf("收口存量重复在途会话失败: %w", merged.Error)
		}

		// 2) 部分唯一索引：每用户至多一条在途会话。
		if err := tx.Exec(`
			CREATE UNIQUE INDEX ` + model.InflightSessionUniqueIndex + `
			ON browser_sessions (tenant_id, user_id)
			WHERE status IN ('created', 'active') AND deleted_at IS NULL
		`).Error; err != nil {
			return fmt.Errorf("创建在途会话唯一索引失败: %w", err)
		}
		m.createdIndex = true
		return nil
	})
}

// Down 撤销索引。撤销后在并发下重新打开「两条会话跑在同一 Host」的窗口，
// 仅供开发/回滚使用；生产不建议降级。
func (m *BrowserSessionInflightUniqueMigration) Down(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("browser session inflight unique migration: db is nil")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))
	if !db.Migrator().HasTable("browser_sessions") {
		return nil
	}
	if err := db.Exec(`DROP INDEX IF EXISTS ` + model.InflightSessionUniqueIndex).Error; err != nil {
		return fmt.Errorf("删除在途会话唯一索引失败: %w", err)
	}
	m.createdIndex = false
	return nil
}
