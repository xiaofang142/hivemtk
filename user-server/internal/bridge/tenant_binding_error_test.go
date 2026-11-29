package bridge

import (
	"net/http"
	"testing"
)

func TestBridgeTenantErrorMapping_AccountMismatch(t *testing.T) {
	if got := bridgeTenantHTTPStatus(ErrBridgeAccountMismatch); got != http.StatusForbidden {
		t.Fatalf("account mismatch status = %d, want 403", got)
	}
	if got := bridgeTenantErrorCode(ErrBridgeAccountMismatch); got != "account_mismatch" {
		t.Fatalf("account mismatch code = %q, want account_mismatch", got)
	}
	if got := bridgeTenantErrorCode(ErrBridgeTenantAmbiguous); got != "tenant_unresolved" {
		t.Fatalf("true ambiguity code = %q, want tenant_unresolved", got)
	}
}
