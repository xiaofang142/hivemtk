package providerpool

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-redis/redis_rate/v10"
	"github.com/redis/go-redis/v9"

	"hivemtk-user/internal/cache"
)

// RateLimitSpec describes per-account rate limits.
type RateLimitSpec struct {
	QPS   int
	Burst int
}

// Limiter is the rate limiter contract.
type Limiter interface {
	Allow(ctx context.Context, key string, limit RateLimitSpec) bool
}

// Account is implemented by provider account structs.
type Account interface {
	AccountID() string
	RateLimit() RateLimitSpec
}

// Pool selects an account under per-account rate limits using round-robin.
type Pool[T Account] struct {
	accounts []T
	limiter  Limiter
	prefix   string
	rr       uint64
	mu       sync.Mutex
}

// New creates a pool. If limiter is nil, a memory limiter is used.
func New[T Account](accounts []T, limiter Limiter, prefix string) *Pool[T] {
	if prefix == "" {
		prefix = "provider"
	}
	if limiter == nil {
		limiter = NewMemoryLimiter()
	}
	return &Pool[T]{accounts: accounts, limiter: limiter, prefix: prefix}
}

// NewGlobalLimiter builds a limiter from the global Redis cache if available.
func NewGlobalLimiter() Limiter {
	if !cache.GlobalIsRedis() {
		return NewMemoryLimiter()
	}
	c := cache.GetGlobalCache()
	rc, ok := c.(*cache.RedisCache)
	if !ok || rc == nil {
		return NewMemoryLimiter()
	}
	client := rc.Client()
	if client == nil {
		return NewMemoryLimiter()
	}
	return NewRedisLimiter(client)
}

type noopLimiter struct{}

func (noopLimiter) Allow(context.Context, string, RateLimitSpec) bool { return true }

// Acquire picks an account that passes its rate limit.
func (p *Pool[T]) Acquire(ctx context.Context) (T, func(), error) {
	var zero T
	p.mu.Lock()
	accounts := append([]T(nil), p.accounts...)
	p.mu.Unlock()
	if len(accounts) == 0 {
		return zero, nil, errors.New("provider pool: no accounts configured")
	}
	start := atomic.AddUint64(&p.rr, 1) - 1
	for i := 0; i < len(accounts); i++ {
		acc := accounts[(start+uint64(i))%uint64(len(accounts))]
		key := fmt.Sprintf("%s:acct:%s", p.prefix, acc.AccountID())
		if p.limiter.Allow(ctx, key, acc.RateLimit()) {
			return acc, func() {}, nil
		}
	}
	return zero, nil, errors.New("provider pool: all accounts rate-limited")
}

// SetAccounts replaces the account list (thread-safe).
func (p *Pool[T]) SetAccounts(accounts []T) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.accounts = append([]T(nil), accounts...)
}

// Accounts returns a copy of current accounts.
func (p *Pool[T]) Accounts() []T {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]T(nil), p.accounts...)
}

// ---------- Memory limiter ----------

type memoryBucket struct {
	count  int
	reset  time.Time
	limit  RateLimitSpec
}

type memoryLimiter struct {
	mu      sync.Mutex
	buckets map[string]*memoryBucket
}

// NewMemoryLimiter creates an in-process fallback limiter.
func NewMemoryLimiter() Limiter {
	return &memoryLimiter{buckets: make(map[string]*memoryBucket)}
}

func (m *memoryLimiter) Allow(_ context.Context, key string, limit RateLimitSpec) bool {
	if limit.QPS <= 0 && limit.Burst <= 0 {
		return true
	}
	qps := limit.QPS
	if qps <= 0 {
		qps = 1
	}
	burst := limit.Burst
	if burst <= 0 {
		burst = qps
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	b, ok := m.buckets[key]
	if !ok || now.After(b.reset) {
		b = &memoryBucket{count: 0, reset: now.Add(time.Second), limit: limit}
		m.buckets[key] = b
	}
	if b.count >= burst {
		return false
	}
	b.count++
	return true
}

// ---------- Redis limiter ----------

type redisLimiter struct {
	client  *redis.Client
	limiter *redis_rate.Limiter
}

// NewRedisLimiter creates a Redis-backed GCRA limiter.
func NewRedisLimiter(client *redis.Client) Limiter {
	return &redisLimiter{client: client, limiter: redis_rate.NewLimiter(client)}
}

func (r *redisLimiter) Allow(ctx context.Context, key string, limit RateLimitSpec) bool {
	if limit.QPS <= 0 && limit.Burst <= 0 {
		return true
	}
	qps := limit.QPS
	if qps <= 0 {
		qps = 1
	}
	burst := limit.Burst
	if burst <= 0 {
		burst = qps
	}
	res, err := r.limiter.AllowN(ctx, key, redis_rate.Limit{Rate: qps, Burst: burst, Period: time.Second}, 1)
	if err != nil {
		return true // fail-open on redis error
	}
	return res.Allowed > 0
}
