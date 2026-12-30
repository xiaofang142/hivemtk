package repository

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/geo/model"
	hivemodel "hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestGeoAccessRepositoryHasExplicitAccess(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	database := testutil.NewTestDB(t, &model.GeoConfig{}, &hivemodel.TenantModule{})
	repo := NewGeoAccessRepositoryWithDB(database)

	ctx := func(id uint) context.Context {
		return tenant.WithTenantID(context.Background(), id)
	}

	if ok, err := repo.HasExplicitAccess(ctx(901)); err != nil || ok {
		t.Fatalf("no config or module should deny access: ok=%v err=%v", ok, err)
	}

	gift := &hivemodel.TenantModule{
		ModuleKey: hivemodel.ModuleGEO,
		Status:    hivemodel.TenantModuleActive,
		Source:    hivemodel.TenantModuleSourceGift,
	}
	if err := database.WithContext(ctx(901)).Create(gift).Error; err != nil {
		t.Fatalf("create gift module: %v", err)
	}
	if ok, err := repo.HasExplicitAccess(ctx(901)); err != nil || ok {
		t.Fatalf("gift module should not grant explicit access: ok=%v err=%v", ok, err)
	}

	if err := database.WithContext(ctx(901)).Model(&hivemodel.TenantModule{}).
		Where("module_key = ?", hivemodel.ModuleGEO).
		Update("source", hivemodel.TenantModuleSourcePurchase).Error; err != nil {
		t.Fatalf("update module source: %v", err)
	}
	if ok, err := repo.HasExplicitAccess(ctx(901)); err != nil || !ok {
		t.Fatalf("purchase module should grant access: ok=%v err=%v", ok, err)
	}
	if ok, err := repo.HasExplicitAccess(ctx(902)); err != nil || ok {
		t.Fatalf("tenant 901 purchase must not grant tenant 902: ok=%v err=%v", ok, err)
	}

	expired := time.Now().Add(-time.Hour)
	expiredModule := &hivemodel.TenantModule{
		ModuleKey: hivemodel.ModuleGEO,
		Status:    hivemodel.TenantModuleActive,
		Source:    hivemodel.TenantModuleSourcePurchase,
		ExpiresAt: &expired,
	}
	if err := database.WithContext(ctx(903)).Create(expiredModule).Error; err != nil {
		t.Fatalf("create expired module: %v", err)
	}
	if ok, err := repo.HasExplicitAccess(ctx(903)); err != nil || ok {
		t.Fatalf("expired module should deny access: ok=%v err=%v", ok, err)
	}

	for _, tc := range []struct {
		tenantID uint
		source   string
		status   string
		want     bool
	}{
		{tenantID: 905, source: hivemodel.TenantModuleSourceManual, status: hivemodel.TenantModuleActive, want: true},
		{tenantID: 906, source: hivemodel.TenantModuleSourceDependency, status: hivemodel.TenantModuleActive, want: true},
		{tenantID: 907, source: hivemodel.TenantModuleSourcePurchase, status: hivemodel.TenantModuleDisabled, want: false},
	} {
		module := &hivemodel.TenantModule{
			ModuleKey: hivemodel.ModuleGEO,
			Status:    tc.status,
			Source:    tc.source,
		}
		if err := database.WithContext(ctx(tc.tenantID)).Create(module).Error; err != nil {
			t.Fatalf("create module for tenant %d: %v", tc.tenantID, err)
		}
		if ok, err := repo.HasExplicitAccess(ctx(tc.tenantID)); err != nil || ok != tc.want {
			t.Fatalf("tenant %d source=%s status=%s: ok=%v want=%v err=%v", tc.tenantID, tc.source, tc.status, ok, tc.want, err)
		}
	}

	config := &model.GeoConfig{TenantID: 904, BrandName: "tenant-904"}
	if err := database.WithContext(ctx(904)).Create(config).Error; err != nil {
		t.Fatalf("create geo config: %v", err)
	}
	if ok, err := repo.HasExplicitAccess(ctx(904)); err != nil || !ok {
		t.Fatalf("geo config should grant access: ok=%v err=%v", ok, err)
	}
	if ok, err := repo.HasExplicitAccess(ctx(902)); err != nil || ok {
		t.Fatalf("tenant 904 config must not grant tenant 902: ok=%v err=%v", ok, err)
	}
}
