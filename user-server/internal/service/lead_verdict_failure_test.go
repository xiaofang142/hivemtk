package service

import (
	"errors"
	"testing"

	"hivemtk-user/internal/model"

	"github.com/stretchr/testify/require"
)

func TestLeadVerdictFailure_BlocksNotificationAndSummary(t *testing.T) {
	for _, scenario := range []struct {
		name        string
		failure     error
		failedCall  int
		maxMessages int
	}{
		{name: "结构化输出错误", failure: errors.New("invalid structured output"), failedCall: 1, maxMessages: 20},
		{name: "空判定", failedCall: 1, maxMessages: 20},
		{name: "有效分块后出现空判定", failedCall: 2, maxMessages: 5},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			service, _, ctx, judgeContext, current := leadAnalysisBudgetFixture(t, 9)
			judge := &leadTwoLayerVerdictJudge{verdict: func(call int, chunk *LeadJudgeContext) (*LeadVerdict, error) {
				if call == scenario.failedCall {
					return nil, scenario.failure
				}
				return &LeadVerdict{IsLead: true, IntentType: "采购", EvidenceMsgIDs: []string{chunk.Messages[0].MessageID}}, nil
			}}
			summary := &leadTwoLayerSummaryGenerator{}
			service.judge, service.summaryGenerator = judge, summary
			budget := LeadAnalysisBudget{MaxMessages: scenario.maxMessages, MaxInputBytes: 18000, ReserveBytes: 2000}
			result, err := service.judgeLeadAnalysisContextTwoLayer(ctx, &model.LeadMiningConfig{}, judgeContext, current, budget)
			require.NoError(t, err)
			require.GreaterOrEqual(t, len(judge.calls), scenario.failedCall, "必须执行到故障分块")
			require.NotNil(t, result)
			require.Contains(t, result.MissingInfo, leadMissingInfoL2Unavailable)
			require.True(t, result.Degraded, "任一分块判定失败都应令整轮降级")
			require.False(t, leadSideEffectsEligible(result), "降级判定不得触发销售副作用")
			require.NotEqual(t, "new", classifyLeadStatus(result), "降级判定不得成为可通知的新线索")
			require.Equal(t, "candidate", promoteStatus("candidate", result), "已有候选不能因判定失败而转正")
			require.Zero(t, summary.calls, "降级判定不应生成销售摘要")
		})
	}
}

func TestLeadVerdictFailure_PreviousFallbackCannotSelectCustomer(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		group bool
		ids   model.JSONStrings
	}{
		{name: "旧私聊兜底无证据"},
		{name: "旧群聊合并结果含正常分块证据", group: true, ids: model.JSONStrings{"hub:9"}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			message := model.MessageHub{ID: 9, SenderID: "buyer", Direction: "inbound", IsGroup: scenario.group}
			judgement := &LeadJudgement{IsLead: true, IntentScore: 40, ScoreRubricVersion: leadTwoLayerRubricVersion,
				MissingInfo: []string{leadMissingInfoL2Unavailable}, EvidenceMsgIDs: scenario.ids}
			frozen := leadCycleResult{Hub: message, Judgement: judgement,
				Context: &LeadJudgeContext{Evidence: &LeadEvidenceSnapshot{Messages: []model.MessageHub{message}}}}
			require.Nil(t, leadCycleSubject(frozen), "缺少降级标记的旧兜底也不得自动归属客户")
			require.NotEqual(t, "new", classifyLeadStatus(judgement))
			judgement.MissingInfo = nil
			require.NotNil(t, leadCycleSubject(frozen), "同分正常判定应保留原有归属行为")
			require.Equal(t, "new", classifyLeadStatus(judgement), "有效低分判定仍按原规则处理")
		})
	}
}

func TestLeadVerdictFailure_PersistedFallbackCannotNotifyOrSelectSubject(t *testing.T) {
	judgement := leadCandidateFallbackJudgement(LeadRecallResult{
		Matched:  true,
		Evidence: []LeadRecallEvidence{{Route: "keyword", Keyword: "采购", MessageID: "hub:9"}},
	}, errors.New("invalid structured output"))
	require.True(t, judgement.IsLead, "降级结果保留召回信号供重试诊断")
	require.True(t, leadVerdictUnavailable(judgement), "结构化输出失败必须标记为不可用")
	require.True(t, judgement.Degraded, "不完整判定必须显式降级")
	require.False(t, leadSideEffectsEligible(judgement), "失败判定不能开启销售副作用")
	require.Empty(t, classifyLeadStatus(judgement), "失败判定不能归类为新线索")
	require.Equal(t, "following", promoteStatus("following", judgement), "失败判定不能推进现有状态")
	hub := model.MessageHub{ID: 9, SenderID: "buyer", Direction: "inbound"}
	result := leadCycleResult{Hub: hub, Judgement: judgement,
		Context: &LeadJudgeContext{Evidence: &LeadEvidenceSnapshot{Messages: []model.MessageHub{hub}}}}
	require.Nil(t, leadCycleSubject(result), "失败结果不能归属客户")
	judgement = &LeadJudgement{IsLead: true, IntentScore: 40, MissingInfo: []string{leadMissingInfoL2Unavailable},
		EvidenceMsgIDs: model.JSONStrings{"hub:9"}}
	require.True(t, leadVerdictUnavailable(judgement), "旧数据由 l2_unavailable 判定失败")
	require.Empty(t, classifyLeadStatus(judgement), "旧失败数据不能归类为新线索")
	require.Nil(t, leadCycleSubject(leadCycleResult{Hub: hub, Judgement: judgement,
		Context: &LeadJudgeContext{Evidence: &LeadEvidenceSnapshot{Messages: []model.MessageHub{hub}}}}))
}
