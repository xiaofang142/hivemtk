package service

import (
	"fmt"

	agentcontext "hivemtk-user/internal/aiagent/context"
	"hivemtk-user/internal/aiagent/llm"
)

// leadJudgeMaxTokens 二次判定输出预算。
//
// 判定输出是一段结构化 JSON（含理由与证据 id），2048 足够；真正要限制输出预算的
// 是关思考（DisableThinking）而不是靠预留硬扛——推理型模型会先把预算耗在思考文本上。
// 输入侧不设顾虑：deepseek-v4.1-flash-1017 是 1M 上下文 / 384K 输出，
// 已登记在 knownProviderModels，判定请求（约 10KB）占用可以忽略。
const leadJudgeMaxTokens = 2048

func filterLeadJudgeMessages(msgs []DetectionMessage, view *agentcontext.AgentConversationContext) []DetectionMessage {
	if view == nil {
		out := make([]DetectionMessage, 0, len(msgs))
		return append(out, msgs...)
	}
	allowed := leadDetectionAllowedMessages(DetectionInput{ContextView: view})
	out := make([]DetectionMessage, 0, len(msgs))
	for _, msg := range msgs {
		if !allowed[msg.MessageID] {
			continue
		}
		out = append(out, msg)
	}
	return out
}

func leadJudgeMessagesWithEvidence(jctx *LeadJudgeContext) []llm.ChatMessage {
	msgs := filterLeadJudgeMessages(jctx.Messages, jctx.ContextView)
	out := make([]llm.ChatMessage, 0, len(msgs))
	for _, m := range msgs {
		role := "user"
		if m.Role == "assistant" || m.Role == "self" {
			role = "assistant"
		}
		content := fmt.Sprintf("[msg id=%s|sender=%s] %s", m.MessageID, m.SenderID, m.Content)
		out = append(out, llm.ChatMessage{Role: role, Content: content})
	}
	return out
}

func leadJudgeDispatchRequest(jctx *LeadJudgeContext, messages []llm.ChatMessage) llm.DispatchRequest {
	sessionRef, idempotencyKey := intentDispatchCallContext(jctx.ContextView, string(agentcontext.ExecutionScenarioLeadJudge), "judge")
	return llm.DispatchRequest{
		Scenario:              llm.ScenarioLowCost,
		SystemPrompt:          buildLeadJudgeSystemPrompt(jctx),
		Messages:              messages,
		MaxTokens:             leadJudgeMaxTokens,
		Temperature:           0.2,
		JSONMode:              true,
		ExecutionScenarioID:   string(agentcontext.ExecutionScenarioLeadJudge),
		LLMSessionRef:         sessionRef,
		RequestIdempotencyKey: idempotencyKey,
		StrictOutput:          true,
		DisableThinking:       true,
	}
}
