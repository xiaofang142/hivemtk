package agent_runtime

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
)

const replyGuardTTL = 10 * time.Minute

const replyGuardKeyPrefix = "mtk:reply_guard:"

// replyGuardKeyForTenant 生成回复幂等键（S062-05）。
//
// 平台计数器（Telegram update_id / WeCom MsgId）是**每账号**序列，两个租户可以
// 合法产生同一个 EventID。键里不带租户 ⇒ 先认领的租户会把另一个租户的回复静默
// 压掉 10 分钟。多租户模式用 mtk:reply_guard:{tenant}:{eventID}；租户未绑定
// （tenantID==0）时返回 ok=false，调用方必须按"不可认领" fail-closed。
//
// 单租户模式沿用历史无租户段的键：同一进程内既有的 webhook 同步出站路径
// （service.webhook_outbound.go，调用 ClaimReply(eventID)）仍以该形状认领，
// 键形变了会让"同步已回复 → 总线跳过"的去重失效、产生重复外发。
func replyGuardKeyForTenant(tenantID uint, eventID string) (string, bool) {
	if !tenant.IsMultiTenant() {
		return replyGuardKeyPrefix + eventID, true
	}
	if tenantID == 0 {
		return "", false
	}
	return fmt.Sprintf("%s%d:%s", replyGuardKeyPrefix, tenantID, eventID), true
}

type replyGuardBackend interface {
	claim(key string) (bool, error)
	release(key string)
	has(key string) bool
}

type localReplyGuard struct {
	mu      sync.Mutex
	claimed map[string]time.Time
	ttl     time.Duration
}

func newLocalReplyGuard(ttl time.Duration) *localReplyGuard {
	return &localReplyGuard{claimed: make(map[string]time.Time), ttl: ttl}
}

