package migrations

import (
	"context"
	"errors"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/sourcechannel"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

const sourceChannelNormalizeMigrationVersion = "v3.214.0"

type SourceChannelNormalizeMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*SourceChannelNormalizeMigration)(nil)

func NewSourceChannelNormalizeMigration(db *gorm.DB) *SourceChannelNormalizeMigration {
	return &SourceChannelNormalizeMigration{db: db}
}

func (*SourceChannelNormalizeMigration) Version() string {
	return sourceChannelNormalizeMigrationVersion
}

func (*SourceChannelNormalizeMigration) Name() string {
	return "客户与线索来源渠道值域归一"
}

func (*SourceChannelNormalizeMigration) Description() string {
	return "把 customers.source_channel/clues.source_channel 中的历史品牌别名归一到规范来源平台码，保留未知值与空值"
}

func (m *SourceChannelNormalizeMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil || ctx == nil {
		return errors.New("source channel normalize migration unavailable")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))
	return db.Transaction(func(tx *gorm.DB) error {
		for _, table := range []string{"customers", "clues"} {
			if err := normalizeSourceChannelTable(tx, table); err != nil {
				return err
			}
		}
		return nil
	})
}

func normalizeSourceChannelTable(tx *gorm.DB, table string) error {
	if !tx.Migrator().HasTable(table) || !tx.Migrator().HasColumn(table, "source_channel") {
		return nil
	}
	var values []string
	query := fmt.Sprintf("SELECT DISTINCT source_channel FROM %s WHERE source_channel IS NOT NULL AND source_channel <> '' ORDER BY 1", quoteIdent(table))
	if err := tx.Raw(query).Scan(&values).Error; err != nil {
		return fmt.Errorf("list source_channel values from %s: %w", table, err)
	}
	updateSQL := fmt.Sprintf("UPDATE %s SET source_channel = ? WHERE source_channel = ?", quoteIdent(table))
	for _, value := range values {
		normalized := sourcechannel.Normalize(value)
		if normalized == "" || normalized == value {
			continue
		}
		if err := tx.Exec(updateSQL, normalized, value).Error; err != nil {
			return fmt.Errorf("normalize %s.source_channel %q: %w", table, value, err)
		}
	}
	return nil
}

func (*SourceChannelNormalizeMigration) Down(context.Context) error { return nil }
