package service

import (
	"fmt"
	"strings"
	"unicode"

	"hivemtk-user/internal/model"
)

const supplyChainReviewRequired = "review_required"

type SupplyChainBuyerDraftInput struct {
	Role string
	SupplyChainDraftFields
}

type SupplyChainSellerDraftInput struct {
	Role string
	SupplyChainDraftFields
}

type SupplyChainDraftFields struct {
	Title              string
	ProductServiceType string
	Description        string
	Specifications     []SupplyChainSpecificationDraft
	Price              string
	TimeWindow         string
	Evidence           []SupplyChainFieldEvidenceDraft
}

type SupplyChainSpecificationDraft struct {
	Name  string
	Value string
}

type SupplyChainFieldEvidenceDraft struct {
	Field string
	Quote string
}

type SupplyChainNormalizedDraft struct {
	TaskID             string
	Ordinal            uint
	ModelVersion       string
	Role               string
	Status             string
	SystemMessageID    uint64
	SourceAccountID    string
	ConversationID     string
	Platform           string
	SenderID           string
	Title              string
	ProductServiceType string
	Description        string
	Specifications     []SupplyChainNormalizedSpecification
	Price              string
	TimeWindow         string
	Evidence           []SupplyChainNormalizedFieldEvidence
}

type SupplyChainNormalizedSpecification struct {
	Name  string
	Value string
}

type SupplyChainNormalizedFieldEvidence struct {
	Field           string
	Quote           string
	SystemMessageID uint64
	MessageRef      string
}

func NormalizeSupplyChainBuyerDraft(input SupplyChainBuyerDraftInput, source model.MessageHub) (SupplyChainNormalizedDraft, error) {
	if input.Role != model.SupplyChainRoleBuyer {
		return SupplyChainNormalizedDraft{}, fmt.Errorf("买方草稿角色无效")
	}
	return normalizeSupplyChainDraft(model.SupplyChainRoleBuyer, input.SupplyChainDraftFields, source)
}

func NormalizeSupplyChainSellerDraft(input SupplyChainSellerDraftInput, source model.MessageHub) (SupplyChainNormalizedDraft, error) {
	if input.Role != model.SupplyChainRoleSeller {
		return SupplyChainNormalizedDraft{}, fmt.Errorf("卖方草稿角色无效")
	}
	return normalizeSupplyChainDraft(model.SupplyChainRoleSeller, input.SupplyChainDraftFields, source)
}

