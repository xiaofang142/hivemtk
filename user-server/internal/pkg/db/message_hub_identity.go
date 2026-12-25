package db

import (
	"strings"
)

const (
	messageHubIdentityIndex = "uni_message_hub_platform_msg_conv"
	messageHubLegacyIndex   = "uni_message_hub_msg_id_conv"
	messageHubLegacyKey     = "uni_message_hub_msg_id"
)

var (
	messageHubAccountColumns = []string{"tenant_id", "group_code", "account_id", "msg_id", "conversation_id", "direction"}
	messageHubLegacyColumns  = [][]string{
		{"platform", "msg_id", "conversation_id"},
		{"platform", "msg_id", "conversation_id", "direction"},
		{"platform", "account_id", "msg_id", "conversation_id", "direction"},
		{"tenant_id", "platform", "msg_id", "conversation_id"},
		{"tenant_id", "platform", "msg_id", "conversation_id", "direction"},
		{"tenant_id", "platform", "account_id", "msg_id", "conversation_id", "direction"},
		{"tenant_id", "group_code", "msg_id", "conversation_id"},
		{"tenant_id", "group_code", "msg_id", "conversation_id", "direction"},
		{"group_code", "msg_id", "conversation_id"},
		{"group_code", "msg_id", "conversation_id", "direction"},
		{"group_code", "account_id", "msg_id", "conversation_id", "direction"},
	}
)

type messageHubIndexState struct {
	Unique           bool   `gorm:"column:is_unique"`
	Valid            bool   `gorm:"column:is_valid"`
	Ready            bool   `gorm:"column:is_ready"`
	Live             bool   `gorm:"column:is_live"`
	Partial          bool   `gorm:"column:is_partial"`
	Expression       bool   `gorm:"column:has_expression"`
	Deferrable       bool   `gorm:"column:is_deferrable"`
	ConstraintBacked bool   `gorm:"column:is_constraint_backed"`
	KeyColumns       int    `gorm:"column:key_columns"`
	IndexColumns     int    `gorm:"column:index_columns"`
	AccessMethod     string `gorm:"column:access_method"`
	Columns          string `gorm:"column:indexed_columns"`
}

func isUsableMessageHubUniqueIndex(index messageHubIndexState) bool {
	return index.Unique && index.Valid && index.Ready && index.Live && !index.Partial &&
		!index.Expression && !index.Deferrable && !index.ConstraintBacked && index.AccessMethod == "btree" &&
		index.KeyColumns == index.IndexColumns
}

func isKnownMessageHubIndexShape(columns string) bool {
	if columns == formatMessageHubColumns(messageHubAccountColumns) {
		return true
	}
	for _, legacyColumns := range messageHubLegacyColumns {
		if columns == formatMessageHubColumns(legacyColumns) {
			return true
		}
	}
	return false
}

func formatMessageHubColumns(columns []string) string {
	return strings.Join(columns, ",")
}
