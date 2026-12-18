package service

import (
	"errors"
	"strings"
)

var ErrSupplyChainNotificationAuthorizationUnproven = errors.New("supply-chain notification authorization unproven")

const (
	SupplyChainNotificationFullView     = "full"
	SupplyChainNotificationSafeTaskView = "safe_task"
)

type SupplyChainNotificationProjectionInput struct {
	Baseline   SupplyChainNotificationBaseline
	Recipients []SupplyChainNotificationRecipientProof
	Buyer      SupplyChainNotificationSideSummary
	Seller     SupplyChainNotificationSideSummary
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
	SessionID string
	MessageID string
	Visible   bool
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
	Sources       []SupplyChainNotificationSourceSummary
}

type SupplyChainNotificationSourceSummary struct {
	SessionID string
	MessageID string
	Excerpt   string
}

type SupplyChainNotificationView struct {
	TenantID    uint
	EventID     string
	RecipientID string
	Kind        string
	Task        string
	Buyer       *SupplyChainNotificationSideSummary
	Seller      *SupplyChainNotificationSideSummary
	MatchExists *bool
	MatchCount  *uint64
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
				TenantID:    input.Baseline.TenantID,
				EventID:     input.Baseline.EventID,
				RecipientID: recipient.RecipientID,
				Kind:        SupplyChainNotificationFullView,
				Buyer:       &buyer,
				Seller:      &seller,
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
			!recipient.Buyer.Proven || !recipient.Seller.Proven || recipient.Buyer.TenantID != baseline.TenantID || recipient.Seller.TenantID != baseline.TenantID ||
			len(recipient.Buyer.Sources) != len(input.Buyer.Sources) || len(recipient.Seller.Sources) != len(input.Seller.Sources) ||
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
	if side.Role != expectedRole || strings.TrimSpace(side.Price) == "" {
		return false
	}
	for _, source := range side.Sources {
		if strings.TrimSpace(source.SessionID) == "" || strings.TrimSpace(source.MessageID) == "" {
			return false
		}
	}
	return true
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
		if sourceProof.SessionID != source.SessionID || sourceProof.MessageID != source.MessageID || !sourceProof.Visible {
			return false
		}
	}
	return true
}

func projectSupplyChainNotificationSide(side SupplyChainNotificationSideSummary) SupplyChainNotificationSideSummary {
	sources := make([]SupplyChainNotificationSourceSummary, len(side.Sources))
	for index, source := range side.Sources {
		sources[index] = SupplyChainNotificationSourceSummary{
			SessionID: source.SessionID,
			MessageID: source.MessageID,
			Excerpt:   source.Excerpt,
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
		Sources:       sources,
	}
}
