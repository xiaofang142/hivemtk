package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

var ErrSupplyChainDraftPersistenceDenied = errors.New("supply-chain draft persistence denied")

type SupplyChainDraftSourceAuthorizer interface {
	ReauthorizeSupplyChainSource(context.Context, uint, string, uint64) (*model.MessageHub, error)
}

type SupplyChainDraftWriter interface {
	SaveNormalizedSupplyChainDraft(context.Context, uint, repository.SupplyChainDraftWrite) (*model.SupplyChainItem, error)
}

type SupplyChainDraftPersistenceService interface {
	PersistNormalizedDraft(context.Context, uint, SupplyChainNormalizedDraft) (*model.SupplyChainItem, error)
}

type supplyChainDraftPersistenceService struct {
	authorizer SupplyChainDraftSourceAuthorizer
	writer     SupplyChainDraftWriter
}

func NewSupplyChainDraftPersistenceService(authorizer SupplyChainDraftSourceAuthorizer, writer SupplyChainDraftWriter) SupplyChainDraftPersistenceService {
	return supplyChainDraftPersistenceService{authorizer: authorizer, writer: writer}
}

func (service supplyChainDraftPersistenceService) PersistNormalizedDraft(ctx context.Context, tenantID uint, draft SupplyChainNormalizedDraft) (*model.SupplyChainItem, error) {
	contextTenantID, ok := tenant.FromContext(ctx)
	if ctx == nil || tenant.IsSystemScope(ctx) || !ok || contextTenantID == 0 || contextTenantID != tenantID ||
		service.authorizer == nil || service.writer == nil || tenantID == 0 {
		return nil, ErrSupplyChainDraftPersistenceDenied
	}
	status := strings.TrimSpace(draft.Status)
	if status == "" {
		status = supplyChainReviewRequired
	}
	principalType := strings.ToLower(strings.TrimSpace(draft.PrincipalType))
	if principalType == "" {
		principalType = SupplyChainSemanticPrincipalUnknown
	}
	principalRelation := strings.ToLower(strings.TrimSpace(draft.PrincipalRelation))
	if principalRelation == "" {
		if principalType == SupplyChainSemanticPrincipalSelf {
			principalRelation = "self"
		} else {
			principalRelation = "unknown"
		}
	}
	if !supplyChainSemanticStatusKnown(status) || !supplyChainPrincipalTypeKnown(principalType) ||
		draft.TaskID == "" || len(draft.TaskID) > 64 || draft.Ordinal == 0 || draft.ModelVersion == "" || len(draft.ModelVersion) > 128 ||
		draft.SystemMessageID == 0 || draft.SourceAccountID == "" || draft.SourceAccountID == "default" ||
		draft.ConversationID == "" || draft.Platform == "" || draft.SenderID == "" ||
		(draft.Role != model.SupplyChainRoleBuyer && draft.Role != model.SupplyChainRoleSeller) {
		return nil, ErrSupplyChainDraftPersistenceDenied
	}
	statusReason := strings.TrimSpace(draft.StatusReason)
	if statusReason == "" {
		statusReason = "normalized_" + status
	}
	if len(statusReason) > 160 || !supplyChainTextValid(statusReason) {
		return nil, ErrSupplyChainDraftPersistenceDenied
	}
	source, err := service.authorizer.ReauthorizeSupplyChainSource(ctx, tenantID, draft.SourceAccountID, draft.SystemMessageID)
	if err != nil || !validSupplyChainEvidenceSource(source, tenantID, draft.SystemMessageID, draft.SourceAccountID, draft.ConversationID, draft.Platform, draft.SenderID) {
		return nil, errors.Join(ErrSupplyChainDraftPersistenceDenied, err)
	}
	authorizedSources := map[uint64]*model.MessageHub{uint64(source.ID): source}
	priceJSON, err := supplyChainDraftPriceJSON(draft)
	if err != nil {
		return nil, errors.Join(ErrSupplyChainDraftPersistenceDenied, err)
	}
	timeWindowJSON, err := supplyChainDraftTimeWindowJSON(draft, source)
	if err != nil {
		return nil, errors.Join(ErrSupplyChainDraftPersistenceDenied, err)
	}
	quantityDelivery, err := NormalizeSupplyChainQuantityDelivery(draft.QuantityDelivery)
	if err != nil {
		return nil, errors.Join(ErrSupplyChainDraftPersistenceDenied, err)
	}
	locationRemote, err := NormalizeSupplyChainLocationRemote(draft.Role, draft.LocationRemote)
	if err != nil {
		return nil, errors.Join(ErrSupplyChainDraftPersistenceDenied, err)
	}
	constraints, err := NormalizeSupplyChainConstraints(draft.Constraints)
	if err != nil {
		return nil, errors.Join(ErrSupplyChainDraftPersistenceDenied, err)
	}
	if principalRelation != "self" && principalRelation != "unknown" {
		if _, exists := constraints["principal_relation"]; !exists {
			constraints["principal_relation"] = principalRelation
		}
	}
	write := repository.SupplyChainDraftWrite{
		TaskID: draft.TaskID, Ordinal: draft.Ordinal, ModelVersion: draft.ModelVersion,
		LeaseToken: draft.LeaseToken, LeaseCheckedAt: draft.LeaseCheckedAt,
		AgentID: draft.AgentID, AgentVersion: draft.AgentVersion, ConfigurationVersion: draft.ConfigurationVersion,
		AuthorizationID: draft.AuthorizationID, AuthorizationVersion: draft.AuthorizationVersion,
		AccountGroupID: draft.AccountGroupID, AccountGroupVersion: draft.AccountGroupVersion,
		Status: status, StatusReason: statusReason, PrincipalType: principalType,
		Role: draft.Role, CustomerID: draft.SenderID, SourceAccountID: draft.SourceAccountID,
		ConversationID: draft.ConversationID, SystemMessageID: draft.SystemMessageID, Platform: draft.Platform, SenderID: draft.SenderID,
		OccurredAt: supplyChainSourceOccurredAt(source),
		Title:      draft.Title, ProductServiceType: draft.ProductServiceType, Description: draft.Description,
		Specifications:   make(map[string]string, len(draft.Specifications)),
		QuantityDelivery: quantityDelivery, LocationRemote: locationRemote,
		Price: draft.Price, PriceJSON: priceJSON,
		TimeWindow: draft.TimeWindow, TimeWindowJSON: timeWindowJSON,
		Constraints:       constraints,
		AssociationAction: draft.AssociationAction, LinkedItemID: draft.LinkedItemID,
		ExpectedRevision: draft.ExpectedRevision,
		Evidence:         make([]repository.SupplyChainEvidenceWrite, 0, len(draft.Evidence)),
	}
	evidenceFields := make(map[string]struct{}, len(draft.Evidence))
	allowedFields := supplyChainDraftEvidenceFields(draft, status)
	for _, specification := range draft.Specifications {
		if specification.Name == "" || specification.Value == "" {
			return nil, ErrSupplyChainDraftPersistenceDenied
		}
		if _, exists := write.Specifications[specification.Name]; exists {
			return nil, ErrSupplyChainDraftPersistenceDenied
		}
		write.Specifications[specification.Name] = specification.Value
	}
	for _, evidence := range draft.Evidence {
		field := normalizeSupplyChainField(evidence.Field)
		messageID, validReference := supplyChainEvidenceMessageID(evidence.MessageRef)
		if field == "" || evidence.Quote == "" || !validReference || evidence.SystemMessageID != messageID {
			return nil, ErrSupplyChainDraftPersistenceDenied
		}
		evidenceSource, exists := authorizedSources[messageID]
		if !exists {
			accountID := strings.TrimSpace(evidence.SourceAccountID)
			if accountID == "" {
				accountID = draft.SourceAccountID
			}
			evidenceSource, err = service.authorizer.ReauthorizeSupplyChainSource(ctx, tenantID, accountID, messageID)
			if err != nil || !validSupplyChainEvidenceSource(evidenceSource, tenantID, messageID, evidence.SourceAccountID, evidence.ConversationID, evidence.Platform, evidence.SenderID) {
				return nil, errors.Join(ErrSupplyChainDraftPersistenceDenied, err)
			}
			authorizedSources[messageID] = evidenceSource
		}
		if !supplyChainEvidenceMatchesSource(evidence, evidenceSource) || !strings.Contains(evidenceSource.Content, evidence.Quote) {
			return nil, ErrSupplyChainDraftPersistenceDenied
		}
		if _, exists := allowedFields[field]; !exists {
			return nil, ErrSupplyChainDraftPersistenceDenied
		}
		if _, exists := evidenceFields[field]; exists {
			return nil, ErrSupplyChainDraftPersistenceDenied
		}
		evidenceFields[field] = struct{}{}
		occurredAt := supplyChainSourceOccurredAt(evidenceSource)
		contentDigest := sha256.Sum256([]byte(evidenceSource.Content))
		write.Evidence = append(write.Evidence, repository.SupplyChainEvidenceWrite{
			Field:           field,
			Quote:           evidence.Quote,
			SystemMessageID: uint64(evidenceSource.ID),
			SourceAccountID: evidenceSource.AccountID,
			ConversationID:  evidenceSource.ConversationID,
			Platform:        evidenceSource.Platform,
			MessageRef:      fmt.Sprintf("hub:%d", evidenceSource.ID),
			OccurredAt:      occurredAt,
			ContentHash:     hex.EncodeToString(contentDigest[:]),
			AuthorID:        evidenceSource.SenderID,
		})
	}
	for _, field := range []string{"title", "product_service_type", "description"} {
		if _, exists := evidenceFields[field]; !exists {
			return nil, ErrSupplyChainDraftPersistenceDenied
		}
	}
	if draft.Price != "" || draft.PriceFact != nil {
		if _, exists := evidenceFields["price"]; !exists {
			return nil, ErrSupplyChainDraftPersistenceDenied
		}
	}
	if draft.TimeWindow != "" || draft.TimeWindowFact != nil {
		if _, exists := evidenceFields["time_window"]; !exists {
			return nil, ErrSupplyChainDraftPersistenceDenied
		}
	}
	for _, specification := range draft.Specifications {
		if _, exists := evidenceFields["specifications."+specification.Name]; !exists {
			return nil, ErrSupplyChainDraftPersistenceDenied
		}
	}
	item, err := service.writer.SaveNormalizedSupplyChainDraft(ctx, tenantID, write)
	if err != nil {
		return nil, err
	}
	return item, nil
}

