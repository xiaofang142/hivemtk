package llm

import (
	"testing"
	"time"
)

// 上游 rate_limit_exceeded 不带 Retry-After（线上实测 0 次带该头）。
// 若一律 15s 冷却，就会「限流→16s 后重打→再次限流」持续消耗配额窗口。
// 连续限流必须指数退避并封顶，成功后清零。
func TestRateLimitCooldown_ExponentialBackoffWithoutRetryAfter(t *testing.T) {
	f := &ProviderFailover{health: make(map[string]*ProviderHealth)}
	h := &ProviderHealth{ProviderName: "p", Status: ProviderStatusUp}
	rle := &RateLimitError{StatusCode: 429, Body: `{"code":"rate_limit_exceeded"}`}

	want := []time.Duration{15 * time.Second, 30 * time.Second, 60 * time.Second, 120 * time.Second, 240 * time.Second, 300 * time.Second, 300 * time.Second}
	for i, wantDur := range want {
		before := time.Now()
		f.recordRateLimitCooldown(h, rle)
		got := h.CircuitOpenUntil.Sub(before)
		if got < wantDur-time.Second || got > wantDur+time.Second {
			t.Fatalf("第 %d 次限流冷却=%v，期望≈%v", i+1, got, wantDur)
		}
		if h.ConsecutiveRateLimits != i+1 {
			t.Fatalf("第 %d 次后计数=%d", i+1, h.ConsecutiveRateLimits)
		}
	}

	// 成功后必须清零，否则下一次偶发 429 会从高位起算，冷却过长。
	// RecordSuccess 从 f.health 取（而非传入的 h），先把 h 挂回去再调用。
	f.health["p"] = h
	f.RecordSuccess("p", 100)
	if h.ConsecutiveRateLimits != 0 {
		t.Fatalf("成功后计数应清零，实际=%d", h.ConsecutiveRateLimits)
	}
}

// 上游明确给了 Retry-After 时以它为准，但仍要封顶 5 分钟。
func TestRateLimitCooldown_HonorsRetryAfterWithinCap(t *testing.T) {
	f := &ProviderFailover{health: make(map[string]*ProviderHealth)}
	h := &ProviderHealth{ProviderName: "p", Status: ProviderStatusUp, ConsecutiveRateLimits: 4}

	before := time.Now()
	f.recordRateLimitCooldown(h, &RateLimitError{StatusCode: 429, RetryAfter: 20 * time.Second})
	if got := h.CircuitOpenUntil.Sub(before); got < 19*time.Second || got > 21*time.Second {
		t.Fatalf("应采纳 Retry-After=20s，实际=%v", got)
	}
	if h.ConsecutiveRateLimits != 0 {
		t.Fatalf("带 Retry-After 时应重置计数，实际=%d", h.ConsecutiveRateLimits)
	}

	before = time.Now()
	f.recordRateLimitCooldown(h, &RateLimitError{StatusCode: 429, RetryAfter: time.Hour})
	if got := h.CircuitOpenUntil.Sub(before); got > rateLimitCooldownMax+time.Second {
		t.Fatalf("Retry-After 超过上限时应封顶到 %v，实际=%v", rateLimitCooldownMax, got)
	}
}
