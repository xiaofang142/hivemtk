package service

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"hivemtk-user/internal/geo/model"
	"hivemtk-user/internal/geo/repository"
	"hivemtk-user/internal/pkg/tenant"
)

// readSourceLevelSrc 读取源码做静态契约断言；读不到直接失败，不让判据被静默跳过。
func readSourceLevelSrc(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(rel)
	if err != nil {
		t.Fatalf("读取源码 %s 失败（静态判据不可跳过）: %v", rel, err)
	}
	return string(b)
}

// TestDecisionAnalyticsSourceLevel_StaticContract 钉住「映射随请求传递、不写进程全局」这条契约：
// - GetCrawlerStats 必须把本次 levelMap 显式传给 StatsByDomain；
// - 不得再出现 SetDomainSourceLevel 全局 setter 或 domainSourceLevelOverride 包级变量。
func TestDecisionAnalyticsSourceLevel_StaticContract(t *testing.T) {
	analytics := readSourceLevelSrc(t, "decision_analytics.go")
	if !strings.Contains(analytics, "StatsByDomain(ctx, 30, levelMap)") {
		t.Error("GetCrawlerStats 必须把本次请求的 levelMap 显式传给 StatsByDomain(ctx, 30, levelMap)")
	}
	if strings.Contains(analytics, "repository.SetDomainSourceLevel(") {
		t.Error("decision_analytics.go 不得调用 repository.SetDomainSourceLevel(...)（等级映射不得写进程级全局）")
	}

	visit := readSourceLevelSrc(t, filepath.Join("..", "repository", "crawler_visit.go"))
	if strings.Contains(visit, "func SetDomainSourceLevel(") {
		t.Error("crawler_visit.go 不得再定义全局 setter SetDomainSourceLevel")
	}
	if strings.Contains(visit, "domainSourceLevelOverride") {
		t.Error("crawler_visit.go 不得再使用包级 domainSourceLevelOverride")
	}
}

// captureLevelRepo 记录每次 StatsByDomain 收到的等级映射；按值拷贝以排除别名误判。
type captureLevelRepo struct {
	stubCrawlerRepo
	seen []map[string]string
}

func (r *captureLevelRepo) StatsByDomain(_ context.Context, _ int, levels map[string]string) ([]repository.DomainStatRow, error) {
	var copied map[string]string
	if levels != nil {
		copied = make(map[string]string, len(levels))
		for k, v := range levels {
			copied[k] = v
		}
	}
	r.seen = append(r.seen, copied)
	return nil, nil
}

// TestDecisionAnalyticsSourceLevel_PerTenantLevelMapNotLeaked A/B 两租户交替调 GetCrawlerStats：
// 字典走包级缓存命中（不碰 DB），A 的 rival.com=C 不得残留到 B，B 的空字典也不得清空第二次 A。
func TestDecisionAnalyticsSourceLevel_PerTenantLevelMapNotLeaked(t *testing.T) {
	ctxA := tenant.WithTenantID(context.Background(), 910081)
	ctxB := tenant.WithTenantID(context.Background(), 910082)

	cacheKeys := []string{}
	storeDict := func(ctx context.Context, category, key, value string) {
		ck := dictCacheKey(ctx, category, key)
		dictCache.Store(ck, value)
		cacheKeys = append(cacheKeys, ck)
	}
	t.Cleanup(func() {
		for _, ck := range cacheKeys {
			dictCache.Delete(ck)
		}
	})

	// A 有等级字典，B 空字典（DictJSON 解出空 map → levelMap=nil）；
	// UA 字典同样命中空表，activeCrawlerUAs 回内置默认，全程不读库。
	storeDict(ctxA, model.DictCategorySourceLevels, "map", `{"rival.com":"C"}`)
	storeDict(ctxB, model.DictCategorySourceLevels, "map", `{}`)
	storeDict(ctxA, model.DictCategoryCrawlerUAs, "list", `[]`)
	storeDict(ctxB, model.DictCategoryCrawlerUAs, "list", `[]`)

	repo := &captureLevelRepo{}
	svc := &GeoDecisionAnalyticsService{crawler: repo}
	for i, ctx := range []context.Context{ctxA, ctxB, ctxA} {
		if _, err := svc.GetCrawlerStats(ctx); err != nil {
			t.Fatalf("第 %d 次 GetCrawlerStats 失败: %v", i+1, err)
		}
	}

	if len(repo.seen) != 3 {
		t.Fatalf("StatsByDomain 应被调用 3 次，实际 %d 次", len(repo.seen))
	}
	wantA := map[string]string{"rival.com": "C"}
	if !reflect.DeepEqual(repo.seen[0], wantA) {
		t.Errorf("第 1 次（A 租户）levelMap = %#v，期望 %#v", repo.seen[0], wantA)
	}
	if repo.seen[1] != nil {
		t.Errorf("第 2 次（B 租户）levelMap 应为 nil（空字典→nil），实际 %#v；A 的等级映射串台了", repo.seen[1])
	}
	if !reflect.DeepEqual(repo.seen[2], wantA) {
		t.Errorf("第 3 次（A 租户）levelMap = %#v，期望 %#v；B 的空字典不应残留", repo.seen[2], wantA)
	}
}