func validSupplyChainEvidenceSource(source *model.MessageHub, tenantID uint, messageID uint64, accountID, conversationID, platform, senderID string) bool {
	if source == nil || source.ID == 0 || uint64(source.ID) != messageID || source.TenantID != tenantID ||
		source.Direction != "inbound" || source.RecalledAt != nil || strings.TrimSpace(source.Content) == "" {
		return false
	}
	if accountID := strings.TrimSpace(accountID); accountID != "" && source.AccountID != accountID {
		return false
	}
	if conversationID := strings.TrimSpace(conversationID); conversationID != "" && source.ConversationID != conversationID {
		return false
	}
	if platform := strings.TrimSpace(platform); platform != "" && source.Platform != platform {
		return false
	}
	if senderID := strings.TrimSpace(senderID); senderID != "" && source.SenderID != senderID {
		return false
	}
	return true
}

func supplyChainEvidenceMessageID(messageRef string) (uint64, bool) {
	messageRef = strings.TrimSpace(messageRef)
	if !strings.HasPrefix(messageRef, "hub:") {
		return 0, false
	}
	value := strings.TrimPrefix(messageRef, "hub:")
	if value == "" {
		return 0, false
	}
	messageID, err := strconv.ParseUint(value, 10, 64)
	if err != nil || messageID == 0 || strconv.FormatUint(messageID, 10) != value {
		return 0, false
	}
	return messageID, true
}

