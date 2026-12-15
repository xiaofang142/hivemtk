package migrations

import (
	"context"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type LLMRouteDropInvalidDeepSeekFallbackMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*LLMRouteDropInvalidDeepSeekFallbackMigration)(nil)

func NewLLMRouteDropInvalidDeepSeekFallbackMigration(db *gorm.DB) *LLMRouteDropInvalidDeepSeekFallbackMigration {
	return &LLMRouteDropInvalidDeepSeekFallbackMigration{db: db}
}

func (*LLMRouteDropInvalidDeepSeekFallbackMigration) Version() string { return "v3.155.0" }

func (*LLMRouteDropInvalidDeepSeekFallbackMigration) Name() string {
	return "llm_route_drop_invalid_deepseek_fallback"
}

func (*LLMRouteDropInvalidDeepSeekFallbackMigration) Description() string {
	return "从 LLM 场景路由备选列表中移除鉴权失效的 deepseek-chat-primary，避免每次请求无谓等待 401"
}

func (m *LLMRouteDropInvalidDeepSeekFallbackMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("llm route drop invalid deepseek fallback migration: db is nil")
	}
	return m.db.WithContext(tenant.WithSystemScope(ctx)).Transaction(func(tx *gorm.DB) error {
		return tx.Exec(`
UPDATE llm_routing_rules AS rule
SET route_json = jsonb_set(rule.route_json::jsonb, '{fallbacks}', COALESCE((
	SELECT jsonb_agg(item ORDER BY ord)
	FROM jsonb_array_elements_text(COALESCE(rule.route_json::jsonb->'fallbacks', '[]'::jsonb)) WITH ORDINALITY AS fallback(item, ord)
	WHERE item <> 'deepseek-chat-primary'
), '[]'::jsonb))::text
WHERE rule.route_json IS NOT NULL
	AND btrim(rule.route_json) <> ''
	AND COALESCE(rule.route_json::jsonb->'fallbacks', '[]'::jsonb) @> '["deepseek-chat-primary"]'::jsonb
`).Error
	})
}

func (*LLMRouteDropInvalidDeepSeekFallbackMigration) Down(context.Context) error {
	return nil
}
