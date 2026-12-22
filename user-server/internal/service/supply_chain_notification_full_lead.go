package service

import (
	"context"
	"net/url"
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

func supplyChainOutboxEventAccountForContent(dispatchContext *repository.SupplyChainOutboxDispatchContext) *repository.SupplyChainNotificationAccountContext {
	eventAccount := dispatchContext.BuyerAccount
	if raw := dispatchContext.Event.ChannelAccountID; raw != "" {
		if dispatchContext.SellerAccount != nil && dispatchContext.SellerAccount.Binding.ChannelAccountID == raw {
			eventAccount = dispatchContext.SellerAccount
		}
	}
	return eventAccount
}

func (dispatcher *SupplyChainOutboxDispatcher) supplyChainVerifyContentSide(
	ctx context.Context,
	tenantID uint,
	dispatchContext *repository.SupplyChainOutboxDispatchContext,
	eventAccount *repository.SupplyChainNotificationAccountContext,
	autoOwnerAuthorized bool,
	now time.Time,
	role string,
	items []repository.SupplyChainNotificationContentItem,
	pairItemID string,
	sideIndex int,
) string {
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
	eventAccount := supplyChainOutboxEventAccountForContent(dispatchContext)
	if eventAccount == nil {
		return nil, "acl_unverified"
	}
	if denial := dispatcher.supplyChainVerifyContentSide(
		ctx, tenantID, dispatchContext, eventAccount, autoOwnerAuthorized, now,
		model.SupplyChainRoleBuyer, dispatchContext.BuyerItems, dispatchContext.BuyerItem.ID, 0,
	); denial != "" {
		return nil, denial
	}
	if denial := dispatcher.supplyChainVerifyContentSide(
		ctx, tenantID, dispatchContext, eventAccount, autoOwnerAuthorized, now,
		model.SupplyChainRoleSeller, dispatchContext.SellerItems, dispatchContext.SellerItem.ID, 1,
	); denial != "" {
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

func (dispatcher *SupplyChainOutboxDispatcher) supplyChainConciseRuntimeValues(
	ctx context.Context,
	tenantID uint,
	dispatchContext *repository.SupplyChainOutboxDispatchContext,
	autoOwnerAuthorized bool,
	detailLink string,
	now time.Time,
) (map[string]string, string) {
	if dispatcher == nil || dispatchContext == nil || dispatcher.config.LiveVerifier == nil {
		return nil, "acl_unverified"
	}
	if dispatchContext.BuyerCustomer == nil || dispatchContext.SellerCustomer == nil {
		return nil, "customer_not_current"
	}
	if strings.TrimSpace(detailLink) == "" {
		return nil, "detail_url_unavailable"
	}
	eventAccount := supplyChainOutboxEventAccountForContent(dispatchContext)
	if eventAccount == nil {
		return nil, "acl_unverified"
	}
	buyerItems := []repository.SupplyChainNotificationContentItem{{
		Item: dispatchContext.BuyerItem, Revision: dispatchContext.BuyerRevision,
		Evidence: append([]model.SupplyChainItemEvidence(nil), dispatchContext.BuyerEvidence...),
		Account:  dispatchContext.BuyerAccount,
	}}
	sellerItems := []repository.SupplyChainNotificationContentItem{{
		Item: dispatchContext.SellerItem, Revision: dispatchContext.SellerRevision,
		Evidence: append([]model.SupplyChainItemEvidence(nil), dispatchContext.SellerEvidence...),
		Account:  dispatchContext.SellerAccount,
	}}
	if denial := dispatcher.supplyChainVerifyContentSide(
		ctx, tenantID, dispatchContext, eventAccount, autoOwnerAuthorized, now,
		model.SupplyChainRoleBuyer, buyerItems, dispatchContext.Pair.BuyerItemID, 0,
	); denial != "" {
		return nil, denial
	}
	if denial := dispatcher.supplyChainVerifyContentSide(
		ctx, tenantID, dispatchContext, eventAccount, autoOwnerAuthorized, now,
		model.SupplyChainRoleSeller, sellerItems, dispatchContext.Pair.SellerItemID, 1,
	); denial != "" {
		return nil, denial
	}
	values := map[string]string{
		SupplyChainNotificationVariableBuyerLead: supplyChainFormatCompactLead(
			"买方", dispatchContext.BuyerCustomer, dispatchContext.BuyerAccount, "需求清单", dispatchContext.BuyerRevision,
		),
		SupplyChainNotificationVariableSellerLead: supplyChainFormatCompactLead(
			"卖方", dispatchContext.SellerCustomer, dispatchContext.SellerAccount, "服务清单", dispatchContext.SellerRevision,
		),
		SupplyChainNotificationVariableBuyerEvidenceURL: supplyChainNotificationEvidenceLink(
			ctx, dispatchContext.BuyerCustomer.ID, dispatchContext.BuyerEvidence, detailLink,
			SupplyChainNotificationVariableBuyerEvidenceURL,
		),
		SupplyChainNotificationVariableSellerEvidenceURL: supplyChainNotificationEvidenceLink(
			ctx, dispatchContext.SellerCustomer.ID, dispatchContext.SellerEvidence, detailLink,
			SupplyChainNotificationVariableSellerEvidenceURL,
		),
		SupplyChainNotificationVariableBuyerConversationURL: supplyChainNotificationConversationLink(
			ctx, dispatchContext.BuyerEvidence, detailLink, SupplyChainNotificationVariableBuyerConversationURL,
		),
		SupplyChainNotificationVariableSellerConversationURL: supplyChainNotificationConversationLink(
			ctx, dispatchContext.SellerEvidence, detailLink, SupplyChainNotificationVariableSellerConversationURL,
		),
	}
	for name, value := range values {
		if strings.TrimSpace(value) == "" {
			return nil, "content_unavailable"
		}
		values[name] = supplyChainCleanContentText(value)
	}
	return values, ""
}

func supplyChainNotificationPrimaryEvidence(evidence []model.SupplyChainItemEvidence) (model.SupplyChainItemEvidence, bool) {
	for _, row := range evidence {
		switch strings.ToLower(strings.TrimSpace(row.SourceType)) {
		case "system_message", "external_event":
			return row, true
		}
	}
	for _, row := range evidence {
		if strings.ToLower(strings.TrimSpace(row.SourceType)) == "manual" {
			return row, true
		}
	}
	return model.SupplyChainItemEvidence{}, false
}

func supplyChainNotificationFrontendFragmentLink(
	ctx context.Context,
	fragmentPath string,
	query string,
	variableName string,
	detailLink string,
) string {
	base := supplyChainNotificationFrontendBaseURL(ctx)
	if base == "" {
		return detailLink
	}
	link := base + "/#/" + strings.TrimPrefix(fragmentPath, "/")
	if query != "" {
		link += "?" + query
	}
	if !validSupplyChainNotificationFullLeadLinkForVariable(variableName, link) {
		return detailLink
	}
	return link
}

func supplyChainNotificationEvidenceLink(
	ctx context.Context,
	customerID string,
	evidence []model.SupplyChainItemEvidence,
	detailLink string,
	variableName string,
) string {
	primary, exists := supplyChainNotificationPrimaryEvidence(evidence)
	if !exists {
		return detailLink
	}
	customerID = strings.TrimSpace(customerID)
	if customerID == "" {
		return detailLink
	}
	sourceType := strings.ToLower(strings.TrimSpace(primary.SourceType))
	query := "id=" + url.QueryEscape(customerID) + "&tab=communications"
	if sourceType == "manual" {
		return supplyChainNotificationFrontendFragmentLink(ctx, "/customer360/list", query, variableName, detailLink)
	}
	if sourceType != "system_message" && sourceType != "external_event" {
		return detailLink
	}
	accountID := strings.TrimSpace(primary.ChannelAccountID)
	conversationID := strings.TrimSpace(primary.ConversationID)
	messageID := strings.TrimSpace(primary.ExternalEventID)
	if primary.SystemMessageID > 0 {
		messageID = strconv.FormatUint(primary.SystemMessageID, 10)
	}
	authorID := strings.TrimSpace(primary.AuthorID)
	if accountID == "" || conversationID == "" || messageID == "" || authorID == "" {
		return detailLink
	}
	query += "&account_id=" + url.QueryEscape(accountID) +
		"&session_id=" + url.QueryEscape(conversationID) +
		"&message_id=" + url.QueryEscape(messageID) +
		"&author_id=" + url.QueryEscape(authorID)
	return supplyChainNotificationFrontendFragmentLink(ctx, "/customer360/list", query, variableName, detailLink)
}

func supplyChainNotificationConversationLink(
	ctx context.Context,
	evidence []model.SupplyChainItemEvidence,
	detailLink string,
	variableName string,
) string {
	primary, exists := supplyChainNotificationPrimaryEvidence(evidence)
	if !exists {
		return detailLink
	}
	sourceType := strings.ToLower(strings.TrimSpace(primary.SourceType))
	if sourceType != "system_message" && sourceType != "external_event" {
		return detailLink
	}
	accountID := strings.TrimSpace(primary.ChannelAccountID)
	conversationID := strings.TrimSpace(primary.ConversationID)
	authorID := strings.TrimSpace(primary.AuthorID)
	if accountID == "" || conversationID == "" || authorID == "" {
		return detailLink
	}
	query := "account_id=" + url.QueryEscape(accountID) +
		"&conversation_id=" + url.QueryEscape(conversationID) +
		"&sender_id=" + url.QueryEscape(authorID)
	return supplyChainNotificationFrontendFragmentLink(ctx, "/messageHub/list", query, variableName, detailLink)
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
