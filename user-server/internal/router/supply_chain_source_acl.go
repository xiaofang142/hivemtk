package router

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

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
	executor := service.NewCRMAssistantReadOnlyExecutor()
	if database != nil {
		acl := newSupplyChainSourceACL(database)
		store := repository.NewSupplyChainAssistantStoreWithDB(database)
		executor.SetSupplyChainAssistant(service.NewSupplyChainAssistantToolsetWithSourceAuthorizer(store, acl))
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
	scope, err := acl.permission.ResolveSupplyChainObjectScope(ctx, viewerUserID)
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
	if customerID == "" || acl == nil || acl.permission == nil || acl.database == nil {
		return false, nil
	}
	customer, err := repository.ResolveSupplyChainCustomerByID(ctx, acl.database, tenantID, customerID)
	if err != nil {
		if errors.Is(err, repository.ErrSupplyChainNotificationDetailForbidden) || errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, err
	}
	if customer == nil || customer.TenantID != tenantID {
		return false, nil
	}
	scoped, err := acl.permission.GetByIDScoped(ctx, scope, customer.ID)
	if err != nil {
		if errors.Is(err, service.ErrCRMCustomerForbidden) || errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, err
	}
	if scoped == nil || scoped.TenantID != tenantID || scoped.ID != customer.ID ||
		scoped.MergedIntoID != "" || scoped.DeletedAt.Valid {
		return false, nil
	}
	return acl.permission.CanAccess(scope, scoped), nil
}

func supplyChainACLUserChannelIdentity(user model.SystemUser, identitySource string) string {
	switch strings.ToLower(strings.TrimSpace(identitySource)) {
	case model.LeadNotifyChannelInApp:
		return strconv.FormatUint(uint64(user.ID), 10)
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
	case model.LeadNotifyChannelInApp, "wecom", "feishu", "telegram":
		return true
	default:
		return false
	}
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
			EvidenceID: source.EvidenceID, AccountID: source.AccountID, SourceType: source.SourceType,
			SessionID: source.SessionID, MessageID: source.MessageID, ExternalEventID: source.ExternalEventID,
			AuthorID: source.AuthorID, Visible: false,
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
		strings.TrimSpace(event.PairID) == "" || strings.TrimSpace(event.ChannelAccountID) == "" ||
		!supplyChainACLValidIdentitySource(event.Channel) || event.GroupVersion == 0 {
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
	if repository.IsSupplyChainAutoGroupIDForTenant(tenantID, groupID) {
		matched, ownerErr := repository.SupplyChainOwnerSnapshotContains(ctx, acl.database, tenantID, accountID, groupID, uint(groupVersion), viewerUserID, eventChannelCode, recipient.ChannelIdentity)
		if ownerErr != nil {
			return false, false, ownerErr
		}
		if !matched {
			return false, false, nil
		}
		var employee model.SystemUser
		err = acl.database.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, viewerUserID).First(&employee).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return true, false, nil
		}
		if err != nil {
			return false, false, err
		}
		if employee.TenantID != tenantID || employee.ID != viewerUserID || employee.Status != 1 || !employee.Enabled {
			return true, false, nil
		}
		if supplyChainACLUserChannelIdentity(employee, strings.ToLower(strings.TrimSpace(eventChannelCode))) != strings.TrimSpace(recipient.ChannelIdentity) {
			return true, false, nil
		}
		return true, true, nil
	}
	var snapshot model.SupplyChainAccountGroupSnapshot
	err = acl.database.WithContext(ctx).
		Where("tenant_id = ? AND channel_account_id = ? AND group_id = ? AND group_version = ? AND employee_user_id = ? AND channel_identity = ? AND LOWER(identity_source) = ?",
			tenantID, accountID, groupID, groupVersion, viewerUserID, strings.TrimSpace(recipient.ChannelIdentity), strings.ToLower(strings.TrimSpace(eventChannelCode))).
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
		!strings.EqualFold(strings.TrimSpace(snapshot.IdentitySource), strings.TrimSpace(eventChannelCode)) {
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
	if supplyChainACLUserChannelIdentity(employee, strings.ToLower(strings.TrimSpace(eventChannelCode))) != snapshot.ChannelIdentity {
		return true, false, nil
	}
	return true, true, nil
}

func (acl *supplyChainSourceACL) resolvedItemCustomerID(ctx context.Context, tenantID uint, item model.SupplyChainItem) (string, error) {
	customerID := strings.TrimSpace(item.CustomerID)
	if customerID == "" {
		return "", nil
	}
	customer, err := repository.ResolveSupplyChainCustomerForItem(ctx, acl.database, tenantID, item.ID, customerID, item.SourceAccountID)
	if err == nil && customer != nil {
		return customer.ID, nil
	}
	if errors.Is(err, repository.ErrSupplyChainNotificationDetailForbidden) || errors.Is(err, gorm.ErrRecordNotFound) {
		return "", nil
	}
	return "", err
}

func (acl *supplyChainSourceACL) resolvedCustomerID(ctx context.Context, tenantID uint, customerID string) (string, error) {
	customerID = strings.TrimSpace(customerID)
	if customerID == "" || acl == nil || acl.database == nil {
		return "", nil
	}
	customer, err := repository.ResolveSupplyChainCustomerByID(ctx, acl.database, tenantID, customerID)
	if err == nil && customer != nil {
		return customer.ID, nil
	}
	if errors.Is(err, repository.ErrSupplyChainNotificationDetailForbidden) || errors.Is(err, gorm.ErrRecordNotFound) {
		return "", nil
	}
	return "", err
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
	if item.TenantID != tenantID || item.ID != itemID ||
		item.Role != role || item.SourceAccountID != strings.TrimSpace(side.SourceAccountID) {
		return false, nil
	}
	customerID, err := acl.resolvedItemCustomerID(ctx, tenantID, item)
	if err != nil {
		return false, err
	}
	if customerID == "" {
		return false, nil
	}
	sideCustomerID, err := acl.resolvedCustomerID(ctx, tenantID, side.CustomerID)
	if err != nil {
		return false, err
	}
	if sideCustomerID == "" || customerID != sideCustomerID {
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
			EvidenceID: source.EvidenceID, AccountID: source.AccountID, SourceType: source.SourceType,
			SessionID: source.SessionID, MessageID: source.MessageID, ExternalEventID: source.ExternalEventID,
			AuthorID: source.AuthorID, Visible: false,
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
		sourceAllowed := false
		if strings.EqualFold(strings.TrimSpace(source.SourceType), "manual") {
			sourceAllowed, err = acl.notificationDetailManualEvidenceAllowed(ctx, tenantID, scope, side, role, pair, source)
		} else {
			var authorized bool
			authorized, err = acl.authorizeSource(ctx, tenantID, viewerUserID, scope, repository.SupplyChainQuerySourceReference{
				AccountID: strings.TrimSpace(source.AccountID), SessionID: strings.TrimSpace(source.SessionID),
				MessageID: strings.TrimSpace(source.MessageID), AuthorID: strings.TrimSpace(source.AuthorID),
			})
			sourceAllowed = authorized
		}
		if err != nil {
			return object, false, err
		}
		object.Sources[index].Visible = object.Customer && object.Item && sourceAllowed
	}
	return object, groupCurrent, nil
}

