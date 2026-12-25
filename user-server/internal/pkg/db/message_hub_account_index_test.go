package db

import (
	"fmt"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestMessageHubAccountIndex_ModelScope(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{})
	unique, partial, columns, exists := batchM5IndexShape(t, database, batchM5HubIndexName)
	if !exists || !unique || partial || columns != "tenant_id,group_code,account_id,msg_id,conversation_id,direction" {
		t.Fatalf("账号级消息索引不符：存在=%v 唯一=%v 部分=%v 列=%s", exists, unique, partial, columns)
	}
	for _, account := range []string{"029-account-a", "029-account-b"} {
		message := batchM5HubRow("douyin", "029-shared-event", "029-shared-group")
		message.AccountID = account
		if err := database.Create(message).Error; err != nil {
			t.Fatalf("不同账号的相同消息标识必须分别持久化：account=%s err=%v", account, err)
		}
	}
	duplicate := batchM5HubRow("douyin", "029-shared-event", "029-shared-group")
	duplicate.AccountID = "029-account-a"
	if err := database.Create(duplicate).Error; err == nil || !strings.Contains(err.Error(), batchM5HubIndexName) {
		t.Fatalf("同账号完整消息身份重复必须被唯一索引拒绝：%v", err)
	}
}

func TestMessageHubAccountIndex_UpgradeExistingScope(t *testing.T) {
	for _, columns := range []string{
		"group_code,msg_id,conversation_id",
		"tenant_id,group_code,msg_id,conversation_id",
		"group_code,msg_id,conversation_id,direction",
		"group_code,account_id,msg_id,conversation_id,direction",
		"tenant_id,group_code,msg_id,conversation_id,direction",
	} {
		t.Run(columns, func(t *testing.T) {
			database := testutil.NewTestDB(t, &model.MessageHub{})
			testutil.ResetSchema(t, database, &model.MessageHub{})
			t.Cleanup(func() { testutil.ResetSchema(t, database, &model.MessageHub{}) })
			previous := DB
			DB = database
			t.Cleanup(func() { DB = previous })
			if err := database.Exec("DROP INDEX " + batchM5HubIndexName).Error; err != nil {
				t.Fatalf("准备旧索引失败：%v", err)
			}
			if err := database.Exec("CREATE UNIQUE INDEX " + batchM5HubIndexName + " ON message_hub (" + columns + ")").Error; err != nil {
				t.Fatalf("建立旧索引失败：%v", err)
			}
			first := batchM5HubRow("douyin", "029-upgrade-event", "029-upgrade-group")
			first.AccountID = "029-upgrade-a"
			if err := database.Create(first).Error; err != nil {
				t.Fatalf("保存升级前消息失败：%v", err)
			}
			postMigrateMessageHubUniqueIndex()
			postMigrateMessageHubUniqueIndex()
			unique, partial, actual, exists := batchM5IndexShape(t, database, batchM5HubIndexName)
			if !exists || !unique || partial || actual != "tenant_id,group_code,account_id,msg_id,conversation_id,direction" {
				t.Fatalf("旧索引未升级为账号级身份：旧=%s 新=%s 唯一=%v 存在=%v", columns, actual, unique, exists)
			}
			second := batchM5HubRow("douyin", "029-upgrade-event", "029-upgrade-group")
			second.AccountID = "029-upgrade-b"
			if err := database.Create(second).Error; err != nil {
				t.Fatalf("升级后不同账号仍发生消息冲突：%v", err)
			}
			var count int64
			if err := database.Model(&model.MessageHub{}).Where("msg_id = ?", first.MsgID).Count(&count).Error; err != nil || count != 2 {
				t.Fatalf("升级前后消息未完整保留：count=%d err=%v", count, err)
			}
		})
	}
}

func TestMessageHubAccountIndex_UpgradePreMigrationPlatformScope(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{})
	testutil.ResetSchema(t, database, &model.MessageHub{})
	t.Cleanup(func() { testutil.ResetSchema(t, database, &model.MessageHub{}) })
	previous := DB
	DB = database
	t.Cleanup(func() { DB = previous })
	for _, statement := range []string{
		"ALTER TABLE message_hub ADD COLUMN platform varchar(30) NOT NULL DEFAULT ''",
		"DROP INDEX " + batchM5HubIndexName,
		"CREATE UNIQUE INDEX " + batchM5HubIndexName + " ON message_hub (tenant_id,platform,account_id,msg_id,conversation_id,direction)",
	} {
		if err := database.Exec(statement).Error; err != nil {
			t.Fatalf("准备迁移前消息索引失败：%v", err)
		}
	}
	message := batchM5HubRow("personal_wx", "pre-migration-event", "pre-migration-conversation")
	message.AccountID = "pre-migration-account"
	if err := database.Create(message).Error; err != nil {
		t.Fatalf("保存迁移前消息失败：%v", err)
	}
	if err := database.Exec("UPDATE message_hub SET group_code = '', platform = 'personal_wx' WHERE id = ?", message.ID).Error; err != nil {
		t.Fatalf("设置迁移前消息值失败：%v", err)
	}
	postMigrateMessageHubUniqueIndex()
	unique, partial, actual, exists := batchM5IndexShape(t, database, batchM5HubIndexName)
	if !exists || !unique || partial || actual != "tenant_id,group_code,account_id,msg_id,conversation_id,direction" {
		t.Fatalf("迁移前平台索引未升级为分组身份：旧=%s 新=%s 唯一=%v 存在=%v", "tenant_id,platform,account_id,msg_id,conversation_id,direction", actual, unique, exists)
	}
	var count int64
	if err := database.Model(&model.MessageHub{}).Where("id = ?", message.ID).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("迁移前消息未保留：count=%d err=%v", count, err)
	}
}

func TestMessageHubAccountIndex_FailedUpgradePreservesLegacyGuard(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{})
	testutil.ResetSchema(t, database, &model.MessageHub{})
	t.Cleanup(func() { testutil.ResetSchema(t, database, &model.MessageHub{}) })
	previous := DB
	DB = database
	t.Cleanup(func() { DB = previous })
	for _, statement := range []string{
		"DROP INDEX " + batchM5HubIndexName,
		"CREATE UNIQUE INDEX " + batchM5HubIndexName + " ON message_hub (tenant_id,group_code,msg_id,conversation_id)",
		"ALTER TABLE message_hub RENAME COLUMN account_id TO account_id_unavailable",
	} {
		if err := database.Exec(statement).Error; err != nil {
			t.Fatalf("准备索引升级故障失败：%v", err)
		}
	}
	t.Cleanup(func() {
		if err := database.Exec("ALTER TABLE message_hub RENAME COLUMN account_id_unavailable TO account_id").Error; err != nil {
			t.Errorf("恢复故障夹具字段失败：%v", err)
		}
	})
	var startupFailure any
	func() {
		defer func() { startupFailure = recover() }()
		postMigrateMessageHubUniqueIndex()
	}()
	if startupFailure == nil || !strings.Contains(fmt.Sprint(startupFailure), "message_hub") {
		t.Fatalf("索引迁移失败必须阻止启动：%v", startupFailure)
	}
	unique, partial, columns, exists := batchM5IndexShape(t, database, batchM5HubIndexName)
	if !exists || !unique || partial || columns != "tenant_id,group_code,msg_id,conversation_id" {
		t.Fatalf("升级失败必须保留旧去重约束：存在=%v 唯一=%v 部分=%v 列=%s", exists, unique, partial, columns)
	}
}
