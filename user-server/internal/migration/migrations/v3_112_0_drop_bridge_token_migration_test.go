package migrations

import (
	"context"
	"os"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestDropBridgeTokenUsesAccountRotationAuthority(t *testing.T) {
	for _, source := range []string{"go", "sql"} {
		t.Run(source, func(t *testing.T) {
			database := testutil.NewTestDB(t, &model.ChannelAccount{}, &model.PlatformConfigKV{}, &model.SystemConfigKV{})
			if err := database.Exec("DROP TABLE IF EXISTS channel_identify_codes").Error; err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(time.Minute).Truncate(time.Microsecond)
			account := model.ChannelAccount{TenantID: 1, ChannelID: 51, Name: "迁移账号", DataScope: "{}", IdentifyCode: "cid_migration_current", PrevCode: "cid_migration_previous", PrevValidUntil: &deadline, Status: 1}
			if err := database.Create(&account).Error; err != nil {
				t.Fatal(err)
			}
			for _, table := range []string{"platform_config_kv", "system_config_kv"} {
				if err := database.Exec("INSERT INTO " + table + " (key,value) VALUES ('bridge_ingest_token','synthetic'),('bridge_ingest_token_prev','synthetic'),('preserved','keep')").Error; err != nil {
					t.Fatal(err)
				}
			}
			for range 2 {
				var err error
				if source == "go" {
					err = NewDropBridgeTokenMigration(database).Up(context.Background())
				} else {
					var sql []byte
					sql, err = os.ReadFile("../../../../migrations/095_drop_bridge_token.sql")
					if err == nil {
						err = database.Exec(string(sql)).Error
					}
				}
				if err != nil {
					t.Fatalf("迁移必须在无废表时可重复执行: %v", err)
				}
			}
			var got model.ChannelAccount
			if err := database.First(&got, account.ID).Error; err != nil {
				t.Fatal(err)
			}
			if got.IdentifyCode != account.IdentifyCode || got.PrevCode != account.PrevCode || got.PrevValidUntil == nil || !got.PrevValidUntil.Equal(deadline) {
				t.Fatal("迁移改变了账号识别码或有效窗口")
			}
			for _, table := range []string{"platform_config_kv", "system_config_kv"} {
				var count int64
				if err := database.Table(table).Where("key IN ?", []string{"bridge_ingest_token", "bridge_ingest_token_prev"}).Count(&count).Error; err != nil || count != 0 {
					t.Fatalf("旧凭证未清除: count=%d err=%v", count, err)
				}
				if err := database.Table(table).Where("key = ?", "preserved").Count(&count).Error; err != nil || count != 1 {
					t.Fatalf("无关配置被修改: count=%d err=%v", count, err)
				}
			}
		})
	}
}
