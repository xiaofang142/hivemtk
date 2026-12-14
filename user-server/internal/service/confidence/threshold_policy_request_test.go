package confidence

import (
	"fmt"
	"testing"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/pkg/tenant"
)

func TestThresholdPolicyReloadPreservesReviewBandsAndVersion(t *testing.T) {
	if ToThresholdPolicyModel(nil) != nil {
		t.Fatal("空请求不能创建策略")
	}
	engine, repo := policyEngineSetup(t)
	ctx := tenant.WithTenantID(t.Context(), policyTenantA)
	request := &dto.ThresholdPolicyRequest{
		PolicyID: "purchase-review", IntentType: "purchase", BaseThreshold: 0.84,
		BandHandoffUpper: 0.25, BandFallbackUpper: 0.48, BandReviewUpper: 0.72, ReviewSLASeconds: 180, Version: 3,
	}
	policy := ToThresholdPolicyModel(request)
	policy.IsActive = true
	if err := repo.SaveActive(ctx, policy); err != nil {
		t.Fatal(err)
	}
	if err := engine.LoadPolicies(ctx); err != nil {
		t.Fatal(err)
	}
	got := engine.GetPolicy(ctx, request.IntentType)
	if got == nil || got.Version != request.Version || got.ReviewSLASeconds != request.ReviewSLASeconds ||
		!approxEqual(got.BaseThreshold, request.BaseThreshold) || !approxEqual(got.BandReviewUpper, request.BandReviewUpper) ||
		!approxEqual(got.BandHandoffUpper, request.BandHandoffUpper) || !approxEqual(got.BandFallbackUpper, request.BandFallbackUpper) {
		t.Fatalf("重载策略与提交的复核配置不符 %+v", got)
	}
}

func TestAggregatorRefreshesOnlyThePublishedTenantPolicy(t *testing.T) {
	engine, repo := policyEngineSetup(t)
	aggregator := NewConfidenceAggregator(nil, nil, nil, nil, NewDynamicThresholdCalculator(engine), nil)
	for _, tenantID := range []uint{policyTenantA, policyTenantB} {
		ctx := tenant.WithTenantID(t.Context(), tenantID)
		if got := aggregator.GetPolicy(ctx, "purchase"); !approxEqual(got.BaseThreshold, 0.65) {
			t.Fatalf("租户 %d 初始购买阈值 %v", tenantID, got.BaseThreshold)
		}
		policy := ToThresholdPolicyModel(&dto.ThresholdPolicyRequest{
			PolicyID: fmt.Sprintf("review-purchase-%d", tenantID), IntentType: "purchase", Version: 2, BaseThreshold: 0.91,
		})
		policy.IsActive = true
		if err := repo.SaveActive(ctx, policy); err != nil {
			t.Fatal(err)
		}
	}
	aggregator.RefreshThresholdPolicies(policyTenantA)
	ctxA := tenant.WithTenantID(t.Context(), policyTenantA)
	ctxB := tenant.WithTenantID(t.Context(), policyTenantB)
	if got := aggregator.GetPolicy(ctxA, "purchase"); got.Version != 2 || !approxEqual(got.BaseThreshold, 0.91) {
		t.Fatalf("发布后没有加载新版本 %+v", got)
	}
	if got := aggregator.GetPolicy(ctxB, "purchase"); got.Version != 1 || !approxEqual(got.BaseThreshold, 0.65) {
		t.Fatalf("其他租户缓存被意外刷新 %+v", got)
	}
	var unconfigured *ConfidenceAggregator
	unconfigured.RefreshThresholdPolicies(policyTenantA)
	if got := unconfigured.GetPolicy(ctxA, "purchase"); got.IntentType != "default" || !approxEqual(got.BaseThreshold, 0.70) {
		t.Fatalf("未装配时没有回退默认阈值 %+v", got)
	}
}
