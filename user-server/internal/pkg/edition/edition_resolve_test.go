package edition

import (
	"context"
	"testing"
)

func restoreEdition(t *testing.T) {
	t.Helper()
	previous := Current()
	previousConfirmed := Confirmed()
	t.Cleanup(func() {
		ResetForTest(previous)
		if !previousConfirmed {
			ResetUnconfirmedForTest()
		}
		ResetLocalSettingResolverForTest()
	})
}

func fixedLocal(value string) LocalSettingResolver {
	return func(context.Context) (string, bool) { return value, true }
}

func TestCanonical(t *testing.T) {
	for _, tc := range []struct {
		in    string
		want  string
		valid bool
	}{
		{in: "opensource", want: TypeOpensource, valid: true},
		{in: "  OpenSource ", want: TypeOpensource, valid: true},
		{in: "community", want: TypeOpensource, valid: true},
		{in: "开源版", want: TypeOpensource, valid: true},
		{in: "custom", want: TypeCustom, valid: true},
		{in: "ENTERPRISE", want: TypeCustom, valid: true},
		{in: "定制版", want: TypeCustom, valid: true},
		{in: "", valid: false},
		{in: "saas", valid: false},
	} {
		got, ok := Canonical(tc.in)
		if ok != tc.valid || got != tc.want {
			t.Errorf("Canonical(%q) = (%q,%v), want (%q,%v)", tc.in, got, ok, tc.want, tc.valid)
		}
	}
}

func TestCurrentContextPriority(t *testing.T) {
	restoreEdition(t)
	SetCurrent(TypeOpensource)
	ctx := context.Background()

	if got := CurrentContext(ctx); got != TypeOpensource {
		t.Fatalf("heartbeat default = %s, want opensource", got)
	}

	SetLocalSettingResolver(fixedLocal(TypeCustom))
	if got := CurrentContext(ctx); got != TypeCustom {
		t.Fatalf("process local setting = %s, want custom", got)
	}

	ctx = WithLocalSettingLookup(ctx, fixedLocal(TypeOpensource))
	if got := CurrentContext(ctx); got != TypeOpensource {
		t.Fatalf("context local setting = %s, want opensource", got)
	}

	ctx = WithContext(ctx, TypeCustom)
	if got := CurrentContext(ctx); got != TypeCustom {
		t.Fatalf("explicit override = %s, want custom", got)
	}
}

func TestLocalSettingEmptyIsAbsent(t *testing.T) {
	restoreEdition(t)
	ctx := WithLocalSettingLookup(context.Background(), fixedLocal(""))
	if v, ok := LocalSetting(ctx); ok {
		t.Fatalf("empty lookup must be absent, got %q", v)
	}
}

func TestEffectiveSource(t *testing.T) {
	restoreEdition(t)

	ResetUnconfirmedForTest()
	if v, source := Effective(context.Background()); v != TypeOpensource || source != SourceDefault {
		t.Fatalf("unconfirmed = (%s,%s), want (opensource,default)", v, source)
	}

	SetCurrent(TypeCustom)
	if v, source := Effective(context.Background()); v != TypeCustom || source != SourceHeartbeat {
		t.Fatalf("heartbeat = (%s,%s), want (custom,heartbeat)", v, source)
	}

	ctx := WithLocalSettingLookup(context.Background(), fixedLocal(TypeOpensource))
	if v, source := Effective(ctx); v != TypeOpensource || source != SourceLocal {
		t.Fatalf("local = (%s,%s), want (opensource,local)", v, source)
	}
}

func TestConfirmedContext(t *testing.T) {
	restoreEdition(t)
	ResetUnconfirmedForTest()
	if ConfirmedContext(context.Background()) {
		t.Fatal("unconfirmed global must not be confirmed")
	}
	ctx := WithLocalSettingLookup(context.Background(), fixedLocal(TypeOpensource))
	if !ConfirmedContext(ctx) {
		t.Fatal("local setting must count as confirmed")
	}
	if !ConfirmedContext(WithContext(context.Background(), TypeCustom)) {
		t.Fatal("explicit override must count as confirmed")
	}
}
