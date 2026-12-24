package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"
	"unicode"
)

var ErrInvalidSupplyChainSemanticInput = errors.New("invalid supply-chain semantic input")

const (
	SupplyChainSemanticStatusReviewRequired = "review_required"
	SupplyChainSemanticStatusActive         = "active"
	SupplyChainSemanticStatusPaused         = "paused"
	SupplyChainSemanticStatusFulfilled      = "fulfilled"
	SupplyChainSemanticStatusWithdrawn      = "withdrawn"
	SupplyChainSemanticStatusExpired        = "expired"
	SupplyChainSemanticStatusArchived       = "archived"
)

const (
	SupplyChainSemanticRoleBuyer  = "buyer"
	SupplyChainSemanticRoleSeller = "seller"
)

const (
	SupplyChainSemanticPrincipalSelf            = "self"
	SupplyChainSemanticPrincipalAuthorizedProxy = "authorized_proxy"
	SupplyChainSemanticPrincipalThirdParty      = "third_party"
	SupplyChainSemanticPrincipalUnknown         = "unknown"
)

const (
	SupplyChainSemanticEvidenceModel  = "model"
	SupplyChainSemanticEvidenceManual = "manual"
)

type SupplyChainSemanticMessage struct {
	ID             uint64
	TenantID       uint
	GroupCode      string
	AccountID      string
	ConversationID string
	SenderID       string
	Direction      string
	Content        string
	OccurredAt     time.Time
}

type SupplyChainSemanticEvidence struct {
	SourceType      string
	Field           string
	Quote           string
	SystemMessageID uint64
	MessageRef      string
	ManualRecordID  string
}

func ValidateSupplyChainSemanticEvidence(evidence SupplyChainSemanticEvidence, sources []SupplyChainSemanticMessage, allowedFields []string) (SupplyChainSemanticEvidence, error) {
	if len(allowedFields) == 0 {
		return SupplyChainSemanticEvidence{}, supplyChainSemanticInvalid("证据字段白名单不能为空")
	}
	allowed := make(map[string]struct{}, len(allowedFields))
	for _, field := range allowedFields {
		normalized, err := normalizeSupplyChainSemanticField(field)
		if err != nil {
			return SupplyChainSemanticEvidence{}, err
		}
		if _, exists := allowed[normalized]; exists {
			return SupplyChainSemanticEvidence{}, supplyChainSemanticInvalid("证据字段白名单重复")
		}
		allowed[normalized] = struct{}{}
	}
	field, err := normalizeSupplyChainSemanticField(evidence.Field)
	if err != nil {
		return SupplyChainSemanticEvidence{}, err
	}
	if _, exists := allowed[field]; !exists {
		return SupplyChainSemanticEvidence{}, supplyChainSemanticInvalid("证据字段不在允许范围内")
	}
	sourceByID, err := validateSupplyChainSemanticSources(sources)
	if err != nil {
		return SupplyChainSemanticEvidence{}, err
	}
	sourceType := strings.TrimSpace(evidence.SourceType)
	if evidence.Quote == "" || strings.TrimSpace(evidence.Quote) == "" || !supplyChainSemanticTextValid(evidence.Quote) {
		return SupplyChainSemanticEvidence{}, supplyChainSemanticInvalid("证据原话无效")
	}
	switch sourceType {
	case SupplyChainSemanticEvidenceModel:
		if evidence.ManualRecordID != "" {
			return SupplyChainSemanticEvidence{}, supplyChainSemanticInvalid("模型证据不得携带人工记录标识")
		}
		if evidence.SystemMessageID == 0 {
			return SupplyChainSemanticEvidence{}, supplyChainSemanticInvalid("模型证据缺少系统消息标识")
		}
		source, exists := sourceByID[evidence.SystemMessageID]
		if !exists {
			return SupplyChainSemanticEvidence{}, supplyChainSemanticInvalid("模型证据引用的系统消息不存在")
		}
		expectedRef := fmt.Sprintf("hub:%d", source.ID)
		if evidence.MessageRef != expectedRef {
			return SupplyChainSemanticEvidence{}, supplyChainSemanticInvalid("模型证据消息引用不可伪造")
		}
		if !strings.Contains(source.Content, evidence.Quote) {
			return SupplyChainSemanticEvidence{}, supplyChainSemanticInvalid("模型证据原话不属于来源消息")
		}
		return SupplyChainSemanticEvidence{
			SourceType:      sourceType,
			Field:           field,
			Quote:           evidence.Quote,
			SystemMessageID: source.ID,
			MessageRef:      expectedRef,
		}, nil
	case SupplyChainSemanticEvidenceManual:
		if evidence.SystemMessageID != 0 || evidence.MessageRef != "" {
			return SupplyChainSemanticEvidence{}, supplyChainSemanticInvalid("人工证据不得伪造系统消息关联")
		}
		manualRecordID := strings.TrimSpace(evidence.ManualRecordID)
		if manualRecordID == "" || !supplyChainSemanticTextValid(manualRecordID) {
			return SupplyChainSemanticEvidence{}, supplyChainSemanticInvalid("人工证据缺少人工记录标识")
		}
		return SupplyChainSemanticEvidence{
			SourceType:     sourceType,
			Field:          field,
			Quote:          evidence.Quote,
			ManualRecordID: manualRecordID,
		}, nil
	default:
		return SupplyChainSemanticEvidence{}, supplyChainSemanticInvalid("证据来源类型无效")
	}
}

func validateSupplyChainSemanticSources(sources []SupplyChainSemanticMessage) (map[uint64]SupplyChainSemanticMessage, error) {
	byID := make(map[uint64]SupplyChainSemanticMessage, len(sources))
	for _, source := range sources {
		if source.ID == 0 || source.TenantID == 0 || source.Direction != "inbound" || source.Content == "" || source.OccurredAt.IsZero() {
			return nil, supplyChainSemanticInvalid("来源消息身份无效")
		}
		if strings.TrimSpace(source.GroupCode) == "" || strings.TrimSpace(source.AccountID) == "" ||
			strings.TrimSpace(source.ConversationID) == "" || strings.TrimSpace(source.SenderID) == "" ||
			!supplyChainSemanticTextValid(source.GroupCode) || !supplyChainSemanticTextValid(source.AccountID) ||
			!supplyChainSemanticTextValid(source.ConversationID) || !supplyChainSemanticTextValid(source.SenderID) {
			return nil, supplyChainSemanticInvalid("来源消息身份无效")
		}
		if _, exists := byID[source.ID]; exists {
			return nil, supplyChainSemanticInvalid("来源消息标识重复")
		}
		byID[source.ID] = source
	}
	return byID, nil
}

type SupplyChainPriceKind string

const (
	SupplyChainPriceKindBudget     SupplyChainPriceKind = "budget"
	SupplyChainPriceKindQuote      SupplyChainPriceKind = "quote"
	SupplyChainPriceKindNegotiable SupplyChainPriceKind = "negotiable"
	SupplyChainPriceKindFree       SupplyChainPriceKind = "free"
	SupplyChainPriceKindUnknown    SupplyChainPriceKind = "unknown"
)

const (
	SupplyChainPriceTaxIncluded = "included"
	SupplyChainPriceTaxExcluded = "excluded"
	SupplyChainPriceTaxUnknown  = "unknown"
)

const (
	SupplyChainBillingPeriodOneTime = "one_time"
	SupplyChainBillingPeriodHour    = "hour"
	SupplyChainBillingPeriodSession = "session"
	SupplyChainBillingPeriodDay     = "day"
	SupplyChainBillingPeriodWeek    = "week"
	SupplyChainBillingPeriodMonth   = "month"
	SupplyChainBillingPeriodYear    = "year"
	SupplyChainBillingPeriodProject = "project"
)

type SupplyChainPriceDraft struct {
	Kind          SupplyChainPriceKind
	Currency      string
	Amount        string
	MinAmount     string
	MaxAmount     string
	Unit          string
	BillingPeriod string
	TaxIncluded   string
	RawExpression string
}

type SupplyChainPriceFact struct {
	Kind          SupplyChainPriceKind
	Currency      string
	Amount        string
	MinAmount     string
	MaxAmount     string
	Unit          string
	BillingPeriod string
	TaxIncluded   string
	RawExpression string
}

