package migrations

import (
	"context"
	"fmt"
	"strings"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

// ClueDedupPartialUniqueIndexName 线索 (tenant_id, type, account) 的部分唯一索引名。
// 仓库侧批量导入的 `ON CONFLICT (...) WHERE ... DO NOTHING` 必须与这枚索引逐列一致，
// 否则 PG 报 42P10（no unique or exclusion constraint matching the ON CONFLICT specification）。
const ClueDedupPartialUniqueIndexName = "uq_clue_tenant_type_account"

// ClueDedupPartialUniqueIndexPredicate 部分唯一索引的谓词。
// 软删行不参与唯一性：线索被删后同一联系人必须能重新导入；空 account 没有区分度，
// 参与唯一性会让同类型下所有「无账号线索」互相冲突（service 侧同样只对非空账号判重）。
const ClueDedupPartialUniqueIndexPredicate = "deleted_at IS NULL AND account <> ''"

// ClueDedupPartialUniqueMigration v3.118.0：给批量导入去重补库级唯一兜底。
//
// 应用层的「先查后写」在 READ COMMITTED 下是 TOCTOU：两个导入源（或同一导入的两次
// 重试）同时读到「不存在」就各插一行，线索重复并触发两次通知/CRM 同步。应用层代码
// 已改为 `INSERT ... ON CONFLICT DO NOTHING`，但 ON CONFLICT 需要一枚匹配的唯一索引
// 才能推断冲突目标 —— 本迁移就是那枚索引，必须在 v3.117.0 之后执行。
//
// 存量重复 fail-closed（与 v3.115.0 同口径）：这里不静默删改业务数据，只报出前几条
// 重复键供运维人工合并；清理后重跑迁移（幂等）即可建索引。
type ClueDedupPartialUniqueMigration struct {
	db           *gorm.DB
	createdIndex bool
}

var _ migration.Migration = (*ClueDedupPartialUniqueMigration)(nil)

func NewClueDedupPartialUniqueMigration(db *gorm.DB) *ClueDedupPartialUniqueMigration {
	return &ClueDedupPartialUniqueMigration{db: db}
}

func (*ClueDedupPartialUniqueMigration) Version() string { return "v3.118.0" }

func (*ClueDedupPartialUniqueMigration) Name() string {
	return "线索导入去重的库级唯一兜底"
}

func (*ClueDedupPartialUniqueMigration) Description() string {
	return "为非空且未软删的 (tenant_id, type, account) 建部分唯一索引；存量重复 fail-closed，幂等可重入；Down 仅撤销本次实际新建的索引"
}

func (m *ClueDedupPartialUniqueMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("clue dedup partial unique migration: db is nil")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))
	if !db.Migrator().HasTable("clues") {
		return nil
	}
	if db.Migrator().HasIndex("clues", ClueDedupPartialUniqueIndexName) {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var duplicates []struct {
			TenantID uint
			Type     int64
			Account  string
			Count    int64
		}
		if err := tx.Raw(`
			SELECT tenant_id, type, account, COUNT(*) AS count
			FROM clues
			WHERE ` + ClueDedupPartialUniqueIndexPredicate + `
			GROUP BY tenant_id, type, account
			HAVING COUNT(*) > 1
			ORDER BY tenant_id, type, account
			LIMIT 10
		`).Scan(&duplicates).Error; err != nil {
			return fmt.Errorf("clue dedup duplicate preflight: %w", err)
		}
		if len(duplicates) > 0 {
			details := make([]string, 0, len(duplicates))
			for _, duplicate := range duplicates {
				details = append(details, fmt.Sprintf(
					"tenant_id=%d type=%d account=%q count=%d",
					duplicate.TenantID,
					duplicate.Type,
					duplicate.Account,
					duplicate.Count,
				))
			}
			return fmt.Errorf(
				"clue dedup duplicate data blocks partial unique index (operator remediation required): %s",
				strings.Join(details, "; "),
			)
		}
		if tx.Migrator().HasIndex("clues", ClueDedupPartialUniqueIndexName) {
			return nil
		}
		if err := tx.Exec(`
			CREATE UNIQUE INDEX ` + ClueDedupPartialUniqueIndexName + `
			ON clues (tenant_id, type, account)
			WHERE ` + ClueDedupPartialUniqueIndexPredicate + `
		`).Error; err != nil {
			return fmt.Errorf("create clue dedup partial unique index: %w", err)
		}
		m.createdIndex = true
		return nil
	})
}

func (m *ClueDedupPartialUniqueMigration) Down(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("clue dedup partial unique migration: db is nil")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))
	if !db.Migrator().HasTable("clues") || !m.createdIndex {
		return nil
	}
	if err := db.Exec(`DROP INDEX IF EXISTS ` + ClueDedupPartialUniqueIndexName).Error; err != nil {
		return fmt.Errorf("drop clue dedup partial unique index: %w", err)
	}
	m.createdIndex = false
	return nil
}
