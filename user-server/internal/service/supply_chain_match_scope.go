package service

import (
	"context"
	"errors"
	"strings"

	"hivemtk-user/internal/pkg/tenant"
)

var (
	ErrSupplyChainMatchAuthorityUnavailable = errors.New("supply-chain match authority is unavailable")
	ErrSupplyChainMatchScopeDenied          = errors.New("supply-chain match scope denied")
	ErrSupplyChainMatchActorRequired        = errors.New("supply-chain match actor is required")
	ErrSupplyChainMatchAccountsRequired     = errors.New("supply-chain match accounts are required")
	ErrSupplyChainMatchAccountInvalid       = errors.New("supply-chain match account is invalid")
	ErrSupplyChainMatchTenantContextMissing = errors.New("supply-chain match tenant context is missing")
	ErrSupplyChainMatchSystemScopeForbidden = errors.New("supply-chain match cannot use system scope")
	ErrSupplyChainMatchTenantScopeMismatch  = errors.New("supply-chain match tenant scope mismatch")
)

type SupplyChainMatchScopeRequest struct {
	TenantID          uint
	ActorUserID       uint
	AuthorizationID   string
	Version           uint
	ChannelAccountIDs []string
}

type SupplyChainMatchScopeVerifier interface {
	VerifyMatchScope(context.Context, SupplyChainMatchScopeRequest) error
}

type SupplyChainMatchScopeAuthorizer struct {
	verifier SupplyChainMatchScopeVerifier
}

func NewSupplyChainMatchScopeAuthorizer(verifier SupplyChainMatchScopeVerifier) *SupplyChainMatchScopeAuthorizer {
	return &SupplyChainMatchScopeAuthorizer{verifier: verifier}
}

func (authorizer *SupplyChainMatchScopeAuthorizer) Authorize(ctx context.Context, request SupplyChainMatchScopeRequest) error {
	if ctx == nil {
		return ErrSupplyChainMatchTenantContextMissing
	}
	if tenant.IsSystemScope(ctx) {
		return ErrSupplyChainMatchSystemScopeForbidden
	}
	contextTenantID, ok := tenant.FromContext(ctx)
	if !ok || contextTenantID == 0 {
		return ErrSupplyChainMatchTenantContextMissing
	}
	if request.TenantID == 0 || request.TenantID != contextTenantID {
		return ErrSupplyChainMatchTenantScopeMismatch
	}
	if request.ActorUserID == 0 {
		return ErrSupplyChainMatchActorRequired
	}
	if len(request.ChannelAccountIDs) == 0 {
		return ErrSupplyChainMatchAccountsRequired
	}
	if authorizer == nil || authorizer.verifier == nil {
		return ErrSupplyChainMatchAuthorityUnavailable
	}
	verifiedRequest := request
	verifiedRequest.ChannelAccountIDs = append([]string(nil), request.ChannelAccountIDs...)
	for index, accountID := range verifiedRequest.ChannelAccountIDs {
		verifiedRequest.ChannelAccountIDs[index] = strings.TrimSpace(accountID)
		if verifiedRequest.ChannelAccountIDs[index] == "" {
			return ErrSupplyChainMatchAccountInvalid
		}
	}
	if err := authorizer.verifier.VerifyMatchScope(ctx, verifiedRequest); err != nil {
		if errors.Is(err, ErrSupplyChainMatchScopeDenied) {
			return err
		}
		return errors.Join(ErrSupplyChainMatchScopeDenied, err)
	}
	return nil
}
