package migrations

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"hivemtk-user/internal/migration"

	"gorm.io/gorm"
)

// amountMoneyCentsMarker 是写在金额列注释上的「已换算为分」标记。
//
// 为什么需要列注释而不是只看 data_type：生产启动顺序是 AutoMigrate → 版本化迁移
// （cmd/api/main.go），模型把这些金额声明为 int64，于是 GORM 会先把遗留的
// numeric(元) 列 ALTER 成 bigint —— PostgreSQL 的 numeric→bigint 转换按四舍五入
// 丢掉小数，但单位仍是元。等 v2.9.0 真正执行时 information_schema 只能看到
// bigint，与「早已换算成分」的列形状完全相同。没有持久标记就只能二选一：
// 跳过（留下 100× 偏小的元，F-S023-03）或无条件再乘 100（对已换算库重复放大）。
//
// 列注释随列走、AutoMigrate 不会清理，且写入与换算在同一事务里提交，
// 因此「列注释 = marker」与「本列已换算」严格同真同假（崩溃只会一起回滚）。
const amountMoneyCentsMarker = "hivemtk:amount_money:v2.9.0:cents"

// AmountMoneyMigration 金额字段 BIGINT 重构迁移
type AmountMoneyMigration struct {
	db *gorm.DB
}

func NewAmountMoneyMigration(db *gorm.DB) *AmountMoneyMigration {
	return &AmountMoneyMigration{db: db}
}

func (m *AmountMoneyMigration) Version() string { return "v2.9.0" }

func (m *AmountMoneyMigration) Name() string { return "金额字段 BIGINT 重构（分）" }

func (m *AmountMoneyMigration) Description() string {
	return "将 market_templates.price / rfm_rules.m_amount_* / user_rfms.total_amount / sales_personas.avg_deal_amount 等 decimal 金额字段重构为 bigint（单位：分）"
}

func (m *AmountMoneyMigration) Up(ctx context.Context) error {
	if m.db == nil {
		return fmt.Errorf("db is nil")
	}

	if err := m.migrateMarketTemplatePrice(ctx); err != nil {
		return fmt.Errorf("migrate market_templates.price 失败: %w", err)
	}

	if err := m.migrateRFMRuleMAmounts(ctx); err != nil {
		return fmt.Errorf("migrate rfm_rules.m_amount_* 失败: %w", err)
	}

	if err := m.migrateUserRFMAmounts(ctx); err != nil {
		return fmt.Errorf("migrate user_rfms.total_amount / avg_amount 失败: %w", err)
	}

	if err := m.migrateSalesPersonaAmounts(ctx); err != nil {
		return fmt.Errorf("migrate sales_personas.avg_deal_amount / total_revenue 失败: %w", err)
	}

	if err := m.migrateExternalOrderAmounts(ctx); err != nil {
		return fmt.Errorf("migrate external_orders.total_amount / pay_amount / discount_amount 失败: %w", err)
	}

	if err := m.migrateExternalProductAmounts(ctx); err != nil {
		return fmt.Errorf("migrate external_products.price / original_price 失败: %w", err)
	}

	if err := m.migrateDecimalToBigint(ctx, "ab_conversion_events", "event_value"); err != nil {
		return fmt.Errorf("migrate ab_conversion_events.event_value 失败: %w", err)
	}

	if err := m.migrateDecimalToBigint(ctx, "ab_experiment_results", "revenue"); err != nil {
		return fmt.Errorf("migrate ab_experiment_results.revenue 失败: %w", err)
	}

	return nil
}

func (m *AmountMoneyMigration) migrateMarketTemplatePrice(ctx context.Context) error {
	return m.migrateDecimalToBigint(ctx, "market_templates", "price")
}

func (m *AmountMoneyMigration) migrateRFMRuleMAmounts(ctx context.Context) error {
	columns := []string{"m_amount_1", "m_amount_2", "m_amount_3", "m_amount_4", "m_amount_5"}
	for _, col := range columns {
		if err := m.migrateDecimalToBigint(ctx, "rfm_rules", col); err != nil {
			return fmt.Errorf("migrate rfm_rules.%s 失败: %w", col, err)
		}
	}
	return nil
}

func (m *AmountMoneyMigration) migrateUserRFMAmounts(ctx context.Context) error {
	columns := []string{"total_amount", "avg_amount"}
	for _, col := range columns {
		if err := m.migrateDecimalToBigint(ctx, "user_rfms", col); err != nil {
			return fmt.Errorf("migrate user_rfms.%s 失败: %w", col, err)
		}
	}
	return nil
}

func (m *AmountMoneyMigration) migrateSalesPersonaAmounts(ctx context.Context) error {
	columns := []string{"avg_deal_amount", "total_revenue"}
	for _, col := range columns {
		if err := m.migrateDecimalToBigint(ctx, "sales_personas", col); err != nil {
			return fmt.Errorf("migrate sales_personas.%s 失败: %w", col, err)
		}
	}
	return nil
}

