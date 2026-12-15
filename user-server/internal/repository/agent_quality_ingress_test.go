package repository

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestInboundQualityAccountUsesUnambiguousChannelReferences(t *testing.T) {
	ctx := tenant.OnlyTenant(context.Background(), 7)
	database := testutil.NewTestDB(t, &model.Channel{}, &model.ChannelAccount{}).WithContext(ctx)
	rows := []any{
		&model.Channel{ID: 8, TenantID: 7, Code: "qq", Name: "QQ", Enabled: true},
		&model.ChannelAccount{ID: 92, TenantID: 7, ChannelID: 8, Name: "91", IdentifyCode: "source-92", DataScope: "{}", Status: 1},
		&model.ChannelAccount{ID: 93, TenantID: 7, ChannelID: 8, Name: "Display", IdentifyCode: "source-93", DataScope: "{}", Status: 1},
		&model.ChannelAccount{ID: 94, TenantID: 7, ChannelID: 8, Name: "display", IdentifyCode: "source-94", DataScope: "{}", Status: 1},
		&model.ChannelAccount{ID: 95, TenantID: 7, ChannelID: 8, Name: "Unique", IdentifyCode: "source-95", DataScope: "{}", Status: 1},
		&model.ChannelAccount{ID: 96, TenantID: 7, ChannelID: 8, Name: "0", IdentifyCode: "source-96", DataScope: "{}", Status: 1},
		&model.ChannelAccount{ID: 97, TenantID: 7, ChannelID: 8, Name: "999999999999999999999999999999", IdentifyCode: "source-97", DataScope: "{}", Status: 1},
	}
	for _, row := range rows {
		if err := database.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}

	for _, tc := range []struct {
		name      string
		ref       string
		wantID    uint
		wantEmpty bool
	}{
		{name: "numeric reference does not fall back to name", ref: "91", wantEmpty: true},
		{name: "zero is not a numeric account reference or name", ref: "0", wantEmpty: true},
		{name: "overflow is not a numeric account reference or name", ref: "999999999999999999999999999999", wantEmpty: true},
		{name: "numeric reference resolves exact id", ref: "92", wantID: 92},
		{name: "ambiguous display name is rejected", ref: "DISPLAY", wantEmpty: true},
		{name: "display name is case insensitive", ref: "UNIQUE", wantID: 95},
		{name: "identify code has priority", ref: "source-92", wantID: 92},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hub := &model.MessageHub{TenantID: 7, Platform: "qq", AccountID: tc.ref, Extra: model.JSONMap{"account_namespace": "channel"}}
			account, err := inboundQualityAccount(database, hub)
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantEmpty {
				if account != nil {
					t.Fatalf("未唯一解析的账号被接受: %+v", account)
				}
				return
			}
			if account == nil || account.ID != tc.wantID {
				t.Fatalf("账号解析为 %+v，期望 %d", account, tc.wantID)
			}
		})
	}
}

func TestInboundQualityAccountGlobalChannelIsolation(t *testing.T) {
	ctx := tenant.OnlyTenant(context.Background(), 7)
	database := testutil.NewTestDB(t, &model.Channel{}, &model.ChannelAccount{}, &model.PlatformChannelAccount{}, &model.AgentQualityPolicy{}).WithContext(ctx)
	previous := tenant.CurrentMode()
	t.Cleanup(func() { tenant.SetMode(previous) })
	tenant.SetMode(tenant.ModeOn)
	seed := database.WithContext(tenant.WithSystemScope(ctx))
	for _, row := range []any{
		&model.Channel{ID: 8, TenantID: 7, Code: "qq", Name: "QQ", Enabled: true},
		&model.Channel{ID: 9, TenantID: 9, Code: "other", Name: "other", Type: "qq", Enabled: true},
		&model.ChannelAccount{ID: 91, TenantID: 7, ChannelID: 8, IdentifyCode: "source-91", DataScope: "{}", Status: 1},
		&model.ChannelAccount{ID: 92, TenantID: 9, ChannelID: 8, IdentifyCode: "source-92", DataScope: "{}", Status: 1},
		&model.ChannelAccount{ID: 93, TenantID: 7, ChannelID: 9, IdentifyCode: "source-93", DataScope: "{}", Status: 1},
		&model.ChannelAccount{ID: 94, TenantID: 7, ChannelID: 8, IdentifyCode: "source-94", DataScope: "{}", Status: 1},
		&model.PlatformChannelAccount{TenantID: 7, Platform: "qq", PlatformAccountID: 41, ChannelAccountID: 91},
		&model.PlatformChannelAccount{TenantID: 9, Platform: "qq", PlatformAccountID: 42, ChannelAccountID: 94},
		&model.PlatformChannelAccount{TenantID: 7, Platform: "qq", PlatformAccountID: 43, ChannelAccountID: 92},
	} {
		if err := seed.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := seed.Model(&model.Channel{}).Where("id = ?", 8).Update("tenant_id", ChannelGlobalTenantID).Error; err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []struct {
		name, namespace, ref string
		wantID               uint
	}{
		{"global_channel", "channel", "source-91", 91},
		{"global_mapped_platform", "platform", "41", 91},
		{"foreign_account", "channel", "source-92", 0},
		{"foreign_channel", "channel", "source-93", 0},
		{"foreign_mapping", "platform", "42", 0},
		{"foreign_mapping_target", "platform", "43", 0},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			hub := &model.MessageHub{TenantID: 7, Platform: "qq", AccountID: scenario.ref, Extra: model.JSONMap{"account_namespace": scenario.namespace}}
			account, err := inboundQualityAccount(database, hub)
			if err != nil || scenario.wantID == 0 && account != nil || scenario.wantID != 0 && (account == nil || account.ID != scenario.wantID || account.TenantID != 7) {
				t.Fatalf("期望租户 7 的账号 %d，实际 %+v，错误 %v", scenario.wantID, account, err)
			}
		})
	}
	policies := NewAgentQualityPolicyRepository(database)
	scope, err := policies.Get(ctx, 91, "reply")
	if err != nil || scope.Channel.ID != 8 || scope.Channel.TenantID != ChannelGlobalTenantID || scope.Account.TenantID != 7 {
		t.Fatalf("全局渠道未正确解析，渠道 %+v，错误 %v", scope.Channel, err)
	}
	for _, accountID := range []uint{92, 93} {
		if _, err := policies.Get(ctx, accountID, "reply"); !errors.Is(err, ErrAgentQualityAccount) {
			t.Fatalf("账号 %d 应因跨租户被拒绝，实际错误 %v", accountID, err)
		}
	}
}
