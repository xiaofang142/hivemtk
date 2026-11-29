package middleware

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

// 能力面授予缓存的行为用例：判据都打在**注入的假 provider** 上，
// 不碰库（真库那条腿在 internal/router 的常驻门里）。

func withProvider(t *testing.T, p MenuGrantProvider) {
	t.Helper()
	prev := menuGrantProvider
	SetMenuGrantProvider(p)
	t.Cleanup(func() {
		SetMenuGrantProvider(prev)
	})
}

func TestCapabilityGrant_CacheTTLAndStaleWhileError(t *testing.T) {
	var calls int
	var failing bool
	now := time.Unix(1700000000, 0)
	prevNow := menuGrantNow
	menuGrantNow = func() time.Time { return now }
	t.Cleanup(func() { menuGrantNow = prevNow })

	withProvider(t, func(_ context.Context, role string) (map[string]struct{}, error) {
		calls++
		if failing {
			return nil, errors.New("db down")
		}
		keys := make(map[string]struct{})
		if role == "staff" {
			keys["systemFeatureFlags"] = struct{}{}
		}
		return keys, nil
	})

	for i := 0; i < 3; i++ {
		if _, ok, err := grantedMenuKeys(context.Background(), "staff"); err != nil || !ok {
			t.Fatalf("第 %d 次取授予失败 ok=%v err=%v", i+1, ok, err)
		}
	}
	if calls != 1 {
		t.Errorf("TTL 内查了 %d 次库，应为 1 次（缓存没生效）", calls)
	}

	now = now.Add(menuGrantTTL + time.Second)
	if _, ok, err := grantedMenuKeys(context.Background(), "staff"); err != nil || !ok {
		t.Fatalf("TTL 到期后取授予失败: %v", err)
	}
	if calls != 2 {
		t.Errorf("TTL 到期后没重查（calls=%d，应为 2）", calls)
	}

	// stale-while-error：查询报错时沿用旧值，库抖动不该把坐席全数拦在门外。
	failing = true
	now = now.Add(menuGrantTTL + time.Second)
	keys, ok, err := grantedMenuKeys(context.Background(), "staff")
	if err == nil {
		t.Error("provider 已改为报错，grantedMenuKeys 却报成功：stale 分支没走到")
	}
	if !ok || len(keys) != 1 {
		t.Errorf("查询失败时应沿用旧读数，实得 ok=%v keys=%d", ok, len(keys))
	}
}

func TestCapabilityGrant_NoProviderFailsClosed(t *testing.T) {
	withProvider(t, nil)
	// 表内路径 + 没有授予查询＝装配缺件，必须判"拦"，不能静默放行。
	// 用表内一条真实 pattern 的语义：这里直接测 grantedMenuKeys 的三值契约。
	_, ok, err := grantedMenuKeys(context.Background(), "staff")
	if ok || err != nil {
		t.Errorf("provider 为 nil 时应返回 (false,nil) 让上层按无授予拦，实得 ok=%v err=%v", ok, err)
	}
}

func TestCapabilityInvalidateDropsEntry(t *testing.T) {
	var calls int
	withProvider(t, func(_ context.Context, _ string) (map[string]struct{}, error) {
		calls++
		return map[string]struct{}{}, nil
	})
	if _, _, err := grantedMenuKeys(context.Background(), "customer_service"); err != nil {
		t.Fatalf("取授予失败: %v", err)
	}
	InvalidateMenuGrants("customer_service")
	if _, _, err := grantedMenuKeys(context.Background(), "customer_service"); err != nil {
		t.Fatalf("撤缓存后取授予失败: %v", err)
	}
	if calls != 2 {
		t.Errorf("InvalidateMenuGrants 没让下一次重新查库（calls=%d，应为 2）⇒ 界面改完授权要等 TTL 才生效", calls)
	}
}

