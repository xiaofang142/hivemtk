// v3_121_0_message_order_columns.go 消息自然序号/发生时刻列。
//
// 背景：旧链路只有 message_hub.sent_at（落库时间）和 inbox_conversations.last_message_at，
// 补报、重试或 ACK 改写都会让"展示顺序"和消息实际发生顺序不一致。SageX 现在在捕获时
// 冻结 occurred_at 与 client_seq 并原样重试上报，服务端把它们作为权威顺序存储。
//
// 本迁移只做加法：先加可空列，再回填存量（标记 seq_derived=true），最后建索引。
// 唯一索引限定 client_seq IS NOT NULL，避免无序号的历史行互相冲突。
package migrations

import (
	"context"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"

	"gorm.io/gorm"
)

const (
	messageHubClientSeqUniqueIndex = "uk_mh_client_seq"
	messageHubOccurredAtIndex      = "idx_mh_occurred_at"
	inboxLastSeqIndex              = "idx_inbox_conv_last_msg_seq"
)

// MessageOrderColumnsMigration v3.121.0：message_hub/inbox_conversations 顺序列。
type MessageOrderColumnsMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*MessageOrderColumnsMigration)(nil)

// NewMessageOrderColumnsMigration 构造迁移。
func NewMessageOrderColumnsMigration(db *gorm.DB) *MessageOrderColumnsMigration {
	return &MessageOrderColumnsMigration{db: db}
}

// Version 版本号（接在 v3.120.0 之后）。
func (*MessageOrderColumnsMigration) Version() string { return "v3.121.0" }

// Name 迁移名。
func (*MessageOrderColumnsMigration) Name() string { return "消息自然序号与发生时刻列" }

// Description 描述。
func (*MessageOrderColumnsMigration) Description() string {
	return "message_hub 增加 occurred_at/client_seq/conversation_key/reply_to_event_id/reply_to_seq/seq_derived，" +
		"inbox_conversations 增加 last_message_seq；存量按 (sent_at,id) 派生序号并标记 seq_derived；" +
		"建 client_seq 部分唯一索引与两个排序索引（幂等可重入）"
}

