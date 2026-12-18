package service

import (
	"context"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

type SupplyChainQuerySourceStore interface {
	LoadSupplyChainQuerySourceMessage(context.Context, uint, string, string, string) (*model.MessageHub, error)
	LoadSupplyChainQuerySourceCustomers(context.Context, uint, string, string, string, string) ([]*model.Customer, error)
	LoadSupplyChainQueryCustomerByUnifiedID(context.Context, uint, string) (*model.Customer, error)
}

type SupplyChainQuerySourcePermissionResolver struct {
	permission *CustomerPermissionService
	store      SupplyChainQuerySourceStore
}

func NewSupplyChainQuerySourcePermissionResolver(
	permission *CustomerPermissionService,
	store SupplyChainQuerySourceStore,
) *SupplyChainQuerySourcePermissionResolver {
	return &SupplyChainQuerySourcePermissionResolver{permission: permission, store: store}
}

func (resolver *SupplyChainQuerySourcePermissionResolver) AuthorizeSupplyChainQuerySource(
	ctx context.Context,
	tenantID uint,
	viewerUserID uint,
	scope CustomerDataScope,
	source repository.SupplyChainQuerySourceReference,
) (bool, error) {
	if resolver == nil || resolver.permission == nil || resolver.store == nil ||
		ctx == nil || tenantID == 0 || viewerUserID == 0 || scope.UserID != viewerUserID ||
		(!scope.AllAccounts && !scope.RestrictedAccounts && len(scope.AccountRules) == 0) {
		return false, nil
	}
	contextTenantID, ok := tenant.FromContext(ctx)
	if !ok || contextTenantID == 0 || contextTenantID != tenantID || tenant.IsSystemScope(ctx) {
		return false, nil
	}
	accountID := strings.TrimSpace(source.AccountID)
	sessionID := strings.TrimSpace(source.SessionID)
	messageID := strings.TrimSpace(source.MessageID)
	authorID := strings.TrimSpace(source.AuthorID)
	if accountID == "" || sessionID == "" || messageID == "" || authorID == "" {
		return false, nil
	}
	message, err := resolver.store.LoadSupplyChainQuerySourceMessage(ctx, tenantID, accountID, sessionID, messageID)
	if err != nil {
		return false, err
	}
	if message == nil || message.TenantID != tenantID || message.ID == 0 || message.RecalledAt != nil ||
		message.Direction != "inbound" || message.AccountID != accountID || message.ConversationID != sessionID ||
		message.SenderID != authorID || strings.TrimSpace(message.Platform) == "" || strings.TrimSpace(message.MsgID) == "" {
		return false, nil
	}
	if inboxHubIsSelf(message, inboxHubSenderType(message)) || customerOriginMessageExcluded(message) {
		return false, nil
	}
	customers, err := resolver.store.LoadSupplyChainQuerySourceCustomers(
		ctx, tenantID, message.Platform, message.AccountID, message.ConversationID, message.MsgID,
	)
	if err != nil {
		return false, err
	}
	for _, customer := range customers {
		if customer == nil || customer.TenantID != tenantID || customer.MergedIntoID != "" || customer.DeletedAt.Valid {
			continue
		}
		origins, err := repository.CRMCustomerOrigins(ctx, customer)
		if err != nil {
			continue
		}
		for index := range origins {
			origin := origins[index]
			if !supplyChainQuerySourceOriginMatches(message, &origin) {
				continue
			}
			if !resolver.permission.CanAccess(scope, &origin) {
				continue
			}
			verified, err := resolver.supplyChainQuerySourceIdentityVerified(ctx, tenantID, message, &origin)
			if err != nil {
				return false, err
			}
			if verified {
				return true, nil
			}
		}
	}
	return false, nil
}

func supplyChainQuerySourceOriginMatches(message *model.MessageHub, origin *model.Customer) bool {
	if message == nil || origin == nil || origin.TenantID != message.TenantID {
		return false
	}
	if strings.TrimSpace(origin.SourceChannel) == "" || strings.TrimSpace(origin.SourceAccountID) == "" ||
		strings.TrimSpace(origin.SourceConversationID) == "" || strings.TrimSpace(origin.SourceMessageID) == "" ||
		strings.TrimSpace(origin.UnifiedID) == "" {
		return false
	}
	if origin.SourceAccountID != message.AccountID || origin.SourceConversationID != message.ConversationID ||
		origin.SourceMessageID != message.MsgID {
		return false
	}
	channel := normalizeCustomerOriginChannel(origin.SourceChannel)
	return customerOriginPlatformAllowed(message.Platform, customerOriginChannelAliases(channel))
}

func (resolver *SupplyChainQuerySourcePermissionResolver) supplyChainQuerySourceIdentityVerified(
	ctx context.Context,
	tenantID uint,
	message *model.MessageHub,
	origin *model.Customer,
) (bool, error) {
	if message == nil || origin == nil || message.TenantID != tenantID || origin.TenantID != tenantID {
		return false, nil
	}
	senderID := strings.TrimSpace(message.SenderID)
	if senderID == "" || inboxHubIsSelf(message, inboxHubSenderType(message)) {
		return false, nil
	}
	if message.IsGroup && (strings.TrimSpace(message.GroupID) == "" ||
		senderID == strings.TrimSpace(message.GroupID) ||
		senderID == strings.TrimSpace(message.ConversationID) ||
		senderID == strings.TrimSpace(message.SenderName)) {
		return false, nil
	}
	if isPersonalWechatPlatform(message.Platform) || isPersonalWechatPlatform(origin.SourceChannel) {
		identity, err := newPersonalWechatIdentity(ctx, tenantID, message.Platform, message.AccountID, senderID)
		if err != nil {
			return false, nil
		}
		if !identity.matches(origin) {
			return false, nil
		}
		if origin.UnifiedID == identity.unifiedID {
			return true, nil
		}
		current, err := resolver.store.LoadSupplyChainQueryCustomerByUnifiedID(ctx, tenantID, identity.unifiedID)
		if err != nil {
			return false, err
		}
		return current == nil, nil
	}
	return leadMiningUnifiedIDFor(message.Platform, message.AccountID, senderID) == origin.UnifiedID, nil
}