func NormalizeSupplyChainPrice(draft SupplyChainPriceDraft) (SupplyChainPriceFact, error) {
	rawExpression := draft.RawExpression
	if strings.TrimSpace(rawExpression) == "" || !supplyChainSemanticTextValid(rawExpression) {
		return SupplyChainPriceFact{}, supplyChainSemanticInvalid("价格原始表述无效")
	}
	kind := SupplyChainPriceKind(strings.ToLower(strings.TrimSpace(string(draft.Kind))))
	if !supplyChainSemanticPriceKindKnown(kind) {
		return SupplyChainPriceFact{}, supplyChainSemanticInvalid("价格类型无效")
	}
	taxIncluded := strings.ToLower(strings.TrimSpace(draft.TaxIncluded))
	switch kind {
	case SupplyChainPriceKindNegotiable, SupplyChainPriceKindFree, SupplyChainPriceKindUnknown:
		if strings.TrimSpace(draft.Currency) != "" || strings.TrimSpace(draft.Amount) != "" ||
			strings.TrimSpace(draft.MinAmount) != "" || strings.TrimSpace(draft.MaxAmount) != "" ||
			strings.TrimSpace(draft.Unit) != "" || strings.TrimSpace(draft.BillingPeriod) != "" {
			return SupplyChainPriceFact{}, supplyChainSemanticInvalid("非数值价格不得携带金额币种或单位")
		}
		if taxIncluded != "" && taxIncluded != SupplyChainPriceTaxUnknown {
			return SupplyChainPriceFact{}, supplyChainSemanticInvalid("非数值价格税务口径必须为未知")
		}
		return SupplyChainPriceFact{
			Kind:          kind,
			TaxIncluded:   SupplyChainPriceTaxUnknown,
			RawExpression: rawExpression,
		}, nil
	case SupplyChainPriceKindBudget, SupplyChainPriceKindQuote:
		currency := normalizeSupplyChainSemanticCurrency(draft.Currency)
		if currency == "" {
			return SupplyChainPriceFact{}, supplyChainSemanticInvalid("价格币种无效")
		}
		unit := normalizeSupplyChainSemanticText(draft.Unit)
		if unit == "" || !supplyChainSemanticTextValid(unit) {
			return SupplyChainPriceFact{}, supplyChainSemanticInvalid("价格单位无效")
		}
		billingPeriod := strings.ToLower(strings.TrimSpace(draft.BillingPeriod))
		if billingPeriod == SupplyChainBillingPeriodOneTime &&
			(strings.Contains(rawExpression, "每次") || strings.Contains(rawExpression, "每节") || strings.Contains(rawExpression, "每堂")) {
			billingPeriod = SupplyChainBillingPeriodSession
		}
		if !supplyChainSemanticBillingPeriodKnown(billingPeriod) {
			return SupplyChainPriceFact{}, supplyChainSemanticInvalid("价格计费周期无效")
		}
		if taxIncluded != SupplyChainPriceTaxIncluded && taxIncluded != SupplyChainPriceTaxExcluded && taxIncluded != SupplyChainPriceTaxUnknown {
			return SupplyChainPriceFact{}, supplyChainSemanticInvalid("价格含税口径无效")
		}
		amountText := strings.TrimSpace(draft.Amount)
		minText := strings.TrimSpace(draft.MinAmount)
		maxText := strings.TrimSpace(draft.MaxAmount)
		if amountText == "" && minText == "" && maxText == "" {
			return SupplyChainPriceFact{}, supplyChainSemanticInvalid("数值价格缺少金额")
		}
		amount, err := normalizeSupplyChainSemanticOptionalDecimal(amountText)
		if err != nil {
			return SupplyChainPriceFact{}, err
		}
		minAmount, err := normalizeSupplyChainSemanticOptionalDecimal(minText)
		if err != nil {
			return SupplyChainPriceFact{}, err
		}
		maxAmount, err := normalizeSupplyChainSemanticOptionalDecimal(maxText)
		if err != nil {
			return SupplyChainPriceFact{}, err
		}
		if amount != "" && (minAmount != "" || maxAmount != "") {
			for _, boundary := range []string{minAmount, maxAmount} {
				if boundary == "" {
					continue
				}
				comparison, compareErr := supplyChainSemanticDecimalCompare(boundary, amount)
				if compareErr != nil {
					return SupplyChainPriceFact{}, compareErr
				}
				if comparison != 0 {
					return SupplyChainPriceFact{}, supplyChainSemanticInvalid("价格金额与区间不能同时存在")
				}
			}
			minAmount = ""
			maxAmount = ""
		}
		if amount == "" && minAmount != "" && maxAmount != "" {
			comparison, compareErr := supplyChainSemanticDecimalCompare(minAmount, maxAmount)
			if compareErr != nil {
				return SupplyChainPriceFact{}, compareErr
			}
			if comparison == 0 {
				amount = minAmount
				minAmount = ""
				maxAmount = ""
			} else if comparison > 0 {
				return SupplyChainPriceFact{}, supplyChainSemanticInvalid("价格区间下界不能大于上界")
			}
		}
		return SupplyChainPriceFact{
			Kind:          kind,
			Currency:      currency,
			Amount:        amount,
			MinAmount:     minAmount,
			MaxAmount:     maxAmount,
			Unit:          unit,
			BillingPeriod: billingPeriod,
			TaxIncluded:   taxIncluded,
			RawExpression: rawExpression,
		}, nil
	default:
		return SupplyChainPriceFact{}, supplyChainSemanticInvalid("价格类型无效")
	}
}

func SupplyChainPriceValuesEqual(left SupplyChainPriceFact, right SupplyChainPriceFact) bool {
	if !supplyChainPriceFactValid(left) || !supplyChainPriceFactValid(right) {
		return false
	}
	return left.Kind == right.Kind &&
		left.Currency == right.Currency &&
		left.Amount == right.Amount &&
		left.MinAmount == right.MinAmount &&
		left.MaxAmount == right.MaxAmount &&
		left.Unit == right.Unit &&
		left.BillingPeriod == right.BillingPeriod &&
		left.TaxIncluded == right.TaxIncluded
}

func supplyChainPriceFactValid(fact SupplyChainPriceFact) bool {
	normalized, err := NormalizeSupplyChainPrice(SupplyChainPriceDraft(fact))
	return err == nil && normalized == fact
}

func supplyChainPriceCanonical(fact SupplyChainPriceFact) string {
	return fmt.Sprintf("price|kind=%s|currency=%s|amount=%s|min=%s|max=%s|unit=%s|period=%s|tax=%s", fact.Kind, fact.Currency, fact.Amount, fact.MinAmount, fact.MaxAmount, fact.Unit, fact.BillingPeriod, fact.TaxIncluded)
}

func supplyChainPriceFactJSON(fact SupplyChainPriceFact) ([]byte, error) {
	if !supplyChainPriceFactValid(fact) {
		return nil, supplyChainSemanticInvalid("价格事实无效")
	}
	status := string(fact.Kind)
	if fact.Kind == SupplyChainPriceKindBudget || fact.Kind == SupplyChainPriceKindQuote {
		status = string(SupplyChainMatchPriceQuoted)
	}
	minAmount := fact.MinAmount
	maxAmount := fact.MaxAmount
	if fact.Amount != "" {
		if minAmount == "" {
			minAmount = fact.Amount
		}
		if maxAmount == "" {
			maxAmount = fact.Amount
		}
	}
	billingBasis := ""
	if fact.Kind == SupplyChainPriceKindBudget || fact.Kind == SupplyChainPriceKindQuote {
		billingBasis = fact.BillingPeriod
	}
	return json.Marshal(struct {
		Kind          string `json:"kind"`
		Status        string `json:"status"`
		Currency      string `json:"currency,omitempty"`
		Amount        string `json:"amount,omitempty"`
		MinAmount     string `json:"min_amount,omitempty"`
		MaxAmount     string `json:"max_amount,omitempty"`
		Unit          string `json:"unit,omitempty"`
		BillingPeriod string `json:"billing_period,omitempty"`
		BillingBasis  string `json:"billing_basis,omitempty"`
		TaxIncluded   string `json:"tax_included"`
		Raw           string `json:"raw"`
	}{
		Kind: string(fact.Kind), Status: status, Currency: fact.Currency, Amount: fact.Amount,
		MinAmount: minAmount, MaxAmount: maxAmount, Unit: fact.Unit,
		BillingPeriod: fact.BillingPeriod, BillingBasis: billingBasis,
		TaxIncluded: fact.TaxIncluded, Raw: fact.RawExpression,
	})
}

func supplyChainTimeWindowJSON(window SupplyChainTimeWindow) ([]byte, error) {
	if !supplyChainTimeWindowFactValid(window) {
		return nil, supplyChainSemanticInvalid("时间事实无效")
	}
	return json.Marshal(struct {
		Raw         string `json:"raw"`
		Start       string `json:"start"`
		End         string `json:"end"`
		Granularity string `json:"granularity"`
		TimeZone    string `json:"timezone"`
	}{
		Raw: window.RawExpression, Start: window.Earliest.Format(time.RFC3339Nano),
		End: window.Latest.Format(time.RFC3339Nano), Granularity: window.Granularity, TimeZone: window.TimeZone,
	})
}

func supplyChainTimeWindowUnknownJSON(raw string) ([]byte, error) {
	if strings.TrimSpace(raw) == "" || !supplyChainSemanticTextValid(raw) {
		return nil, supplyChainSemanticInvalid("时间原始表述无效")
	}
	return json.Marshal(struct {
		Raw     string `json:"raw"`
		Unknown bool   `json:"unknown"`
	}{Raw: raw, Unknown: true})
}

func supplyChainLegacyPriceFact(raw string) (SupplyChainPriceFact, error) {
	if strings.TrimSpace(raw) == "" || !supplyChainSemanticTextValid(raw) {
		return SupplyChainPriceFact{}, supplyChainSemanticInvalid("价格原始表述无效")
	}
	kind := SupplyChainPriceKindUnknown
	switch {
	case strings.Contains(raw, "面议"):
		kind = SupplyChainPriceKindNegotiable
	case strings.Contains(raw, "免费"):
		kind = SupplyChainPriceKindFree
	case strings.Contains(raw, "未知") || strings.Contains(raw, "不知道") || strings.Contains(raw, "不清楚") || strings.Contains(raw, "没问"):
		kind = SupplyChainPriceKindUnknown
	}
	return NormalizeSupplyChainPrice(SupplyChainPriceDraft{Kind: kind, RawExpression: raw})
}

func NormalizeSupplyChainQuantityDelivery(values map[string]string) (map[string]string, error) {
	if len(values) == 0 {
		return map[string]string{}, nil
	}
	normalized := make(map[string]string, len(values))
	for key, raw := range values {
		value := strings.TrimSpace(raw)
		switch key {
		case "min_quantity":
			if value == "" {
				return nil, supplyChainSemanticInvalid("数量下限不能为空")
			}
			parsed, err := normalizeSupplyChainSemanticOptionalDecimal(value)
			if err != nil {
				return nil, err
			}
			normalized[key] = parsed
		case "max_quantity":
			if value == "" {
				return nil, supplyChainSemanticInvalid("数量上限不能为空")
			}
			parsed, err := normalizeSupplyChainSemanticOptionalDecimal(value)
			if err != nil {
				return nil, err
			}
			normalized[key] = parsed
		case "quantity":
			if value == "" {
				return nil, supplyChainSemanticInvalid("数量不能为空")
			}
			parsed, err := normalizeSupplyChainSemanticOptionalDecimal(value)
			if err != nil {
				return nil, err
			}
			normalized[key] = parsed
		case "unit":
			unit := normalizeSupplyChainSemanticText(value)
			if unit == "" || !supplyChainSemanticTextValid(unit) {
				return nil, supplyChainSemanticInvalid("数量单位无效")
			}
			normalized[key] = unit
		case "quantity_unknown":
			parsed, err := supplyChainSemanticBoolString(value)
			if err != nil {
				return nil, err
			}
			normalized[key] = parsed
		default:
			return nil, supplyChainSemanticInvalid("数量交付字段无效")
		}
	}
	if normalized["quantity"] != "" && (normalized["min_quantity"] != "" || normalized["max_quantity"] != "") {
		return nil, supplyChainSemanticInvalid("数量与区间不能同时存在")
	}
	if normalized["min_quantity"] != "" && normalized["max_quantity"] != "" {
		comparison, err := supplyChainSemanticDecimalCompare(normalized["min_quantity"], normalized["max_quantity"])
		if err != nil {
			return nil, err
		}
		if comparison > 0 {
			return nil, supplyChainSemanticInvalid("数量区间下界不能大于上界")
		}
	}
	return normalized, nil
}

