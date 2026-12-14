package service

import (
	"strings"

	agentcontext "hivemtk-user/internal/aiagent/context"
	"hivemtk-user/internal/aiagent/llm"
)

func salesGenerateDispatchCallContext(req *SalesRequest, step string) (sessionRef, idempotencyKey string) {
	if req == nil {
		return "", ""
	}
	sessionRef = strings.TrimSpace(req.BusLLMSessionID)
	messageID := strings.TrimSpace(req.MessageID)
	if view := req.ContextView; view != nil {
		if key := validatedLLMSessionRef(view, view.Scope.BusLLMSessionID); key != "" {
			sessionRef = key
		}
		if id := strings.TrimSpace(view.Current.MessageID); id != "" {
			messageID = id
		}
	}
	if messageID == "" {
		messageID = strings.TrimSpace(req.SessionID)
	}
	if messageID == "" {
		return sessionRef, ""
	}
	return sessionRef, llm.BuildRequestIdempotencyKey(messageID, string(agentcontext.ExecutionScenarioSalesGenerate), step)
}

func salesGenerateHistoryMessages(view *agentcontext.AgentConversationContext) []llm.ChatMessage {
	if view == nil || len(view.Recent) == 0 {
		return nil
	}
	out := make([]llm.ChatMessage, 0, len(view.Recent))
	for _, msg := range view.Recent {
		if !msg.Visibility.IsProven() {
			continue
		}
		if msg.Visibility == agentcontext.VisibilityPrivate && msg.SenderID != view.Current.SenderID {
			continue
		}
		role := strings.ToLower(strings.TrimSpace(msg.Role))
		switch role {
		case "assistant", "ai", "agent", "bot":
			role = "assistant"
		case "system":
			continue
		default:
			role = "user"
		}
		var sb strings.Builder
		if msg.MessageID != "" {
			sb.WriteString("[")
			sb.WriteString(msg.MessageID)
			sb.WriteString("] ")
		}
		if msg.SenderID != "" {
			sb.WriteString(msg.SenderID)
			sb.WriteString("：")
		}
		sb.WriteString(msg.Content)
		out = append(out, llm.ChatMessage{Role: role, Content: sb.String()})
	}
	if len(out) > 8 {
		out = out[len(out)-8:]
	}
	return out
}

func salesGeneratePlainDispatchRequest(req *SalesRequest, scenario llm.DispatchScenario, prompt, systemPrompt string) llm.DispatchRequest {
	result := llm.DispatchRequest{
		Scenario:     scenario,
		Model:        salesGenerateAgentModel(req),
		Prompt:       prompt,
		SystemPrompt: systemPrompt,
	}
	if req.Config != nil {
		result.MaxTokens = req.Config.MaxTokens
		result.Temperature = req.Config.Temperature
		result.TopP = req.Config.TopP
		result.FrequencyPenalty = req.Config.FrequencyPenalty
		result.PresencePenalty = req.Config.PresencePenalty
	}
	if req.ContextView == nil && strings.TrimSpace(req.BusLLMSessionID) == "" {
		result.CacheKey = llm.CacheKeyWithSystem(scenario, systemPrompt, prompt)
		result.CacheTTL = 3600
		return result
	}
	sessionRef, idem := salesGenerateDispatchCallContext(req, "generate")
	result.ExecutionScenarioID = string(agentcontext.ExecutionScenarioSalesGenerate)
	result.LLMSessionRef = sessionRef
	result.RequestIdempotencyKey = idem
	result.StrictOutput = true
	return result
}

func salesGenerateAgentModel(req *SalesRequest) string {
	if req == nil || req.AgentContext == nil {
		return ""
	}
	return strings.TrimSpace(req.AgentContext.LLMModel)
}

func salesGenerateRetryMaxTokens(current int, finishReason, content string, retried bool) (int, bool) {
	if retried || finishReason != "length" || strings.TrimSpace(content) == "" {
		return current, true
	}
	next := current * 2
	if next <= current {
		return current, true
	}
	return next, false
}
