package router

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"gorm.io/gorm"
)

type supplyChainSourceACL struct {
	database          *gorm.DB
	permission        *service.CustomerPermissionService
	sourcePermissions *service.SupplyChainQuerySourcePermissionResolver
}

func newSupplyChainSourceACL(database *gorm.DB) *supplyChainSourceACL {
	permission := service.NewCustomerPermissionService()
	return &supplyChainSourceACL{
		database:   database,
		permission: permission,
		sourcePermissions: service.NewSupplyChainQuerySourcePermissionResolver(
			permission,
			repository.NewSupplyChainQuerySourceStoreWithDB(database),
		),
	}
}

func newSupplyChainNotificationDetailAuthorizer(database *gorm.DB) service.SupplyChainNotificationDetailAuthorizer {
	return newSupplyChainSourceACL(database)
}

func newSupplyChainEmployeeEvidenceAuthorizer(database *gorm.DB) service.SupplyChainEmployeeActionAuthorizer {
	return newSupplyChainSourceACL(database)
}

func newCRMAssistantReadOnlyExecutorForProduction(database *gorm.DB) *service.CRMAssistantReadOnlyExecutor {
	executor := service.NewCRMAssistantReadOnlyExecutor(database)
	if database != nil {
		acl := newSupplyChainSourceACL(database)
		executor.SetSupplyChainAssistant(service.NewSupplyChainAssistantToolsetWithSourceAuthorizer(database, acl))
	}
	return executor
}

func supplyChainACLContextTenantAllowed(ctx context.Context, tenantID uint) bool {
	if ctx == nil || tenantID == 0 || tenant.IsSystemScope(ctx) {
		return false
	}
	current, ok := tenant.FromContext(ctx)
	return ok && current != 0 && current == tenantID
}

func (acl *supplyChainSourceACL) resolveViewerScope(ctx context.Context, tenantID, viewerUserID uint) (service.CustomerDataScope, bool, error) {
	if acl == nil || acl.permission == nil || !supplyChainACLContextTenantAllowed(ctx, tenantID) || viewerUserID == 0 {
		return service.CustomerDataScope{}, false, nil
	}
	scope, err := acl.permission.Resolve(ctx, viewerUserID)
	if err != nil {
		return scope, false, err
	}
	if scope.UserID != viewerUserID {
		return scope, false, nil
	}
	if !scope.AllAccounts && !scope.RestrictedAccounts && len(scope.AccountRules) == 0 {
		return scope, false, nil
	}
	return scope, true, nil
}

func (acl *supplyChainSourceACL) authorizeSource(
	ctx context.Context,
	tenantID uint,
	viewerUserID uint,
	scope service.CustomerDataScope,
	reference repository.SupplyChainQuerySourceReference,
) (bool, error) {
	if acl == nil || acl.sourcePermissions == nil {
		return false, nil
	}
	allowed, err := acl.sourcePermissions.AuthorizeSupplyChainQuerySource(ctx, tenantID, viewerUserID, scope, reference)
	if err != nil {
		return false, err
	}
	if !allowed {
		return false, nil
	}
	return supplyChainCustomerScopeAllowsAccount(scope, reference.AccountID), nil
}

func (acl *supplyChainSourceACL) AuthorizeSupplyChainAssistantSource(
	ctx context.Context,
	request service.SupplyChainAssistantSourceAuthorization,
) (bool, error) {
	if acl == nil || acl.database == nil || acl.permission == nil || acl.sourcePermissions == nil ||
		request.TenantID == 0 || request.ViewerUserID == 0 || !supplyChainACLContextTenantAllowed(ctx, request.TenantID) {
		return false, nil
	}
	scope, ok, err := acl.resolveViewerScope(ctx, request.TenantID, request.ViewerUserID)
	if err != nil || !ok {
		return false, err
	}
	return acl.authorizeSource(ctx, request.TenantID, request.ViewerUserID, scope, repository.SupplyChainQuerySourceReference{
		AccountID: request.AccountID, SessionID: request.SessionID,
		MessageID: request.MessageID, AuthorID: request.AuthorID,
	})
}

