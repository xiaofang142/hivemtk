package service

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

var (
	ErrSupplyChainNotificationDetailUnavailable = repository.ErrSupplyChainNotificationDetailUnavailable
	ErrSupplyChainNotificationDetailForbidden   = repository.ErrSupplyChainNotificationDetailForbidden
)

type SupplyChainNotificationDetailRequest struct {
	TenantID       uint
	ViewerUserID   uint
	NotificationID string
	RecipientID    uint64
}

type SupplyChainNotificationDetailSourceReference struct {
	EvidenceID      string
	AccountID       string
	SourceType      string
	SessionID       string
	MessageID       string
	ExternalEventID string
	AuthorID        string
}

type SupplyChainNotificationDetailSideAuthorizationRequest struct {
	GroupID         string
	GroupVersion    uint64
	CustomerID      string
	ItemID          string
	SourceAccountID string
	Sources         []SupplyChainNotificationDetailSourceReference
}

type SupplyChainNotificationDetailAuthorizationRequest struct {
	TenantID       uint
	ViewerUserID   uint
	NotificationID string
	RecipientID    uint64
	Buyer          SupplyChainNotificationDetailSideAuthorizationRequest
	Seller         SupplyChainNotificationDetailSideAuthorizationRequest
}

type SupplyChainNotificationDetailSourceAuthorization struct {
	EvidenceID      string
	AccountID       string
	SourceType      string
	SessionID       string
	MessageID       string
	ExternalEventID string
	AuthorID        string
	Visible         bool
}

type SupplyChainNotificationDetailObjectAuthorization struct {
	TenantID uint
	Proven   bool
	Customer bool
	Item     bool
	Sources  []SupplyChainNotificationDetailSourceAuthorization
}

type SupplyChainNotificationDetailAuthorization struct {
	TenantID       uint
	ViewerUserID   uint
	NotificationID string
	RecipientID    uint64
	BuyerGroup     SupplyChainNotificationGroupMembershipProof
	SellerGroup    SupplyChainNotificationGroupMembershipProof
	Buyer          SupplyChainNotificationDetailObjectAuthorization
	Seller         SupplyChainNotificationDetailObjectAuthorization
}

type SupplyChainNotificationDetailAuthorizer interface {
	AuthorizeSupplyChainNotificationDetail(context.Context, SupplyChainNotificationDetailAuthorizationRequest) (SupplyChainNotificationDetailAuthorization, error)
}

type SupplyChainNotificationDetailService interface {
	ReadSupplyChainNotificationDetail(context.Context, SupplyChainNotificationDetailRequest) (*SupplyChainNotificationView, error)
}

type supplyChainNotificationDetailService struct {
	repository repository.SupplyChainNotificationDetailRepository
	authorizer SupplyChainNotificationDetailAuthorizer
}

func NewSupplyChainNotificationDetailService(detailRepository repository.SupplyChainNotificationDetailRepository, authorizer SupplyChainNotificationDetailAuthorizer) SupplyChainNotificationDetailService {
	return &supplyChainNotificationDetailService{repository: detailRepository, authorizer: authorizer}
}

