package ragretrieval

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/pkg/tenant"
)

// readRetrievalSource 读取本包源码，供静态判据使用（相对测试文件定位，不依赖 cwd）。
func readRetrievalSource(t *testing.T, name string) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("无法定位测试源文件")
	}
	b, err := os.ReadFile(filepath.Join(filepath.Dir(file), name))
	if err != nil {
		t.Fatalf("读取 %s 失败：%v", name, err)
	}
	return string(b)
}

// TestRetrievalTenantScopePinnedInSearchPaths F-S072-06 静态判据：
// 三条检索路径（向量/词法/混合）的查询必须经 tenant.ScopeQuery 收口，
// 否则动态用例只在部分路径上绿，其余路径仍是全库扫描。
func TestRetrievalTenantScopePinnedInSearchPaths(t *testing.T) {
	for _, name := range []string{"vector_retriever.go", "lexical_retriever.go", "hybrid_searcher.go"} {
		src := readRetrievalSource(t, name)
		if !strings.Contains(src, "tenant.ScopeQuery(") {
			t.Errorf("%s 未调用 tenant.ScopeQuery：检索查询缺少租户作用域", name)
		}
	}
}

// TestRetrievalTenantTranslationCachePinned F-S072-08 静态判据：
// 键必须含租户前缀与租户 ID 混入的哈希；失效必须按本租户前缀扫描并真删除；
// on 模式无租户绑定必须报错而不是全前缀清库。
func TestRetrievalTenantTranslationCachePinned(t *testing.T) {
	src := readRetrievalSource(t, "translation_cache.go")
	for _, token := range []string{
		"c.tenantPrefix(ctx)",
		"tenant.WriteTenantID(ctx)",
		"tenant.RedisKey(ctx",
		"c.redis.ScanKeys(",
		"c.redis.Delete(",
		"translation cache invalidate: 多租户模式下缺少租户上下文",
	} {
		if !strings.Contains(src, token) {
			t.Errorf("translation_cache.go 缺少 %q", token)
		}
	}
	// buildKey 的不可逆哈希原文必须混入租户 ID；只靠前缀会在 off/on 切换时撞键。
	if !strings.Contains(src, `"|t" + strconv.FormatUint(uint64(tid), 10)`) {
		t.Error("buildKey 未把租户 ID 混入哈希原文，存在跨租户撞键风险")
	}
}

// TestTranslationCacheTenantIsolationAndInvalidation F-S072-08 动态判据：
// 同语言对同问题的缓存不得跨租户命中；失效只清本租户。
func TestTranslationCacheTenantIsolationAndInvalidation(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(tenant.ModeOff) })

	rc := newMockRedisClient()
	c := NewTranslationCache(rc, time.Minute, "test:trans:")
	ctxA := tenant.WithTenantID(context.Background(), 11)
	ctxB := tenant.WithTenantID(context.Background(), 22)

	if err := c.Set(ctxA, "zh", "en", "same question", "kb1", "A-secret"); err != nil {
		t.Fatalf("Set(A): %v", err)
	}
	if got, _ := c.Get(ctxB, "zh", "en", "same question", "kb1"); got != "" {
		t.Fatalf("租户 B 读到租户 A 的回复：%q", got)
	}
	if got, _ := c.Get(ctxA, "zh", "en", "same question", "kb1"); got != "A-secret" {
		t.Fatalf("租户 A 读不到自己的回复：%q", got)
	}

	if err := c.Invalidate(ctxA, "en"); err != nil {
		t.Fatalf("Invalidate(A): %v", err)
	}
	if got, _ := c.Get(ctxA, "zh", "en", "same question", "kb1"); got != "" {
		t.Fatalf("租户 A 的缓存未被失效：%q", got)
	}
	if err := c.Invalidate(context.Background(), ""); err == nil {
		t.Fatal("on 模式无租户绑定的 Invalidate 必须报错")
	}
}