func (acl *supplyChainSourceACL) notificationDetailManualEvidenceAllowed(
	ctx context.Context,
	tenantID uint,
	scope service.CustomerDataScope,
	side service.SupplyChainNotificationDetailSideAuthorizationRequest,
	role string,
	pair model.SupplyChainMatchPair,
	source service.SupplyChainNotificationDetailSourceReference,
) (bool, error) {
	evidenceID := strings.TrimSpace(source.EvidenceID)
	if evidenceID == "" {
		return false, nil
	}
	itemID := pair.BuyerItemID
	revision := pair.BuyerRevision
	if role == model.SupplyChainRoleSeller {
		itemID = pair.SellerItemID
		revision = pair.SellerRevision
	}
	var evidence model.SupplyChainItemEvidence
	err := acl.database.WithContext(ctx).
		Where("tenant_id = ? AND id = ?", tenantID, evidenceID).First(&evidence).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if evidence.TenantID != tenantID || evidence.ID != evidenceID || evidence.ItemID != itemID || evidence.ItemRevision != revision ||
		evidence.SourceType != "manual" || evidence.SystemMessageID != 0 ||
		strings.TrimSpace(evidence.ExternalEventID) != "" || strings.TrimSpace(evidence.ConversationID) != "" ||
		strings.TrimSpace(evidence.AuthorID) == "" || strings.TrimSpace(evidence.SupportedField) == "" ||
		strings.TrimSpace(evidence.QuoteReference) == "" {
		return false, nil
	}
	evidenceAccountID := strings.TrimSpace(evidence.ChannelAccountID)
	sideAccountID := strings.TrimSpace(side.SourceAccountID)
	if evidenceAccountID != "" && evidenceAccountID != sideAccountID {
		return false, nil
	}
	return supplyChainCustomerScopeAllowsAccount(scope, sideAccountID), nil
}

func (acl *supplyChainSourceACL) supplyChainAutoOwnerSourceCurrent(
	ctx context.Context,
	tenantID uint,
	item model.SupplyChainItem,
	revision uint,
	source service.SupplyChainNotificationDetailSourceReference,
) (bool, error) {
	evidenceID := strings.TrimSpace(source.EvidenceID)
	if evidenceID == "" || acl == nil || acl.database == nil {
		return false, nil
	}
	var evidence model.SupplyChainItemEvidence
	err := acl.database.WithContext(ctx).
		Where("tenant_id = ? AND id = ?", tenantID, evidenceID).First(&evidence).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if strings.EqualFold(strings.TrimSpace(evidence.SourceType), "manual") &&
		strings.TrimSpace(source.SourceType) != "" &&
		!strings.EqualFold(strings.TrimSpace(source.SourceType), strings.TrimSpace(evidence.SourceType)) {
		return false, nil
	}
	return repository.SupplyChainNotificationEvidenceCurrent(ctx, acl.database, tenantID, item, revision, evidence)
}

func (acl *supplyChainSourceACL) currentSupplyChainNotificationAccountBinding(
	ctx context.Context,
	tenantID uint,
	accountID string,
) (model.SupplyChainAccountBinding, bool, error) {
	if acl == nil || acl.database == nil {
		return model.SupplyChainAccountBinding{}, false, nil
	}
	return repository.CurrentSupplyChainNotificationAccountBinding(ctx, acl.database, tenantID, accountID)
}

