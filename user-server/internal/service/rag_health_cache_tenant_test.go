package service

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/pkg/tenant"
)

func TestRagHealthCacheTenant(t *testing.T) {
	ctx21 := tenant.WithTenantID(context.Background(), 21)
	ctx22 := tenant.WithTenantID(context.Background(), 22)
	ctx23 := tenant.WithTenantID(context.Background(), 23)

	k21 := ragHealthCacheKey(ctx21, time.Hour)
	k22 := ragHealthCacheKey(ctx22, time.Hour)
	k21OtherWindow := ragHealthCacheKey(ctx21, 2*time.Hour)
	if k21 == k22 {
		t.Fatalf("cache key must differ by tenant: %q", k21)
	}
	if k21 == k21OtherWindow {
		t.Fatalf("cache key must differ by window: %q", k21)
	}
	if got := ragHealthCacheKey(ctx21, time.Hour); got != k21 {
		t.Fatalf("cache key must be stable: got %q, want %q", got, k21)
	}

	svc := &RagHealthService{cache: map[string]ragHealthCacheEntry{
		k21: {report: &RagHealthReport{Score: 91, Grade: RagHealthGradeA}, at: time.Now()},
		k22: {report: &RagHealthReport{Score: 55, Grade: RagHealthGradeC}, at: time.Now()},
	}}

	r21, err := svc.GetHealthCached(ctx21, time.Hour)
	if err != nil {
		t.Fatalf("tenant 21 cache hit failed: %v", err)
	}
	if r21.Score != 91 {
		t.Fatalf("tenant 21 got score %d, want its own cached 91", r21.Score)
	}
	if r21 == svc.cache[k21].report {
		t.Error("cache hit must return a copy, not the stored pointer")
	}

	r22, err := svc.GetHealthCached(ctx22, time.Hour)
	if err != nil {
		t.Fatalf("tenant 22 cache hit failed: %v", err)
	}
	if r22.Score != 55 {
		t.Fatalf("tenant 22 got score %d, want its own cached 55", r22.Score)
	}

	if _, err := svc.GetHealthCached(ctx23, time.Hour); err == nil {
		t.Error("tenant 23 must not hit tenant 21/22 cache entry")
	}
	if _, err := svc.GetHealthCached(ctx21, 2*time.Hour); err == nil {
		t.Error("different window must not hit the 1h cache entry")
	}

	bare := &RagHealthService{}
	_, _ = bare.GetHealthCached(ctx21, time.Hour)
	if bare.cache == nil {
		t.Error("GetHealthCached must lazily initialize a nil cache map")
	}
}

func TestRagHealthCacheTenant_Static(t *testing.T) {
	src, err := os.ReadFile("rag_health.go")
	if err != nil {
		t.Fatalf("read rag_health.go: %v", err)
	}
	body := func(src string, startMarker string) string {
		start := strings.Index(src, startMarker)
		if start < 0 {
			return ""
		}
		rest := src[start:]
		end := strings.Index(rest, "\n}\n")
		if end < 0 {
			return rest
		}
		return rest[:end]
	}

	keyFn := body(string(src), "func ragHealthCacheKey(")
	if !strings.Contains(keyFn, "tenantScopeID(ctx)") {
		t.Error("ragHealthCacheKey must derive tenant from ctx via tenantScopeID")
	}
	if !strings.Contains(keyFn, "window") {
		t.Error("ragHealthCacheKey must include the window")
	}

	getCached := body(string(src), "func (s *RagHealthService) GetHealthCached(")
	if !strings.Contains(getCached, "ragHealthCacheKey(ctx, window)") {
		t.Error("GetHealthCached must use the tenant+window scoped key")
	}
	if !strings.Contains(getCached, "s.cache[key]") {
		t.Error("GetHealthCached must write into the per-key cache map")
	}
	if strings.Contains(string(src), "s.cached") || strings.Contains(string(src), "cachedAt") {
		t.Error("single global cache fields s.cached/cachedAt must not remain")
	}
	if !strings.Contains(string(src), "map[string]ragHealthCacheEntry") {
		t.Error("RagHealthService must hold a per-key cache map")
	}
}
