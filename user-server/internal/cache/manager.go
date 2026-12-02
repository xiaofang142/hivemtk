package cache

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"hivemtk-user/internal/pkg/utils/logger"
)

type CacheStats struct {
	Hits   int64
	Misses int64
}

func (s *CacheStats) HitRate() float64 {
	total := s.Hits + s.Misses
	if total == 0 {
		return 0
	}
	return float64(s.Hits) / float64(total) * 100
}

func (s *CacheStats) Total() int64 {
	return s.Hits + s.Misses
}

var ErrBackendDegraded = errors.New("cache: configured redis backend unavailable, running degraded in-memory")

type CacheManager struct {
	cache    Cache
	stats    CacheStats
	backend  string
	degraded bool
}

type CacheConfig struct {
	Type          string        `yaml:"type"`
	Redis         RedisConfig   `yaml:"redis"`
	DefaultTTL    time.Duration `yaml:"default_ttl"`
	StrictBackend bool          `yaml:"strict_backend"`
}

func NewCacheManager(config CacheConfig) (*CacheManager, error) {
	m := &CacheManager{}

	switch config.Type {
	case "redis":
		cache, err := NewRedisCache(config.Redis)
		if err != nil {
			if config.StrictBackend {
				return nil, fmt.Errorf("cache: Redis 后端不可用且 strict_backend=true，拒绝降级为进程内缓存: %w", err)
			}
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

func (m *CacheManager) Backend() string {
	if m == nil || m.backend == "" {
		return "unknown"
	}
	return m.backend
}

func (m *CacheManager) Degraded() bool {
	return m != nil && m.degraded
}

func (m *CacheManager) GetStats() CacheStats {
	return CacheStats{
		Hits:   atomic.LoadInt64(&m.stats.Hits),
		Misses: atomic.LoadInt64(&m.stats.Misses),
	}
}

func (m *CacheManager) ResetStats() {
	atomic.StoreInt64(&m.stats.Hits, 0)
	atomic.StoreInt64(&m.stats.Misses, 0)
}

func (m *CacheManager) Get(ctx context.Context, key string) (string, error) {
	val, err := m.cache.Get(ctx, key)
	if err == nil && val != "" {
		atomic.AddInt64(&m.stats.Hits, 1)
	} else {
		atomic.AddInt64(&m.stats.Misses, 1)
	}
	return val, err
}

func (m *CacheManager) Set(ctx context.Context, key string, value any, expiration time.Duration) error {
	if expiration == 0 {
		expiration = m.getDefaultTTL()
	}
	return m.cache.Set(ctx, key, value, expiration)
}

func (m *CacheManager) SetNX(ctx context.Context, key string, value any, expiration time.Duration) (bool, error) {
	if expiration == 0 {
		expiration = m.getDefaultTTL()
	}
	return m.cache.SetNX(ctx, key, value, expiration)
}

func (m *CacheManager) PopAll(ctx context.Context, key string) ([]string, error) {
	return m.cache.PopAll(ctx, key)
}

func (m *CacheManager) ReleaseLock(ctx context.Context, key, token string) (bool, error) {
	return m.cache.ReleaseLock(ctx, key, token)
}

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

func (m *CacheManager) LPush(ctx context.Context, key string, value any, expiration time.Duration) error {
	if expiration == 0 {
		expiration = m.getDefaultTTL()
	}
	return m.cache.LPush(ctx, key, value, expiration)
}

func (m *CacheManager) RPush(ctx context.Context, key string, value any, expiration time.Duration) error {
	if expiration == 0 {
		expiration = m.getDefaultTTL()
	}
	return m.cache.RPush(ctx, key, value, expiration)
}

func (m *CacheManager) LPop(ctx context.Context, key string) (string, error) {
	return m.cache.LPop(ctx, key)
}

func (m *CacheManager) LRange(ctx context.Context, key string, start, stop int64) ([]string, error) {
	return m.cache.LRange(ctx, key, start, stop)
}

func (m *CacheManager) LLen(ctx context.Context, key string) (int64, error) {
	return m.cache.LLen(ctx, key)
}

func (m *CacheManager) Delete(ctx context.Context, key string) error {
	return m.cache.Delete(ctx, key)
}

func (m *CacheManager) Exists(ctx context.Context, key string) (bool, error) {
	return m.cache.Exists(ctx, key)
}

func (m *CacheManager) GetJSON(ctx context.Context, key string, dest any) error {
	err := m.cache.GetJSON(ctx, key, dest)
	if err == nil {
		atomic.AddInt64(&m.stats.Hits, 1)
	} else {
		atomic.AddInt64(&m.stats.Misses, 1)
	}
	return err
}

func (m *CacheManager) SetJSON(ctx context.Context, key string, value any, expiration time.Duration) error {
	if expiration == 0 {
		expiration = m.getDefaultTTL()
	}
	return m.cache.SetJSON(ctx, key, value, expiration)
}

func (m *CacheManager) Clear(ctx context.Context) error {
	return m.cache.Clear(ctx)
}

func (m *CacheManager) getDefaultTTL() time.Duration {
	return 30 * time.Minute
}

func (m *CacheManager) Close() error {
	if redisCache, ok := m.cache.(*RedisCache); ok {
		return redisCache.Close()
	}
	return nil
}