func (m *AmountMoneyMigration) migrateExternalOrderAmounts(ctx context.Context) error {
	columns := []string{"total_amount", "pay_amount", "discount_amount"}
	for _, col := range columns {
		if err := m.migrateDecimalToBigint(ctx, "external_orders", col); err != nil {
			return fmt.Errorf("migrate external_orders.%s 失败: %w", col, err)
		}
	}
	return nil
}

func (m *AmountMoneyMigration) migrateExternalProductAmounts(ctx context.Context) error {
	columns := []string{"price", "original_price"}
	for _, col := range columns {
		if err := m.migrateDecimalToBigint(ctx, "external_products", col); err != nil {
			return fmt.Errorf("migrate external_products.%s 失败: %w", col, err)
		}
	}
	return nil
}

// migrateDecimalToBigint 把单列从「元」换算为「分」并落成 bigint。
//
// 与旧实现的差异（F-S023-02 / F-S023-03）：
//   - 换算语句、形状收尾与防重入标记在**同一个事务**里提交，并在事务开头取
//     ACCESS EXCLUSIVE 锁。旧实现是四条自动提交语句：UPDATE 与 DROP 之间提交的
//     写入会随旧列一起被删掉（静默丢单），且任何一步失败都会把表停在
//     「price_new 全 0 + price 仍在」的半迁移态，重试撞 "column already exists"。
//   - 历史 NULL 用 COALESCE 归 0，不再让 ROUND(NULL*100) 撞 NOT NULL 中止。
//   - 已是整型（AutoMigrate 先把 numeric 舍入成 bigint）时补做一次 ×100：
//     旧实现在这里 `return nil`，于是正常升级路径上金额永远是元（100× 偏小）。
//     换算完成写列注释 marker，第二次 Up 不再重复放大。
//   - 旧实现崩在半途留下的 `<col>_new` 草稿列：旧列还在就丢弃草稿重算；
//     旧列已不在（崩在 DROP 之后、RENAME 之前）就只改名，绝不重算。
func (m *AmountMoneyMigration) migrateDecimalToBigint(ctx context.Context, table, column string) error {
	staging := column + "_new"
	tableIdent := quoteIdent(table)
	colIdent := quoteIdent(column)

	return m.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 表可能属于别的部署（例如 ab_* 由 ops 服务建）：没有列就没有可迁移的数据。
		if !tx.Migrator().HasTable(table) {
			return nil
		}

		// 从换算到提交全程持有 ACCESS EXCLUSIVE：这是「并发写入不丢」的根据。
		// 单条 ALTER COLUMN TYPE 也取同一把锁，但语句结束即释放，窗口仍在。
		if err := tx.Exec(fmt.Sprintf(`LOCK TABLE %s IN ACCESS EXCLUSIVE MODE`, tableIdent)).Error; err != nil {
			return fmt.Errorf("锁定表 %s 失败: %w", table, err)
		}

		hasOld := tx.Migrator().HasColumn(table, column)
		hasStaging := tx.Migrator().HasColumn(table, staging)

		if hasOld {
			_, comment, err := amountColumnState(tx, table, column)
			if err != nil {
				return err
			}
			if comment == amountMoneyCentsMarker {
				return nil // 已换算过（含重复 Up）；残留草稿列不销毁
			}
		}

		// 旧实现崩在 DROP COLUMN 之后、RENAME 之前：数据已换算进 *_new，只差改名。
		// 这条路径必须只改名——再从 *_new 乘 100 会把金额放大 100 倍。
		if !hasOld && hasStaging {
			if err := tx.Exec(fmt.Sprintf(`UPDATE %s SET %s = COALESCE(%s, 0) WHERE %s IS NULL`,
				tableIdent, quoteIdent(staging), quoteIdent(staging), quoteIdent(staging))).Error; err != nil {
				return fmt.Errorf("归零残留列 %s.%s 的 NULL 失败: %w", table, staging, err)
			}
			if err := tx.Exec(fmt.Sprintf(`ALTER TABLE %s RENAME COLUMN %s TO %s`,
				tableIdent, quoteIdent(staging), colIdent)).Error; err != nil {
				return fmt.Errorf("恢复残留列 %s.%s 失败: %w", table, staging, err)
			}
			if err := amountMarkCents(tx, table, column); err != nil {
				return err
			}
			return amountEnsureNotNull(tx, table, column)
		}
		if !hasOld {
			return nil // 列从未部署：与旧实现一致，跳过
		}

		// 旧实现崩在 UPDATE 之后、DROP 之前：旧列仍是权威的元值，*_new 只是草稿。
		if hasStaging {
			if err := tx.Exec(fmt.Sprintf(`ALTER TABLE %s DROP COLUMN %s`,
				tableIdent, quoteIdent(staging))).Error; err != nil {
				return fmt.Errorf("清理残留列 %s.%s 失败: %w", table, staging, err)
			}
		}

		dataType, _, err := amountColumnState(tx, table, column)
		if err != nil {
			return err
		}

		switch {
		case isIntegerAmountType(dataType):
			// AutoMigrate 已把 numeric 舍入成整型：单位仍是元，补做一次 ×100。
			// 一条 UPDATE 完成换算；锁到提交才释放。
			if err := tx.Exec(fmt.Sprintf(
				`UPDATE %s SET %s = COALESCE(%s, 0) * 100`, tableIdent, colIdent, colIdent)).Error; err != nil {
				return fmt.Errorf("换算 %s.%s 元→分失败: %w", table, column, err)
			}
		case isNumericAmountType(dataType):
			// USING 与类型变更同语句完成：不建中间列，也不存在中间态。
			// COALESCE 把历史 NULL 归 0，SET NOT NULL 才有确定结果。
			if err := tx.Exec(fmt.Sprintf(
				`ALTER TABLE %s ALTER COLUMN %s TYPE bigint USING ROUND(COALESCE(%s, 0) * 100)::bigint`,
				tableIdent, colIdent, colIdent)).Error; err != nil {
				return fmt.Errorf("换算 %s.%s 元→分失败: %w", table, column, err)
			}
		default:
			// 旧实现这里 return nil，让「形状不对」静默变成「已迁移」。
			// 类型无法判定单位时必须让链失败，不能记录成功。
			return fmt.Errorf("%s.%s 的类型 %q 既不是数值也不是整型，无法判定金额单位，拒绝静默跳过",
				table, column, dataType)
		}

		if err := amountMarkCents(tx, table, column); err != nil {
			return err
		}
		return amountEnsureNotNull(tx, table, column)
	})
}