func NormalizeSupplyChainLocationRemote(role string, values map[string]string) (map[string]string, error) {
	if len(values) == 0 {
		return map[string]string{}, nil
	}
	if role != SupplyChainSemanticRoleBuyer && role != SupplyChainSemanticRoleSeller {
		return nil, supplyChainSemanticInvalid("地点角色无效")
	}
	normalized := make(map[string]string, len(values))
	for key, raw := range values {
		value := strings.TrimSpace(raw)
		switch key {
		case "location":
			location := normalizeSupplyChainSemanticText(value)
			if location == "" || !supplyChainSemanticTextValid(location) {
				return nil, supplyChainSemanticInvalid("地点无效")
			}
			normalized[key] = location
		case "delivery_mode":
			mode := strings.ToLower(value)
			if role == SupplyChainSemanticRoleSeller && mode == SupplyChainMatchDeliveryOnsiteRequired {
				mode = SupplyChainMatchDeliveryOnsiteOnly
			}
			if role == SupplyChainSemanticRoleBuyer && mode == SupplyChainMatchDeliveryOnsiteOnly {
				mode = SupplyChainMatchDeliveryOnsiteRequired
			}
			switch mode {
			case SupplyChainMatchDeliveryOnsiteRequired, SupplyChainMatchDeliveryRemoteAllowed, SupplyChainMatchDeliveryRemoteOnly,
				SupplyChainMatchDeliveryOnsiteOnly, SupplyChainMatchDeliveryUnknown:
			default:
				return nil, supplyChainSemanticInvalid("交付方式无效")
			}
			normalized[key] = mode
		case "location_unknown":
			parsed, err := supplyChainSemanticBoolString(value)
			if err != nil {
				return nil, err
			}
			normalized[key] = parsed
		default:
			return nil, supplyChainSemanticInvalid("地点远程字段无效")
		}
	}
	return normalized, nil
}

func NormalizeSupplyChainConstraints(values map[string]any) (map[string]any, error) {
	if len(values) == 0 {
		return map[string]any{}, nil
	}
	normalized := make(map[string]any, len(values))
	for key, raw := range values {
		switch key {
		case "preferences", "attributes", "hard_constraints":
			list, err := supplyChainSemanticStringSlice(raw)
			if err != nil {
				return nil, err
			}
			normalized[key] = list
		case "category_unknown", "location_unknown", "quantity_unknown", "time_window_unknown":
			typed, ok := raw.(bool)
			if !ok {
				return nil, supplyChainSemanticInvalid("约束布尔字段无效")
			}
			normalized[key] = typed
		case "principal_relation":
			text, ok := raw.(string)
			if !ok {
				return nil, supplyChainSemanticInvalid("主体关系字段无效")
			}
			value := strings.ToLower(strings.TrimSpace(text))
			if value == "" || !supplyChainSemanticTextValid(value) {
				return nil, supplyChainSemanticInvalid("主体关系无效")
			}
			normalized[key] = value
		default:
			return nil, supplyChainSemanticInvalid("约束字段无效")
		}
	}
	return normalized, nil
}

func supplyChainSemanticBoolString(value string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "true":
		return "true", nil
	case "false":
		return "false", nil
	default:
		return "", supplyChainSemanticInvalid("布尔值无效")
	}
}

func supplyChainSemanticStringSlice(raw any) ([]string, error) {
	var items []string
	switch typed := raw.(type) {
	case []string:
		items = typed
	case []any:
		for _, item := range typed {
			text, ok := item.(string)
			if !ok {
				return nil, supplyChainSemanticInvalid("字符串列表字段无效")
			}
			items = append(items, text)
		}
	default:
		return nil, supplyChainSemanticInvalid("字符串列表字段无效")
	}
	normalized := make([]string, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		value := normalizeSupplyChainSemanticText(item)
		if value == "" || !supplyChainSemanticTextValid(value) {
			return nil, supplyChainSemanticInvalid("字符串列表字段无效")
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		normalized = append(normalized, value)
	}
	return normalized, nil
}

func supplyChainUtteranceKindKnown(kind SupplyChainUtteranceKind) bool {
	switch kind {
	case SupplyChainUtteranceActiveNeed, SupplyChainUtteranceWithdrawal, SupplyChainUtteranceResolved,
		SupplyChainUtteranceCorrection, SupplyChainUtteranceThirdPartyResource, SupplyChainUtteranceProxyRequest,
		SupplyChainUtteranceContinuationAdd, SupplyChainUtteranceHistorical, SupplyChainUtteranceHypothetical,
		SupplyChainUtteranceQuestion, SupplyChainUtteranceQuoted:
		return true
	default:
		return false
	}
}

func supplyChainSemanticPriceKindKnown(kind SupplyChainPriceKind) bool {
	switch kind {
	case SupplyChainPriceKindBudget, SupplyChainPriceKindQuote, SupplyChainPriceKindNegotiable, SupplyChainPriceKindFree, SupplyChainPriceKindUnknown:
		return true
	default:
		return false
	}
}

func normalizeSupplyChainSemanticCurrency(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return ""
	}
	switch strings.ToLower(trimmed) {
	case "人民币", "人民币元", "元人民币", "rmb", "cny", "¥", "￥", "元", "块":
		return "CNY"
	case "美元", "美金", "usd", "$":
		return "USD"
	case "欧元", "eur", "€":
		return "EUR"
	case "英镑", "gbp", "£":
		return "GBP"
	case "日元", "日圆", "jpy", "円":
		return "JPY"
	case "港币", "港元", "hkd":
		return "HKD"
	}
	upper := strings.ToUpper(trimmed)
	if supplyChainSemanticCurrencyValid(upper) {
		return upper
	}
	return ""
}

func supplyChainSemanticCurrencyValid(currency string) bool {
	if len(currency) != 3 {
		return false
	}
	for _, character := range currency {
		if character < 'A' || character > 'Z' {
			return false
		}
	}
	return true
}

func supplyChainSemanticBillingPeriodKnown(period string) bool {
	switch period {
	case SupplyChainBillingPeriodOneTime, SupplyChainBillingPeriodHour, SupplyChainBillingPeriodSession, SupplyChainBillingPeriodDay,
		SupplyChainBillingPeriodWeek, SupplyChainBillingPeriodMonth, SupplyChainBillingPeriodYear, SupplyChainBillingPeriodProject:
		return true
	default:
		return false
	}
}

func normalizeSupplyChainSemanticOptionalDecimal(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	normalized, err := normalizeSupplyChainSemanticDecimal(value)
	if err != nil {
		return "", err
	}
	if normalized == "0" {
		return "", supplyChainSemanticInvalid("数值价格必须大于零")
	}
	return normalized, nil
}

func normalizeSupplyChainSemanticDecimal(value string) (string, error) {
	if value == "" || strings.TrimSpace(value) != value {
		return "", supplyChainSemanticInvalid("价格十进制数无效")
	}
	parts := strings.Split(value, ".")
	if len(parts) > 2 || parts[0] == "" {
		return "", supplyChainSemanticInvalid("价格十进制数无效")
	}
	for _, part := range parts {
		if part == "" {
			return "", supplyChainSemanticInvalid("价格十进制数无效")
		}
		for _, character := range part {
			if character < '0' || character > '9' {
				return "", supplyChainSemanticInvalid("价格十进制数无效")
			}
		}
	}
	integerPart := strings.TrimLeft(parts[0], "0")
	if integerPart == "" {
		integerPart = "0"
	}
	fractionPart := ""
	if len(parts) == 2 {
		fractionPart = strings.TrimRight(parts[1], "0")
	}
	if fractionPart == "" {
		return integerPart, nil
	}
	return integerPart + "." + fractionPart, nil
}

func supplyChainSemanticDecimalCompare(left string, right string) (int, error) {
	leftValue, ok := new(big.Rat).SetString(left)
	if !ok {
		return 0, supplyChainSemanticInvalid("价格十进制数无效")
	}
	rightValue, ok := new(big.Rat).SetString(right)
	if !ok {
		return 0, supplyChainSemanticInvalid("价格十进制数无效")
	}
	return leftValue.Cmp(rightValue), nil
}

const (
	SupplyChainTimeGranularityInstant = "instant"
	SupplyChainTimeGranularityDay     = "day"
	SupplyChainTimeGranularityWeek    = "week"
	SupplyChainTimeGranularityMonth   = "month"
)

type SupplyChainTimeWindowInput struct {
	Expression  string
	MessageTime time.Time
	Location    *time.Location
}

type SupplyChainTimeWindow struct {
	RawExpression string
	Earliest      time.Time
	Latest        time.Time
	Granularity   string
	TimeZone      string
}

