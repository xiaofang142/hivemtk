package ragretrieval

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/pkg/tenant"
)

// F-S072-08：翻译缓存值是本租户的 LLM 生成回复（可能含商品/价格/订单信息），
// 两个租户用同样的语言对 + 同样的问题时不得互相命中。
func TestTranslationCache_TenantIsolation(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(tenant.ModeOff) })

	rc := newMockRedisClient()
	c := NewTranslationCache(rc, time.Minute, "test:trans:")
	ctxA := tenant.WithTenantID(context.Background(), 11)
	ctxB := tenant.WithTenantID(context.Background(), 22)

	if err := c.Set(ctxA, "zh", "en", "发票怎么开", "kb1", "How do I request an invoice?"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if got, _ := c.Get(ctxB, "zh", "en", "发票怎么开", "kb1"); got != "" {
		t.Fatalf("租户 B 读到了租户 A 的生成回复：%q", got)
	}
	if got, _ := c.Get(ctxA, "zh", "en", "发票怎么开", "kb1"); got == "" {
		t.Fatal("租户 A 读不到自己写入的回复")
	}
}

// on 模式下无租户绑定的 ctx 必须 fail-closed（不读也不写），
// 否则写入的裸键会被任意租户读到。
func TestTranslationCache_FailsClosedWithoutTenant(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(tenant.ModeOff) })

	rc := newMockRedisClient()
	c := NewTranslationCache(rc, time.Minute, "test:trans:")
	unbound := context.Background()

	if err := c.Set(unbound, "zh", "en", "q", "kb", "tenant secret"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if len(rc.store) != 0 {
		t.Fatalf("无租户 ctx 写入了 %d 个跨租户可读的键", len(rc.store))
	}
	if got, _ := c.Get(tenant.WithTenantID(unbound, 11), "zh", "en", "q", "kb"); got != "" {
		t.Fatalf("无租户 ctx 写入的回复被租户 11 读到：%q", got)
	}
}

// F-S072-08：Invalidate 不再是空函数——按语言失效，lang 为空清空本租户全部，
// 且绝不跨租户清库。
func TestTranslationCache_Invalidate(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(tenant.ModeOff) })

	rc := newMockRedisClient()
	c := NewTranslationCache(rc, time.Minute, "test:trans:")
	ctxA := tenant.WithTenantID(context.Background(), 11)
	ctxB := tenant.WithTenantID(context.Background(), 22)

	if err := c.Set(ctxA, "zh", "en", "q1", "kb", "A-en"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if err := c.Set(ctxA, "zh", "ja", "q1", "kb", "A-ja"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if err := c.Set(ctxB, "zh", "en", "q1", "kb", "B-en"); err != nil {
		t.Fatalf("Set: %v", err)
	}

	if err := c.Invalidate(ctxA, "ja"); err != nil {
		t.Fatalf("Invalidate(ja): %v", err)
	}
	if got, _ := c.Get(ctxA, "zh", "ja", "q1", "kb"); got != "" {
		t.Fatalf("ja 缓存未失效：%q", got)
	}
	if got, _ := c.Get(ctxA, "zh", "en", "q1", "kb"); got == "" {
		t.Fatal("Invalidate(ja) 误删了 en 缓存")
	}
	if got, _ := c.Get(ctxB, "zh", "en", "q1", "kb"); got == "" {
		t.Fatal("租户 A 的 Invalidate 清掉了租户 B 的缓存")
	}

	if err := c.Invalidate(ctxA, ""); err != nil {
		t.Fatalf("Invalidate(all): %v", err)
	}
	if got, _ := c.Get(ctxA, "zh", "en", "q1", "kb"); got != "" {
		t.Fatalf("lang 为空未清空本租户全部缓存：%q", got)
	}
	if got, _ := c.Get(ctxB, "zh", "en", "q1", "kb"); got == "" {
		t.Fatal("租户 A 的全量 Invalidate 清掉了租户 B 的缓存")
	}

	if err := c.Invalidate(context.Background(), ""); err == nil {
		t.Fatal("on 模式无租户 ctx 的 Invalidate 必须报错（否则等于跨租户清库）")
	}
}
