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

type crmAssistantPromptCounterpart struct {
	Customer      string `json:"customer,omitempty"`
	Title         string `json:"title,omitempty"`
	Specification string `json:"specification,omitempty"`
	Price         string `json:"price,omitempty"`
}

type crmAssistantPromptEvidence struct {
	Ref            string                         `json:"ref"`
	Type           string                         `json:"type"`
	Role           string                         `json:"role,omitempty"`
	Title          string                         `json:"title,omitempty"`
	Customer       string                         `json:"customer,omitempty"`
	Specification  string                         `json:"specification,omitempty"`
	Price          string                         `json:"price,omitempty"`
	ItemState      string                         `json:"item_state,omitempty"`
	Excerpt        string                         `json:"excerpt,omitempty"`
	KnowledgeField string                         `json:"knowledge_field,omitempty"`
	KnowledgeValue string                         `json:"knowledge_value,omitempty"`
	Counterpart    *crmAssistantPromptCounterpart `json:"counterpart,omitempty"`
	Summary        string                         `json:"summary,omitempty"`
}

const crmAssistantSystemPrompt = `你是供应链工作台的只读问答助手。只能依据给定证据回答，只选择与问题直接相关的证据，无关证据不要引用；禁止编造客户、价格、时间、数量、资质或引用。回答先给结论，再用“1. 2. 3.”或“-”简洁分点，金额、单位、日期与证据保持一致；回答正文不要输出 ref 原串或内部ID，把引用的 ref 填入 evidence_refs。证据不足时 answer 填空且 evidence_refs 为空。输出严格 JSON：{"answer":"回答","evidence_refs":["引用证据的 ref"]}。`

const (
	crmAssistantPromptMaxEvidence        = 8
	crmAssistantPromptMaxPrimaryEvidence = 6
)

func NewCRMAssistantLLMModel(dispatchers ...crmAssistantStructuredDispatcher) *CRMAssistantLLMModel {
	if len(dispatchers) > 0 && dispatchers[0] != nil {
		return &CRMAssistantLLMModel{dispatcher: dispatchers[0]}
	}
	return &CRMAssistantLLMModel{dispatcher: llm.GetGlobalDispatcher()}
}

func crmAssistantPromptEvidenceType(item CRMAssistantEvidence) string {
	switch item.ObjectType {
	case "supply_chain_item":
		return "供需条目"
	case "supply_chain_match":
		return "撮合匹配"
	case "source_evidence":
		return "原始对话证据"
	case "customer_knowledge":
		return "客户知识"
	case "supplier":
		return "供应商"
	case "service_provider":
		return "服务商"
	}
	switch item.Source {
	case "supply_chain_items":
		return "供需条目"
	case "supply_chain_matches":
		return "撮合匹配"
	case "message_hub", "supply_chain_manual_evidence":
		return "原始对话证据"
	case "supply_chain_knowledge_facts":
		return "客户知识"
	case "suppliers":
		return "供应商"
	case "service_providers":
		return "服务商"
	case "customers":
		return "客户资料"
	case "follow_up_reminders":
		return "跟进任务"
	case "crm360":
		return "客户 360"
	default:
		return "内部资料"
	}
}

func crmAssistantPromptRole(role string) string {
	switch strings.TrimSpace(role) {
	case SupplyChainQueryRoleBuyer:
		return "买方需求"
	case SupplyChainQueryRoleSeller:
		return "卖方服务"
	default:
		return ""
	}
}

