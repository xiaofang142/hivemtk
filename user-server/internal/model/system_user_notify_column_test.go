package model

import (
	"reflect"
	"strings"
	"testing"

	"gorm.io/gorm/schema"
)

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
	for _, name := range []string{"WeComUserID", "FeishuOpenID", "TelegramChatID"} {
		if _, exists := st.FieldByName(name); exists {
			t.Fatalf("SystemUser must not declare legacy notify field %s", name)
		}
	}
	pref := reflect.TypeOf(EmployeeNotifyPreference{})
	senderField, ok := pref.FieldByName("SenderBindings")
	if !ok {
		t.Fatal("EmployeeNotifyPreference missing SenderBindings field")
	}
	if got := systemUserColumnName(senderField, EmployeeNotifyPreference{}.TableName()); got != "sender_bindings" {
		t.Fatalf("EmployeeNotifyPreference.SenderBindings column=%q want sender_bindings", got)
	}
	if jsonKey := strings.Split(senderField.Tag.Get("json"), ",")[0]; jsonKey != "sender_bindings" {
		t.Fatalf("EmployeeNotifyPreference.SenderBindings json=%q want sender_bindings", jsonKey)
	}
	for _, name := range []string{"WeComSenderID", "FeishuSenderID", "TelegramSenderID"} {
		if _, exists := pref.FieldByName(name); exists {
			t.Fatalf("EmployeeNotifyPreference must not declare legacy sender field %s", name)
		}
	}
}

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
