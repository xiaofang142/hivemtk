package service

import (
	"fmt"

	agentcontext "hivemtk-user/internal/aiagent/context"
	"hivemtk-user/internal/aiagent/llm"
)

// leadJudgeMaxTokens 二次判定输出预算。判定 JSON 字段多于单路检测，
// 且系统提示里带三路证据与群成员统计；同样要容下推理型模型的思考文本。
const leadJudgeMaxTokens = 3072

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
