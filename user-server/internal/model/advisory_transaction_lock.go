package model

import "gorm.io/gorm"

func acquireTransactionResourceLock(tx *gorm.DB, resource string) error {
	var ignored any
	row := tx.Table("pg_class").Select("pg_advisory_xact_lock(hashtext(?))", resource).Limit(1).Row()
	return row.Scan(&ignored)
}