func (acl *supplyChainSourceACL) supplyChainAutoOwnerDetailAuthorization(
	ctx context.Context,
	request service.SupplyChainNotificationDetailAuthorizationRequest,
	denied service.SupplyChainNotificationDetailAuthorization,
	recipient model.SupplyChainNotificationRecipient,
	pair model.SupplyChainMatchPair,
	eventChannelCode string,
) (service.SupplyChainNotificationDetailAuthorization, bool, error) {
	result := denied
	result.BuyerGroup.Current = true
	result.SellerGroup.Current = true
	allowed := false
	for _, side := range []struct {
		itemID string
		role   string
		side   service.SupplyChainNotificationDetailSideAuthorizationRequest
	}{
		{itemID: strings.TrimSpace(pair.BuyerItemID), role: model.SupplyChainRoleBuyer, side: request.Buyer},
		{itemID: strings.TrimSpace(pair.SellerItemID), role: model.SupplyChainRoleSeller, side: request.Seller},
	} {
		if side.itemID == "" {
			return denied, false, nil
		}
		var item model.SupplyChainItem
		if err := acl.database.WithContext(ctx).Where("tenant_id = ? AND id = ?", request.TenantID, side.itemID).First(&item).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return denied, false, nil
			}
			return denied, false, err
		}
		if item.TenantID != request.TenantID || item.Role != side.role || strings.TrimSpace(item.SourceAccountID) == "" {
			return denied, false, nil
		}
		binding, bindingOK, bindingErr := acl.currentSupplyChainNotificationAccountBinding(ctx, request.TenantID, item.SourceAccountID)
		if bindingErr != nil {
			return denied, false, bindingErr
		}
		if !bindingOK ||
			!repository.IsSupplyChainAutoGroupIDForTenant(request.TenantID, binding.AccountGroupID) ||
			binding.AccountGroupID != strings.TrimSpace(side.side.GroupID) ||
			binding.AccountGroupVersion != uint(side.side.GroupVersion) {
			return denied, false, nil
		}
		owned, err := repository.SupplyChainAccountOwnedByEmployee(ctx, acl.database, request.TenantID, item.SourceAccountID, request.ViewerUserID)
		if err != nil {
			return denied, false, err
		}
		if owned {
			allowed = true
		}
	}
	if !allowed {
		return denied, false, nil
	}
	var employee model.SystemUser
	if err := acl.database.WithContext(ctx).Where("tenant_id = ? AND id = ?", request.TenantID, request.ViewerUserID).First(&employee).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return denied, false, nil
		}
		return denied, false, err
	}
	if employee.TenantID != request.TenantID || employee.Status != 1 || !employee.Enabled {
		return denied, false, nil
	}
	if supplyChainACLUserChannelIdentity(employee, eventChannelCode) != strings.TrimSpace(recipient.ChannelIdentity) {
		return denied, false, nil
	}
	buyerItemMatches, err := acl.notificationItemCurrent(ctx, request.TenantID, request.Buyer, model.SupplyChainRoleBuyer, pair)
	if err != nil {
		return denied, false, err
	}
	sellerItemMatches, err := acl.notificationItemCurrent(ctx, request.TenantID, request.Seller, model.SupplyChainRoleSeller, pair)
	if err != nil {
		return denied, false, err
	}
	buyerItem, err := acl.notificationDetailPairItem(ctx, request.TenantID, pair.BuyerItemID)
	if err != nil {
		return denied, false, err
	}
	sellerItem, err := acl.notificationDetailPairItem(ctx, request.TenantID, pair.SellerItemID)
	if err != nil {
		return denied, false, err
	}
	if !buyerItemMatches || !sellerItemMatches || buyerItem.ID == "" || sellerItem.ID == "" {
		result.Buyer = denied.Buyer
		result.Seller = denied.Seller
		return result, true, nil
	}
	buyerBase := buyerItemMatches
	sellerBase := sellerItemMatches
	buildSide := func(
		side service.SupplyChainNotificationDetailSideAuthorizationRequest,
		item model.SupplyChainItem,
		revision uint,
		base bool,
	) (service.SupplyChainNotificationDetailObjectAuthorization, error) {
		bases := base
		sources := make([]service.SupplyChainNotificationDetailSourceAuthorization, 0, len(side.Sources))
		for _, source := range side.Sources {
			visible := false
			if bases {
				current, sourceErr := acl.supplyChainAutoOwnerSourceCurrent(ctx, request.TenantID, item, revision, source)
				if sourceErr != nil {
					return service.SupplyChainNotificationDetailObjectAuthorization{}, sourceErr
				}
				visible = current
			}
			sources = append(sources, service.SupplyChainNotificationDetailSourceAuthorization{
				EvidenceID: source.EvidenceID, AccountID: source.AccountID, SourceType: source.SourceType,
				SessionID: source.SessionID, MessageID: source.MessageID, ExternalEventID: source.ExternalEventID,
				AuthorID: source.AuthorID, Visible: visible,
			})
		}
		return service.SupplyChainNotificationDetailObjectAuthorization{
			TenantID: request.TenantID, Proven: true, Customer: bases, Item: bases, Sources: sources,
		}, nil
	}
	buyerAuthorization, err := buildSide(request.Buyer, buyerItem, pair.BuyerRevision, buyerBase)
	if err != nil {
		return denied, false, err
	}
	sellerAuthorization, err := buildSide(request.Seller, sellerItem, pair.SellerRevision, sellerBase)
	if err != nil {
		return denied, false, err
	}
	result.Buyer = buyerAuthorization
	result.Seller = sellerAuthorization
	return result, true, nil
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
	eventChannelCode := strings.ToLower(strings.TrimSpace(event.Channel))
	if !supplyChainACLValidIdentitySource(eventChannelCode) {
		return denied, nil
	}
	buyerAutoGroup := repository.IsSupplyChainAutoGroupIDForTenant(request.TenantID, request.Buyer.GroupID)
	sellerAutoGroup := repository.IsSupplyChainAutoGroupIDForTenant(request.TenantID, request.Seller.GroupID)
	if buyerAutoGroup != sellerAutoGroup {
		return denied, nil
	}
	if buyerAutoGroup {
		authorization, allowed, autoErr := acl.supplyChainAutoOwnerDetailAuthorization(ctx, request, denied, recipient, pair, eventChannelCode)
		if autoErr != nil {
			return denied, autoErr
		}
		if !allowed {
			return denied, nil
		}
		return authorization, nil
	}
	scope, ok, err := acl.resolveViewerScope(ctx, request.TenantID, request.ViewerUserID)
	if err != nil {
		return denied, err
	}
	if !ok {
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

func (acl *supplyChainSourceACL) notificationDetailPairItem(ctx context.Context, tenantID uint, itemID string) (model.SupplyChainItem, error) {
	if acl == nil || acl.database == nil || tenantID == 0 || strings.TrimSpace(itemID) == "" {
		return model.SupplyChainItem{}, nil
	}
	var item model.SupplyChainItem
	err := acl.database.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, itemID).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.SupplyChainItem{}, nil
	}
	if err != nil {
		return model.SupplyChainItem{}, err
	}
	if item.TenantID != tenantID || item.ID != itemID {
		return model.SupplyChainItem{}, nil
	}
	return item, nil
}

