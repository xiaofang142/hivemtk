package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/capregistry"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

type fakeBridgeAccountLookup struct {
	acc *model.ChannelAccount
	err error
}

func (f fakeBridgeAccountLookup) GetByID(context.Context, uint, uint) (*model.ChannelAccount, error) {
	return f.acc, f.err
}

type fakeBridgeChannelLookup struct {
	ch  *model.Channel
	err error
}

func (f fakeBridgeChannelLookup) GetByID(context.Context, uint, uint) (*model.Channel, error) {
	return f.ch, f.err
}

type fakeBridgeGlobalChannelLookup struct {
	fakeBridgeChannelLookup
	global      *model.Channel
	globalErr   error
	globalCalls int
	context     context.Context
	channelID   uint
}

func (f *fakeBridgeGlobalChannelLookup) GetGlobalByID(ctx context.Context, id uint) (*model.Channel, error) {
	f.globalCalls++
	f.context = ctx
	f.channelID = id
	return f.global, f.globalErr
}

func TestBridgeAccountOutboundAuthorizer(t *testing.T) {
	defaultAccounts := fakeBridgeAccountLookup{acc: &model.ChannelAccount{ID: 12, GroupCode: "sagex", Status: 1}}
	defaultChannels := fakeBridgeChannelLookup{ch: &model.Channel{ID: 22, Code: string(model.ChannelTypeDouyin)}}

	prev := bridgeChannels
	bridgeChannels = map[string]struct{}{"douyin": {}, "xiaohongshu": {}, "telegram": {}}
	t.Cleanup(func() { bridgeChannels = prev })

	tests := []struct {
		name      string
		ctx       context.Context
		channel   string
		accountID string
		accounts  *fakeBridgeAccountLookup
		channels  *fakeBridgeChannelLookup
		want      string
	}{
		{name: "启用账号放行", ctx: tenant.WithTenantID(context.Background(), 18), channel: "douyin", accountID: "12"},
		{name: "无租户拒绝", ctx: context.Background(), channel: "douyin", accountID: "12", want: "tenant_scope_invalid"},
		{name: "系统作用域拒绝", ctx: tenant.WithSystemScope(tenant.WithTenantID(context.Background(), 18)), channel: "douyin", accountID: "12", want: "tenant_scope_invalid"},
		{name: "空账号拒绝", ctx: tenant.WithTenantID(context.Background(), 18), channel: "douyin", accountID: "", want: "capability_mapping_missing"},
		{name: "外部账号ID拒绝", ctx: tenant.WithTenantID(context.Background(), 18), channel: "douyin", accountID: "MS4wLjABAAAA", want: "capability_mapping_missing"},
		{name: "账号不存在拒绝", ctx: tenant.WithTenantID(context.Background(), 18), channel: "douyin", accountID: "12", accounts: &fakeBridgeAccountLookup{}, want: "capability_mapping_missing"},
		{name: "停用账号拒绝", ctx: tenant.WithTenantID(context.Background(), 18), channel: "douyin", accountID: "12", accounts: &fakeBridgeAccountLookup{acc: &model.ChannelAccount{ID: 12, GroupCode: "sagex", Status: 0}}, want: "account_disabled"},
		{name: "渠道不匹配拒绝", ctx: tenant.WithTenantID(context.Background(), 18), channel: "telegram", accountID: "12", want: "account_channel_mismatch"},
		{name: "未知渠道拒绝", ctx: tenant.WithTenantID(context.Background(), 18), channel: "unknown", accountID: "12", want: "unknown_capability"},
		{name: "账号仓储错误拒绝", ctx: tenant.WithTenantID(context.Background(), 18), channel: "douyin", accountID: "12", accounts: &fakeBridgeAccountLookup{err: errors.New("db down")}, want: "capability_storage_unavailable"},
		{name: "渠道仓储错误不影响分组授权", ctx: tenant.WithTenantID(context.Background(), 18), channel: "douyin", accountID: "12", channels: &fakeBridgeChannelLookup{err: errors.New("db down")}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			accts, chans := defaultAccounts, defaultChannels
			if tc.accounts != nil {
				accts = *tc.accounts
			}
			if tc.channels != nil {
				chans = *tc.channels
			}
			err := newBridgeAccountOutboundAuthorizer(accts, chans)(tc.ctx, tc.channel, tc.accountID, "text", time.Now().UTC())
			if tc.want == "" {
				if err != nil {
					t.Fatalf("应放行，实际: %v", err)
				}
				return
			}
			var denied *capregistry.SubmissionDeniedError
			if !errors.As(err, &denied) || denied.ReasonCode != tc.want {
				t.Fatalf("want %s, got %v", tc.want, err)
			}
		})
	}
}

func TestBridgeAccountOutboundAuthorizerUsesCanonicalGroupCode(t *testing.T) {
	previousChannels := bridgeChannels
	bridgeChannels = map[string]struct{}{"douyin": {}, "xiaohongshu": {}, "sagex": {}, "telegram": {}}
	t.Cleanup(func() { bridgeChannels = previousChannels })
	ctx := tenant.WithTenantID(context.Background(), 18)
	accounts := fakeBridgeAccountLookup{acc: &model.ChannelAccount{ID: 12, GroupCode: "sagex", Status: 1}}
	for _, tc := range []struct {
		channel string
		want    string
	}{
		{channel: "douyin"},
		{channel: "xiaohongshu"},
		{channel: "sagex"},
		{channel: "telegram", want: "account_channel_mismatch"},
	} {
		err := newBridgeAccountOutboundAuthorizer(accounts, &fakeBridgeChannelLookup{err: errors.New("channel lookup must not be used")})(ctx, tc.channel, "12", "text", time.Now().UTC())
		if tc.want == "" {
			if err != nil {
				t.Fatalf("channel=%s should pass by canonical group: %v", tc.channel, err)
			}
			continue
		}
		var denied *capregistry.SubmissionDeniedError
		if !errors.As(err, &denied) || denied.ReasonCode != tc.want {
			t.Fatalf("channel=%s want %s, got %v", tc.channel, tc.want, err)
		}
	}
}