func crmAssistantPromptEvidenceRow(item CRMAssistantEvidence) crmAssistantPromptEvidence {
	row := crmAssistantPromptEvidence{
		Ref:            item.Ref,
		Type:           crmAssistantPromptEvidenceType(item),
		Role:           crmAssistantPromptRole(item.Role),
		Title:          truncateCRMText(strings.TrimSpace(item.Title), 90),
		Customer:       truncateCRMText(strings.TrimSpace(item.CustomerName), 70),
		Specification:  truncateCRMText(strings.TrimSpace(item.Specification), 140),
		Price:          truncateCRMText(strings.TrimSpace(item.Price), 80),
		ItemState:      truncateCRMText(strings.TrimSpace(item.ItemState), 40),
		Excerpt:        truncateCRMText(strings.TrimSpace(item.Excerpt), 120),
		KnowledgeField: truncateCRMText(strings.TrimSpace(item.KnowledgeField), 40),
		KnowledgeValue: truncateCRMText(strings.TrimSpace(item.KnowledgeValue), 120),
	}
	if item.CounterpartTitle != "" || item.CounterpartCustomerName != "" || item.CounterpartSpecification != "" || item.CounterpartPrice != "" {
		row.Counterpart = &crmAssistantPromptCounterpart{
			Customer:      truncateCRMText(strings.TrimSpace(item.CounterpartCustomerName), 70),
			Title:         truncateCRMText(strings.TrimSpace(item.CounterpartTitle), 90),
			Specification: truncateCRMText(strings.TrimSpace(item.CounterpartSpecification), 120),
			Price:         truncateCRMText(strings.TrimSpace(item.CounterpartPrice), 80),
		}
	}
	hasStructured := row.Title != "" || row.Customer != "" || row.Excerpt != "" || row.KnowledgeValue != "" || row.Counterpart != nil
	if !hasStructured || item.ObjectType == "" || crmAssistantPromptEvidenceType(item) == "供应商" || crmAssistantPromptEvidenceType(item) == "服务商" {
		row.Summary = truncateCRMText(strings.TrimSpace(item.Snippet), 160)
	}
	return row
}

func crmAssistantPromptIsSecondary(item CRMAssistantEvidence) bool {
	if item.ObjectType == "source_evidence" {
		return true
	}
	return item.Source == "message_hub" || item.Source == "supply_chain_manual_evidence"
}

func crmAssistantPromptPrimaryGroup(item CRMAssistantEvidence) string {
	if item.ObjectType != "" {
		return item.ObjectType
	}
	return item.Source
}

func crmAssistantPromptEvidenceSelection(evidence []CRMAssistantEvidence) []CRMAssistantEvidence {
	if len(evidence) <= crmAssistantPromptMaxEvidence {
		return evidence
	}
	groups := make([]string, 0)
	byGroup := map[string][]CRMAssistantEvidence{}
	secondary := make([]CRMAssistantEvidence, 0)
	for _, item := range evidence {
		if crmAssistantPromptIsSecondary(item) {
			secondary = append(secondary, item)
			continue
		}
		key := crmAssistantPromptPrimaryGroup(item)
		if _, exists := byGroup[key]; !exists {
			groups = append(groups, key)
		}
		byGroup[key] = append(byGroup[key], item)
	}
	primaryLimit := crmAssistantPromptMaxEvidence
	if len(secondary) > 0 {
		primaryLimit = crmAssistantPromptMaxPrimaryEvidence
	}
	primary := make([]CRMAssistantEvidence, 0, primaryLimit)
	for round := 0; len(primary) < primaryLimit; round++ {
		added := false
		for _, key := range groups {
			if round >= len(byGroup[key]) {
				continue
			}
			primary = append(primary, byGroup[key][round])
			added = true
			if len(primary) >= primaryLimit {
				break
			}
		}
		if !added {
			break
		}
	}
	remaining := crmAssistantPromptMaxEvidence - len(primary)
	if len(secondary) > remaining {
		secondary = secondary[:remaining]
	}
	selected := make([]CRMAssistantEvidence, 0, len(primary)+len(secondary))
	selected = append(selected, primary...)
	selected = append(selected, secondary...)
	return selected
}

func crmAssistantModelPrompt(question string, evidence []CRMAssistantEvidence) (string, error) {
	selected := crmAssistantPromptEvidenceSelection(evidence)
	items := make([]crmAssistantPromptEvidence, 0, len(selected))
	for _, item := range selected {
		items = append(items, crmAssistantPromptEvidenceRow(item))
	}
	encoded, err := json.Marshal(items)
	if err != nil {
		return "", err
	}
	return "员工问题：" + truncateCRMText(strings.TrimSpace(question), 500) + "\n可引用证据（evidence_refs 只能填写各条 ref 的原值）：" + string(encoded), nil
}

