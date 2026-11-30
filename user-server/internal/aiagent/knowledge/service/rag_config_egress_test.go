package service

// F-S069-02 残留 / T-P0-0013 回归：KB 写口的 provider 基址校验。
//
// rag_products.llm_base_url / emb_base_url / rerank_base_url 由租户 admin 可写，
// 落库前必须是 http/https 公网目标；环回/私网/链路本地/元数据/CGNAT/0.0.0.0
// 与 userinfo/fragment/反斜杠一律 400（这里在 service 层直接断言错误）。

import (
	"context"
	"strings"
	"testing"

	"hivemtk-user/internal/aiagent/knowledge/model"
)

func TestCreateRagProduct_RejectsPrivateTenantBaseURLs(t *testing.T) {
	cases := []struct {
		name  string
		apply func(*model.RagProduct)
	}{
		{"llm loopback", func(p *model.RagProduct) {
			p.LLMProviderConfig.BaseURL = "http://127.0.0.1:8207/v1"
		}},
		{"llm rfc1918", func(p *model.RagProduct) {
			p.LLMProviderConfig.BaseURL = "https://10.0.0.5/v1"
		}},
		{"emb loopback", func(p *model.RagProduct) {
			p.EmbeddingProviderConfig.BaseURL = "http://127.0.0.1:8208/v1"
		}},
		{"emb metadata", func(p *model.RagProduct) {
			p.EmbeddingProviderConfig.BaseURL = "http://169.254.169.254/latest/meta-data"
		}},
		{"rerank link-local", func(p *model.RagProduct) {
			p.RerankProviderConfig.BaseURL = "http://169.254.10.20:8209/v1"
		}},
		{"emb cgnat", func(p *model.RagProduct) {
			p.EmbeddingProviderConfig.BaseURL = "https://100.64.0.1/v1"
		}},
		{"emb userinfo", func(p *model.RagProduct) {
			p.EmbeddingProviderConfig.BaseURL = "https://user:pass@api.example.com/v1"
		}},
		{"emb fragment", func(p *model.RagProduct) {
			p.EmbeddingProviderConfig.BaseURL = "https://api.example.com/v1#@127.0.0.1"
		}},
		{"emb backslash", func(p *model.RagProduct) {
			p.EmbeddingProviderConfig.BaseURL = "https://127.0.0.1\\@api.example.com/v1"
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := NewRagConfigService(nil, nil, nil, nil)
			req := &model.RagProduct{Name: "tenant-kb", Category: "test"}
			tc.apply(req)
			_, err := svc.CreateRagProduct(context.Background(), req)
			if err == nil {
				t.Fatal("私网/畸形 base_url 必须被拒绝")
			}
			if !strings.Contains(err.Error(), "出站安全校验") {
				t.Fatalf("错误应指出出站安全校验，实际: %v", err)
			}
		})
	}
}

func TestUpdateRagProduct_RejectsPrivateTenantBaseURL(t *testing.T) {
	svc := NewRagConfigService(nil, nil, nil, nil)
	req := &model.RagProduct{
		ID:   "kb-1",
		Name: "tenant-kb",
		EmbeddingProviderConfig: model.EmbeddingProviderConfig{
			BaseURL: "http://127.0.0.1:8208/v1",
		},
	}
	err := svc.UpdateRagProduct(context.Background(), req)
	if err == nil {
		t.Fatal("更新口也必须拒绝私网 emb_base_url")
	}
	if !strings.Contains(err.Error(), "出站安全校验") {
		t.Fatalf("错误应指出出站安全校验，实际: %v", err)
	}
}

// 空值=沿用平台默认（本地栈/参数中心），公网 URL 放行；只有非空值才校验。
func TestValidateTenantProviderBaseURLs_AllowsEmptyAndPublic(t *testing.T) {
	empty := &model.RagProduct{}
	if err := validateTenantProviderBaseURLs(empty); err != nil {
		t.Fatalf("空基址应放行（沿用平台默认）: %v", err)
	}
	public := &model.RagProduct{}
	public.LLMProviderConfig.BaseURL = "https://8.8.8.8/v1"
	public.EmbeddingProviderConfig.BaseURL = "https://8.8.8.8/v1"
	public.RerankProviderConfig.BaseURL = "https://8.8.8.8/v1"
	if err := validateTenantProviderBaseURLs(public); err != nil {
		t.Fatalf("公网字面量应放行: %v", err)
	}
}