func ResolveSupplyChainTimeWindow(input SupplyChainTimeWindowInput) (SupplyChainTimeWindow, error) {
	if strings.TrimSpace(input.Expression) == "" || !supplyChainSemanticTextValid(input.Expression) ||
		input.MessageTime.IsZero() || input.Location == nil {
		return SupplyChainTimeWindow{}, supplyChainSemanticInvalid("时间输入无效")
	}
	raw := input.Expression
	expression := strings.TrimSpace(input.Expression)
	location := input.Location
	timeZone := location.String()
	if timeZone == "" {
		return SupplyChainTimeWindow{}, supplyChainSemanticInvalid("时间时区无效")
	}
	if parsed, err := time.Parse(time.RFC3339, expression); err == nil {
		instant := parsed.In(location)
		return SupplyChainTimeWindow{
			RawExpression: raw,
			Earliest:      instant,
			Latest:        instant,
			Granularity:   SupplyChainTimeGranularityInstant,
			TimeZone:      timeZone,
		}, nil
	}
	if parsed, err := time.ParseInLocation("2006-01-02", expression, location); err == nil {
		return supplyChainSemanticDayWindow(raw, parsed, timeZone), nil
	}
	if parsed, err := time.ParseInLocation("2006年1月2日", expression, location); err == nil {
		return supplyChainSemanticDayWindow(raw, parsed, timeZone), nil
	}
	if parsed, err := time.ParseInLocation("2006年1月", expression, location); err == nil {
		earliest := time.Date(parsed.Year(), parsed.Month(), 1, 0, 0, 0, 0, location)
		latest := earliest.AddDate(0, 1, 0)
		return SupplyChainTimeWindow{
			RawExpression: raw,
			Earliest:      earliest,
			Latest:        latest,
			Granularity:   SupplyChainTimeGranularityMonth,
			TimeZone:      timeZone,
		}, nil
	}
	localNow := input.MessageTime.In(location)
	weekStart := time.Date(localNow.Year(), localNow.Month(), localNow.Day()-(int(localNow.Weekday())+6)%7, 0, 0, 0, 0, location)
	switch expression {
	case "今天":
		return supplyChainSemanticDayWindow(raw, localNow, timeZone), nil
	case "明天":
		return supplyChainSemanticDayWindow(raw, localNow.AddDate(0, 0, 1), timeZone), nil
	case "后天":
		return supplyChainSemanticDayWindow(raw, localNow.AddDate(0, 0, 2), timeZone), nil
	case "本周", "这周":
		return SupplyChainTimeWindow{
			RawExpression: raw,
			Earliest:      weekStart,
			Latest:        weekStart.AddDate(0, 0, 7),
			Granularity:   SupplyChainTimeGranularityWeek,
			TimeZone:      timeZone,
		}, nil
	case "下周":
		earliest := weekStart.AddDate(0, 0, 7)
		return SupplyChainTimeWindow{
			RawExpression: raw,
			Earliest:      earliest,
			Latest:        earliest.AddDate(0, 0, 7),
			Granularity:   SupplyChainTimeGranularityWeek,
			TimeZone:      timeZone,
		}, nil
	case "本月", "这个月":
		earliest := time.Date(localNow.Year(), localNow.Month(), 1, 0, 0, 0, 0, location)
		return SupplyChainTimeWindow{
			RawExpression: raw,
			Earliest:      earliest,
			Latest:        earliest.AddDate(0, 1, 0),
			Granularity:   SupplyChainTimeGranularityMonth,
			TimeZone:      timeZone,
		}, nil
	case "下个月", "下月":
		earliest := time.Date(localNow.Year(), localNow.Month(), 1, 0, 0, 0, 0, location).AddDate(0, 1, 0)
		return SupplyChainTimeWindow{
			RawExpression: raw,
			Earliest:      earliest,
			Latest:        earliest.AddDate(0, 1, 0),
			Granularity:   SupplyChainTimeGranularityMonth,
			TimeZone:      timeZone,
		}, nil
	}
	prefixes := []struct {
		text       string
		weekOffset int
	}{
		{text: "本周", weekOffset: 0},
		{text: "这周", weekOffset: 0},
		{text: "下周", weekOffset: 1},
	}
	for _, prefix := range prefixes {
		if !strings.HasPrefix(expression, prefix.text) {
			continue
		}
		suffix := strings.TrimPrefix(expression, prefix.text)
		dayOffset, ok := supplyChainSemanticWeekdayOffset(suffix)
		if !ok {
			return SupplyChainTimeWindow{}, supplyChainSemanticInvalid("相对星期日期无效")
		}
		targetDay := weekStart.AddDate(0, 0, prefix.weekOffset*7+dayOffset)
		return supplyChainSemanticDayWindow(raw, targetDay, timeZone), nil
	}
	return SupplyChainTimeWindow{}, supplyChainSemanticInvalid("无法解析时间窗口")
}

func supplyChainSemanticWeekdayOffset(value string) (int, bool) {
	switch value {
	case "一":
		return 0, true
	case "二":
		return 1, true
	case "三":
		return 2, true
	case "四":
		return 3, true
	case "五":
		return 4, true
	case "六":
		return 5, true
	case "日", "天":
		return 6, true
	default:
		return 0, false
	}
}

func supplyChainSemanticDayWindow(rawExpression string, day time.Time, timeZone string) SupplyChainTimeWindow {
	earliest := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, day.Location())
	return SupplyChainTimeWindow{
		RawExpression: rawExpression,
		Earliest:      earliest,
		Latest:        earliest.AddDate(0, 0, 1),
		Granularity:   SupplyChainTimeGranularityDay,
		TimeZone:      timeZone,
	}
}

func SupplyChainTimeWindowValuesEqual(left SupplyChainTimeWindow, right SupplyChainTimeWindow) bool {
	if !supplyChainTimeWindowFactValid(left) || !supplyChainTimeWindowFactValid(right) {
		return false
	}
	return left.Earliest.Equal(right.Earliest) &&
		left.Latest.Equal(right.Latest) &&
		left.Granularity == right.Granularity &&
		left.TimeZone == right.TimeZone
}

func supplyChainTimeWindowFactValid(fact SupplyChainTimeWindow) bool {
	if strings.TrimSpace(fact.RawExpression) == "" || !supplyChainSemanticTextValid(fact.RawExpression) ||
		fact.Earliest.IsZero() || fact.Latest.IsZero() || strings.TrimSpace(fact.TimeZone) == "" ||
		!supplyChainSemanticTextValid(fact.TimeZone) {
		return false
	}
	switch fact.Granularity {
	case SupplyChainTimeGranularityInstant:
		return fact.Earliest.Equal(fact.Latest)
	case SupplyChainTimeGranularityDay, SupplyChainTimeGranularityWeek, SupplyChainTimeGranularityMonth:
		return fact.Latest.After(fact.Earliest)
	default:
		return false
	}
}

func supplyChainTimeWindowCanonical(window SupplyChainTimeWindow) string {
	return fmt.Sprintf("time_window|earliest=%s|latest=%s|granularity=%s|timezone=%s", window.Earliest.Format(time.RFC3339Nano), window.Latest.Format(time.RFC3339Nano), window.Granularity, window.TimeZone)
}

type SupplyChainUtteranceKind string

const (
	SupplyChainUtteranceActiveNeed         SupplyChainUtteranceKind = "active_need"
	SupplyChainUtteranceWithdrawal         SupplyChainUtteranceKind = "withdrawal"
	SupplyChainUtteranceResolved           SupplyChainUtteranceKind = "resolved"
	SupplyChainUtteranceCorrection         SupplyChainUtteranceKind = "correction"
	SupplyChainUtteranceThirdPartyResource SupplyChainUtteranceKind = "third_party_resource"
	SupplyChainUtteranceProxyRequest       SupplyChainUtteranceKind = "proxy_request"
	SupplyChainUtteranceContinuationAdd    SupplyChainUtteranceKind = "continuation_add"
	SupplyChainUtteranceHistorical         SupplyChainUtteranceKind = "historical"
	SupplyChainUtteranceHypothetical       SupplyChainUtteranceKind = "hypothetical"
	SupplyChainUtteranceQuestion           SupplyChainUtteranceKind = "question"
	SupplyChainUtteranceQuoted             SupplyChainUtteranceKind = "quoted"
)

const (
	SupplyChainTargetScopeExplicit           = "explicit"
	SupplyChainTargetScopeSingleCandidate    = "single_candidate"
	SupplyChainTargetScopeMultipleCandidates = "multiple_candidates"
	SupplyChainTargetScopeNone               = "none"
)

type SupplyChainUtteranceInput struct {
	Text                       string
	CandidateItemIDs           []string
	ExplicitTargetItemID       string
	ExplicitProxyAuthorization bool
}

type SupplyChainUtteranceDecision struct {
	Kind                       SupplyChainUtteranceKind
	TargetScope                string
	TargetItemIDs              []string
	DesiredStatus              string
	EligibleForRecommendation  bool
	CurrentIntent              bool
	RequiresReview             bool
	AllowsActivation           bool
	PreservesUnrelatedItems    bool
	RequiresNewIndependentItem bool
	RequiresLinkedItem         bool
	Correction                 bool
	PrincipalType              string
	PrincipalRelation          string
	EvidenceRetained           bool
}

