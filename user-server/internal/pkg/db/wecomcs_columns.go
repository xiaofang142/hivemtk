package db

import "gorm.io/gorm"

func normalizeWeComCSColumns(database *gorm.DB) error {
	return database.Transaction(func(tx *gorm.DB) error {
		var columns []string
		if err := tx.Table("information_schema.columns").
			Where("table_schema = current_schema() AND table_name = ?", "wecom_cs_accounts").
			Pluck("column_name", &columns).Error; err != nil {
			return err
		}
		present := make(map[string]bool, len(columns))
		for _, column := range columns {
			present[column] = true
		}
		if present["open_kf_id"] && !present["open_kfid"] {
			if err := tx.Migrator().RenameColumn("wecom_cs_accounts", "open_kf_id", "open_kfid"); err != nil {
				return err
			}
		}
		if present["cursor_updated"] && !present["cursor_updated_at"] {
			return tx.Migrator().RenameColumn("wecom_cs_accounts", "cursor_updated", "cursor_updated_at")
		}
		return nil
	})
}
