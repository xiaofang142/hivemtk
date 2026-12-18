package service

import (
	"context"
	"errors"
	"fmt"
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
	if draft.Status != supplyChainReviewRequired || draft.TaskID == "" || len(draft.TaskID) > 64 || draft.Ordinal == 0 || draft.ModelVersion == "" || len(draft.ModelVersion) > 128 ||
		draft.SystemMessageID == 0 || draft.SourceAccountID == "" || draft.SourceAccountID == "default" ||
		draft.ConversationID == "" || draft.Platform == "" || draft.SenderID == "" ||
		(draft.Role != model.SupplyChainRoleBuyer && draft.Role != model.SupplyChainRoleSeller) {
		return nil, ErrSupplyChainDraftPersistenceDenied
	}
	source, err := service.authorizer.ReauthorizeSupplyChainSource(ctx, tenantID, draft.SourceAccountID, draft.SystemMessageID)
	if err != nil || source == nil || source.ID == 0 || uint64(source.ID) != draft.SystemMessageID || source.TenantID != tenantID ||
		source.AccountID != draft.SourceAccountID || source.ConversationID != draft.ConversationID || source.Platform != draft.Platform ||
		source.SenderID != draft.SenderID || source.Direction != "inbound" {
		return nil, errors.Join(ErrSupplyChainDraftPersistenceDenied, err)
	}
	write := repository.SupplyChainDraftWrite{
		TaskID: draft.TaskID, Ordinal: draft.Ordinal, ModelVersion: draft.ModelVersion,
		Role: draft.Role, CustomerID: draft.SenderID, SourceAccountID: draft.SourceAccountID,
		ConversationID: draft.ConversationID, SystemMessageID: draft.SystemMessageID, Platform: draft.Platform, SenderID: draft.SenderID,
		OccurredAt: supplyChainSourceOccurredAt(source),
		Title:      draft.Title, ProductServiceType: draft.ProductServiceType, Description: draft.Description,
		Specifications: make(map[string]string, len(draft.Specifications)), Price: draft.Price, TimeWindow: draft.TimeWindow,
		Evidence: make([]repository.SupplyChainEvidenceWrite, 0, len(draft.Evidence)),
	}
	evidenceFields := make(map[string]struct{}, len(draft.Evidence))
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
		if evidence.Field == "" || evidence.Quote == "" || !strings.Contains(source.Content, evidence.Quote) ||
			evidence.SystemMessageID != draft.SystemMessageID || evidence.MessageRef != fmt.Sprintf("hub:%d", draft.SystemMessageID) {
			return nil, ErrSupplyChainDraftPersistenceDenied
		}
		if _, exists := evidenceFields[evidence.Field]; exists {
			return nil, ErrSupplyChainDraftPersistenceDenied
		}
		evidenceFields[evidence.Field] = struct{}{}
		write.Evidence = append(write.Evidence, repository.SupplyChainEvidenceWrite{Field: evidence.Field, Quote: evidence.Quote})
	}
	for _, field := range []string{"title", "product_service_type", "description"} {
		if _, exists := evidenceFields[field]; !exists {
			return nil, ErrSupplyChainDraftPersistenceDenied
		}
	}
	if draft.Price != "" {
		if _, exists := evidenceFields["price"]; !exists {
			return nil, ErrSupplyChainDraftPersistenceDenied
		}
	}
	if draft.TimeWindow != "" {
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

func supplyChainSourceOccurredAt(source *model.MessageHub) time.Time {
	if source.OccurredAt != nil && !source.OccurredAt.IsZero() {
		return *source.OccurredAt
	}
	return source.SentAt
}
