package service

import (
	"sort"
	"strings"
	"time"
)

type SupplyChainCustomerTag struct {
	Tag               string `json:"tag"`
	Category          string `json:"category,omitempty"`
	ItemID            string `json:"item_id"`
	ItemRevision      uint   `json:"item_revision"`
	Role              string `json:"role"`
	EvidenceID        string `json:"evidence_id"`
	SourceType        string `json:"source_type,omitempty"`
	SourceAccountID   string `json:"source_account_id,omitempty"`
	SourceAccountName string `json:"source_account_name,omitempty"`
	SessionID         string `json:"session_id,omitempty"`
	MessageID         string `json:"message_id,omitempty"`
	AuthorID          string `json:"author_id,omitempty"`
	AuthorName        string `json:"author_name,omitempty"`
	SupportedField    string `json:"supported_field,omitempty"`
	OccurredAt        string `json:"occurred_at,omitempty"`
	Excerpt           string `json:"excerpt"`
}

type SupplyChainCustomerTags struct {
	CustomerID string                   `json:"customer_id"`
	Items      []SupplyChainCustomerTag `json:"items"`
	Total      int                      `json:"total"`
}

func BuildSupplyChainCustomerTags(customerID string, items []SupplyChainQueryProjectedItem) SupplyChainCustomerTags {
	result := SupplyChainCustomerTags{
		CustomerID: strings.TrimSpace(customerID),
		Items:      []SupplyChainCustomerTag{},
	}
	type tagKey struct {
		tag        string
		itemID     string
		evidenceID string
	}
	seen := make(map[tagKey]struct{})
	for _, item := range items {
		if item.ItemID == "" || len(item.Evidence) == 0 {
			continue
		}
		evidence := item.Evidence[0]
		evidenceID := strings.TrimSpace(evidence.EvidenceID)
		if evidenceID == "" {
			continue
		}
		sourceType := strings.TrimSpace(evidence.SourceType)
		excerpt := strings.TrimSpace(evidence.Excerpt)
		occurredAt := ""
		if evidence.OccurredAt != nil {
			occurredAt = evidence.OccurredAt.UTC().Format(time.RFC3339)
		}
		add := func(tag string, category string) {
			tag = supplyChainTagText(tag, 80)
			if tag == "" {
				return
			}
			key := tagKey{tag: tag, itemID: item.ItemID, evidenceID: evidenceID}
			if _, exists := seen[key]; exists {
				return
			}
			seen[key] = struct{}{}
			result.Items = append(result.Items, SupplyChainCustomerTag{
				Tag: tag, Category: category, ItemID: item.ItemID, ItemRevision: item.ItemRevision,
				Role: item.Role, EvidenceID: evidenceID, SourceType: sourceType,
				SourceAccountID: evidence.SourceAccountID, SourceAccountName: evidence.SourceAccountName,
				SessionID: evidence.SessionID, MessageID: evidence.MessageID,
				AuthorID: evidence.AuthorID, AuthorName: evidence.AuthorName,
				SupportedField: evidence.SupportedField, OccurredAt: occurredAt, Excerpt: excerpt,
			})
		}
		switch item.Role {
		case SupplyChainQueryRoleBuyer:
			add("需求方", "role")
		case SupplyChainQueryRoleSeller:
			add("服务方", "role")
		}
		add(item.ProductServiceType, "product_service")
		add(item.Location, "location")
		add(supplyChainCustomerTagPriceSummary(item.SupplyChainQueryProjectedSide), "price")
		add(item.Specification, "specification")
		add(item.Title, "title")
	}
	sort.SliceStable(result.Items, func(left, right int) bool {
		if result.Items[left].Tag != result.Items[right].Tag {
			return result.Items[left].Tag < result.Items[right].Tag
		}
		if result.Items[left].ItemID != result.Items[right].ItemID {
			return result.Items[left].ItemID < result.Items[right].ItemID
		}
		if result.Items[left].EvidenceID != result.Items[right].EvidenceID {
			return result.Items[left].EvidenceID < result.Items[right].EvidenceID
		}
		return result.Items[left].Category < result.Items[right].Category
	})
	result.Total = len(result.Items)
	return result
}

func supplyChainCustomerTagPriceSummary(item SupplyChainQueryProjectedSide) string {
	currency := strings.TrimSpace(item.Currency)
	unit := strings.TrimSpace(item.Unit)
	minimum := strings.TrimSpace(item.PriceMin)
	maximum := strings.TrimSpace(item.PriceMax)
	rangeText := ""
	switch {
	case minimum != "" && maximum != "" && minimum != maximum:
		rangeText = minimum + "-" + maximum
	case minimum != "":
		rangeText = minimum
	default:
		rangeText = maximum
	}
	amount := strings.TrimSpace(strings.Join([]string{currency, rangeText}, " "))
	if amount != "" {
		if unit != "" {
			return amount + "/" + unit
		}
		return amount
	}
	return strings.TrimSpace(item.Price)
}

func supplyChainTagText(value string, maximumRunes int) string {
	value = strings.TrimSpace(value)
	if value == "" || maximumRunes <= 0 {
		return value
	}
	runes := []rune(value)
	if len(runes) <= maximumRunes {
		return value
	}
	return strings.TrimSpace(string(runes[:maximumRunes]))
}
