package service

import "strings"

const (
	supplyChainEvidenceFieldTitle              = "title"
	supplyChainEvidenceFieldProductServiceType = "product_service_type"
	supplyChainEvidenceFieldDescription        = "description"
	supplyChainEvidenceFieldPrice              = "price"
	supplyChainEvidenceFieldTimeWindow         = "time_window"
	supplyChainEvidenceFieldQuantityDelivery   = "quantity_delivery"
	supplyChainEvidenceFieldLocationRemote     = "location_remote"
	supplyChainEvidenceFieldConstraints        = "constraints"
)

func supplyChainExtractionCoreEvidenceFields() []string {
	return []string{
		supplyChainEvidenceFieldTitle,
		supplyChainEvidenceFieldProductServiceType,
		supplyChainEvidenceFieldDescription,
	}
}

func supplyChainExtractionQuantityDeliveryHasMaterial(value *SupplyChainExtractionModelQuantityDelivery) bool {
	if value == nil {
		return false
	}
	return strings.TrimSpace(value.MinQuantity) != "" ||
		strings.TrimSpace(value.MaxQuantity) != "" ||
		strings.TrimSpace(value.Quantity) != "" ||
		strings.TrimSpace(value.Unit) != ""
}

func supplyChainExtractionLocationRemoteHasMaterial(value *SupplyChainExtractionModelLocationRemote) bool {
	if value == nil {
		return false
	}
	if strings.TrimSpace(value.Location) != "" {
		return true
	}
	mode := strings.ToLower(strings.TrimSpace(value.DeliveryMode))
	return mode != "" && mode != SupplyChainMatchDeliveryUnknown
}

func supplyChainExtractionConstraintsHasModelEvidence(value *SupplyChainExtractionModelConstraints) bool {
	if value == nil {
		return false
	}
	return supplyChainStringSliceHasContent(value.Preferences) ||
		supplyChainStringSliceHasContent(value.Attributes) ||
		supplyChainStringSliceHasContent(value.HardConstraints) ||
		value.CategoryUnknown || value.LocationUnknown || value.QuantityUnknown || value.TimeWindowUnknown
}

func supplyChainStringSliceHasContent(values []string) bool {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return true
		}
	}
	return false
}

func supplyChainDraftQuantityDeliveryHasMaterial(values map[string]string) bool {
	for _, key := range []string{"min_quantity", "max_quantity", "quantity", "unit"} {
		if strings.TrimSpace(values[key]) != "" {
			return true
		}
	}
	return false
}

func supplyChainDraftLocationRemoteHasMaterial(values map[string]string) bool {
	if strings.TrimSpace(values["location"]) != "" {
		return true
	}
	mode := strings.ToLower(strings.TrimSpace(values["delivery_mode"]))
	return mode != "" && mode != SupplyChainMatchDeliveryUnknown
}

func supplyChainDraftConstraintsHasModelEvidence(values map[string]any) bool {
	for _, key := range []string{"preferences", "attributes", "hard_constraints"} {
		raw, exists := values[key]
		if !exists {
			continue
		}
		if supplyChainConstraintValueHasContent(raw) {
			return true
		}
	}
	for _, key := range []string{"category_unknown", "location_unknown", "quantity_unknown", "time_window_unknown"} {
		if truthy, ok := values[key].(bool); ok && truthy {
			return true
		}
	}
	return false
}

func supplyChainConstraintValueHasContent(raw any) bool {
	switch typed := raw.(type) {
	case []string:
		return supplyChainStringSliceHasContent(typed)
	case []any:
		for _, item := range typed {
			text, ok := item.(string)
			if ok && strings.TrimSpace(text) != "" {
				return true
			}
		}
	}
	return false
}

func supplyChainExtractionRequiredEvidenceFields(item SupplyChainExtractionModelItem) []string {
	fields := supplyChainExtractionCoreEvidenceFields()
	if strings.TrimSpace(item.Price) != "" || item.PriceFact != nil {
		fields = append(fields, supplyChainEvidenceFieldPrice)
	}
	if strings.TrimSpace(item.TimeWindow) != "" || item.TimeWindowFact != nil {
		fields = append(fields, supplyChainEvidenceFieldTimeWindow)
	}
	for _, specification := range item.Specifications {
		fields = append(fields, normalizeSupplyChainField("specifications."+specification.Name))
	}
	if supplyChainExtractionQuantityDeliveryHasMaterial(item.QuantityDelivery) {
		fields = append(fields, supplyChainEvidenceFieldQuantityDelivery)
	}
	if supplyChainExtractionLocationRemoteHasMaterial(item.LocationRemote) {
		fields = append(fields, supplyChainEvidenceFieldLocationRemote)
	}
	if supplyChainExtractionConstraintsHasModelEvidence(item.Constraints) {
		fields = append(fields, supplyChainEvidenceFieldConstraints)
	}
	return fields
}

