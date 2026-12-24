package service

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

type SupplyChainMatchSourceMessageStore interface {
	LoadSupplyChainQuerySourceMessage(context.Context, uint, string, string, string) (*model.MessageHub, error)
}

type SupplyChainProductionMatchAccessAuthorizer struct {
	store       SupplyChainMatchRunStore
	scopeReader SupplyChainPersistedScopeReader
	sourceStore SupplyChainMatchSourceMessageStore
	verifier    *SupplyChainPersistedMatchScopeVerifier
	nowFn       func() time.Time
}

func NewSupplyChainProductionMatchAccessAuthorizer(
	store SupplyChainMatchRunStore,
	scopeReader SupplyChainPersistedScopeReader,
	sourceStore SupplyChainMatchSourceMessageStore,
	nowFn func() time.Time,
) *SupplyChainProductionMatchAccessAuthorizer {
	if nowFn == nil {
		nowFn = time.Now
	}
	return &SupplyChainProductionMatchAccessAuthorizer{
		store: store, scopeReader: scopeReader, sourceStore: sourceStore,
		verifier: NewSupplyChainPersistedMatchScopeVerifier(scopeReader, nowFn), nowFn: nowFn,
	}
}

func (authorizer *SupplyChainProductionMatchAccessAuthorizer) AuthorizeSupplyChainMatchItem(ctx context.Context, request SupplyChainMatchItemAuthorizationRequest) (bool, error) {
	if authorizer == nil || authorizer.store == nil || authorizer.scopeReader == nil || authorizer.verifier == nil || authorizer.nowFn == nil {
		return false, ErrSupplyChainMatchRunAccessUnavailable
	}
	if !supplyChainMatchRunTenantContext(ctx, request.TenantID) || strings.TrimSpace(request.ItemID) == "" ||
		request.Revision <= 0 || strings.TrimSpace(request.CustomerID) == "" || strings.TrimSpace(request.SourceAccountID) == "" ||
		(request.Role != model.SupplyChainRoleBuyer && request.Role != model.SupplyChainRoleSeller) {
		return false, nil
	}
	if ok, err := authorizer.verifyScopeAccount(ctx, request.TenantID, request.ScopeID, request.ScopeVersion, request.GroupID, request.GroupVersion, request.SourceAccountID); err != nil || !ok {
		return false, err
	}
	stored, err := authorizer.store.LoadSupplyChainMatchStoredItem(ctx, request.TenantID, strings.TrimSpace(request.ItemID))
	if err != nil {
		if errors.Is(err, repository.ErrSupplyChainMatchRunNotFound) || errors.Is(err, repository.ErrSupplyChainMatchRunInvalid) {
			return false, nil
		}
		return false, err
	}
	if stored == nil {
		return false, nil
	}
	visibleRevision := repository.SupplyChainItemVisibleRevision(stored.Item)
	if stored.Item.TenantID != request.TenantID || stored.Item.ID != request.ItemID ||
		stored.Item.Role != request.Role || int64(visibleRevision) != request.Revision ||
		stored.Item.SourceAccountID != request.SourceAccountID ||
		stored.Revision.TenantID != request.TenantID || stored.Revision.ItemID != stored.Item.ID ||
		stored.Revision.Revision != visibleRevision {
		return false, nil
	}
	if supplyChainMatchRuntimeStoredItemStateReason(stored, request.TenantID, authorizer.nowFn().UTC()) != "" {
		return false, nil
	}
	storedCustomerID, storedCustomerOK, err := supplyChainCanonicalCustomerID(ctx, request.TenantID, stored.Item.ID, stored.Item.CustomerID, stored.Item.SourceAccountID)
	if err != nil {
		return false, err
	}
	requestCustomerID, requestCustomerOK, err := supplyChainCanonicalCustomerID(ctx, request.TenantID, request.ItemID, request.CustomerID, request.SourceAccountID)
	if err != nil {
		return false, err
	}
	if !storedCustomerOK || !requestCustomerOK || storedCustomerID != requestCustomerID {
		return false, nil
	}
	return true, nil
}