func (service *supplyChainNotificationDetailService) ReadSupplyChainNotificationDetail(ctx context.Context, request SupplyChainNotificationDetailRequest) (*SupplyChainNotificationView, error) {
	if service == nil || service.repository == nil || !supplyChainNotificationDetailServiceTenantAllowed(ctx, request.TenantID) ||
		request.ViewerUserID == 0 || strings.TrimSpace(request.NotificationID) == "" || request.RecipientID == 0 {
		return nil, ErrSupplyChainNotificationDetailUnavailable
	}
	request.NotificationID = strings.TrimSpace(request.NotificationID)
	record, err := service.repository.LoadSupplyChainNotificationDetail(ctx, repository.SupplyChainNotificationDetailQuery{
		TenantID: request.TenantID, NotificationID: request.NotificationID,
		RecipientID: request.RecipientID, EmployeeUserID: request.ViewerUserID,
	})
	if err != nil {
		return nil, err
	}
	if !supplyChainNotificationDetailRecordMatches(record, request) {
		return nil, ErrSupplyChainNotificationDetailForbidden
	}
	authorizationRequest := supplyChainNotificationDetailAuthorizationRequest(record)
	authorization, err := service.resolveSupplyChainNotificationAuthorization(ctx, record, authorizationRequest)
	if err != nil {
		return nil, err
	}
	if !supplyChainNotificationDetailAuthorizationMatches(record, request, authorization, authorizationRequest) {
		return nil, ErrSupplyChainNotificationDetailForbidden
	}
	buyerCurrent := record.Buyer.CurrentMember && authorization.BuyerGroup.Current
	sellerCurrent := record.Seller.CurrentMember && authorization.SellerGroup.Current
	memberships := make([]SupplyChainNotificationGroupMembershipProof, 0, 2)
	if record.Buyer.GroupID == record.Seller.GroupID {
		memberships = append(memberships, SupplyChainNotificationGroupMembershipProof{
			GroupID: record.Buyer.GroupID, Version: record.Buyer.GroupVersion, Current: buyerCurrent || sellerCurrent,
		})
	} else {
		memberships = append(memberships,
			SupplyChainNotificationGroupMembershipProof{GroupID: record.Buyer.GroupID, Version: record.Buyer.GroupVersion, Current: buyerCurrent},
			SupplyChainNotificationGroupMembershipProof{GroupID: record.Seller.GroupID, Version: record.Seller.GroupVersion, Current: sellerCurrent},
		)
	}
	input := SupplyChainNotificationProjectionInput{
		Baseline: SupplyChainNotificationBaseline{
			TenantID: record.TenantID, EventID: record.EventID,
			BuyerGroupID: record.Buyer.GroupID, BuyerGroupVersion: record.Buyer.GroupVersion,
			SellerGroupID: record.Seller.GroupID, SellerGroupVersion: record.Seller.GroupVersion,
		},
		Recipients: []SupplyChainNotificationRecipientProof{{
			TenantID: record.TenantID, RecipientID: strconv.FormatUint(record.RecipientID, 10),
			GroupMemberships: memberships,
			Buyer:            supplyChainNotificationDetailVisibilityProof(record.TenantID, record.Buyer, authorization.Buyer),
			Seller:           supplyChainNotificationDetailVisibilityProof(record.TenantID, record.Seller, authorization.Seller),
		}},
		Buyer:             supplyChainNotificationDetailSideSummary(record.Buyer),
		Seller:            supplyChainNotificationDetailSideSummary(record.Seller),
		EventStatus:       record.EventStatus,
		EventViewLevel:    record.EventViewLevel,
		TemplateVersion:   record.TemplateVersion,
		GroupVersion:      record.GroupVersion,
		PairID:            record.PairID,
		PairStatus:        record.PairStatus,
		FitClass:          record.FitClass,
		QualificationJSON: record.QualificationJSON,
		PriceReason:       record.PriceReason,
		MatchScopeID:      record.MatchScopeID,
		MatchScopeVersion: record.MatchScopeVersion,
		MatchExists:       record.MatchExists,
		MatchCount:        record.MatchCount,
	}
	views, err := ProjectSupplyChainNotification(input)
	if err != nil || len(views) != 1 {
		return nil, ErrSupplyChainNotificationDetailForbidden
	}
	view := views[0]
	if view.TenantID != record.TenantID || view.EventID != record.EventID || view.RecipientID != strconv.FormatUint(record.RecipientID, 10) {
		return nil, ErrSupplyChainNotificationDetailForbidden
	}
	if view.Kind == SupplyChainNotificationFullView {
		view.EmployeeState = strings.TrimSpace(record.EmployeeState)
		if view.EmployeeState == "" {
			view.EmployeeState = "unhandled"
		}
		view.NotificationRead = record.NotificationRead
		view.EmployeeTimeline = make([]SupplyChainEmployeeActionSummary, 0, len(record.EmployeeTimeline))
		for _, action := range record.EmployeeTimeline {
			view.EmployeeTimeline = append(view.EmployeeTimeline, SupplyChainEmployeeActionSummary{
				ID: action.ID, Action: action.Action, BeforeState: action.BeforeState,
				AfterState: action.AfterState, Reason: action.Reason, OccurredAt: action.OccurredAt,
			})
		}
	}
	return &view, nil
}