func supplyChainExtractionAllowedEvidenceFields(item SupplyChainExtractionModelItem) []string {
	fields := supplyChainExtractionRequiredEvidenceFields(item)
	seen := make(map[string]struct{}, len(fields))
	for _, field := range fields {
		seen[field] = struct{}{}
	}
	appendOptional := func(field string, present bool) {
		if !present {
			return
		}
		if _, exists := seen[field]; exists {
			return
		}
		seen[field] = struct{}{}
		fields = append(fields, field)
	}
	appendOptional(supplyChainEvidenceFieldQuantityDelivery, supplyChainExtractionQuantityDeliveryHasMaterial(item.QuantityDelivery) || (item.QuantityDelivery != nil && item.QuantityDelivery.QuantityUnknown))
	appendOptional(supplyChainEvidenceFieldLocationRemote, supplyChainExtractionLocationRemoteHasMaterial(item.LocationRemote) || (item.LocationRemote != nil && item.LocationRemote.LocationUnknown))
	appendOptional(supplyChainEvidenceFieldConstraints, supplyChainExtractionConstraintsHasModelEvidence(item.Constraints))
	return fields
}

func supplyChainDraftRequiredEvidenceFields(draft SupplyChainNormalizedDraft) []string {
	fields := supplyChainExtractionCoreEvidenceFields()
	if strings.TrimSpace(draft.Price) != "" || draft.PriceFact != nil {
		fields = append(fields, supplyChainEvidenceFieldPrice)
	}
	if strings.TrimSpace(draft.TimeWindow) != "" || draft.TimeWindowFact != nil {
		fields = append(fields, supplyChainEvidenceFieldTimeWindow)
	}
	for _, specification := range draft.Specifications {
		fields = append(fields, normalizeSupplyChainField("specifications."+specification.Name))
	}
	if supplyChainDraftQuantityDeliveryHasMaterial(draft.QuantityDelivery) {
		fields = append(fields, supplyChainEvidenceFieldQuantityDelivery)
	}
	if supplyChainDraftLocationRemoteHasMaterial(draft.LocationRemote) {
		fields = append(fields, supplyChainEvidenceFieldLocationRemote)
	}
	if supplyChainDraftConstraintsHasModelEvidence(draft.Constraints) {
		fields = append(fields, supplyChainEvidenceFieldConstraints)
	}
	return fields
}

func supplyChainDraftAllowedEvidenceFields(draft SupplyChainNormalizedDraft) []string {
	fields := supplyChainDraftRequiredEvidenceFields(draft)
	seen := make(map[string]struct{}, len(fields))
	for _, field := range fields {
		seen[field] = struct{}{}
	}
	appendOptional := func(field string, present bool) {
		if !present {
			return
		}
		if _, exists := seen[field]; exists {
			return
		}
		seen[field] = struct{}{}
		fields = append(fields, field)
	}
	appendOptional(supplyChainEvidenceFieldQuantityDelivery, len(draft.QuantityDelivery) > 0)
	appendOptional(supplyChainEvidenceFieldLocationRemote, len(draft.LocationRemote) > 0)
	appendOptional(supplyChainEvidenceFieldConstraints, len(draft.Constraints) > 0)
	return fields
}

func supplyChainExtractionEvidenceFieldCandidates(item SupplyChainExtractionModelItem, field string) []string {
	candidates := make([]string, 0, 4)
	appendCandidate := func(value string) {
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		for _, existing := range candidates {
			if existing == value {
				return
			}
		}
		candidates = append(candidates, value)
	}
	switch field {
	case supplyChainEvidenceFieldTitle:
		appendCandidate(item.Title)
		appendCandidate(item.ProductServiceType)
		appendCandidate(item.Description)
	case supplyChainEvidenceFieldProductServiceType:
		appendCandidate(item.ProductServiceType)
		appendCandidate(item.Title)
	case supplyChainEvidenceFieldDescription:
		appendCandidate(item.Description)
		appendCandidate(item.Title)
		appendCandidate(item.ProductServiceType)
	case supplyChainEvidenceFieldQuantityDelivery:
		if item.QuantityDelivery != nil {
			appendCandidate(item.QuantityDelivery.MinQuantity)
			appendCandidate(item.QuantityDelivery.MaxQuantity)
			appendCandidate(item.QuantityDelivery.Quantity)
			appendCandidate(item.QuantityDelivery.Unit)
		}
	case supplyChainEvidenceFieldLocationRemote:
		if item.LocationRemote != nil {
			appendCandidate(item.LocationRemote.Location)
			appendCandidate(item.LocationRemote.DeliveryMode)
		}
	case supplyChainEvidenceFieldConstraints:
		if item.Constraints != nil {
			for _, value := range item.Constraints.Preferences {
				appendCandidate(value)
			}
			for _, value := range item.Constraints.Attributes {
				appendCandidate(value)
			}
			for _, value := range item.Constraints.HardConstraints {
				appendCandidate(value)
			}
		}
	default:
		appendCandidate(supplyChainExtractionMaterialEvidenceFieldValue(item, field))
	}
	return candidates
}