func supplyChainEvidenceMatchesSource(evidence SupplyChainNormalizedFieldEvidence, source *model.MessageHub) bool {
	if source == nil || evidence.MessageRef != fmt.Sprintf("hub:%d", source.ID) || evidence.SystemMessageID != uint64(source.ID) {
		return false
	}
	if strings.TrimSpace(evidence.SourceAccountID) != "" && evidence.SourceAccountID != source.AccountID {
		return false
	}
	if strings.TrimSpace(evidence.ConversationID) != "" && evidence.ConversationID != source.ConversationID {
		return false
	}
	if strings.TrimSpace(evidence.Platform) != "" && evidence.Platform != source.Platform {
		return false
	}
	if strings.TrimSpace(evidence.SenderID) != "" && evidence.SenderID != source.SenderID {
		return false
	}
	if !evidence.OccurredAt.IsZero() && !evidence.OccurredAt.Equal(supplyChainSourceOccurredAt(source)) {
		return false
	}
	digest := sha256.Sum256([]byte(source.Content))
	return strings.TrimSpace(evidence.ContentHash) == "" || strings.EqualFold(evidence.ContentHash, hex.EncodeToString(digest[:]))
}

func supplyChainPrincipalTypeKnown(principalType string) bool {
	switch principalType {
	case SupplyChainSemanticPrincipalSelf, SupplyChainSemanticPrincipalAuthorizedProxy,
		SupplyChainSemanticPrincipalThirdParty, SupplyChainSemanticPrincipalUnknown:
		return true
	default:
		return false
	}
}