func (acl *supplyChainSourceACL) customerCurrentlyAllowed(
	ctx context.Context,
	tenantID uint,
	scope service.CustomerDataScope,
	customerID string,
) (bool, error) {
	customerID = strings.TrimSpace(customerID)
	if customerID == "" {
		return false, nil
	}
	customer, err := acl.permission.GetByIDScoped(ctx, scope, customerID)
	if err != nil {
		if errors.Is(err, service.ErrCRMCustomerForbidden) || errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, err
	}
	if customer == nil || customer.TenantID != tenantID || customer.ID != customerID ||
		customer.MergedIntoID != "" || customer.DeletedAt.Valid {
		return false, nil
	}
	return acl.permission.CanAccess(scope, customer), nil
}

func supplyChainACLUserChannelIdentity(user model.SystemUser, identitySource string) string {
	switch strings.ToLower(strings.TrimSpace(identitySource)) {
	case "wecom":
		return strings.TrimSpace(user.WeComUserID)
	case "feishu":
		return strings.TrimSpace(user.FeishuOpenID)
	case "telegram":
		return strings.TrimSpace(user.TelegramChatID)
	default:
		return ""
	}
}

func supplyChainACLValidIdentitySource(identitySource string) bool {
	switch strings.ToLower(strings.TrimSpace(identitySource)) {
	case "wecom", "feishu", "telegram":
		return true
	default:
		return false
	}
}

func (acl *supplyChainSourceACL) accountChannelCode(ctx context.Context, tenantID uint, accountID string) (string, bool, error) {
	parsed, err := strconv.ParseUint(strings.TrimSpace(accountID), 10, 32)
	if err != nil || parsed == 0 {
		return "", false, nil
	}
	var account model.ChannelAccount
	err = acl.database.WithContext(ctx).
		Where("tenant_id = ? AND id = ?", tenantID, uint(parsed)).First(&account).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if account.TenantID != tenantID || account.ID != uint(parsed) {
		return "", false, nil
	}
	var channel model.Channel
	err = acl.database.WithContext(ctx).Where("id = ?", account.ChannelID).First(&channel).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	code := strings.ToLower(strings.TrimSpace(channel.Code))
	if !supplyChainACLValidIdentitySource(code) {
		return "", false, nil
	}
	return code, true, nil
}

func supplyChainNotificationDetailDeniedAuthorization(
	request service.SupplyChainNotificationDetailAuthorizationRequest,
) service.SupplyChainNotificationDetailAuthorization {
	return service.SupplyChainNotificationDetailAuthorization{
		TenantID: request.TenantID, ViewerUserID: request.ViewerUserID,
		NotificationID: request.NotificationID, RecipientID: request.RecipientID,
		BuyerGroup: service.SupplyChainNotificationGroupMembershipProof{
			GroupID: request.Buyer.GroupID, Version: request.Buyer.GroupVersion, Current: false,
		},
		SellerGroup: service.SupplyChainNotificationGroupMembershipProof{
			GroupID: request.Seller.GroupID, Version: request.Seller.GroupVersion, Current: false,
		},
		Buyer:  supplyChainNotificationDetailDeniedSide(request.TenantID, request.Buyer),
		Seller: supplyChainNotificationDetailDeniedSide(request.TenantID, request.Seller),
	}
}

func supplyChainNotificationDetailDeniedSide(
	tenantID uint,
	side service.SupplyChainNotificationDetailSideAuthorizationRequest,
) service.SupplyChainNotificationDetailObjectAuthorization {
	sources := make([]service.SupplyChainNotificationDetailSourceAuthorization, 0, len(side.Sources))
	for _, source := range side.Sources {
		sources = append(sources, service.SupplyChainNotificationDetailSourceAuthorization{
			AccountID: source.AccountID, SessionID: source.SessionID,
			MessageID: source.MessageID, AuthorID: source.AuthorID, Visible: false,
		})
	}
	return service.SupplyChainNotificationDetailObjectAuthorization{
		TenantID: tenantID, Proven: true, Customer: false, Item: false, Sources: sources,
	}
}

func (acl *supplyChainSourceACL) notificationEvent(
	ctx context.Context,
	tenantID uint,
	notificationID string,
) (model.SupplyChainNotificationEvent, bool, error) {
	var event model.SupplyChainNotificationEvent
	err := acl.database.WithContext(ctx).
		Where("tenant_id = ? AND id = ?", tenantID, notificationID).First(&event).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.SupplyChainNotificationEvent{}, false, nil
	}
	if err != nil {
		return model.SupplyChainNotificationEvent{}, false, err
	}
	if event.TenantID != tenantID || event.ID != notificationID ||
		strings.TrimSpace(event.PairID) == "" || strings.TrimSpace(event.ChannelAccountID) == "" || event.GroupVersion == 0 {
		return model.SupplyChainNotificationEvent{}, false, nil
	}
	return event, true, nil
}

