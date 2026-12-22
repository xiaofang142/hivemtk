package service

import (
	"errors"
	"strings"
	"time"
)

var ErrSupplyChainNotificationAuthorizationUnproven = errors.New("supply-chain notification authorization unproven")

const (
	SupplyChainNotificationFullView     = "full"
	SupplyChainNotificationSafeTaskView = "safe_task"
)

type SupplyChainNotificationProjectionInput struct {
	Baseline          SupplyChainNotificationBaseline
	Recipients        []SupplyChainNotificationRecipientProof
	Buyer             SupplyChainNotificationSideSummary
	Seller            SupplyChainNotificationSideSummary
	EventStatus       string
	EventViewLevel    string
	TemplateVersion   uint32
	GroupVersion      uint64
	PairID            string
	PairStatus        string
	FitClass          string
	QualificationJSON string
	PriceReason       string
	MatchScopeID      string
	MatchScopeVersion uint64
	MatchExists       *bool
	MatchCount        *uint64
}

type SupplyChainNotificationBaseline struct {
	TenantID           uint
	EventID            string
	BuyerGroupID       string
	BuyerGroupVersion  uint64
	SellerGroupID      string
	SellerGroupVersion uint64
}

type SupplyChainNotificationRecipientProof struct {
	TenantID         uint
	RecipientID      string
	GroupMemberships []SupplyChainNotificationGroupMembershipProof
	Buyer            SupplyChainNotificationObjectVisibilityProof
	Seller           SupplyChainNotificationObjectVisibilityProof
}

type SupplyChainNotificationGroupMembershipProof struct {
	GroupID string
	Version uint64
	Current bool
}

type SupplyChainNotificationObjectVisibilityProof struct {
	TenantID uint
	Proven   bool
	Customer bool
	Item     bool
	Sources  []SupplyChainNotificationSourceVisibilityProof
}

type SupplyChainNotificationSourceVisibilityProof struct {
	EvidenceID      string
	AccountID       string
	SourceType      string
	SessionID       string
	MessageID       string
	ExternalEventID string
	AuthorID        string
	Visible         bool
}

type SupplyChainNotificationSideSummary struct {
	TenantID      uint
	CustomerID    string
	CustomerName  string
	Channel       string
	AccountID     string
	AccountName   string
	Role          string
	ItemID        string
	ItemName      string
	Specification string
	Price         string
	TimeLocation  string
	ItemStatus    string
	Historical    bool
	Sources       []SupplyChainNotificationSourceSummary
}

type SupplyChainNotificationSourceSummary struct {
	EvidenceID      string
	AccountID       string
	SourceType      string
	SessionID       string
	MessageID       string
	ExternalEventID string
	AuthorID        string
	AuthorName      string
	OccurredAt      time.Time
	ContentHash     string
	SupportedField  string
	Excerpt         string
}

type SupplyChainEmployeeActionSummary struct {
	ID          string
	Action      string
	BeforeState string
	AfterState  string
	Reason      string
	OccurredAt  time.Time
}

type SupplyChainNotificationView struct {
	TenantID          uint
	EventID           string
	RecipientID       string
	Kind              string
	Task              string
	EventStatus       string
	EventViewLevel    string
	TemplateVersion   uint32
	GroupVersion      uint64
	PairID            string
	PairStatus        string
	FitClass          string
	QualificationJSON string
	PriceReason       string
	MatchScopeID      string
	MatchScopeVersion uint64
	Buyer             *SupplyChainNotificationSideSummary
	Seller            *SupplyChainNotificationSideSummary
	MatchExists       *bool
	MatchCount        *uint64
	EmployeeState     string
	NotificationRead  bool
	EmployeeTimeline  []SupplyChainEmployeeActionSummary
}

