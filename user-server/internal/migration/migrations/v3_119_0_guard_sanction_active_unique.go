// v3_119_0_guard_sanction_active_unique.go 同一主体至多一行生效处置的库级兜底。
//
// 为什么需要它：SanctionService.Apply 是"读当前生效行 → 更新或新建"，
// 在 READ COMMITTED 下并发 worker（默认 2 个，多副本更多）会同时读到 cur==nil
// 并各插一行 active；Release 只解一行时用户仍被 IsBlocked 拦住——运营看到
// "已解除"而实际没解。服务层已加进程内主体锁 + 冲突回读，本迁移补库级唯一兜底。
package migrations

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
)

// GuardSanctionActiveUniqueIndexName 同一主体"当前生效处置"的唯一索引名。
// 谓词是 active = true：解除/到期的历史行不参与唯一性。
const GuardSanctionActiveUniqueIndexName = "uq_guard_sanction_active_subject"

// GuardSanctionActiveUniqueMigration v3.119.0：给处置的并发写入补库级唯一兜底。
//
// 执行顺序（同一个事务）：
//  1. 过期未收口的临时行置为解除——active 谓词不认识时间，已到期的行不该占住槽位；
//  2. 历史并发重复行按"最强一条"合并（永久优先，其次到期最晚，最后 id 最大），
//     其余置为解除并写明原因，避免建索引时随机丢掉更重的处罚；
//  3. 建部分唯一索引 (tenant_id, subject_type, subject_id) WHERE active。
//
// 幂等：索引已存在直接返回；重复 Up 不会重复改数据（第 1/2 步此时都匹配 0 行）。
type GuardSanctionActiveUniqueMigration struct {
	db           *gorm.DB
	createdIndex bool
}

var _ migration.Migration = (*GuardSanctionActiveUniqueMigration)(nil)

// NewGuardSanctionActiveUniqueMigration 构造迁移。
func NewGuardSanctionActiveUniqueMigration(db *gorm.DB) *GuardSanctionActiveUniqueMigration {
	return &GuardSanctionActiveUniqueMigration{db: db}
}

// Version 版本号（接在现网最新 v3.118.0 之后，不复用旧版本号）。
func (*GuardSanctionActiveUniqueMigration) Version() string { return "v3.119.0" }

// Name 迁移名。
func (*GuardSanctionActiveUniqueMigration) Name() string {
	return "内容安全闸处置并发去重兜底"
}

// Description 描述。
func (*GuardSanctionActiveUniqueMigration) Description() string {
	return "为 guard_sanctions 的 (tenant_id, subject_type, subject_id) WHERE active 建部分唯一索引；" +
		"先把过期未收口的临时行置为解除，并把历史并发产生的重复 active 行按最强一条合并（幂等可重入）"
}

// Up 建索引（含存量收口）。
func (m *GuardSanctionActiveUniqueMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("guard sanction active unique migration: db is nil")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))
	if !db.Migrator().HasTable("guard_sanctions") {
		return nil
	}
	if db.Migrator().HasIndex("guard_sanctions", GuardSanctionActiveUniqueIndexName) {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		// 1) 过期未收口的临时行：active 谓词不认识时间，先置为解除。
		expired := tx.Exec(`
			UPDATE guard_sanctions
			SET active = false,
			    released_at = NOW(),
			    release_reason = '到期自动失效（v3.119.0 唯一索引前置收口）'
			WHERE active = true
			  AND level = 'temp'
			  AND expires_at IS NOT NULL
			  AND expires_at <= NOW()
		`)
		if expired.Error != nil {
			return fmt.Errorf("retire expired guard sanctions: %w", expired.Error)
		}

		// 2) 历史并发重复行：每个主体只留"最强的一条"——永久优先，其次到期最晚
		//    （temp 无到期时间按 fail-closed 视为永久，NULLS FIRST 让它排最前），
		//    最后按 id 取新。其余置为解除并写明原因，避免随机丢掉更重的处罚。
		merged := tx.Exec(`
			WITH ranked AS (
				SELECT id,
				       ROW_NUMBER() OVER (
				           PARTITION BY tenant_id, subject_type, subject_id
				           ORDER BY (level = 'permanent') DESC,
				                    expires_at DESC NULLS FIRST,
				                    id DESC
				       ) AS rn
				FROM guard_sanctions
				WHERE active = true
			)
			UPDATE guard_sanctions AS s
			SET active = false,
			    released_at = NOW(),
			    release_reason = '历史重复处置合并（保留最强一条，v3.119.0）'
			FROM ranked AS r
			WHERE s.id = r.id AND r.rn > 1
		`)
		if merged.Error != nil {
			return fmt.Errorf("merge duplicate active guard sanctions: %w", merged.Error)
		}
		logger.Infof("[migration v3.119.0] guard_sanctions 收口：过期行=%d 重复合并行=%d",
			expired.RowsAffected, merged.RowsAffected)

		// 3) 部分唯一索引：同一租户内同一主体至多一行 active。
		if err := tx.Exec(`
			CREATE UNIQUE INDEX ` + GuardSanctionActiveUniqueIndexName + `
			ON guard_sanctions (tenant_id, subject_type, subject_id)
			WHERE active = true
		`).Error; err != nil {
			return fmt.Errorf("create guard sanction active unique index: %w", err)
		}
		m.createdIndex = true
		return nil
	})
}

// Down 只撤销本次实际新建的索引（不删表、不改数据）。
func (m *GuardSanctionActiveUniqueMigration) Down(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("guard sanction active unique migration: db is nil")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))
	if !db.Migrator().HasTable("guard_sanctions") || !m.createdIndex {
		return nil
	}
	if err := db.Exec(`DROP INDEX IF EXISTS ` + GuardSanctionActiveUniqueIndexName).Error; err != nil {
		return fmt.Errorf("drop guard sanction active unique index: %w", err)
	}
	m.createdIndex = false
	return nil
}