func (acl *supplyChainSourceACL) notificationRecipient(
	ctx context.Context,
	tenantID uint,
	recipientID uint64,
	notificationID string,
	viewerUserID uint,
) (model.SupplyChainNotificationRecipient, bool, error) {
	var recipient model.SupplyChainNotificationRecipient
	err := acl.database.WithContext(ctx).
		Where("tenant_id = ? AND id = ? AND notification_id = ? AND employee_user_id = ?",
			tenantID, recipientID, notificationID, viewerUserID).
		First(&recipient).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.SupplyChainNotificationRecipient{}, false, nil
	}
	if err != nil {
		return model.SupplyChainNotificationRecipient{}, false, err
	}
	if recipient.TenantID != tenantID || recipient.ID != recipientID ||
		recipient.NotificationID != notificationID || recipient.EmployeeUserID != viewerUserID ||
		strings.TrimSpace(recipient.ChannelIdentity) == "" || recipient.IdentityVersion == 0 {
		return model.SupplyChainNotificationRecipient{}, false, nil
	}
	return recipient, true, nil
}

func (acl *supplyChainSourceACL) notificationPair(
	ctx context.Context,
	tenantID uint,
	pairID string,
	buyerItemID string,
	sellerItemID string,
) (model.SupplyChainMatchPair, bool, error) {
	var pair model.SupplyChainMatchPair
	err := acl.database.WithContext(ctx).
		Where("tenant_id = ? AND id = ?", tenantID, pairID).First(&pair).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.SupplyChainMatchPair{}, false, nil
	}
	if err != nil {
		return model.SupplyChainMatchPair{}, false, err
	}
	if pair.TenantID != tenantID || pair.ID != pairID || pair.InvalidatedAt != nil ||
		strings.TrimSpace(pair.BuyerItemID) == "" || strings.TrimSpace(pair.SellerItemID) == "" ||
		pair.BuyerItemID == pair.SellerItemID || pair.BuyerRevision == 0 || pair.SellerRevision == 0 ||
		pair.MatchScopeID == nil || pair.MatchScopeVersion == nil ||
		strings.TrimSpace(*pair.MatchScopeID) == "" || *pair.MatchScopeVersion == 0 ||
		pair.BuyerItemID != strings.TrimSpace(buyerItemID) || pair.SellerItemID != strings.TrimSpace(sellerItemID) {
		return model.SupplyChainMatchPair{}, false, nil
	}
	switch pair.Status {
	case "pending", "notified", "accepted":
	default:
		return model.SupplyChainMatchPair{}, false, nil
	}
	return pair, true, nil
}

func supplyChainNotificationEventMatchesSides(
	event model.SupplyChainNotificationEvent,
	request service.SupplyChainNotificationDetailAuthorizationRequest,
) bool {
	accountID := strings.TrimSpace(event.ChannelAccountID)
	if accountID == "" {
		return false
	}
	matched := false
	for _, side := range []service.SupplyChainNotificationDetailSideAuthorizationRequest{request.Buyer, request.Seller} {
		if strings.TrimSpace(side.SourceAccountID) != accountID {
			continue
		}
		if event.GroupVersion == 0 || uint64(event.GroupVersion) != uint64(side.GroupVersion) {
			return false
		}
		matched = true
	}
	return matched
}

