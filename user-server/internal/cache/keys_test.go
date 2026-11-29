package cache

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/pkg/tenant"
)

// F-S005-05 回归：on 模式下无租户 ctx 的缓存键必须落在独立段（sys:），
// 不能与租户键或 off 模式的裸键同形。
func TestScopedKeyMultiTenantNoTenantUsesSystemSegment(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(tenant.ModeOff) })

	ctxA := tenant.WithTenantID(context.Background(), 7)
	if got, want := scopedKey(ctxA, "k"), "t7:k"; got != want {
		t.Fatalf("租户键 = %q, 期望 %q", got, want)
	}
	if got, want := scopedKey(context.Background(), "k"), systemKeySegment+"k"; got != want {
		t.Fatalf("无租户键 = %q, 期望 %q（不得回落到裸键）", got, want)
	}
	// 缓存命名空间内的完整形状：hmcache:sys: 不能与 hmcache:t{id}: 互相命中。
	r := &RedisCache{}
	if got, want := r.scopeKey(context.Background(), "k"), "hmcache:sys:k"; got != want {
		t.Fatalf("Redis 无租户键 = %q, 期望 %q", got, want)
	}
}

// F-S005-05 回归：on 模式下无租户 ctx 写入的缓存不可被任何租户读到，
// 租户写入的缓存也不可被无租户 ctx 读到（两个方向都要钉）。
func TestMemoryCacheSystemScopeDoesNotLeakIntoTenants(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(tenant.ModeOff) })

	c := NewMemoryCacheWithLimit(100)
	defer c.Close()
	ctxA := tenant.WithTenantID(context.Background(), 11)
	sysCtx := context.Background()

	if err := c.Set(sysCtx, "same-key", "system", time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Get(ctxA, "same-key"); !errors.Is(err, ErrCacheMiss) {
		t.Fatalf("租户 A 读到了系统段同键缓存: err=%v", err)
	}
	if v, err := c.Get(sysCtx, "same-key"); err != nil || v != "system" {
		t.Fatalf("系统段读回 = (%q,%v), 期望 (system,nil)", v, err)
	}

	if err := c.Set(ctxA, "same-key", "tenant-A", time.Minute); err != nil {
		t.Fatal(err)
	}
	if v, err := c.Get(sysCtx, "same-key"); err != nil || v != "system" {
		t.Fatalf("租户写入覆盖了系统段缓存: 读回 (%q,%v)", v, err)
	}
	if v, err := c.Get(ctxA, "same-key"); err != nil || v != "tenant-A" {
		t.Fatalf("租户 A 读回 (%q,%v), 期望 (tenant-A,nil)", v, err)
	}
}

// off 模式键形必须与历史逐字节一致（存量缓存升级窗口内仍可命中）。
func TestScopedKeyOffModeKeepsBareKey(t *testing.T) {
	tenant.SetMode(tenant.ModeOff)
	t.Cleanup(func() { tenant.SetMode(tenant.ModeOff) })

	if got := scopedKey(context.Background(), "legacy"); got != "legacy" {
		t.Fatalf("off 模式键 = %q, 期望裸键 legacy", got)
	}
	if got := (&RedisCache{}).scopeKey(context.Background(), "legacy"); got != "hmcache:legacy" {
		t.Fatalf("off 模式 Redis 键 = %q, 期望 hmcache:legacy", got)
	}
}
