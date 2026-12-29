package sop

import (
	"context"
	"testing"
	"time"
)

type stubParams struct{}

func (stubParams) GetInt(context.Context, string, string, int) int { return 9 }
func (stubParams) GetDuration(context.Context, string, string, time.Duration) time.Duration {
	return 2 * time.Second
}

func TestDepsSettersAndHelpers(t *testing.T) {
	paramMu.RLock()
	origParam := paramGetter
	paramMu.RUnlock()
	workerGateMu.RLock()
	origWorker := workerAllowed
	workerGateMu.RUnlock()
	assetMu.RLock()
	origProvider := assetProvider
	origLoader := assetDataLoader
	assetMu.RUnlock()
	t.Cleanup(func() {
		SetParamGetter(origParam)
		workerGateMu.Lock()
		workerAllowed = origWorker
		workerGateMu.Unlock()
		assetMu.Lock()
		assetProvider = origProvider
		assetDataLoader = origLoader
		assetMu.Unlock()
	})

	SetParamGetter(stubParams{})
	if globalParams().GetInt(context.Background(), "g", "k", 7) != 9 {
		t.Fatalf("GetInt")
	}
	if globalParams().GetDuration(context.Background(), "g", "k", time.Second) != 2*time.Second {
		t.Fatalf("GetDuration")
	}
	SetWorkerAllowed(func(context.Context, string) bool { return false })
	if allowWorker(context.Background(), "x") {
		t.Fatalf("worker should be disallowed")
	}
	SetAssetProvider(func() AssetProvider { return nil })
	if getAssetProvider() != nil {
		t.Fatalf("expected nil provider")
	}
	SetAssetDataLoader(func(context.Context, string, string) ([]byte, bool) { return []byte(`{"a":1}`), true })
	b, ok := loadAssetFromDB(context.Background(), "sop", "id")
	if !ok || string(b) != `{"a":1}` {
		t.Fatalf("unexpected asset loader result: %v %s", ok, string(b))
	}
	m := toJSONMap(map[string]any{"k": "v"})
	if m["k"] != "v" {
		t.Fatalf("toJSONMap failed")
	}
}