func supplyChainNotificationDetailServiceTenantAllowed(ctx context.Context, tenantID uint) bool {
	if ctx == nil || tenantID == 0 || tenant.IsSystemScope(ctx) {
		return false
	}
	current, ok := tenant.FromContext(ctx)
	return ok && current != 0 && current == tenantID
}

func supplyChainNotificationDetailRecordMatches(record *repository.SupplyChainNotificationDetailRecord, request SupplyChainNotificationDetailRequest) bool {
	if record == nil || record.TenantID != request.TenantID || record.EventID != request.NotificationID ||
		record.RecipientID != request.RecipientID || record.EmployeeUserID != request.ViewerUserID {
		return false
	}
	if !supplyChainNotificationDetailSideValid(record.Buyer) || !supplyChainNotificationDetailSideValid(record.Seller) {
		return false
	}
	return record.Buyer.GroupID != record.Seller.GroupID || record.Buyer.GroupVersion == record.Seller.GroupVersion
}

func supplyChainNotificationDetailSideValid(side repository.SupplyChainNotificationDetailSide) bool {
	if side.TenantID == 0 || strings.TrimSpace(side.CustomerID) == "" || strings.TrimSpace(side.CustomerName) == "" ||
		strings.TrimSpace(side.Channel) == "" || strings.TrimSpace(side.AccountID) == "" || strings.TrimSpace(side.AccountName) == "" ||
		strings.TrimSpace(side.ItemID) == "" || strings.TrimSpace(side.ItemName) == "" ||
		strings.TrimSpace(side.GroupID) == "" || side.GroupVersion == 0 || len(side.Sources) == 0 {
		return false
	}
	for _, source := range side.Sources {
		if !supplyChainNotificationDetailSourceReferenceComplete(source.SourceType, source.EvidenceID, source.AccountID, source.SessionID, source.MessageID, source.AuthorID) {
			return false
		}
	}
	return true
}

func supplyChainNotificationDetailSourceReferenceComplete(sourceType, evidenceID, accountID, sessionID, messageID, authorID string) bool {
	sourceType = strings.ToLower(strings.TrimSpace(sourceType))
	if sourceType == "manual" {
		return strings.TrimSpace(evidenceID) != "" && strings.TrimSpace(authorID) != ""
	}
	return strings.TrimSpace(accountID) != "" && strings.TrimSpace(sessionID) != "" &&
		strings.TrimSpace(messageID) != "" && strings.TrimSpace(authorID) != ""
}

func supplyChainNotificationDetailAuthorizationRequest(record *repository.SupplyChainNotificationDetailRecord) SupplyChainNotificationDetailAuthorizationRequest {
	return SupplyChainNotificationDetailAuthorizationRequest{
		TenantID: record.TenantID, ViewerUserID: record.EmployeeUserID,
		NotificationID: record.EventID, RecipientID: record.RecipientID,
		Buyer:  supplyChainNotificationDetailSideAuthorizationRequest(record.Buyer),
		Seller: supplyChainNotificationDetailSideAuthorizationRequest(record.Seller),
	}
}

func supplyChainNotificationDetailSideAuthorizationRequest(side repository.SupplyChainNotificationDetailSide) SupplyChainNotificationDetailSideAuthorizationRequest {
	sources := make([]SupplyChainNotificationDetailSourceReference, 0, len(side.Sources))
	for _, source := range side.Sources {
		sources = append(sources, SupplyChainNotificationDetailSourceReference{
			EvidenceID: strings.TrimSpace(source.EvidenceID), AccountID: strings.TrimSpace(source.AccountID),
			SourceType: strings.TrimSpace(source.SourceType), SessionID: strings.TrimSpace(source.SessionID),
			MessageID: strings.TrimSpace(source.MessageID), ExternalEventID: strings.TrimSpace(source.ExternalEventID),
			AuthorID: strings.TrimSpace(source.AuthorID),
		})
	}
	return SupplyChainNotificationDetailSideAuthorizationRequest{
		GroupID: side.GroupID, GroupVersion: side.GroupVersion,
		CustomerID: side.CustomerID, ItemID: side.ItemID, SourceAccountID: side.AccountID, Sources: sources,
	}
}

