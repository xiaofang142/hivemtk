package migrations

import (
	"context"
	"encoding/json"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type RemoveTokenRouterRoutesMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*RemoveTokenRouterRoutesMigration)(nil)

func NewRemoveTokenRouterRoutesMigration(db *gorm.DB) *RemoveTokenRouterRoutesMigration {
	return &RemoveTokenRouterRoutesMigration{db: db}
}

func (*RemoveTokenRouterRoutesMigration) Version() string { return "v3.170.0" }

func (*RemoveTokenRouterRoutesMigration) Name() string {
	return "remove_tokenrouter_routes"
}

func (*RemoveTokenRouterRoutesMigration) Description() string {
	return "移除持续失败的 tokenrouter 双供应商路由与备选并禁用其提供商"
}

func (m *RemoveTokenRouterRoutesMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("remove tokenrouter routes migration: db is nil")
	}
	ctx = tenant.WithSystemScope(ctx)
	bad := map[string]bool{"tokenrouter-free-primary": true, "tokenrouter-free-secondary": true}
	const replacement = "minekuai-deepseek-v4-1-flash"
	return m.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		type ruleRow struct {
			ID        uint
			RouteJSON string
		}
		var rows []ruleRow
		if err := tx.Raw("SELECT id, route_json FROM llm_routing_rules WHERE route_json IS NOT NULL AND btrim(route_json) <> ''").Scan(&rows).Error; err != nil {
			return err
		}
		for _, row := range rows {
			var route map[string]any
			if err := json.Unmarshal([]byte(row.RouteJSON), &route); err != nil {
				continue
			}
			changed := false
			provider, _ := route["provider"].(string)
			if bad[provider] {
				route["provider"] = replacement
				changed = true
			}
			if raw, ok := route["fallbacks"].([]any); ok {
				out := make([]any, 0, len(raw))
				for _, item := range raw {
					name, _ := item.(string)
					if bad[name] || name == replacement {
						changed = true
						continue
					}
					out = append(out, name)
				}
				if changed {
					route["fallbacks"] = out
				}
			}
			if !changed {
				continue
			}
			encoded, err := json.Marshal(route)
			if err != nil {
				return err
			}
			if err := tx.Exec("UPDATE llm_routing_rules SET route_json = ? WHERE id = ?", string(encoded), row.ID).Error; err != nil {
				return err
			}
		}
		return tx.Exec("UPDATE llm_providers SET enabled = false, updated_at = NOW() WHERE name IN ('tokenrouter-free-primary', 'tokenrouter-free-secondary')").Error
	})
}

func (*RemoveTokenRouterRoutesMigration) Down(context.Context) error { return nil }
