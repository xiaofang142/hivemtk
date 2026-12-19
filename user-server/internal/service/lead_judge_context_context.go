package service

import (
	"fmt"
	"strings"

	agentcontext "hivemtk-user/internal/aiagent/context"
	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/model"
)

// leadJudgeMaxTokens 二次判定输出预算。
//
// 判定输出是一段结构化 JSON（含理由与证据 id），2048 足够；真正要限制输出预算的
// 是关思考（DisableThinking）而不是靠预留硬扛——推理型模型会先把预算耗在思考文本上。
// 输入侧不设顾虑：deepseek-v4.1-flash-1017 是 1M 上下文 / 384K 输出，
// 已登记在 knownProviderModels，判定请求（约 10KB）占用可以忽略。
const leadJudgeMaxTokens = 4096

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
		if jctx.IsGroup {
			content = fmt.Sprintf("[%s:%s] %s", leadGroupRoleOf(jctx.Conversation, m.SenderID), m.SenderID, content)
		}
		out = append(out, llm.ChatMessage{Role: role, Content: content})
	}
	return out
}

func leadGroupRoleOf(conversation *model.ConversationContext, senderID string) string {
	if conversation == nil {
		return "unknown"
	}
	role := strings.ToLower(strings.TrimSpace(conversation.MemberRoles[senderID]))
	if role == "" {
		return "unknown"
	}
	return role
}

func (jctx *LeadJudgeContext) preferredModel() string {
	if jctx.AgentSnapshot == nil {
		return ""
	}
	return strings.TrimSpace(jctx.AgentSnapshot.Model)
}

func leadJudgeDispatchRequest(jctx *LeadJudgeContext, messages []llm.ChatMessage) llm.DispatchRequest {
	sessionRef, idempotencyKey := intentDispatchCallContext(jctx.ContextView, string(agentcontext.ExecutionScenarioLeadJudge), "judge")
	return llm.DispatchRequest{
		Scenario:              llm.ScenarioLowCost,
		Model:                 jctx.preferredModel(),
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