func (service *supplyChainNotificationDetailService) resolveSupplyChainNotificationAuthorization(ctx context.Context, record *repository.SupplyChainNotificationDetailRecord, request SupplyChainNotificationDetailAuthorizationRequest) (SupplyChainNotificationDetailAuthorization, error) {
	if service.authorizer == nil {
		return supplyChainNotificationDetailDeniedAuthorization(request, record), nil
	}
	authorization, err := service.authorizer.AuthorizeSupplyChainNotificationDetail(ctx, request)
	if err != nil {
		return SupplyChainNotificationDetailAuthorization{}, errors.Join(ErrSupplyChainNotificationDetailUnavailable, err)
	}
	return authorization, nil
}

func supplyChainNotificationDetailDeniedAuthorization(request SupplyChainNotificationDetailAuthorizationRequest, record *repository.SupplyChainNotificationDetailRecord) SupplyChainNotificationDetailAuthorization {
	return SupplyChainNotificationDetailAuthorization{
		TenantID: request.TenantID, ViewerUserID: request.ViewerUserID,
		NotificationID: request.NotificationID, RecipientID: request.RecipientID,
		BuyerGroup:  SupplyChainNotificationGroupMembershipProof{GroupID: request.Buyer.GroupID, Version: request.Buyer.GroupVersion, Current: record.Buyer.CurrentMember},
		SellerGroup: SupplyChainNotificationGroupMembershipProof{GroupID: request.Seller.GroupID, Version: request.Seller.GroupVersion, Current: record.Seller.CurrentMember},
		Buyer:       supplyChainNotificationDetailDeniedObjectAuthorization(request.TenantID, request.Buyer),
		Seller:      supplyChainNotificationDetailDeniedObjectAuthorization(request.TenantID, request.Seller),
	}
}

func supplyChainNotificationDetailDeniedObjectAuthorization(tenantID uint, side SupplyChainNotificationDetailSideAuthorizationRequest) SupplyChainNotificationDetailObjectAuthorization {
	sources := make([]SupplyChainNotificationDetailSourceAuthorization, 0, len(side.Sources))
	for _, source := range side.Sources {
		sources = append(sources, SupplyChainNotificationDetailSourceAuthorization{
			EvidenceID: source.EvidenceID, AccountID: source.AccountID, SourceType: source.SourceType,
			SessionID: source.SessionID, MessageID: source.MessageID, ExternalEventID: source.ExternalEventID,
			AuthorID: source.AuthorID, Visible: false,
		})
	}
	return SupplyChainNotificationDetailObjectAuthorization{TenantID: tenantID, Proven: true, Customer: false, Item: false, Sources: sources}
}

func supplyChainNotificationDetailAuthorizationMatches(record *repository.SupplyChainNotificationDetailRecord, request SupplyChainNotificationDetailRequest, authorization SupplyChainNotificationDetailAuthorization, authorizationRequest SupplyChainNotificationDetailAuthorizationRequest) bool {
	if authorization.TenantID != record.TenantID || authorization.ViewerUserID != request.ViewerUserID ||
		authorization.NotificationID != request.NotificationID || authorization.RecipientID != request.RecipientID {
		return false
	}
	if authorization.BuyerGroup.GroupID != authorizationRequest.Buyer.GroupID || authorization.BuyerGroup.Version != authorizationRequest.Buyer.GroupVersion ||
		authorization.SellerGroup.GroupID != authorizationRequest.Seller.GroupID || authorization.SellerGroup.Version != authorizationRequest.Seller.GroupVersion {
		return false
	}
	if authorization.Buyer.TenantID != record.TenantID || authorization.Seller.TenantID != record.TenantID {
		return false
	}
	return true
}

