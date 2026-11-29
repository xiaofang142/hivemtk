// data_scope_owner.go 行级隔离的"读一行的归属列"落点。
//
// 这件事在分层里属 L5：一条按 (method, fullPath) 登记出来的行级判据，要先把那一行的
// 归属读回来才能判，而"读库"只有本层能做。所以 service 侧只留登记表校验，SQL 在这里。
//
// 表名/列名不是请求内容：调用方（service.DataScopeService）已把三元组核过
// model.DataScopeRowByID，键集在装配期过标识符白名单；定位值走占位符绑定。
package repository

import (
	"context"
	"errors"

	"gorm.io/gorm"
)

// LookupRowOwner 读一张表里某一行的归属列值。
//
// 句柄取用走 GetDB() 而不是构造期注入：本仓的测试会换库/还原库，
// 快照会让"换了库之后还查旧库"这类错留在门后面。
//
// 三态不许并成两态：("42", true, nil) 是行在且归属明确；("", false, nil) 是行不在
// （含软删除），调用方按 404 处理；err 非空是 DB 错，调用方必须回 500 而不是当成"没这行"
// ——把库挂了读成"这行不属于你"会让值班去看错的方向。
func LookupRowOwner(ctx context.Context, table, idColumn, ownerColumn, idValue string) (string, bool, error) {
	// 必须把“行不存在”和“行存在但归属为 NULL”分开：单值扫描到 NULL 时
	// *string 只会留下 nil，和零行完全同形；AllowUnowned=true 的客户/会话
	// 因此会对非超管误报 404（2026-11-29 实测 360 未分配客户）。
	// 扫进切片，用 len 判行是否存在，再用指针判 NULL。
	var rows []struct {
		Owner *string `gorm:"column:owner_value"`
	}
	// deleted_at 这一条必须自己补：走 Table() 的原生查询不套模型的软删除条件，少了它，
	// 已删除的行仍会带着旧归属被查出来 ⇒ 非归属者收到 403，而业务读口把它当不存在（404），
	// 两道口径不一致时"删掉的会话永远拦着别人"。
	err := GetDB().WithContext(ctx).
		Table(table).
		Select(ownerColumn + " AS owner_value").
		Where(idColumn+" = ?", idValue).
		Where("deleted_at IS NULL").
		Limit(1).
		Scan(&rows).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", false, nil
		}
		return "", false, err
	}
	if len(rows) == 0 {
		return "", false, nil
	}
	if rows[0].Owner == nil {
		return "", true, nil
	}
	return *rows[0].Owner, true, nil
}

// rowOwnerPair 批量归属查询的扫描目标（列别名固定为 id_value / owner_value，
// gorm tag 写死映射，不依赖命名策略对 IDValue 这类缩写的推断）。
type rowOwnerPair struct {
	IDValue    string  `gorm:"column:id_value"`
	OwnerValue *string `gorm:"column:owner_value"`
}

// LookupRowOwners 批量读多行的归属列值，返回 idValue → 归属字符串（未分配为 ""）。
//
// 只用于"先有一批 ID、再按行级隔离筛"的列表接口（如 journey 按阶段列客户）：
// 逐个调 LookupRowOwner 是 N 次往返，而这条路径上的 N 可能上万。
// 不在返回 map 里的 ID 表示行不存在（含软删除），调用方按不可见处理。
//
// 标识符约束与 LookupRowOwner 相同：三元组由 service.DataScopeService 核过登记表，
// 值一律走占位符绑定。
func LookupRowOwners(ctx context.Context, table, idColumn, ownerColumn string, idValues []string) (map[string]string, error) {
	if len(idValues) == 0 {
		return map[string]string{}, nil
	}
	var pairs []rowOwnerPair
	err := GetDB().WithContext(ctx).
		Table(table).
		Select(idColumn+" AS id_value, "+ownerColumn+" AS owner_value").
		Where(idColumn+" IN ?", idValues).
		Where("deleted_at IS NULL").
		Scan(&pairs).Error
	if err != nil {
		return nil, err
	}
	owners := make(map[string]string, len(pairs))
	for _, p := range pairs {
		owner := ""
		if p.OwnerValue != nil {
			owner = *p.OwnerValue
		}
		owners[p.IDValue] = owner
	}
	return owners, nil
}
