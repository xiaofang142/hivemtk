package repository

import (
	"context"
	"errors"
	"sync"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/pkg/utils"
)

func TestPlatformChannelAccount_PersistentNamespaceIsolation(t *testing.T) {
	db := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.ChannelAccount{}, &model.PlatformChannelAccount{}, &model.AdapterAccount{})
	ctx := edition.WithContext(tenant.WithTenantID(context.Background(), 7), edition.TypeCustom)
	for _, row := range []any{
		&model.ChannelAccount{ID: 41, TenantID: 7, Name: "same", IdentifyCode: "cid_existing", Status: 1, DataScope: "{}"},
		&model.AdapterAccount{GroupCode: "sagex", ID: 41, TenantID: 7, AccountName: "same", AppID: "qq", AppSecret: "test", Status: 1},
		&model.AdapterAccount{GroupCode: "feishu", ID: 41, TenantID: 7, AccountName: "same", AppID: "feishu", AppSecret: "test", Status: 1},
	} {
		if err := db.WithContext(ctx).Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	repo := NewPlatformChannelAccountRepositoryWithDB(db)
	qq, err := repo.Resolve(ctx, "qq", "41")
	if err != nil {
		t.Fatal(err)
	}
	feishu, err := repo.Resolve(ctx, "feishu", "41")
	if err != nil {
		t.Fatal(err)
	}
	if qq.ID == 41 || feishu.ID == 41 || qq.ID == feishu.ID {
		t.Fatalf("namespace collision: %d %d", qq.ID, feishu.ID)
	}
	if qq.GroupReplyEnabled || qq.PrivateReplyEnabled || qq.GroupLeadEnabled || qq.PrivateLeadEnabled || qq.GroupLeadMessageThreshold != 20 || qq.PrivateLeadMessageThreshold != 2 {
		t.Fatalf("unsafe defaults: %+v", qq)
	}
	again, err := NewPlatformChannelAccountRepositoryWithDB(db).Resolve(ctx, "qq", "41")
	if err != nil || again.ID != qq.ID {
		t.Fatalf("mapping not durable: %+v %v", again, err)
	}
	if _, err := repo.Resolve(tenant.WithTenantID(ctx, 8), "qq", "41"); err == nil {
		t.Fatal("foreign tenant accepted")
	}
	if _, err := repo.Resolve(ctx, "qq", "999"); err == nil {
		t.Fatal("unverified account accepted")
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		utils.SafeGo(ctx, "platform-account-mapping-test", func(context.Context) {
			defer wg.Done()
			a, e := repo.Resolve(ctx, "qq", "41")
			if e != nil || a == nil || a.ID != qq.ID {
				t.Errorf("concurrent mapping: %v", e)
			}
		})
	}
	wg.Wait()
}

func TestPlatformChannelAccount_ResolveHonorsTenantGroupDisable(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.ChannelAccount{}, &model.PlatformChannelAccount{}, &model.AdapterAccount{}, &model.SystemConfigKV{})
	t.Cleanup(func() {
		_ = database.WithContext(tenant.WithSystemScope(context.Background())).
			Where("key LIKE ?", "channel_group_enabled:%").Delete(&model.SystemConfigKV{}).Error
	})
	ctx7 := edition.WithContext(tenant.WithTenantID(context.Background(), 7), edition.TypeCustom)
	ctx8 := edition.WithContext(tenant.WithTenantID(context.Background(), 8), edition.TypeCustom)
	group := model.ChannelGroup{TenantID: 0, Code: "sagex", Name: "SageX", Enabled: true}
	if err := database.WithContext(tenant.WithSystemScope(context.Background())).Create(&group).Error; err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []struct {
		tenantID uint
		account  uint
	}{
		{tenantID: 7, account: 41},
		{tenantID: 8, account: 42},
	} {
		if err := database.WithContext(tenant.WithTenantID(context.Background(), scenario.tenantID)).
			Create(&model.AdapterAccount{GroupCode: "sagex", ID: scenario.account, TenantID: scenario.tenantID, AccountName: "same", AppID: "qq", AppSecret: "test", Status: 1}).Error; err != nil {
			t.Fatal(err)
		}
	}
	state := NewChannelGroupStateRepositoryWithDB(database)
	if err := state.Set(ctx7, 7, "sagex", "0"); err != nil {
		t.Fatal(err)
	}
	repo := NewPlatformChannelAccountRepositoryWithDB(database)
	if _, err := repo.Resolve(ctx7, "qq", "41"); !errors.Is(err, ErrChannelAccountChannelUnavailable) {
		t.Fatalf("tenant 7 disabled group resolve err=%v", err)
	}
	if account, err := repo.Resolve(ctx8, "qq", "42"); err != nil || account == nil || account.TenantID != 8 {
		t.Fatalf("tenant 8 resolve account=%+v err=%v", account, err)
	}
}

func TestPlatformChannelAccount_SynchronizeHealsDanglingMapping(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.ChannelAccount{}, &model.PlatformChannelAccount{}, &model.AdapterAccount{})
	ctx := edition.WithContext(tenant.WithTenantID(context.Background(), 7), edition.TypeCustom)
	if err := database.WithContext(ctx).Create(&model.AdapterAccount{GroupCode: "sagex", ID: 41, TenantID: 7, AccountName: "same", AppID: "qq", AppSecret: "test", Status: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Create(&model.PlatformChannelAccount{TenantID: 7, GroupCode: "sagex", PlatformAccountID: 41, ChannelAccountID: 999}).Error; err != nil {
		t.Fatal(err)
	}
	repo := NewPlatformChannelAccountRepositoryWithDB(database)
	if err := repo.Synchronize(ctx); err != nil {
		t.Fatal(err)
	}
	var mapping model.PlatformChannelAccount
	if err := database.WithContext(ctx).Where("tenant_id = ? AND group_code = ? AND platform_account_id = ?", 7, "sagex", 41).Take(&mapping).Error; err != nil {
		t.Fatal(err)
	}
	if mapping.ChannelAccountID == 999 || mapping.ChannelAccountID == 0 {
		t.Fatalf("悬空映射未自愈: %+v", mapping)
	}
	var account model.ChannelAccount
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ? AND group_code = ?", 7, mapping.ChannelAccountID, "sagex").Take(&account).Error; err != nil {
		t.Fatal(err)
	}
}
