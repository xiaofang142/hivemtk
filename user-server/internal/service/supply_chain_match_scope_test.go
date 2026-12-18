package service

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"hivemtk-user/internal/pkg/tenant"
)

type supplyChainMatchScopeVerifierStub struct {
	request SupplyChainMatchScopeRequest
	err     error
	calls   int
}

func (stub *supplyChainMatchScopeVerifierStub) VerifyMatchScope(_ context.Context, request SupplyChainMatchScopeRequest) error {
	stub.calls++
	stub.request = request
	return stub.err
}

func TestSupplyChainMatchScopeAuthorizerFailsClosedWithoutTrustedVerifier(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })

	authorizer := NewSupplyChainMatchScopeAuthorizer(nil)
	ctx := tenant.WithTenantID(context.Background(), 17)
	err := authorizer.Authorize(ctx, SupplyChainMatchScopeRequest{
		TenantID:          17,
		ActorUserID:       23,
		ChannelAccountIDs: []string{"account-a", "account-b"},
	})
	if !errors.Is(err, ErrSupplyChainMatchAuthorityUnavailable) {
		t.Fatalf("missing trusted verifier must fail closed, got %v", err)
	}
}

func TestSupplyChainMatchScopeAuthorizerRejectsMissingActorBeforeVerifier(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })

	verifier := &supplyChainMatchScopeVerifierStub{}
	authorizer := NewSupplyChainMatchScopeAuthorizer(verifier)
	err := authorizer.Authorize(tenant.WithTenantID(context.Background(), 17), SupplyChainMatchScopeRequest{
		TenantID:          17,
		ChannelAccountIDs: []string{"account-a"},
	})
	if !errors.Is(err, ErrSupplyChainMatchActorRequired) {
		t.Fatalf("missing actor must be rejected, got %v", err)
	}
	if verifier.calls != 0 {
		t.Fatalf("verifier must not run without an actor, calls=%d", verifier.calls)
	}
}

func TestSupplyChainMatchScopeAuthorizerRejectsEmptyAccountsBeforeVerifier(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })

	verifier := &supplyChainMatchScopeVerifierStub{}
	authorizer := NewSupplyChainMatchScopeAuthorizer(verifier)
	err := authorizer.Authorize(tenant.WithTenantID(context.Background(), 17), SupplyChainMatchScopeRequest{
		TenantID:    17,
		ActorUserID: 23,
	})
	if !errors.Is(err, ErrSupplyChainMatchAccountsRequired) {
		t.Fatalf("empty account scope must be rejected, got %v", err)
	}
	if verifier.calls != 0 {
		t.Fatalf("verifier must not run without account scope, calls=%d", verifier.calls)
	}
}

func TestSupplyChainMatchScopeAuthorizerNilReceiverFailsClosed(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })

	var authorizer *SupplyChainMatchScopeAuthorizer
	err := authorizer.Authorize(tenant.WithTenantID(context.Background(), 17), SupplyChainMatchScopeRequest{
		TenantID:          17,
		ActorUserID:       23,
		ChannelAccountIDs: []string{"account-a"},
	})
	if !errors.Is(err, ErrSupplyChainMatchAuthorityUnavailable) {
		t.Fatalf("nil authorizer must fail closed, got %v", err)
	}
}

func TestSupplyChainMatchScopeAuthorizerRejectsMissingTenantBeforeVerifier(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })

	verifier := &supplyChainMatchScopeVerifierStub{}
	authorizer := NewSupplyChainMatchScopeAuthorizer(verifier)
	err := authorizer.Authorize(context.Background(), SupplyChainMatchScopeRequest{
		TenantID:          17,
		ActorUserID:       23,
		ChannelAccountIDs: []string{"account-a"},
	})
	if !errors.Is(err, ErrSupplyChainMatchTenantContextMissing) {
		t.Fatalf("missing tenant context must be rejected, got %v", err)
	}
	if verifier.calls != 0 {
		t.Fatalf("verifier must not run without tenant context, calls=%d", verifier.calls)
	}
}

func TestSupplyChainMatchScopeAuthorizerRejectsSystemScopeBeforeVerifier(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })

	verifier := &supplyChainMatchScopeVerifierStub{}
	authorizer := NewSupplyChainMatchScopeAuthorizer(verifier)
	ctx := tenant.WithSystemScope(tenant.WithTenantID(context.Background(), 17))
	err := authorizer.Authorize(ctx, SupplyChainMatchScopeRequest{
		TenantID:          17,
		ActorUserID:       23,
		ChannelAccountIDs: []string{"account-a"},
	})
	if !errors.Is(err, ErrSupplyChainMatchSystemScopeForbidden) {
		t.Fatalf("system scope must not authorize a user match, got %v", err)
	}
	if verifier.calls != 0 {
		t.Fatalf("verifier must not run in system scope, calls=%d", verifier.calls)
	}
}

