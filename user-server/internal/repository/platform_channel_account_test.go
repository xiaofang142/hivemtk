package repository

import (
	"context"
	"sync"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/pkg/utils"
)

func TestPlatformChannelAccount_PersistentNamespaceIsolation(t *testing.T) {
	db := testutil.NewTestDB(t, &model.Channel{}, &model.ChannelAccount{}, &model.PlatformChannelAccount{}, &model.QQAccount{}, &model.FeishuAccount{})
	ctx := edition.WithContext(tenant.WithTenantID(context.Background(), 7), edition.TypeCustom)
	for _, row := range []any{
		&model.Channel{ID: 3, TenantID: 7, Code: "qq", Name: "QQ", Enabled: true},
		&model.Channel{ID: 4, TenantID: 7, Code: "feishu", Name: "Feishu", Enabled: true},
		&model.ChannelAccount{ID: 41, TenantID: 7, ChannelID: 3, Name: "same", IdentifyCode: "cid_existing", Status: 1, DataScope: "{}"},
		&model.QQAccount{ID: 41, TenantID: 7, AccountName: "same", AppID: "qq", AppSecret: "test", Status: 1},
		&model.FeishuAccount{ID: 41, TenantID: 7, AccountName: "same", AppID: "feishu", AppSecret: "test", Status: 1},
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
