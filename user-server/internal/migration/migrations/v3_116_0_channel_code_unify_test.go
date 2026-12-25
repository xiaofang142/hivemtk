package migrations

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

// v3.116.0（渠道主数据补齐与历史渠道码归一）验收判据：
//
//	① 枚举列不得因旧码不是 label 报 22P02：channel_agent_bindings.channel_type
//	   在 v3.22.2 之后是 channel_type_enum，旧码（xhs_web / wechat）只可能来自
//	   varchar 时代，归一化必须按 ::text 比较，否则 PG 先 CAST 字面量就报错。
//	② 写回的规范码先补进枚举：weixin 不在 v3.22.2/v3.92.0/v3.98.0 词表内，
//	   必须在事务外 ADD VALUE，否则写回被 ENUM 拒写。
//	③ 枚举列上的旧码→规范码确实被改写（xhs_web→xiaohongshu、wechat→weixin）。
//	④ 幂等重入：第二次 Up 不报错、行值不变、枚举 label 不重复。
//	⑤ 27 个规范渠道全局行补齐不回归。
//
// 测试库是持久实例：先 DROP TABLE + DROP TYPE 取得确定起点（同 v3_92.0 用例），
// 结束时恢复成 AutoMigrate 默认形态（varchar 列、无 ENUM），不把枚举形态留给后续用例。
func TestChannelCodeUnifyMigration(t *testing.T) {
	if testing.Short() {
		t.Skip("需要测试库")
	}
	database := testutil.NewTestDB(t, &model.ChannelAgentBinding{})
	if database == nil {
		t.Fatal("测试库不可达：v3.116.0 枚举列归一是否收口无法判定（不 Skip，跳过等于没锁）")
	}
	ctx := context.Background()

	// 确定起点：删表（释放类型依赖）→ 删类型（有意外依赖则在此响亮失败，不 CASCADE）。
	if err := database.Exec(`DROP TABLE IF EXISTS channel_agent_bindings`).Error; err != nil {
		t.Fatalf("重置 channel_agent_bindings 失败: %v", err)
	}
	if err := database.Exec(`DROP TABLE IF EXISTS channels`).Error; err != nil {
		t.Fatalf("重置 channels 失败: %v", err)
	}
	if err := database.Exec(`CREATE TABLE channels (
		id BIGSERIAL PRIMARY KEY,
		tenant_id BIGINT NOT NULL DEFAULT 0,
		name VARCHAR(100) NOT NULL DEFAULT '',
		code VARCHAR(64) NOT NULL,
		type VARCHAR(32) NOT NULL DEFAULT '',
		enabled BOOLEAN NOT NULL DEFAULT TRUE,
		remark VARCHAR(500) NOT NULL DEFAULT '',
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		CONSTRAINT uniq_channels_code UNIQUE (code)
	)`).Error; err != nil {
		t.Fatalf("重建旧 channels 表失败: %v", err)
	}
	if err := database.Exec(`DROP TYPE IF EXISTS channel_type_enum`).Error; err != nil {
		t.Fatalf("重置 channel_type_enum 失败（存在未预期依赖，需人工核查）: %v", err)
	}
	t.Cleanup(func() {
		// 恢复 AutoMigrate 默认形态，避免把 ENUM 列留给同进程后续用例。
		_ = database.Exec(`DROP TABLE IF EXISTS channels`).Error
		if err := database.Exec(`DROP TABLE IF EXISTS channel_agent_bindings`).Error; err != nil {
			t.Logf("清理 channel_agent_bindings 失败: %v", err)
			return
		}
		_ = database.Exec(`DROP TYPE IF EXISTS channel_type_enum`).Error
		if err := database.AutoMigrate(&model.ChannelAgentBinding{}); err != nil {
			t.Logf("恢复 channel_agent_bindings 默认形态失败: %v", err)
		}
	})

	// 重建 v3.22.2 存量形态：varchar 列 → 12 值 ENUM。
	if err := database.AutoMigrate(&model.ChannelAgentBinding{}); err != nil {
		t.Fatalf("重建 channel_agent_bindings 失败: %v", err)
	}
	if err := database.Exec(`ALTER TABLE channel_agent_bindings ADD COLUMN IF NOT EXISTS channel_type varchar(32)`).Error; err != nil {
		t.Fatalf("add legacy channel_type column: %v", err)
	}
	if err := NewEnumOptimizeMigration(database).Up(ctx); err != nil {
		t.Fatalf("重建 v3.22.2 存量形态失败: %v", err)
	}
	var dataType string
	if err := database.Raw(
		`SELECT data_type FROM information_schema.columns
		 WHERE table_name = 'channel_agent_bindings' AND column_name = 'channel_type'`,
	).Scan(&dataType).Error; err != nil {
		t.Fatalf("查列类型失败: %v", err)
	}
	if dataType != "USER-DEFINED" {
		t.Fatalf("前置形态不成立：channel_type 应为 ENUM，got data_type=%s", dataType)
	}

	// 旧码只可能以「曾被人工补进枚举」的形态残留在枚举列里；补 label 后落两行，
	// 只为覆盖「枚举列上确实发生改写」这条路径（值本身不是合法 label 时无法落库）。
	for _, legacy := range []string{"xhs_web", "wechat"} {
		if err := database.Exec(`ALTER TYPE channel_type_enum ADD VALUE '` + legacy + `'`).Error; err != nil {
			t.Fatalf("补旧码 label %s 失败: %v", legacy, err)
		}
	}
	for i, legacy := range []string{"xhs_web", "wechat"} {
		if err := database.Exec(
			`INSERT INTO channel_agent_bindings (tenant_id, channel_type, account_id, agent_id)
			 VALUES (1, ?, ?, ?)`, legacy, "acc-s02301-"+legacy, i+1,
		).Error; err != nil {
			t.Fatalf("插入旧码行 %s 失败: %v", legacy, err)
		}
	}

	assertChannelType := func(accountID, want string) {
		t.Helper()
		var got string
		if err := database.Raw(
			`SELECT channel_type::text FROM channel_agent_bindings WHERE account_id = ?`, accountID,
		).Scan(&got).Error; err != nil {
			t.Fatalf("查 %s 的 channel_type 失败: %v", accountID, err)
		}
		if got != want {
			t.Fatalf("%s 的 channel_type 应归一为 %s，got %s", accountID, want, got)
		}
	}

	m := NewChannelCodeUnifyMigration(database)
	if err := m.Up(ctx); err != nil {
		t.Fatalf("①③ 枚举列归一失败（22P02 回归）: %v", err)
	}
	// ② 规范码补进枚举（weixin 是本次唯一不在 v3.22.2/v3.92.0/v3.98.0 词表的写回目标）
	labels := enumLabelsOrFatal(t, database)
	if !labels["weixin"] {
		t.Fatalf("② 写回目标 weixin 未补进 channel_type_enum: %v", labels)
	}
	// ③ 枚举列上的改写确实发生
	assertChannelType("acc-s02301-xhs_web", "xiaohongshu")
	assertChannelType("acc-s02301-wechat", "weixin")

	// ④ 幂等重入：值不变、label 不重复
	labelsAfterFirst := len(labels)
	if err := m.Up(ctx); err != nil {
		t.Fatalf("④ 第二次 Up 失败（幂等回归）: %v", err)
	}
	assertChannelType("acc-s02301-xhs_web", "xiaohongshu")
	assertChannelType("acc-s02301-wechat", "weixin")
	if labels = enumLabelsOrFatal(t, database); len(labels) != labelsAfterFirst {
		t.Fatalf("④ 重入不得重复 ADD VALUE：前 %d 值，后 %d 值", labelsAfterFirst, len(labels))
	}

	// ⑤ 27 个规范渠道全局行补齐
	for _, ch := range canonicalChannels {
		var n int64
		if err := database.Raw(
			`SELECT count(*) FROM channels WHERE tenant_id = 0 AND code = ?`, ch.Code,
		).Scan(&n).Error; err != nil {
			t.Fatalf("⑤ 查规范渠道 %s 失败: %v", ch.Code, err)
		}
		if n != 1 {
			t.Fatalf("⑤ 规范渠道 %s 应恰有 1 行，got %d", ch.Code, n)
		}
	}
}
