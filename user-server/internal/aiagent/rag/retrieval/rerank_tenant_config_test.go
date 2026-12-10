package ragretrieval

import (
	"context"
	"testing"

	llmpkg "hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/pkg/tenant"
)

func resetRerankTenantSeams(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		llmpkg.SetRerankTenantOverrideProvider(nil)
		llmpkg.SetRerankTenantOverrideWriter(nil)
	})
}

func TestTenantRerankConfigAbsentOrDisabledIsNil(t *testing.T) {
	resetRerankTenantSeams(t)
	if cfg := TenantRerankConfig(context.Background(), 18); cfg != nil {
		t.Errorf("未注入应回 nil，got %+v", cfg)
	}
	llmpkg.SetRerankTenantOverrideProvider(func(context.Context, uint) string {
		return `{"enabled":false,"base_url":"","api_key":"","model":"","protocol":""}`
	})
	if cfg := TenantRerankConfig(context.Background(), 18); cfg != nil {
		t.Errorf("disabled 应回 nil，got %+v", cfg)
	}
}

func TestTenantRerankConfigMerchantTenantGuarded(t *testing.T) {
	resetRerankTenantSeams(t)
	llmpkg.SetRerankTenantOverrideProvider(func(_ context.Context, tenantID uint) string {
		if tenantID != 18 {
			return ""
		}
		return `{"enabled":true,"base_url":"https://merchant.example.com/v1","api_key":"rk-test","model":"bge-reranker-v2-m3","protocol":"openai"}`
	})
	cfg := TenantRerankConfig(context.Background(), 18)
	if cfg == nil {
		t.Fatal("enabled 应回配置")
	}
	if !cfg.Enabled || cfg.Model != "bge-reranker-v2-m3" || cfg.APIKey != "rk-test" {
		t.Errorf("cfg=%+v，期望指向商户自己的 rerank", cfg)
	}
	if !cfg.TenantControlled || cfg.AllowPrivateBaseURL {
		t.Errorf("非默认租户应 TenantControlled=true 且不放行私网，got tc=%v allowPrivate=%v", cfg.TenantControlled, cfg.AllowPrivateBaseURL)
	}
	if cfg.Timeout != 30 || cfg.MaxRetries != 2 {
		t.Errorf("timeout=%d retries=%d，期望 30/2", cfg.Timeout, cfg.MaxRetries)
	}
}

func TestTenantRerankConfigDefaultTenantPrivateAllowed(t *testing.T) {
	resetRerankTenantSeams(t)
	llmpkg.SetRerankTenantOverrideProvider(func(context.Context, uint) string {
		return `{"enabled":true,"base_url":"http://127.0.0.1:8209/v1","api_key":"","model":"bge-reranker-v2-m3","protocol":"openai"}`
	})
	cfg := TenantRerankConfig(context.Background(), tenant.DefaultTenantID)
	if cfg == nil {
		t.Fatal("enabled 应回配置")
	}
	if cfg.TenantControlled {
		t.Error("默认租户不应标记 TenantControlled")
	}
	if !cfg.AllowPrivateBaseURL {
		t.Error("默认租户应允许私网基址")
	}
}
