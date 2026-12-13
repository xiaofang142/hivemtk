package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

const (
	editionSvcTenantA = uint(93)
	editionSvcTenantB = uint(94)
)

func editionServiceSetup(t *testing.T) (*TenantEditionService, context.Context, context.Context) {
	t.Helper()
	t.Setenv("EDITION", "")
	t.Setenv("VERSION_TYPE", "")
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
		edition.ResetForTest(edition.TypeOpensource)
	})
	db := testutil.NewTestDB(t, &model.TenantEditionSetting{})
	if db == nil {
		t.Fatal("测试库不可达：版本类型服务无法验证")
	}
	svc := NewTenantEditionServiceWithRepo(repository.NewTenantEditionRepositoryWithDB(db))
	ctxA := tenant.WithTenantID(context.Background(), editionSvcTenantA)
	ctxB := tenant.WithTenantID(context.Background(), editionSvcTenantB)
	return svc, ctxA, ctxB
}

func TestTenantEditionService_DefaultsToOpensource(t *testing.T) {
	svc, ctxA, _ := editionServiceSetup(t)

	resolution, err := svc.Resolution(ctxA, editionSvcTenantA)
	if err != nil {
		t.Fatalf("读取默认版本失败: %v", err)
	}
	if resolution.VersionType != edition.TypeOpensource || resolution.Source != TenantEditionSourceDefault {
		t.Fatalf("未设置时应为默认开源版：%+v", resolution)
	}
	if v, explicit := svc.Resolve(ctxA); v != edition.TypeOpensource || explicit {
		t.Fatalf("默认开源版不算显式设置：v=%q explicit=%v", v, explicit)
	}
}

func TestTenantEditionService_EnvFallback(t *testing.T) {
	svc, ctxA, _ := editionServiceSetup(t)
	t.Setenv("EDITION", "custom")

	resolution, err := svc.Resolution(ctxA, editionSvcTenantA)
	if err != nil {
		t.Fatalf("读取环境兜底失败: %v", err)
	}
	if resolution.VersionType != edition.TypeCustom || resolution.Source != TenantEditionSourceEnv {
		t.Fatalf("无租户设置时应采用环境变量：%+v", resolution)
	}
	if v, explicit := svc.Resolve(ctxA); v != edition.TypeCustom || !explicit {
		t.Fatalf("环境变量属显式来源：v=%q explicit=%v", v, explicit)
	}
}

func TestTenantEditionService_SetInvalidatesCacheAndIsolatesTenants(t *testing.T) {
	svc, ctxA, ctxB := editionServiceSetup(t)

	if _, err := svc.Resolution(ctxA, editionSvcTenantA); err != nil {
		t.Fatalf("预热缓存失败: %v", err)
	}
	if err := svc.Set(ctxA, editionSvcTenantA, "custom", 7); err != nil {
		t.Fatalf("设置定制版失败: %v", err)
	}
	resolution, err := svc.Resolution(ctxA, editionSvcTenantA)
	if err != nil || resolution.VersionType != edition.TypeCustom || resolution.Source != TenantEditionSourceTenant {
		t.Fatalf("写入后应立即生效：%+v err=%v", resolution, err)
	}

	other, err := svc.Resolution(ctxB, editionSvcTenantB)
	if err != nil || other.VersionType != edition.TypeOpensource || other.Source != TenantEditionSourceDefault {
		t.Fatalf("租户 B 不得继承租户 A 的设置：%+v err=%v", other, err)
	}
}

func TestTenantEditionService_RejectsUnknownVersion(t *testing.T) {
	svc, ctxA, _ := editionServiceSetup(t)

	if err := svc.Set(ctxA, editionSvcTenantA, "enterprise-plus", 7); !errors.Is(err, ErrTenantEditionInvalid) {
		t.Fatalf("未知版本类型应拒绝：err=%v", err)
	}
	if err := svc.Set(ctxA, 0, edition.TypeCustom, 7); !errors.Is(err, ErrTenantEditionInvalid) {
		t.Fatalf("缺租户应拒绝：err=%v", err)
	}
}

func TestTenantEditionService_ResolveNeedsTenantContext(t *testing.T) {
	svc, _, _ := editionServiceSetup(t)

	if v, explicit := svc.Resolve(context.Background()); v != "" || explicit {
		t.Fatalf("无租户上下文应返回空结论：v=%q explicit=%v", v, explicit)
	}
}

func TestTenantEditionService_DrivesEditionGate(t *testing.T) {
	svc, ctxA, _ := editionServiceSetup(t)
	edition.ResetForTest(edition.TypeOpensource)
	edition.SetTenantResolver(svc.Resolve)
	t.Cleanup(func() {
		edition.ResetTenantResolverForTest()
		edition.ResetForTest(edition.TypeOpensource)
	})

	if edition.AllowsContext(ctxA, edition.FeatureDomesticChannels) {
		t.Fatal("未设置版本类型的租户默认按开源版，不得放行国内渠道")
	}
	if err := svc.Set(ctxA, editionSvcTenantA, edition.TypeCustom, 7); err != nil {
		t.Fatalf("设置定制版失败: %v", err)
	}
	if !edition.AllowsContext(ctxA, edition.FeatureDomesticChannels) {
		t.Fatal("租户设置为定制版后，国内渠道版本门应立即放行")
	}
}

