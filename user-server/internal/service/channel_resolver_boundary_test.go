package service

import (
	"context"
	"errors"
	"strconv"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestChannelAccountResolver_IdentifyCodeEnforcesTenantBoundary(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	db := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.ChannelAccount{})
	group := model.ChannelGroup{TenantID: 0, Code: "sagex", Name: "SageX", Enabled: true}
	if err := db.WithContext(tenant.WithSystemScope(context.Background())).Create(&group).Error; err != nil {
		t.Fatalf("创建渠道分组失败: %v", err)
	}
	seedCtx := edition.WithContext(tenant.WithTenantID(context.Background(), 41), edition.TypeCustom)
	account := &model.ChannelAccount{
		TenantID: 41, GroupCode: "sagex", Name: "scope-regression", Type: "dm",
		IdentifyCode: "cid_scope_regression", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{},
	}
	if err := db.WithContext(seedCtx).Create(account).Error; err != nil {
		t.Fatalf("创建账号失败: %v", err)
	}
	for _, tc := range []struct {
		name     string
		tenantID uint
		system   bool
		conflict bool
	}{
		{name: "unbound"},
		{name: "matching_tenant", tenantID: 41},
		{name: "system_scope_is_narrowed", tenantID: 99, system: true},
		{name: "real_tenant_conflict", tenantID: 99, conflict: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := edition.WithContext(context.Background(), edition.TypeCustom)
			if tc.tenantID != 0 {
				ctx = tenant.WithTenantID(ctx, tc.tenantID)
			}
			if tc.system {
				ctx = tenant.WithSystemScope(ctx)
			}
			resolver := NewChannelAccountResolverWithRepos(
				repository.NewChannelAccountRepositoryWithDB(db),
				repository.NewChannelGroupRepositoryWithDB(db),
			)
			got, err := resolver.ResolveByIdentifyCode(ctx, account.IdentifyCode)
			if tc.conflict {
				if got != nil || !errors.Is(err, ErrChannelIdentityAmbiguous) {
					t.Fatalf("真实租户冲突未拒绝: got=%+v err=%v", got, err)
				}
				return
			}
			if err != nil || got == nil || got.TenantID != 41 || got.AccountID != account.ID || got.GroupCode != "sagex" || got.IdentifyCode != account.IdentifyCode {
				t.Fatalf("合法识别码解析失败: got=%+v err=%v", got, err)
			}
		})
	}
}

func TestChannelAccountResolver_ResolveByAccountRefEnforcesBoundary(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	account := model.ChannelAccount{ID: 10, TenantID: 1, GroupCode: "telegram", IdentifyCode: "cid_boundary", Status: 1}
	for _, tc := range []struct {
		name     string
		tenantID uint
		platform string
		wantErr  bool
	}{
		{name: "matching_code", tenantID: 1, platform: "telegram"},
		{name: "empty_platform", tenantID: 1, platform: ""},
		{name: "wrong_platform", tenantID: 1, platform: "qq", wantErr: true},
		{name: "wrong_tenant", tenantID: 9, platform: "telegram", wantErr: true},
		{name: "missing_tenant", platform: "telegram", wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resolver := NewChannelAccountResolverWithRepos(&memAccountRepo{rows: []model.ChannelAccount{account}}, nil)
			ctx := context.Background()
			if tc.tenantID != 0 {
				ctx = tenant.WithTenantID(ctx, tc.tenantID)
			}
			got, err := resolver.ResolveByAccountRef(ctx, tc.platform, account.IdentifyCode)
			if tc.wantErr {
				if err == nil || got != nil || errors.Is(err, ErrChannelIdentityLegacyUnmatched) {
					t.Fatalf("unsafe identity accepted or treated as legacy: got=%+v err=%v", got, err)
				}
				return
			}
			if err != nil || got == nil || got.AccountID != 10 || got.TenantID != 1 || got.GroupCode != "telegram" {
				t.Fatalf("valid identity rejected: got=%+v err=%v", got, err)
			}
		})
	}
}

func TestChannelAccountResolver_TrustedAndWebhookDoNotIgnoreGroupFailure(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 1)
	account := model.ChannelAccount{ID: 10, TenantID: 1, GroupCode: "telegram", IdentifyCode: "cid_boundary", Status: 1}
	storeErr := errors.New("fixture group store error")
	r := NewChannelAccountResolverWithRepos(&memAccountRepo{rows: []model.ChannelAccount{account}}, nil)
	r.groupRepo = &resolverGroupRepoStub{err: storeErr}
	if got, err := r.ResolveTrusted(ctx, account.IdentifyCode, "telegram", "10"); !errors.Is(err, storeErr) || got != nil {
		t.Errorf("trusted accepted group failure: got=%+v err=%v", got, err)
	}
	if tid, err := r.ResolveTenant(ctx, WebhookChannel("telegram"), account.IdentifyCode); !errors.Is(err, storeErr) || tid != 0 {
		t.Errorf("webhook accepted group failure: tenant=%d err=%v", tid, err)
	}
}