func ProjectSupplyChainNotification(input SupplyChainNotificationProjectionInput) ([]SupplyChainNotificationView, error) {
	if !validSupplyChainNotificationInput(input) {
		return nil, ErrSupplyChainNotificationAuthorizationUnproven
	}
	views := make([]SupplyChainNotificationView, 0, len(input.Recipients))
	for _, recipient := range input.Recipients {
		buyerGroupMember := supplyChainNotificationHasCurrentMembership(recipient.GroupMemberships, input.Baseline.BuyerGroupID, input.Baseline.BuyerGroupVersion)
		sellerGroupMember := supplyChainNotificationHasCurrentMembership(recipient.GroupMemberships, input.Baseline.SellerGroupID, input.Baseline.SellerGroupVersion)
		if !buyerGroupMember && !sellerGroupMember {
			return nil, ErrSupplyChainNotificationAuthorizationUnproven
		}
		if buyerGroupMember && sellerGroupMember &&
			supplyChainNotificationCanReadSide(recipient.Buyer, input.Buyer) &&
			supplyChainNotificationCanReadSide(recipient.Seller, input.Seller) {
			buyer := projectSupplyChainNotificationSide(input.Buyer)
			seller := projectSupplyChainNotificationSide(input.Seller)
			views = append(views, SupplyChainNotificationView{
				TenantID:          input.Baseline.TenantID,
				EventID:           input.Baseline.EventID,
				RecipientID:       recipient.RecipientID,
				Kind:              SupplyChainNotificationFullView,
				EventStatus:       input.EventStatus,
				EventViewLevel:    input.EventViewLevel,
				TemplateVersion:   input.TemplateVersion,
				GroupVersion:      input.GroupVersion,
				PairID:            input.PairID,
				PairStatus:        input.PairStatus,
				FitClass:          input.FitClass,
				QualificationJSON: input.QualificationJSON,
				PriceReason:       input.PriceReason,
				MatchScopeID:      input.MatchScopeID,
				MatchScopeVersion: input.MatchScopeVersion,
				MatchExists:       input.MatchExists,
				MatchCount:        input.MatchCount,
				Buyer:             &buyer,
				Seller:            &seller,
			})
			continue
		}
		views = append(views, SupplyChainNotificationView{
			TenantID:    input.Baseline.TenantID,
			EventID:     input.Baseline.EventID,
			RecipientID: recipient.RecipientID,
			Kind:        SupplyChainNotificationSafeTaskView,
			Task:        "有一条新的供需线索待处理",
		})
	}
	return views, nil
}

func validSupplyChainNotificationInput(input SupplyChainNotificationProjectionInput) bool {
	baseline := input.Baseline
	if baseline.TenantID == 0 || strings.TrimSpace(baseline.EventID) == "" || strings.TrimSpace(baseline.BuyerGroupID) == "" ||
		strings.TrimSpace(baseline.SellerGroupID) == "" || baseline.BuyerGroupVersion == 0 || baseline.SellerGroupVersion == 0 ||
		baseline.BuyerGroupID == baseline.SellerGroupID && baseline.BuyerGroupVersion != baseline.SellerGroupVersion ||
		len(input.Recipients) == 0 || !validSupplyChainNotificationSide(input.Buyer, baseline.TenantID, "buyer") ||
		!validSupplyChainNotificationSide(input.Seller, baseline.TenantID, "seller") {
		return false
	}
	recipientIDs := make(map[string]bool, len(input.Recipients))
	for _, recipient := range input.Recipients {
		if recipient.TenantID != baseline.TenantID || strings.TrimSpace(recipient.RecipientID) == "" || recipientIDs[recipient.RecipientID] ||
			recipient.Buyer.TenantID != baseline.TenantID || recipient.Seller.TenantID != baseline.TenantID ||
			!supplyChainNotificationHasCurrentMembership(recipient.GroupMemberships, baseline.BuyerGroupID, baseline.BuyerGroupVersion) &&
				!supplyChainNotificationHasCurrentMembership(recipient.GroupMemberships, baseline.SellerGroupID, baseline.SellerGroupVersion) {
			return false
		}
		recipientIDs[recipient.RecipientID] = true
	}
	return true
}

func validSupplyChainNotificationSide(side SupplyChainNotificationSideSummary, expectedTenantID uint, expectedRole string) bool {
	if side.TenantID != expectedTenantID || strings.TrimSpace(side.CustomerID) == "" || strings.TrimSpace(side.CustomerName) == "" ||
		strings.TrimSpace(side.Channel) == "" || strings.TrimSpace(side.AccountID) == "" ||
		strings.TrimSpace(side.AccountName) == "" || strings.TrimSpace(side.ItemID) == "" ||
		strings.TrimSpace(side.ItemName) == "" || strings.TrimSpace(side.Role) == "" || len(side.Sources) == 0 {
		return false
	}
	if side.Role != expectedRole {
		return false
	}
	for _, source := range side.Sources {
		if !supplyChainNotificationSourceIdentityComplete(source) {
			return false
		}
	}
	return true
}

