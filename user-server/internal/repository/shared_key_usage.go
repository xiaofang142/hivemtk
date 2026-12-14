package repository

import (
	"context"
	"errors"
	"time"

	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type SharedKeyUsageRepository struct {
	database *gorm.DB
}

func NewSharedKeyUsageRepository(database *gorm.DB) *SharedKeyUsageRepository {
	return &SharedKeyUsageRepository{database: database}
}

type DailySharedKeyUsage struct {
	TenantCode       string    `json:"tenant_code"`
	StatDate         string    `json:"stat_date"`
	Provider         string    `json:"provider"`
	Model            string    `json:"model"`
	Calls            int64     `json:"calls"`
	PromptTokens     int64     `json:"prompt_tokens"`
	CompletionTokens int64     `json:"completion_tokens"`
	LastCallAt       time.Time `json:"last_call_at"`
}

func (r *SharedKeyUsageRepository) Daily(ctx context.Context, from, until time.Time) ([]DailySharedKeyUsage, error) {
	if !tenant.IsSystemScope(ctx) {
		return nil, errors.New("平台共用 Key 用量仅允许系统任务汇总")
	}
	var rows []DailySharedKeyUsage
	err := r.database.WithContext(ctx).Table("llm_routing_logs AS calls").
		Select(`tenants.code AS tenant_code, to_char(calls.created_at AT TIME ZONE 'Asia/Shanghai', 'YYYY-MM-DD') AS stat_date,
			calls.provider, calls.model, COUNT(*) AS calls, SUM(calls.prompt_tokens) AS prompt_tokens,
			SUM(calls.completion_tokens) AS completion_tokens, MAX(calls.created_at) AS last_call_at`).
		Joins("JOIN tenants ON tenants.id = calls.tenant_id").
		Joins(`JOIN llm_providers AS owner ON owner.tenant_id = ? AND owner.name = calls.provider
			AND owner.model = calls.model AND owner.base_url = calls.base_url AND owner.created_at <= calls.created_at`, tenant.DefaultTenantID).
		Where("owner.source = 'self' AND TRIM(owner.api_key) <> '' AND owner.model <> '' AND tenants.code <> ''").
		Where("calls.created_at >= ? AND calls.created_at < ? AND calls.success AND NOT calls.from_cache", from, until).
		Group("tenants.code, stat_date, calls.provider, calls.model").
		Order("stat_date DESC, tenant_code, calls.provider, calls.model").Scan(&rows).Error
	return rows, err
}
