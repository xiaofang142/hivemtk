// v3_122_0_inbox_order_normalize.go 收件箱自然序号回执归一化。
//
// v3.121.0 为存量消息派生了 client_seq 并把最大值写到 inbox_conversations.last_message_seq。
// 线上实测这批派生值（最高 20800）会在 SQL 排序阶段盖过 SageX 上报的真实序号（几百），
// 导致最新群消息所在的卡片排到旧卡后面。真值只能来自 message_hub 最新一条消息：
//   - seq_derived=true  → 设为 NULL（展示与排序都回退到 occurred_at/id）；
//   - 客户端真实序号     → 回填该序号。
//
// 本迁移幂等可重入；Down 不尝试恢复被清掉的派生值（那是错误数据，恢复等于回退 bug）。
package migrations

import (
	"context"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"

	"gorm.io/gorm"
)

// InboxOrderNormalizeMigration v3.122.0：把收件箱序号回执归一到真实客户端序号。
type InboxOrderNormalizeMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*InboxOrderNormalizeMigration)(nil)

// NewInboxOrderNormalizeMigration 构造迁移。
func NewInboxOrderNormalizeMigration(db *gorm.DB) *InboxOrderNormalizeMigration {
	return &InboxOrderNormalizeMigration{db: db}
}

// Version 版本号（接在 v3.121.0 之后）。
func (*InboxOrderNormalizeMigration) Version() string { return "v3.122.0" }

// Name 迁移名。
func (*InboxOrderNormalizeMigration) Name() string { return "收件箱自然序号回执归一化" }

// Description 描述。
func (*InboxOrderNormalizeMigration) Description() string {
	return "按 message_hub 最新消息重算 inbox_conversations.last_message_seq：派生序号清空、真实客户端序号回填；幂等可重入"
}

// Up 归一化序号回执。
func (m *InboxOrderNormalizeMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("inbox order normalize migration: db is nil")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))
	if !db.Migrator().HasTable("message_hub") || !db.Migrator().HasTable("inbox_conversations") {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`
			UPDATE inbox_conversations AS ic
			SET last_message_seq = CASE
			    WHEN mh.client_seq IS NOT NULL AND mh.seq_derived = false AND mh.client_seq > 0
			        THEN mh.client_seq
			    ELSE NULL
			END
			FROM (
			    SELECT DISTINCT ON (tenant_id, group_code, account_id, conversation_id)
			           tenant_id, group_code, account_id, conversation_id, client_seq, seq_derived
			    FROM message_hub
			    WHERE deleted_at IS NULL
			    ORDER BY tenant_id, group_code, account_id, conversation_id,
			             COALESCE(occurred_at, sent_at) DESC, COALESCE(client_seq, 0) DESC, id DESC
			) AS mh
			WHERE ic.tenant_id = mh.tenant_id
			  AND ic.group_code = mh.group_code
			  AND ic.account_id = mh.account_id
			  AND ic.conversation_id = mh.conversation_id
		`).Error; err != nil {
			return fmt.Errorf("归一化 inbox_conversations.last_message_seq 失败: %w", err)
		}
		// 与离线迁移 105 同一保守口径：超过 10 分钟仍 pending 的历史台账
		// 不会因代码修复自动收敛，统一标 skipped，避免回复水位被永久卡住。
		if db.Migrator().HasTable("conversation_message_dispositions") {
			if err := tx.Exec(`
				UPDATE conversation_message_dispositions
				SET status = 'skipped',
				    reason = 'stale_pending_reconciled',
				    version = version + 1,
				    updated_at = now()
				WHERE status = 'pending'
				  AND created_at < now() - interval '10 minutes'
			`).Error; err != nil {
				return fmt.Errorf("收敛超时 pending 逐消息处置失败: %w", err)
			}
		}
		return nil
	})
}

// Down 不恢复派生序号：它是 v3.121.0 的回填噪声，恢复等于把排序缺陷装回去。
func (m *InboxOrderNormalizeMigration) Down(_ context.Context) error {
	logger.Info("[migration v3.122.0] 派生序号属于错误数据，降级不恢复；重跑 Up 会按真实消息重算")
	return nil
}
