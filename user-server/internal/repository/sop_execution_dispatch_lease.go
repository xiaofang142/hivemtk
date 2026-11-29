package repository

// 执行行级派发租约（审计 S111 / F-S111-01）。
//
// 单开一个文件而不是并进 sop.go：这里只有"一次执行同一时刻只允许一个节点在跑"这一条
// 并发闸门的两个原语，sop.go 的常规读写语义（尤其是 Save 的全列覆盖）保持不变。
// 拆开也让审查范围收敛：本文件不改变任何既有查询形状。

import (
	"context"
	"time"

	"hivemtk-user/internal/model"
)

// ClaimNodeDispatch 用条件 UPDATE 抢占执行行的派发租约。
//
// 抢到的条件（全部满足）：
//   - id 命中（TENANT_MODE=on 时 GORM 隔离 callback 另加 tenant_id 谓词）
//   - status = runningStatus
//   - current_node = expectedNode —— 任务携带的节点必须仍是执行行当前节点
//   - 当前没有未过期租约（token 为空/租约为空/租约已到期）
//
// 返回 (false, nil) 表示另一个 worker 或另一个实例正在执行同一节点：调用方必须丢弃
// 这次任务，绝不能"再跑一遍"——message/greeting/reach_send 重复执行就是第二次真实外发。
//
// 并发安全性来自数据库：PostgreSQL READ COMMITTED 下，两个并发 UPDATE 命中同一行时
// 后到的那个会等前一个提交，然后**按新行值重新判定** WHERE —— 前一个已写入未过期租约，
// 于是后到者 RowsAffected=0。这正是 compare-and-swap 语义，不依赖进程内锁。
func (r *SopExecutionRepository) ClaimNodeDispatch(ctx context.Context, id uint, runningStatus, expectedNode, token string, lease time.Duration) (bool, error) {
	if r == nil || r.db == nil {
		return false, ErrSopExecutionRepoNotInitialized
	}
	now := time.Now()
	res := r.db.WithContext(ctx).Model(&model.SOPExecution{}).
		Where(
			"id = ? AND status = ? AND current_node = ? AND "+
				"(dispatch_lease_token IS NULL OR dispatch_lease_token = '' OR dispatch_lease_until IS NULL OR dispatch_lease_until < ?)",
			id, runningStatus, expectedNode, now,
		).
		Updates(map[string]any{
			"dispatch_lease_token": token,
			"dispatch_lease_until": now.Add(lease),
		})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

// ReleaseNodeDispatch 释放派发租约。
//
// 只清掉 token 匹配的那一行：租约可能已在执行期间自然过期并被另一个 worker 重新抢到，
// 此时旧持有者不得顺手清掉新持有者的租约（否则两个 worker 会同时以为自己独占）。
// 0 行受影响不是错误（租约过期/已被接管都是预期的收尾形态）。
func (r *SopExecutionRepository) ReleaseNodeDispatch(ctx context.Context, id uint, token string) error {
	if r == nil || r.db == nil {
		return ErrSopExecutionRepoNotInitialized
	}
	if token == "" {
		return nil
	}
	return r.db.WithContext(ctx).Model(&model.SOPExecution{}).
		Where("id = ? AND dispatch_lease_token = ?", id, token).
		Updates(map[string]any{
			"dispatch_lease_token": "",
			"dispatch_lease_until": nil,
		}).Error
}