// Up 加列、回填、建索引。
func (m *MessageOrderColumnsMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("message order columns migration: db is nil")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))
	if !db.Migrator().HasTable("message_hub") || !db.Migrator().HasTable("inbox_conversations") {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		// 1) 可空列：不能与 NOT NULL/索引同句添加，否则存量重复序号会直接让迁移失败。
		hubColumns := map[string]string{
			"occurred_at":       "timestamptz",
			"client_seq":        "bigint",
			"conversation_key":  "varchar(190)",
			"reply_to_event_id": "varchar(190)",
			"reply_to_seq":      "bigint",
			"seq_derived":       "boolean NOT NULL DEFAULT false",
		}
		for col, typ := range hubColumns {
			if db.Migrator().HasColumn("message_hub", col) {
				continue
			}
			if err := tx.Exec("ALTER TABLE message_hub ADD COLUMN IF NOT EXISTS " + col + " " + typ).Error; err != nil {
				return fmt.Errorf("message_hub 加列 %s 失败: %w", col, err)
			}
		}
		if !db.Migrator().HasColumn("inbox_conversations", "last_message_seq") {
			if err := tx.Exec("ALTER TABLE inbox_conversations ADD COLUMN IF NOT EXISTS last_message_seq bigint").Error; err != nil {
				return fmt.Errorf("inbox_conversations 加列 last_message_seq 失败: %w", err)
			}
		}

		// 2) 存量回填：发生时间取 sent_at（缺失取 created_at），序号按稳定会话分区派生。
		//    seq_derived=true 明确告诉消费方这不是客户端原始序号，不能用于跨设备对账。
		if err := tx.Exec(`
			UPDATE message_hub
			SET occurred_at = COALESCE(sent_at, created_at)
			WHERE occurred_at IS NULL
		`).Error; err != nil {
			return fmt.Errorf("回填 message_hub.occurred_at 失败: %w", err)
		}
		if err := tx.Exec(`
			WITH ranked AS (
				SELECT id,
				       ROW_NUMBER() OVER (
				           PARTITION BY tenant_id, group_code, account_id,
				                        COALESCE(NULLIF(conversation_key, ''), conversation_id)
				           ORDER BY COALESCE(sent_at, created_at), id
				       ) AS rn
				FROM message_hub
				WHERE client_seq IS NULL AND deleted_at IS NULL
			)
			UPDATE message_hub AS m
			SET client_seq = r.rn, seq_derived = true
			FROM ranked AS r
			WHERE m.id = r.id AND m.client_seq IS NULL
		`).Error; err != nil {
			return fmt.Errorf("回填 message_hub.client_seq 失败: %w", err)
		}
		if err := tx.Exec(`
			UPDATE inbox_conversations AS ic
			SET last_message_seq = s.max_seq
			FROM (
				SELECT tenant_id, group_code, account_id, conversation_id, MAX(client_seq) AS max_seq
				FROM message_hub
				WHERE client_seq IS NOT NULL AND deleted_at IS NULL
				GROUP BY tenant_id, group_code, account_id, conversation_id
			) AS s
			WHERE ic.tenant_id = s.tenant_id
			  AND ic.group_code = s.group_code
			  AND ic.account_id = s.account_id
			  AND ic.conversation_id = s.conversation_id
			  AND ic.last_message_seq IS NULL
		`).Error; err != nil {
			return fmt.Errorf("回填 inbox_conversations.last_message_seq 失败: %w", err)
		}

		// 3) 索引：唯一索引只覆盖有序号且未软删的行；两个普通索引服务排序。
		if err := tx.Exec(`
			CREATE UNIQUE INDEX IF NOT EXISTS ` + messageHubClientSeqUniqueIndex + `
			ON message_hub (tenant_id, group_code, account_id,
			                COALESCE(NULLIF(conversation_key, ''), conversation_id), client_seq)
			WHERE client_seq IS NOT NULL AND deleted_at IS NULL
		`).Error; err != nil {
			return fmt.Errorf("创建 client_seq 唯一索引失败: %w", err)
		}
		if err := tx.Exec(`
			CREATE INDEX IF NOT EXISTS ` + messageHubOccurredAtIndex + `
			ON message_hub (occurred_at DESC)
		`).Error; err != nil {
			return fmt.Errorf("创建 occurred_at 索引失败: %w", err)
		}
		if err := tx.Exec(`
			CREATE INDEX IF NOT EXISTS ` + inboxLastSeqIndex + `
			ON inbox_conversations (last_message_seq DESC)
			WHERE last_message_seq IS NOT NULL
		`).Error; err != nil {
			return fmt.Errorf("创建 last_message_seq 索引失败: %w", err)
		}
		return nil
	})
}

// Down 只撤销本迁移建的索引，不删列：列由模型 AutoMigrate 持有，降级删列
// 会销毁在用数据且当前进程不会再补回（与 v3.0.0/v3.120.0 的口径一致）。
// 存量消息退化回按 sent_at/id 排序，但顺序列与回填值保留，重跑 Up 幂等。
func (m *MessageOrderColumnsMigration) Down(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("message order columns migration: db is nil")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))
	for _, name := range []string{messageHubClientSeqUniqueIndex, messageHubOccurredAtIndex, inboxLastSeqIndex} {
		if err := db.Exec("DROP INDEX IF EXISTS " + name).Error; err != nil {
			return fmt.Errorf("删除索引 %s 失败: %w", name, err)
		}
	}
	logger.Info("[migration v3.121.0] 放弃删列 client_seq/occurred_at/conversation_key/reply_to_event_id/reply_to_seq/seq_derived/last_message_seq：由模型/AutoMigrate 持有，降级不销毁在用数据")
	return nil
}