func EvaluateSupplyChainUtterance(input SupplyChainUtteranceInput) (SupplyChainUtteranceDecision, error) {
	if strings.TrimSpace(input.Text) == "" || !supplyChainSemanticTextValid(input.Text) {
		return SupplyChainUtteranceDecision{}, supplyChainSemanticInvalid("表达文本无效")
	}
	candidates := make([]string, 0, len(input.CandidateItemIDs))
	seen := make(map[string]struct{}, len(input.CandidateItemIDs))
	for _, candidate := range input.CandidateItemIDs {
		normalized := strings.TrimSpace(candidate)
		if normalized == "" || !supplyChainSemanticTextValid(normalized) {
			return SupplyChainUtteranceDecision{}, supplyChainSemanticInvalid("候选条目标识无效")
		}
		if _, exists := seen[normalized]; exists {
			return SupplyChainUtteranceDecision{}, supplyChainSemanticInvalid("候选条目标识重复")
		}
		seen[normalized] = struct{}{}
		candidates = append(candidates, normalized)
	}
	explicitTarget := strings.TrimSpace(input.ExplicitTargetItemID)
	if explicitTarget != "" {
		if _, exists := seen[explicitTarget]; !exists {
			return SupplyChainUtteranceDecision{}, supplyChainSemanticInvalid("显式目标条目不在候选中")
		}
	}
	scope := SupplyChainTargetScopeNone
	var targetIDs []string
	if explicitTarget != "" {
		scope = SupplyChainTargetScopeExplicit
		targetIDs = []string{explicitTarget}
	} else if len(candidates) == 1 {
		scope = SupplyChainTargetScopeSingleCandidate
		targetIDs = []string{candidates[0]}
	} else if len(candidates) > 1 {
		scope = SupplyChainTargetScopeMultipleCandidates
	}
	targetClear := scope == SupplyChainTargetScopeExplicit || scope == SupplyChainTargetScopeSingleCandidate
	text := input.Text
	contactMarker := supplyChainSemanticContainsAny(text, "联系我", "找我", "对接我", "直接联系", "直接找我", "和我联系")
	proxySignal := supplyChainSemanticContainsAny(text, "托我", "帮我找", "替我找", "代我找", "帮朋友找", "帮别人找", "帮人找")
	proxyAuthorized := proxySignal && contactMarker
	thirdPartySignal := supplyChainSemanticContainsAny(text, "朋友有", "我朋友有", "朋友那边有", "朋友推荐", "朋友介绍", "别人有", "有人有", "亲戚有", "家人有", "同事有", "第三方有")
	relation := supplyChainSemanticRelation(text)
	baseDecision := SupplyChainUtteranceDecision{
		TargetScope:             scope,
		PreservesUnrelatedItems: true,
		EvidenceRetained:        true,
		TargetItemIDs:           append([]string(nil), targetIDs...),
		PrincipalType:           SupplyChainSemanticPrincipalSelf,
		PrincipalRelation:       "self",
	}
	if supplyChainSemanticContainsAny(text, "如果", "假如", "假设", "要是", "万一") {
		baseDecision.Kind = SupplyChainUtteranceHypothetical
		baseDecision.CurrentIntent = false
		baseDecision.RequiresReview = true
		baseDecision.AllowsActivation = false
		baseDecision.PrincipalType, baseDecision.PrincipalRelation = supplyChainSemanticNonCurrentPrincipal(proxySignal, thirdPartySignal, relation)
		return baseDecision, nil
	}
	if strings.ContainsAny(text, "?？") || strings.HasSuffix(strings.TrimSpace(text), "吗") || supplyChainSemanticContainsAny(text, "是否", "请问", "能不能", "可以吗", "还能") {
		baseDecision.Kind = SupplyChainUtteranceQuestion
		baseDecision.CurrentIntent = false
		baseDecision.RequiresReview = true
		baseDecision.AllowsActivation = false
		baseDecision.PrincipalType, baseDecision.PrincipalRelation = supplyChainSemanticNonCurrentPrincipal(proxySignal, thirdPartySignal, relation)
		return baseDecision, nil
	}
	if supplyChainSemanticContainsAny(text, "转发", "引用", "据说", "听说", "有人说") {
		baseDecision.Kind = SupplyChainUtteranceQuoted
		baseDecision.CurrentIntent = false
		baseDecision.RequiresReview = true
		baseDecision.AllowsActivation = false
		baseDecision.PrincipalType, baseDecision.PrincipalRelation = supplyChainSemanticNonCurrentPrincipal(proxySignal, thirdPartySignal, relation)
		return baseDecision, nil
	}
	if supplyChainSemanticContainsAny(text, "之前说过", "以前说过", "当时说过", "当时说", "曾经说过", "曾经", "过去说过", "那次说过") {
		baseDecision.Kind = SupplyChainUtteranceHistorical
		baseDecision.CurrentIntent = false
		baseDecision.RequiresReview = true
		baseDecision.AllowsActivation = false
		baseDecision.PrincipalType, baseDecision.PrincipalRelation = supplyChainSemanticNonCurrentPrincipal(proxySignal, thirdPartySignal, relation)
		return baseDecision, nil
	}
	if supplyChainSemanticContainsAny(text, "说错了", "写错了", "更正", "纠正", "改一下", "改成", "应该是") {
		baseDecision.Kind = SupplyChainUtteranceCorrection
		baseDecision.Correction = true
		baseDecision.CurrentIntent = true
		baseDecision.RequiresReview = !targetClear
		baseDecision.EligibleForRecommendation = false
		baseDecision.AllowsActivation = false
		if !targetClear {
			baseDecision.TargetItemIDs = nil
			baseDecision.DesiredStatus = SupplyChainSemanticStatusReviewRequired
		}
		return baseDecision, nil
	}
	if supplyChainSemanticContainsAny(text, "已经找到", "找到了", "已经解决", "已解决", "解决了", "已找到") {
		baseDecision.Kind = SupplyChainUtteranceResolved
		baseDecision.CurrentIntent = true
		baseDecision.EligibleForRecommendation = false
		baseDecision.AllowsActivation = false
		if targetClear {
			baseDecision.DesiredStatus = SupplyChainSemanticStatusFulfilled
			baseDecision.RequiresReview = false
		} else {
			baseDecision.TargetItemIDs = nil
			baseDecision.DesiredStatus = SupplyChainSemanticStatusReviewRequired
			baseDecision.RequiresReview = true
		}
		return baseDecision, nil
	}
	if supplyChainSemanticContainsAny(text, "不要了", "不需要了", "不用了", "不找了", "不要", "不需要", "取消", "别再", "停了", "撤销") {
		baseDecision.Kind = SupplyChainUtteranceWithdrawal
		baseDecision.CurrentIntent = true
		baseDecision.EligibleForRecommendation = false
		baseDecision.AllowsActivation = false
		if targetClear {
			baseDecision.DesiredStatus = SupplyChainSemanticStatusWithdrawn
			baseDecision.RequiresReview = false
		} else {
			baseDecision.TargetItemIDs = nil
			baseDecision.DesiredStatus = SupplyChainSemanticStatusReviewRequired
			baseDecision.RequiresReview = true
		}
		return baseDecision, nil
	}
	if supplyChainSemanticContainsAny(text, "上次那个还要", "之前那个还要", "原来那个还要", "再加一个", "再加个", "还要加", "再找一个", "再要一个", "还要再", "另外还要", "另外再要") {
		baseDecision.Kind = SupplyChainUtteranceContinuationAdd
		baseDecision.CurrentIntent = true
		baseDecision.RequiresLinkedItem = true
		baseDecision.RequiresNewIndependentItem = true
		if targetClear {
			baseDecision.DesiredStatus = SupplyChainSemanticStatusActive
			baseDecision.RequiresReview = false
			baseDecision.AllowsActivation = true
			baseDecision.EligibleForRecommendation = true
		} else {
			baseDecision.TargetItemIDs = nil
			baseDecision.DesiredStatus = SupplyChainSemanticStatusReviewRequired
			baseDecision.RequiresReview = true
			baseDecision.AllowsActivation = false
		}
		return baseDecision, nil
	}
	if proxySignal {
		baseDecision.Kind = SupplyChainUtteranceProxyRequest
		baseDecision.CurrentIntent = true
		principal, err := EvaluateSupplyChainPrincipal(SupplyChainPrincipalInput{
			PrincipalType:      SupplyChainSemanticPrincipalAuthorizedProxy,
			Relation:           relation,
			ProxyAuthorization: proxyAuthorized,
			ClearProxyIntent:   true,
		})
		if err != nil {
			return SupplyChainUtteranceDecision{}, err
		}
		baseDecision.PrincipalType = principal.PrincipalType
		baseDecision.PrincipalRelation = principal.Relation
		baseDecision.AllowsActivation = principal.AllowsActivation
		baseDecision.RequiresReview = principal.RequiresReview
		baseDecision.EligibleForRecommendation = principal.AllowsActivation
		if principal.AllowsActivation {
			baseDecision.DesiredStatus = SupplyChainSemanticStatusActive
		} else {
			baseDecision.DesiredStatus = SupplyChainSemanticStatusReviewRequired
		}
		return baseDecision, nil
	}
	if thirdPartySignal {
		baseDecision.Kind = SupplyChainUtteranceThirdPartyResource
		baseDecision.CurrentIntent = true
		principal, err := EvaluateSupplyChainPrincipal(SupplyChainPrincipalInput{
			PrincipalType:      SupplyChainSemanticPrincipalThirdParty,
			Relation:           relation,
			ProxyAuthorization: proxyAuthorized,
			ClearProxyIntent:   proxyAuthorized,
		})
		if err != nil {
			return SupplyChainUtteranceDecision{}, err
		}
		baseDecision.PrincipalType = principal.PrincipalType
		baseDecision.PrincipalRelation = principal.Relation
		baseDecision.AllowsActivation = principal.AllowsActivation
		baseDecision.RequiresReview = principal.RequiresReview
		baseDecision.EligibleForRecommendation = principal.AllowsActivation
		if principal.AllowsActivation {
			baseDecision.DesiredStatus = SupplyChainSemanticStatusActive
		} else {
			baseDecision.DesiredStatus = SupplyChainSemanticStatusReviewRequired
		}
		return baseDecision, nil
	}
	baseDecision.Kind = SupplyChainUtteranceActiveNeed
	baseDecision.CurrentIntent = true
	baseDecision.AllowsActivation = true
	baseDecision.RequiresReview = false
	baseDecision.EligibleForRecommendation = true
	baseDecision.DesiredStatus = SupplyChainSemanticStatusActive
	return baseDecision, nil
}

func supplyChainSemanticNonCurrentPrincipal(proxySignal bool, thirdPartySignal bool, relation string) (string, string) {
	if proxySignal {
		return SupplyChainSemanticPrincipalAuthorizedProxy, relation
	}
	if thirdPartySignal {
		return SupplyChainSemanticPrincipalThirdParty, relation
	}
	return SupplyChainSemanticPrincipalSelf, "self"
}

