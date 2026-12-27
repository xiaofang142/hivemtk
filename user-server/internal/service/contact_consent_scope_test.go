package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

func TestScopedConsent_BrandEvidenceExpiryAndWithdrawal(t *testing.T) {
	svc, repo := setupConsentService(t)
	ctx := tenant.WithTenantID(t.Context(), 881)
	in := ConsentRecordInput{OneID: "buyer", Purpose: model.ConsentPurposeMarketing, GroupCode: "email", Decision: model.ConsentDecisionGrant, Source: model.ConsentSourceImport, Brand: "brand-a", LegalBasis: "consent", StatementVersion: "v1", EvidenceRef: "signed-form", SourceRef: "official-export"}
	require.NoError(t, svc.Record(ctx, in))
	require.Equal(t, ConsentStatusGranted, svc.CheckScopedSendConsent(ctx, "buyer", "marketing", "email", "brand-a").Status)
	require.Equal(t, ConsentStatusMissing, svc.CheckScopedSendConsent(ctx, "buyer", "marketing", "email", "brand-b").Status)
	require.Equal(t, ConsentStatusMissing, svc.CheckScopedSendConsent(ctx, "buyer", "marketing", "sms", "brand-a").Status)
	in.Source = model.ConsentSourceLegacyAssert
	require.Error(t, svc.Record(ctx, in))
	require.NoError(t, repo.AppendEvent(ctx, &model.ContactConsentEvent{OneID: in.OneID, Purpose: in.Purpose, GroupCode: in.GroupCode, Decision: in.Decision, Source: in.Source, Brand: in.Brand, StatementVersion: in.StatementVersion, EvidenceRef: in.EvidenceRef, SourceRef: in.SourceRef, LegalBasis: in.LegalBasis, OccurredAt: time.Now()}))
	in.Source = model.ConsentSourceSelfService
	past := time.Now().Add(-time.Minute)
	in.ExpiresAt = &past
	require.NoError(t, svc.Record(ctx, in))
	require.Equal(t, ConsentStatusMissing, svc.CheckScopedSendConsent(ctx, "buyer", "marketing", "email", "brand-a").Status)
	in.ExpiresAt = nil
	in.Decision = model.ConsentDecisionRevoke
	in.Brand = ""
	require.NoError(t, svc.Record(ctx, in))
	require.Equal(t, ConsentStatusRevoked, svc.CheckScopedSendConsent(ctx, "buyer", "marketing", "email", "brand-a").Status)
}

func TestScopedConsent_UnprovenImportNeverSends(t *testing.T) {
	svc, _ := setupConsentService(t)
	ctx := tenant.WithTenantID(t.Context(), 882)
	require.NoError(t, svc.Record(ctx, ConsentRecordInput{OneID: "lead", Purpose: "marketing", Decision: "grant", Source: "import", Brand: "brand-a"}))
	adapter := newSuccessAdapter("should-not-send")
	cfg := DefaultSendPipelineConfig(adapter)
	cfg.ConsentChecker = svc
	cfg.RequireScopedConsent = true
	resp := NewSendPipeline(cfg).Send(ctx, &ReachSendRequest{CustomerID: "lead", GroupCode: "email", Channel: "email", RecipientID: "fixture", Metadata: map[string]string{"brand": "brand-a"}})
	require.False(t, resp.Success)
	require.Zero(t, adapter.Count(ctx))
}

func TestContactConsentUnknownChannelFailsClosed(t *testing.T) {
	svc, repo := setupConsentService(t)
	ctx := t.Context()
	if err := svc.Record(ctx, ConsentRecordInput{OneID: "one-unknown", Purpose: model.ConsentPurposeMarketing, GroupCode: "unknown-channel", Decision: model.ConsentDecisionGrant, Source: model.ConsentSourceAPI}); err == nil {
		t.Fatal("未知渠道不得记录同意事实")
	}
	if err := svc.SetPreference(ctx, "one-unknown", model.ConsentPurposeMarketing, "unknown-channel", true, nil, ""); err == nil {
		t.Fatal("未知渠道不得写入同意偏好")
	}
	if dec := svc.CheckSendConsent(ctx, "one-unknown", model.ConsentPurposeMarketing, "unknown-channel"); dec.Status != ConsentStatusUnavailable || dec.Trusted {
		t.Fatalf("未知渠道同意检查必须拒发，实际 %+v", dec)
	}
	if dec := svc.CheckScopedSendConsent(ctx, "one-unknown", model.ConsentPurposeMarketing, "unknown-channel", "brand-a"); dec.Status != ConsentStatusUnavailable || dec.Trusted {
		t.Fatalf("未知渠道品牌同意检查必须拒发，实际 %+v", dec)
	}
	if _, err := repo.LatestEvent(ctx, "one-unknown", model.ConsentPurposeMarketing, "unknown-channel"); err == nil {
		t.Fatal("仓储不得将未知渠道归并为全渠道同意事实")
	}
	if _, err := repo.GetPreference(ctx, "one-unknown", model.ConsentPurposeMarketing, "unknown-channel"); err == nil {
		t.Fatal("仓储不得将未知渠道归并为全渠道偏好")
	}
	if _, err := repo.LatestScopedEvent(ctx, "one-unknown", model.ConsentPurposeMarketing, "unknown-channel", "brand-a"); err == nil {
		t.Fatal("仓储不得将未知渠道归并为全渠道品牌同意事实")
	}
}
