package service

import (
	"context"
	"strconv"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

func isWebVisitorPlatform(platform string) bool {
	switch strings.ToLower(strings.TrimSpace(platform)) {
	case "web", "web_embed":
		return true
	}
	return false
}

func webVisitorUnifiedID(accountID, visitorID string) string {
	accountID = strings.TrimSpace(accountID)
	visitorID = strings.TrimSpace(visitorID)
	if accountID == "" || accountID == "default" || accountID == "unknown" || accountID == "0" || strings.Contains(accountID, ":") || visitorID == "" {
		return ""
	}
	return "visitor:" + accountID + ":" + visitorID
}

func inboxVisitorAccountID(ctx context.Context, message *model.MessageHub) (uint, error) {
	tenantID := tenant.WriteTenantID(ctx)
	if tenantID == 0 || tenant.IsSystemScope(ctx) || (message.TenantID != 0 && message.TenantID != tenantID) {
		return 0, ErrChannelTenantUnresolved
	}
	scope := messagePolicyScope(message.GroupCode, message.AccountID, message.IsGroup, message.Extra)
	if scope.Namespace == "" {
		return 0, nil
	}
	if scope.Namespace != AccountNamespaceChannel {
		return 0, ErrChannelIdentityInvalid
	}
	if id, err := strconv.ParseUint(scope.AccountID, 10, 64); err == nil && id > 0 {
		return uint(id), nil
	}
	account, err := resolveMessagePolicyAccount(tenant.WithTenantID(ctx, tenantID), scope)
	if err != nil {
		return 0, err
	}
	if account == nil || account.ID == 0 || account.TenantID != tenantID {
		return 0, ErrChannelIdentityInvalid
	}
	return account.ID, nil
}

func resolveWebVisitorCustomer(ctx context.Context, customers repository.CustomerRepository, candidate *model.Customer, visitorID string, canonicalAccountID uint) (*model.Customer, bool, error) {
	tenantID := tenant.WriteTenantID(ctx)
	if tenantID == 0 || tenant.IsSystemScope(ctx) || (candidate.TenantID != 0 && candidate.TenantID != tenantID) {
		return nil, false, ErrChannelTenantUnresolved
	}
	ctx = tenant.WithTenantID(ctx, tenantID)
	visitorID = strings.TrimSpace(visitorID)
	source := strings.TrimSpace(candidate.SourceAccountID)
	if webVisitorUnifiedID(source, visitorID) == "" || !isWebVisitorPlatform(candidate.SourceChannel) {
		return nil, false, ErrChannelIdentityInvalid
	}
	account := source
	if canonicalAccountID != 0 {
		account = strconv.FormatUint(uint64(canonicalAccountID), 10)
		if numeric, err := strconv.ParseUint(source, 10, 64); err == nil && numeric != uint64(canonicalAccountID) {
			return nil, false, ErrChannelIdentityInvalid
		}
	}
	accounts := []string{account}
	if source != account {
		accounts = append(accounts, source)
	}
	lookup := func(key string) (*model.Customer, error) {
		customer, err := findInboundCustomer(ctx, customers, key)
		if err != nil || customer == nil {
			return nil, err
		}
		origins, err := repository.CRMCustomerOrigins(ctx, customer)
		if err != nil {
			return nil, ErrChannelIdentityInvalid
		}
		for _, origin := range origins {
			if origin.UnifiedID != key {
				continue
			}
			owner := strings.TrimSpace(origin.SourceAccountID)
			if (owner != "" && owner != account && owner != source) || (origin.SourceChannel != "" && !isWebVisitorPlatform(origin.SourceChannel)) {
				continue
			}
			candidate.UnifiedID = key
			candidate.SourceAccountID = owner
			if owner == "" {
				candidate.SourceAccountID = account
			}
			return customer, nil
		}
		return nil, ErrChannelIdentityInvalid
	}
	for _, ref := range accounts {
		for _, key := range []string{webVisitorUnifiedID(ref, visitorID), "lm:web_embed:" + ref + ":" + visitorID, "lm:web:" + ref + ":" + visitorID} {
			if existing, err := lookup(key); err != nil || existing != nil {
				return existing, false, err
			}
		}
	}
	candidate.TenantID = tenantID
	candidate.UnifiedID = webVisitorUnifiedID(account, visitorID)
	candidate.SourceAccountID = account
	if err := customers.Create(ctx, candidate); err != nil {
		existing, lookupErr := lookup(candidate.UnifiedID)
		if lookupErr != nil {
			return nil, false, lookupErr
		}
		if existing == nil {
			return nil, false, err
		}
		return existing, false, nil
	}
	return candidate, true, nil
}
