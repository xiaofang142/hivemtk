package cache

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"hivemtk-user/internal/pkg/utils/logger"
)

// CacheStats 缓存统计信息
type CacheStats struct {
	Hits   int64
	Misses int64
}

// HitRate 计算命中率
func (s *CacheStats) HitRate() float64 {
	total := s.Hits + s.Misses
	if total == 0 {
		return 0
	}
	return float64(s.Hits) / float64(total) * 100
}

// Total 返回总查询次数
func (s *CacheStats) Total() int64 {
	return s.Hits + s.Misses
}

// ErrBackendDegraded 配置的后端（Redis）不可用、已降级为进程内内存缓存。
// 依赖分布式互斥的调用方应查询 CacheManager.Degraded() 并自行 fail-closed。
var ErrBackendDegraded = errors.New("cache: configured redis backend unavailable, running degraded in-memory")

// CacheManager 缓存管理器
type CacheManager struct {
	cache    Cache
	stats    CacheStats
	backend  string
	degraded bool
}

// CacheConfig 缓存配置
type CacheConfig struct {
	Type       string        `yaml:"type"`
	Redis      RedisConfig   `yaml:"redis"`
	DefaultTTL time.Duration `yaml:"default_ttl"`
	// StrictBackend 为 true 时，配置了 type=redis 却连不上 ⇒ NewCacheManager 返回
	// error 而不是静默降级。默认 false 保留单实例部署"降级必须可用"的既有行为；
	// 多实例部署应打开——此时进程内锁无法替代分布式锁，静默降级会让同一把锁
	// 在每个实例同时获取成功（重复外呼/重复发送）。
	StrictBackend bool `yaml:"strict_backend"`
}

// NewCacheManager 创建缓存管理器
func NewCacheManager(config CacheConfig) (*CacheManager, error) {
	m := &CacheManager{}

	switch config.Type {
	case "redis":
		cache, err := NewRedisCache(config.Redis)
		if err != nil {
			if config.StrictBackend {
				return nil, fmt.Errorf("cache: Redis 后端不可用且 strict_backend=true，拒绝降级为进程内缓存: %w", err)
			}
			// 降级本身是既有生产行为（单实例部署不能因为 Redis 抖动起不来），
			// 但必须足够响亮：分布式锁退化成本进程锁后，锁语义已经改变。
			logger.Errorf("[SECURITY] cache backend degraded: configured=redis active=memory —— %v", err)
			logger.Errorf("[SECURITY] 降级期间 SetNX/ReleaseLock 只在**本进程内**互斥；多实例部署会出现同一把锁在各实例同时获取成功。依赖互斥的调用方应检查 CacheManager.Degraded() 并 fail-closed")
			m.cache = NewMemoryCache()
			m.backend = "memory"
			m.degraded = true
		} else {
			m.cache = cache
			m.backend = "redis"
		}
	case "memory", "":
		m.cache = NewMemoryCache()
		m.backend = "memory"
	default:
		m.cache = NewMemoryCache()
		m.backend = "memory"
	}

	return m, nil
}

// Backend 实际生效的后端名（"redis" | "memory"）。
func (m *CacheManager) Backend() string {
	if m == nil || m.backend == "" {
		return "unknown"
	}
	return m.backend
}

// Degraded 报告"配置的后端不可用、已降级为进程内缓存"。
// 依赖分布式互斥的调用方必须据此 fail-closed（ErrBackendDegraded）。
func (m *CacheManager) Degraded() bool {
	return m != nil && m.degraded
}

// GetStats 返回缓存统计信息（副本）
func (m *CacheManager) GetStats() CacheStats {
	return CacheStats{
		Hits:   atomic.LoadInt64(&m.stats.Hits),
		Misses: atomic.LoadInt64(&m.stats.Misses),
	}
}

// ResetStats 重置缓存统计
func (m *CacheManager) ResetStats() {
	atomic.StoreInt64(&m.stats.Hits, 0)
	atomic.StoreInt64(&m.stats.Misses, 0)
}

// Get 获取缓存（带统计）
func (m *CacheManager) Get(ctx context.Context, key string) (string, error) {
	val, err := m.cache.Get(ctx, key)
	if err == nil && val != "" {
		atomic.AddInt64(&m.stats.Hits, 1)
	} else {
		atomic.AddInt64(&m.stats.Misses, 1)
	}
	return val, err
}

