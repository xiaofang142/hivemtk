package cache

import (
	"context"
	"testing"
	"time"
)

// F-S005-03 回归：过期键被 SetNX 重新占用后，清理器不得按 key 删除新值。
func TestMemoryCacheSetNXExpiredReplacementSurvivesCleanup(t *testing.T) {
	m := NewMemoryCacheWithLimit(100)
	t.Cleanup(m.Close)
	ctx := context.Background()

	if ok, err := m.SetNX(ctx, "lock:job", "holder-a", time.Millisecond); err != nil || !ok {
		t.Fatalf("first SetNX = (%v,%v), want (true,nil)", ok, err)
	}
	time.Sleep(5 * time.Millisecond)
	if ok, err := m.SetNX(ctx, "lock:job", "holder-b", time.Minute); err != nil || !ok {
		t.Fatalf("second SetNX after expiry = (%v,%v), want (true,nil)", ok, err)
	}

	// 清理器此前会遍历到残留的 holder-a 节点并按 key 删除 holder-b。
	m.deleteExpired()

	got, err := m.Get(ctx, "lock:job")
	if err != nil || got != "holder-b" {
		t.Fatalf("after cleanup Get = (%q,%v), want holder-b", got, err)
	}
}

// F-S005-03 回归：过期计数器被重新创建后，清理器不得把新计数器一起删掉。
func TestMemoryCacheIncrExpiredReplacementSurvivesCleanup(t *testing.T) {
	m := NewMemoryCacheWithLimit(100)
	t.Cleanup(m.Close)
	ctx := context.Background()

	if n, err := m.Incr(ctx, "rate:key", time.Millisecond); err != nil || n != 1 {
		t.Fatalf("first Incr = (%d,%v), want (1,nil)", n, err)
	}
	time.Sleep(5 * time.Millisecond)
	if n, err := m.Incr(ctx, "rate:key", time.Minute); err != nil || n != 1 {
		t.Fatalf("second Incr after expiry = (%d,%v), want (1,nil)", n, err)
	}

	m.deleteExpired()

	if n, err := m.Incr(ctx, "rate:key", time.Minute); err != nil || n != 2 {
		t.Fatalf("Incr after cleanup = (%d,%v), want (2,nil) — live counter was evicted", n, err)
	}
}

// 同一缺陷类的第三条路径：过期标量键被 LPush/RPush 复活成列表后，
// 旧节点必须摘链，否则清理器按 key 删除会把新列表一起删掉。
func TestMemoryCacheListOverExpiredScalarSurvivesCleanup(t *testing.T) {
	for _, tc := range []struct {
		name  string
		push  func(*MemoryCache, context.Context, string) error
		check func() string
	}{
		{
			name: "lpush",
			push: func(m *MemoryCache, ctx context.Context, k string) error {
				return m.LPush(ctx, k, "fresh", time.Minute)
			},
		},
		{
			name: "rpush",
			push: func(m *MemoryCache, ctx context.Context, k string) error {
				return m.RPush(ctx, k, "fresh", time.Minute)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := NewMemoryCacheWithLimit(100)
			t.Cleanup(m.Close)
			ctx := context.Background()

			if err := m.Set(ctx, "list:key", "scalar", time.Millisecond); err != nil {
				t.Fatal(err)
			}
			time.Sleep(5 * time.Millisecond)
			if err := tc.push(m, ctx, "list:key"); err != nil {
				t.Fatal(err)
			}

			m.deleteExpired()

			v, err := m.LPop(ctx, "list:key")
			if err != nil || v != "fresh" {
				t.Fatalf("cleanup removed the live list: LPop = (%q,%v)", v, err)
			}
		})
	}
}