// amountColumnState 读取列的真实类型与注释。
// 用 pg_catalog + to_regclass 而不是 information_schema：后者不按
// current_schema() 收敛，且不返回注释。
func amountColumnState(tx *gorm.DB, table, column string) (dataType, comment string, err error) {
	row := tx.Raw(`SELECT format_type(a.atttypid, a.atttypmod),
	       COALESCE(col_description(a.attrelid, a.attnum), '')
	FROM pg_catalog.pg_attribute a
	WHERE a.attrelid = to_regclass(?)
	  AND a.attname = ?
	  AND a.attnum > 0
	  AND NOT a.attisdropped`, table, column).Row()
	if scanErr := row.Scan(&dataType, &comment); scanErr != nil {
		if errors.Is(scanErr, sql.ErrNoRows) {
			return "", "", fmt.Errorf("%s.%s 在 pg_attribute 中查不到（HasColumn 与列状态不一致）", table, column)
		}
		return "", "", fmt.Errorf("查询 %s.%s 列状态失败: %w", table, column, scanErr)
	}
	return dataType, comment, nil
}

// amountMarkCents 写防重入标记（与换算同事务提交）。
func amountMarkCents(tx *gorm.DB, table, column string) error {
	if err := tx.Exec(fmt.Sprintf(`COMMENT ON COLUMN %s.%s IS '%s'`,
		quoteIdent(table), quoteIdent(column), amountMoneyCentsMarker)).Error; err != nil {
		return fmt.Errorf("写入 %s.%s 换算标记失败: %w", table, column, err)
	}
	return nil
}

// amountEnsureNotNull 对齐旧实现的最终形状（NOT NULL）。值已在同一事务里
// COALESCE 过，且 ACCESS EXCLUSIVE 锁挡住并发写入，不会出现"刚算完又插 NULL"。
func amountEnsureNotNull(tx *gorm.DB, table, column string) error {
	if err := tx.Exec(fmt.Sprintf(`ALTER TABLE %s ALTER COLUMN %s SET NOT NULL`,
		quoteIdent(table), quoteIdent(column))).Error; err != nil {
		return fmt.Errorf("设置 %s.%s NOT NULL 失败: %w", table, column, err)
	}
	return nil
}

// isIntegerAmountType 判断列是否已被 AutoMigrate 舍入成整型（单位仍是元）。
func isIntegerAmountType(dataType string) bool {
	dt := strings.ToLower(strings.TrimSpace(dataType))
	switch dt {
	case "bigint", "integer", "smallint", "int8", "int4", "int2", "oid":
		return true
	}
	return false
}

// isNumericAmountType 判断列是否仍以小数/浮点保存金额（单位是元）。
func isNumericAmountType(dataType string) bool {
	dt := strings.ToLower(strings.TrimSpace(dataType))
	return strings.HasPrefix(dt, "numeric") ||
		strings.HasPrefix(dt, "decimal") ||
		strings.HasPrefix(dt, "double precision") ||
		strings.HasPrefix(dt, "real")
}

// Down 回滚（不自动回滚，避免数据精度损失）
//
// 注意：金额字段一旦升级为 bigint（分），不应回滚为 decimal（元），
// 因为回滚需要除以 100，可能引入浮点精度问题。如必须回滚，请手动执行 SQL。
func (m *AmountMoneyMigration) Down(ctx context.Context) error {
	return nil
}

var _ migration.Migration = (*AmountMoneyMigration)(nil)
