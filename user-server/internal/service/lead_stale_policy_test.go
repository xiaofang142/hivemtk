package service

import (
	"testing"
	"time"

	"hivemtk-user/internal/model"

	"github.com/stretchr/testify/require"
)

func TestLeadAnalysisProcess_StaleFrozenPolicyAbandonsInsteadOfRetryingForever(t *testing.T) {
	svc, judge, database, ctx := cycleServiceFixture(t)
	first := cycleServiceMessage(t, database, ctx, 1, false)
	second := cycleServiceMessage(t, database, ctx, 2, false)
	require.NoError(t, svc.processCycle(ctx, first))
	require.NoError(t, svc.processCycle(ctx, second))
	require.Len(t, judge.contexts, 1)

	var scope model.LeadAnalysisScope
	require.NoError(t, database.WithContext(ctx).Where("tenant_id = ?", 7).Take(&scope).Error)

	stale := model.LeadAnalysisCycle{
		CycleID:    "stalecycle0000000000000000000001",
		TenantID:   7,
		ScopeID:    scope.ScopeID,
		Status:     "running",
		LeaseToken: "staletoken0000000000000000000001",
		LeaseUntil: time.Now().Add(-time.Minute),
		DueAt:      time.Now().Add(-time.Minute),
		MessageIDs: model.JSONStrings{"1", "2"},
		PolicyJSON: `{"agent_id":51,"threshold":2,"config":{"min_intent_score":50},"rule":{"id":1,"scope":"account","scope_id":91,"enabled":true}}`,
	}
	require.NoError(t, database.WithContext(ctx).Create(&stale).Error)
	require.NoError(t, database.WithContext(ctx).Model(&model.LeadAnalysisScope{}).
		Where("tenant_id = ? AND scope_id = ?", 7, scope.ScopeID).
		Update("active_cycle_id", stale.CycleID).Error)
	require.NoError(t, database.WithContext(ctx).Model(&model.LeadAnalysisReceipt{}).
		Where("tenant_id = ? AND hub_id IN ?", 7, []int64{1, 2}).
		Updates(map[string]any{"state": "frozen", "cycle_id": stale.CycleID}).Error)

	err := svc.processCycle(ctx, first)
	require.Error(t, err)
	require.Contains(t, err.Error(), "no longer matches account binding")

	var settled model.LeadAnalysisCycle
	require.NoError(t, database.WithContext(ctx).Where("tenant_id = ? AND cycle_id = ?", 7, stale.CycleID).Take(&settled).Error)
	require.Equal(t, "failed", settled.Status, "冻结策略与当前绑定不符时必须终止周期，不能退避重试")
	require.Contains(t, settled.ResultJSON, "no longer matches account binding")

	var released model.LeadAnalysisScope
	require.NoError(t, database.WithContext(ctx).Where("tenant_id = ? AND scope_id = ?", 7, scope.ScopeID).Take(&released).Error)
	require.Empty(t, released.ActiveCycleID, "必须释放 active_cycle_id，否则 Claim 会反复续租同一失败周期")

	var stuck int64
	require.NoError(t, database.WithContext(ctx).Model(&model.LeadAnalysisReceipt{}).
		Where("tenant_id = ? AND scope_id = ? AND state = ?", 7, scope.ScopeID, "frozen").Count(&stuck).Error)
	require.Zero(t, stuck, "冻结收据必须退回 pending 才能被新周期消费")

	require.NoError(t, svc.processCycle(ctx, first))
	require.NoError(t, svc.processCycle(ctx, second))
	require.Len(t, judge.contexts, 2, "释放后必须能用当前绑定重新分析同一批消息")
}
