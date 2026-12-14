package repository

import (
	"testing"
	"time"

	"hivemtk-user/internal/model"

	"github.com/stretchr/testify/require"
)

func TestLeadAnalysisClaim_RetiresCycleOlderThanMaxAge(t *testing.T) {
	database, ctx, identity, repo := leadCycleFixture(t)
	for _, id := range []int64{701, 702} {
		leadCycleMessage(t, database, ctx, id)
		require.NoError(t, repo.Register(ctx, identity, id))
	}
	cycle, err := repo.Claim(ctx, identity, 2, time.Minute, `{"agent_id":8}`)
	require.NoError(t, err)
	require.NotNil(t, cycle)

	aged := time.Now().Add(-leadCycleMaxAge - time.Hour)
	require.NoError(t, database.WithContext(ctx).Model(&model.LeadAnalysisCycle{}).
		Where("tenant_id = ? AND cycle_id = ?", 7, cycle.CycleID).
		Updates(map[string]any{"created_at": aged, "lease_until": time.Now().Add(-time.Minute), "due_at": time.Now().Add(-time.Minute)}).Error)

	next, err := repo.Claim(ctx, identity, 2, time.Minute, `{"agent_id":8}`)
	require.NoError(t, err)
	require.NotNil(t, next, "超龄周期必须被退休，否则它永久占用 scope 指针让该会话的新消息永远无法处理")
	require.NotEqual(t, cycle.CycleID, next.CycleID)

	var retired model.LeadAnalysisCycle
	require.NoError(t, database.WithContext(ctx).Where("tenant_id = ? AND cycle_id = ?", 7, cycle.CycleID).Take(&retired).Error)
	require.Equal(t, "failed", retired.Status)
	require.Contains(t, retired.ResultJSON, "exceeded max age")

	var scope model.LeadAnalysisScope
	require.NoError(t, database.WithContext(ctx).Where("tenant_id = ? AND scope_id = ?", 7, cycle.ScopeID).Take(&scope).Error)
	require.Equal(t, next.CycleID, scope.ActiveCycleID, "指针必须交给新周期")

	var frozen int64
	require.NoError(t, database.WithContext(ctx).Model(&model.LeadAnalysisReceipt{}).
		Where("tenant_id = ? AND state = ? AND cycle_id = ?", 7, "frozen", cycle.CycleID).Count(&frozen).Error)
	require.Zero(t, frozen, "超龄周期的冻结收据必须退回 pending，否则这批消息永久不可再分析")
}

func TestLeadAnalysisClaim_KeepsCycleWithinMaxAge(t *testing.T) {
	database, ctx, identity, repo := leadCycleFixture(t)
	for _, id := range []int64{801, 802} {
		leadCycleMessage(t, database, ctx, id)
		require.NoError(t, repo.Register(ctx, identity, id))
	}
	cycle, err := repo.Claim(ctx, identity, 2, time.Minute, `{"agent_id":8}`)
	require.NoError(t, err)
	require.NotNil(t, cycle)

	require.NoError(t, database.WithContext(ctx).Model(&model.LeadAnalysisCycle{}).
		Where("tenant_id = ? AND cycle_id = ?", 7, cycle.CycleID).
		Updates(map[string]any{"lease_until": time.Now().Add(-time.Minute), "due_at": time.Now().Add(-time.Minute)}).Error)

	next, err := repo.Claim(ctx, identity, 2, time.Minute, `{"agent_id":9}`)
	require.NoError(t, err)
	require.NotNil(t, next)
	require.Equal(t, cycle.CycleID, next.CycleID, "未超龄的周期应继续重试，不能被误杀")
	require.JSONEq(t, `{"agent_id":8}`, next.PolicyJSON, "继续重试时沿用原冻结策略")
}

func TestLeadAnalysisClaim_RepeatedExpiryRetainsEvidenceAndUnblocksNextMessage(t *testing.T) {
	database, ctx, identity, repo := leadCycleFixture(t)
	for _, id := range []int64{901, 902} {
		leadCycleMessage(t, database, ctx, id)
		require.NoError(t, repo.Register(ctx, identity, id))
	}
	var retiredID string
	for attempt := 1; attempt <= 3; attempt++ {
		cycle, err := repo.Claim(ctx, identity, 1, time.Minute, `{}`)
		require.NoError(t, err)
		require.NotNil(t, cycle)
		require.Equal(t, model.JSONStrings{"901"}, cycle.MessageIDs)
		retiredID = cycle.CycleID
		expired := time.Now().Add(-2 * leadCycleMaxAge)
		require.NoError(t, database.WithContext(ctx).Model(&model.LeadAnalysisCycle{}).
			Where("tenant_id = ? AND cycle_id = ?", 7, retiredID).
			Updates(map[string]any{"created_at": expired, "lease_until": expired, "due_at": expired}).Error)
	}
	next, err := repo.Claim(ctx, identity, 1, time.Minute, `{}`)
	require.NoError(t, err)
	require.NotNil(t, next)
	require.Equal(t, model.JSONStrings{"902"}, next.MessageIDs)
	var held model.LeadAnalysisReceipt
	require.NoError(t, database.WithContext(ctx).Where("tenant_id = ? AND hub_id = ?", 7, 901).Take(&held).Error)
	require.Equal(t, "review", held.State)
	require.Equal(t, retiredID, held.CycleID)
	require.NoError(t, repo.Register(ctx, identity, 901))
	rows, err := repo.Recoverable(ctx, 10)
	require.NoError(t, err)
	for _, row := range rows {
		require.NotEqual(t, uint(901), row.ID)
	}
}