func TestSupplyChainMatchScopeAuthorizerRejectsTenantMismatchBeforeVerifier(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })

	verifier := &supplyChainMatchScopeVerifierStub{}
	authorizer := NewSupplyChainMatchScopeAuthorizer(verifier)
	ctx := tenant.WithTenantID(context.Background(), 17)
	err := authorizer.Authorize(ctx, SupplyChainMatchScopeRequest{
		TenantID:          29,
		ActorUserID:       23,
		ChannelAccountIDs: []string{"account-a"},
	})
	if !errors.Is(err, ErrSupplyChainMatchTenantScopeMismatch) {
		t.Fatalf("request tenant differing from context must be rejected, got %v", err)
	}
	if verifier.calls != 0 {
		t.Fatalf("verifier must not run for a mismatched tenant, calls=%d", verifier.calls)
	}
}

func TestSupplyChainMatchScopeAuthorizerRejectsBlankAccountBeforeVerifier(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })

	verifier := &supplyChainMatchScopeVerifierStub{}
	authorizer := NewSupplyChainMatchScopeAuthorizer(verifier)
	err := authorizer.Authorize(tenant.WithTenantID(context.Background(), 17), SupplyChainMatchScopeRequest{
		TenantID:          17,
		ActorUserID:       23,
		ChannelAccountIDs: []string{" \t"},
	})
	if !errors.Is(err, ErrSupplyChainMatchAccountInvalid) {
		t.Fatalf("blank account scope must be rejected, got %v", err)
	}
	if verifier.calls != 0 {
		t.Fatalf("verifier must not run for a blank account scope, calls=%d", verifier.calls)
	}
}

func TestSupplyChainMatchScopeAuthorizerVerifiesActorAndAccountScope(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })

	request := SupplyChainMatchScopeRequest{
		TenantID:          17,
		ActorUserID:       23,
		ChannelAccountIDs: []string{"account-a", "account-b"},
	}
	verifier := &supplyChainMatchScopeVerifierStub{}
	authorizer := NewSupplyChainMatchScopeAuthorizer(verifier)
	err := authorizer.Authorize(tenant.WithTenantID(context.Background(), 17), request)
	if err != nil {
		t.Fatalf("valid request with an accepted trusted verification should pass, got %v", err)
	}
	if verifier.calls != 1 {
		t.Fatalf("trusted verifier must run once, calls=%d", verifier.calls)
	}
	if verifier.request.TenantID != request.TenantID || verifier.request.ActorUserID != request.ActorUserID || !reflect.DeepEqual(verifier.request.ChannelAccountIDs, request.ChannelAccountIDs) {
		t.Fatalf("verifier received the wrong authorization request: got %+v want %+v", verifier.request, request)
	}
}

func TestSupplyChainMatchScopeAuthorizerNormalizesCopyWithoutMutatingRequest(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })

	accountIDs := []string{" account-a ", "account-b"}
	verifier := &supplyChainMatchScopeVerifierStub{}
	authorizer := NewSupplyChainMatchScopeAuthorizer(verifier)
	err := authorizer.Authorize(tenant.WithTenantID(context.Background(), 17), SupplyChainMatchScopeRequest{
		TenantID:          17,
		ActorUserID:       23,
		ChannelAccountIDs: accountIDs,
	})
	if err != nil {
		t.Fatalf("valid normalized scope should pass, got %v", err)
	}
	if !reflect.DeepEqual(verifier.request.ChannelAccountIDs, []string{"account-a", "account-b"}) {
		t.Fatalf("verifier should receive normalized account IDs, got %v", verifier.request.ChannelAccountIDs)
	}
	if !reflect.DeepEqual(accountIDs, []string{" account-a ", "account-b"}) {
		t.Fatalf("authorization must not mutate caller-owned account IDs, got %v", accountIDs)
	}
}

func TestSupplyChainMatchScopeAuthorizerWrapsUnexpectedVerifierError(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })

	verifierFailure := errors.New("signature verification unavailable")
	verifier := &supplyChainMatchScopeVerifierStub{err: verifierFailure}
	authorizer := NewSupplyChainMatchScopeAuthorizer(verifier)
	err := authorizer.Authorize(tenant.WithTenantID(context.Background(), 17), SupplyChainMatchScopeRequest{
		TenantID:          17,
		ActorUserID:       23,
		ChannelAccountIDs: []string{"account-a"},
	})
	if !errors.Is(err, ErrSupplyChainMatchScopeDenied) {
		t.Fatalf("unexpected verifier error must deny the scope, got %v", err)
	}
	if !errors.Is(err, verifierFailure) {
		t.Fatalf("unexpected verifier error must remain inspectable, got %v", err)
	}
}

func TestSupplyChainMatchScopeAuthorizerReturnsVerifierDenial(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })

	verifier := &supplyChainMatchScopeVerifierStub{err: ErrSupplyChainMatchScopeDenied}
	authorizer := NewSupplyChainMatchScopeAuthorizer(verifier)
	err := authorizer.Authorize(tenant.WithTenantID(context.Background(), 17), SupplyChainMatchScopeRequest{
		TenantID:          17,
		ActorUserID:       23,
		ChannelAccountIDs: []string{"account-a"},
	})
	if !errors.Is(err, ErrSupplyChainMatchScopeDenied) {
		t.Fatalf("trusted verifier denial must be preserved, got %v", err)
	}
}
