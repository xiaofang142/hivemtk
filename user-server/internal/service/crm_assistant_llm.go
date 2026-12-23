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

const crmAssistantSystemPrompt = `你是供应链工作台的只读问答助手，只能依据“可引用证据”回答员工问题。
规则：
1. 只能使用证据中明确出现的事实，禁止使用外部知识或猜测，禁止编造客户、价格、时间、数量、资质、联系方式或引用。
2. 只选择与员工问题直接相关的证据回答；与问题无关或仅弱相关的证据不要写入回答，也不要引用。
3. 回答先给结论，再用“1. 2. 3.”或“-”分点列出关键信息；使用简洁中文，金额、单位、日期、状态必须与证据原文一致。
4. 回答正文不要输出 ref 原串、客户ID、条目ID、会话ID、消息ID等技术标识；把引用的 ref 原值填入 evidence_refs。
5. 证据存在冲突时并列说明差异并分别引用；证据不足以回答时 answer 必须为空字符串且 evidence_refs 为空数组。
6. 输出严格 JSON：{"answer":"回答","evidence_refs":["ref1","ref2"]}。`

const (
	crmAssistantPromptMaxEvidence        = 12
	crmAssistantPromptMaxPrimaryEvidence = 8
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
		Specification:  truncateCRMText(strings.TrimSpace(item.Specification), 200),
		Price:          truncateCRMText(strings.TrimSpace(item.Price), 90),
		ItemState:      truncateCRMText(strings.TrimSpace(item.ItemState), 50),
		Excerpt:        truncateCRMText(strings.TrimSpace(item.Excerpt), 160),
		KnowledgeField: truncateCRMText(strings.TrimSpace(item.KnowledgeField), 50),
		KnowledgeValue: truncateCRMText(strings.TrimSpace(item.KnowledgeValue), 160),
	}
	if item.CounterpartTitle != "" || item.CounterpartCustomerName != "" || item.CounterpartSpecification != "" || item.CounterpartPrice != "" {
		row.Counterpart = &crmAssistantPromptCounterpart{
			Customer:      truncateCRMText(strings.TrimSpace(item.CounterpartCustomerName), 70),
			Title:         truncateCRMText(strings.TrimSpace(item.CounterpartTitle), 90),
			Specification: truncateCRMText(strings.TrimSpace(item.CounterpartSpecification), 160),
			Price:         truncateCRMText(strings.TrimSpace(item.CounterpartPrice), 90),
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

func crmAssistantPromptEvidenceSelection(evidence []CRMAssistantEvidence) []CRMAssistantEvidence {
	if len(evidence) <= crmAssistantPromptMaxEvidence {
		return evidence
	}
	primary := make([]CRMAssistantEvidence, 0, len(evidence))
	secondary := make([]CRMAssistantEvidence, 0, len(evidence))
	for _, item := range evidence {
		if crmAssistantPromptIsSecondary(item) {
			secondary = append(secondary, item)
		} else {
			primary = append(primary, item)
		}
	}
	primaryLimit := crmAssistantPromptMaxEvidence
	if len(secondary) > 0 {
		primaryLimit = crmAssistantPromptMaxPrimaryEvidence
	}
	if len(primary) > primaryLimit {
		primary = primary[:primaryLimit]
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
	return "员工问题：" + truncateCRMText(strings.TrimSpace(question), 500) + "\n可引用证据（JSON 数组，evidence_refs 只能填写各条 ref 的原值）：" + string(encoded), nil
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
		SystemPrompt: crmAssistantSystemPrompt,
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
