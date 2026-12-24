package service

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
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
	PriceFact          *SupplyChainPriceFact
	TimeWindow         string
	TimeWindowFact     *SupplyChainTimeWindow
	QuantityDelivery   map[string]string
	LocationRemote     map[string]string
	Constraints        map[string]any
	Evidence           []SupplyChainFieldEvidenceDraft
}

type SupplyChainSpecificationDraft struct {
	Name  string
	Value string
}

type SupplyChainFieldEvidenceDraft struct {
	Field      string
	Quote      string
	MessageRef string
}

type SupplyChainNormalizedDraft struct {
	TaskID               string
	Ordinal              uint
	ModelVersion         string
	LeaseToken           string
	LeaseCheckedAt       time.Time
	AgentID              uint64
	AgentVersion         uint
	ConfigurationVersion uint
	AuthorizationID      string
	AuthorizationVersion uint
	AccountGroupID       string
	AccountGroupVersion  uint
	Role                 string
	Status               string
	StatusReason         string
	PrincipalType        string
	PrincipalRelation    string
	SystemMessageID      uint64
	SourceAccountID      string
	ConversationID       string
	GroupCode            string
	SenderID             string
	Title                string
	ProductServiceType   string
	Description          string
	Specifications       []SupplyChainNormalizedSpecification
	QuantityDelivery     map[string]string
	LocationRemote       map[string]string
	Price                string
	PriceFact            *SupplyChainPriceFact
	TimeWindow           string
	TimeWindowFact       *SupplyChainTimeWindow
	Constraints          map[string]any
	AssociationAction    string
	LinkedItemID         string
	ExpectedRevision     uint
	Evidence             []SupplyChainNormalizedFieldEvidence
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
	SourceAccountID string
	ConversationID  string
	GroupCode       string
	SenderID        string
	OccurredAt      time.Time
	ContentHash     string
}

func NormalizeSupplyChainBuyerDraft(input SupplyChainBuyerDraftInput, source model.MessageHub) (SupplyChainNormalizedDraft, error) {
	if input.Role != model.SupplyChainRoleBuyer {
		return SupplyChainNormalizedDraft{}, fmt.Errorf("买方草稿角色无效")
	}
	return normalizeSupplyChainDraft(model.SupplyChainRoleBuyer, input.SupplyChainDraftFields, source)
}

func NormalizeSupplyChainBuyerDraftWithContext(input SupplyChainBuyerDraftInput, source model.MessageHub, contextMessages []model.MessageHub) (SupplyChainNormalizedDraft, error) {
	if input.Role != model.SupplyChainRoleBuyer {
		return SupplyChainNormalizedDraft{}, fmt.Errorf("买方草稿角色无效")
	}
	return normalizeSupplyChainDraftWithContext(model.SupplyChainRoleBuyer, input.SupplyChainDraftFields, source, contextMessages, true)
}

func NormalizeSupplyChainSellerDraft(input SupplyChainSellerDraftInput, source model.MessageHub) (SupplyChainNormalizedDraft, error) {
	if input.Role != model.SupplyChainRoleSeller {
		return SupplyChainNormalizedDraft{}, fmt.Errorf("卖方草稿角色无效")
	}
	return normalizeSupplyChainDraft(model.SupplyChainRoleSeller, input.SupplyChainDraftFields, source)
}

func NormalizeSupplyChainSellerDraftWithContext(input SupplyChainSellerDraftInput, source model.MessageHub, contextMessages []model.MessageHub) (SupplyChainNormalizedDraft, error) {
	if input.Role != model.SupplyChainRoleSeller {
		return SupplyChainNormalizedDraft{}, fmt.Errorf("卖方草稿角色无效")
	}
	return normalizeSupplyChainDraftWithContext(model.SupplyChainRoleSeller, input.SupplyChainDraftFields, source, contextMessages, true)
}

func normalizeSupplyChainDraft(role string, input SupplyChainDraftFields, source model.MessageHub) (SupplyChainNormalizedDraft, error) {
	return normalizeSupplyChainDraftWithContext(role, input, source, []model.MessageHub{source}, false)
}

