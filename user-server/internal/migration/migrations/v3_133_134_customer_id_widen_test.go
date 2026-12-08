package migrations

import (
	"context"
	"strings"
	"testing"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"github.com/stretchr/testify/require"
)

// 抖音 sec_uid 76 字符、群聊会话标识 70+，都写不进 varchar(64)。
// 这两个迁移把 customers.douyin_open_id 与全库 customer_id 放宽到 128。
func TestCustomerDouyinOpenIDWidenMigration(t *testing.T) {
	db := testutil.NewTestDB(t, &model.Customer{})
	ctx := tenant.WithSystemScope(context.Background())
	require.NoError(t, db.Exec(`ALTER TABLE customers ALTER COLUMN douyin_open_id TYPE varchar(64)`).Error)

	secUID := "MS4wLjABAAAA2dVYGXpJPURQkVvn6MUh7ywAwckBUhh8UpDubGUokv26CkabusecqUiNfu_hej3o"
	require.Greater(t, len(secUID), 64)

	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, db)
	widen, found := registry.Get("v3.133.0")
	require.True(t, found)
	require.NoError(t, widen.Up(ctx))
	require.NoError(t, widen.Up(ctx))

	require.NoError(t, db.WithContext(ctx).Table("customers").Create(map[string]any{
		"tenant_id": 1, "id": "widen-probe-1", "unified_id": "douyin:" + secUID, "douyin_open_id": secUID,
	}).Error)

	var stored string
	require.NoError(t, db.WithContext(ctx).Raw(
		`SELECT douyin_open_id FROM customers WHERE douyin_open_id <> ''`).Row().Scan(&stored))
	require.Equal(t, secUID, stored, "加宽只能放宽长度，不能截断 sec_uid")

	var colType string
	require.NoError(t, db.WithContext(ctx).Raw(
		`SELECT data_type || '(' || character_maximum_length || ')' FROM information_schema.columns
		 WHERE table_name = 'customers' AND column_name = 'douyin_open_id'`).Row().Scan(&colType))
	require.True(t, strings.Contains(colType, "128"), "douyin_open_id 应为 varchar(128)，实际 %s", colType)
}

func TestCustomerIDWidenAllTablesMigration(t *testing.T) {
	db := testutil.NewTestDB(t, &model.DialogueMemory{}, &model.IntentRecord{}, &model.FeedbackRecordORM{})
	ctx := tenant.WithSystemScope(context.Background())
	for _, table := range []string{"dialogue_memories", "intent_records", "feedback_records"} {
		require.NoError(t, db.Exec(
			`ALTER TABLE `+table+` ALTER COLUMN customer_id TYPE varchar(64)`).Error)
	}

	groupKey := "group:" + strings.Repeat("a", 64)
	require.Greater(t, len(groupKey), 64, "用例前提：群聊标识必须超过 64 字符")

	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, db)
	widen, found := registry.Get("v3.134.0")
	require.True(t, found)
	require.NoError(t, widen.Up(ctx))
	require.NoError(t, widen.Up(ctx))

	var remaining int64
	require.NoError(t, db.WithContext(ctx).Raw(`
		SELECT count(*) FROM information_schema.columns
		WHERE table_schema = 'public' AND column_name = 'customer_id'
		  AND character_maximum_length IS NOT NULL AND character_maximum_length < 128`).Scan(&remaining).Error)
	require.Zero(t, remaining, "加宽后不应再有短于 128 的 customer_id")

	require.NoError(t, db.WithContext(ctx).Table("dialogue_memories").Create(map[string]any{
		"tenant_id": 1, "customer_id": groupKey, "session_id": "sess-probe",
	}).Error)

	var stored string
	require.NoError(t, db.WithContext(ctx).Raw(
		`SELECT customer_id FROM dialogue_memories WHERE session_id = 'sess-probe'`).Row().Scan(&stored))
	require.Equal(t, groupKey, stored, "加宽后群聊标识必须原样落库")
}