func crmAssistantExtractiveAnswer(evidence []CRMAssistantEvidence) (string, []string) {
	selected := crmAssistantPromptEvidenceSelection(evidence)
	if len(selected) == 0 {
		return "", nil
	}
	lines := make([]string, 0, len(selected)+1)
	lines = append(lines, "模型总结暂不可用，以下按授权证据整理：")
	refs := make([]string, 0, len(selected))
	for _, item := range selected {
		if strings.TrimSpace(item.Ref) == "" {
			continue
		}
		refs = append(refs, item.Ref)
		typeLabel := crmAssistantPromptEvidenceType(item)
		roleLabel := crmAssistantPromptRole(item.Role)
		parts := make([]string, 0, 2)
		if roleLabel != "" {
			parts = append(parts, roleLabel)
		}
		parts = append(parts, typeLabel)
		prefix := "[" + strings.Join(parts, "·") + "] "
		switch {
		case item.ObjectType == "supply_chain_match" || item.Source == "supply_chain_matches":
			line := prefix + firstCRMAssistantText(item.Title, item.CustomerName, item.Price)
			if counterpart := firstCRMAssistantText(item.CounterpartTitle, item.CounterpartCustomerName, item.CounterpartPrice); counterpart != "" {
				line += "；匹配对方：" + counterpart
			}
			lines = append(lines, "- "+line)
		case item.Excerpt != "":
			line := prefix + firstCRMAssistantText(item.Title, item.CustomerName)
			if excerpt := truncateCRMText(strings.TrimSpace(item.Excerpt), 120); excerpt != "" {
				line += " 原话：" + excerpt
			}
			lines = append(lines, "- "+line)
		case item.KnowledgeValue != "":
			lines = append(lines, "- "+prefix+strings.TrimSpace(item.KnowledgeField)+"："+truncateCRMText(strings.TrimSpace(item.KnowledgeValue), 120))
		default:
			line := prefix + firstCRMAssistantText(item.Title, item.CustomerName)
			if detail := firstCRMAssistantText(item.Price, item.ItemState); detail != "" {
				line += "（" + detail + "）"
			}
			if line == prefix {
				line = prefix + truncateCRMText(strings.TrimSpace(item.Snippet), 120)
			}
			lines = append(lines, "- "+line)
		}
	}
	if len(refs) == 0 {
		return "", nil
	}
	return strings.Join(lines, "\n"), refs
}

func firstCRMAssistantText(values ...string) string {
	parts := make([]string, 0, len(values))
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			parts = append(parts, trimmed)
		}
	}
	return strings.Join(parts, " · ")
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
		Scenario:        llm.ScenarioLowCost,
		SystemPrompt:    crmAssistantSystemPrompt,
		Messages:        []llm.ChatMessage{{Role: "user", Content: prompt}},
		MaxTokens:       2048,
		Temperature:     0.1,
		DisableThinking: true,
	}
	var output crmAssistantModelOutput
	if _, err := m.dispatcher.DispatchStructured(ctx, request, &output); err != nil {
		if ctx != nil && ctx.Err() != nil {
			return "", nil, ctx.Err()
		}
		if text, refs := crmAssistantExtractiveAnswer(evidence); text != "" && len(refs) > 0 {
			return text, refs, nil
		}
		return "", nil, err
	}
	knownRefs := make(map[string]bool, len(evidence))
	for _, item := range evidence {
		if strings.TrimSpace(item.Ref) != "" {
			knownRefs[item.Ref] = true
		}
	}
	answer := strings.TrimSpace(output.Answer)
	refs := make([]string, 0, len(output.EvidenceRefs))
	seen := make(map[string]bool, len(output.EvidenceRefs))
	for _, ref := range output.EvidenceRefs {
		ref = strings.TrimSpace(ref)
		if ref != "" && knownRefs[ref] && !seen[ref] {
			seen[ref] = true
			refs = append(refs, ref)
		}
	}
	if answer == "" || len(refs) == 0 {
		if text, fallbackRefs := crmAssistantExtractiveAnswer(evidence); text != "" && len(fallbackRefs) > 0 {
			return text, fallbackRefs, nil
		}
	}
	return answer, refs, nil
}