func supplyChainSemanticRelation(text string) string {
	switch {
	case strings.Contains(text, "朋友"):
		return "friend"
	case strings.Contains(text, "亲戚") || strings.Contains(text, "家人"):
		return "family"
	case strings.Contains(text, "同事"):
		return "colleague"
	case strings.Contains(text, "代理") || strings.Contains(text, "中介") || strings.Contains(text, "顾问"):
		return "agent"
	default:
		return "third_party"
	}
}

func supplyChainSemanticContainsAny(text string, candidates ...string) bool {
	for _, candidate := range candidates {
		if strings.Contains(text, candidate) {
			return true
		}
	}
	return false
}

type SupplyChainPrincipalInput struct {
	PrincipalType      string
	Relation           string
	ProxyAuthorization bool
	ClearProxyIntent   bool
}

type SupplyChainPrincipalDecision struct {
	PrincipalType    string
	Relation         string
	ProxyAuthorized  bool
	RequiresReview   bool
	AllowsActivation bool
}

func EvaluateSupplyChainPrincipal(input SupplyChainPrincipalInput) (SupplyChainPrincipalDecision, error) {
	principalType := strings.ToLower(strings.TrimSpace(input.PrincipalType))
	relation := strings.ToLower(strings.TrimSpace(input.Relation))
	if relation == "" || !supplyChainSemanticTextValid(relation) {
		return SupplyChainPrincipalDecision{}, supplyChainSemanticInvalid("主体关系无效")
	}
	switch principalType {
	case SupplyChainSemanticPrincipalSelf:
		return SupplyChainPrincipalDecision{
			PrincipalType:    principalType,
			Relation:         relation,
			RequiresReview:   false,
			AllowsActivation: true,
		}, nil
	case SupplyChainSemanticPrincipalAuthorizedProxy, SupplyChainSemanticPrincipalThirdParty:
		allows := input.ProxyAuthorization && input.ClearProxyIntent
		return SupplyChainPrincipalDecision{
			PrincipalType:    principalType,
			Relation:         relation,
			ProxyAuthorized:  input.ProxyAuthorization,
			RequiresReview:   !allows,
			AllowsActivation: allows,
		}, nil
	case SupplyChainSemanticPrincipalUnknown:
		return SupplyChainPrincipalDecision{
			PrincipalType:    principalType,
			Relation:         relation,
			RequiresReview:   true,
			AllowsActivation: false,
		}, nil
	default:
		return SupplyChainPrincipalDecision{}, supplyChainSemanticInvalid("主体类型无效")
	}
}

const (
	SupplyChainCorrectionFieldTitle              = "title"
	SupplyChainCorrectionFieldProductServiceType = "product_service_type"
	SupplyChainCorrectionFieldDescription        = "description"
	SupplyChainCorrectionFieldPrice              = "price"
	SupplyChainCorrectionFieldTimeWindow         = "time_window"
)

const (
	SupplyChainCorrectionConflictManualLock    = "manual_lock_conflict"
	SupplyChainCorrectionConflictStaleRevision = "stale_revision"
)

type SupplyChainCorrectionValue struct {
	Text       string
	Price      *SupplyChainPriceFact
	TimeWindow *SupplyChainTimeWindow
}

type SupplyChainCorrectionInput struct {
	TenantID         uint
	ItemID           string
	CustomerID       string
	Role             string
	CurrentRevision  uint
	BaseRevision     uint
	Field            string
	CurrentValue     SupplyChainCorrectionValue
	ProposedValue    SupplyChainCorrectionValue
	LockedFields     []string
	SourceType       string
	ExtractionTaskID string
	ModelVersion     string
	ManualSource     string
	Sources          []SupplyChainSemanticMessage
	Evidence         []SupplyChainSemanticEvidence
}

type SupplyChainCorrectionDecision struct {
	Applied                 bool
	Changed                 bool
	Conflict                bool
	ConflictCode            string
	RequiresReview          bool
	RevisionRequired        bool
	NextRevision            uint
	PreviousCanonical       string
	ProposedCanonical       string
	OldValueInvalidated     bool
	CorrectionChainRetained bool
	ManualLockPreserved     bool
	Evidence                []SupplyChainSemanticEvidence
	SourceType              string
}

func EvaluateSupplyChainCorrection(input SupplyChainCorrectionInput) (SupplyChainCorrectionDecision, error) {
	if input.TenantID == 0 || strings.TrimSpace(input.ItemID) == "" || strings.TrimSpace(input.CustomerID) == "" ||
		!supplyChainSemanticTextValid(strings.TrimSpace(input.ItemID)) || !supplyChainSemanticTextValid(strings.TrimSpace(input.CustomerID)) ||
		(input.Role != SupplyChainSemanticRoleBuyer && input.Role != SupplyChainSemanticRoleSeller) ||
		input.CurrentRevision == 0 || input.BaseRevision == 0 || input.BaseRevision > input.CurrentRevision ||
		input.CurrentRevision == ^uint(0) {
		return SupplyChainCorrectionDecision{}, supplyChainSemanticInvalid("更正条目身份或修订版本无效")
	}
	field, err := normalizeSupplyChainSemanticField(input.Field)
	if err != nil {
		return SupplyChainCorrectionDecision{}, err
	}
	if !supplyChainSemanticCorrectionFieldSupported(field) {
		return SupplyChainCorrectionDecision{}, supplyChainSemanticInvalid("更正字段不支持")
	}
	lockedFields, err := normalizeSupplyChainSemanticLockedFields(input.LockedFields)
	if err != nil {
		return SupplyChainCorrectionDecision{}, err
	}
	_, locked := lockedFields[field]
	sourceType := strings.TrimSpace(input.SourceType)
	switch sourceType {
	case SupplyChainSemanticEvidenceModel:
		if strings.TrimSpace(input.ExtractionTaskID) == "" || strings.TrimSpace(input.ModelVersion) == "" ||
			!supplyChainSemanticTextValid(input.ExtractionTaskID) || !supplyChainSemanticTextValid(input.ModelVersion) ||
			strings.TrimSpace(input.ManualSource) != "" {
			return SupplyChainCorrectionDecision{}, supplyChainSemanticInvalid("模型更正的提取任务或模型版本无效")
		}
	case SupplyChainSemanticEvidenceManual:
		if strings.TrimSpace(input.ManualSource) == "" || !supplyChainSemanticTextValid(input.ManualSource) ||
			strings.TrimSpace(input.ExtractionTaskID) != "" || strings.TrimSpace(input.ModelVersion) != "" {
			return SupplyChainCorrectionDecision{}, supplyChainSemanticInvalid("人工更正来源无效")
		}
	default:
		return SupplyChainCorrectionDecision{}, supplyChainSemanticInvalid("更正来源类型无效")
	}
	previousCanonical, proposedCanonical, changed, err := supplyChainSemanticCorrectionValues(field, input.CurrentValue, input.ProposedValue)
	if err != nil {
		return SupplyChainCorrectionDecision{}, err
	}
	if len(input.Evidence) == 0 {
		return SupplyChainCorrectionDecision{}, supplyChainSemanticInvalid("更正缺少字段证据")
	}
	validatedEvidence := make([]SupplyChainSemanticEvidence, 0, len(input.Evidence))
	for _, evidence := range input.Evidence {
		validated, err := ValidateSupplyChainSemanticEvidence(evidence, input.Sources, []string{field})
		if err != nil {
			return SupplyChainCorrectionDecision{}, err
		}
		if validated.SourceType != sourceType {
			return SupplyChainCorrectionDecision{}, supplyChainSemanticInvalid("证据来源类型与更正来源不一致")
		}
		if validated.SourceType == SupplyChainSemanticEvidenceModel {
			matched := false
			for _, source := range input.Sources {
				if source.ID == validated.SystemMessageID {
					if source.TenantID != input.TenantID {
						return SupplyChainCorrectionDecision{}, supplyChainSemanticInvalid("模型证据来源租户不匹配")
					}
					matched = true
					break
				}
			}
			if !matched {
				return SupplyChainCorrectionDecision{}, supplyChainSemanticInvalid("模型证据来源消息不存在")
			}
		}
		validatedEvidence = append(validatedEvidence, validated)
	}
	decision := SupplyChainCorrectionDecision{
		NextRevision:      input.CurrentRevision,
		PreviousCanonical: previousCanonical,
		ProposedCanonical: proposedCanonical,
		Evidence:          validatedEvidence,
		SourceType:        sourceType,
	}
	if !changed {
		decision.ManualLockPreserved = locked
		return decision, nil
	}
	decision.Changed = true
	if locked && sourceType == SupplyChainSemanticEvidenceModel {
		decision.Conflict = true
		decision.ConflictCode = SupplyChainCorrectionConflictManualLock
		decision.RequiresReview = true
		decision.ManualLockPreserved = true
		return decision, nil
	}
	if input.BaseRevision != input.CurrentRevision {
		decision.Conflict = true
		decision.ConflictCode = SupplyChainCorrectionConflictStaleRevision
		decision.RequiresReview = true
		decision.ManualLockPreserved = locked
		return decision, nil
	}
	decision.Applied = true
	decision.RevisionRequired = true
	decision.NextRevision = input.CurrentRevision + 1
	decision.OldValueInvalidated = true
	decision.CorrectionChainRetained = true
	decision.ManualLockPreserved = locked
	return decision, nil
}

