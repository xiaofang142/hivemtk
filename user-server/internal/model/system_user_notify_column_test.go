package model

import (
	"reflect"
	"strings"
	"testing"

	"gorm.io/gorm/schema"
)

// 通知标识三列的列名必须与 json 键一致，且必须与迁移真正建出来的列同名。
//
// 这条不能用「代码里写了就行」来保证：GORM 的默认命名把 WeCom 拆成 we_com，
// 于是 WeComUserID 落到 we_com_user_id，而迁移建的是 wecom_user_id。线上实测
// system_users 里两列并存，人员管理里填的企微 userid 落在迁移列上、程序读写
// 空的那一列 —— 接口返回恒为空串，线索通知的企微通道因此永远「未配置身份」。
func TestSystemUserNotifyIdentitiesColumnNames(t *testing.T) {
	st := reflect.TypeOf(SystemUser{})
	table := SystemUser{}.TableName()
	f, ok := st.FieldByName("NotifyIdentities")
	if !ok {
		t.Fatal("SystemUser missing NotifyIdentities field")
	}
	if got := systemUserColumnName(f, table); got != "notify_identities" {
		t.Fatalf("SystemUser.NotifyIdentities column=%q want notify_identities", got)
	}
	if jsonKey := strings.Split(f.Tag.Get("json"), ",")[0]; jsonKey != "notify_identities" {
		t.Fatalf("SystemUser.NotifyIdentities json=%q want notify_identities", jsonKey)
	}
	legacy := map[string]string{
		"WeComUserID":    "wecom_user_id",
		"FeishuOpenID":   "feishu_open_id",
		"TelegramChatID": "telegram_chat_id",
	}
	for _, name := range []string{"WeComUserID", "FeishuOpenID", "TelegramChatID"} {
		field, exists := st.FieldByName(name)
		if !exists {
			t.Fatalf("SystemUser missing legacy column field %s", name)
		}
		if got := systemUserColumnName(field, table); got != legacy[name] {
			t.Fatalf("SystemUser.%s column=%q want %q", name, got, legacy[name])
		}
		if jsonKey := strings.Split(field.Tag.Get("json"), ",")[0]; jsonKey != "-" {
			t.Fatalf("SystemUser.%s json=%q want hidden", name, jsonKey)
		}
	}
}

// systemUserColumnName 算出 AutoMigrate 会把这一列落成什么名字。
func systemUserColumnName(f reflect.StructField, table string) string {
	if tag := f.Tag.Get("gorm"); tag != "" {
		for _, part := range strings.Split(tag, ";") {
			if strings.HasPrefix(part, "column:") {
				return strings.TrimPrefix(part, "column:")
			}
		}
	}
	return schema.NamingStrategy{}.ColumnName(table, f.Name)
}
