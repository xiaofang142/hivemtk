package cache

import (
	"context"
	"fmt"

	"hivemtk-user/internal/pkg/tenant"
)

// systemKeySegment 多租户模式下「无租户 ctx」的缓存键段（F-S005-05）。
//
// 缓存键此前直接复用 tenant.RedisKey：on 模式 + 无租户 ctx 得到的是裸键，
// 与 off 模式的键同形，也与任何"显式全局"键同形。于是漏绑租户的后台任务/
// 重试/管理路径读写的是所有租户共享的同一格缓存——A 租户的缓存对象可能被
// B 租户读到，唯一信号是一条 WARN。缓存层现在把这类键强制隔离到独立段：
//
//	off             → {key}
//	on + 租户 ctx    → t{id}:{key}
//	on + 无租户 ctx  → sys:{key}
//
// tenant.RedisKey 的语义保持不动：会话/吊销名单/限流/幂等等非缓存子系统仍按
// 裸键处理（它们的键形是升级兼容性的一部分），收紧只发生在缓存命名空间内。
const systemKeySegment = "sys:"

// scopedKey 缓存层的键分域入口（Memory/Redis 两后端共用同一份判据）。
func scopedKey(ctx context.Context, key string) string {
	if key == "" || !tenant.IsMultiTenant() {
		return key
	}
	if id, ok := tenant.FromContext(ctx); ok {
		return fmt.Sprintf("t%d:%s", id, key)
	}
	return systemKeySegment + key
}
