package repository

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func failedLeadCycleFixture(t *testing.T) (*gorm.DB, context.Context, LeadAnalysisIdentity, LeadAnalysisCycleRepository, model.LeadAnalysisCycle) {
	t.Helper()
	database, ctx, identity, repo := leadCycleFixture(t)
	for _, id := range []int64{1, 2} {
		leadCycleMessage(t, database, ctx, id)
		require.NoError(t, repo.Register(ctx, identity, id))
	}
	cycle, err := repo.Claim(ctx, identity, 2, time.Minute, `{"agent_id":8}`)
	require.NoError(t, err)
	require.NotNil(t, cycle)
	require.NoError(t, database.WithContext(ctx).Model(cycle).Where("tenant_id = ?", 7).
		Updates(map[string]any{"status": "failed", "lease_until": time.Now().Add(-time.Minute), "due_at": time.Now().Add(-time.Minute)}).Error)
	require.NoError(t, database.WithContext(ctx).Where("tenant_id = ? AND cycle_id = ?", 7, cycle.CycleID).Take(cycle).Error)
	return database, ctx, identity, repo, *cycle
}

func TestLeadAnalysisCycle_FailedCyclePreservesHistoryAndAllowsNewBatch(t *testing.T) {
	database, ctx, identity, repo, failed := failedLeadCycleFixture(t)
	checkpoint := model.LeadAnalysisEffect{TenantID: 7, CycleID: failed.CycleID, Name: "archive", CompletedAt: time.Now()}
	require.NoError(t, database.WithContext(ctx).Create(&checkpoint).Error)
	require.NoError(t, database.WithContext(ctx).Where("tenant_id = ? AND cycle_id = ? AND name = ?", 7, failed.CycleID, "archive").Take(&checkpoint).Error)
	leadCycleMessage(t, database, ctx, 3)
	require.NoError(t, repo.Register(ctx, identity, 3))
	require.NoError(t, database.WithContext(ctx).Unscoped().Where("tenant_id = ? AND id IN ?", 7, []uint{1, 2, 3}).Delete(&model.MessageHub{}).Error)
	for _, id := range []int64{4, 5} {
		leadCycleMessage(t, database, ctx, id)
		require.NoError(t, repo.Register(ctx, identity, id))
	}
	var previousReceipts []model.LeadAnalysisReceipt
	require.NoError(t, database.WithContext(ctx).Where("tenant_id = ? AND hub_id IN ?", 7, []int64{1, 2, 3}).Order("hub_id").Find(&previousReceipts).Error)
	next, err := repo.Claim(ctx, identity, 2, time.Minute, `{"agent_id":9}`)
	require.NoError(t, err)
	require.NotNil(t, next, "历史failed周期仍然阻塞新批次")
	require.NotEqual(t, failed.CycleID, next.CycleID)
	require.Equal(t, model.JSONStrings{"4", "5"}, next.MessageIDs)
	require.JSONEq(t, `{"agent_id":9}`, next.PolicyJSON)
	var snapshot map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(next.SnapshotJSON), &snapshot))
	var predecessor string
	require.NoError(t, json.Unmarshal(snapshot["superseded_failed_cycle_id"], &predecessor))
	require.Equal(t, failed.CycleID, predecessor)
	var preserved model.LeadAnalysisCycle
	require.NoError(t, database.WithContext(ctx).Where("tenant_id = ? AND cycle_id = ?", 7, failed.CycleID).Take(&preserved).Error)
	require.Equal(t, failed, preserved, "旧失败周期被改写")
	var receipts []model.LeadAnalysisReceipt
	require.NoError(t, database.WithContext(ctx).Where("tenant_id = ? AND hub_id IN ?", 7, []int64{1, 2, 3}).Order("hub_id").Find(&receipts).Error)
	require.Equal(t, previousReceipts, receipts, "冻结或缺源回执被误消费")
	var effects []model.LeadAnalysisEffect
	require.NoError(t, database.WithContext(ctx).Where("tenant_id = ?", 7).Find(&effects).Error)
	require.Equal(t, []model.LeadAnalysisEffect{checkpoint}, effects)
	err = repo.Complete(ctx, identity, failed.CycleID, failed.LeaseToken, &model.LeadMiningJudgement{TenantID: 7, JudgementID: failed.CycleID, EvidenceComplete: true}, "{}")
	require.True(t, errors.Is(err, ErrLeadAnalysisLeaseLost), "旧周期租约仍可提交: %v", err)
	var scope model.LeadAnalysisScope
	require.NoError(t, database.WithContext(ctx).Where("tenant_id = ? AND scope_id = ?", 7, next.ScopeID).Take(&scope).Error)
	require.Equal(t, next.CycleID, scope.ActiveCycleID)
}

