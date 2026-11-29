package migrations

import (
	"context"
	"testing"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

// v3.18.0 / v3.18.1 的 ai_suggestions.session_id 前缀改写回归（S024 F-03）。
//
// 原实现 `SUBSTRING(session_id FROM ?)` 的第二个参数是 text，PostgreSQL 解析为
// POSIX 正则重载；正则不匹配时返回 NULL，`new || NULL` 把 session_id 静默写成
// NULL。修复为 substr(text, length(prefix)+1) 后，Up/Down 都必须保留后缀。
func TestLegacyWebPurgeMigration_AISuggestionsSessionIDNotNulled(t *testing.T) {
	if testing.Short() {
		t.Skip("需要测试库")
	}
	database := testutil.NewTestDB(t)
	if database == nil {
		t.Fatal("测试库不可达：session_id 改写是否写 NULL 无法判定（不 Skip）")
	}
	ctx := context.Background()

	prepareLegacyWebPurgeTables(t, database)
	const marker = "s024-fix-"

	// 4 行种子：三个旧前缀 + 一个原生行（Up 不得改写）；另插一行 NULL 作为对照。
	seeds := []struct{ key, value string }{
		{"a", "xhs_web:" + marker + "a"},
		{"b", "xhs:" + marker + "b"},
		{"c", "douyin_web:" + marker + "c"},
		{"native", "xiaohongshu:" + marker + "native"},
	}
	for _, s := range seeds {
		if err := database.Exec(
			`INSERT INTO ai_suggestions (session_id) VALUES (?)`, s.value,
		).Error; err != nil {
			t.Fatalf("预置 ai_suggestions %q 失败: %v", s.value, err)
		}
	}
	var nullID uint
	if err := database.Raw(
		`INSERT INTO ai_suggestions (session_id) VALUES (NULL) RETURNING id`,
	).Scan(&nullID).Error; err != nil {
		t.Fatalf("预置 NULL session_id 对照行失败: %v", err)
	}
	t.Cleanup(func() {
		_ = database.Exec(`DELETE FROM ai_suggestions WHERE session_id LIKE ?`, "%"+marker+"%").Error
		_ = database.Exec(`DELETE FROM ai_suggestions WHERE id = ?`, nullID).Error
	})

	cases := []struct {
		name string
		m    migration.Migration
	}{
		{"v3.18.0", NewBridgeChannelUnifyV2Migration(database)},
		{"v3.18.1", NewBridgeChannelUnifyV3_18_1Migration(database)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// 每个子用例从确定的旧前缀起点开始（上一个子用例的 Down 会改回旧码）。
			for _, s := range seeds {
				if err := database.Exec(
					`UPDATE ai_suggestions SET session_id = ? WHERE session_id LIKE ?`,
					s.value, "%"+marker+s.key,
				).Error; err != nil {
					t.Fatalf("重置种子行 %s 失败: %v", s.value, err)
				}
			}

			if err := tc.m.Up(ctx); err != nil {
				t.Fatalf("Up 失败: %v", err)
			}
			assertSessionID(t, database, "xhs_web:"+marker+"a", "xiaohongshu:"+marker+"a")
			assertSessionID(t, database, "xhs:"+marker+"b", "xiaohongshu:"+marker+"b")
			assertSessionID(t, database, "douyin_web:"+marker+"c", "douyin:"+marker+"c")
			// 原生行在 Up 中不匹配旧前缀，应保持不变。
			assertSessionID(t, database, "", "xiaohongshu:"+marker+"native")

			// Down 走同一修复：回滚后仍必须保留后缀（不是 NULL）。
			if err := tc.m.Down(ctx); err != nil {
				t.Fatalf("Down 失败: %v", err)
			}
			assertSessionID(t, database, "xiaohongshu:"+marker+"a", "xhs_web:"+marker+"a")
			assertSessionID(t, database, "douyin:"+marker+"c", "douyin_web:"+marker+"c")
		})
	}
}

// prepareLegacyWebPurgeTables 以最小列形态准备 v3.18/v3.18.1 触及的 6 张表。
// channel_agent_bindings.channel_type 若被前序 ENUM 用例转成 USER-DEFINED，
// 先回落 varchar——否则 `WHERE channel_type = 'xhs_web'` 会先报 22P02，
// 掩盖本用例要验证的 session_id 路径。
func prepareLegacyWebPurgeTables(t *testing.T, db *gorm.DB) {
	t.Helper()
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS message_hub (id BIGSERIAL PRIMARY KEY, platform VARCHAR(30))`,
		`ALTER TABLE message_hub ADD COLUMN IF NOT EXISTS extra JSONB`,
		`CREATE TABLE IF NOT EXISTS customer_sessions (id BIGSERIAL PRIMARY KEY, platform VARCHAR(30))`,
		`CREATE TABLE IF NOT EXISTS inbox_conversations (id BIGSERIAL PRIMARY KEY, platform VARCHAR(30))`,
		`CREATE TABLE IF NOT EXISTS bridge_accounts (id BIGSERIAL PRIMARY KEY,
			channel VARCHAR(30), account_id VARCHAR(64))`,
		`CREATE TABLE IF NOT EXISTS channel_agent_bindings (id BIGSERIAL PRIMARY KEY, channel_type VARCHAR(30))`,
		`CREATE TABLE IF NOT EXISTS ai_suggestions (id BIGSERIAL PRIMARY KEY, session_id VARCHAR(120))`,
	}
	for _, sql := range stmts {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatalf("准备表失败 (%s): %v", sql, err)
		}
	}

	var dataType string
	if err := db.Raw(
		`SELECT data_type FROM information_schema.columns
		 WHERE table_schema = 'public' AND table_name = 'channel_agent_bindings'
		   AND column_name = 'channel_type'`,
	).Scan(&dataType).Error; err != nil {
		t.Fatalf("查 channel_agent_bindings.channel_type 类型失败: %v", err)
	}
	if dataType == "USER-DEFINED" {
		if err := db.Exec(
			`ALTER TABLE channel_agent_bindings ALTER COLUMN channel_type TYPE VARCHAR(30) USING channel_type::text`,
		).Error; err != nil {
			t.Fatalf("回落 channel_type 为 varchar 失败: %v", err)
		}
	}
}

// assertSessionID 断言 wantID 存在；旧值 oldID（非空时）不得残留。
// 修复前的 NULL 缺陷会让 wantID 压根不存在，这里必然失败。
func assertSessionID(t *testing.T, db *gorm.DB, oldID, wantID string) {
	t.Helper()
	var got string
	if err := db.Raw(
		`SELECT session_id FROM ai_suggestions WHERE session_id = ? LIMIT 1`, wantID,
	).Scan(&got).Error; err != nil {
		t.Fatalf("读 session_id=%q 失败: %v", wantID, err)
	}
	if got != wantID {
		t.Fatalf("session_id 应为 %q（旧值 %q 的后缀必须保留，写 NULL 即缺陷），got %q", wantID, oldID, got)
	}
	if oldID == "" {
		return
	}
	var oldCount int64
	if err := db.Raw(
		`SELECT count(*) FROM ai_suggestions WHERE session_id = ?`, oldID,
	).Scan(&oldCount).Error; err != nil {
		t.Fatalf("统计旧值 %q 失败: %v", oldID, err)
	}
	if oldCount != 0 {
		t.Fatalf("旧值 %q 仍残留 %d 行：改写未生效", oldID, oldCount)
	}
}
