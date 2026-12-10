package ragretrieval

import (
	"context"
	"strings"

	llmpkg "hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/aiagent/providerpool"
	"hivemtk-user/internal/pkg/tenant"
)

func TenantRerankConfig(ctx context.Context, tenantID uint) *RerankConfig {
	if ctx == nil {
		ctx = context.Background()
	}
	o := llmpkg.GetTenantRerankOverride(ctx, tenantID)
	if o == nil || !o.Enabled {
		return nil
	}
	accounts := o.NormalizeAccounts()
	if len(accounts) == 0 {
		return nil
	}
	pool := providerpool.New(accounts, providerpool.NewGlobalLimiter(), "rerank")
	acc, _, err := pool.Acquire(ctx)
	if err != nil {
		return nil
	}
	tenantControlled := tenantID != tenant.DefaultTenantID
	cfg := &RerankConfig{
		APIKey:              acc.APIKey,
		BaseURL:             strings.TrimSpace(acc.BaseURL),
		Model:               strings.TrimSpace(acc.Model),
		Enabled:             true,
		Timeout:             30,
		MaxRetries:          2,
		Protocol:            strings.ToLower(strings.TrimSpace(acc.Protocol)),
		TenantControlled:    tenantControlled,
		AllowPrivateBaseURL: !tenantControlled,
	}
	NormalizeRerankConfig(cfg, false)
	return cfg
}
