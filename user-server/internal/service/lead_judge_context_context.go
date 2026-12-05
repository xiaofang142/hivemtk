package service

import (
	"fmt"

	agentcontext "hivemtk-user/internal/aiagent/context"
	"hivemtk-user/internal/aiagent/llm"
)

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
		MaxTokens:             1024,
		Temperature:           0.2,
		JSONMode:              true,
		ExecutionScenarioID:   string(agentcontext.ExecutionScenarioLeadJudge),
		LLMSessionRef:         sessionRef,
		RequestIdempotencyKey: idempotencyKey,
		StrictOutput:          true,
	}
}
