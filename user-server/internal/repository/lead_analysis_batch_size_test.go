package repository

import (
	"strconv"
	"testing"
	"time"

	"hivemtk-user/internal/model"

	"github.com/stretchr/testify/require"
)

func TestLeadAnalysisClaim_BatchSizeFollowsThresholdWhenBacklogExceeds(t *testing.T) {
	database, ctx, identity, repo := leadCycleFixture(t)
	const threshold = 20
	total := 120
	for id := 1; id <= total; id++ {
		leadCycleMessage(t, database, ctx, int64(id))
		require.NoError(t, repo.Register(ctx, identity, int64(id)))
	}

	cycle, err := repo.Claim(ctx, identity, threshold, time.Minute, `{"agent_id":8}`)
	require.NoError(t, err)
	require.NotNil(t, cycle)
	require.Len(t, cycle.MessageIDs, threshold,
		"积压超过阈值时必须按阈值截断；否则单个周期吃掉全部积压，分块串行调用无法在父超时内完成")

	var frozen, pending int64
	require.NoError(t, database.WithContext(ctx).Model(&model.LeadAnalysisReceipt{}).
		Where("tenant_id = ? AND state = ?", 7, "frozen").Count(&frozen).Error)
	require.EqualValues(t, threshold, frozen)
	require.NoError(t, database.WithContext(ctx).Model(&model.LeadAnalysisReceipt{}).
		Where("tenant_id = ? AND state = ? AND cycle_id = ?", 7, "pending", "").Count(&pending).Error)
	require.EqualValues(t, total-threshold, pending, "剩余积压留在 pending 交给后续周期")
}

func TestLeadAnalysisClaim_BacklogDrainsInThresholdSizedBatches(t *testing.T) {
	database, ctx, identity, repo := leadCycleFixture(t)
	const threshold = 20
	total := 65
	for id := 1; id <= total; id++ {
		leadCycleMessage(t, database, ctx, int64(id))
		require.NoError(t, repo.Register(ctx, identity, int64(id)))
	}

	first, err := repo.Claim(ctx, identity, threshold, time.Minute, `{"agent_id":8}`)
	require.NoError(t, err)
	require.NotNil(t, first)
	require.Len(t, first.MessageIDs, threshold)
	require.Equal(t, "1", first.MessageIDs[0], "必须先消费最老的消息")
	require.Equal(t, strconv.Itoa(threshold), first.MessageIDs[threshold-1])

	require.NoError(t, repo.Complete(ctx, identity, first.CycleID, first.LeaseToken,
		&model.LeadMiningJudgement{EvidenceComplete: true, ContextJSON: "{}", ResultJSON: "{}"}, "{}"))

	second, err := repo.Claim(ctx, identity, threshold, time.Minute, `{"agent_id":8}`)
	require.NoError(t, err)
	require.NotNil(t, second)
	require.Len(t, second.MessageIDs, threshold)
	require.Equal(t, strconv.Itoa(threshold+1), second.MessageIDs[0], "下一批必须接着消费")
}
