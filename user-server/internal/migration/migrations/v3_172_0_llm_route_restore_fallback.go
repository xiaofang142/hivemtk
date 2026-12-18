package migrations

import (
	"context"
	"encoding/json"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type RestoreLLMRouteFallbackMigration struct{ db *gorm.DB }

var _ migration.Migration = (*RestoreLLMRouteFallbackMigration)(nil)

func NewRestoreLLMRouteFallbackMigration(db *gorm.DB) *RestoreLLMRouteFallbackMigration {
	return &RestoreLLMRouteFallbackMigration{db: db}
}

func (*RestoreLLMRouteFallbackMigration) Version() string { return "v3.172.0" }
func (*RestoreLLMRouteFallbackMigration) Name() string    { return "restore_llm_route_fallback" }
func (*RestoreLLMRouteFallbackMigration) Description() string {
	return "为 minekuai 主路由恢复 merchant-sensenova-t18 备选，避免单供应商超时耗尽整次生成"
}

func (m *RestoreLLMRouteFallbackMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("restore llm route fallback migration: db is nil")
	}
	ctx = tenant.WithSystemScope(ctx)
	return m.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		type row struct {
			ID        uint
			RouteJSON string
		}
		var rows []row
		if err := tx.Raw("SELECT id, route_json FROM llm_routing_rules WHERE route_json IS NOT NULL AND btrim(route_json) <> ''").Scan(&rows).Error; err != nil {
			return err
		}
		for _, r := range rows {
			var route map[string]any
			if json.Unmarshal([]byte(r.RouteJSON), &route) != nil {
				continue
			}
			fallbacks, _ := route["fallbacks"].([]any)
			has := false
			for _, item := range fallbacks {
				if name, _ := item.(string); name == "merchant-sensenova-t18" {
					has = true
					break
				}
			}
			if has {
				continue
			}
			fallbacks = append(fallbacks, "merchant-sensenova-t18")
			route["fallbacks"] = fallbacks
			encoded, err := json.Marshal(route)
			if err != nil {
				return err
			}
			if err := tx.Exec("UPDATE llm_routing_rules SET route_json = ? WHERE id = ?", string(encoded), r.ID).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (*RestoreLLMRouteFallbackMigration) Down(context.Context) error { return nil }
