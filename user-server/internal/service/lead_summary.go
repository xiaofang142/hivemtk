package service

import (
	"context"
	"fmt"
	"strings"

	agentcontext "hivemtk-user/internal/aiagent/context"
	"hivemtk-user/internal/aiagent/llm"
)

type LeadClueSummary struct {
	Summary  string   `json:"summary"`
	Keywords []string `json:"keywords"`
}

type LeadClueSummaryGenerator interface {
	Summarize(ctx context.Context, jctx *LeadJudgeContext, judgement *LeadJudgement) (*LeadClueSummary, error)
}

type dispatcherLeadSummaryGenerator struct{}

func (g *dispatcherLeadSummaryGenerator) Summarize(ctx context.Context, jctx *LeadJudgeContext, judgement *LeadJudgement) (*LeadClueSummary, error) {
	if jctx == nil || judgement == nil {
		return nil, fmt.Errorf("线索摘要上下文为空")
	}
	dispatcher := llm.GetGlobalDispatcher()
	if dispatcher == nil {
		return nil, fmt.Errorf("llm dispatcher 未初始化")
	}
	sessionRef, idempotencyKey := intentDispatchCallContext(jctx.ContextView, string(agentcontext.ExecutionScenarioLeadJudge), "summary")
	req := llm.DispatchRequest{
		Scenario:              llm.ScenarioLowCost,
		SystemPrompt:          buildLeadSummarySystemPrompt(jctx, judgement),
		Messages:              leadJudgeMessagesWithEvidence(jctx),
		MaxTokens:             1024,
		Temperature:           0.2,
		JSONMode:              true,
		ExecutionScenarioID:   string(agentcontext.ExecutionScenarioLeadJudge),
		LLMSessionRef:         sessionRef,
		RequestIdempotencyKey: idempotencyKey,
		StrictOutput:          true,
		DisableThinking:       true,
	}
	var summary LeadClueSummary
	if _, err := dispatcher.DispatchStructured(ctx, req, &summary); err != nil {
		return nil, err
	}
	summary.Summary = strings.TrimSpace(summary.Summary)
	summary.Keywords = dedupeLeadNotifyWords(summary.Keywords)
	return &summary, nil
}

func buildLeadSummarySystemPrompt(jctx *LeadJudgeContext, judgement *LeadJudgement) string {
	var b strings.Builder
	b.WriteString("你是企业私域的线索摘要助手。判定已经完成，你的输出只用于线索展示与通知，不得改变判定结论。\n")
	if jctx.Rule != nil {
		if description := strings.TrimSpace(jctx.Rule.SystemDescription); description != "" {
			b.WriteString("【发掘规则】" + description + "\n")
		}
	}
	if jctx.AgentSnapshot != nil {
		if persona := strings.TrimSpace(jctx.AgentSnapshot.LeadAgentPersona); persona != "" {
			b.WriteString("【线索发现智能体人设】" + persona + "\n")
		}
	}
	b.WriteString(fmt.Sprintf("【判定结论】is_lead=%t intent_type=%s urgency=%s score=%d rubric=%s\n",
		judgement.IsLead, judgement.IntentType, judgement.Urgency, judgement.IntentScore, judgement.ScoreRubricVersion))
	if strings.TrimSpace(judgement.Summary) != "" {
		b.WriteString("【判定摘要】" + strings.TrimSpace(judgement.Summary) + "\n")
	}
	if len(judgement.MissingInfo) > 0 {
		b.WriteString("【缺失信息】" + strings.Join(judgement.MissingInfo, "、") + "\n")
	}
	b.WriteString("请基于对话原文生成一句话线索摘要和用于检索/展示的关键词。\n")
	b.WriteString("输出严格 JSON：{\"summary\":\"一句话线索摘要（含客户诉求、场景、预算等要点）\",\"keywords\":[\"关键词\"]}。只输出 JSON，不要额外解释。")
	return b.String()
}
