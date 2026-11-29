package migrations

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

// v3.22.2（ENUM 化）回归：枚举词表必须覆盖代码常量，且存量行里的新值不能把
// `ALTER COLUMN ... USING col::text::enum` 打成 22P02（那会让整条迁移链中止）。
//
// 判据：
//
//	① 复刻存量库形态：v3.22.2 原版词表（3 / 12 值）的 ENUM 已存在，表里已有
//	   lead_mining / qq / wecomcs / onebot / slack / wecombot / custom 行；
//	② Up 不报错（修复前 22P02：invalid input value for enum），行值原样保留；
//	③ 枚举域补齐这 7 个模型常量（agent_type_enum / channel_type_enum）；
//	④ 幂等重入不重复 ADD VALUE。
//
// 测试库是持久实例：先 DROP TABLE + DROP TYPE 取得确定起点（同包无用例
// t.Parallel），结束时恢复 AutoMigrate 默认形态，不把 ENUM 列留给后续用例。
func TestEnumOptimizeMigration_UpCoversModelEnumValues(t *testing.T) {
	if testing.Short() {
		t.Skip("需要测试库")
	}
	database := testutil.NewTestDB(t)
	if database == nil {
		t.Fatal("测试库不可达：枚举域覆盖无法判定（不 Skip，跳过等于没锁）")
	}
	ctx := context.Background()

	reset := func() {
		t.Helper()
		for _, tbl := range []string{"ai_agents", "channel_agent_bindings"} {
			if err := database.Exec(`DROP TABLE IF EXISTS ` + tbl).Error; err != nil {
				t.Fatalf("重置 %s 失败: %v", tbl, err)
			}
		}
		for _, typ := range []string{"agent_type_enum", "agent_mode_enum", "channel_type_enum"} {
			if err := database.Exec(`DROP TYPE IF EXISTS ` + typ).Error; err != nil {
				t.Fatalf("重置 %s 失败（存在未预期依赖，需人工核查）: %v", typ, err)
			}
		}
	}
	reset()
	t.Cleanup(func() {
		reset()
		if err := database.AutoMigrate(&model.AIAgent{}, &model.ChannelAgentBinding{}); err != nil {
			t.Logf("恢复 ai_agents / channel_agent_bindings 默认形态失败: %v", err)
		}
	})

	// ① 存量形态：v3.22.2 原版词表 + 数据行先于迁移存在。
	frozen := []string{
		`CREATE TYPE agent_type_enum AS ENUM ('sales', 'customer_service', 'hybrid')`,
		`CREATE TYPE channel_type_enum AS ENUM ('telegram', 'wecom', 'feishu', 'whatsapp',
			'dingtalk', 'douyin', 'xiaohongshu', 'kuaishou', 'xianyu', 'tiktok', 'web', 'web_embed')`,
		`CREATE TABLE ai_agents (id BIGSERIAL PRIMARY KEY,
			agent_type VARCHAR(32) DEFAULT 'sales', agent_mode VARCHAR(16) DEFAULT 'passive')`,
		`CREATE TABLE channel_agent_bindings (id BIGSERIAL PRIMARY KEY, channel_type VARCHAR(32))`,
		`INSERT INTO ai_agents (agent_type) VALUES ('lead_mining')`,
		`INSERT INTO channel_agent_bindings (channel_type) VALUES ('qq'), ('wecomcs'),
			('onebot'), ('slack'), ('wecombot'), ('custom')`,
	}
	for _, sql := range frozen {
		if err := database.Exec(sql).Error; err != nil {
			t.Fatalf("构造存量形态失败 (%s): %v", sql, err)
		}
	}

	// ② Up 必须把新 label 补进枚举后再转换列。
	m := NewEnumOptimizeMigration(database)
	if err := m.Up(ctx); err != nil {
		t.Fatalf("② Up 失败（存量新值应被补进枚举而非 22P02）: %v", err)
	}

	// ③ 行值原样保留 + 模型常量全部在枚举域内。
	wantAgent := []string{
		string(model.AgentTypeSales),
		string(model.AgentTypeCustomerService),
		string(model.AgentTypeHybrid),
		string(model.AgentTypeLeadMining),
	}
	wantChannel := []string{
		string(model.ChannelTypeTelegram), string(model.ChannelTypeWeCom),
		string(model.ChannelTypeFeishu), string(model.ChannelTypeWhatsApp),
		string(model.ChannelTypeDingTalk), string(model.ChannelTypeDouyin),
		string(model.ChannelTypeXiaohongshu), string(model.ChannelTypeKuaishou),
		string(model.ChannelTypeXianyu), string(model.ChannelTypeTikTok),
		string(model.ChannelTypeWeb), string(model.ChannelTypeWebEmbed),
		string(model.ChannelTypeQQ), string(model.ChannelTypeWeComCS),
		string(model.ChannelTypeOneBot), string(model.ChannelTypeSlack),
		string(model.ChannelTypeWeCombBot), "custom",
	}
	assertEnumCovers(t, database, "agent_type_enum", wantAgent)
	assertEnumCovers(t, database, "channel_type_enum", wantChannel)

	var gotAgent string
	if err := database.Raw(`SELECT agent_type::text FROM ai_agents LIMIT 1`).Scan(&gotAgent).Error; err != nil {
		t.Fatalf("② 读回 agent_type 失败: %v", err)
	}
	if gotAgent != string(model.AgentTypeLeadMining) {
		t.Fatalf("② agent_type 应保留 lead_mining，got %q", gotAgent)
	}
	var gotChannels []string
	if err := database.Raw(
		`SELECT channel_type::text FROM channel_agent_bindings ORDER BY id`,
	).Scan(&gotChannels).Error; err != nil {
		t.Fatalf("② 读回 channel_type 失败: %v", err)
	}
	for i, want := range []string{"qq", "wecomcs", "onebot", "slack", "wecombot", "custom"} {
		if i >= len(gotChannels) || gotChannels[i] != want {
			t.Fatalf("② channel_type 第 %d 行应为 %s，got %v", i, want, gotChannels)
		}
	}

	// ④ 幂等重入：label 数量不变、不重复。
	before := enumLabelCount(t, database, "agent_type_enum") + enumLabelCount(t, database, "channel_type_enum")
	if err := m.Up(ctx); err != nil {
		t.Fatalf("④ 二次 Up 应幂等: %v", err)
	}
	after := enumLabelCount(t, database, "agent_type_enum") + enumLabelCount(t, database, "channel_type_enum")
	if before != after {
		t.Fatalf("④ 重入不得重复 ADD VALUE：前 %d 值，后 %d 值", before, after)
	}
}