func (authorizer *SupplyChainProductionMatchAccessAuthorizer) AuthorizeSupplyChainMatchSource(ctx context.Context, request SupplyChainMatchSourceAuthorizationRequest) (bool, error) {
	if authorizer == nil || authorizer.store == nil || authorizer.scopeReader == nil || authorizer.verifier == nil || authorizer.nowFn == nil {
		return false, ErrSupplyChainMatchRunAccessUnavailable
	}
	if !supplyChainMatchRunTenantContext(ctx, request.TenantID) || strings.TrimSpace(request.ItemID) == "" ||
		request.Revision <= 0 || strings.TrimSpace(request.EvidenceID) == "" || strings.TrimSpace(request.SourceType) == "" {
		return false, nil
	}
	stored, err := authorizer.store.LoadSupplyChainMatchStoredItem(ctx, request.TenantID, strings.TrimSpace(request.ItemID))
	if err != nil {
		if errors.Is(err, repository.ErrSupplyChainMatchRunNotFound) || errors.Is(err, repository.ErrSupplyChainMatchRunInvalid) {
			return false, nil
		}
		return false, err
	}
	if stored == nil {
		return false, nil
	}
	visibleRevision := repository.SupplyChainItemVisibleRevision(stored.Item)
	if stored.Item.TenantID != request.TenantID || stored.Item.ID != request.ItemID ||
		int64(visibleRevision) != request.Revision || stored.Revision.TenantID != request.TenantID ||
		stored.Revision.ItemID != stored.Item.ID || stored.Revision.Revision != visibleRevision ||
		supplyChainMatchRuntimeStoredItemStateReason(stored, request.TenantID, authorizer.nowFn().UTC()) != "" {
		return false, nil
	}
	_, customerOK, err := supplyChainCanonicalCustomerID(ctx, request.TenantID, stored.Item.ID, stored.Item.CustomerID, stored.Item.SourceAccountID)
	if err != nil {
		return false, err
	}
	if !customerOK {
		return false, nil
	}
	var evidence *model.SupplyChainItemEvidence
	for index := range stored.Evidence {
		candidate := stored.Evidence[index]
		if candidate.ID != request.EvidenceID {
			continue
		}
		evidence = &candidate
		break
	}
	if evidence == nil || evidence.TenantID != request.TenantID || evidence.ItemID != stored.Item.ID ||
		evidence.ItemRevision != visibleRevision || evidence.SourceType != request.SourceType ||
		evidence.ChannelAccountID != request.ChannelAccountID || evidence.ConversationID != request.ConversationID ||
		evidence.SystemMessageID != request.SystemMessageID || evidence.ExternalEventID != request.ExternalEventID ||
		evidence.AuthorID != request.AuthorID {
		return false, nil
	}
	sourceAccountID := strings.TrimSpace(evidence.ChannelAccountID)
	if sourceAccountID == "" {
		sourceAccountID = stored.Item.SourceAccountID
	}
	if ok, err := authorizer.verifyScopeAccount(ctx, request.TenantID, request.ScopeID, request.ScopeVersion, request.GroupID, request.GroupVersion, sourceAccountID); err != nil || !ok {
		return false, err
	}
	switch evidence.SourceType {
	case "system_message":
		if authorizer.sourceStore == nil || evidence.ChannelAccountID == "" || evidence.ConversationID == "" ||
			evidence.SystemMessageID == 0 || strings.TrimSpace(evidence.AuthorID) == "" {
			return false, nil
		}
		message, err := authorizer.sourceStore.LoadSupplyChainQuerySourceMessage(ctx, request.TenantID, evidence.ChannelAccountID, evidence.ConversationID, strconv.FormatUint(evidence.SystemMessageID, 10))
		if err != nil {
			return false, err
		}
		if message == nil || message.TenantID != request.TenantID || message.ID == 0 || message.RecalledAt != nil ||
			message.Direction != "inbound" || message.AccountID != evidence.ChannelAccountID ||
			message.ConversationID != evidence.ConversationID || message.SenderID != evidence.AuthorID ||
			strings.TrimSpace(message.GroupCode) == "" || strings.TrimSpace(message.MsgID) == "" {
			return false, nil
		}
		return true, nil
	case "external_event":
		return strings.TrimSpace(evidence.ExternalEventID) != "", nil
	case "manual":
		return strings.TrimSpace(evidence.AuthorID) != "", nil
	default:
		return false, nil
	}
}

