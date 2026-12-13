package edition

import (
	"context"
	"testing"
)

func resetEditionResolution(t *testing.T) {
	t.Helper()
	ResetTenantResolverForTest()
	ResetForTest(TypeOpensource)
	t.Cleanup(func() {
		ResetTenantResolverForTest()
		ResetForTest(TypeOpensource)
	})
}

func TestCanonicalType(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want string
		ok   bool
	}{
		{in: "opensource", want: TypeOpensource, ok: true},
		{in: " OPENSOURCE ", want: TypeOpensource, ok: true},
		{in: "community", want: TypeOpensource, ok: true},
		{in: "开源版", want: TypeOpensource, ok: true},
		{in: "custom", want: TypeCustom, ok: true},
		{in: "Enterprise", want: TypeCustom, ok: true},
		{in: "定制版", want: TypeCustom, ok: true},
		{in: "", ok: false},
		{in: "bogus", ok: false},
	} {
		got, ok := CanonicalType(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("CanonicalType(%q) = (%q,%v)，期望 (%q,%v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestCurrentContextPrefersContextOverrideThenTenantResolver(t *testing.T) {
	resetEditionResolution(t)
	SetTenantResolver(func(context.Context) (string, bool) { return TypeCustom, true })

	if got := CurrentContext(context.Background()); got != TypeCustom {
		t.Fatalf("租户解析器应生效：got=%q", got)
	}
	override := WithContext(context.Background(), TypeOpensource)
	if got := CurrentContext(override); got != TypeOpensource {
		t.Fatalf("context 覆盖应优先于租户解析器：got=%q", got)
	}
	if AllowsContext(override, FeatureDomesticChannels) {
		t.Fatal("context 覆盖为开源版时不得放行国内渠道")
	}

	SetTenantResolver(nil)
	if got := CurrentContext(context.Background()); got != TypeOpensource {
		t.Fatalf("清除解析器后应回落进程默认值：got=%q", got)
	}
}

func TestTenantResolverEmptyFallsBackToProcessDefault(t *testing.T) {
	resetEditionResolution(t)
	SetTenantResolver(func(context.Context) (string, bool) { return "", false })

	if got := CurrentContext(context.Background()); got != TypeOpensource {
		t.Fatalf("解析器无结论时应回落进程默认值：got=%q", got)
	}
	if AllowsContext(context.Background(), FeatureDomesticChannels) {
		t.Fatal("默认开源版不得放行国内渠道")
	}
}

func TestConfirmedContext(t *testing.T) {
	resetEditionResolution(t)
	ResetUnconfirmedForTest()
	SetTenantResolver(func(context.Context) (string, bool) { return "", false })
	if ConfirmedContext(context.Background()) {
		t.Fatal("无租户设置且无环境变量时不应视为已确认")
	}

	SetTenantResolver(func(context.Context) (string, bool) { return TypeOpensource, true })
	if !ConfirmedContext(context.Background()) {
		t.Fatal("租户显式设置为开源版应视为已确认")
	}

	SetTenantResolver(func(context.Context) (string, bool) { return TypeCustom, true })
	if !ConfirmedContext(context.Background()) || !AllowsContext(context.Background(), FeatureDomesticChannels) {
		t.Fatal("租户显式设置为定制版应放行国内渠道")
	}
}

// TestEffective_LocalSettingOverridesHeartbeat 验证优先级：
// context 覆盖 > 本地设置 > 平台心跳 > 默认值。
func TestEffective_LocalSettingOverridesHeartbeat(t *testing.T) {
	prev := Current()
	ResetForTest(TypeCustom) // 模拟平台心跳已下发 custom
	t.Cleanup(func() {
		ResetLocalSettingResolverForTest()
		ResetForTest(prev)
	})

	ctx := context.Background()
	if v, src := Effective(ctx); v != TypeCustom || src != SourceHeartbeat {
		t.Fatalf("无本地设置应取心跳 custom/heartbeat，实际 %s/%s", v, src)
	}

	// 本地设为 opensource，应压过心跳
	SetLocalSettingResolver(func(context.Context) (string, bool) { return TypeOpensource, true })
	if v, src := Effective(ctx); v != TypeOpensource || src != SourceLocal {
		t.Fatalf("本地设置应压过心跳，实际 %s/%s", v, src)
	}
	if got := Current(ctx); got != TypeOpensource {
		t.Fatalf("Current 也应取本地设置，实际 %s", got)
	}

	// context 覆盖优先级最高
	if v, _ := Effective(WithContext(ctx, TypeCustom)); v != TypeCustom {
		t.Fatalf("context 覆盖应最高，实际 %s", v)
	}
}

// TestEffective_UnconfirmedFallsBackToDefault 验证心跳未确认时来源为 default，
// 调用方据此区分「暂时没问到平台」与「确定是开源版」。
func TestEffective_UnconfirmedFallsBackToDefault(t *testing.T) {
	prev := Current()
	ResetUnconfirmedForTest()
	t.Cleanup(func() { ResetForTest(prev) })

	if _, src := Effective(context.Background()); src != SourceDefault {
		t.Fatalf("未确认时应为 default，实际 %s", src)
	}
}

// TestLocalSetting_NoResolverReturnsFalse 验证未装配解析器时返回 false，
// 不静默当成「开源版」——否则重置语义会失效。
func TestLocalSetting_NoResolverReturnsFalse(t *testing.T) {
	ResetLocalSettingResolverForTest()
	if _, ok := LocalSetting(context.Background()); ok {
		t.Fatal("未装配解析器时 LocalSetting 应返回 false")
	}
}
