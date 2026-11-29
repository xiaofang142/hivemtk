package migrations

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

// 金额迁移的真库用例。
//
// 生产链的起点不是「干净 numeric 列」，而是 AutoMigrate 已经按模型 int64 把
// numeric 列 ALTER 成 bigint（PostgreSQL 的 numeric→bigint 会四舍五入丢小数，
// 单位仍是元）。旧实现只认 information_schema 里的 numeric/decimal，于是正常
// 升级路径上金额永远是元（F-S023-03）。下面分别覆盖两种起点，并钉住
// NULL、重试、旧实现残留 staging 列与并发写入不丢数（F-S023-02）。

var rfmMoneyColumns = []string{"m_amount_1", "m_amount_2", "m_amount_3", "m_amount_4", "m_amount_5"}

// makeLegacyYuanShape 把 rfm_rules 的金额列还原成 v2.9.0 之前的形状：
// numeric(14,2)、可空、无默认值、无换算标记。
func makeLegacyYuanShape(t *testing.T, db *gorm.DB) {
	t.Helper()
	for _, col := range rfmMoneyColumns {
		stmts := []string{
			fmt.Sprintf(`ALTER TABLE rfm_rules ALTER COLUMN %s DROP DEFAULT`, col),
			fmt.Sprintf(`ALTER TABLE rfm_rules ALTER COLUMN %s DROP NOT NULL`, col),
			fmt.Sprintf(`ALTER TABLE rfm_rules ALTER COLUMN %s TYPE numeric(14,2) USING %s::numeric`, col, col),
			fmt.Sprintf(`COMMENT ON COLUMN rfm_rules.%s IS NULL`, col),
		}
		for _, stmt := range stmts {
			if err := db.Exec(stmt).Error; err != nil {
				t.Fatalf("构造遗留金额形状失败 (%s): %v", stmt, err)
			}
		}
	}
}

// insertLegacyMoneyRows 写入两行：一行 12.34 元，一行历史 NULL。
func insertLegacyMoneyRows(t *testing.T, db *gorm.DB) {
	t.Helper()
	stmt := `INSERT INTO rfm_rules (name, m_amount_1, m_amount_2, m_amount_3, m_amount_4, m_amount_5)
		VALUES (?, ?, ?, ?, ?, ?)`
	if err := db.Exec(stmt, "yuan", 12.34, 12.34, 12.34, 12.34, 12.34).Error; err != nil {
		t.Fatalf("写入元行失败: %v", err)
	}
	if err := db.Exec(stmt, "null", nil, nil, nil, nil, nil).Error; err != nil {
		t.Fatalf("写入 NULL 行失败: %v", err)
	}
}

func amountOf(t *testing.T, db *gorm.DB, name, column string) int64 {
	t.Helper()
	var v int64
	if err := db.Raw(fmt.Sprintf(`SELECT %s FROM rfm_rules WHERE name = ?`, column), name).Scan(&v).Error; err != nil {
		t.Fatalf("读取 %s.%s 失败: %v", name, column, err)
	}
	return v
}

func assertMoneyColumnConverted(t *testing.T, db *gorm.DB, column string) {
	t.Helper()
	var dataType, comment string
	var notNull bool
	row := db.Raw(`SELECT format_type(a.atttypid, a.atttypmod),
	       a.attnotnull,
	       COALESCE(col_description(a.attrelid, a.attnum), '')
	FROM pg_catalog.pg_attribute a
	WHERE a.attrelid = to_regclass('rfm_rules') AND a.attname = ? AND a.attnum > 0`, column).Row()
	if err := row.Scan(&dataType, &notNull, &comment); err != nil {
		t.Fatalf("读取 %s 列形状失败: %v", column, err)
	}
	if dataType != "bigint" {
		t.Errorf("%s 应为 bigint（分），实际 %q", column, dataType)
	}
	if !notNull {
		t.Errorf("%s 应为 NOT NULL", column)
	}
	if comment != amountMoneyCentsMarker {
		t.Errorf("%s 缺换算标记，comment=%q want=%q", column, comment, amountMoneyCentsMarker)
	}
}