// assertEnumCovers 断言枚举域包含全部期望 label（顺序不敏感）。
func assertEnumCovers(t *testing.T, db *gorm.DB, enumType string, want []string) {
	t.Helper()
	var labels []string
	if err := db.Raw(
		`SELECT e.enumlabel FROM pg_enum e JOIN pg_type t ON t.oid = e.enumtypid
		 WHERE t.typname = ? ORDER BY e.enumsortorder`, enumType,
	).Scan(&labels).Error; err != nil {
		t.Fatalf("读 %s 现值失败: %v", enumType, err)
	}
	set := make(map[string]bool, len(labels))
	for _, l := range labels {
		set[l] = true
	}
	for _, w := range want {
		if !set[w] {
			t.Fatalf("%s 缺模型常量 %s：%v", enumType, w, labels)
		}
	}
}

// enumLabelCount 返回枚举 label 数量（用于幂等断言）。
func enumLabelCount(t *testing.T, db *gorm.DB, enumType string) int {
	t.Helper()
	var n int
	if err := db.Raw(
		`SELECT count(*) FROM pg_enum e JOIN pg_type t ON t.oid = e.enumtypid
		 WHERE t.typname = ?`, enumType,
	).Scan(&n).Error; err != nil {
		t.Fatalf("统计 %s label 数失败: %v", enumType, err)
	}
	return n
}