type boundaryAccountRepo struct {
	*memAccountRepo
	byID        *model.ChannelAccount
	overrideID  bool
	unavailable bool
}

func (r *boundaryAccountRepo) Available() bool { return !r.unavailable }

func (r *boundaryAccountRepo) GetByID(ctx context.Context, tid, id uint) (*model.ChannelAccount, error) {
	if r.overrideID {
		return r.byID, nil
	}
	return r.memAccountRepo.GetByID(ctx, tid, id)
}

func (r *boundaryAccountRepo) List(context.Context, repository.ChannelAccountListOptions) ([]model.ChannelAccount, error) {
	return r.rows, nil
}

func TestChannelAccountResolver_BoundaryPreservesHealthyCompatibility(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	account := model.ChannelAccount{ID: 10, TenantID: 9, GroupCode: "telegram", IdentifyCode: "cid_bootstrap", Name: "external-account", Status: 1}
	r := NewChannelAccountResolverWithRepos(&boundaryAccountRepo{memAccountRepo: &memAccountRepo{rows: []model.ChannelAccount{account}}}, nil)
	got, err := r.ResolveTrusted(context.Background(), account.IdentifyCode, "telegram", account.Name)
	if err != nil || got == nil || got.TenantID != 9 || got.AccountID != 10 {
		t.Fatalf("valid unbound bootstrap rejected: got=%+v err=%v", got, err)
	}
	if tid, err := r.ResolveTenant(context.Background(), WebhookChannel("telegram"), account.IdentifyCode); err != nil || tid != 9 {
		t.Fatalf("valid unbound webhook rejected: tenant=%d err=%v", tid, err)
	}
	legacy := NewChannelAccountResolverWithRepos(&legacyMissAccountRepo{}, nil)
	if tid, err := legacy.ResolveTenant(tenant.WithTenantID(context.Background(), 1), WebhookChannel("telegram"), "legacy-name"); err != nil || tid != 1 {
		t.Fatalf("healthy unmatched legacy rejected: tenant=%d err=%v", tid, err)
	}
}

func TestChannelAccountResolver_KnownInvalidIdentityDoesNotBecomeLegacy(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 1)
	for _, account := range []model.ChannelAccount{
		{TenantID: 1, IdentifyCode: "cid_invalid"},
		{ID: 10, IdentifyCode: "cid_invalid"},
		{ID: 10, TenantID: 1, IdentifyCode: "cid_invalid"},
	} {
		r := NewChannelAccountResolverWithRepos(&memAccountRepo{rows: []model.ChannelAccount{account}}, nil)
		if got, err := r.ResolveByAccountRef(ctx, "telegram", account.IdentifyCode); got != nil || !errors.Is(err, ErrChannelIdentityInvalid) {
			t.Errorf("known malformed identity not rejected: got=%+v err=%v", got, err)
		}
		if tid, err := r.ResolveTenant(ctx, WebhookChannel("telegram"), account.IdentifyCode); tid != 0 || !errors.Is(err, ErrChannelIdentityInvalid) {
			t.Errorf("webhook hid malformed identity: tenant=%d err=%v", tid, err)
		}
	}
	r := NewChannelAccountResolverWithRepos(&boundaryAccountRepo{memAccountRepo: &memAccountRepo{}, unavailable: true}, nil)
	if tid, err := r.ResolveTenant(ctx, WebhookChannel("telegram"), "legacy-name"); tid != 0 || !errors.Is(err, repository.ErrChannelStoreUnavailable) {
		t.Fatalf("webhook hid unavailable account store: tenant=%d err=%v", tid, err)
	}
}

func TestChannelAccountResolver_RejectsAccountReadInconsistency(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 1)
	account := model.ChannelAccount{ID: 10, TenantID: 1, GroupCode: "telegram", IdentifyCode: "cid_consistent", Status: 1}
	for _, change := range []func(*model.ChannelAccount){
		func(a *model.ChannelAccount) { a.ID = 11 },
		func(a *model.ChannelAccount) { a.TenantID = 9 },
		func(a *model.ChannelAccount) { a.GroupCode = "other_group" },
	} {
		wrong := account
		change(&wrong)
		repo := &boundaryAccountRepo{memAccountRepo: &memAccountRepo{rows: []model.ChannelAccount{account}}, byID: &wrong, overrideID: true}
		r := NewChannelAccountResolverWithRepos(repo, nil)
		if got, err := r.ResolveTrusted(ctx, account.IdentifyCode, "telegram", "10"); err == nil || got != nil {
			t.Errorf("trusted accepted inconsistent second read: got=%+v err=%v", got, err)
		}
		if got, err := r.ResolveByAccountRef(ctx, "telegram", "10"); err == nil || got != nil {
			t.Errorf("numeric lookup accepted inconsistent row: got=%+v err=%v", got, err)
		}
	}
}