// TestAmountMoneyMigrationLegacyNumericNullAndRetry 覆盖 F-S023-02：
// NULL 不得中止迁移；二次 Up 不得重复放大；最终形状为 bigint(分)。
func TestAmountMoneyMigrationLegacyNumericNullAndRetry(t *testing.T) {
	db := testutil.NewTestDB(t, &model.RFMRule{})
	t.Cleanup(func() { testutil.ResetSchema(t, db, &model.RFMRule{}) })
	ctx := tenant.WithSystemScope(context.Background())

	makeLegacyYuanShape(t, db)
	insertLegacyMoneyRows(t, db)

	m := NewAmountMoneyMigration(db)
	if err := m.Up(ctx); err != nil {
		t.Fatalf("Up 失败（NULL 金额不应中止迁移）: %v", err)
	}
	for _, col := range rfmMoneyColumns {
		if got := amountOf(t, db, "yuan", col); got != 1234 {
			t.Errorf("%s 元→分：got=%d want=1234", col, got)
		}
		if got := amountOf(t, db, "null", col); got != 0 {
			t.Errorf("%s NULL 应归零：got=%d want=0", col, got)
		}
		assertMoneyColumnConverted(t, db, col)
		if db.Migrator().HasColumn("rfm_rules", col+"_new") {
			t.Errorf("换算完成后不应残留 staging 列 %s_new", col)
		}
	}

	// 二次 Up：列注释 marker 让换算恰好发生一次。
	if err := m.Up(ctx); err != nil {
		t.Fatalf("二次 Up 应幂等: %v", err)
	}
	for _, col := range rfmMoneyColumns {
		if got := amountOf(t, db, "yuan", col); got != 1234 {
			t.Errorf("二次 Up 重复放大 %s：got=%d want=1234", col, got)
		}
	}
}

// TestAmountMoneyMigrationAutoMigrateCastShape 覆盖 F-S023-03：
// 列已被 AutoMigrate 舍入成 bigint(元) 时，仍必须补做一次 ×100，且只做一次。
func TestAmountMoneyMigrationAutoMigrateCastShape(t *testing.T) {
	db := testutil.NewTestDB(t, &model.RFMRule{})
	t.Cleanup(func() { testutil.ResetSchema(t, db, &model.RFMRule{}) })
	ctx := tenant.WithSystemScope(context.Background())

	makeLegacyYuanShape(t, db)
	if err := db.Exec(`INSERT INTO rfm_rules (name, m_amount_1, m_amount_2, m_amount_3, m_amount_4, m_amount_5)
		VALUES ('yuan', 12.34, 12.34, 12.34, 12.34, 12.34)`).Error; err != nil {
		t.Fatalf("写入元行失败: %v", err)
	}
	// 复刻 AutoMigrate 的 ALTER：numeric → bigint，12.34 被舍入成 12（仍是元）。
	for _, col := range rfmMoneyColumns {
		if err := db.Exec(fmt.Sprintf(
			`ALTER TABLE rfm_rules ALTER COLUMN %s TYPE bigint USING %s::bigint`, col, col)).Error; err != nil {
			t.Fatalf("模拟 AutoMigrate 列型转换失败 %s: %v", col, err)
		}
	}
	if got := amountOf(t, db, "yuan", "m_amount_1"); got != 12 {
		t.Fatalf("前置形状不符：AutoMigrate 后 m_amount_1=%d want=12", got)
	}

	m := NewAmountMoneyMigration(db)
	if err := m.Up(ctx); err != nil {
		t.Fatalf("Up 失败: %v", err)
	}
	for _, col := range rfmMoneyColumns {
		if got := amountOf(t, db, "yuan", col); got != 1200 {
			t.Errorf("%s 已是 bigint(元) 时必须补 ×100：got=%d want=1200", col, got)
		}
		assertMoneyColumnConverted(t, db, col)
	}

	if err := m.Up(ctx); err != nil {
		t.Fatalf("二次 Up 应幂等: %v", err)
	}
	for _, col := range rfmMoneyColumns {
		if got := amountOf(t, db, "yuan", col); got != 1200 {
			t.Errorf("二次 Up 重复放大 %s：got=%d want=1200", col, got)
		}
	}
}