func (acl *supplyChainSourceACL) supplyChainAutoOwnerPairCurrent(
	ctx context.Context,
	tenantID uint,
	pair model.SupplyChainMatchPair,
	evidenceItem model.SupplyChainItem,
	revision uint,
	now time.Time,
) (bool, error) {
	if pair.TenantID != tenantID || strings.TrimSpace(pair.ID) == "" || pair.InvalidatedAt != nil ||
		strings.TrimSpace(pair.BuyerItemID) == "" || strings.TrimSpace(pair.SellerItemID) == "" ||
		pair.BuyerItemID == pair.SellerItemID || pair.BuyerRevision == 0 || pair.SellerRevision == 0 ||
		pair.MatchScopeID == nil || pair.MatchScopeVersion == nil ||
		strings.TrimSpace(*pair.MatchScopeID) == "" || *pair.MatchScopeVersion == 0 {
		return false, nil
	}
	switch pair.Status {
	case "pending", "notified", "accepted":
	default:
		return false, nil
	}
	counterpartItemID := ""
	counterpartRole := ""
	counterpartRevision := uint(0)
	switch evidenceItem.ID {
	case pair.BuyerItemID:
		if evidenceItem.Role != model.SupplyChainRoleBuyer || pair.BuyerRevision != revision {
			return false, nil
		}
		counterpartItemID = pair.SellerItemID
		counterpartRole = model.SupplyChainRoleSeller
		counterpartRevision = pair.SellerRevision
	case pair.SellerItemID:
		if evidenceItem.Role != model.SupplyChainRoleSeller || pair.SellerRevision != revision {
			return false, nil
		}
		counterpartItemID = pair.BuyerItemID
		counterpartRole = model.SupplyChainRoleBuyer
		counterpartRevision = pair.BuyerRevision
	default:
		return false, nil
	}
	counterpartItem, counterpartCurrent, err := acl.currentPairItem(ctx, tenantID, counterpartItemID, counterpartRole, counterpartRevision, now)
	if err != nil || !counterpartCurrent {
		return false, err
	}
	evidenceBinding, evidenceBindingCurrent, err := acl.currentSupplyChainNotificationAccountBinding(ctx, tenantID, evidenceItem.SourceAccountID)
	if err != nil || !evidenceBindingCurrent {
		return false, err
	}
	counterpartBinding, counterpartBindingCurrent, err := acl.currentSupplyChainNotificationAccountBinding(ctx, tenantID, counterpartItem.SourceAccountID)
	if err != nil || !counterpartBindingCurrent {
		return false, err
	}
	var scope model.SupplyChainMatchScopeAuthorization
	err = acl.database.WithContext(ctx).
		Where("tenant_id = ? AND id = ? AND version = ?", tenantID, strings.TrimSpace(*pair.MatchScopeID), *pair.MatchScopeVersion).
		First(&scope).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if scope.TenantID != tenantID || scope.ID != strings.TrimSpace(*pair.MatchScopeID) ||
		scope.Version != *pair.MatchScopeVersion || scope.Status != model.SupplyChainStatusActive ||
		strings.TrimSpace(scope.GrantedToGroupID) == "" || scope.GroupVersion == 0 ||
		(scope.EffectiveAt != nil && now.Before(*scope.EffectiveAt)) ||
		(scope.ExpiresAt != nil && !now.Before(*scope.ExpiresAt)) {
		return false, nil
	}
	var accountIDs []string
	if err := json.Unmarshal([]byte(scope.AccountIDsJSON), &accountIDs); err != nil {
		return false, nil
	}
	authorizedAccounts := make(map[string]bool, len(accountIDs))
	for _, accountID := range accountIDs {
		trimmed := strings.TrimSpace(accountID)
		if trimmed == "" {
			return false, nil
		}
		authorizedAccounts[trimmed] = true
	}
	if !authorizedAccounts[strings.TrimSpace(evidenceItem.SourceAccountID)] ||
		!authorizedAccounts[strings.TrimSpace(counterpartItem.SourceAccountID)] {
		return false, nil
	}
	scopeGroupMatched := false
	for _, binding := range []model.SupplyChainAccountBinding{evidenceBinding, counterpartBinding} {
		if scope.GrantedToGroupID != binding.AccountGroupID {
			continue
		}
		if scope.GroupVersion != binding.AccountGroupVersion {
			return false, nil
		}
		scopeGroupMatched = true
	}
	if !scopeGroupMatched {
		return false, nil
	}
	return true, nil
}

func (acl *supplyChainSourceACL) supplyChainAutoOwnerEvidenceAllowed(
	ctx context.Context,
	tenantID uint,
	actorUserID uint,
	evidenceID string,
) (bool, error) {
	if acl == nil || acl.database == nil || tenantID == 0 || actorUserID == 0 || strings.TrimSpace(evidenceID) == "" {
		return false, nil
	}
	var evidence model.SupplyChainItemEvidence
	err := acl.database.WithContext(ctx).
		Where("tenant_id = ? AND id = ?", tenantID, strings.TrimSpace(evidenceID)).First(&evidence).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if evidence.TenantID != tenantID || evidence.ID != strings.TrimSpace(evidenceID) || evidence.ItemRevision == 0 {
		return false, nil
	}
	item, err := acl.notificationDetailPairItem(ctx, tenantID, evidence.ItemID)
	if err != nil || item.ID == "" || strings.TrimSpace(item.CustomerID) == "" || strings.TrimSpace(item.SourceAccountID) == "" ||
		(item.Role != model.SupplyChainRoleBuyer && item.Role != model.SupplyChainRoleSeller) {
		return false, err
	}
	resolvedCustomerID, resolveErr := acl.resolvedItemCustomerID(ctx, tenantID, item)
	if resolveErr != nil {
		return false, resolveErr
	}
	if resolvedCustomerID == "" {
		return false, nil
	}
	now := time.Now().UTC()
	currentItem, itemCurrent, err := acl.currentPairItem(ctx, tenantID, item.ID, item.Role, evidence.ItemRevision, now)
	if err != nil || !itemCurrent {
		return false, err
	}
	_, bindingCurrent, err := acl.currentSupplyChainNotificationAccountBinding(ctx, tenantID, currentItem.SourceAccountID)
	if err != nil || !bindingCurrent {
		return false, err
	}
	owned, err := repository.SupplyChainAccountOwnedByEmployee(ctx, acl.database, tenantID, currentItem.SourceAccountID, actorUserID)
	if err != nil || !owned {
		return false, err
	}
	var pairs []model.SupplyChainMatchPair
	err = acl.database.WithContext(ctx).
		Where("tenant_id = ? AND invalidated_at IS NULL AND status IN ? AND ((buyer_item_id = ? AND buyer_revision = ?) OR (seller_item_id = ? AND seller_revision = ?))",
			tenantID, []string{"pending", "notified", "accepted"},
			currentItem.ID, evidence.ItemRevision, currentItem.ID, evidence.ItemRevision).
		Order("id ASC").Find(&pairs).Error
	if err != nil {
		return false, err
	}
	for _, pair := range pairs {
		pairCurrent, pairErr := acl.supplyChainAutoOwnerPairCurrent(ctx, tenantID, pair, currentItem, evidence.ItemRevision, now)
		if pairErr != nil {
			return false, pairErr
		}
		if !pairCurrent {
			continue
		}
		source := service.SupplyChainNotificationDetailSourceReference{EvidenceID: evidence.ID}
		sourceCurrent, sourceErr := acl.supplyChainAutoOwnerSourceCurrent(ctx, tenantID, currentItem, evidence.ItemRevision, source)
		if sourceErr != nil {
			return false, sourceErr
		}
		if sourceCurrent {
			return true, nil
		}
	}
	return false, nil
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
	scope, scopeOK, err := acl.resolveViewerScope(ctx, tenantID, actorUserID)
	if err != nil {
		return false, err
	}
	if scopeOK {
		var evidence model.SupplyChainItemEvidence
		err = acl.database.WithContext(ctx).
			Where("tenant_id = ? AND id = ?", tenantID, strings.TrimSpace(evidenceID)).First(&evidence).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return false, err
		}
		if err == nil && evidence.TenantID == tenantID && evidence.ID == strings.TrimSpace(evidenceID) &&
			strings.TrimSpace(evidence.ItemID) != "" && evidence.ItemRevision != 0 {
			var item model.SupplyChainItem
			itemErr := acl.database.WithContext(ctx).
				Where("tenant_id = ? AND id = ?", tenantID, evidence.ItemID).First(&item).Error
			if itemErr != nil && !errors.Is(itemErr, gorm.ErrRecordNotFound) {
				return false, itemErr
			}
			if itemErr == nil && item.TenantID == tenantID && item.ID == evidence.ItemID &&
				strings.TrimSpace(item.CustomerID) != "" && strings.TrimSpace(item.SourceAccountID) != "" {
				customerID, resolveErr := acl.resolvedItemCustomerID(ctx, tenantID, item)
				if resolveErr != nil {
					return false, resolveErr
				}
				customerAllowed, customerErr := acl.customerCurrentlyAllowed(ctx, tenantID, scope, customerID)
				if customerErr != nil {
					return false, customerErr
				}
				if customerAllowed && supplyChainCustomerScopeAllowsAccount(scope, item.SourceAccountID) {
					allowed, evidenceErr := acl.supplyChainACLEvidenceAllowed(ctx, tenantID, actorUserID, scope, item, evidence)
					if evidenceErr != nil {
						return false, evidenceErr
					}
					if allowed {
						return true, nil
					}
				}
			}
		}
	}
	return acl.supplyChainAutoOwnerEvidenceAllowed(ctx, tenantID, actorUserID, evidenceID)
}

