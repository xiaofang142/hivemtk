package llm

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"

	"hivemtk-user/internal/aiagent/providerpool"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
)

var (
	embeddingTenantOverrideProvider      func(ctx context.Context, tenantID uint) string
	embeddingTenantOverrideWriter        func(ctx context.Context, tenantID uint, raw string, actorID uint) error
	embeddingTenantOverrideGuardedWriter func(ctx context.Context, tenantID uint, raw string, actorID uint, expectedVersion string) error
)

type cachedEmbeddingTenantService struct {
	fingerprint string
	service     *EmbeddingService
}

var embeddingTenantServiceCache sync.Map

var ErrEmbeddingTenantOverrideUnwired = errors.New("embedding 商户配置: 参数中心写口未注入（装配缺失），本次未保存")

func SetEmbeddingTenantOverrideProvider(fn func(ctx context.Context, tenantID uint) string) {
	embeddingTenantOverrideProvider = fn
}

func SetEmbeddingTenantOverrideWriter(fn func(ctx context.Context, tenantID uint, raw string, actorID uint) error) {
	embeddingTenantOverrideWriter = fn
}

func SetEmbeddingTenantOverrideGuardedWriter(fn func(ctx context.Context, tenantID uint, raw string, actorID uint, expectedVersion string) error) {
	embeddingTenantOverrideGuardedWriter = fn
}

func GetTenantEmbeddingOverride(ctx context.Context, tenantID uint) *GlobalEmbeddingOverride {
	p := embeddingTenantOverrideProvider
	if p == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	out, err := ParseTenantEmbeddingOverride(p(ctx, tenantID))
	if err != nil {
		logger.Warnf("[embedding] 参数中心 embedding.tenant_override 解析失败 tenant=%d: %v", tenantID, err)
		return nil
	}
	return out
}

func ParseTenantEmbeddingOverride(raw string) (*GlobalEmbeddingOverride, error) {
	if raw == "" {
		return nil, nil
	}
	var out GlobalEmbeddingOverride
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, err
	}
	out.APIKey = decryptAPIKeyForUse(out.APIKey)
	for i := range out.Accounts {
		out.Accounts[i].APIKey = decryptAPIKeyForUse(out.Accounts[i].APIKey)
	}
	return &out, nil
}

func SetTenantEmbeddingOverride(ctx context.Context, o *GlobalEmbeddingOverride, tenantID, actorID uint) error {
	if o == nil {
		return nil
	}
	w := embeddingTenantOverrideWriter
	if w == nil {
		return ErrEmbeddingTenantOverrideUnwired
	}
	if ctx == nil {
		ctx = context.Background()
	}
	blob, err := marshalTenantEmbeddingOverride(o)
	if err != nil {
		return err
	}
	return w(ctx, tenantID, string(blob), actorID)
}

func SetTenantEmbeddingOverrideIfVersion(ctx context.Context, o *GlobalEmbeddingOverride, tenantID, actorID uint, expectedVersion string) error {
	if o == nil {
		return nil
	}
	if embeddingTenantOverrideGuardedWriter == nil {
		return ErrEmbeddingTenantOverrideUnwired
	}
	blob, err := marshalTenantEmbeddingOverride(o)
	if err != nil {
		return err
	}
	return embeddingTenantOverrideGuardedWriter(ctx, tenantID, string(blob), actorID, expectedVersion)
}

func marshalTenantEmbeddingOverride(o *GlobalEmbeddingOverride) ([]byte, error) {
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

func TenantEmbeddingService(ctx context.Context, tenantID uint) (*EmbeddingService, bool) {
	o := GetTenantEmbeddingOverride(ctx, tenantID)
	if o == nil || !o.Enabled {
		return nil, false
	}
	fingerprint := embeddingTenantOverrideFingerprint(o)
	if cached, ok := embeddingTenantServiceCache.Load(tenantID); ok {
		entry := cached.(cachedEmbeddingTenantService)
		if entry.fingerprint == fingerprint && entry.service != nil {
			return entry.service, true
		}
	}
	var service *EmbeddingService
	if strings.EqualFold(strings.TrimSpace(o.Source), "platform") && strings.TrimSpace(o.ProviderName) != "" {
		cfg := &EmbeddingConfig{
			APIType:           "openai",
			Source:            "platform",
			ProviderName:      strings.TrimSpace(o.ProviderName),
			Protocol:          strings.ToLower(strings.TrimSpace(o.Protocol)),
			Model:             strings.TrimSpace(o.Model),
			Dimension:         1024,
			RequestDimensions: o.Dimensions,
			RequestTimeout:    60,
			MaxRetries:        5,
			AllowFallback:     false,
		}
		service = NewEmbeddingServiceWithConfig(cfg)
		embeddingTenantServiceCache.Store(tenantID, cachedEmbeddingTenantService{fingerprint: fingerprint, service: service})
		return service, true
	}
	accounts := o.NormalizeAccounts()
	if len(accounts) == 0 {
		return nil, false
	}
	pool := providerpool.New(accounts, providerpool.NewGlobalLimiter(), "embedding")
	acc := accounts[0]
	protocol := strings.ToLower(strings.TrimSpace(acc.Protocol))
	tenantControlled := tenantID != tenant.DefaultTenantID
	cfg := &EmbeddingConfig{
		APIKey:              acc.APIKey,
		BaseURL:             strings.TrimSpace(acc.BaseURL),
		APIType:             "openai",
		Protocol:            protocol,
		Model:               strings.TrimSpace(acc.Model),
		Dimension:           1024,
		RequestDimensions:   acc.Dimensions,
		RequestTimeout:      60,
		MaxRetries:          5,
		AllowFallback:       false,
		TenantControlled:    tenantControlled,
		AllowPrivateBaseURL: !tenantControlled,
		providerPool:        pool,
	}
	service = NewEmbeddingServiceWithConfig(cfg)
	embeddingTenantServiceCache.Store(tenantID, cachedEmbeddingTenantService{fingerprint: fingerprint, service: service})
	return service, true
}

func embeddingTenantOverrideFingerprint(o *GlobalEmbeddingOverride) string {
	blob, err := json.Marshal(o)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(blob)
	return hex.EncodeToString(sum[:])
}
