package service

import (
	"context"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

func supplyChainNotificationFullDetailLink(ctx context.Context, eventID string, recipientID uint64) (string, bool) {
	base := supplyChainNotificationFrontendBaseURL(ctx)
	if base == "" {
		return "", false
	}
	link := base + "/#/supply-chain/notifications/" + eventID + "/recipients/" + strconv.FormatUint(recipientID, 10)
	if !validSupplyChainNotificationFullLeadLink(link) {
		return "", false
	}
	return link, true
}

func (dispatcher *SupplyChainOutboxDispatcher) supplyChainFullContentRuntimeValues(
	ctx context.Context,
	tenantID uint,
	dispatchContext *repository.SupplyChainOutboxDispatchContext,
	autoOwnerAuthorized bool,
	now time.Time,
) (map[string]string, string) {
	if dispatcher == nil || dispatchContext == nil || dispatcher.config.LiveVerifier == nil {
		return nil, "acl_unverified"
	}
	if dispatchContext.BuyerCustomer == nil || dispatchContext.SellerCustomer == nil {
		return nil, "customer_not_current"
	}
	if len(dispatchContext.BuyerItems) == 0 || len(dispatchContext.SellerItems) == 0 {
		return nil, "content_unavailable"
	}
	eventAccount := dispatchContext.BuyerAccount
	if raw := dispatchContext.Event.ChannelAccountID; raw != "" {
		if dispatchContext.SellerAccount != nil && dispatchContext.SellerAccount.Binding.ChannelAccountID == raw {
			eventAccount = dispatchContext.SellerAccount
		}
	}
	if eventAccount == nil {
		return nil, "acl_unverified"
	}
	verifySide := func(role string, items []repository.SupplyChainNotificationContentItem, pairItemID string, sideIndex int) string {
		for index, contentItem := range items {
			visualRevision := repository.SupplyChainItemVisibleRevision(contentItem.Item)
			if denial := supplyChainOutboxItemDenial(
				tenantID, contentItem.Item, contentItem.Revision, contentItem.Evidence,
				role, contentItem.Item.ID, visualRevision, now,
			); denial != "" {
				return denial
			}
			if denial := supplyChainOutboxAccountDenial(tenantID, contentItem.Item.SourceAccountID, contentItem.Account); denial != "" {
				return denial
			}
			for _, evidence := range contentItem.Evidence {
				current, err := dispatcher.config.LiveVerifier.VerifySupplyChainNotificationSourceCurrent(
					ctx, tenantID, contentItem.Item, visualRevision, evidence,
				)
				if err != nil || !current {
					return "source_not_current"
				}
			}
			if autoOwnerAuthorized {
				if index == 0 && contentItem.Item.ID == pairItemID {
					continue
				}
				owned, err := dispatcher.config.LiveVerifier.VerifySupplyChainAccountOwnedByEmployee(
					ctx, tenantID, contentItem.Item.SourceAccountID, dispatchContext.Recipient.EmployeeUserID,
				)
				if err != nil || !owned {
					return "acl_unverified"
				}
				continue
			}
			side := supplyChainVisibilitySideForStored(&repository.SupplyChainMatchStoredItem{
				Item: contentItem.Item, Revision: contentItem.Revision, Evidence: contentItem.Evidence,
			})
			visibility, err := dispatcher.config.VisibilityAuthorizer.AuthorizeSupplyChainNotificationVisibility(ctx, SupplyChainNotificationVisibilityRequest{
				TenantID: tenantID, EmployeeUserID: dispatchContext.Recipient.EmployeeUserID,
				GroupID: eventAccount.Group.GroupID, GroupVersion: eventAccount.Group.Version,
				Buyer: side, Seller: side,
			})
			if err != nil {
				return "acl_unverified"
			}
			sideResult := visibility.Buyer
			if sideIndex == 1 {
				sideResult = visibility.Seller
			}
			if !supplyChainOutboxSideVisibilityComplete(sideResult, len(side.Sources)) {
				return "acl_unverified"
			}
		}
		return ""
	}
	if denial := verifySide(model.SupplyChainRoleBuyer, dispatchContext.BuyerItems, dispatchContext.BuyerItem.ID, 0); denial != "" {
		return nil, denial
	}
	if denial := verifySide(model.SupplyChainRoleSeller, dispatchContext.SellerItems, dispatchContext.SellerItem.ID, 1); denial != "" {
		return nil, denial
	}
	values := map[string]string{
		SupplyChainNotificationVariableBuyerProfile: supplyChainFormatCustomerProfile(
			"需求方（买方）", dispatchContext.BuyerCustomer, dispatchContext.BuyerTags, dispatchContext.BuyerAccount,
		),
		SupplyChainNotificationVariableBuyerItems: supplyChainFormatContentItems(
			"需求清单", dispatchContext.BuyerItems, dispatchContext.BuyerItemsOmitted,
		),
		SupplyChainNotificationVariableSellerProfile: supplyChainFormatCustomerProfile(
			"服务方（卖方）", dispatchContext.SellerCustomer, dispatchContext.SellerTags, dispatchContext.SellerAccount,
		),
		SupplyChainNotificationVariableSellerItems: supplyChainFormatContentItems(
			"服务清单", dispatchContext.SellerItems, dispatchContext.SellerItemsOmitted,
		),
		SupplyChainNotificationVariableMatchSummary: supplyChainFormatMatchSummary(dispatchContext.Pair, dispatchContext.Scope),
	}
	for name, value := range values {
		if strings.TrimSpace(value) == "" {
			return nil, "content_unavailable"
		}
		values[name] = supplyChainCleanContentText(value)
	}
	return values, ""
}

func supplyChainOutboxSideVisibilityComplete(result SupplyChainNotificationVisibilitySideResult, expectedSources int) bool {
	if !result.Proven || !result.Customer || !result.Item || expectedSources <= 0 || len(result.Sources) != expectedSources {
		return false
	}
	for _, visible := range result.Sources {
		if !visible {
			return false
		}
	}
	return true
}
