package migrations

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

const groupGateTablesMigrationVersion = "v3.213.0"

type GroupGateTablesMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*GroupGateTablesMigration)(nil)

func NewGroupGateTablesMigration(db *gorm.DB) *GroupGateTablesMigration {
	return &GroupGateTablesMigration{db: db}
}

func (*GroupGateTablesMigration) Version() string { return groupGateTablesMigrationVersion }

func (*GroupGateTablesMigration) Name() string {
	return "群组准入策略与成员台账通用化"
}

func (*GroupGateTablesMigration) Description() string {
	return "将 telegram_group_gates/telegram_group_members 数据迁移到 group_gate_policies/group_gate_members 并删除旧表"
}

func (m *GroupGateTablesMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil || ctx == nil {
		return errors.New("group gate tables migration unavailable")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.AutoMigrate(&model.GroupGatePolicy{}, &model.GroupGateMember{}); err != nil {
			return fmt.Errorf("ensure group gate tables: %w", err)
		}
		if err := migrateLegacyGroupGateTable(tx, "telegram_group_gates", "group_gate_policies"); err != nil {
			return err
		}
		if err := migrateLegacyGroupGateTable(tx, "telegram_group_members", "group_gate_members"); err != nil {
			return err
		}
		return nil
	})
}

func (*GroupGateTablesMigration) Down(context.Context) error { return nil }

func ensureNoLegacyGroupGateConflict(tx *gorm.DB, legacyTable, targetTable string, legacyCols, targetCols map[string]string) error {
	var conditions []string
	if _, legacyHas := legacyCols["id"]; legacyHas {
		if _, targetHas := targetCols["id"]; targetHas {
			conditions = append(conditions, "target.id = legacy.id")
		}
	}
	keyColumns := []string{"account_id", "chat_id"}
	if targetTable == "group_gate_members" {
		keyColumns = append(keyColumns, "user_id")
	}
	keyMatches := true
	for _, column := range keyColumns {
		if _, ok := legacyCols[column]; !ok {
			keyMatches = false
			break
		}
		if _, ok := targetCols[column]; !ok {
			keyMatches = false
			break
		}
	}
	if keyMatches {
		parts := make([]string, 0, len(keyColumns))
		for _, column := range keyColumns {
			parts = append(parts, fmt.Sprintf("target.%s = legacy.%s", quoteIdent(column), quoteIdent(column)))
		}
		conditions = append(conditions, "("+strings.Join(parts, " AND ")+")")
	}
	if len(conditions) == 0 {
		return nil
	}
	var count int64
	query := fmt.Sprintf(`SELECT COUNT(*) FROM %s legacy JOIN %s target ON %s`,
		quoteIdent(legacyTable), quoteIdent(targetTable), strings.Join(conditions, " OR "))
	if err := tx.Raw(query).Scan(&count).Error; err != nil {
		return fmt.Errorf("check legacy group gate conflicts for %s: %w", legacyTable, err)
	}
	if count > 0 {
		return fmt.Errorf("legacy group gate table %s has %d rows conflicting with %s", legacyTable, count, targetTable)
	}
	return nil
}

func migrateLegacyGroupGateTable(tx *gorm.DB, legacyTable, targetTable string) error {
	if !tx.Migrator().HasTable(legacyTable) {
		return nil
	}
	legacyCols, err := adapterTableColumns(tx, legacyTable)
	if err != nil {
		return err
	}
	targetCols, err := adapterTableColumns(tx, targetTable)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(targetCols))
	for name := range targetCols {
		names = append(names, name)
	}
	sortStrings(names)
	insertCols := make([]string, 0, len(names))
	selectExprs := make([]string, 0, len(names))
	for _, name := range names {
		if _, ok := legacyCols[name]; !ok {
			continue
		}
		insertCols = append(insertCols, quoteIdent(name))
		if name == "id" {
			selectExprs = append(selectExprs, quoteIdent(name))
			continue
		}
		if name == "tenant_id" {
			selectExprs = append(selectExprs, "COALESCE("+quoteIdent(name)+", 1)")
			continue
		}
		selectExprs = append(selectExprs, quoteIdent(name))
	}
	if err := ensureNoLegacyGroupGateConflict(tx, legacyTable, targetTable, legacyCols, targetCols); err != nil {
		return err
	}
	statement := fmt.Sprintf(`INSERT INTO %s (%s)
SELECT %s FROM %s`,
		quoteIdent(targetTable), strings.Join(insertCols, ", "),
		strings.Join(selectExprs, ", "), quoteIdent(legacyTable))
	if err := tx.Exec(statement).Error; err != nil {
		return fmt.Errorf("copy %s into %s: %w", legacyTable, targetTable, err)
	}
	sequence := targetTable + "_id_seq"
	if err := tx.Exec(fmt.Sprintf("SELECT setval(pg_get_serial_sequence(?, 'id'), GREATEST(COALESCE((SELECT MAX(id) FROM %s), 0), 1), true)", quoteIdent(targetTable)), targetTable).Error; err != nil {
		return fmt.Errorf("reset sequence %s: %w", sequence, err)
	}
	if err := tx.Exec("DROP TABLE IF EXISTS " + quoteIdent(legacyTable) + " CASCADE").Error; err != nil {
		return fmt.Errorf("drop legacy gate table %s: %w", legacyTable, err)
	}
	return nil
}

func sortStrings(values []string) {
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j] < values[j-1]; j-- {
			values[j], values[j-1] = values[j-1], values[j]
		}
	}
}
