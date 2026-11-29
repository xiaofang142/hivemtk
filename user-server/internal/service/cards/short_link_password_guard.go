package cards

import (
	"errors"
	"sync"
	"time"
)

// 短链访问密码的哨兵错误。
//
// F-S107-01 的根因不是"校验没做"，而是调用方把校验失败当成了可忽略的
// telemetry：redirect.go 只 logger.Errorf 就继续 302/渲染。把失败原因
// 收敛成 errors.Is 可判定的哨兵，调用方只能按类别拒绝，无法"记日志后放行"。
var (
	// ErrShortLinkNotFound 短码不存在。
	ErrShortLinkNotFound = errors.New("短链不存在")
	// ErrShortLinkInactive 短链已过期或已禁用。
	ErrShortLinkInactive = errors.New("短链已过期或已禁用")
	// ErrShortLinkPasswordRequired 短链设置了访问密码，但本次请求没带。
	ErrShortLinkPasswordRequired = errors.New("需要访问密码")
	// ErrShortLinkPasswordWrong 访问密码校验失败。
	ErrShortLinkPasswordWrong = errors.New("密码错误")
)

// ShortLinkRateLimitError 访问密码连续校验失败后的限流错误。
//
// 调用方应按 429 处理并回 Retry-After；错误里绝不能带目标地址。
type ShortLinkRateLimitError struct {
	RetryAfter time.Duration
}

func (e *ShortLinkRateLimitError) Error() string {
	return "尝试次数过多，请稍后再试"
}

const (
	shortLinkPasswordWindow       = 15 * time.Minute
	shortLinkPasswordMaxFailures  = 5
	shortLinkPasswordLockDuration = 30 * time.Minute
	shortLinkPasswordMaxEntries   = 8192
)

type shortLinkPasswordAttempt struct {
	failures    int
	windowStart time.Time
	lockedUntil time.Time
	lastSeen    time.Time
}

// shortLinkPasswordAttempts 访问密码校验的进程内防爆破计数。
//
// 键 = 短码 + 客户端 IP：同一个 IP 对不同短码、不同 IP 对同一短码分别计数，
// 避免一个访客试错把整条活动的所有访客一起锁死（也避免 NAT 出口互相牵连）。
// 阈值与 internal/middleware.BruteForceGuard 同档（15 分钟窗口 / 5 次失败 /
// 30 分钟起锁，继续失败按 2/4/8 倍退避）。
//
// 局限：进程内状态，多实例部署时每个实例独立计数、重启清零。分布式强一致
// 限流需要 Redis 计数（见 reports/S107-fix.md 的 FOLLOWUP）。
type shortLinkPasswordAttempts struct {
	mu      sync.Mutex
	entries map[string]*shortLinkPasswordAttempt
	now     func() time.Time
}

var shortLinkPasswordGuard = &shortLinkPasswordAttempts{
	entries: make(map[string]*shortLinkPasswordAttempt),
	now:     time.Now,
}

func shortLinkPasswordGuardKey(code, ip string) string {
	return code + "|" + ip
}

// locked 返回剩余锁定时长；locked=false 表示当前可继续校验。
func (g *shortLinkPasswordAttempts) locked(key string) (time.Duration, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	entry, ok := g.entries[key]
	if !ok {
		return 0, false
	}
	now := g.now()
	if entry.lockedUntil.IsZero() || !now.Before(entry.lockedUntil) {
		return 0, false
	}
	retryAfter := entry.lockedUntil.Sub(now)
	if retryAfter < time.Second {
		retryAfter = time.Second
	}
	return retryAfter, true
}

func (g *shortLinkPasswordAttempts) recordFailure(key string) {
	g.mu.Lock()
	defer g.mu.Unlock()

	now := g.now()
	if len(g.entries) >= shortLinkPasswordMaxEntries {
		g.pruneLocked(now)
	}

	entry, ok := g.entries[key]
	if !ok {
		entry = &shortLinkPasswordAttempt{windowStart: now}
		g.entries[key] = entry
	}
	entry.lastSeen = now

	if now.Sub(entry.windowStart) > shortLinkPasswordWindow {
		entry.failures = 0
		entry.windowStart = now
		entry.lockedUntil = time.Time{}
	}

	entry.failures++
	if entry.failures >= shortLinkPasswordMaxFailures {
		multiplier := 1
		switch {
		case entry.failures >= shortLinkPasswordMaxFailures*8:
			multiplier = 8
		case entry.failures >= shortLinkPasswordMaxFailures*4:
			multiplier = 4
		case entry.failures >= shortLinkPasswordMaxFailures*2:
			multiplier = 2
		}
		entry.lockedUntil = now.Add(time.Duration(multiplier) * shortLinkPasswordLockDuration)
	}
}

func (g *shortLinkPasswordAttempts) clear(key string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.entries, key)
}

// pruneLocked 清理死条目（调用方持锁）：窗口已过且不在锁定期。
func (g *shortLinkPasswordAttempts) pruneLocked(now time.Time) {
	for key, entry := range g.entries {
		if now.Sub(entry.lastSeen) > shortLinkPasswordWindow && !now.Before(entry.lockedUntil) {
			delete(g.entries, key)
		}
	}
}

// resetForTest 清空计数（仅测试使用，避免用例间共享进程内状态）。
func (g *shortLinkPasswordAttempts) resetForTest() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.entries = make(map[string]*shortLinkPasswordAttempt)
}