func TestLeadAnalysisCycle_FailedCycleRetainsPointerWithoutEligibleBatch(t *testing.T) {
	for _, scenario := range []string{"no_pending", "missing_pending", "below_threshold", "active_lease", "backoff", "unknown_status", "effects_pending"} {
		t.Run(scenario, func(t *testing.T) {
			database, ctx, identity, repo, failed := failedLeadCycleFixture(t)
			if scenario != "no_pending" {
				leadCycleMessage(t, database, ctx, 3)
				require.NoError(t, repo.Register(ctx, identity, 3))
			}
			if scenario == "missing_pending" {
				require.NoError(t, database.WithContext(ctx).Unscoped().Where("tenant_id = ? AND id = ?", 7, 3).Delete(&model.MessageHub{}).Error)
			}
			updates := map[string]any{}
			switch scenario {
			case "active_lease":
				updates["lease_until"] = time.Now().Add(time.Hour)
			case "backoff":
				updates["due_at"] = time.Now().Add(time.Hour)
			case "unknown_status", "effects_pending":
				updates["status"] = scenario
			}
			if len(updates) != 0 {
				require.NoError(t, database.WithContext(ctx).Model(&failed).Where("tenant_id = ?", 7).Updates(updates).Error)
			}
			threshold := 1
			if scenario == "below_threshold" {
				threshold = 2
			}
			next, err := repo.Claim(ctx, identity, threshold, time.Minute, "{}")
			require.NoError(t, err)
			require.Nil(t, next, "不满足推进条件却建立新周期")
			var scope model.LeadAnalysisScope
			require.NoError(t, database.WithContext(ctx).Where("tenant_id = ? AND scope_id = ?", 7, failed.ScopeID).Take(&scope).Error)
			require.Equal(t, failed.CycleID, scope.ActiveCycleID)
			var count int64
			require.NoError(t, database.WithContext(ctx).Model(&model.LeadAnalysisCycle{}).Where("tenant_id = ?", 7).Count(&count).Error)
			require.EqualValues(t, 1, count)
		})
	}
}

func TestLeadAnalysisCycle_FailedCycleConcurrentReplacement(t *testing.T) {
	database, ctx, identity, repo, failed := failedLeadCycleFixture(t)
	for _, id := range []int64{3, 4} {
		leadCycleMessage(t, database, ctx, id)
		require.NoError(t, repo.Register(ctx, identity, id))
	}
	var workers sync.WaitGroup
	claims := make(chan *model.LeadAnalysisCycle, 8)
	claimErrors := make(chan error, 8)
	for index := 0; index < 8; index++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			cycle, err := repo.Claim(ctx, identity, 2, time.Minute, "{}")
			claims <- cycle
			claimErrors <- err
		}()
	}
	workers.Wait()
	close(claims)
	close(claimErrors)
	for err := range claimErrors {
		require.NoError(t, err)
	}
	claimed := 0
	for cycle := range claims {
		if cycle != nil {
			claimed++
			require.NotEqual(t, failed.CycleID, cycle.CycleID)
		}
	}
	require.Equal(t, 1, claimed, "并发恢复没有唯一领取新批次")
	var count int64
	require.NoError(t, database.WithContext(ctx).Model(&model.LeadAnalysisCycle{}).Where("tenant_id = ?", 7).Count(&count).Error)
	require.EqualValues(t, 2, count)
}