// TestCapabilityGrant_TenantScopedCacheNoBleed 钉住缓存键必须含租户：
// 同一 role code 在两个租户下授予集不同，读租户 B 时绝不能拿到租户 A 的集合。
func TestCapabilityGrant_TenantScopedCacheNoBleed(t *testing.T) {
	var calls int
	withProvider(t, func(ctx context.Context, role string) (map[string]struct{}, error) {
		calls++
		tid, _ := tenant.FromContext(ctx)
		keys := map[string]struct{}{}
		// 只有租户 5 授予了该能力；租户 6 未授予
		if tid == 5 && role == "staff" {
			keys["systemFeatureFlags"] = struct{}{}
		}
		return keys, nil
	})
	t.Cleanup(func() { InvalidateMenuGrants("") })

	ctx5 := tenant.WithTenantID(context.Background(), 5)
	ctx6 := tenant.WithTenantID(context.Background(), 6)

	keys5, ok, err := grantedMenuKeys(ctx5, "staff")
	if err != nil || !ok {
		t.Fatalf("租户 5 取授予失败 ok=%v err=%v", ok, err)
	}
	if _, hit := keys5["systemFeatureFlags"]; !hit {
		t.Fatal("租户 5 应拿到自己的授予")
	}

	keys6, ok, err := grantedMenuKeys(ctx6, "staff")
	if err != nil || !ok {
		t.Fatalf("租户 6 取授予失败 ok=%v err=%v", ok, err)
	}
	if _, hit := keys6["systemFeatureFlags"]; hit {
		t.Fatal("租户 6 读到了租户 5 的授予集合（缓存键缺 tenant_id ⇒ 跨租户授权外溢）")
	}
	if calls != 2 {
		t.Fatalf("两个租户应各查一次库，实际 %d 次（键仍只按 role）", calls)
	}

	// 缓存命中仍按租户各自隔离
	if _, _, err := grantedMenuKeys(ctx5, "staff"); err != nil {
		t.Fatalf("租户 5 二次取授予失败: %v", err)
	}
	if calls != 2 {
		t.Fatalf("TTL 内同租户应命中缓存，实际查库 %d 次", calls)
	}

	// 角色维度的撤销必须覆盖所有租户：两个租户都在下一次重新取数
	InvalidateMenuGrants("staff")
	if _, _, err := grantedMenuKeys(ctx5, "staff"); err != nil {
		t.Fatalf("撤缓存后租户 5 取授予失败: %v", err)
	}
	if _, _, err := grantedMenuKeys(ctx6, "staff"); err != nil {
		t.Fatalf("撤缓存后租户 6 取授予失败: %v", err)
	}
	if calls != 4 {
		t.Fatalf("InvalidateMenuGrants(role) 应吊销所有租户的该角色缓存，实际查库 %d 次（应为 4）", calls)
	}
}

// TestCapabilityMatcherEquivalenceWithRoutePolicy 两处段匹配必须同形。
//
// model 侧自己实现了一份 matchSegments（反向 import 会成环），所以等价性只能靠用例钉。
// 表里刻意不出现 `**`：那是仅超管表独有的尾段通配，能力面规则用了它两处就会分叉。
func TestCapabilityMatcherEquivalenceWithRoutePolicy(t *testing.T) {
	cases := []struct {
		pattern, path string
		want          bool
	}{
		{"/api/glossaries", "/api/glossaries", true},
		{"/api/glossaries", "/api/glossaries/", true}, // 两侧都 Trim 斜杠
		{"/api/glossaries/*", "/api/glossaries/12", true},
		{"/api/glossaries/*", "/api/glossaries", false},     // `*` 只吃恰好一段
		{"/api/glossaries/*", "/api/glossaries/1/2", false}, // 段数不等
		{"/api/a/*/c", "/api/b/c", false},
		{"/api/exact", "/api/other", false},
	}
	for _, c := range cases {
		if got := model.MatchCapabilityPattern(c.pattern, c.path); got != c.want {
			t.Errorf("model.MatchCapabilityPattern(%q,%q)=%v，应为 %v", c.pattern, c.path, got, c.want)
		}
		if got := matchSegments(c.pattern, c.path); got != c.want {
			t.Errorf("middleware.matchSegments(%q,%q)=%v，与 model 侧不同形（两处判据分叉）",
				c.pattern, c.path, got)
		}
	}
}
