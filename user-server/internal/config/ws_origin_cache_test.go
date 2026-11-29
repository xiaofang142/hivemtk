package config

import (
	"sync"
	"testing"
)

// F-S001-01 回归：WebSocket 握手会并发调用 GetAllowedWSOrigins，显式重载
// 与首次加载不能与读者竞争共享 slice；返回值必须是副本，调用方改写不能
// 污染缓存。
func TestGetAllowedWSOrigins_CacheIsConcurrencySafeAndCopied(t *testing.T) {
	t.Setenv("ALLOWED_WS_ORIGINS", "")
	allowedWSOriginsMu.Lock()
	allowedWSOriginsCache = []string{"https://cached.example"}
	allowedWSOriginsLoaded = true
	allowedWSOriginsMu.Unlock()
	t.Cleanup(func() {
		allowedWSOriginsMu.Lock()
		allowedWSOriginsCache = nil
		allowedWSOriginsLoaded = false
		allowedWSOriginsMu.Unlock()
	})

	got := GetAllowedWSOrigins()
	if len(got) != 1 || got[0] != "https://cached.example" {
		t.Fatalf("cache hit = %v, want [https://cached.example]", got)
	}
	got[0] = "https://mutated.example"

	again := GetAllowedWSOrigins()
	if len(again) != 1 || again[0] != "https://cached.example" {
		t.Fatalf("caller mutation leaked into cache: %v", again)
	}

	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				_ = GetAllowedWSOrigins()
				if i%4 == 0 {
					ReloadAllowedWSOrigins()
				}
			}
		}(i)
	}
	wg.Wait()
}
