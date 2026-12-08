package middleware

import (
	"context"
	"net/http"
	"sync"
	"time"

	"hivemtk-user/internal/pkg/utils"

	"github.com/gin-gonic/gin"
	"golang.org/x/time/rate"
)

type IPRateLimitConfig struct {
	RPS        float64
	BucketSize int
	Enabled    bool
}

type ipRateLimitEntry struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

type ipRateLimiter struct {
	mu      sync.Mutex
	entries map[string]*ipRateLimitEntry
	rps     float64
	burst   int
}

func newIPRateLimiter(cfg IPRateLimitConfig) *ipRateLimiter {
	l := &ipRateLimiter{
		entries: make(map[string]*ipRateLimitEntry),
		rps:     cfg.RPS,
		burst:   cfg.BucketSize,
	}
	utils.SafeGo(context.Background(), "ratelimit.ip_limiter_cleanup", l.cleanupLoop)
	return l
}

func (l *ipRateLimiter) cleanupLoop(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			l.cleanup()
		}
	}
}

func (l *ipRateLimiter) cleanup() {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	for key, entry := range l.entries {
		if now.Sub(entry.lastSeen) > 30*time.Minute {
			delete(l.entries, key)
		}
	}
}

func (l *ipRateLimiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	entry, ok := l.entries[key]
	if !ok {
		entry = &ipRateLimitEntry{limiter: rate.NewLimiter(rate.Limit(l.rps), l.burst)}
		l.entries[key] = entry
	}
	entry.lastSeen = time.Now()
	return entry.limiter.Allow()
}

func IPRateLimitMiddleware(cfg IPRateLimitConfig) gin.HandlerFunc {
	if !cfg.Enabled {
		return func(c *gin.Context) { c.Next() }
	}
	if cfg.RPS <= 0 {
		cfg.RPS = 1
	}
	if cfg.BucketSize <= 0 {
		cfg.BucketSize = 1
	}
	limiter := newIPRateLimiter(cfg)
	return func(c *gin.Context) {
		if !limiter.allow(c.ClientIP()) {
			c.Header("Retry-After", "1")
			c.JSON(http.StatusTooManyRequests, gin.H{
				"code":        429,
				"msg":         "请求过于频繁，请稍后再试",
				"retry_after": 1,
			})
			c.Abort()
			return
		}
		c.Next()
	}
}