func (authorizer *SupplyChainProductionMatchAccessAuthorizer) verifyScopeAccount(ctx context.Context, tenantID uint, scopeID string, scopeVersion uint, groupID string, groupVersion uint, accountID string) (bool, error) {
	scope, err := authorizer.scopeReader.FindScope(ctx, tenantID, strings.TrimSpace(scopeID), scopeVersion)
	if err != nil {
		if errors.Is(err, repository.ErrSupplyChainScopeNotFound) || errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, err
	}
	now := authorizer.nowFn().UTC()
	if scope == nil || scope.TenantID != tenantID || scope.ID != strings.TrimSpace(scopeID) || scope.Version != scopeVersion ||
		scope.Status != model.SupplyChainStatusActive || scope.GrantedToGroupID == "" ||
		scope.GroupVersion == 0 || scope.GrantedByUserID == 0 ||
		(scope.EffectiveAt != nil && now.Before(*scope.EffectiveAt)) ||
		(scope.ExpiresAt != nil && !now.Before(*scope.ExpiresAt)) {
		return false, nil
	}
	if scope.AgentID > 0 {
		if scope.GrantedToGroupID != strings.TrimSpace(groupID) || scope.GroupVersion != groupVersion ||
			scope.GrantedToGroupID != repository.SupplyChainAgentAutoGroupID(tenantID, scope.AgentID) {
			return false, nil
		}
	}
	var rawAccounts []string
	if err := json.Unmarshal([]byte(scope.AccountIDsJSON), &rawAccounts); err != nil {
		return false, nil
	}
	accountList, err := canonicalSupplyChainAccountIDs(rawAccounts)
	if err != nil {
		return false, nil
	}
	if !containsSupplyChainAccountID(accountList, strings.TrimSpace(accountID)) {
		return false, nil
	}
	if err := authorizer.verifier.VerifyMatchScope(ctx, SupplyChainMatchScopeRequest{
		TenantID: tenantID, ActorUserID: scope.GrantedByUserID,
		AuthorizationID: scope.ID, Version: scope.Version,
		ChannelAccountIDs: append([]string(nil), accountList...),
	}); err != nil {
		if errors.Is(err, ErrSupplyChainMatchScopeDenied) || errors.Is(err, ErrSupplyChainMatchAuthorityUnavailable) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

var ErrSupplyChainNotificationVisibilityUnavailable = errors.New("supply-chain notification visibility authorizer unavailable")

type SupplyChainNotificationVisibilitySource struct {
	EvidenceID      string
	AccountID       string
	SourceType      string
	SessionID       string
	MessageID       string
	ExternalEventID string
	AuthorID        string
}

type SupplyChainNotificationVisibilitySide struct {
	CustomerID      string
	ItemID          string
	SourceAccountID string
	Sources         []SupplyChainNotificationVisibilitySource
}

type SupplyChainNotificationVisibilityRequest struct {
	TenantID       uint
	EmployeeUserID uint
	GroupID        string
	GroupVersion   uint
	Buyer          SupplyChainNotificationVisibilitySide
	Seller         SupplyChainNotificationVisibilitySide
}

type SupplyChainNotificationVisibilitySideResult struct {
	Proven   bool
	Customer bool
	Item     bool
	Sources  []bool
}

type SupplyChainNotificationVisibilityResult struct {
	Buyer  SupplyChainNotificationVisibilitySideResult
	Seller SupplyChainNotificationVisibilitySideResult
}

type SupplyChainNotificationVisibilityAuthorizer interface {
	AuthorizeSupplyChainNotificationVisibility(context.Context, SupplyChainNotificationVisibilityRequest) (SupplyChainNotificationVisibilityResult, error)
}

type SupplyChainNotificationSourceVerifier interface {
	VerifySupplyChainNotificationSourceCurrent(context.Context, uint, model.SupplyChainItem, uint, model.SupplyChainItemEvidence) (bool, error)
}

type SupplyChainNotificationOwnerVerifier interface {
	VerifySupplyChainAccountOwnedByEmployee(context.Context, uint, string, uint) (bool, error)
}

type SupplyChainNotificationLiveVerifier interface {
	SupplyChainNotificationSourceVerifier
	SupplyChainNotificationOwnerVerifier
}

type SupplyChainProductionNotificationVisibilityAuthorizer struct {
	permission        *CustomerPermissionService
	sourcePermissions *SupplyChainQuerySourcePermissionResolver
	itemStore         SupplyChainMatchRunStore
	nowFn             func() time.Time
}

func NewSupplyChainProductionNotificationVisibilityAuthorizer(
	permission *CustomerPermissionService,
	sourcePermissions *SupplyChainQuerySourcePermissionResolver,
	itemStore SupplyChainMatchRunStore,
	nowFn func() time.Time,
) *SupplyChainProductionNotificationVisibilityAuthorizer {
	if nowFn == nil {
		nowFn = time.Now
	}
	return &SupplyChainProductionNotificationVisibilityAuthorizer{
		permission: permission, sourcePermissions: sourcePermissions, itemStore: itemStore, nowFn: nowFn,
	}
}

func (authorizer *SupplyChainProductionNotificationVisibilityAuthorizer) AuthorizeSupplyChainNotificationVisibility(ctx context.Context, request SupplyChainNotificationVisibilityRequest) (SupplyChainNotificationVisibilityResult, error) {
	if authorizer == nil || authorizer.permission == nil || authorizer.sourcePermissions == nil || authorizer.itemStore == nil || authorizer.nowFn == nil {
		return SupplyChainNotificationVisibilityResult{}, ErrSupplyChainNotificationVisibilityUnavailable
	}
	if !supplyChainMatchRunTenantContext(ctx, request.TenantID) || request.EmployeeUserID == 0 ||
		strings.TrimSpace(request.GroupID) == "" || request.GroupVersion == 0 {
		return SupplyChainNotificationVisibilityResult{}, nil
	}
	scope, err := authorizer.permission.ResolveSupplyChainObjectScope(ctx, request.EmployeeUserID)
	if err != nil {
		return SupplyChainNotificationVisibilityResult{}, err
	}
	if scope.UserID != request.EmployeeUserID || scope.AllAccounts ||
		(!scope.RestrictedAccounts && len(scope.AccountRules) == 0) {
		return SupplyChainNotificationVisibilityResult{}, nil
	}
	buyer, err := authorizer.authorizeSide(ctx, request.TenantID, request.EmployeeUserID, scope, request.Buyer)
	if err != nil {
		return SupplyChainNotificationVisibilityResult{}, err
	}
	seller, err := authorizer.authorizeSide(ctx, request.TenantID, request.EmployeeUserID, scope, request.Seller)
	if err != nil {
		return SupplyChainNotificationVisibilityResult{}, err
	}
	return SupplyChainNotificationVisibilityResult{Buyer: buyer, Seller: seller}, nil
}

func (authorizer *SupplyChainProductionNotificationVisibilityAuthorizer) authorizeSide(ctx context.Context, tenantID uint, employeeUserID uint, scope CustomerDataScope, side SupplyChainNotificationVisibilitySide) (SupplyChainNotificationVisibilitySideResult, error) {
	result := SupplyChainNotificationVisibilitySideResult{Proven: true, Sources: make([]bool, len(side.Sources))}
	canonicalSideCustomerID, sideCustomerOK, err := supplyChainCanonicalCustomerID(ctx, tenantID, "", side.CustomerID, "")
	if err != nil {
		return SupplyChainNotificationVisibilitySideResult{}, err
	}
	if sideCustomerOK {
		customer, err := authorizer.permission.GetByIDScoped(ctx, scope, canonicalSideCustomerID)
		if err != nil {
			if !errors.Is(err, ErrCRMCustomerForbidden) && !errors.Is(err, gorm.ErrRecordNotFound) {
				return SupplyChainNotificationVisibilitySideResult{}, err
			}
		} else if customer != nil && customer.TenantID == tenantID && customer.ID == canonicalSideCustomerID &&
			customer.MergedIntoID == "" && !customer.DeletedAt.Valid {
			result.Customer = true
		}
	}
	if strings.TrimSpace(side.ItemID) != "" {
		stored, err := authorizer.itemStore.LoadSupplyChainMatchStoredItem(ctx, tenantID, strings.TrimSpace(side.ItemID))
		if err != nil {
			if !errors.Is(err, repository.ErrSupplyChainMatchRunNotFound) && !errors.Is(err, repository.ErrSupplyChainMatchRunInvalid) {
				return SupplyChainNotificationVisibilitySideResult{}, err
			}
		} else if stored != nil && stored.Item.TenantID == tenantID && stored.Item.ID == strings.TrimSpace(side.ItemID) &&
			stored.Item.SourceAccountID == strings.TrimSpace(side.SourceAccountID) &&
			stored.Revision.TenantID == tenantID && stored.Revision.ItemID == stored.Item.ID &&
			stored.Revision.Revision == repository.SupplyChainItemVisibleRevision(stored.Item) &&
			supplyChainMatchRuntimeStoredItemStateReason(stored, tenantID, authorizer.nowFn().UTC()) == "" &&
			supplyChainVisibilityScopeAllowsAccount(scope, side.SourceAccountID) {
			canonicalItemCustomerID, itemCustomerOK, customerErr := supplyChainCanonicalCustomerID(ctx, tenantID, stored.Item.ID, stored.Item.CustomerID, stored.Item.SourceAccountID)
			if customerErr != nil {
				return SupplyChainNotificationVisibilitySideResult{}, customerErr
			}
			if sideCustomerOK && itemCustomerOK && canonicalSideCustomerID == canonicalItemCustomerID {
				result.Item = true
			}
		}
	}
	for index, source := range side.Sources {
		allowed := false
		var err error
		if strings.EqualFold(strings.TrimSpace(source.SourceType), "manual") {
			allowed = result.Customer && result.Item && strings.TrimSpace(source.EvidenceID) != "" &&
				strings.TrimSpace(source.AuthorID) != "" && supplyChainVisibilityScopeAllowsAccount(scope, side.SourceAccountID)
		} else if strings.EqualFold(strings.TrimSpace(source.SourceType), "external_event") {
			allowed = result.Customer && result.Item && strings.TrimSpace(source.EvidenceID) != "" &&
				strings.TrimSpace(source.ExternalEventID) != "" &&
				supplyChainVisibilityScopeAllowsAccount(scope, source.AccountID)
		} else {
			allowed, err = authorizer.sourcePermissions.AuthorizeSupplyChainQuerySource(ctx, tenantID, employeeUserID, scope, repository.SupplyChainQuerySourceReference{
				AccountID: source.AccountID, SessionID: source.SessionID, MessageID: source.MessageID, AuthorID: source.AuthorID,
			})
			if err != nil {
				return SupplyChainNotificationVisibilitySideResult{}, err
			}
		}
		result.Sources[index] = allowed
	}
	return result, nil
}

func supplyChainCanonicalCustomerID(ctx context.Context, tenantID uint, itemID string, customerID string, sourceAccountID string) (string, bool, error) {
	customerID = strings.TrimSpace(customerID)
	if customerID == "" || tenantID == 0 {
		return "", false, nil
	}
	var customer *model.Customer
	var err error
	if strings.TrimSpace(itemID) != "" {
		customer, err = repository.ResolveSupplyChainCustomerForItemFromContext(ctx, tenantID, itemID, customerID, sourceAccountID)
	} else {
		customer, err = repository.ResolveSupplyChainCustomerByIDFromContext(ctx, tenantID, customerID)
	}
	if err != nil {
		if errors.Is(err, repository.ErrSupplyChainNotificationDetailForbidden) ||
			errors.Is(err, repository.ErrSupplyChainCustomerDeleted) ||
			errors.Is(err, repository.ErrSupplyChainCustomerResolutionInvalid) ||
			errors.Is(err, repository.ErrRepositoryRecordNotFound) ||
			errors.Is(err, gorm.ErrRecordNotFound) {
			return "", false, nil
		}
		return "", false, err
	}
	if customer == nil || customer.TenantID != tenantID || customer.MergedIntoID != "" ||
		customer.DeletedAt.Valid || strings.TrimSpace(customer.Name) == "" {
		return "", false, nil
	}
	return customer.ID, true, nil
}

func supplyChainVisibilityScopeAllowsAccount(scope CustomerDataScope, accountID string) bool {
	if scope.AllAccounts {
		return false
	}
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return false
	}
	for _, id := range scope.AccountIDs {
		if strings.TrimSpace(id) == accountID {
			return true
		}
	}
	for _, rule := range scope.AccountRules {
		if strings.TrimSpace(rule.AccountID) == accountID {
			return true
		}
		for _, ref := range rule.SourceAccountIDs {
			if strings.TrimSpace(ref) == accountID {
				return true
			}
		}
	}
	return false
}
