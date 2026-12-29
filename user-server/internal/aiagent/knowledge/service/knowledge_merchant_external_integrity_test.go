package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/aiagent/knowledge/model"
	"hivemtk-user/internal/aiagent/knowledge/repository"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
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

func TestExternalImportPersistsInterruptionAfterDeadline(t *testing.T) {
	db := testutil.NewTestDB(t, &model.ExternalImportJob{})
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })
	ctx := tenant.OnlyTenant(context.Background(), 37)
	merchant := &KnowledgeMerchantService{externalRepo: repository.NewExternalImportJobRepository(db)}
	job := &model.ExternalImportJob{JobNo: "EXT-TIMEOUT", RequestID: "timeout", ProductID: "kb-1", Source: "custom", Status: "running", Payload: "{}", ResultPayload: "{}"}
	if err := merchant.externalRepo.Create(ctx, job); err != nil {
		t.Fatal(err)
	}
	workCtx, cancel := context.WithDeadline(ctx, time.Now().Add(-time.Second))
	defer cancel()
	result, err := merchant.runExternalImport(workCtx, job.ProductID, []BatchImportItem{{Content: "timeout"}}, "", job.JobNo)
	if !errors.Is(err, context.DeadlineExceeded) || result.Status != "interrupted" {
		t.Fatalf("interrupted work: %+v, %v", result, err)
	}
	result.RequestID = job.RequestID
	if err := merchant.persistExternalImportResult(workCtx, job.JobNo, result, "外部导入执行被中断"); err != nil {
		t.Fatal(err)
	}
	stored, err := merchant.externalRepo.FindByRequestID(ctx, job.RequestID)
	if err != nil || stored.Status != "interrupted" || stored.FinishedAt == nil || stored.TenantID != 37 {
		t.Fatalf("terminal receipt: %+v, %v", stored, err)
	}
	receipt, err := externalImportResponseFromJob(stored)
	if err != nil || receipt.Status != "interrupted" || receipt.RequestID != job.RequestID || receipt.Total != 1 {
		t.Fatalf("retry receipt: %+v, %v", receipt, err)
	}
}