func (acl *supplyChainSourceACL) supplyChainACLEvidenceAllowed(
	ctx context.Context,
	tenantID uint,
	actorUserID uint,
	scope service.CustomerDataScope,
	item model.SupplyChainItem,
	evidence model.SupplyChainItemEvidence,
) (bool, error) {
	sourceType := strings.TrimSpace(evidence.SourceType)
	switch sourceType {
	case "manual":
		channelAccountID := strings.TrimSpace(evidence.ChannelAccountID)
		if evidence.SystemMessageID != 0 || strings.TrimSpace(evidence.ExternalEventID) != "" ||
			strings.TrimSpace(evidence.ConversationID) != "" ||
			strings.TrimSpace(evidence.AuthorID) == "" ||
			strings.TrimSpace(evidence.SupportedField) == "" || strings.TrimSpace(evidence.QuoteReference) == "" ||
			(channelAccountID != "" && channelAccountID != strings.TrimSpace(item.SourceAccountID)) {
			return false, nil
		}
		return supplyChainCustomerScopeAllowsAccount(scope, item.SourceAccountID), nil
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

func (acl *supplyChainSourceACL) currentSupplyChainEmployee(ctx context.Context, tenantID, userID uint) (bool, error) {
	if acl == nil || acl.database == nil || userID == 0 {
		return false, nil
	}
	var employee model.SystemUser
	err := acl.database.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, userID).First(&employee).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return employee.TenantID == tenantID && employee.ID == userID && employee.Status == 1 && employee.Enabled, nil
}

func (acl *supplyChainSourceACL) currentPairItem(
	ctx context.Context,
	tenantID uint,
	itemID string,
	role string,
	revision uint,
	now time.Time,
) (model.SupplyChainItem, bool, error) {
	var item model.SupplyChainItem
	err := acl.database.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, itemID).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.SupplyChainItem{}, false, nil
	}
	if err != nil {
		return model.SupplyChainItem{}, false, err
	}
	visibleRevision := repository.SupplyChainItemVisibleRevision(item)
	if item.TenantID != tenantID || item.ID != itemID || item.Role != role || item.Status != model.SupplyChainStatusActive ||
		strings.TrimSpace(item.CustomerID) == "" || strings.TrimSpace(item.SourceAccountID) == "" ||
		visibleRevision == 0 || visibleRevision != revision ||
		(item.ValidFrom != nil && now.Before(*item.ValidFrom)) ||
		(item.ValidUntil != nil && !now.Before(*item.ValidUntil)) {
		return model.SupplyChainItem{}, false, nil
	}
	resolvedCustomerID, err := acl.resolvedItemCustomerID(ctx, tenantID, item)
	if err != nil {
		return model.SupplyChainItem{}, false, err
	}
	if resolvedCustomerID == "" {
		return model.SupplyChainItem{}, false, nil
	}
	return item, true, nil
}

