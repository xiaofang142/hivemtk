package migrations

import (
	"context"
	"encoding/json"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type LeadProviderFallbackTruthMigration struct{ db *gorm.DB }

var _ migration.Migration = (*LeadProviderFallbackTruthMigration)(nil)

func NewLeadProviderFallbackTruthMigration(db *gorm.DB) *LeadProviderFallbackTruthMigration {
	return &LeadProviderFallbackTruthMigration{db: db}
}

func (*LeadProviderFallbackTruthMigration) Version() string { return "v3.175.0" }
func (*LeadProviderFallbackTruthMigration) Name() string    { return "lead_provider_fallback_truth" }
func (*LeadProviderFallbackTruthMigration) Description() string {
	return "移除失效 minekuai/DeepSeek 认证供应商，切换 dashscope 兜底并重排隔离线索周期"
}

func (m *LeadProviderFallbackTruthMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("lead provider fallback migration: db is nil")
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
			if provider != "merchant-sensenova-t18" && provider != "minekuai-deepseek-v4-1-flash" {
				continue
			}
			route["provider"] = "merchant-sensenova-t18"
			route["fallbacks"] = []any{"platform-dashscope-t18"}
			encoded, err := json.Marshal(route)
			if err != nil {
				return err
			}
			if err := tx.Exec("UPDATE llm_routing_rules SET route_json = ? WHERE id = ?", string(encoded), row.ID).Error; err != nil {
				return err
			}
		}
		if err := tx.Exec("UPDATE llm_providers SET enabled = false, updated_at = NOW() WHERE name IN ('minekuai-deepseek-v4-1-flash', 'deepseek-chat-primary', 'deepseek-chat-secondary')").Error; err != nil {
			return err
		}
		if err := tx.Exec(`
UPDATE lead_analysis_receipts AS receipt
SET state = 'pending', cycle_id = '', created_at = NOW()
WHERE receipt.state = 'review'
  AND receipt.cycle_id = ''
  AND COALESCE(receipt.result_code, '') = ''
  AND receipt.scope_id IN (
    SELECT scope_id FROM lead_analysis_cycles
    WHERE status = 'isolated' AND failure_reason IN ('block_budget_exceeded', 'timeout', 'tool_unavailable')
  )
`).Error; err != nil {
			return err
		}
		return tx.Exec(`
UPDATE lead_analysis_cycles
SET status = 'failed', failure_reason = 'requeued_provider_fix', updated_at = NOW()
WHERE status = 'isolated' AND failure_reason IN ('block_budget_exceeded', 'timeout', 'tool_unavailable')
`).Error
	})
}

func (*LeadProviderFallbackTruthMigration) Down(context.Context) error { return nil }
