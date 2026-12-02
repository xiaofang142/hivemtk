package migrations

import (
	"context"
	"fmt"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type LeadAnalysisCyclesMigration struct{ db *gorm.DB }

func NewLeadAnalysisCyclesMigration(database *gorm.DB) *LeadAnalysisCyclesMigration {
	return &LeadAnalysisCyclesMigration{db: database}
}
func (*LeadAnalysisCyclesMigration) Version() string { return "v3.126.0" }
func (*LeadAnalysisCyclesMigration) Name() string    { return "持久消息分析周期与收据" }
func (*LeadAnalysisCyclesMigration) Description() string {
	return "冻结消息与上下文、租约栅栏及可恢复副作用检查点"
}
func (m *LeadAnalysisCyclesMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("lead analysis cycles migration: db is nil")
	}
	return m.db.WithContext(tenant.WithSystemScope(ctx)).AutoMigrate(&model.LeadAnalysisScope{}, &model.LeadAnalysisReceipt{}, &model.LeadAnalysisCycle{}, &model.LeadAnalysisEffect{})
}
func (*LeadAnalysisCyclesMigration) Down(context.Context) error { return nil }
