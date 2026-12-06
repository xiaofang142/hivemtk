package repository

import (
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/model"

	"github.com/stretchr/testify/require"
)

func TestLeadAnalysisAbandon_ReleasesScopeAndUnfreezesReceipts(t *testing.T) {
	database, ctx, identity, repo := leadCycleFixture(t)
	for _, id := range []int64{301, 302} {
		leadCycleMessage(t, database, ctx, id)
		require.NoError(t, repo.Register(ctx, identity, id))
	}
	cycle, err := repo.Claim(ctx, identity, 2, time.Minute, `{"agent_id":8}`)
	require.NoError(t, err)
	require.NotNil(t, cycle)

	require.NoError(t, repo.Abandon(ctx, identity, cycle.CycleID, cycle.LeaseToken, "frozen policy no longer matches account binding"))

	var stored model.LeadAnalysisCycle
	require.NoError(t, database.WithContext(ctx).Where("tenant_id = ? AND cycle_id = ?", 7, cycle.CycleID).Take(&stored).Error)
	require.Equal(t, "failed", stored.Status)
	require.Empty(t, stored.LeaseToken)
	require.Contains(t, stored.ResultJSON, "frozen policy no longer matches account binding")

	var scope model.LeadAnalysisScope
	require.NoError(t, database.WithContext(ctx).Where("tenant_id = ? AND scope_id = ?", 7, cycle.ScopeID).Take(&scope).Error)
	require.Empty(t, scope.ActiveCycleID, "放弃后必须释放 scope 指针，否则后续 Claim 会继续续租同一失败周期")

	var frozen int64
	require.NoError(t, database.WithContext(ctx).Model(&model.LeadAnalysisReceipt{}).
		Where("tenant_id = ? AND scope_id = ? AND cycle_id = ? AND state = ?", 7, cycle.ScopeID, cycle.CycleID, "frozen").
		Count(&frozen).Error)
	require.Zero(t, frozen, "冻结收据必须退回 pending，否则这批消息永久不可再分析")

	var pending int64
	require.NoError(t, database.WithContext(ctx).Model(&model.LeadAnalysisReceipt{}).
		Where("tenant_id = ? AND scope_id = ? AND state = ? AND cycle_id = ?", 7, cycle.ScopeID, "pending", "").
		Count(&pending).Error)
	require.EqualValues(t, 2, pending)
}

func TestLeadAnalysisAbandon_AllowsNextCycleToClaimSameBatch(t *testing.T) {
	database, ctx, identity, repo := leadCycleFixture(t)
	for _, id := range []int64{401, 402} {
		leadCycleMessage(t, database, ctx, id)
		require.NoError(t, repo.Register(ctx, identity, id))
	}
	stale, err := repo.Claim(ctx, identity, 2, time.Minute, `{"agent_id":51}`)
	require.NoError(t, err)
	require.NotNil(t, stale)
	require.NoError(t, repo.Abandon(ctx, identity, stale.CycleID, stale.LeaseToken, "frozen policy no longer matches account binding"))

	fresh, err := repo.Claim(ctx, identity, 2, time.Minute, `{"agent_id":49}`)
	require.NoError(t, err)
	require.NotNil(t, fresh, "释放指针后必须能用当前绑定重新领取同一批消息")
	require.NotEqual(t, stale.CycleID, fresh.CycleID)
	require.Len(t, fresh.MessageIDs, 2)
	require.Contains(t, fresh.PolicyJSON, `"agent_id":49`)
}

func TestLeadAnalysisAbandon_RejectsLostLease(t *testing.T) {
	database, ctx, identity, repo := leadCycleFixture(t)
	for _, id := range []int64{501, 502} {
		leadCycleMessage(t, database, ctx, id)
		require.NoError(t, repo.Register(ctx, identity, id))
	}
	cycle, err := repo.Claim(ctx, identity, 2, time.Minute, `{"agent_id":8}`)
	require.NoError(t, err)
	require.NotNil(t, cycle)

	err = repo.Abandon(ctx, identity, cycle.CycleID, "not-the-current-token", "stale")
	require.True(t, errors.Is(err, ErrLeadAnalysisLeaseLost), "错误租约不得改变周期与指针，得到 %v", err)

	var stored model.LeadAnalysisCycle
	require.NoError(t, database.WithContext(ctx).Where("tenant_id = ? AND cycle_id = ?", 7, cycle.CycleID).Take(&stored).Error)
	require.Equal(t, "running", stored.Status)

	var scope model.LeadAnalysisScope
	require.NoError(t, database.WithContext(ctx).Where("tenant_id = ? AND scope_id = ?", 7, cycle.ScopeID).Take(&scope).Error)
	require.Equal(t, cycle.CycleID, scope.ActiveCycleID)
}

func TestLeadAnalysisAbandon_RejectsCycleThatLostScopePointer(t *testing.T) {
	database, ctx, identity, repo := leadCycleFixture(t)
	for _, id := range []int64{601, 602} {
		leadCycleMessage(t, database, ctx, id)
		require.NoError(t, repo.Register(ctx, identity, id))
	}
	cycle, err := repo.Claim(ctx, identity, 2, time.Minute, `{"agent_id":8}`)
	require.NoError(t, err)
	require.NotNil(t, cycle)

	require.NoError(t, database.WithContext(ctx).Model(&model.LeadAnalysisScope{}).
		Where("tenant_id = ? AND scope_id = ?", 7, cycle.ScopeID).Update("active_cycle_id", "").Error)

	err = repo.Abandon(ctx, identity, cycle.CycleID, cycle.LeaseToken, "stale")
	require.True(t, errors.Is(err, ErrLeadAnalysisLeaseLost), "指针已易主时不得再放弃，得到 %v", err)
}