func (acl *supplyChainSourceACL) notificationGroupCurrent(
	ctx context.Context,
	tenantID uint,
	viewerUserID uint,
	groupID string,
	groupVersion uint64,
	accountID string,
	eventChannelCode string,
	recipient model.SupplyChainNotificationRecipient,
) (bool, bool, error) {
	groupID = strings.TrimSpace(groupID)
	accountID = strings.TrimSpace(accountID)
	if acl == nil || acl.database == nil || groupID == "" || accountID == "" || groupVersion == 0 ||
		viewerUserID == 0 || !supplyChainACLValidIdentitySource(eventChannelCode) {
		return false, false, nil
	}
	var group model.SupplyChainAccountNotificationGroup
	err := acl.database.WithContext(ctx).
		Where("tenant_id = ? AND group_id = ?", tenantID, groupID).First(&group).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	if group.TenantID != tenantID || group.GroupID != groupID || group.Version == 0 || uint64(group.Version) != groupVersion {
		return false, false, nil
	}
	var assignment model.SupplyChainAccountGroupAssignment
	err = acl.database.WithContext(ctx).
		Where("tenant_id = ? AND channel_account_id = ?", tenantID, accountID).First(&assignment).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	if assignment.TenantID != tenantID || assignment.ChannelAccountID != accountID ||
		assignment.GroupID != groupID || uint64(assignment.GroupVersion) != groupVersion {
		return false, false, nil
	}
	var binding model.SupplyChainAccountBinding
	err = acl.database.WithContext(ctx).
		Where("tenant_id = ? AND channel_account_id = ?", tenantID, accountID).First(&binding).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	if binding.TenantID != tenantID || binding.ChannelAccountID != accountID || !binding.Enabled || binding.Version == 0 ||
		binding.AccountGroupID != groupID || uint64(binding.AccountGroupVersion) != groupVersion {
		return false, false, nil
	}
	var snapshot model.SupplyChainAccountGroupSnapshot
	err = acl.database.WithContext(ctx).
		Where("tenant_id = ? AND channel_account_id = ? AND group_id = ? AND group_version = ? AND employee_user_id = ?",
			tenantID, accountID, groupID, groupVersion, viewerUserID).
		First(&snapshot).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	if snapshot.TenantID != tenantID || snapshot.ChannelAccountID != accountID ||
		snapshot.GroupID != groupID || uint64(snapshot.GroupVersion) != groupVersion ||
		snapshot.EmployeeUserID != viewerUserID {
		return false, false, nil
	}
	if strings.TrimSpace(snapshot.ChannelIdentity) == "" ||
		snapshot.ChannelIdentity != strings.TrimSpace(recipient.ChannelIdentity) ||
		strings.ToLower(strings.TrimSpace(snapshot.IdentitySource)) != eventChannelCode {
		return true, false, nil
	}
	var employee model.SystemUser
	err = acl.database.WithContext(ctx).
		Where("tenant_id = ? AND id = ?", tenantID, viewerUserID).First(&employee).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return true, false, nil
	}
	if err != nil {
		return false, false, err
	}
	if employee.TenantID != tenantID || employee.ID != viewerUserID || employee.Status != 1 || !employee.Enabled {
		return true, false, nil
	}
	if supplyChainACLUserChannelIdentity(employee, eventChannelCode) != snapshot.ChannelIdentity {
		return true, false, nil
	}
	return true, true, nil
}

func (acl *supplyChainSourceACL) notificationItemCurrent(
	ctx context.Context,
	tenantID uint,
	side service.SupplyChainNotificationDetailSideAuthorizationRequest,
	role string,
	pair model.SupplyChainMatchPair,
) (bool, error) {
	itemID := pair.BuyerItemID
	revision := pair.BuyerRevision
	if role == model.SupplyChainRoleSeller {
		itemID = pair.SellerItemID
		revision = pair.SellerRevision
	}
	if strings.TrimSpace(itemID) == "" || revision == 0 || strings.TrimSpace(side.ItemID) != strings.TrimSpace(itemID) {
		return false, nil
	}
	var item model.SupplyChainItem
	err := acl.database.WithContext(ctx).
		Where("tenant_id = ? AND id = ?", tenantID, itemID).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if item.TenantID != tenantID || item.ID != itemID || item.CustomerID != strings.TrimSpace(side.CustomerID) ||
		item.Role != role || item.SourceAccountID != strings.TrimSpace(side.SourceAccountID) ||
		item.Status != model.SupplyChainStatusActive || item.CurrentRevision != revision {
		return false, nil
	}
	var revisionRow model.SupplyChainItemRevision
	err = acl.database.WithContext(ctx).
		Where("tenant_id = ? AND item_id = ? AND revision = ?", tenantID, itemID, revision).First(&revisionRow).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return revisionRow.TenantID == tenantID && revisionRow.ItemID == itemID && revisionRow.Revision == revision, nil
}