func (acl *supplyChainSourceACL) AuthorizeSupplyChainEmployeeAction(
	ctx context.Context,
	request service.SupplyChainEmployeeActionAuthorizationRequest,
) (bool, error) {
	if acl == nil || acl.database == nil || acl.permission == nil || acl.sourcePermissions == nil ||
		request.TenantID == 0 || request.ActorUserID == 0 || strings.TrimSpace(request.NotificationID) == "" ||
		!supplyChainACLContextTenantAllowed(ctx, request.TenantID) {
		return false, nil
	}
	employeeCurrent, err := acl.currentSupplyChainEmployee(ctx, request.TenantID, request.ActorUserID)
	if err != nil || !employeeCurrent {
		return false, err
	}
	event, eventOK, err := acl.notificationEvent(ctx, request.TenantID, strings.TrimSpace(request.NotificationID))
	if err != nil || !eventOK {
		return false, err
	}
	if strings.TrimSpace(event.PairID) == "" || strings.TrimSpace(event.ChannelAccountID) == "" || event.GroupVersion == 0 {
		return false, nil
	}
	var pair model.SupplyChainMatchPair
	err = acl.database.WithContext(ctx).
		Where("tenant_id = ? AND id = ?", request.TenantID, event.PairID).First(&pair).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if pair.TenantID != request.TenantID || pair.ID != event.PairID || pair.InvalidatedAt != nil ||
		strings.TrimSpace(pair.BuyerItemID) == "" || strings.TrimSpace(pair.SellerItemID) == "" ||
		pair.BuyerItemID == pair.SellerItemID || pair.BuyerRevision == 0 || pair.SellerRevision == 0 ||
		pair.MatchScopeID == nil || pair.MatchScopeVersion == nil ||
		strings.TrimSpace(*pair.MatchScopeID) == "" || *pair.MatchScopeVersion == 0 {
		return false, nil
	}
	switch pair.Status {
	case "pending", "notified", "accepted":
	default:
		return false, nil
	}
	var scopeAuthorization model.SupplyChainMatchScopeAuthorization
	err = acl.database.WithContext(ctx).
		Where("tenant_id = ? AND id = ? AND version = ?", request.TenantID, strings.TrimSpace(*pair.MatchScopeID), *pair.MatchScopeVersion).
		First(&scopeAuthorization).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	now := time.Now().UTC()
	if scopeAuthorization.TenantID != request.TenantID || scopeAuthorization.ID != strings.TrimSpace(*pair.MatchScopeID) ||
		scopeAuthorization.Version != *pair.MatchScopeVersion || scopeAuthorization.Status != model.SupplyChainStatusActive ||
		(scopeAuthorization.EffectiveAt != nil && now.Before(*scopeAuthorization.EffectiveAt)) ||
		(scopeAuthorization.ExpiresAt != nil && !now.Before(*scopeAuthorization.ExpiresAt)) {
		return false, nil
	}
	buyerItem, buyerCurrent, err := acl.currentPairItem(ctx, request.TenantID, pair.BuyerItemID, model.SupplyChainRoleBuyer, pair.BuyerRevision, now)
	if err != nil || !buyerCurrent {
		return false, err
	}
	sellerItem, sellerCurrent, err := acl.currentPairItem(ctx, request.TenantID, pair.SellerItemID, model.SupplyChainRoleSeller, pair.SellerRevision, now)
	if err != nil || !sellerCurrent {
		return false, err
	}
	var recipient model.SupplyChainNotificationRecipient
	err = acl.database.WithContext(ctx).
		Where("tenant_id = ? AND notification_id = ? AND employee_user_id = ?", request.TenantID, event.ID, request.ActorUserID).
		First(&recipient).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if recipient.TenantID != request.TenantID || recipient.NotificationID != event.ID ||
		recipient.EmployeeUserID != request.ActorUserID || strings.TrimSpace(recipient.ChannelIdentity) == "" ||
		recipient.IdentityVersion == 0 {
		return false, nil
	}
	var binding model.SupplyChainAccountBinding
	err = acl.database.WithContext(ctx).
		Where("tenant_id = ? AND channel_account_id = ?", request.TenantID, event.ChannelAccountID).
		First(&binding).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if binding.TenantID != request.TenantID || binding.ChannelAccountID != event.ChannelAccountID ||
		!binding.Enabled || binding.Version == 0 || strings.TrimSpace(binding.AccountGroupID) == "" ||
		binding.AccountGroupVersion != event.GroupVersion {
		return false, nil
	}
	eventChannelCode := strings.ToLower(strings.TrimSpace(event.Channel))
	if !supplyChainACLValidIdentitySource(eventChannelCode) {
		return false, nil
	}
	groupCurrent, identityBound, err := acl.notificationGroupCurrent(
		ctx, request.TenantID, request.ActorUserID, binding.AccountGroupID, uint64(event.GroupVersion),
		event.ChannelAccountID, eventChannelCode, recipient,
	)
	if err != nil || !groupCurrent || !identityBound {
		return false, err
	}
	buyerCustomerID, err := acl.resolvedItemCustomerID(ctx, request.TenantID, buyerItem)
	if err != nil {
		return false, err
	}
	sellerCustomerID, err := acl.resolvedItemCustomerID(ctx, request.TenantID, sellerItem)
	if err != nil {
		return false, err
	}
	customerID := strings.TrimSpace(request.CustomerID)
	canonicalCustomerID := ""
	if customerID != "" {
		canonicalCustomerID, err = acl.resolvedCustomerID(ctx, request.TenantID, customerID)
		if err != nil {
			return false, err
		}
		if canonicalCustomerID == "" {
			return false, nil
		}
	}
	customerMatches := func(resolvedCustomerID string) bool {
		return canonicalCustomerID != "" && canonicalCustomerID == resolvedCustomerID
	}
	if repository.IsSupplyChainAutoGroupIDForTenant(request.TenantID, binding.AccountGroupID) {
		buyerBinding, buyerBindingCurrent, buyerBindingErr := acl.currentSupplyChainNotificationAccountBinding(ctx, request.TenantID, buyerItem.SourceAccountID)
		if buyerBindingErr != nil {
			return false, buyerBindingErr
		}
		sellerBinding, sellerBindingCurrent, sellerBindingErr := acl.currentSupplyChainNotificationAccountBinding(ctx, request.TenantID, sellerItem.SourceAccountID)
		if sellerBindingErr != nil {
			return false, sellerBindingErr
		}
		if !buyerBindingCurrent || !sellerBindingCurrent ||
			!repository.IsSupplyChainAutoGroupIDForTenant(request.TenantID, buyerBinding.AccountGroupID) ||
			!repository.IsSupplyChainAutoGroupIDForTenant(request.TenantID, sellerBinding.AccountGroupID) {
			return false, nil
		}
		buyerOwned, buyerOwnErr := repository.SupplyChainAccountOwnedByEmployee(ctx, acl.database, request.TenantID, buyerItem.SourceAccountID, request.ActorUserID)
		if buyerOwnErr != nil {
			return false, buyerOwnErr
		}
		sellerOwned, sellerOwnErr := repository.SupplyChainAccountOwnedByEmployee(ctx, acl.database, request.TenantID, sellerItem.SourceAccountID, request.ActorUserID)
		if sellerOwnErr != nil {
			return false, sellerOwnErr
		}
		if !buyerOwned && !sellerOwned {
			return false, nil
		}
		observation := service.SupplyChainEmployeeObservationAction(request.Action)
		matchesBuyer := customerMatches(buyerCustomerID)
		matchesSeller := customerMatches(sellerCustomerID)
		if customerID == "" {
			if !observation {
				return false, nil
			}
		} else if !matchesBuyer && !matchesSeller {
			return false, nil
		} else if !observation && !((matchesBuyer && buyerOwned) || (matchesSeller && sellerOwned)) {
			return false, nil
		}
		if evidenceID := strings.TrimSpace(request.EvidenceID); evidenceID != "" {
			var evidence model.SupplyChainItemEvidence
			evidenceErr := acl.database.WithContext(ctx).
				Where("tenant_id = ? AND id = ?", request.TenantID, evidenceID).First(&evidence).Error
			if errors.Is(evidenceErr, gorm.ErrRecordNotFound) {
				return false, nil
			}
			if evidenceErr != nil {
				return false, evidenceErr
			}
			matchedItem := model.SupplyChainItem{}
			matchedRevision := uint(0)
			matchedOwned := false
			matchedCustomerID := ""
			switch evidence.ItemID {
			case buyerItem.ID:
				matchedItem, matchedRevision = buyerItem, pair.BuyerRevision
				matchedOwned = buyerOwned
				matchedCustomerID = buyerCustomerID
			case sellerItem.ID:
				matchedItem, matchedRevision = sellerItem, pair.SellerRevision
				matchedOwned = sellerOwned
				matchedCustomerID = sellerCustomerID
			default:
				return false, nil
			}
			if evidence.TenantID != request.TenantID || evidence.ItemRevision != matchedRevision ||
				evidence.ItemRevision > matchedItem.CurrentRevision {
				return false, nil
			}
			if !observation && !matchedOwned {
				return false, nil
			}
			if customerID != "" && !customerMatches(matchedCustomerID) {
				return false, nil
			}
			allowed, sourceErr := acl.supplyChainAutoOwnerSourceCurrent(
				ctx, request.TenantID, matchedItem, matchedRevision,
				service.SupplyChainNotificationDetailSourceReference{EvidenceID: evidenceID},
			)
			if sourceErr != nil || !allowed {
				return false, sourceErr
			}
		}
		return true, nil
	}
	scope, ok, err := acl.resolveViewerScope(ctx, request.TenantID, request.ActorUserID)
	if err != nil || !ok {
		return false, err
	}
	buyerAllowed, err := acl.customerCurrentlyAllowed(ctx, request.TenantID, scope, buyerCustomerID)
	if err != nil {
		return false, err
	}
	buyerAllowed = buyerAllowed && supplyChainCustomerScopeAllowsAccount(scope, buyerItem.SourceAccountID)
	sellerAllowed, err := acl.customerCurrentlyAllowed(ctx, request.TenantID, scope, sellerCustomerID)
	if err != nil {
		return false, err
	}
	sellerAllowed = sellerAllowed && supplyChainCustomerScopeAllowsAccount(scope, sellerItem.SourceAccountID)
	observation := service.SupplyChainEmployeeObservationAction(request.Action)
	if !buyerAllowed && !sellerAllowed {
		return false, nil
	}
	if !observation && (!buyerAllowed || !sellerAllowed) {
		return false, nil
	}
	if customerID == "" {
		if !observation || (buyerAllowed && sellerAllowed) {
			return false, nil
		}
	} else if !customerMatches(buyerCustomerID) && !customerMatches(sellerCustomerID) {
		return false, nil
	} else if observation {
		if customerMatches(buyerCustomerID) {
			if !buyerAllowed {
				return false, nil
			}
		}
		if customerMatches(sellerCustomerID) {
			if !sellerAllowed {
				return false, nil
			}
		}
	}
	if !observation {
		for _, item := range []model.SupplyChainItem{buyerItem, sellerItem} {
			var evidenceRows []model.SupplyChainItemEvidence
			if err := acl.database.WithContext(ctx).
				Where("tenant_id = ? AND item_id = ?", request.TenantID, item.ID).Find(&evidenceRows).Error; err != nil {
				return false, err
			}
			for _, evidence := range evidenceRows {
				if evidence.TenantID != request.TenantID || evidence.ItemID != item.ID ||
					(item.CurrentRevision > 0 && evidence.ItemRevision > item.CurrentRevision) {
					return false, nil
				}
				allowed, err := acl.supplyChainACLEvidenceAllowed(ctx, request.TenantID, request.ActorUserID, scope, item, evidence)
				if err != nil || !allowed {
					return false, err
				}
			}
		}
	}
	if evidenceID := strings.TrimSpace(request.EvidenceID); evidenceID != "" {
		var evidence model.SupplyChainItemEvidence
		err := acl.database.WithContext(ctx).
			Where("tenant_id = ? AND id = ?", request.TenantID, evidenceID).First(&evidence).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		matchedItem := model.SupplyChainItem{}
		matched := false
		matchedAllowed := false
		for _, side := range []struct {
			item    model.SupplyChainItem
			allowed bool
		}{
			{item: buyerItem, allowed: buyerAllowed},
			{item: sellerItem, allowed: sellerAllowed},
		} {
			if evidence.ItemID == side.item.ID {
				matchedItem = side.item
				matched = true
				matchedAllowed = side.allowed
				break
			}
		}
		matchedCustomerID := buyerCustomerID
		if matchedItem.ID == sellerItem.ID {
			matchedCustomerID = sellerCustomerID
		}
		if !matched || !matchedAllowed || (customerID != "" && !customerMatches(matchedCustomerID)) || evidence.TenantID != request.TenantID ||
			(itemRevisionBeyondCurrent(matchedItem.CurrentRevision, evidence.ItemRevision)) {
			return false, nil
		}
		allowed, err := acl.supplyChainACLEvidenceAllowed(ctx, request.TenantID, request.ActorUserID, scope, matchedItem, evidence)
		if err != nil || !allowed {
			return false, err
		}
	}
	return true, nil
}