// Set 设置缓存
func (m *CacheManager) Set(ctx context.Context, key string, value any, expiration time.Duration) error {
	if expiration == 0 {
		expiration = m.getDefaultTTL()
	}
	return m.cache.Set(ctx, key, value, expiration)
}

// SetNX 仅在 key 不存在时设置
func (m *CacheManager) SetNX(ctx context.Context, key string, value any, expiration time.Duration) (bool, error) {
	if expiration == 0 {
		expiration = m.getDefaultTTL()
	}
	return m.cache.SetNX(ctx, key, value, expiration)
}

// ReleaseLock 安全释放分布式锁（仅删除持有者自己的锁）
// PopAll 原子取出并删除整个 list（委托底层实现）。
func (m *CacheManager) PopAll(ctx context.Context, key string) ([]string, error) {
	return m.cache.PopAll(ctx, key)
}

func (m *CacheManager) ReleaseLock(ctx context.Context, key, token string) (bool, error) {
	return m.cache.ReleaseLock(ctx, key, token)
}

// RefreshLock 仅在 token 仍匹配时原子延长锁 TTL；不支持续期的后端返回明确错误。
func (m *CacheManager) RefreshLock(ctx context.Context, key, token string, ttl time.Duration) (bool, error) {
	if ttl <= 0 {
		return false, errors.New("锁续期 TTL 必须大于 0")
	}
	refresher, ok := m.cache.(interface {
		RefreshLock(context.Context, string, string, time.Duration) (bool, error)
	})
	if !ok {
		return false, ErrLockRefreshUnsupported
	}
	return refresher.RefreshLock(ctx, key, token, ttl)
}

// LPush 向列表头部推入
func (m *CacheManager) LPush(ctx context.Context, key string, value any, expiration time.Duration) error {
	if expiration == 0 {
		expiration = m.getDefaultTTL()
	}
	return m.cache.LPush(ctx, key, value, expiration)
}

// RPush 向列表尾部推入
func (m *CacheManager) RPush(ctx context.Context, key string, value any, expiration time.Duration) error {
	if expiration == 0 {
		expiration = m.getDefaultTTL()
	}
	return m.cache.RPush(ctx, key, value, expiration)
}

// LPop 从列表头部弹出
func (m *CacheManager) LPop(ctx context.Context, key string) (string, error) {
	return m.cache.LPop(ctx, key)
}

// LRange 获取列表区间
func (m *CacheManager) LRange(ctx context.Context, key string, start, stop int64) ([]string, error) {
	return m.cache.LRange(ctx, key, start, stop)
}

// LLen 列表长度
func (m *CacheManager) LLen(ctx context.Context, key string) (int64, error) {
	return m.cache.LLen(ctx, key)
}

// Delete 删除缓存
func (m *CacheManager) Delete(ctx context.Context, key string) error {
	return m.cache.Delete(ctx, key)
}

// Exists 检查缓存是否存在
func (m *CacheManager) Exists(ctx context.Context, key string) (bool, error) {
	return m.cache.Exists(ctx, key)
}

// GetJSON 获取 JSON 缓存并反序列化（带统计）
func (m *CacheManager) GetJSON(ctx context.Context, key string, dest any) error {
	err := m.cache.GetJSON(ctx, key, dest)
	if err == nil {
		atomic.AddInt64(&m.stats.Hits, 1)
	} else {
		atomic.AddInt64(&m.stats.Misses, 1)
	}
	return err
}

// SetJSON 设置 JSON 缓存
func (m *CacheManager) SetJSON(ctx context.Context, key string, value any, expiration time.Duration) error {
	if expiration == 0 {
		expiration = m.getDefaultTTL()
	}
	return m.cache.SetJSON(ctx, key, value, expiration)
}

// Clear 清空缓存
func (m *CacheManager) Clear(ctx context.Context) error {
	return m.cache.Clear(ctx)
}

func (m *CacheManager) getDefaultTTL() time.Duration {
	return 30 * time.Minute
}

// Close 关闭缓存连接
func (m *CacheManager) Close() error {
	if redisCache, ok := m.cache.(*RedisCache); ok {
		return redisCache.Close()
	}
	return nil
}