func (acl *supplyChainSourceACL) notificationDetailSideAuthorization(
	ctx context.Context,
	tenantID uint,
	viewerUserID uint,
	scope service.CustomerDataScope,
	recipient model.SupplyChainNotificationRecipient,
	pair model.SupplyChainMatchPair,
	eventChannelCode string,
	role string,
	side service.SupplyChainNotificationDetailSideAuthorizationRequest,
) (service.SupplyChainNotificationDetailObjectAuthorization, bool, error) {
	object := service.SupplyChainNotificationDetailObjectAuthorization{
		TenantID: tenantID, Proven: true, Customer: false, Item: false,
		Sources: make([]service.SupplyChainNotificationDetailSourceAuthorization, 0, len(side.Sources)),
	}
	for _, source := range side.Sources {
		object.Sources = append(object.Sources, service.SupplyChainNotificationDetailSourceAuthorization{
			AccountID: source.AccountID, SessionID: source.SessionID,
			MessageID: source.MessageID, AuthorID: source.AuthorID, Visible: false,
		})
	}
	groupCurrent, identityBound, err := acl.notificationGroupCurrent(
		ctx, tenantID, viewerUserID, side.GroupID, side.GroupVersion,
		side.SourceAccountID, eventChannelCode, recipient,
	)
	if err != nil {
		return object, false, err
	}
	customerAllowed, err := acl.customerCurrentlyAllowed(ctx, tenantID, scope, side.CustomerID)
	if err != nil {
		return object, false, err
	}
	itemMatches, err := acl.notificationItemCurrent(ctx, tenantID, side, role, pair)
	if err != nil {
		return object, false, err
	}
	accountAllowed := supplyChainCustomerScopeAllowsAccount(scope, side.SourceAccountID)
	object.Customer = groupCurrent && identityBound && customerAllowed
	object.Item = groupCurrent && identityBound && customerAllowed && itemMatches && accountAllowed
	for index, source := range side.Sources {
		sourceAllowed, err := acl.authorizeSource(ctx, tenantID, viewerUserID, scope, repository.SupplyChainQuerySourceReference{
			AccountID: strings.TrimSpace(source.AccountID), SessionID: strings.TrimSpace(source.SessionID),
			MessageID: strings.TrimSpace(source.MessageID), AuthorID: strings.TrimSpace(source.AuthorID),
		})
		if err != nil {
			return object, false, err
		}
		object.Sources[index].Visible = object.Customer && object.Item && sourceAllowed
	}
	return object, groupCurrent, nil
}

func (acl *supplyChainSourceACL) AuthorizeSupplyChainNotificationDetail(
	ctx context.Context,
	request service.SupplyChainNotificationDetailAuthorizationRequest,
) (service.SupplyChainNotificationDetailAuthorization, error) {
	denied := supplyChainNotificationDetailDeniedAuthorization(request)
	if acl == nil || acl.database == nil || acl.permission == nil || acl.sourcePermissions == nil ||
		request.TenantID == 0 || request.ViewerUserID == 0 ||
		strings.TrimSpace(request.NotificationID) == "" || request.RecipientID == 0 ||
		!supplyChainACLContextTenantAllowed(ctx, request.TenantID) {
		return denied, nil
	}
	scope, ok, err := acl.resolveViewerScope(ctx, request.TenantID, request.ViewerUserID)
	if err != nil {
		return denied, err
	}
	if !ok {
		return denied, nil
	}
	notificationID := strings.TrimSpace(request.NotificationID)
	event, eventOK, err := acl.notificationEvent(ctx, request.TenantID, notificationID)
	if err != nil {
		return denied, err
	}
	if !eventOK || !supplyChainNotificationEventMatchesSides(event, request) {
		return denied, nil
	}
	recipient, recipientOK, err := acl.notificationRecipient(
		ctx, request.TenantID, request.RecipientID, notificationID, request.ViewerUserID,
	)
	if err != nil {
		return denied, err
	}
	if !recipientOK {
		return denied, nil
	}
	pair, pairOK, err := acl.notificationPair(
		ctx, request.TenantID, event.PairID, request.Buyer.ItemID, request.Seller.ItemID,
	)
	if err != nil {
		return denied, err
	}
	if !pairOK {
		return denied, nil
	}
	eventChannelCode, codeOK, err := acl.accountChannelCode(ctx, request.TenantID, event.ChannelAccountID)
	if err != nil {
		return denied, err
	}
	if !codeOK {
		return denied, nil
	}
	buyerAuthorization, buyerGroupCurrent, err := acl.notificationDetailSideAuthorization(
		ctx, request.TenantID, request.ViewerUserID, scope, recipient, pair,
		eventChannelCode, model.SupplyChainRoleBuyer, request.Buyer,
	)
	if err != nil {
		return denied, err
	}
	sellerAuthorization, sellerGroupCurrent, err := acl.notificationDetailSideAuthorization(
		ctx, request.TenantID, request.ViewerUserID, scope, recipient, pair,
		eventChannelCode, model.SupplyChainRoleSeller, request.Seller,
	)
	if err != nil {
		return denied, err
	}
	result := denied
	result.BuyerGroup.Current = buyerGroupCurrent
	result.SellerGroup.Current = sellerGroupCurrent
	result.Buyer = buyerAuthorization
	result.Seller = sellerAuthorization
	return result, nil
}

