//go:build integration

package service

import (
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"

	"github.com/stretchr/testify/require"
)

func TestLeadVerdictRetry_OnlySuccessfulRetryConsumesReceiptsAndEnqueuesOnce(t *testing.T) {
	for _, scenario := range []struct {
		name    string
		group   bool
		failure error
	}{
		{name: "私聊结构化输出错误", failure: errors.New("invalid structured output")},
		{name: "群聊空判定", group: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			service, _, database, ctx := cycleServiceFixture(t, &model.Customer{}, &model.Clue{}, &model.LeadNotifyOutbox{})
			service.twoLayer = true
			judge := &leadTwoLayerVerdictJudge{verdict: func(int, *LeadJudgeContext) (*LeadVerdict, error) {
				return nil, scenario.failure
			}}
			service.judge = judge
			service.custRepo = repository.NewCustomerRepository()
			service.clueRepo = repository.NewClueRepositoryWithDB(database)
			notifier := &cycleDurableNotifier{repo: repository.NewLeadNotifyRepository(database)}
			service.notifier = notifier
			first := cycleServiceMessage(t, database, ctx, 1, scenario.group)
			require.NoError(t, service.processCycle(ctx, first))
			require.Empty(t, judge.calls)
			second := cycleServiceMessage(t, database, ctx, 4, scenario.group)
			err := service.processCycle(ctx, second)
			require.Len(t, judge.calls, 1, "应由第二条消息触发一次二层判断")
			require.Zero(t, notifier.calls, "二层判定失败时不应向负责人入队")
			require.Error(t, err, "失败周期必须交还重试")
			require.ErrorIs(t, err, errLeadAnalysisUpstreamRetryable, "判定不可用应使用上游退避策略")
			var cycle model.LeadAnalysisCycle
			require.NoError(t, database.WithContext(ctx).First(&cycle).Error)
			require.Equal(t, "running", cycle.Status)
			require.True(t, cycle.DueAt.After(cycle.LeaseUntil), "故障周期应退避重试")
			require.NoError(t, service.processCycle(ctx, second))
			require.Len(t, judge.calls, 1, "退避期间重复消息不能再次触发判定")
			var receipts int64
			require.NoError(t, database.WithContext(ctx).Model(&model.LeadAnalysisReceipt{}).Where("cycle_id = ? AND state = ?", cycle.CycleID, "frozen").Count(&receipts).Error)
			require.EqualValues(t, 2, receipts, "失败不得消费收据")
			for _, entity := range []any{&model.LeadMiningJudgement{}, &model.LeadAnalysisEffect{}, &model.Customer{}, &model.Clue{}, &model.LeadNotifyOutbox{}} {
				var count int64
				require.NoError(t, database.WithContext(ctx).Model(entity).Count(&count).Error)
				require.Zero(t, count, "判定失败不应创建 %T", entity)
			}

			judge.verdict = nil
			require.NoError(t, database.WithContext(ctx).Model(&model.LeadAnalysisCycle{}).Where("cycle_id = ?", cycle.CycleID).Update("due_at", time.Now().Add(-time.Second)).Error)
			require.NoError(t, service.processCycle(ctx, second))
			require.NoError(t, service.processCycle(ctx, second))
			require.Len(t, judge.calls, 2)
			require.Equal(t, judge.calls[0].JudgementID, judge.calls[1].JudgementID, "重试应复用冻结周期")
			require.NoError(t, database.WithContext(ctx).First(&cycle, "cycle_id = ?", cycle.CycleID).Error)
			require.Equal(t, "completed", cycle.Status)
			require.NoError(t, database.WithContext(ctx).Model(&model.LeadAnalysisReceipt{}).Where("cycle_id = ? AND state = ?", cycle.CycleID, "consumed").Count(&receipts).Error)
			require.EqualValues(t, 2, receipts)
			require.Equal(t, 1, notifier.calls)
			require.Zero(t, notifier.inlineCalls)
			var notifications []model.LeadNotifyOutbox
			require.NoError(t, database.WithContext(ctx).Find(&notifications).Error)
			require.Len(t, notifications, 1, "成功重试后重复触发也只应入队一次")
			clue, err := service.clueRepo.GetByID(ctx, notifications[0].ClueID)
			require.NoError(t, err)
			require.Equal(t, "1", clue.MessageID, "应按成功重试时的引用证据归档")
			require.NotEmpty(t, clue.CustomerID)
			require.Equal(t, clue.CustomerID, notifications[0].CustomerID)
		})
	}
}
