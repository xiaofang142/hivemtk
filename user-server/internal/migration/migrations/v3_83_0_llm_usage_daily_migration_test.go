package migrations

// v3.83.0（F-S025-07）钉住行为：Down 不得删除 uk_llm_usage_daily_dims。
//
// 这枚复合唯一索引是报表聚合 upsert 的 ON CONFLICT 冲突目标（repository/llm_usage_report.go）：
// 删掉后所有租户的聚合写入立即 42P10，而 AutoMigrate 只在启动时跑，当前进程不会补回。

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

func llmUsageDailyIndexExists(t *testing.T, db *gorm.DB) bool {
	t.Helper()
	var n int64
	if err := db.Raw(
		`SELECT count(*) FROM pg_indexes
		 WHERE schemaname = current_schema()
		   AND tablename = 'llm_usage_daily'
		   AND indexname = 'uk_llm_usage_daily_dims'`).Scan(&n).Error; err != nil {
		t.Fatalf("查询 uk_llm_usage_daily_dims 失败: %v", err)
	}
	return n == 1
}

func TestLLMUsageDailyDownKeepsConflictIndex(t *testing.T) {
	// Up 的 backfill 会读 llm_routing_logs.success / error_msg；不给这张表建真模型，
	// 迁移里的最小模型会建出缺列的表并让 UPDATE 报 42703（共享库的偶发残留曾掩盖这点）。
	db := testutil.NewTestDB(t, &model.LLMRoutingLog{})
	if db == nil {
		t.Fatal("测试库不可达：Down 是否删索引无法判定（不 Skip，跳过等于没锁）")
	}
	ctx := context.Background()
	// 强制走出「Up 亲手建索引」的真实路径，而不是命中库里残留的同名索引。
	if err := db.Exec(`DROP TABLE IF EXISTS llm_usage_daily`).Error; err != nil {
		t.Fatalf("清理 llm_usage_daily 失败: %v", err)
	}
	t.Cleanup(func() { _ = db.Exec(`DROP TABLE IF EXISTS llm_usage_daily`).Error })

	m := NewLLMUsageDailyMigration(db)
	if err := m.Up(ctx); err != nil {
		t.Fatalf("Up 失败: %v", err)
	}
	if !llmUsageDailyIndexExists(t, db) {
		t.Fatal("Up 之后 uk_llm_usage_daily_dims 不存在，夹具不成立")
	}

	if err := m.Down(ctx); err != nil {
		t.Fatalf("Down 失败: %v", err)
	}
	if !llmUsageDailyIndexExists(t, db) {
		t.Fatal("Down 删掉了 uk_llm_usage_daily_dims：报表聚合 upsert 的 ON CONFLICT 目标消失了（42P10）")
	}

	// Down 之后报表聚合 upsert 必须仍然可用（与 repository 同一冲突目标/列序）。
	const upsert = `INSERT INTO llm_usage_daily
		(tenant_id, stat_date, provider, model, scenario, channel, source, error_class, call_count)
		VALUES (1, '2026-11-29', 'p', 'm', 's', 'c', 'src', '', 1)
		ON CONFLICT (tenant_id, stat_date, provider, model, scenario, channel, source, error_class)
		DO UPDATE SET call_count = llm_usage_daily.call_count + 1`
	if err := db.Exec(upsert).Error; err != nil {
		t.Fatalf("Down 之后 ON CONFLICT upsert 失败（回归 F-S025-07）: %v", err)
	}
	if err := db.Exec(upsert).Error; err != nil {
		t.Fatalf("同一维度第二次 upsert 失败（唯一索引未生效会插出重复行）: %v", err)
	}
	var rows, count int64
	if err := db.Raw(`SELECT count(*), COALESCE(sum(call_count), 0) FROM llm_usage_daily`).
		Row().Scan(&rows, &count); err != nil {
		t.Fatalf("回读聚合行失败: %v", err)
	}
	if rows != 1 || count != 2 {
		t.Fatalf("同维度两次 upsert 应合成 1 行 call_count=2，实际 rows=%d count=%d", rows, count)
	}
}