func (acl *supplyChainSourceACL) AuthorizeSupplyChainEmployeeEvidence(
	ctx context.Context,
	tenantID uint,
	actorUserID uint,
	evidenceID string,
) (bool, error) {
	if acl == nil || acl.database == nil || acl.permission == nil || acl.sourcePermissions == nil ||
		!supplyChainACLContextTenantAllowed(ctx, tenantID) || actorUserID == 0 || strings.TrimSpace(evidenceID) == "" {
		return false, nil
	}
	scope, ok, err := acl.resolveViewerScope(ctx, tenantID, actorUserID)
	if err != nil || !ok {
		return false, err
	}
	var evidence model.SupplyChainItemEvidence
	err = acl.database.WithContext(ctx).
		Where("tenant_id = ? AND id = ?", tenantID, strings.TrimSpace(evidenceID)).First(&evidence).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if evidence.TenantID != tenantID || evidence.ID != strings.TrimSpace(evidenceID) ||
		strings.TrimSpace(evidence.ItemID) == "" || evidence.ItemRevision == 0 || strings.TrimSpace(evidence.AuthorID) == "" {
		return false, nil
	}
	var item model.SupplyChainItem
	err = acl.database.WithContext(ctx).
		Where("tenant_id = ? AND id = ?", tenantID, evidence.ItemID).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if item.TenantID != tenantID || item.ID != evidence.ItemID ||
		strings.TrimSpace(item.CustomerID) == "" || strings.TrimSpace(item.SourceAccountID) == "" {
		return false, nil
	}
	customerAllowed, err := acl.customerCurrentlyAllowed(ctx, tenantID, scope, item.CustomerID)
	if err != nil {
		return false, err
	}
	if !customerAllowed || !supplyChainCustomerScopeAllowsAccount(scope, item.SourceAccountID) {
		return false, nil
	}
	sourceType := strings.TrimSpace(evidence.SourceType)
	switch sourceType {
	case "manual":
		channelAccountID := strings.TrimSpace(evidence.ChannelAccountID)
		if evidence.SystemMessageID != 0 || strings.TrimSpace(evidence.ExternalEventID) != "" ||
			strings.TrimSpace(evidence.ConversationID) != "" ||
			strings.TrimSpace(evidence.SupportedField) == "" || strings.TrimSpace(evidence.QuoteReference) == "" ||
			(channelAccountID != "" && channelAccountID != strings.TrimSpace(item.SourceAccountID)) {
			return false, nil
		}
		return true, nil
	case "system_message", "external_event":
		accountID := strings.TrimSpace(evidence.ChannelAccountID)
		sessionID := strings.TrimSpace(evidence.ConversationID)
		authorID := strings.TrimSpace(evidence.AuthorID)
		messageID := ""
		if sourceType == "system_message" {
			if evidence.SystemMessageID > 0 {
				messageID = strconv.FormatUint(evidence.SystemMessageID, 10)
			}
		} else {
			messageID = strings.TrimSpace(evidence.ExternalEventID)
		}
		if accountID == "" || sessionID == "" || authorID == "" || messageID == "" {
			return false, nil
		}
		return acl.authorizeSource(ctx, tenantID, actorUserID, scope, repository.SupplyChainQuerySourceReference{
			AccountID: accountID, SessionID: sessionID, MessageID: messageID, AuthorID: authorID,
		})
	default:
		return false, nil
	}
}