func supplyChainSemanticCorrectionValues(field string, current SupplyChainCorrectionValue, proposed SupplyChainCorrectionValue) (string, string, bool, error) {
	switch field {
	case SupplyChainCorrectionFieldPrice:
		if current.Price == nil || proposed.Price == nil || current.Text != "" || proposed.Text != "" ||
			current.TimeWindow != nil || proposed.TimeWindow != nil {
			return "", "", false, supplyChainSemanticInvalid("价格更正值类型无效")
		}
		if !supplyChainPriceFactValid(*current.Price) || !supplyChainPriceFactValid(*proposed.Price) {
			return "", "", false, supplyChainSemanticInvalid("价格更正事实无效")
		}
		equal := SupplyChainPriceValuesEqual(*current.Price, *proposed.Price)
		return supplyChainPriceCanonical(*current.Price), supplyChainPriceCanonical(*proposed.Price), !equal, nil
	case SupplyChainCorrectionFieldTimeWindow:
		if current.TimeWindow == nil || proposed.TimeWindow == nil || current.Text != "" || proposed.Text != "" ||
			current.Price != nil || proposed.Price != nil {
			return "", "", false, supplyChainSemanticInvalid("时间更正值类型无效")
		}
		if !supplyChainTimeWindowFactValid(*current.TimeWindow) || !supplyChainTimeWindowFactValid(*proposed.TimeWindow) {
			return "", "", false, supplyChainSemanticInvalid("时间更正事实无效")
		}
		equal := SupplyChainTimeWindowValuesEqual(*current.TimeWindow, *proposed.TimeWindow)
		return supplyChainTimeWindowCanonical(*current.TimeWindow), supplyChainTimeWindowCanonical(*proposed.TimeWindow), !equal, nil
	default:
		if current.Price != nil || proposed.Price != nil || current.TimeWindow != nil || proposed.TimeWindow != nil {
			return "", "", false, supplyChainSemanticInvalid("文本更正值类型无效")
		}
		if !supplyChainSemanticTextValid(current.Text) || !supplyChainSemanticTextValid(proposed.Text) {
			return "", "", false, supplyChainSemanticInvalid("文本更正值无效")
		}
		currentNormalized := normalizeSupplyChainSemanticText(current.Text)
		proposedNormalized := normalizeSupplyChainSemanticText(proposed.Text)
		if proposedNormalized == "" {
			return "", "", false, supplyChainSemanticInvalid("文本更正不能为空")
		}
		return currentNormalized, proposedNormalized, currentNormalized != proposedNormalized, nil
	}
}

func normalizeSupplyChainSemanticLockedFields(fields []string) (map[string]struct{}, error) {
	normalized := make(map[string]struct{}, len(fields))
	for _, field := range fields {
		normalizedField, err := normalizeSupplyChainSemanticField(field)
		if err != nil {
			return nil, err
		}
		if !supplyChainSemanticCorrectionFieldSupported(normalizedField) {
			return nil, supplyChainSemanticInvalid("锁定字段不支持")
		}
		if _, exists := normalized[normalizedField]; exists {
			return nil, supplyChainSemanticInvalid("锁定字段重复")
		}
		normalized[normalizedField] = struct{}{}
	}
	return normalized, nil
}

func supplyChainSemanticCorrectionFieldSupported(field string) bool {
	switch field {
	case SupplyChainCorrectionFieldTitle, SupplyChainCorrectionFieldProductServiceType, SupplyChainCorrectionFieldDescription,
		SupplyChainCorrectionFieldPrice, SupplyChainCorrectionFieldTimeWindow:
		return true
	default:
		return false
	}
}

const (
	SupplyChainAssociationCreateNew     SupplyChainAssociationIntent = "create_new"
	SupplyChainAssociationCorrectItem   SupplyChainAssociationIntent = "correct_item"
	SupplyChainAssociationAddLinkedItem SupplyChainAssociationIntent = "add_linked_item"
)

const (
	SupplyChainAssociationActionCreateIndependent = "create_independent_item"
	SupplyChainAssociationActionCorrectItem       = "correct_item"
	SupplyChainAssociationActionCreateLinkedItem  = "create_linked_item"
	SupplyChainAssociationActionContinueItem      = "continue_item"
	SupplyChainAssociationActionReviewRequired    = "review_required"
)

type SupplyChainAssociationIntent string

type SupplyChainExistingSemanticItem struct {
	ItemID          string
	TenantID        uint
	CustomerID      string
	Role            string
	SourceAccountID string
	Title           string
	CurrentRevision uint
	Status          string
	ConversationID  string
}

type SupplyChainAssociationInput struct {
	TenantID         uint
	CustomerID       string
	Role             string
	SourceAccountID  string
	Title            string
	Intent           SupplyChainAssociationIntent
	LinkedItemID     string
	ExpectedRevision uint
	ExistingItems    []SupplyChainExistingSemanticItem
}

type SupplyChainAssociationDecision struct {
	Action              string
	LinkedItemID        string
	NewIndependentItem  bool
	PreservesLinkedItem bool
	RequiresReview      bool
	VerifiedCustomer    bool
	VerifiedRole        bool
	VerifiedSource      bool
	VerifiedRevision    bool
}

func ResolveSupplyChainAssociation(input SupplyChainAssociationInput) (SupplyChainAssociationDecision, error) {
	if input.TenantID == 0 || strings.TrimSpace(input.CustomerID) == "" || strings.TrimSpace(input.SourceAccountID) == "" ||
		strings.TrimSpace(input.Title) == "" || !supplyChainSemanticTextValid(strings.TrimSpace(input.CustomerID)) ||
		!supplyChainSemanticTextValid(strings.TrimSpace(input.SourceAccountID)) || !supplyChainSemanticTextValid(strings.TrimSpace(input.Title)) ||
		(input.Role != SupplyChainSemanticRoleBuyer && input.Role != SupplyChainSemanticRoleSeller) {
		return SupplyChainAssociationDecision{}, supplyChainSemanticInvalid("关联条目身份无效")
	}
	switch input.Intent {
	case SupplyChainAssociationCreateNew, SupplyChainAssociationCorrectItem, SupplyChainAssociationAddLinkedItem:
	default:
		return SupplyChainAssociationDecision{}, supplyChainSemanticInvalid("关联意图无效")
	}
	existingByID := make(map[string]SupplyChainExistingSemanticItem, len(input.ExistingItems))
	for _, item := range input.ExistingItems {
		itemID := strings.TrimSpace(item.ItemID)
		if itemID == "" || !supplyChainSemanticTextValid(itemID) || item.TenantID == 0 || item.CurrentRevision == 0 ||
			strings.TrimSpace(item.CustomerID) == "" || strings.TrimSpace(item.SourceAccountID) == "" || strings.TrimSpace(item.Title) == "" ||
			!supplyChainSemanticTextValid(item.CustomerID) || !supplyChainSemanticTextValid(item.SourceAccountID) || !supplyChainSemanticTextValid(item.Title) ||
			(item.Role != SupplyChainSemanticRoleBuyer && item.Role != SupplyChainSemanticRoleSeller) ||
			!supplyChainSemanticStatusKnown(item.Status) {
			return SupplyChainAssociationDecision{}, supplyChainSemanticInvalid("已有条目身份无效")
		}
		if _, exists := existingByID[itemID]; exists {
			return SupplyChainAssociationDecision{}, supplyChainSemanticInvalid("已有条目标识重复")
		}
		item.ItemID = itemID
		existingByID[itemID] = item
	}
	linkedID := strings.TrimSpace(input.LinkedItemID)
	if input.Intent == SupplyChainAssociationCreateNew {
		if linkedID != "" || input.ExpectedRevision != 0 {
			return SupplyChainAssociationDecision{}, supplyChainSemanticInvalid("新建条目不得携带关联条目或期望修订")
		}
		return SupplyChainAssociationDecision{
			Action:             SupplyChainAssociationActionCreateIndependent,
			NewIndependentItem: true,
		}, nil
	}
	if linkedID == "" {
		if input.ExpectedRevision != 0 {
			return SupplyChainAssociationDecision{}, supplyChainSemanticInvalid("缺少关联条目时不得提供期望修订")
		}
		decision := SupplyChainAssociationDecision{
			Action:         SupplyChainAssociationActionReviewRequired,
			RequiresReview: true,
		}
		if input.Intent == SupplyChainAssociationAddLinkedItem {
			decision.NewIndependentItem = true
		}
		return decision, nil
	}
	if !supplyChainSemanticTextValid(linkedID) || input.ExpectedRevision == 0 {
		return SupplyChainAssociationDecision{}, supplyChainSemanticInvalid("关联条目或期望修订无效")
	}
	existing, exists := existingByID[linkedID]
	if !exists || existing.TenantID != input.TenantID || existing.CustomerID != strings.TrimSpace(input.CustomerID) ||
		existing.Role != input.Role || existing.SourceAccountID != strings.TrimSpace(input.SourceAccountID) ||
		existing.CurrentRevision != input.ExpectedRevision {
		return SupplyChainAssociationDecision{}, supplyChainSemanticInvalid("关联条目核验失败")
	}
	decision := SupplyChainAssociationDecision{
		LinkedItemID:        linkedID,
		PreservesLinkedItem: true,
		VerifiedCustomer:    true,
		VerifiedRole:        true,
		VerifiedSource:      true,
		VerifiedRevision:    true,
	}
	if input.Intent == SupplyChainAssociationCorrectItem {
		decision.Action = SupplyChainAssociationActionCorrectItem
		return decision, nil
	}
	decision.Action = SupplyChainAssociationActionCreateLinkedItem
	decision.NewIndependentItem = true
	return decision, nil
}

const (
	SupplyChainStatusTriggerEvidenceSubmitted  = "evidence_submitted"
	SupplyChainStatusTriggerReviewPassed       = "review_passed"
	SupplyChainStatusTriggerExplicitNewIntent  = "explicit_new_intent"
	SupplyChainStatusTriggerManualRestore      = "manual_restore"
	SupplyChainStatusTriggerManualPause        = "manual_pause"
	SupplyChainStatusTriggerManualResume       = "manual_resume"
	SupplyChainStatusTriggerManualResolve      = "manual_resolve"
	SupplyChainStatusTriggerResolvedObserved   = "resolved_observed"
	SupplyChainStatusTriggerManualWithdraw     = "manual_withdraw"
	SupplyChainStatusTriggerWithdrawalObserved = "withdrawal_observed"
	SupplyChainStatusTriggerExpiryObserved     = "expiry_observed"
	SupplyChainStatusTriggerManualArchive      = "manual_archive"
	SupplyChainStatusTriggerAmbiguousEvidence  = "ambiguous_evidence"
	SupplyChainStatusTriggerConflictDetected   = "conflict_detected"
)

