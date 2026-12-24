package service

import (
	"context"
	"errors"
	"sort"
	"strconv"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

func (s *CustomerPermissionService) ResolveSupplyChainObjectScope(ctx context.Context, userID uint) (CustomerDataScope, error) {
	if s == nil {
		return CustomerDataScope{UserID: userID, RestrictedAccounts: true}, errors.New("供应链对象权限服务不可用")
	}
	scope, err := s.Resolve(ctx, userID)
	if err != nil {
		return CustomerDataScope{UserID: userID, RestrictedAccounts: true}, err
	}
	if !scope.AllAccounts {
		return scope, nil
	}
	return s.resolveSupplyChainExplicitObjectScope(ctx, userID)
}

func (s *CustomerPermissionService) resolveSupplyChainExplicitObjectScope(ctx context.Context, userID uint) (CustomerDataScope, error) {
	scope := CustomerDataScope{UserID: userID, RestrictedAccounts: true}
	if ctx == nil || userID == 0 || s == nil || s.scopeSvc == nil {
		return scope, nil
	}
	tenantID, ok := tenant.FromContext(ctx)
	if !ok || tenantID == 0 || tenant.IsSystemScope(ctx) {
		return scope, errors.New("缺少租户上下文，无法解析供应链对象权限")
	}
	if s.scopeSvc.userRepo != nil {
		user, err := s.scopeSvc.userRepo.GetByID(ctx, userID)
		if err != nil {
			return scope, err
		}
		if user == nil || user.TenantID != tenantID || user.Status != 1 || !user.Enabled {
			return scope, nil
		}
	}
	var businessAuthorizations []model.BusinessAccountAuthorization
	if s.scopeSvc.authRepo != nil {
		loaded, err := s.scopeSvc.authRepo.ListByUser(ctx, userID)
		if err != nil {
			return scope, err
		}
		businessAuthorizations = loaded
	}
	var channelAuthorizations []model.ChannelAccountAuthorization
	if s.authRepo != nil {
		loaded, err := s.authRepo.ListByUser(ctx, userID)
		if err != nil {
			return scope, err
		}
		channelAuthorizations = loaded
	}
	businessAccountIDs := make([]string, 0, len(businessAuthorizations))
	businessWritable := make(map[string]bool, len(businessAuthorizations))
	for _, authorization := range businessAuthorizations {
		reference := strings.TrimSpace(authorization.AccountID)
		access := strings.ToLower(strings.TrimSpace(authorization.Scope))
		if authorization.DeletedAt != nil || reference == "" ||
			(authorization.TenantID != 0 && authorization.TenantID != tenantID) ||
			(access != "" && access != "read" && access != "write" && access != "manage") {
			continue
		}
		if _, seen := businessWritable[reference]; !seen {
			businessAccountIDs = append(businessAccountIDs, reference)
		}
		businessWritable[reference] = businessWritable[reference] || access != "read"
	}
	if len(businessAccountIDs) == 0 && len(channelAuthorizations) == 0 {
		return scope, nil
	}
	if s.accountRepo == nil || !s.accountRepo.Available() {
		return scope, repository.ErrChannelStoreUnavailable
	}
	channelIDs := make([]uint, 0, len(channelAuthorizations)+len(businessAccountIDs))
	businessAccountNumeric := make(map[string]uint, len(businessAccountIDs))
	for _, reference := range businessAccountIDs {
		if id, parseErr := strconv.ParseUint(reference, 10, strconv.IntSize); parseErr == nil {
			if id > 0 && strconv.FormatUint(id, 10) == reference {
				businessAccountNumeric[reference] = uint(id)
				channelIDs = append(channelIDs, uint(id))
			}
			continue
		}
		account, lookupErr := s.accountRepo.GetByIdentifyCode(ctx, reference)
		if errors.Is(lookupErr, repository.ErrAmbiguousIdentifyCode) {
			continue
		}
		if lookupErr != nil {
			return scope, lookupErr
		}
		if account != nil && account.TenantID == tenantID {
			businessAccountNumeric[reference] = account.ID
			channelIDs = append(channelIDs, account.ID)
		}
	}
	for _, authorization := range channelAuthorizations {
		if authorization.TenantID != 0 && authorization.TenantID != tenantID {
			continue
		}
		if authorization.ChannelAccountID > 0 {
			channelIDs = append(channelIDs, authorization.ChannelAccountID)
		}
	}
	accounts, err := s.accountRepo.GetByIDs(ctx, tenantID, channelIDs)
	if err != nil {
		return scope, err
	}
	references := make(map[uint][]string, len(accounts))
	for _, account := range accounts {
		references[account.ID] = []string{strconv.FormatUint(uint64(account.ID), 10)}
	}
	if reader, ok := s.accountRepo.(repository.CRMAccountReferenceReader); ok {
		references, err = reader.GetCRMSourceReferences(ctx, tenantID, channelIDs)
		if err != nil {
			return scope, err
		}
	}
	rules := make([]CustomerAccountRule, 0, len(businessAccountIDs)+len(channelAuthorizations))
	seen := make(map[string]bool)
	addRule := func(id uint, industries []string, role string) {
		idReference := strconv.FormatUint(uint64(id), 10)
		if !containsCRMString(references[id], idReference) {
			return
		}
		rule := CustomerAccountRule{AccountID: idReference, SourceAccountIDs: references[id], Industries: industries, Role: role}
		if role == "owner_viewer" {
			rule.Role, rule.OwnerUserID = "viewer", userID
		}
		rules = append(rules, rule)
		seen[idReference] = true
	}
	for _, reference := range businessAccountIDs {
		id := businessAccountNumeric[reference]
		if id == 0 || !containsCRMString(references[id], reference) {
			continue
		}
		role := "viewer"
		if businessWritable[reference] {
			role = "writer"
			scope.WriteAccountIDs = append(scope.WriteAccountIDs, strconv.FormatUint(uint64(id), 10))
		}
		addRule(id, nil, role)
	}
	for _, authorization := range channelAuthorizations {
		if authorization.TenantID != 0 && authorization.TenantID != tenantID {
			continue
		}
		industries, valid := parseVisibleIndustries(authorization.VisibleIndustryScope)
		role := strings.ToLower(strings.TrimSpace(authorization.Role))
		if _, _, validRole := channelGrantAccess(role); !valid || !validRole {
			continue
		}
		addRule(authorization.ChannelAccountID, industries, role)
	}
	for id := range seen {
		scope.AccountIDs = append(scope.AccountIDs, id)
	}
	sort.Strings(scope.AccountIDs)
	sort.Strings(scope.WriteAccountIDs)
	scope.AccountRules = rules
	return scope, nil
}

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
		message.SenderID != authorID || strings.TrimSpace(message.GroupCode) == "" || strings.TrimSpace(message.MsgID) == "" {
		return false, nil
	}
	if inboxHubIsSelf(message, inboxHubSenderType(message)) || customerOriginMessageExcluded(message) {
		return false, nil
	}
	customers, err := resolver.store.LoadSupplyChainQuerySourceCustomers(
		ctx, tenantID, message.GroupCode, message.AccountID, message.ConversationID, message.MsgID,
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
	return customerOriginPlatformAllowed(message.GroupCode, customerOriginChannelAliases(channel))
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
	messagePlatform := messageSourcePlatform(message)
	if isPersonalWechatPlatform(messagePlatform) || isPersonalWechatPlatform(origin.SourceChannel) {
		identity, err := newPersonalWechatIdentity(ctx, tenantID, messagePlatform, message.AccountID, senderID)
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
	if leadMiningUnifiedIDFor(message.GroupCode, message.AccountID, senderID) == origin.UnifiedID {
		return true, nil
	}
	channel := normalizeCustomerOriginChannel(origin.SourceChannel)
	if customerOriginPlatformAllowed(message.GroupCode, customerOriginChannelAliases(channel)) {
		return leadMiningUnifiedIDFor(channel, message.AccountID, senderID) == origin.UnifiedID, nil
	}
	return false, nil
}