func supplyChainNotificationSourceIdentityComplete(source SupplyChainNotificationSourceSummary) bool {
	sourceType := strings.ToLower(strings.TrimSpace(source.SourceType))
	if sourceType == "manual" {
		return strings.TrimSpace(source.EvidenceID) != "" && strings.TrimSpace(source.AuthorID) != ""
	}
	if sourceType == "external_event" {
		return strings.TrimSpace(source.EvidenceID) != "" && strings.TrimSpace(source.ExternalEventID) != ""
	}
	return strings.TrimSpace(source.AccountID) != "" && strings.TrimSpace(source.SessionID) != "" &&
		strings.TrimSpace(source.MessageID) != "" && strings.TrimSpace(source.AuthorID) != ""
}

func supplyChainNotificationHasCurrentMembership(
	memberships []SupplyChainNotificationGroupMembershipProof,
	groupID string,
	version uint64,
) bool {
	for _, membership := range memberships {
		if membership.GroupID == groupID && membership.Version == version && membership.Current {
			return true
		}
	}
	return false
}

func supplyChainNotificationCanReadSide(proof SupplyChainNotificationObjectVisibilityProof, side SupplyChainNotificationSideSummary) bool {
	if proof.TenantID != side.TenantID || !proof.Proven || !proof.Customer || !proof.Item || len(proof.Sources) != len(side.Sources) {
		return false
	}
	for index, sourceProof := range proof.Sources {
		source := side.Sources[index]
		if strings.TrimSpace(sourceProof.EvidenceID) != strings.TrimSpace(source.EvidenceID) ||
			strings.TrimSpace(sourceProof.AccountID) != strings.TrimSpace(source.AccountID) ||
			!strings.EqualFold(strings.TrimSpace(sourceProof.SourceType), strings.TrimSpace(source.SourceType)) ||
			strings.TrimSpace(sourceProof.SessionID) != strings.TrimSpace(source.SessionID) ||
			strings.TrimSpace(sourceProof.MessageID) != strings.TrimSpace(source.MessageID) ||
			strings.TrimSpace(sourceProof.ExternalEventID) != strings.TrimSpace(source.ExternalEventID) ||
			strings.TrimSpace(sourceProof.AuthorID) != strings.TrimSpace(source.AuthorID) || !sourceProof.Visible {
			return false
		}
	}
	return true
}

func projectSupplyChainNotificationSide(side SupplyChainNotificationSideSummary) SupplyChainNotificationSideSummary {
	sources := make([]SupplyChainNotificationSourceSummary, len(side.Sources))
	for index, source := range side.Sources {
		sources[index] = SupplyChainNotificationSourceSummary{
			EvidenceID:      source.EvidenceID,
			AccountID:       source.AccountID,
			SourceType:      source.SourceType,
			SessionID:       source.SessionID,
			MessageID:       source.MessageID,
			ExternalEventID: source.ExternalEventID,
			AuthorID:        source.AuthorID,
			AuthorName:      source.AuthorName,
			OccurredAt:      source.OccurredAt,
			ContentHash:     source.ContentHash,
			SupportedField:  source.SupportedField,
			Excerpt:         source.Excerpt,
		}
	}
	return SupplyChainNotificationSideSummary{
		TenantID:      side.TenantID,
		CustomerID:    side.CustomerID,
		CustomerName:  side.CustomerName,
		Channel:       side.Channel,
		AccountID:     side.AccountID,
		AccountName:   side.AccountName,
		Role:          side.Role,
		ItemID:        side.ItemID,
		ItemName:      side.ItemName,
		Specification: side.Specification,
		Price:         side.Price,
		TimeLocation:  side.TimeLocation,
		ItemStatus:    side.ItemStatus,
		Historical:    side.Historical,
		Sources:       sources,
	}
}
