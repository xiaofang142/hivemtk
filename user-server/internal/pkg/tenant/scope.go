package tenant

import (
	"context"
	"fmt"

	"gorm.io/gorm"
)

// ScopeQuery 给检索类查询追加显式 `tenant_id = ?` 谓词（行级隔离的第二道闸）。
//
// 为什么 SQL 里要自己写一遍 tenant_id：tenancyidx 的 GORM 隔离 callback 只在
// AutoMigrate 装配的全局连接上注册，且对 SystemScope 直通；检索 SQL 若只依赖
// product_id（product 唯一索引是 (tenant_id, product_id)，业务码可跨租户重复），
// 一旦回调缺席/被绕过就是跨租户召回。显式谓词让 SQL 自证租户，与回调叠加
// （GORM 合并 WHERE 为 AND）不改变结果，只去掉"回调没装"这个失效面。
//
// 语义与回调同口径：
//   - off 模式（单租户）         → 原样返回，SQL 形状与旧版本逐字节一致
//   - on 模式 + ctx 绑定租户     → 追加 WHERE tenant_id = <id>
//   - on 模式 + ctx 无绑定       → 返回 error（fail-closed，绝不退化成跨租户全量扫描）
//   - SystemScope ctx            → 直通（迁移/回填等全局语义，与回调一致）
func ScopeQuery(ctx context.Context, q *gorm.DB) (*gorm.DB, error) {
	if q == nil || !IsMultiTenant() {
		return q, nil
	}
	if IsSystemScope(ctx) {
		return q, nil
	}
	id, ok := FromContext(ctx)
	if !ok {
		table := ""
		if q.Statement != nil {
			table = q.Statement.Table
		}
		return nil, fmt.Errorf("[tenant] 多租户模式下检索表 %q 缺少租户上下文：拒绝跨租户扫描，请经营业入口绑定租户", table)
	}
	return q.Where("tenant_id = ?", id), nil
}