func supplyChainNotificationDetailVisibilityProof(tenantID uint, side repository.SupplyChainNotificationDetailSide, authorization SupplyChainNotificationDetailObjectAuthorization) SupplyChainNotificationObjectVisibilityProof {
	type sourceKey struct {
		EvidenceID      string
		AccountID       string
		SourceType      string
		SessionID       string
		MessageID       string
		ExternalEventID string
		AuthorID        string
	}
	visibility := make(map[sourceKey]bool, len(authorization.Sources))
	for _, source := range authorization.Sources {
		key := sourceKey{
			EvidenceID: strings.TrimSpace(source.EvidenceID), AccountID: strings.TrimSpace(source.AccountID),
			SourceType: strings.ToLower(strings.TrimSpace(source.SourceType)), SessionID: strings.TrimSpace(source.SessionID),
			MessageID: strings.TrimSpace(source.MessageID), ExternalEventID: strings.TrimSpace(source.ExternalEventID),
			AuthorID: strings.TrimSpace(source.AuthorID),
		}
		if !supplyChainNotificationDetailSourceReferenceComplete(key.SourceType, key.EvidenceID, key.AccountID, key.SessionID, key.MessageID, key.AuthorID) {
			continue
		}
		if existing, exists := visibility[key]; exists {
			visibility[key] = existing && source.Visible
			continue
		}
		visibility[key] = source.Visible
	}
	sources := make([]SupplyChainNotificationSourceVisibilityProof, len(side.Sources))
	for index, source := range side.Sources {
		key := sourceKey{
			EvidenceID: strings.TrimSpace(source.EvidenceID), AccountID: strings.TrimSpace(source.AccountID),
			SourceType: strings.ToLower(strings.TrimSpace(source.SourceType)), SessionID: strings.TrimSpace(source.SessionID),
			MessageID: strings.TrimSpace(source.MessageID), ExternalEventID: strings.TrimSpace(source.ExternalEventID),
			AuthorID: strings.TrimSpace(source.AuthorID),
		}
		sources[index] = SupplyChainNotificationSourceVisibilityProof{
			EvidenceID: source.EvidenceID, AccountID: strings.TrimSpace(source.AccountID), SourceType: strings.TrimSpace(source.SourceType),
			SessionID: source.SessionID, MessageID: source.MessageID, ExternalEventID: strings.TrimSpace(source.ExternalEventID),
			AuthorID: strings.TrimSpace(source.AuthorID), Visible: visibility[key],
		}
	}
	return SupplyChainNotificationObjectVisibilityProof{
		TenantID: tenantID, Proven: authorization.Proven, Customer: authorization.Customer, Item: authorization.Item, Sources: sources,
	}
}

func supplyChainNotificationDetailSideSummary(side repository.SupplyChainNotificationDetailSide) SupplyChainNotificationSideSummary {
	sources := make([]SupplyChainNotificationSourceSummary, len(side.Sources))
	for index, source := range side.Sources {
		sources[index] = SupplyChainNotificationSourceSummary{
			EvidenceID: source.EvidenceID, AccountID: source.AccountID, SourceType: source.SourceType,
			SessionID: source.SessionID, MessageID: source.MessageID, ExternalEventID: source.ExternalEventID,
			AuthorID: source.AuthorID, AuthorName: source.AuthorName, OccurredAt: source.OccurredAt, ContentHash: source.ContentHash,
			SupportedField: source.SupportedField, Excerpt: source.Excerpt,
		}
	}
	return SupplyChainNotificationSideSummary{
		TenantID: side.TenantID, CustomerID: side.CustomerID, CustomerName: side.CustomerName,
		Channel: side.Channel, AccountID: side.AccountID, AccountName: side.AccountName,
		Role: side.Role, ItemID: side.ItemID, ItemName: side.ItemName, Specification: side.Specification,
		Price: side.Price, TimeLocation: side.TimeLocation, ItemStatus: side.ItemStatus, Historical: side.Historical,
		Sources: sources,
	}
}
