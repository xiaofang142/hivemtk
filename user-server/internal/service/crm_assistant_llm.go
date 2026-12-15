package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"hivemtk-user/internal/aiagent/llm"
)

type crmAssistantStructuredDispatcher interface {
	DispatchStructured(ctx context.Context, req llm.DispatchRequest, schema any) (*llm.DispatchResult, error)
}

type crmAssistantModelOutput struct {
	Answer       string   `json:"answer"`
	EvidenceRefs []string `json:"evidence_refs"`
}

type CRMAssistantLLMModel struct {
	dispatcher crmAssistantStructuredDispatcher
}

func NewCRMAssistantLLMModel(dispatchers ...crmAssistantStructuredDispatcher) *CRMAssistantLLMModel {
	if len(dispatchers) > 0 && dispatchers[0] != nil {
		return &CRMAssistantLLMModel{dispatcher: dispatchers[0]}
	}
	return &CRMAssistantLLMModel{dispatcher: llm.GetGlobalDispatcher()}
}

func crmAssistantModelPrompt(question string, evidence []CRMAssistantEvidence) (string, error) {
	items := make([]map[string]string, 0, len(evidence))
	for _, item := range evidence {
		items = append(items, map[string]string{
			"ref": item.Ref, "source": item.Source, "account_id": item.AccountID,
			"snippet": truncateCRMText(item.Snippet, 200),
		})
	}
	encoded, err := json.Marshal(items)
	if err != nil {
		return "", err
	}
	return "员工问题：" + truncateCRMText(question, 500) + "\n可引用证据：" + string(encoded), nil
}

func (m *CRMAssistantLLMModel) Answer(ctx context.Context, question string, evidence []CRMAssistantEvidence) (string, []string, error) {
	if m == nil || m.dispatcher == nil {
		return "", nil, errors.New("模型调度器未装配")
	}
	if len(evidence) == 0 {
		return "", nil, errors.New("无授权证据不生成回答")
	}
	prompt, err := crmAssistantModelPrompt(question, evidence)
	if err != nil {
		return "", nil, err
	}
	request := llm.DispatchRequest{
		Scenario:     llm.ScenarioLowCost,
		SystemPrompt: "你是员工 CRM 助手。只能依据给定证据回答，输出严格 JSON：{\"answer\":\"回答\",\"evidence_refs\":[\"引用证据的 ref\"]}。引用必须来自证据清单，证据不足时 answer 填空且 evidence_refs 为空，禁止编造客户、任务或引用。",
		Messages:     []llm.ChatMessage{{Role: "user", Content: prompt}},
		MaxTokens:    800,
		Temperature:  0.1,
	}
	var output crmAssistantModelOutput
	if _, err := m.dispatcher.DispatchStructured(ctx, request, &output); err != nil {
		return "", nil, err
	}
	answer := strings.TrimSpace(output.Answer)
	refs := make([]string, 0, len(output.EvidenceRefs))
	for _, ref := range output.EvidenceRefs {
		ref = strings.TrimSpace(ref)
		if ref != "" {
			refs = append(refs, ref)
		}
	}
	return answer, refs, nil
}