func TestChannelAccountResolver_FullPageCannotProveUniqueName(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 1)
	rows := make([]model.ChannelAccount, 50)
	for i := range rows {
		rows[i] = model.ChannelAccount{ID: uint(i + 1), TenantID: 1, Name: "other"}
	}
	rows[0].Name = "external-account"
	r := NewChannelAccountResolverWithRepos(&namedAccountRepo{rows: rows}, nil)
	if got, err := r.ResolveByAccountRef(ctx, "telegram", "external-account"); got != nil || !errors.Is(err, ErrChannelIdentityUnresolved) {
		t.Fatalf("incomplete page cannot prove unique identity: got=%+v err=%v", got, err)
	}
}

func TestChannelAccountResolver_IdentifyCodeResolvesGlobalGroup(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOff)
	t.Cleanup(func() { tenant.SetMode(previousMode) })

	db := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.ChannelAccount{})
	group := model.ChannelGroup{TenantID: 0, Code: "sagex", Name: "SageX", Enabled: true}
	if err := db.WithContext(tenant.WithSystemScope(context.Background())).Create(&group).Error; err != nil {
		t.Fatalf("创建全局渠道分组失败: %v", err)
	}
	account := &model.ChannelAccount{
		TenantID: 1, GroupCode: "tiktok", Name: "global-preset-account", Type: "dm",
		IdentifyCode: "cid_global_preset_case", Status: 1,
		DataScope: "{}", OwnerUserIDs: model.JSONStrings{},
	}
	customCtx := edition.WithContext(tenant.WithTenantID(context.Background(), 1), edition.TypeCustom)
	if err := db.WithContext(customCtx).Create(account).Error; err != nil {
		t.Fatalf("创建租户账号失败: %v", err)
	}

	resolver := NewChannelAccountResolverWithRepos(
		repository.NewChannelAccountRepositoryWithDB(db),
		repository.NewChannelGroupRepositoryWithDB(db),
	)
	got, err := resolver.ResolveByIdentifyCode(customCtx, account.IdentifyCode)
	if err != nil || got == nil {
		t.Fatalf("全局分组 + 租户账号应可解析，实际 got=%+v err=%v", got, err)
	}
	if got.TenantID != 1 || got.AccountID != account.ID || got.GroupCode != "sagex" || got.IdentifyCode != account.IdentifyCode {
		t.Fatalf("解析结果错误: %+v", got)
	}
}

func TestLeadHistoryScopeGlobalPresetChannel(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOff)
	t.Cleanup(func() { tenant.SetMode(previousMode) })

	db := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.ChannelAccount{})
	group := model.ChannelGroup{TenantID: 0, Code: "sagex", Name: "SageX", Enabled: true}
	if err := db.WithContext(tenant.WithSystemScope(context.Background())).Create(&group).Error; err != nil {
		t.Fatalf("创建渠道分组失败: %v", err)
	}
	account := &model.ChannelAccount{
		TenantID: 1, GroupCode: "tiktok", Name: "lead-scope-account", Type: "dm",
		IdentifyCode: "cid_leadscope_global", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{},
	}
	ctx := tenant.WithTenantID(edition.WithContext(context.Background(), edition.TypeCustom), 1)
	if err := db.WithContext(ctx).Create(account).Error; err != nil {
		t.Fatalf("创建账号失败: %v", err)
	}
	svc := &Service{
		hubRepo: repository.NewMessageHubRepositoryWithDB(db),
		channelResolver: NewChannelAccountResolverWithRepos(
			repository.NewChannelAccountRepositoryWithDB(db),
			repository.NewChannelGroupRepositoryWithDB(db),
		),
	}
	hub := &model.MessageHub{TenantID: 1, GroupCode: "tiktok", AccountID: strconv.FormatUint(uint64(account.ID), 10), SenderID: "buyer-scope", ConversationID: "conv-scope"}
	scope, err := svc.historyScope(ctx, hub)
	if err != nil || scope == nil {
		t.Fatalf("全局分组的线索历史作用域应可解析: scope=%+v err=%v", scope, err)
	}
	if scope.accountID != account.ID || scope.GroupCode != "tiktok" {
		t.Fatalf("作用域错误: %+v", scope)
	}
}