func (acl *supplyChainSourceACL) ResolveSupplyChainEmployeeActionCustomer(ctx context.Context, request service.SupplyChainEmployeeActionAuthorizationRequest) (string, error) {
	allowed, err := acl.AuthorizeSupplyChainEmployeeAction(ctx, request)
	if err != nil || !allowed {
		return "", err
	}
	event, _, err := acl.notificationEvent(ctx, request.TenantID, request.NotificationID)
	if err != nil || strings.TrimSpace(event.PairID) == "" {
		return "", err
	}
	var pair model.SupplyChainMatchPair
	err = acl.database.WithContext(ctx).
		Where("tenant_id = ? AND id = ?", request.TenantID, event.PairID).First(&pair).Error
	if err != nil {
		return "", err
	}
	now := time.Now().UTC()
	autoOwnerCustomer, err := acl.resolveSupplyChainAutoOwnerActionCustomer(ctx, request, event, pair, now)
	if err != nil {
		return "", err
	}
	if autoOwnerCustomer != "" {
		return autoOwnerCustomer, nil
	}
	scope, scopeOK, err := acl.resolveViewerScope(ctx, request.TenantID, request.ActorUserID)
	if err != nil {
		return "", err
	}
	if scopeOK {
		var customers []string
		for _, side := range []struct {
			itemID   string
			role     string
			revision uint
		}{
			{itemID: pair.BuyerItemID, role: model.SupplyChainRoleBuyer, revision: pair.BuyerRevision},
			{itemID: pair.SellerItemID, role: model.SupplyChainRoleSeller, revision: pair.SellerRevision},
		} {
			item, current, itemErr := acl.currentPairItem(ctx, request.TenantID, side.itemID, side.role, side.revision, now)
			if itemErr != nil {
				return "", itemErr
			}
			if !current {
				continue
			}
			customerID, resolveErr := acl.resolvedItemCustomerID(ctx, request.TenantID, item)
			if resolveErr != nil {
				return "", resolveErr
			}
			customerAllowed, allowedErr := acl.customerCurrentlyAllowed(ctx, request.TenantID, scope, customerID)
			if allowedErr != nil {
				return "", allowedErr
			}
			if customerAllowed && supplyChainCustomerScopeAllowsAccount(scope, item.SourceAccountID) {
				customers = append(customers, customerID)
			}
		}
		if len(customers) == 1 {
			return customers[0], nil
		}
	}
	return "", nil
}