func TestLeadAnalysisCycle_FailedCycleReplacementRollsBackPointerFailure(t *testing.T) {
	database, ctx, identity, repo, failed := failedLeadCycleFixture(t)
	for _, id := range []int64{3, 4} {
		leadCycleMessage(t, database, ctx, id)
		require.NoError(t, repo.Register(ctx, identity, id))
	}
	injected := errors.New("注入活动指针更新失败")
	callbackName := "test:failed_cycle_scope_update"
	require.NoError(t, database.Callback().Update().Before("gorm:update").Register(callbackName, func(tx *gorm.DB) {
		if tx.Statement.Table == "lead_analysis_scopes" {
			tx.AddError(injected)
		}
	}))
	t.Cleanup(func() { require.NoError(t, database.Callback().Update().Remove(callbackName)) })
	next, err := repo.Claim(ctx, identity, 2, time.Minute, "{}")
	require.ErrorIs(t, err, injected)
	require.Nil(t, next)
	var scope model.LeadAnalysisScope
	require.NoError(t, database.WithContext(ctx).Where("tenant_id = ? AND scope_id = ?", 7, failed.ScopeID).Take(&scope).Error)
	require.Equal(t, failed.CycleID, scope.ActiveCycleID)
	var preserved model.LeadAnalysisCycle
	require.NoError(t, database.WithContext(ctx).Where("tenant_id = ? AND cycle_id = ?", 7, failed.CycleID).Take(&preserved).Error)
	require.Equal(t, failed, preserved)
	var cycles int64
	require.NoError(t, database.WithContext(ctx).Model(&model.LeadAnalysisCycle{}).Where("tenant_id = ?", 7).Count(&cycles).Error)
	require.EqualValues(t, 1, cycles, "新周期没有随指针失败回滚")
	var receipts []model.LeadAnalysisReceipt
	require.NoError(t, database.WithContext(ctx).Where("tenant_id = ? AND hub_id IN ?", 7, []int64{3, 4}).Find(&receipts).Error)
	require.Len(t, receipts, 2)
	for _, receipt := range receipts {
		require.Equal(t, "pending", receipt.State)
		require.Empty(t, receipt.CycleID)
	}
}

func TestLeadAnalysisCycle_FailedCycleRejectsForeignOrDeletedPending(t *testing.T) {
	for _, scenario := range []string{"foreign_tenant", "soft_deleted"} {
		t.Run(scenario, func(t *testing.T) {
			database, ctx, identity, repo, failed := failedLeadCycleFixture(t)
			if scenario == "foreign_tenant" {
				foreign := model.MessageHub{ID: 3, TenantID: 8, GroupCode: "qq", AccountID: "41", MsgID: "foreign-message", Direction: "inbound", MsgType: "text", Content: "foreign", IsGroup: true, GroupID: "group", ConversationID: "group"}
				require.NoError(t, database.WithContext(tenant.WithTenantID(ctx, 8)).Create(&foreign).Error)
			} else {
				leadCycleMessage(t, database, ctx, 3)
				require.NoError(t, database.WithContext(ctx).Where("tenant_id = ? AND id = ?", 7, 3).Delete(&model.MessageHub{}).Error)
			}
			receipt := model.LeadAnalysisReceipt{TenantID: 7, HubID: 3, Module: "lead", ScopeID: failed.ScopeID, State: "pending"}
			require.NoError(t, database.WithContext(ctx).Create(&receipt).Error)
			next, err := repo.Claim(ctx, identity, 1, time.Minute, "{}")
			require.NoError(t, err)
			require.Nil(t, next, "外租户或软删除消息被计入新周期")
			var preserved model.LeadAnalysisReceipt
			require.NoError(t, database.WithContext(ctx).Where("tenant_id = ? AND hub_id = ? AND module = ?", 7, 3, "lead").Take(&preserved).Error)
			require.Equal(t, "pending", preserved.State)
			require.Empty(t, preserved.CycleID)
			var scope model.LeadAnalysisScope
			require.NoError(t, database.WithContext(ctx).Where("tenant_id = ? AND scope_id = ?", 7, failed.ScopeID).Take(&scope).Error)
			require.Equal(t, failed.CycleID, scope.ActiveCycleID)
		})
	}
}