func TestTenantEditionService_GlobalInstanceIsShared(t *testing.T) {
	previous := globalTenantEdition
	t.Cleanup(func() { SetGlobalTenantEdition(previous) })

	svc := NewTenantEditionService()
	SetGlobalTenantEdition(svc)
	if GlobalTenantEdition() != svc {
		t.Fatal("装配后的全局实例必须被控制器与解析器共享，否则写后缓存无法失效")
	}
}

func TestTenantEditionService_CacheExpires(t *testing.T) {
	svc, ctxA, _ := editionServiceSetup(t)
	now := time.Now()
	svc.nowFn = func() time.Time { return now }

	if _, err := svc.Resolution(ctxA, editionSvcTenantA); err != nil {
		t.Fatalf("预热缓存失败: %v", err)
	}
	if err := svc.repo.Upsert(ctxA, editionSvcTenantA, edition.TypeCustom, 7); err != nil {
		t.Fatalf("直接写库失败: %v", err)
	}
	cached, err := svc.Resolution(ctxA, editionSvcTenantA)
	if err != nil || cached.VersionType != edition.TypeOpensource {
		t.Fatalf("TTL 内应读缓存：%+v err=%v", cached, err)
	}
	now = now.Add(tenantEditionCacheTTL + time.Second)
	fresh, err := svc.Resolution(ctxA, editionSvcTenantA)
	if err != nil || fresh.VersionType != edition.TypeCustom {
		t.Fatalf("TTL 过期后应读到新值：%+v err=%v", fresh, err)
	}
}

// TestTenantEditionService_SaveOverridesHeartbeatThenReset 覆盖「本地设置优先于心跳」
// 的完整闭环：保存后压过心跳下发值，重置后回落到心跳值。
func TestTenantEditionService_SaveOverridesHeartbeatThenReset(t *testing.T) {
	previous := edition.Current()
	edition.ResetForTest(edition.TypeCustom) // 模拟心跳已下发 custom
	t.Cleanup(func() { edition.ResetForTest(previous) })

	svc, ctxA, _ := editionServiceSetup(t)

	if _, found, err := svc.Local(ctxA, editionSvcTenantA); err != nil || found {
		t.Fatalf("初始应无本地设置: found=%v err=%v", found, err)
	}
	if err := svc.Save(ctxA, editionSvcTenantA, edition.TypeOpensource, 99); err != nil {
		t.Fatalf("保存失败: %v", err)
	}
	value, found, err := svc.Local(ctxA, editionSvcTenantA)
	if err != nil || !found || value != edition.TypeOpensource {
		t.Fatalf("保存后应读到 opensource: value=%s found=%v err=%v", value, found, err)
	}
	// 关键断言：本地为 opensource 时，即使全局（心跳态）是 custom，
	// 带本地解析器的上下文也必须得到 opensource。
	if got := edition.Current(edition.WithLocalSettingLookup(ctxA, svc.Resolve)); got != edition.TypeOpensource {
		t.Fatalf("本地设置应压过心跳: got %s", got)
	}

	wasLocal, err := svc.Reset(ctxA, editionSvcTenantA)
	if err != nil {
		t.Fatalf("重置失败: %v", err)
	}
	if !wasLocal {
		t.Fatal("重置应报告此前确实存在本地设置")
	}
	if _, found, err := svc.Local(ctxA, editionSvcTenantA); err != nil || found {
		t.Fatalf("重置后应无本地设置: found=%v err=%v", found, err)
	}
	if got := edition.Current(edition.WithLocalSettingLookup(ctxA, svc.Resolve)); got != edition.TypeCustom {
		t.Fatalf("重置后应回落心跳 custom: got %s", got)
	}
}

// TestTenantEditionService_LocalWithoutStore 验证未装配数据库时 Local 明确报错，
// 不静默返回「没有本地设置」——否则运营会误以为可以保存。
func TestTenantEditionService_LocalWithoutStore(t *testing.T) {
	svc := NewTenantEditionServiceWithRepo(repository.NewTenantEditionRepositoryWithDB(nil))
	ctxA := tenant.WithTenantID(context.Background(), editionSvcTenantA)
	if _, _, err := svc.Local(ctxA, editionSvcTenantA); !errors.Is(err, repository.ErrTenantEditionStoreUnavailable) {
		t.Fatalf("未装配存储应报 ErrTenantEditionStoreUnavailable，实际 %v", err)
	}
}