func (acl *supplyChainSourceACL) resolveSupplyChainAutoOwnerActionCustomer(
	ctx context.Context,
	request service.SupplyChainEmployeeActionAuthorizationRequest,
	event model.SupplyChainNotificationEvent,
	pair model.SupplyChainMatchPair,
	now time.Time,
) (string, error) {
	var eventBinding model.SupplyChainAccountBinding
	err := acl.database.WithContext(ctx).
		Where("tenant_id = ? AND channel_account_id = ?", request.TenantID, event.ChannelAccountID).
		First(&eventBinding).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !repository.IsSupplyChainAutoGroupIDForTenant(request.TenantID, eventBinding.AccountGroupID) {
		return "", nil
	}
	type autoOwnerSide struct {
		itemID    string
		role      string
		revision  uint
		customer  string
		accountID string
		owned     bool
	}
	sides := []autoOwnerSide{
		{itemID: pair.BuyerItemID, role: model.SupplyChainRoleBuyer, revision: pair.BuyerRevision},
		{itemID: pair.SellerItemID, role: model.SupplyChainRoleSeller, revision: pair.SellerRevision},
	}
	for index := range sides {
		item, current, itemErr := acl.currentPairItem(ctx, request.TenantID, sides[index].itemID, sides[index].role, sides[index].revision, now)
		if itemErr != nil {
			return "", itemErr
		}
		if !current {
			continue
		}
		binding, bindingCurrent, bindingErr := acl.currentSupplyChainNotificationAccountBinding(ctx, request.TenantID, item.SourceAccountID)
		if bindingErr != nil {
			return "", bindingErr
		}
		if !bindingCurrent || !repository.IsSupplyChainAutoGroupIDForTenant(request.TenantID, binding.AccountGroupID) {
			continue
		}
		owned, ownErr := repository.SupplyChainAccountOwnedByEmployee(ctx, acl.database, request.TenantID, item.SourceAccountID, request.ActorUserID)
		if ownErr != nil {
			return "", ownErr
		}
		if !owned {
			continue
		}
		customerID, resolveErr := acl.resolvedItemCustomerID(ctx, request.TenantID, item)
		if resolveErr != nil {
			return "", resolveErr
		}
		customerID = strings.TrimSpace(customerID)
		if customerID == "" {
			continue
		}
		sides[index].customer = customerID
		sides[index].accountID = strings.TrimSpace(item.SourceAccountID)
		sides[index].owned = true
	}
	buyer, seller := sides[0], sides[1]
	if evidenceID := strings.TrimSpace(request.EvidenceID); evidenceID != "" {
		preferredIndex := -1
		var evidence model.SupplyChainItemEvidence
		evidenceErr := acl.database.WithContext(ctx).
			Where("tenant_id = ? AND id = ?", request.TenantID, evidenceID).First(&evidence).Error
		if evidenceErr != nil && !errors.Is(evidenceErr, gorm.ErrRecordNotFound) {
			return "", evidenceErr
		}
		if evidenceErr == nil && evidence.TenantID == request.TenantID {
			switch evidence.ItemID {
			case pair.BuyerItemID:
				preferredIndex = 0
			case pair.SellerItemID:
				preferredIndex = 1
			}
		}
		if preferredIndex >= 0 && sides[preferredIndex].owned {
			return sides[preferredIndex].customer, nil
		}
	}
	switch {
	case buyer.owned && seller.owned:
		if buyer.customer == seller.customer {
			return buyer.customer, nil
		}
		eventAccountID := strings.TrimSpace(event.ChannelAccountID)
		if eventAccountID != "" && eventAccountID == buyer.accountID {
			return buyer.customer, nil
		}
		if eventAccountID != "" && eventAccountID == seller.accountID {
			return seller.customer, nil
		}
		return buyer.customer, nil
	case buyer.owned:
		return buyer.customer, nil
	case seller.owned:
		return seller.customer, nil
	default:
		return "", nil
	}
}

func itemRevisionBeyondCurrent(current, evidenceRevision uint) bool {
	return current > 0 && evidenceRevision > current
}
