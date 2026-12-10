package llm

import (
	"context"
	"errors"
	"strings"
	"testing"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/secrets"
)

func resetEmbeddingTenantOverrideSeams(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		SetEmbeddingTenantOverrideProvider(nil)
		SetEmbeddingTenantOverrideWriter(nil)
	})
}

func TestTenantEmbeddingOverrideUnwired(t *testing.T) {
	resetEmbeddingTenantOverrideSeams(t)
	if got := GetTenantEmbeddingOverride(context.Background(), 18); got != nil {
		t.Errorf("未注入读取口应回 nil，got %+v", got)
	}
	if svc, ok := TenantEmbeddingService(context.Background(), 18); ok || svc != nil {
		t.Errorf("未注入时 TenantEmbeddingService 应回 (nil,false)，got (%v,%v)", svc, ok)
	}
	err := SetTenantEmbeddingOverride(context.Background(), &GlobalEmbeddingOverride{Enabled: true}, 18, 1)
	if !errors.Is(err, ErrEmbeddingTenantOverrideUnwired) {
		t.Errorf("未注入写口应回 ErrEmbeddingTenantOverrideUnwired，got %v", err)
	}
}

func TestTenantEmbeddingServiceDisabledIsAbsent(t *testing.T) {
	resetEmbeddingTenantOverrideSeams(t)
	SetEmbeddingTenantOverrideProvider(func(context.Context, uint) string {
		return `{"enabled":false,"base_url":"","api_key":"","model":"","protocol":""}`
	})
	if svc, ok := TenantEmbeddingService(context.Background(), 18); ok || svc != nil {
		t.Errorf("disabled 的 tenant_override 应视为未配置，got (%v,%v)", svc, ok)
	}
	SetEmbeddingTenantOverrideProvider(func(context.Context, uint) string { return "" })
	if svc, ok := TenantEmbeddingService(context.Background(), 18); ok || svc != nil {
		t.Errorf("空串应视为未配置，got (%v,%v)", svc, ok)
	}
}

func TestTenantEmbeddingServiceBuildsGuardedConfigForMerchantTenant(t *testing.T) {
	resetEmbeddingTenantOverrideSeams(t)
	SetEmbeddingTenantOverrideProvider(func(_ context.Context, tenantID uint) string {
		if tenantID != 18 {
			return ""
		}
		return `{"enabled":true,"base_url":"https://merchant.example.com/v1","api_key":"mk-test","model":"bge-m3","protocol":"openai"}`
	})
	svc, ok := TenantEmbeddingService(context.Background(), 18)
	if !ok || svc == nil {
		t.Fatal("enabled 的 tenant_override 应构造出服务")
	}
	cfg := svc.DefaultConfig()
	if cfg == nil {
		t.Fatal("DefaultConfig 回 nil")
	}
	if cfg.BaseURL != "https://merchant.example.com/v1" || cfg.Model != "bge-m3" || cfg.APIKey != "mk-test" {
		t.Errorf("cfg=%+v，期望指向商户自己的端点", cfg)
	}
	if cfg.Dimension != 1024 || cfg.AllowFallback {
		t.Errorf("cfg dimension=%d allowFallback=%v，期望 1024/false", cfg.Dimension, cfg.AllowFallback)
	}
	if !cfg.TenantControlled || cfg.AllowPrivateBaseURL {
		t.Errorf("非默认租户应 TenantControlled=true 且不放行私网，got tc=%v allowPrivate=%v", cfg.TenantControlled, cfg.AllowPrivateBaseURL)
	}
	if cfg.providerPool == nil {
		t.Error("应带账号池")
	}
}

func TestTenantEmbeddingServiceDefaultTenantKeepsPrivateAllowed(t *testing.T) {
	resetEmbeddingTenantOverrideSeams(t)
	SetEmbeddingTenantOverrideProvider(func(context.Context, uint) string {
		return `{"enabled":true,"base_url":"http://127.0.0.1:8208/v1","api_key":"","model":"bge-m3","protocol":"openai"}`
	})
	svc, ok := TenantEmbeddingService(context.Background(), tenant.DefaultTenantID)
	if !ok || svc == nil {
		t.Fatal("默认租户的 tenant_override 应构造出服务")
	}
	cfg := svc.DefaultConfig()
	if cfg.TenantControlled {
		t.Error("默认租户不应标记 TenantControlled（与 llm_providers tenant-1 口径一致）")
	}
	if !cfg.AllowPrivateBaseURL {
		t.Error("默认租户应允许私网基址")
	}
}

func TestTenantEmbeddingOverrideSetThenGetRoundTrip(t *testing.T) {
	resetEmbeddingTenantOverrideSeams(t)

	var stored string
	var gotTenant, gotActor uint
	SetEmbeddingTenantOverrideProvider(func(context.Context, uint) string { return stored })
	SetEmbeddingTenantOverrideWriter(func(_ context.Context, tenantID uint, raw string, actorID uint) error {
		stored, gotTenant, gotActor = raw, tenantID, actorID
		return nil
	})

	const plainKey = "mk-round-trip"
	in := &GlobalEmbeddingOverride{Enabled: true, BaseURL: "https://merchant.example.com/v1", APIKey: plainKey, Model: "bge-m3", Protocol: "openai"}
	if err := SetTenantEmbeddingOverride(context.Background(), in, 18, 4242); err != nil {
		t.Fatalf("Set 失败: %v", err)
	}
	if gotTenant != 18 || gotActor != 4242 {
		t.Errorf("写口收到 tenant=%d actor=%d，期望 18/4242", gotTenant, gotActor)
	}
	if secrets.Ready() && strings.Contains(stored, plainKey) {
		t.Errorf("落库串里出现明文 api_key")
	}
	got := GetTenantEmbeddingOverride(context.Background(), 18)
	if got == nil || !got.Enabled || got.Model != "bge-m3" || got.APIKey != plainKey {
		t.Errorf("回读 = %+v，期望原样还原（含解密后的 key）", got)
	}
}