func (g *localReplyGuard) claim(key string) (bool, error) {
	if key == "" {
		return true, nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	for k, t := range g.claimed {
		if now.Sub(t) > g.ttl {
			delete(g.claimed, k)
		}
	}
	if t, ok := g.claimed[key]; ok && now.Sub(t) < g.ttl {
		return false, nil
	}
	g.claimed[key] = now
	return true, nil
}

func (g *localReplyGuard) release(key string) {
	if key == "" {
		return
	}
	g.mu.Lock()
	delete(g.claimed, key)
	g.mu.Unlock()
}

func (g *localReplyGuard) has(key string) bool {
	if key == "" {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	t, ok := g.claimed[key]
	return ok && time.Since(t) < g.ttl
}

type redisReplyGuard struct {
	rdb   *redis.Client
	ttl   time.Duration
	local *localReplyGuard
}

func (g *redisReplyGuard) claim(key string) (bool, error) {
	if key == "" {
		return true, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	ok, err := g.rdb.SetNX(ctx, key, "1", g.ttl).Result()
	if err != nil {
		logger.Warnf("[reply_guard] redis claim error, degrade to local: %v", err)
		return g.local.claim(key)
	}
	return ok, nil
}

func (g *redisReplyGuard) release(key string) {
	if key == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = g.rdb.Del(ctx, key).Err()
	g.local.release(key)
}

func (g *redisReplyGuard) has(key string) bool {
	if key == "" {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	n, err := g.rdb.Exists(ctx, key).Result()
	if err != nil {
		return g.local.has(key)
	}
	return n > 0
}

var (
	guardMu       sync.RWMutex
	activeBackend replyGuardBackend = newLocalReplyGuard(replyGuardTTL)
)

// SetReplyGuardRedis 启用 Redis 分布式幂等守卫（多实例水平扩展时调用）。
//
// rdb 为 nil 或 Ping 不可达时不启用，保持进程内守卫（单实例默认行为）。
// 调用时机：main.go 启动阶段，Redis 客户端就绪后。
func SetReplyGuardRedis(rdb *redis.Client) {
	if rdb == nil {
		return
	}
	if err := rdb.Ping(context.Background()).Err(); err != nil {
		logger.Warnf("[reply_guard] Redis 不可用，保持进程内守卫: %v", err)
		return
	}
	guardMu.Lock()
	activeBackend = &redisReplyGuard{rdb: rdb, ttl: replyGuardTTL, local: newLocalReplyGuard(replyGuardTTL)}
	guardMu.Unlock()
	logger.Infof("[reply_guard] 已切换为 Redis 分布式幂等守卫（支持多实例水平扩展）")
}

// ClaimReply 尝试认领指定 EventID 的回复权。
//   - 返回 true ：本调用方为第一个认领者，应当执行出站。
//   - 返回 false：已被其他链路/实例认领，调用方必须跳过出站（避免重复消息）。
//
// 当 EventID 为空时退化为「允许出站」但不做幂等保护，避免误拦截正常消息。
//
// 注意：本函数不带租户（S062-05 的 sync 路径改造需要 ctx，见 webhook_outbound.go）。
// 多租户调用方应使用 ClaimReplyScoped(tenantID, eventID)。
func ClaimReply(eventID string) bool {
	if eventID == "" {
		return true
	}
	ok, _ := claimGuardKey(replyGuardKeyPrefix + eventID)
	return ok
}

// ClaimReplyScoped 按租户认领回复权（S062-05）。
//
// 多租户模式下键里带租户；租户未绑定（tenantID==0）视为**不可认领**并返回 false
// —— 没有租户就无法把认领隔离到正确的租户，宁可让调用方走失败/重试，也不能
// 落到一个全局键上把别的租户的回复压掉。
func ClaimReplyScoped(tenantID uint, eventID string) bool {
	if eventID == "" {
		return true
	}
	key, ok := replyGuardKeyForTenant(tenantID, eventID)
	if !ok {
		logger.Warnf("[reply_guard] 多租户模式缺少租户绑定，拒绝认领 event=%s", eventID)
		return false
	}
	claimed, _ := claimGuardKey(key)
	return claimed
}

// ReleaseReply 释放某 EventID 的认领（出站失败后调用，允许平台重投重试）。
// 配合 webhook.sendOutbound 的 claim-before-confirm 机制使用。
func ReleaseReply(eventID string) {
	if eventID == "" {
		return
	}
	releaseGuardKey(replyGuardKeyPrefix + eventID)
}

// ReleaseReplyScoped 按租户释放认领（S062-05）。
func ReleaseReplyScoped(tenantID uint, eventID string) {
	if eventID == "" {
		return
	}
	if key, ok := replyGuardKeyForTenant(tenantID, eventID); ok {
		releaseGuardKey(key)
	}
}

// HasReplied 只读判断某 EventID 是否已被认领回复（不修改状态）。
// 供异步事件总线订阅者使用：若同步主链路已认领，则总线直接跳过，退化为纯观察。
func HasReplied(eventID string) bool {
	if eventID == "" {
		return false
	}
	return hasGuardKey(replyGuardKeyPrefix + eventID)
}

// HasRepliedScoped 按租户判断某 EventID 是否已被认领回复（S062-05）。
//
// 租户未绑定（tenantID==0）在多租户模式下返回 true（"视为已回复"）：
// 总线据此跳过，不发出一个没有幂等键保护的回复。单租户模式与 HasReplied 等价。
func HasRepliedScoped(tenantID uint, eventID string) bool {
	if eventID == "" {
		return false
	}
	key, ok := replyGuardKeyForTenant(tenantID, eventID)
	if !ok {
		logger.Warnf("[reply_guard] 多租户模式缺少租户绑定，按已回复处理以免重复外发 event=%s", eventID)
		return true
	}
	return hasGuardKey(key)
}

// MarkReplied 显式标记某 EventID 已回复（幂等置位，供同步出站前调用）。
// 与 ClaimReply 等价，保留以语义化调用点。
func MarkReplied(eventID string) {
	if eventID == "" {
		return
	}
	// claim 仅用于置位：bool 结果对「标记已回复」无意义；后端实现不会返回非 nil error
	// （Redis 分支内部已记日志并降级到本地），故显式丢弃。
	_, _ = claimGuardKey(replyGuardKeyPrefix + eventID)
}

// MarkRepliedScoped 按租户标记某 EventID 已回复（S062-05）。
func MarkRepliedScoped(tenantID uint, eventID string) {
	if eventID == "" {
		return
	}
	if key, ok := replyGuardKeyForTenant(tenantID, eventID); ok {
		_, _ = claimGuardKey(key)
	}
}

func claimGuardKey(key string) (bool, error) {
	guardMu.RLock()
	b := activeBackend
	guardMu.RUnlock()
	return b.claim(key)
}

func releaseGuardKey(key string) {
	guardMu.RLock()
	b := activeBackend
	guardMu.RUnlock()
	b.release(key)
}

func hasGuardKey(key string) bool {
	guardMu.RLock()
	b := activeBackend
	guardMu.RUnlock()
	return b.has(key)
}