func supplyChainDraftPriceJSON(draft SupplyChainNormalizedDraft) (string, error) {
	if draft.PriceFact != nil {
		fact := *draft.PriceFact
		encoded, err := supplyChainPriceFactJSON(fact)
		if err != nil {
			return "", err
		}
		return string(encoded), nil
	}
	if strings.TrimSpace(draft.Price) == "" {
		return "", nil
	}
	fact, err := supplyChainLegacyPriceFact(draft.Price)
	if err != nil {
		return "", err
	}
	encoded, err := supplyChainPriceFactJSON(fact)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

func supplyChainDraftTimeWindowJSON(draft SupplyChainNormalizedDraft, source *model.MessageHub) (string, error) {
	if draft.TimeWindowFact != nil {
		window := *draft.TimeWindowFact
		encoded, err := supplyChainTimeWindowJSON(window)
		if err != nil {
			return "", err
		}
		return string(encoded), nil
	}
	raw := strings.TrimSpace(draft.TimeWindow)
	if raw == "" {
		return "", nil
	}
	occurredAt := supplyChainSourceOccurredAt(source)
	if !occurredAt.IsZero() {
		location := occurredAt.Location()
		if location == nil {
			location = time.UTC
		}
		window, err := ResolveSupplyChainTimeWindow(SupplyChainTimeWindowInput{
			Expression: raw, MessageTime: occurredAt, Location: location,
		})
		if err == nil {
			encoded, marshalErr := supplyChainTimeWindowJSON(window)
			if marshalErr != nil {
				return "", marshalErr
			}
			return string(encoded), nil
		}
	}
	encoded, err := supplyChainTimeWindowUnknownJSON(draft.TimeWindow)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

func supplyChainDraftEvidenceFields(draft SupplyChainNormalizedDraft, status string) map[string]struct{} {
	fields := map[string]struct{}{
		"title": {}, "product_service_type": {}, "description": {},
	}
	if draft.Price != "" || draft.PriceFact != nil {
		fields["price"] = struct{}{}
	}
	if draft.TimeWindow != "" || draft.TimeWindowFact != nil {
		fields["time_window"] = struct{}{}
	}
	for _, specification := range draft.Specifications {
		fields["specifications."+specification.Name] = struct{}{}
	}
	if len(draft.QuantityDelivery) > 0 {
		fields["quantity_delivery"] = struct{}{}
	}
	if len(draft.LocationRemote) > 0 {
		fields["location_remote"] = struct{}{}
	}
	if len(draft.Constraints) > 0 || status != supplyChainReviewRequired {
		fields["constraints"] = struct{}{}
	}
	return fields
}

func supplyChainSourceOccurredAt(source *model.MessageHub) time.Time {
	if source.OccurredAt != nil && !source.OccurredAt.IsZero() {
		return *source.OccurredAt
	}
	return source.SentAt
}
