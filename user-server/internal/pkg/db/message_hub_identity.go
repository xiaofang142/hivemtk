package db

import (
	"fmt"
	"strings"

	"gorm.io/gorm"
)

const (
	messageHubIdentityIndex = "uni_message_hub_platform_msg_conv"
	messageHubLegacyIndex   = "uni_message_hub_msg_id_conv"
	messageHubLegacyKey     = "uni_message_hub_msg_id"
)

var (
	messageHubAccountColumns = []string{"tenant_id", "platform", "account_id", "msg_id", "conversation_id", "direction"}
	messageHubLegacyColumns  = [][]string{
		{"platform", "msg_id", "conversation_id"},
		{"platform", "msg_id", "conversation_id", "direction"},
		{"platform", "account_id", "msg_id", "conversation_id", "direction"},
		{"tenant_id", "platform", "msg_id", "conversation_id"},
		{"tenant_id", "platform", "msg_id", "conversation_id", "direction"},
	}
)

type messageHubIndexState struct {
	Unique       bool   `gorm:"column:is_unique"`
	Valid        bool   `gorm:"column:is_valid"`
	Ready        bool   `gorm:"column:is_ready"`
	Live         bool   `gorm:"column:is_live"`
	Partial      bool   `gorm:"column:is_partial"`
	Expression   bool   `gorm:"column:has_expression"`
	Deferrable   bool   `gorm:"column:is_deferrable"`
	KeyColumns   int    `gorm:"column:key_columns"`
	IndexColumns int    `gorm:"column:index_columns"`
	AccessMethod string `gorm:"column:access_method"`
	Columns      string `gorm:"column:indexed_columns"`
}

func migrateMessageHubIdentity(database *gorm.DB) error {
	return database.Transaction(func(transaction *gorm.DB) error {
		if err := transaction.Exec("LOCK TABLE message_hub IN ACCESS EXCLUSIVE MODE").Error; err != nil {
			return fmt.Errorf("lock message_hub: %w", err)
		}
		if !transaction.Migrator().HasTable("message_hub") {
			return fmt.Errorf("message_hub table is missing")
		}
		index, exists, err := readMessageHubIndexState(transaction, messageHubIdentityIndex)
		if err != nil {
			return fmt.Errorf("inspect %s: %w", messageHubIdentityIndex, err)
		}
		if exists && !isUsableMessageHubUniqueIndex(index) {
			return fmt.Errorf("%s has an unusable index definition: %+v", messageHubIdentityIndex, index)
		}
		if exists && !isKnownMessageHubIndexShape(index.Columns) {
			return fmt.Errorf("%s has an unknown index shape: %s", messageHubIdentityIndex, index.Columns)
		}
		if exists && index.Columns != formatMessageHubColumns(messageHubAccountColumns) {
			if err := transaction.Exec("DROP INDEX " + messageHubIdentityIndex).Error; err != nil {
				return fmt.Errorf("drop legacy %s: %w", messageHubIdentityIndex, err)
			}
			exists = false
		}
		if err := transaction.Exec("ALTER TABLE message_hub DROP CONSTRAINT IF EXISTS " + messageHubLegacyKey).Error; err != nil {
			return fmt.Errorf("drop legacy %s constraint: %w", messageHubLegacyKey, err)
		}
		if err := transaction.Exec("DROP INDEX IF EXISTS " + messageHubLegacyIndex).Error; err != nil {
			return fmt.Errorf("drop legacy %s: %w", messageHubLegacyIndex, err)
		}
		if !exists {
			if err := transaction.Exec("CREATE UNIQUE INDEX " + messageHubIdentityIndex + " ON message_hub (tenant_id, platform, account_id, msg_id, conversation_id, direction)").Error; err != nil {
				return fmt.Errorf("create account-scoped %s: %w", messageHubIdentityIndex, err)
			}
		}
		index, exists, err = readMessageHubIndexState(transaction, messageHubIdentityIndex)
		if err != nil {
			return fmt.Errorf("verify %s: %w", messageHubIdentityIndex, err)
		}
		if !exists || !isUsableMessageHubUniqueIndex(index) || index.Columns != formatMessageHubColumns(messageHubAccountColumns) {
			return fmt.Errorf("%s did not reach the required account-scoped shape: exists=%t index=%+v", messageHubIdentityIndex, exists, index)
		}
		return nil
	})
}

func readMessageHubIndexState(database *gorm.DB, indexName string) (messageHubIndexState, bool, error) {
	var states []messageHubIndexState
	err := database.Raw(`
		SELECT catalog_index.indisunique AS is_unique,
		       catalog_index.indisvalid AS is_valid,
		       catalog_index.indisready AS is_ready,
		       catalog_index.indislive AS is_live,
		       catalog_index.indpred IS NOT NULL AS is_partial,
		       catalog_index.indexprs IS NOT NULL AS has_expression,
		       COALESCE(bool_or(constraint_row.condeferrable), false) AS is_deferrable,
		       catalog_index.indnkeyatts AS key_columns,
		       catalog_index.indnatts AS index_columns,
		       access_method.amname AS access_method,
		       COALESCE(string_agg(COALESCE(attribute.attname::text, '<expression>'), ',' ORDER BY key.ordinality), '') AS indexed_columns
		FROM pg_index AS catalog_index
		JOIN pg_class AS table_row ON table_row.oid = catalog_index.indrelid
		JOIN pg_namespace AS namespace ON namespace.oid = table_row.relnamespace
		JOIN pg_class AS index_row ON index_row.oid = catalog_index.indexrelid
		JOIN pg_am AS access_method ON access_method.oid = index_row.relam
		CROSS JOIN LATERAL unnest(catalog_index.indkey) WITH ORDINALITY AS key(attnum, ordinality)
		LEFT JOIN pg_attribute AS attribute ON attribute.attrelid = table_row.oid AND attribute.attnum = key.attnum
		LEFT JOIN pg_constraint AS constraint_row ON constraint_row.conindid = catalog_index.indexrelid
		WHERE namespace.nspname = current_schema() AND table_row.relname = 'message_hub' AND index_row.relname = ?
		GROUP BY catalog_index.indexrelid, catalog_index.indisunique, catalog_index.indisvalid,
		         catalog_index.indisready, catalog_index.indislive, catalog_index.indpred IS NOT NULL,
		         catalog_index.indexprs IS NOT NULL, catalog_index.indnkeyatts,
		         catalog_index.indnatts, access_method.amname`, indexName).Scan(&states).Error
	if err != nil {
		return messageHubIndexState{}, false, err
	}
	if len(states) > 1 {
		return messageHubIndexState{}, false, fmt.Errorf("index name resolves to %d entries", len(states))
	}
	if len(states) == 0 {
		return messageHubIndexState{}, false, nil
	}
	return states[0], true, nil
}

func isUsableMessageHubUniqueIndex(index messageHubIndexState) bool {
	return index.Unique && index.Valid && index.Ready && index.Live && !index.Partial &&
		!index.Expression && !index.Deferrable && index.AccessMethod == "btree" &&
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
