package migrations

import (
	"context"
	"encoding/json"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type PreferMerchantSensenovaRouteMigration struct{ db *gorm.DB }

var _ migration.Migration = (*PreferMerchantSensenovaRouteMigration)(nil)

func NewPreferMerchantSensenovaRouteMigration(db *gorm.DB) *PreferMerchantSensenovaRouteMigration {
	return &PreferMerchantSensenovaRouteMigration{db: db}
}

func (*PreferMerchantSensenovaRouteMigration) Version() string { return "v3.174.0" }
func (*PreferMerchantSensenovaRouteMigration) Name() string {
	return "prefer_merchant_sensenova_route"
}
func (*PreferMerchantSensenovaRouteMigration) Description() string {
	return "主路由切换到 merchant-sensenova-t18 并以 minekuai-deepseek-v4-1-flash 兜底，缩短大群线索分析耗时"
}

func (m *PreferMerchantSensenovaRouteMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("prefer merchant sensenova route migration: db is nil")
	}
	ctx = tenant.WithSystemScope(ctx)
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
			if json.Unmarshal([]byte(row.RouteJSON), &route) != nil {
				continue
			}
			provider, _ := route["provider"].(string)
			fallbacks, _ := route["fallbacks"].([]any)
			eligible := provider == "minekuai-deepseek-v4-1-flash" || provider == "merchant-sensenova-t18"
			for _, item := range fallbacks {
				if name, _ := item.(string); name == "minekuai-deepseek-v4-1-flash" || name == "merchant-sensenova-t18" {
					eligible = true
				}
			}
			if !eligible {
				continue
			}
			route["provider"] = "merchant-sensenova-t18"
			route["fallbacks"] = []any{"minekuai-deepseek-v4-1-flash"}
			encoded, err := json.Marshal(route)
			if err != nil {
				return err
			}
			if err := tx.Exec("UPDATE llm_routing_rules SET route_json = ? WHERE id = ?", string(encoded), row.ID).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (*PreferMerchantSensenovaRouteMigration) Down(context.Context) error { return nil }
