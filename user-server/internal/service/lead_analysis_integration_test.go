package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"hivemtk-user/internal/model"

	"github.com/stretchr/testify/require"
)

type cycleReactCaptureJudge struct {
	cycleCaptureJudge
	tasks     []LeadReactTask
	taskFound []bool
	failAt    int
}

func (j *cycleReactCaptureJudge) JudgeWithContext(ctx context.Context, in *LeadJudgeContext) (*LeadJudgement, error) {
	task, ok := leadReactTaskFromContext(ctx)
	j.tasks, j.taskFound = append(j.tasks, task), append(j.taskFound, ok)
	if j.failAt > 0 && len(j.tasks) == j.failAt {
		return nil, errors.New("frozen chunk interrupted")
	}
	return j.cycleCaptureJudge.JudgeWithContext(ctx, in)
}

func TestLeadAnalysisProcess_FrozenChunksShareReactAndDetectionCoverage(t *testing.T) {
	svc, _, database, ctx := cycleServiceFixture(t)
	judge := &cycleReactCaptureJudge{}
	svc.judge = judge
	svc.messageGate = &AccountMessageGate{resolve: func(context.Context, AccountMessageScope) (*model.ChannelAccount, error) {
		return &model.ChannelAccount{ID: 91, TenantID: 7, ChannelID: 3, Status: 1,
			GroupLeadEnabled: true, GroupLeadMessageThreshold: 25, LeadMiningAgentID: uintPtr(9)}, nil
	}}
	detected := map[string]bool{}
	svc.hitsProvider = func(_ context.Context, in DetectionInput) ([]model.LeadMiningHit, error) {
		for _, message := range in.Messages {
			var payload leadAnalysisMessagePayload
			if err := json.Unmarshal([]byte(message.Content), &payload); err != nil {
				return nil, err
			}
			if payload.MessageID != message.MessageID || payload.Text == "" || payload.LowTrustMetadata["nickname"] == "" {
				return nil, fmt.Errorf("frozen source metadata missing")
			}
			detected[message.MessageID] = true
		}
		return []model.LeadMiningHit{{Type: "keyword", Complete: true}}, nil
	}
	for id := uint(1); id <= 25; id++ {
		require.NoError(t, svc.processCycle(ctx, cycleServiceMessage(t, database, ctx, id, true)))
	}
	require.Len(t, detected, 25)
	require.Greater(t, len(judge.contexts), 1)
	for i, task := range judge.tasks {
		require.True(t, judge.taskFound[i], "every judgement must receive the frozen React task")
		require.Len(t, task.Messages, len(judge.contexts[i].Messages))
		for index, message := range task.Messages {
			require.Equal(t, judge.contexts[i].Messages[index].Content, message.Content)
			require.Equal(t, judge.contexts[i].Messages[index].MessageID, message.MessageID)
		}
	}
	var cycle model.LeadAnalysisCycle
	require.NoError(t, database.WithContext(ctx).First(&cycle).Error)
	require.Equal(t, "completed", cycle.Status)
	var result leadCycleResult
	require.NoError(t, json.Unmarshal([]byte(cycle.ResultJSON), &result))
	require.Len(t, result.Context.Messages, 25)
	require.Len(t, result.Context.Evidence.RealMessageIDs(), 25)
	require.Contains(t, result.Context.Rule.SystemDescription, leadAnalysisMetadataInstruction)
}

func TestLeadAnalysisProcess_FailedChunkRetainsEntireCycleForRestart(t *testing.T) {
	svc, _, database, ctx := cycleServiceFixture(t)
	judge := &cycleReactCaptureJudge{failAt: 2}
	svc.judge = judge
	svc.messageGate = &AccountMessageGate{resolve: func(context.Context, AccountMessageScope) (*model.ChannelAccount, error) {
		return &model.ChannelAccount{ID: 91, TenantID: 7, ChannelID: 3, Status: 1,
			GroupLeadEnabled: true, GroupLeadMessageThreshold: 25, LeadMiningAgentID: uintPtr(9)}, nil
	}}
	var last *model.MessageHub
	for id := uint(1); id <= 25; id++ {
		last = cycleServiceMessage(t, database, ctx, id, true)
		err := svc.processCycle(ctx, last)
		if id < 25 {
			require.NoError(t, err)
		} else {
			require.ErrorContains(t, err, "frozen chunk interrupted")
		}
	}
	var count int64
	require.NoError(t, database.WithContext(ctx).Model(&model.LeadAnalysisReceipt{}).Where("state = ?", "consumed").Count(&count).Error)
	require.Zero(t, count)
	var cycle model.LeadAnalysisCycle
	require.NoError(t, database.WithContext(ctx).First(&cycle).Error)
	require.Equal(t, "running", cycle.Status)
	var snapshot model.LeadAnalysisSnapshot
	require.NoError(t, json.Unmarshal([]byte(cycle.SnapshotJSON), &snapshot))
	require.Len(t, snapshot.CycleMessageIDs, 25)
	judge.failAt = 0
	require.NoError(t, database.WithContext(ctx).Model(&model.LeadAnalysisCycle{}).Where("cycle_id = ?", cycle.CycleID).Update("due_at", time.Now().Add(-time.Second)).Error)
	restarted := &Service{cycleRepo: svc.cycleRepo, hubRepo: svc.hubRepo, judge: judge, cfgRepo: svc.cfgRepo,
		ruleService: svc.ruleService, messageGate: svc.messageGate, hitsProvider: svc.hitsProvider,
		configResolver: svc.configResolver}
	require.NoError(t, restarted.processCycle(ctx, last))
	require.NoError(t, database.WithContext(ctx).First(&cycle, "cycle_id = ?", cycle.CycleID).Error)
	require.Equal(t, "completed", cycle.Status)
	require.NoError(t, database.WithContext(ctx).Model(&model.LeadAnalysisReceipt{}).Where("state = ?", "consumed").Count(&count).Error)
	require.EqualValues(t, 25, count)
}