// TestAmountMoneyMigrationRecoversLeftoverStaging 覆盖 F-S023-02 的半迁移态：
// 旧实现是四条自动提交语句，崩在中间会留下 <col>_new。重试必须收敛，
// 且绝不能把已换算的草稿列再乘一次 100。
func TestAmountMoneyMigrationRecoversLeftoverStaging(t *testing.T) {
	db := testutil.NewTestDB(t, &model.RFMRule{})
	t.Cleanup(func() { testutil.ResetSchema(t, db, &model.RFMRule{}) })
	ctx := tenant.WithSystemScope(context.Background())
	m := NewAmountMoneyMigration(db)

	t.Run("旧列与草稿列并存时按旧列重算", func(t *testing.T) {
		testutil.ResetSchema(t, db, &model.RFMRule{})
		makeLegacyYuanShape(t, db)
		insertLegacyMoneyRows(t, db)
		// 旧实现崩在 UPDATE 之后、DROP 之前：旧列还是元，草稿列已有值。
		if err := db.Exec(`ALTER TABLE rfm_rules ADD COLUMN m_amount_1_new bigint NOT NULL DEFAULT 0`).Error; err != nil {
			t.Fatalf("构造草稿列失败: %v", err)
		}
		if err := db.Exec(`UPDATE rfm_rules SET m_amount_1_new = 1234`).Error; err != nil {
			t.Fatalf("填充草稿列失败: %v", err)
		}

		if err := m.Up(ctx); err != nil {
			t.Fatalf("Up 应能恢复半迁移态: %v", err)
		}
		if got := amountOf(t, db, "yuan", "m_amount_1"); got != 1234 {
			t.Errorf("草稿列不应被再乘 100：got=%d want=1234", got)
		}
		if got := amountOf(t, db, "null", "m_amount_1"); got != 0 {
			t.Errorf("NULL 行应归零：got=%d", got)
		}
		if db.Migrator().HasColumn("rfm_rules", "m_amount_1_new") {
			t.Error("重试后草稿列应已清理")
		}
	})

	t.Run("只剩草稿列时只改名不重算", func(t *testing.T) {
		testutil.ResetSchema(t, db, &model.RFMRule{})
		makeLegacyYuanShape(t, db)
		insertLegacyMoneyRows(t, db)
		// 旧实现崩在 DROP 之后、RENAME 之前：只剩已换算的草稿列。
		if err := db.Exec(`ALTER TABLE rfm_rules ADD COLUMN m_amount_1_new bigint NOT NULL DEFAULT 0`).Error; err != nil {
			t.Fatalf("构造草稿列失败: %v", err)
		}
		if err := db.Exec(`UPDATE rfm_rules SET m_amount_1_new = 1234`).Error; err != nil {
			t.Fatalf("填充草稿列失败: %v", err)
		}
		if err := db.Exec(`ALTER TABLE rfm_rules DROP COLUMN m_amount_1`).Error; err != nil {
			t.Fatalf("模拟旧实现已 DROP 旧列失败: %v", err)
		}

		if err := m.Up(ctx); err != nil {
			t.Fatalf("Up 应能恢复只剩草稿列的状态: %v", err)
		}
		if got := amountOf(t, db, "yuan", "m_amount_1"); got != 1234 {
			t.Errorf("草稿列已是分，改名后不得重算：got=%d want=1234", got)
		}
		assertMoneyColumnConverted(t, db, "m_amount_1")
	})
}

// TestAmountMoneyMigrationConcurrentWriterNoLoss 覆盖 F-S023-02 的丢单场景：
// 换算期间提交的写入必须留在最终表里（旧实现 UPDATE 与 DROP 之间的提交会被
// 随旧列一起删掉），且迁移开始前已有的元数据全部换成分。
func TestAmountMoneyMigrationConcurrentWriterNoLoss(t *testing.T) {
	db := testutil.NewTestDB(t, &model.RFMRule{})
	t.Cleanup(func() { testutil.ResetSchema(t, db, &model.RFMRule{}) })
	ctx := tenant.WithSystemScope(context.Background())

	makeLegacyYuanShape(t, db)
	// 3000 行让 UPDATE 有可观耗时，给并发写入制造交错机会。
	if err := db.Exec(`INSERT INTO rfm_rules (name, m_amount_1, m_amount_2, m_amount_3, m_amount_4, m_amount_5)
		SELECT 'seed-' || g, 1.00, 1.00, 1.00, 1.00, 1.00 FROM generate_series(1, 3000) g`).Error; err != nil {
		t.Fatalf("铺底数据失败: %v", err)
	}

	var writes int64
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			// 3.00 对 numeric(元) 与 bigint(分) 都是合法赋值；迁移若把中间态
			// 暴露出来，这一行会随旧列一起被删掉。
			if err := db.Exec(`INSERT INTO rfm_rules (name, m_amount_1, m_amount_2, m_amount_3, m_amount_4, m_amount_5)
				VALUES ('live', 3.00, 3.00, 3.00, 3.00, 3.00)`).Error; err == nil {
				atomic.AddInt64(&writes, 1)
			}
		}
	}()

	m := NewAmountMoneyMigration(db)
	upErr := m.Up(ctx)
	close(stop)
	wg.Wait()
	if upErr != nil {
		t.Fatalf("Up 失败: %v", upErr)
	}

	var total, seeded int64
	if err := db.Raw(`SELECT count(*) FROM rfm_rules`).Scan(&total).Error; err != nil {
		t.Fatalf("统计行数失败: %v", err)
	}
	want := int64(3000) + atomic.LoadInt64(&writes)
	if total != want {
		t.Errorf("并发写入丢失：total=%d want=%d（3000 铺底 + %d 并发写）", total, want, atomic.LoadInt64(&writes))
	}
	if err := db.Raw(`SELECT count(*) FROM rfm_rules WHERE name LIKE 'seed-%' AND m_amount_1 = 100`).Scan(&seeded).Error; err != nil {
		t.Fatalf("统计铺底行失败: %v", err)
	}
	if seeded != 3000 {
		t.Errorf("铺底行未全部换算成分：got=%d want=3000", seeded)
	}
}