func normalizeSupplyChainDraft(role string, input SupplyChainDraftFields, source model.MessageHub) (SupplyChainNormalizedDraft, error) {
	if role != model.SupplyChainRoleBuyer && role != model.SupplyChainRoleSeller {
		return SupplyChainNormalizedDraft{}, fmt.Errorf("条目角色无效")
	}
	if source.ID == 0 || source.TenantID == 0 || source.Platform == "" || source.AccountID == "" || source.AccountID == "default" || source.ConversationID == "" || source.SenderID == "" || source.Direction != "inbound" || strings.TrimSpace(source.Content) == "" {
		return SupplyChainNormalizedDraft{}, fmt.Errorf("来源消息身份无效")
	}

	input.Title = normalizeSupplyChainText(input.Title)
	input.ProductServiceType = normalizeSupplyChainText(input.ProductServiceType)
	input.Description = normalizeSupplyChainText(input.Description)
	input.Price = normalizeSupplyChainText(input.Price)
	input.TimeWindow = normalizeSupplyChainText(input.TimeWindow)
	if input.Title == "" || input.ProductServiceType == "" || input.Description == "" ||
		!supplyChainTextValid(input.Title) || !supplyChainTextValid(input.ProductServiceType) ||
		!supplyChainTextValid(input.Description) || !supplyChainTextValid(input.Price) ||
		!supplyChainTextValid(input.TimeWindow) {
		return SupplyChainNormalizedDraft{}, fmt.Errorf("条目缺少必填材料事实")
	}

	normalizedSpecifications := make([]SupplyChainNormalizedSpecification, 0, len(input.Specifications))
	specificationNames := make(map[string]struct{}, len(input.Specifications))
	for _, specification := range input.Specifications {
		name := normalizeSupplyChainText(specification.Name)
		value := normalizeSupplyChainText(specification.Value)
		if name == "" || value == "" || !supplyChainTextValid(name) || !supplyChainTextValid(value) {
			return SupplyChainNormalizedDraft{}, fmt.Errorf("规格字段格式无效")
		}
		if _, exists := specificationNames[name]; exists {
			return SupplyChainNormalizedDraft{}, fmt.Errorf("规格字段重复")
		}
		specificationNames[name] = struct{}{}
		normalizedSpecifications = append(normalizedSpecifications, SupplyChainNormalizedSpecification{Name: name, Value: value})
	}

	normalizedEvidence := make([]SupplyChainNormalizedFieldEvidence, 0, len(input.Evidence))
	evidenceFields := make(map[string]struct{}, len(input.Evidence))
	for _, evidence := range input.Evidence {
		field := normalizeSupplyChainField(evidence.Field)
		quote := evidence.Quote
		if field == "" || strings.TrimSpace(quote) == "" || !supplyChainTextValid(quote) {
			return SupplyChainNormalizedDraft{}, fmt.Errorf("字段证据格式无效")
		}
		if _, exists := evidenceFields[field]; exists {
			return SupplyChainNormalizedDraft{}, fmt.Errorf("字段证据重复")
		}
		if !supplyChainDraftHasField(input, field) {
			return SupplyChainNormalizedDraft{}, fmt.Errorf("字段证据未关联草稿字段")
		}
		if !strings.Contains(source.Content, quote) {
			return SupplyChainNormalizedDraft{}, fmt.Errorf("字段证据原文不属于来源消息")
		}
		evidenceFields[field] = struct{}{}
		normalizedEvidence = append(normalizedEvidence, SupplyChainNormalizedFieldEvidence{
			Field:           field,
			Quote:           quote,
			SystemMessageID: uint64(source.ID),
			MessageRef:      fmt.Sprintf("hub:%d", source.ID),
		})
	}

	for _, field := range supplyChainDraftFields(input) {
		if _, exists := evidenceFields[field]; !exists {
			return SupplyChainNormalizedDraft{}, fmt.Errorf("材料字段缺少来源证据")
		}
	}

	return SupplyChainNormalizedDraft{
		Role:               role,
		Status:             supplyChainReviewRequired,
		SystemMessageID:    uint64(source.ID),
		SourceAccountID:    source.AccountID,
		ConversationID:     source.ConversationID,
		Platform:           source.Platform,
		SenderID:           source.SenderID,
		Title:              input.Title,
		ProductServiceType: input.ProductServiceType,
		Description:        input.Description,
		Specifications:     normalizedSpecifications,
		Price:              input.Price,
		TimeWindow:         input.TimeWindow,
		Evidence:           normalizedEvidence,
	}, nil
}

func supplyChainDraftFields(input SupplyChainDraftFields) []string {
	fields := []string{"title", "product_service_type", "description"}
	if input.Price != "" {
		fields = append(fields, "price")
	}
	if input.TimeWindow != "" {
		fields = append(fields, "time_window")
	}
	for _, specification := range input.Specifications {
		fields = append(fields, "specifications."+normalizeSupplyChainText(specification.Name))
	}
	return fields
}

func supplyChainDraftHasField(input SupplyChainDraftFields, field string) bool {
	for _, candidate := range supplyChainDraftFields(input) {
		if candidate == field {
			return true
		}
	}
	return false
}

func normalizeSupplyChainField(value string) string {
	value = strings.TrimSpace(value)
	if strings.HasPrefix(value, "specifications.") {
		return "specifications." + normalizeSupplyChainText(strings.TrimPrefix(value, "specifications."))
	}
	return strings.ToLower(value)
}

func normalizeSupplyChainText(value string) string {
	value = strings.TrimSpace(value)
	return strings.Join(strings.FieldsFunc(value, unicode.IsSpace), " ")
}

func supplyChainTextValid(value string) bool {
	for _, character := range value {
		if unicode.IsControl(character) {
			return false
		}
	}
	return true
}
