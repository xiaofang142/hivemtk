package model

import "time"

type RetentionArchive struct {
	TenantID uint `gorm:"not null;default:1;index" json:"tenant_id"`

	ID          uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	SourceTable string    `gorm:"type:varchar(64);not null;index:idx_retention_archive_source,priority:1" json:"source_table"`
	SourceID    uint      `gorm:"not null;index:idx_retention_archive_source,priority:2" json:"source_id"`
	RowData     string    `gorm:"type:jsonb;not null" json:"row_data"`
	ArchivedAt  time.Time `gorm:"autoCreateTime;index" json:"archived_at"`
}

func (RetentionArchive) TableName() string {
	return "retention_archives"
}
