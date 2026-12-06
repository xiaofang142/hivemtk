package service

import (
	"fmt"
	"strings"

	agentcontext "hivemtk-user/internal/aiagent/context"
	"hivemtk-user/internal/aiagent/llm"
)

// leadDetectMaxTokens 单路检测的输出预算。
//
// 检测输出只有十几个 JSON 字段，但上游若不支持关思考，思考文本会先占住预算
// （线上实测 reasoning_len=2323）。取 2048 是上限而非下限：未知模型能力表默认
// ContextWindow=8192，输出预留直接从窗口里扣，再大就会挤掉输入侧证据。
// 主力手段仍是 DisableThinking；这里是"关不掉时也不至于截断"的兜底。
const leadDetectMaxTokens = 2048

func LeadDetectionContextSignals(in DetectionInput) IntentContextSignals {
	text := ""
	if in.ContextView != nil {
		text = in.ContextView.Current.Content
	}
	if strings.TrimSpace(text) == "" && len(in.Messages) > 0 {
		text = in.Messages[len(in.Messages)-1].Content
	}
	return BuildIntentContextSignals(text, in.ContextView)
}

func leadDetectionResolvedContent(in DetectionInput, msg DetectionMessage) string {
	if in.ContextView == nil || msg.MessageID != in.ContextView.Current.MessageID {
		return msg.Content
	}
	resolved := LeadDetectionContextSignals(in).ResolvedText
	if strings.TrimSpace(resolved) == "" {
		return msg.Content
	}
	return resolved
}

func BuildLeadDetectionMessages(in DetectionInput) []llm.ChatMessage {
	visible := leadDetectionVisibleMessages(in)
	out := make([]llm.ChatMessage, 0, len(visible))
	for _, msg := range visible {
		role := "user"
		if msg.Role == "assistant" || msg.Role == "self" {
			role = "assistant"
		}
		content := leadDetectionResolvedContent(in, msg)
		header := fmt.Sprintf("[msg id=%s|sender=%s|role=%s] ", msg.MessageID, msg.SenderID, msg.Role)
		out = append(out, llm.ChatMessage{Role: role, Content: header + content})
	}
	return out
}

func leadDetectionVisibleMessages(in DetectionInput) []DetectionMessage {
	allowed := leadDetectionAllowedMessages(in)
	out := make([]DetectionMessage, 0, len(in.Messages))
	for _, msg := range in.Messages {
		if !allowed[msg.MessageID] {
			continue
		}
		out = append(out, msg)
	}
	return out
}

func leadDetectionAllowedMessages(in DetectionInput) map[string]bool {
	out := make(map[string]bool)
	if in.ContextView == nil {
		for _, msg := range in.Messages {
			out[msg.MessageID] = true
		}
		return out
	}
	check := func(msg agentcontext.ContextMessage) {
		if !msg.Visibility.IsProven() || strings.TrimSpace(msg.Content) == "" {
			return
		}
		if msg.Visibility == agentcontext.VisibilityPrivate {
			if msg.SenderID != in.ContextView.Current.SenderID {
				return
			}
		}
		out[msg.MessageID] = true
	}
	check(in.ContextView.Current)
	for _, msg := range in.ContextView.Recent {
		check(msg)
	}
	return out
}

func leadDetectionDispatchRequest(in DetectionInput, system string, messages []llm.ChatMessage) llm.DispatchRequest {
	sessionRef, idempotencyKey := intentDispatchCallContext(in.ContextView, string(agentcontext.ExecutionScenarioLeadDetect), "detect")
	contextBlock := BuildIntentContextBlock(in.ContextView)
	if contextBlock != "" {
		system = strings.TrimSpace(system) + "\n" + contextBlock
	}
	return llm.DispatchRequest{
		Scenario:              llm.ScenarioLowCost,
		SystemPrompt:          system,
		Messages:              messages,
		MaxTokens:             leadDetectMaxTokens,
		Temperature:           0.2,
		JSONMode:              true,
		ExecutionScenarioID:   string(agentcontext.ExecutionScenarioLeadDetect),
		LLMSessionRef:         sessionRef,
		RequestIdempotencyKey: idempotencyKey,
		StrictOutput:          true,
		DisableThinking:       true,
	}
}

func validateDetectionEvidenceIDs(ids []string, allowed map[string]struct{}) []string {
	out := make([]string, 0, len(ids))
	seen := make(map[string]bool)
	for _, id := range ids {
		if _, ok := allowed[id]; !ok || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}
