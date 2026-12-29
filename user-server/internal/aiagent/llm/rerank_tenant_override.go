package llm

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"hivemtk-user/internal/pkg/utils/logger"
)

var (
	rerankTenantOverrideProvider      func(ctx context.Context, tenantID uint) string
	rerankTenantOverrideWriter        func(ctx context.Context, tenantID uint, raw string, actorID uint) error
	rerankTenantOverrideGuardedWriter func(ctx context.Context, tenantID uint, raw string, actorID uint, expectedVersion string) error
)

var ErrRerankTenantOverrideUnwired = errors.New("rerank 商户配置: 参数中心写口未注入（装配缺失），本次未保存")

func SetRerankTenantOverrideProvider(fn func(ctx context.Context, tenantID uint) string) {
	rerankTenantOverrideProvider = fn
}

func SetRerankTenantOverrideWriter(fn func(ctx context.Context, tenantID uint, raw string, actorID uint) error) {
	rerankTenantOverrideWriter = fn
}

func SetRerankTenantOverrideGuardedWriter(fn func(ctx context.Context, tenantID uint, raw string, actorID uint, expectedVersion string) error) {
	rerankTenantOverrideGuardedWriter = fn
}

func GetTenantRerankOverride(ctx context.Context, tenantID uint) *GlobalRerankOverride {
	p := rerankTenantOverrideProvider
	if p == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	out, err := ParseTenantRerankOverride(p(ctx, tenantID))
	if err != nil {
		logger.Warnf("[rerank] 参数中心 rerank.tenant_override 解析失败 tenant=%d: %v", tenantID, err)
		return nil
	}
	return out
}

func ParseTenantRerankOverride(raw string) (*GlobalRerankOverride, error) {
	if raw == "" {
		return nil, nil
	}
	var out GlobalRerankOverride
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, err
	}
	out.APIKey = decryptAPIKeyForUse(out.APIKey)
	for i := range out.Accounts {
		out.Accounts[i].APIKey = decryptAPIKeyForUse(out.Accounts[i].APIKey)
	}
	return &out, nil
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
	blob, err := marshalTenantRerankOverride(o)
	if err != nil {
		return err
	}
	return w(ctx, tenantID, string(blob), actorID)
}

func SetTenantRerankOverrideIfVersion(ctx context.Context, o *GlobalRerankOverride, tenantID, actorID uint, expectedVersion string) error {
	if o == nil {
		return nil
	}
	if rerankTenantOverrideGuardedWriter == nil {
		return ErrRerankTenantOverrideUnwired
	}
	blob, err := marshalTenantRerankOverride(o)
	if err != nil {
		return err
	}
	return rerankTenantOverrideGuardedWriter(ctx, tenantID, string(blob), actorID, expectedVersion)
}

func marshalTenantRerankOverride(o *GlobalRerankOverride) ([]byte, error) {
	stored := *o
	stored.Accounts = slices.Clone(o.Accounts)
	if stored.APIKey != "" {
		stored.APIKey = encryptAPIKeyForStorage(stored.APIKey)
	}
	for i := range stored.Accounts {
		if stored.Accounts[i].APIKey != "" {
			stored.Accounts[i].APIKey = encryptAPIKeyForStorage(stored.Accounts[i].APIKey)
		}
	}
	return json.Marshal(stored)
}
