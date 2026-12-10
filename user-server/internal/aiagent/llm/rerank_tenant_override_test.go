package llm

import (
	"context"
	"errors"
	"strings"
	"testing"

	"hivemtk-user/internal/secrets"
)

func resetRerankTenantOverrideSeams(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		SetRerankTenantOverrideProvider(nil)
		SetRerankTenantOverrideWriter(nil)
	})
}

func TestTenantRerankOverrideUnwired(t *testing.T) {
	resetRerankTenantOverrideSeams(t)
	if got := GetTenantRerankOverride(context.Background(), 18); got != nil {
		t.Errorf("未注入读取口应回 nil，got %+v", got)
	}
	err := SetTenantRerankOverride(context.Background(), &GlobalRerankOverride{Enabled: true}, 18, 1)
	if !errors.Is(err, ErrRerankTenantOverrideUnwired) {
		t.Errorf("未注入写口应回 ErrRerankTenantOverrideUnwired，got %v", err)
	}
}

func TestTenantRerankOverrideSetThenGetRoundTrip(t *testing.T) {
	resetRerankTenantOverrideSeams(t)

	var stored string
	var gotTenant, gotActor uint
	SetRerankTenantOverrideProvider(func(context.Context, uint) string { return stored })
	SetRerankTenantOverrideWriter(func(_ context.Context, tenantID uint, raw string, actorID uint) error {
		stored, gotTenant, gotActor = raw, tenantID, actorID
		return nil
	})

	const plainKey = "rk-round-trip"
	in := &GlobalRerankOverride{Enabled: true, BaseURL: "https://merchant.example.com/v1", APIKey: plainKey, Model: "bge-reranker-v2-m3", Protocol: "openai"}
	if err := SetTenantRerankOverride(context.Background(), in, 18, 777); err != nil {
		t.Fatalf("Set 失败: %v", err)
	}
	if gotTenant != 18 || gotActor != 777 {
		t.Errorf("写口收到 tenant=%d actor=%d，期望 18/777", gotTenant, gotActor)
	}
	if secrets.Ready() && strings.Contains(stored, plainKey) {
		t.Errorf("落库串里出现明文 api_key")
	}
	got := GetTenantRerankOverride(context.Background(), 18)
	if got == nil || !got.Enabled || got.Model != "bge-reranker-v2-m3" || got.APIKey != plainKey {
		t.Errorf("回读 = %+v，期望原样还原（含解密后的 key）", got)
	}
}
