package migrations

import (
	"context"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type LLMRouteMinekuaiFallbackMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*LLMRouteMinekuaiFallbackMigration)(nil)

func NewLLMRouteMinekuaiFallbackMigration(db *gorm.DB) *LLMRouteMinekuaiFallbackMigration {
	return &LLMRouteMinekuaiFallbackMigration{db: db}
}

func (*LLMRouteMinekuaiFallbackMigration) Version() string { return "v3.154.0" }

func (*LLMRouteMinekuaiFallbackMigration) Name() string {
	return "llm_route_minekuai_fallback"
}

func (*LLMRouteMinekuaiFallbackMigration) Description() string {
	return "为所有 LLM 场景路由追加已验证可用的 minekuai 兜底模型，避免主备通道限流或鉴权失效时画像/线索生成全失败"
}

func (m *LLMRouteMinekuaiFallbackMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("llm route minekuai fallback migration: db is nil")
	}
	return m.db.WithContext(tenant.WithSystemScope(ctx)).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`
UPDATE llm_routing_rules AS rule
SET route_json = jsonb_set(
	rule.route_json::jsonb,
	'{fallbacks}',
	CASE
		WHEN COALESCE(rule.route_json::jsonb->'fallbacks', '[]'::jsonb) @> '["minekuai-deepseek-v4-1-flash"]'::jsonb
			THEN rule.route_json::jsonb->'fallbacks'
		ELSE COALESCE(rule.route_json::jsonb->'fallbacks', '[]'::jsonb) || '["minekuai-deepseek-v4-1-flash"]'::jsonb
	END
)::text
WHERE rule.route_json IS NOT NULL
	AND btrim(rule.route_json) <> ''
	AND COALESCE(rule.route_json::jsonb->>'provider', '') NOT IN ('', 'minekuai-deepseek-v4-1-flash')
`).Error; err != nil {
			return fmt.Errorf("append minekuai fallback to llm routes: %w", err)
		}
		return nil
	})
}

func (*LLMRouteMinekuaiFallbackMigration) Down(context.Context) error {
	return nil
}
