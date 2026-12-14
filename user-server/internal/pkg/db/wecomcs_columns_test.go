package db

import (
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

type legacyWeComCSAccount struct {
	ID            uint   `gorm:"primaryKey;autoIncrement"`
	TenantID      uint   `gorm:"not null;default:1"`
	AccountName   string `gorm:"type:varchar(100);not null"`
	CorpID        string `gorm:"type:varchar(100);not null"`
	Secret        string `gorm:"type:varchar(200);not null"`
	OpenKfID      string `gorm:"type:varchar(100);not null;index"`
	SyncCursor    string `gorm:"type:varchar(512)"`
	CursorUpdated *time.Time
}

func (legacyWeComCSAccount) TableName() string { return "wecom_cs_accounts" }

func TestWeComCSLegacyColumnsPreserveAccountAndCursor(t *testing.T) {
	database := testutil.NewTestDB(t).Begin()
	defer database.Rollback()
	if err := database.Exec("CREATE SCHEMA wecomcs_upgrade").Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Exec("SET LOCAL search_path TO wecomcs_upgrade").Error; err != nil {
		t.Fatal(err)
	}
	if err := database.AutoMigrate(&legacyWeComCSAccount{}); err != nil {
		t.Fatal(err)
	}
	updated := time.Now().UTC().Truncate(time.Second)
	account := legacyWeComCSAccount{TenantID: 1, AccountName: "support", CorpID: "corp", Secret: "sim", OpenKfID: "kf-one", SyncCursor: "page-7", CursorUpdated: &updated}
	if err := database.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := normalizeWeComCSColumns(database); err != nil {
			t.Fatal(err)
		}
		if err := database.AutoMigrate(&model.WeComCSAccount{}); err != nil {
			t.Fatal(err)
		}
		var current model.WeComCSAccount
		if err := database.First(&current, account.ID).Error; err != nil {
			t.Fatal(err)
		}
		if current.OpenKfID != account.OpenKfID || current.SyncCursor != account.SyncCursor || current.CursorUpdated == nil || !current.CursorUpdated.Equal(updated) {
			t.Fatal("升级后客服号或拉取进度不一致")
		}
	}
}