const (
	SupplyChainStatusAuditTransition   = "transition_item_status"
	SupplyChainStatusAuditReactivation = "reactivate_item"
	SupplyChainStatusAuditRejected     = "transition_rejected"
)

type SupplyChainStatusTransitionInput struct {
	CurrentStatus     string
	TargetStatus      string
	Trigger           string
	ActorID           uint
	Reason            string
	CurrentRevision   uint
	EvidenceValid     bool
	OwnershipResolved bool
	CurrentIntent     bool
}

type SupplyChainStatusTransitionDecision struct {
	Allowed                   bool
	NextStatus                string
	RequiresRevision          bool
	NextRevision              uint
	ReactivationEvent         bool
	EligibleForRecommendation bool
	AuditAction               string
}

func EvaluateSupplyChainStatusTransition(input SupplyChainStatusTransitionInput) (SupplyChainStatusTransitionDecision, error) {
	if !supplyChainSemanticStatusKnown(input.CurrentStatus) || !supplyChainSemanticStatusKnown(input.TargetStatus) ||
		!supplyChainSemanticStatusTriggerKnown(input.Trigger) || input.CurrentRevision == 0 {
		return SupplyChainStatusTransitionDecision{}, supplyChainSemanticInvalid("状态迁移输入无效")
	}
	manual := supplyChainSemanticStatusTriggerManual(input.Trigger)
	if manual {
		if input.ActorID == 0 || strings.TrimSpace(input.Reason) == "" || !supplyChainSemanticTextValid(input.Reason) {
			return SupplyChainStatusTransitionDecision{}, supplyChainSemanticInvalid("人工状态迁移缺少操作者或原因")
		}
	} else if input.Reason != "" && !supplyChainSemanticTextValid(input.Reason) {
		return SupplyChainStatusTransitionDecision{}, supplyChainSemanticInvalid("状态迁移原因无效")
	}
	decision := SupplyChainStatusTransitionDecision{
		NextStatus:   input.CurrentStatus,
		NextRevision: input.CurrentRevision,
		AuditAction:  SupplyChainStatusAuditRejected,
	}
	current := input.CurrentStatus
	target := input.TargetStatus
	allowed := false
	switch input.Trigger {
	case SupplyChainStatusTriggerEvidenceSubmitted, SupplyChainStatusTriggerReviewPassed:
		allowed = current == SupplyChainSemanticStatusReviewRequired && target == SupplyChainSemanticStatusActive &&
			input.EvidenceValid && input.OwnershipResolved && input.CurrentIntent
	case SupplyChainStatusTriggerExplicitNewIntent:
		allowed = (current == SupplyChainSemanticStatusReviewRequired || current == SupplyChainSemanticStatusFulfilled ||
			current == SupplyChainSemanticStatusWithdrawn || current == SupplyChainSemanticStatusExpired) &&
			target == SupplyChainSemanticStatusActive && input.EvidenceValid && input.OwnershipResolved && input.CurrentIntent
	case SupplyChainStatusTriggerManualRestore:
		allowed = (current == SupplyChainSemanticStatusFulfilled || current == SupplyChainSemanticStatusWithdrawn ||
			current == SupplyChainSemanticStatusExpired || current == SupplyChainSemanticStatusArchived) &&
			target == SupplyChainSemanticStatusActive && input.EvidenceValid && input.OwnershipResolved
	case SupplyChainStatusTriggerManualPause:
		allowed = (current == SupplyChainSemanticStatusReviewRequired || current == SupplyChainSemanticStatusActive) && target == SupplyChainSemanticStatusPaused
	case SupplyChainStatusTriggerManualResume:
		allowed = current == SupplyChainSemanticStatusPaused && target == SupplyChainSemanticStatusActive &&
			input.EvidenceValid && input.OwnershipResolved
	case SupplyChainStatusTriggerManualResolve:
		allowed = (current == SupplyChainSemanticStatusReviewRequired || current == SupplyChainSemanticStatusActive ||
			current == SupplyChainSemanticStatusPaused) && target == SupplyChainSemanticStatusFulfilled
	case SupplyChainStatusTriggerResolvedObserved:
		allowed = (current == SupplyChainSemanticStatusReviewRequired || current == SupplyChainSemanticStatusActive ||
			current == SupplyChainSemanticStatusPaused) && target == SupplyChainSemanticStatusFulfilled && input.EvidenceValid
	case SupplyChainStatusTriggerManualWithdraw:
		allowed = (current == SupplyChainSemanticStatusReviewRequired || current == SupplyChainSemanticStatusActive ||
			current == SupplyChainSemanticStatusPaused || current == SupplyChainSemanticStatusFulfilled ||
			current == SupplyChainSemanticStatusExpired) && target == SupplyChainSemanticStatusWithdrawn
	case SupplyChainStatusTriggerWithdrawalObserved:
		allowed = (current == SupplyChainSemanticStatusReviewRequired || current == SupplyChainSemanticStatusActive ||
			current == SupplyChainSemanticStatusPaused) && target == SupplyChainSemanticStatusWithdrawn && input.EvidenceValid
	case SupplyChainStatusTriggerExpiryObserved:
		allowed = (current == SupplyChainSemanticStatusReviewRequired || current == SupplyChainSemanticStatusActive) && target == SupplyChainSemanticStatusExpired
	case SupplyChainStatusTriggerManualArchive:
		allowed = current != SupplyChainSemanticStatusArchived && target == SupplyChainSemanticStatusArchived
	case SupplyChainStatusTriggerAmbiguousEvidence, SupplyChainStatusTriggerConflictDetected:
		allowed = (current == SupplyChainSemanticStatusReviewRequired || current == SupplyChainSemanticStatusActive ||
			current == SupplyChainSemanticStatusPaused) && target == SupplyChainSemanticStatusReviewRequired && input.EvidenceValid
	default:
		return SupplyChainStatusTransitionDecision{}, supplyChainSemanticInvalid("状态迁移触发器无效")
	}
	if !allowed {
		return decision, nil
	}
	if input.CurrentRevision == ^uint(0) {
		return SupplyChainStatusTransitionDecision{}, supplyChainSemanticInvalid("状态迁移修订号溢出")
	}
	nextRevision := input.CurrentRevision + 1
	reactivation := target == SupplyChainSemanticStatusActive &&
		(current == SupplyChainSemanticStatusFulfilled || current == SupplyChainSemanticStatusWithdrawn ||
			current == SupplyChainSemanticStatusExpired || current == SupplyChainSemanticStatusArchived) &&
		(input.Trigger == SupplyChainStatusTriggerExplicitNewIntent || input.Trigger == SupplyChainStatusTriggerManualRestore)
	decision.Allowed = true
	decision.NextStatus = target
	decision.RequiresRevision = true
	decision.NextRevision = nextRevision
	decision.ReactivationEvent = reactivation
	decision.EligibleForRecommendation = target == SupplyChainSemanticStatusActive
	if reactivation {
		decision.AuditAction = SupplyChainStatusAuditReactivation
	} else {
		decision.AuditAction = SupplyChainStatusAuditTransition
	}
	return decision, nil
}

func supplyChainSemanticStatusKnown(status string) bool {
	switch status {
	case SupplyChainSemanticStatusReviewRequired, SupplyChainSemanticStatusActive, SupplyChainSemanticStatusPaused,
		SupplyChainSemanticStatusFulfilled, SupplyChainSemanticStatusWithdrawn, SupplyChainSemanticStatusExpired, SupplyChainSemanticStatusArchived:
		return true
	default:
		return false
	}
}

func supplyChainSemanticStatusTriggerKnown(trigger string) bool {
	switch trigger {
	case SupplyChainStatusTriggerEvidenceSubmitted, SupplyChainStatusTriggerReviewPassed, SupplyChainStatusTriggerExplicitNewIntent,
		SupplyChainStatusTriggerManualRestore, SupplyChainStatusTriggerManualPause, SupplyChainStatusTriggerManualResume,
		SupplyChainStatusTriggerManualResolve, SupplyChainStatusTriggerResolvedObserved, SupplyChainStatusTriggerManualWithdraw,
		SupplyChainStatusTriggerWithdrawalObserved, SupplyChainStatusTriggerExpiryObserved, SupplyChainStatusTriggerManualArchive,
		SupplyChainStatusTriggerAmbiguousEvidence, SupplyChainStatusTriggerConflictDetected:
		return true
	default:
		return false
	}
}

func supplyChainSemanticStatusTriggerManual(trigger string) bool {
	switch trigger {
	case SupplyChainStatusTriggerManualRestore, SupplyChainStatusTriggerManualPause, SupplyChainStatusTriggerManualResume,
		SupplyChainStatusTriggerManualResolve, SupplyChainStatusTriggerManualWithdraw, SupplyChainStatusTriggerManualArchive:
		return true
	default:
		return false
	}
}

func normalizeSupplyChainSemanticField(field string) (string, error) {
	trimmed := strings.TrimSpace(field)
	if trimmed == "" || !supplyChainSemanticTextValid(trimmed) {
		return "", supplyChainSemanticInvalid("字段名无效")
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "specifications.") {
		suffix := strings.TrimSpace(trimmed[len("specifications."):])
		if suffix == "" || !supplyChainSemanticTextValid(suffix) {
			return "", supplyChainSemanticInvalid("字段名无效")
		}
		return "specifications." + normalizeSupplyChainSemanticText(suffix), nil
	}
	return lower, nil
}

func normalizeSupplyChainSemanticText(value string) string {
	value = strings.TrimSpace(value)
	return strings.Join(strings.FieldsFunc(value, unicode.IsSpace), " ")
}

func supplyChainSemanticTextValid(value string) bool {
	for _, character := range value {
		if unicode.IsControl(character) {
			return false
		}
	}
	return true
}

func supplyChainSemanticInvalid(detail string) error {
	return fmt.Errorf("%w: %s", ErrInvalidSupplyChainSemanticInput, detail)
}
