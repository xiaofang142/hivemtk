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
	defaultAccounts := fakeBridgeAccountLookup{acc: &model.ChannelAccount{ID: 12, ChannelID: 22, Status: 1}}
	defaultChannels := fakeBridgeChannelLookup{ch: &model.Channel{ID: 22, Code: string(model.ChannelTypeDouyin)}}

	prev := bridgeChannels
	bridgeChannels = map[string]struct{}{"douyin": {}, "xiaohongshu": {}}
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
		{name: "停用账号拒绝", ctx: tenant.WithTenantID(context.Background(), 18), channel: "douyin", accountID: "12", accounts: &fakeBridgeAccountLookup{acc: &model.ChannelAccount{ID: 12, ChannelID: 22, Status: 0}}, want: "account_disabled"},
		{name: "渠道不匹配拒绝", ctx: tenant.WithTenantID(context.Background(), 18), channel: "xiaohongshu", accountID: "12", want: "account_channel_mismatch"},
		{name: "未知渠道拒绝", ctx: tenant.WithTenantID(context.Background(), 18), channel: "unknown", accountID: "12", want: "unknown_capability"},
		{name: "账号仓储错误拒绝", ctx: tenant.WithTenantID(context.Background(), 18), channel: "douyin", accountID: "12", accounts: &fakeBridgeAccountLookup{err: errors.New("db down")}, want: "capability_storage_unavailable"},
		{name: "渠道仓储错误拒绝", ctx: tenant.WithTenantID(context.Background(), 18), channel: "douyin", accountID: "12", channels: &fakeBridgeChannelLookup{err: errors.New("db down")}, want: "capability_storage_unavailable"},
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

func TestBridgeAccountOutboundAuthorizerGlobalChannel(t *testing.T) {
	previousChannels := bridgeChannels
	bridgeChannels = map[string]struct{}{"douyin": {}, "xiaohongshu": {}}
	t.Cleanup(func() { bridgeChannels = previousChannels })
	ctx := tenant.WithTenantID(context.Background(), 18)
	accounts := fakeBridgeAccountLookup{acc: &model.ChannelAccount{ID: 12, ChannelID: 22, Status: 1}}
	tests := []struct {
		name     string
		channels fakeBridgeGlobalChannelLookup
		calls    int
		want     string
	}{
		{name: "全局预设渠道放行", channels: fakeBridgeGlobalChannelLookup{global: &model.Channel{ID: 22, Code: "douyin"}}, calls: 1},
		{name: "租户渠道优先", channels: fakeBridgeGlobalChannelLookup{fakeBridgeChannelLookup: fakeBridgeChannelLookup{ch: &model.Channel{ID: 22, TenantID: 18, Code: "douyin"}}, globalErr: errors.New("must not read global")}},
		{name: "租户查询失败不降级", channels: fakeBridgeGlobalChannelLookup{fakeBridgeChannelLookup: fakeBridgeChannelLookup{err: errors.New("db down")}}, want: "capability_storage_unavailable"},
		{name: "全局查询失败拒绝", channels: fakeBridgeGlobalChannelLookup{globalErr: errors.New("db down")}, calls: 1, want: "capability_storage_unavailable"},
		{name: "全局渠道不存在拒绝", calls: 1, want: "account_channel_mismatch"},
		{name: "全局渠道编码不符拒绝", channels: fakeBridgeGlobalChannelLookup{global: &model.Channel{ID: 22, Code: "xiaohongshu"}}, calls: 1, want: "account_channel_mismatch"},
		{name: "全局查询返回其他租户拒绝", channels: fakeBridgeGlobalChannelLookup{global: &model.Channel{ID: 22, TenantID: 19, Code: "douyin"}}, calls: 1, want: "account_channel_mismatch"},
		{name: "全局查询返回其他渠道ID拒绝", channels: fakeBridgeGlobalChannelLookup{global: &model.Channel{ID: 23, Code: "douyin"}}, calls: 1, want: "account_channel_mismatch"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			channels := tc.channels
			err := newBridgeAccountOutboundAuthorizer(accounts, &channels)(ctx, "douyin", "12", "text", time.Now().UTC())
			if tc.want == "" {
				if err != nil {
					t.Fatalf("应放行，实际: %v", err)
				}
			} else {
				var denied *capregistry.SubmissionDeniedError
				if !errors.As(err, &denied) || denied.ReasonCode != tc.want {
					t.Fatalf("want %s, got %v", tc.want, err)
				}
			}
			if channels.globalCalls != tc.calls {
				t.Fatalf("全局查询次数=%d，期望=%d", channels.globalCalls, tc.calls)
			}
			if tc.calls > 0 {
				id, ok := tenant.FromContext(channels.context)
				if !ok || id != 18 || tenant.IsSystemScope(channels.context) || channels.channelID != 22 {
					t.Fatal("全局查询改变了原租户上下文或账号绑定渠道ID")
				}
			}
		})
	}
}