func normalizeSupplyChainDraftWithContext(role string, input SupplyChainDraftFields, source model.MessageHub, contextMessages []model.MessageHub, requireMessageRef bool) (SupplyChainNormalizedDraft, error) {
	if role != model.SupplyChainRoleBuyer && role != model.SupplyChainRoleSeller {
		return SupplyChainNormalizedDraft{}, fmt.Errorf("条目角色无效")
	}
	if source.ID == 0 || source.TenantID == 0 || source.GroupCode == "" || source.AccountID == "" || source.AccountID == "default" || source.ConversationID == "" || source.SenderID == "" || source.Direction != "inbound" || strings.TrimSpace(source.Content) == "" {
		return SupplyChainNormalizedDraft{}, fmt.Errorf("来源消息身份无效")
	}
	contextByRef := make(map[string]model.MessageHub, len(contextMessages))
	for _, contextMessage := range contextMessages {
		if contextMessage.ID == 0 || contextMessage.TenantID != source.TenantID || contextMessage.GroupCode == "" || contextMessage.AccountID == "" || contextMessage.AccountID == "default" || contextMessage.ConversationID == "" || contextMessage.SenderID == "" || contextMessage.Direction != "inbound" || strings.TrimSpace(contextMessage.Content) == "" {
			return SupplyChainNormalizedDraft{}, fmt.Errorf("上下文消息身份无效")
		}
		ref := fmt.Sprintf("hub:%d", contextMessage.ID)
		if _, exists := contextByRef[ref]; exists {
			return SupplyChainNormalizedDraft{}, fmt.Errorf("上下文消息引用重复")
		}
		contextByRef[ref] = contextMessage
	}
	triggerRef := fmt.Sprintf("hub:%d", source.ID)
	if contextByRef[triggerRef].ID == 0 {
		return SupplyChainNormalizedDraft{}, fmt.Errorf("上下文缺少触发消息")
	}

	input.Title = normalizeSupplyChainText(input.Title)
	input.ProductServiceType = normalizeSupplyChainText(input.ProductServiceType)
	input.Description = normalizeSupplyChainText(input.Description)
	input.Price = normalizeSupplyChainText(input.Price)
	input.TimeWindow = normalizeSupplyChainText(input.TimeWindow)
	if input.PriceFact != nil && input.Price == "" {
		input.Price = normalizeSupplyChainText(input.PriceFact.RawExpression)
	}
	if input.TimeWindowFact != nil && input.TimeWindow == "" {
		input.TimeWindow = normalizeSupplyChainText(input.TimeWindowFact.RawExpression)
	}
	if input.Title == "" || input.ProductServiceType == "" || input.Description == "" ||
		!supplyChainTextValid(input.Title) || !supplyChainTextValid(input.ProductServiceType) ||
		!supplyChainTextValid(input.Description) || !supplyChainTextValid(input.Price) ||
		!supplyChainTextValid(input.TimeWindow) {
		return SupplyChainNormalizedDraft{}, fmt.Errorf("条目缺少必填材料事实")
	}

	var priceFact *SupplyChainPriceFact
	if input.PriceFact != nil {
		fact := *input.PriceFact
		if !supplyChainPriceFactValid(fact) {
			return SupplyChainNormalizedDraft{}, fmt.Errorf("价格事实无效")
		}
		priceFact = &fact
	} else if input.Price != "" {
		fact, err := supplyChainLegacyPriceFact(input.Price)
		if err != nil {
			return SupplyChainNormalizedDraft{}, err
		}
		priceFact = &fact
	}

	var timeWindowFact *SupplyChainTimeWindow
	if input.TimeWindowFact != nil {
		window := *input.TimeWindowFact
		if !supplyChainTimeWindowFactValid(window) {
			return SupplyChainNormalizedDraft{}, fmt.Errorf("时间窗口事实无效")
		}
		timeWindowFact = &window
	} else if input.TimeWindow != "" {
		occurredAt := supplyChainSourceOccurredAt(&source)
		if !occurredAt.IsZero() {
			location := occurredAt.Location()
			if location == nil {
				location = time.UTC
			}
			window, err := ResolveSupplyChainTimeWindow(SupplyChainTimeWindowInput{
				Expression: input.TimeWindow, MessageTime: occurredAt, Location: location,
			})
			if err == nil {
				timeWindowFact = &window
			}
		}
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

	normalizedQuantity, err := NormalizeSupplyChainQuantityDelivery(input.QuantityDelivery)
	if err != nil {
		return SupplyChainNormalizedDraft{}, err
	}
	normalizedLocation, err := NormalizeSupplyChainLocationRemote(role, input.LocationRemote)
	if err != nil {
		return SupplyChainNormalizedDraft{}, err
	}
	normalizedConstraints, err := NormalizeSupplyChainConstraints(input.Constraints)
	if err != nil {
		return SupplyChainNormalizedDraft{}, err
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
		messageRef := strings.TrimSpace(evidence.MessageRef)
		if messageRef == "" && !requireMessageRef {
			messageRef = triggerRef
		}
		contextSource, exists := contextByRef[messageRef]
		if !exists || !strings.Contains(contextSource.Content, quote) {
			return SupplyChainNormalizedDraft{}, fmt.Errorf("字段证据原文不属于来源消息")
		}
		evidenceFields[field] = struct{}{}
		contentDigest := sha256.Sum256([]byte(contextSource.Content))
		normalizedEvidence = append(normalizedEvidence, SupplyChainNormalizedFieldEvidence{
			Field:           field,
			Quote:           quote,
			SystemMessageID: uint64(contextSource.ID),
			MessageRef:      messageRef,
			SourceAccountID: contextSource.AccountID,
			ConversationID:  contextSource.ConversationID,
			GroupCode:       contextSource.GroupCode,
			SenderID:        contextSource.SenderID,
			OccurredAt:      supplyChainSourceOccurredAt(&contextSource),
			ContentHash:     hex.EncodeToString(contentDigest[:]),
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
		StatusReason:       "normalized_" + supplyChainReviewRequired,
		PrincipalType:      SupplyChainSemanticPrincipalUnknown,
		PrincipalRelation:  "unknown",
		SystemMessageID:    uint64(source.ID),
		SourceAccountID:    source.AccountID,
		ConversationID:     source.ConversationID,
		GroupCode:          source.GroupCode,
		SenderID:           source.SenderID,
		Title:              input.Title,
		ProductServiceType: input.ProductServiceType,
		Description:        input.Description,
		Specifications:     normalizedSpecifications,
		QuantityDelivery:   normalizedQuantity,
		LocationRemote:     normalizedLocation,
		Price:              input.Price,
		PriceFact:          priceFact,
		TimeWindow:         input.TimeWindow,
		TimeWindowFact:     timeWindowFact,
		Constraints:        normalizedConstraints,
		Evidence:           normalizedEvidence,
	}, nil
}

func supplyChainDraftFields(input SupplyChainDraftFields) []string {
	fields := []string{"title", "product_service_type", "description"}
	if input.Price != "" || input.PriceFact != nil {
		fields = append(fields, "price")
	}
	if input.TimeWindow != "" || input.TimeWindowFact != nil {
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
	if len(input.QuantityDelivery) > 0 && field == "quantity_delivery" {
		return true
	}
	if len(input.LocationRemote) > 0 && field == "location_remote" {
		return true
	}
	if len(input.Constraints) > 0 && field == "constraints" {
		return true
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
