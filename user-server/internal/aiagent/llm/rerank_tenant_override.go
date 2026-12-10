package llm

import (
	"context"
	"encoding/json"
	"errors"

	"hivemtk-user/internal/pkg/utils/logger"
)

var (
	rerankTenantOverrideProvider func(ctx context.Context, tenantID uint) string
	rerankTenantOverrideWriter   func(ctx context.Context, tenantID uint, raw string, actorID uint) error
)

var ErrRerankTenantOverrideUnwired = errors.New("rerank 商户配置: 参数中心写口未注入（装配缺失），本次未保存")

func SetRerankTenantOverrideProvider(fn func(ctx context.Context, tenantID uint) string) {
	rerankTenantOverrideProvider = fn
}

func SetRerankTenantOverrideWriter(fn func(ctx context.Context, tenantID uint, raw string, actorID uint) error) {
	rerankTenantOverrideWriter = fn
}

func GetTenantRerankOverride(ctx context.Context, tenantID uint) *GlobalRerankOverride {
	p := rerankTenantOverrideProvider
	if p == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	raw := p(ctx, tenantID)
	if raw == "" {
		return nil
	}
	var out GlobalRerankOverride
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		logger.Warnf("[rerank] 参数中心 rerank.tenant_override 解析失败 tenant=%d: %v", tenantID, err)
		return nil
	}
	out.APIKey = decryptAPIKeyForUse(out.APIKey)
	for i := range out.Accounts {
		out.Accounts[i].APIKey = decryptAPIKeyForUse(out.Accounts[i].APIKey)
	}
	return &out
}

func SetTenantRerankOverride(ctx context.Context, o *GlobalRerankOverride, tenantID, actorID uint) error {
	if o == nil {
		return nil
	}
	w := rerankTenantOverrideWriter
	if w == nil {
		return ErrRerankTenantOverrideUnwired
	}
	if ctx == nil {
		ctx = context.Background()
	}
	stored := *o
	if stored.APIKey != "" {
		stored.APIKey = encryptAPIKeyForStorage(stored.APIKey)
	}
	for i := range stored.Accounts {
		if stored.Accounts[i].APIKey != "" {
			stored.Accounts[i].APIKey = encryptAPIKeyForStorage(stored.Accounts[i].APIKey)
		}
	}
	blob, err := json.Marshal(stored)
	if err != nil {
		return err
	}
	return w(ctx, tenantID, string(blob), actorID)
}
