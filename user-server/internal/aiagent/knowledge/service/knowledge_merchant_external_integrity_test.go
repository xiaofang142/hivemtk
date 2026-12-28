package service

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/pkg/tenant"
)

func TestExternalImportFingerprintIgnoresCredentialsAndOperator(t *testing.T) {
	items := []BatchImportItem{{Title: "退款", Content: "处理方式", Tags: []string{"售后"}}}
	first := ExternalImportRequest{
		Source:    "custom",
		ProductID: "kb-1",
		Token:     "secret-a",
		Items:     items,
		Operator:  "alice",
		Sync:      true,
	}
	second := first
	second.Token = "secret-b"
	second.Operator = "bob"
	if got := fingerprintExternalImport(second, items); got != fingerprintExternalImport(first, items) {
		t.Fatalf("same business request must have the same fingerprint: %q != %q", got, fingerprintExternalImport(first, items))
	}

	changedItems := []BatchImportItem{{Title: "退款", Content: "改过的正文", Tags: []string{"售后"}}}
	if got := fingerprintExternalImport(second, changedItems); got == fingerprintExternalImport(first, items) {
		t.Fatal("changed imported content must change the fingerprint")
	}
}

func TestExternalImportStatusClassifiesPartialAndAllFailed(t *testing.T) {
	cases := []struct {
		name        string
		accepted    int
		failed      int
		interrupted bool
		want        string
	}{
		{name: "completed", accepted: 2, want: "completed"},
		{name: "partial", accepted: 1, failed: 1, want: "partial"},
		{name: "failed", failed: 2, want: "failed"},
		{name: "interrupted", accepted: 1, failed: 1, interrupted: true, want: "interrupted"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := externalImportStatus(tc.accepted, tc.failed, tc.interrupted); got != tc.want {
				t.Fatalf("status=%q want %q", got, tc.want)
			}
		})
	}
}

func TestExternalImportFinishContextSurvivesWorkCancellation(t *testing.T) {
	workCtx, cancelWork := context.WithCancel(tenant.WithTenantID(context.Background(), 37))
	finishCtx, cancelFinish := externalImportFinishContext(workCtx)
	defer cancelFinish()
	cancelWork()

	select {
	case <-finishCtx.Done():
		t.Fatal("finish context must not inherit work cancellation")
	case <-time.After(10 * time.Millisecond):
	}
	if tenantID, ok := tenant.FromContext(finishCtx); !ok || tenantID != 37 {
		t.Fatalf("finish context lost tenant: %d, %t", tenantID, ok)
	}
}
