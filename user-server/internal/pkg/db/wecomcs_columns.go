package db

import "gorm.io/gorm"

func normalizeWeComCSColumns(database *gorm.DB) error {
	return database.Transaction(func(tx *gorm.DB) error {
		var columns []string
		if err := tx.Raw(`SELECT column_name FROM information_schema.columns
			WHERE table_schema = current_schema() AND table_name = 'wecom_cs_accounts'`).Scan(&columns).Error; err != nil {
			return err
		}
		present := make(map[string]bool, len(columns))
		for _, column := range columns {
			present[column] = true
		}
		if present["open_kf_id"] && !present["open_kfid"] {
			if err := tx.Exec("ALTER TABLE wecom_cs_accounts RENAME COLUMN open_kf_id TO open_kfid").Error; err != nil {
				return err
			}
		}
		if present["cursor_updated"] && !present["cursor_updated_at"] {
			return tx.Exec("ALTER TABLE wecom_cs_accounts RENAME COLUMN cursor_updated TO cursor_updated_at").Error
		}
		return nil
	})
}
