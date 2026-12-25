package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"gorm.io/gorm"

	"hivemtk-user/internal/migration/migrations"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

type supplyChainWorkerVisibilityStub struct {
	requests []SupplyChainNotificationVisibilityRequest
	deny     bool
	unproven bool
	err      error
}

func (stub *supplyChainWorkerVisibilityStub) AuthorizeSupplyChainNotificationVisibility(_ context.Context, request SupplyChainNotificationVisibilityRequest) (SupplyChainNotificationVisibilityResult, error) {
	stub.requests = append(stub.requests, request)
	if stub.err != nil {
		return SupplyChainNotificationVisibilityResult{}, stub.err
	}
	proven := !stub.unproven
	allowed := !stub.deny
	buildSide := func(side SupplyChainNotificationVisibilitySide) SupplyChainNotificationVisibilitySideResult {
		result := SupplyChainNotificationVisibilitySideResult{
			Proven: proven, Customer: allowed, Item: allowed,
			Sources: make([]bool, len(side.Sources)),
		}
		for index := range result.Sources {
			result.Sources[index] = allowed
		}
		return result
	}
	return SupplyChainNotificationVisibilityResult{
		Buyer:  buildSide(request.Buyer),
		Seller: buildSide(request.Seller),
	}, nil
}

type supplyChainWorkerRerankerStub struct {
	calls    int
	requests []SupplyChainMatchRerankRequest
	orders   []SupplyChainMatchRerankOrder
	err      error
}

func (stub *supplyChainWorkerRerankerStub) RerankSupplyChainMatches(_ context.Context, request SupplyChainMatchRerankRequest) ([]SupplyChainMatchRerankOrder, error) {
	stub.calls++
	stub.requests = append(stub.requests, request)
	if stub.err != nil {
		return nil, stub.err
	}
	if len(stub.orders) > 0 {
		return append([]SupplyChainMatchRerankOrder(nil), stub.orders...), nil
	}
	orders := make([]SupplyChainMatchRerankOrder, 0, len(request.Candidates))
	for index, candidate := range request.Candidates {
		orders = append(orders, SupplyChainMatchRerankOrder{PairID: candidate.PairID, Rank: index + 1})
	}
	return orders, nil
}

func (worker *SupplyChainMatchWorker) rerankPairs(
	ctx context.Context,
	tenantID uint,
	taskID string,
	pairs []SupplyChainMatchPairResult,
	triggers []SupplyChainMatchTriggerResult,
) ([]SupplyChainMatchPairResult, string) {
	request := SupplyChainMatchRerankRequest{TenantID: tenantID, TaskID: taskID}
	return worker.rerankPairsWithContext(ctx, request, pairs, triggers)
}

func TestSupplyChainMatchWorkerRerankerPreservesFitAndPricePriority(t *testing.T) {
	worker := NewSupplyChainMatchWorker(SupplyChainMatchWorkerConfig{})
	pairs := []SupplyChainMatchPairResult{
		{
			PairID: "exact-high", FitClass: "exact", BuyerItemID: "buyer", BuyerRevision: 1, SellerItemID: "seller-high", SellerRevision: 1,
			QualificationJSON: `{"buyerItemId":"buyer","buyerRevision":1,"sellerItemId":"seller-high","sellerRevision":1,"rankingGroup":"exact","price":{"comparable":true,"sellerMinPrice":"9000"}}`,
		},
		{
			PairID: "partial-low", FitClass: "partial", BuyerItemID: "buyer", BuyerRevision: 1, SellerItemID: "seller-partial", SellerRevision: 1,
			QualificationJSON: `{"buyerItemId":"buyer","buyerRevision":1,"sellerItemId":"seller-partial","sellerRevision":1,"rankingGroup":"partial","price":{"comparable":true,"sellerMinPrice":"1000"}}`,
		},
		{
			PairID: "exact-low", FitClass: "exact", BuyerItemID: "buyer", BuyerRevision: 1, SellerItemID: "seller-low", SellerRevision: 1,
			QualificationJSON: `{"buyerItemId":"buyer","buyerRevision":1,"sellerItemId":"seller-low","sellerRevision":1,"rankingGroup":"exact","price":{"comparable":true,"sellerMinPrice":"5000"}}`,
		},
		{
			PairID: "exact-tie", FitClass: "exact", BuyerItemID: "buyer", BuyerRevision: 1, SellerItemID: "seller-tie", SellerRevision: 1,
			QualificationJSON: `{"buyerItemId":"buyer","buyerRevision":1,"sellerItemId":"seller-tie","sellerRevision":1,"rankingGroup":"exact","price":{"comparable":true,"sellerMinPrice":"5000"}}`,
		},
		{
			PairID: "exact-unknown", FitClass: "exact", BuyerItemID: "buyer", BuyerRevision: 1, SellerItemID: "seller-unknown", SellerRevision: 1,
			QualificationJSON: `{"buyerItemId":"buyer","buyerRevision":1,"sellerItemId":"seller-unknown","sellerRevision":1,"rankingGroup":"exact","price":{"comparable":false}}`,
		},
		{
			PairID: "pending", FitClass: "pending", BuyerItemID: "buyer", BuyerRevision: 1, SellerItemID: "seller-pending", SellerRevision: 1,
			QualificationJSON: `{"buyerItemId":"buyer","buyerRevision":1,"sellerItemId":"seller-pending","sellerRevision":1,"rankingGroup":"pending_confirmation","price":{"comparable":false}}`,
		},
	}
	reranker := &supplyChainWorkerRerankerStub{orders: []SupplyChainMatchRerankOrder{
		{PairID: "partial-low", Rank: 1},
		{PairID: "exact-low", Rank: 2},
		{PairID: "exact-high", Rank: 3},
		{PairID: "exact-unknown", Rank: 4},
		{PairID: "exact-tie", Rank: 5},
		{PairID: "pending", Rank: 6},
	}}
	worker.config.Reranker = reranker

	firstTrigger := SupplyChainMatchTriggerResult{Role: model.SupplyChainRoleBuyer, Candidates: []SupplyChainMatchTriggerCandidate{
		{PairID: "exact-tie", BuyerItemID: "buyer", BuyerRevision: 1, SellerItemID: "seller-tie", SellerRevision: 1, Publishable: true, Evaluation: &SupplyChainMatchEvaluation{BuyerItemID: "buyer", BuyerRevision: 1, SellerItemID: "seller-tie", SellerRevision: 1, RankingGroup: SupplyChainMatchRankingGroupExact}},
		{PairID: "exact-low", BuyerItemID: "buyer", BuyerRevision: 1, SellerItemID: "seller-low", SellerRevision: 1, Publishable: true, Evaluation: &SupplyChainMatchEvaluation{BuyerItemID: "buyer", BuyerRevision: 1, SellerItemID: "seller-low", SellerRevision: 1, RankingGroup: SupplyChainMatchRankingGroupExact}},
		{PairID: "exact-high", BuyerItemID: "buyer", BuyerRevision: 1, SellerItemID: "seller-high", SellerRevision: 1, Publishable: true, Evaluation: &SupplyChainMatchEvaluation{BuyerItemID: "buyer", BuyerRevision: 1, SellerItemID: "seller-high", SellerRevision: 1, RankingGroup: SupplyChainMatchRankingGroupExact}},
		{PairID: "exact-unknown", BuyerItemID: "buyer", BuyerRevision: 1, SellerItemID: "seller-unknown", SellerRevision: 1, Publishable: true, Evaluation: &SupplyChainMatchEvaluation{BuyerItemID: "buyer", BuyerRevision: 1, SellerItemID: "seller-unknown", SellerRevision: 1, RankingGroup: SupplyChainMatchRankingGroupExact}},
		{PairID: "partial-low", BuyerItemID: "buyer", BuyerRevision: 1, SellerItemID: "seller-partial", SellerRevision: 1, Publishable: true, Evaluation: &SupplyChainMatchEvaluation{BuyerItemID: "buyer", BuyerRevision: 1, SellerItemID: "seller-partial", SellerRevision: 1, RankingGroup: SupplyChainMatchRankingGroupPartial}},
		{PairID: "pending", BuyerItemID: "buyer", BuyerRevision: 1, SellerItemID: "seller-pending", SellerRevision: 1, Publishable: true, Evaluation: &SupplyChainMatchEvaluation{BuyerItemID: "buyer", BuyerRevision: 1, SellerItemID: "seller-pending", SellerRevision: 1, RankingGroup: SupplyChainMatchRankingGroupPendingConfirmation}},
	}}
	secondTrigger := SupplyChainMatchTriggerResult{Role: model.SupplyChainRoleBuyer, Candidates: []SupplyChainMatchTriggerCandidate{
		{PairID: "exact-high", BuyerItemID: "buyer", BuyerRevision: 1, SellerItemID: "seller-high", SellerRevision: 1, Publishable: true, Evaluation: &SupplyChainMatchEvaluation{BuyerItemID: "buyer", BuyerRevision: 1, SellerItemID: "seller-high", SellerRevision: 1, RankingGroup: SupplyChainMatchRankingGroupExact}},
		{PairID: "exact-unknown", BuyerItemID: "buyer", BuyerRevision: 1, SellerItemID: "seller-unknown", SellerRevision: 1, Publishable: true, Evaluation: &SupplyChainMatchEvaluation{BuyerItemID: "buyer", BuyerRevision: 1, SellerItemID: "seller-unknown", SellerRevision: 1, RankingGroup: SupplyChainMatchRankingGroupExact}},
	}}
	ordered, failure := worker.rerankPairs(context.Background(), 701, "task-1", pairs, []SupplyChainMatchTriggerResult{firstTrigger, secondTrigger})
	if failure != "" {
		t.Fatalf("valid reranker result must be accepted, got failure %q", failure)
	}
	got := make([]string, len(ordered))
	for index, pair := range ordered {
		got[index] = pair.PairID
	}
	want := []string{"exact-low", "exact-tie", "exact-high", "exact-unknown", "partial-low", "pending"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("reranker must preserve fit and comparable-price priority, got %v want %v", got, want)
	}
}

func TestSupplyChainMatchWorkerRerankerRejectsInvalidQualification(t *testing.T) {
	worker := NewSupplyChainMatchWorker(SupplyChainMatchWorkerConfig{})
	pairs := []SupplyChainMatchPairResult{{
		PairID: "pair-1", FitClass: "exact", BuyerItemID: "buyer", BuyerRevision: 1, SellerItemID: "seller-1", SellerRevision: 1,
		QualificationJSON: `{"buyerItemId":"buyer","buyerRevision":1,"sellerItemId":"another-seller","sellerRevision":1,"rankingGroup":"exact","price":{"comparable":true,"sellerMinPrice":"5000"}}`,
	}}
	reranker := &supplyChainWorkerRerankerStub{orders: []SupplyChainMatchRerankOrder{{PairID: "pair-1", Rank: 1}}}
	worker.config.Reranker = reranker

	trigger := SupplyChainMatchTriggerResult{Candidates: []SupplyChainMatchTriggerCandidate{{
		PairID: "pair-1", BuyerItemID: "buyer", BuyerRevision: 1, SellerItemID: "seller-1", SellerRevision: 1,
		Publishable: true, Evaluation: &SupplyChainMatchEvaluation{RankingGroup: SupplyChainMatchRankingGroupExact},
	}}}
	ordered, failure := worker.rerankPairs(context.Background(), 701, "task-1", pairs, []SupplyChainMatchTriggerResult{trigger})
	if failure != SupplyChainMatchWorkerFailureRerankInvalid || ordered != nil {
		t.Fatalf("qualification for a different pair must fail closed, got ordered=%v failure=%q", ordered, failure)
	}
}

func TestSupplyChainMatchWorkerRerankerOrdersSellerTriggerWithinBudgetFirst(t *testing.T) {
	worker := NewSupplyChainMatchWorker(SupplyChainMatchWorkerConfig{})
	pairs := []SupplyChainMatchPairResult{
		{PairID: "over-budget", FitClass: "exact", BuyerItemID: "buyer-a", BuyerRevision: 1, SellerItemID: "seller-a", SellerRevision: 1, QualificationJSON: `{"buyerItemId":"buyer-a","buyerRevision":1,"sellerItemId":"seller-a","sellerRevision":1,"rankingGroup":"exact","price":{"comparable":true,"withinBudget":false,"budgetMax":"5000","sellerMinPrice":"7000"}}`},
		{PairID: "within-budget", FitClass: "exact", BuyerItemID: "buyer-b", BuyerRevision: 1, SellerItemID: "seller-b", SellerRevision: 1, QualificationJSON: `{"buyerItemId":"buyer-b","buyerRevision":1,"sellerItemId":"seller-b","sellerRevision":1,"rankingGroup":"exact","price":{"comparable":true,"withinBudget":true,"budgetMax":"9000","sellerMinPrice":"8000"}}`},
	}
	worker.config.Reranker = &supplyChainWorkerRerankerStub{orders: []SupplyChainMatchRerankOrder{{PairID: "over-budget", Rank: 1}, {PairID: "within-budget", Rank: 2}}}
	trigger := SupplyChainMatchTriggerResult{Role: model.SupplyChainRoleSeller, Candidates: []SupplyChainMatchTriggerCandidate{
		{PairID: "over-budget", BuyerItemID: "buyer-a", BuyerRevision: 1, SellerItemID: "seller-a", SellerRevision: 1, Publishable: true, Evaluation: &SupplyChainMatchEvaluation{BuyerItemID: "buyer-a", BuyerRevision: 1, SellerItemID: "seller-a", SellerRevision: 1, RankingGroup: SupplyChainMatchRankingGroupExact, Price: SupplyChainMatchPriceEvaluation{Comparable: true, WithinBudget: supplyChainMatchWorkerTestBoolPointer(false), BudgetMax: "5000", SellerMinPrice: "7000"}}},
		{PairID: "within-budget", BuyerItemID: "buyer-b", BuyerRevision: 1, SellerItemID: "seller-b", SellerRevision: 1, Publishable: true, Evaluation: &SupplyChainMatchEvaluation{BuyerItemID: "buyer-b", BuyerRevision: 1, SellerItemID: "seller-b", SellerRevision: 1, RankingGroup: SupplyChainMatchRankingGroupExact, Price: SupplyChainMatchPriceEvaluation{Comparable: true, WithinBudget: supplyChainMatchWorkerTestBoolPointer(true), BudgetMax: "9000", SellerMinPrice: "8000"}}},
	}}
	ordered, failure := worker.rerankPairs(context.Background(), 701, "task-1", pairs, []SupplyChainMatchTriggerResult{trigger})
	if failure != "" || len(ordered) != 2 || ordered[0].PairID != "within-budget" || ordered[1].PairID != "over-budget" {
		t.Fatalf("seller-trigger ranking must place within-budget matches first, got ordered=%v failure=%q", ordered, failure)
	}
}

func TestSupplyChainMatchWorkerRerankerKeepsUnknownBudgetBetweenKnownOutcomes(t *testing.T) {
	worker := NewSupplyChainMatchWorker(SupplyChainMatchWorkerConfig{})
	pairs := []SupplyChainMatchPairResult{
		{PairID: "over-budget", FitClass: "exact", BuyerItemID: "buyer-over", BuyerRevision: 1, SellerItemID: "seller", SellerRevision: 1, QualificationJSON: `{"buyerItemId":"buyer-over","buyerRevision":1,"sellerItemId":"seller","sellerRevision":1,"rankingGroup":"exact","price":{"comparable":true,"withinBudget":false,"budgetMax":"10000"}}`},
		{PairID: "unknown-budget", FitClass: "exact", BuyerItemID: "buyer-unknown", BuyerRevision: 1, SellerItemID: "seller", SellerRevision: 1, QualificationJSON: `{"buyerItemId":"buyer-unknown","buyerRevision":1,"sellerItemId":"seller","sellerRevision":1,"rankingGroup":"exact","price":{"comparable":true,"budgetMax":"8000"}}`},
		{PairID: "within-budget", FitClass: "exact", BuyerItemID: "buyer-within", BuyerRevision: 1, SellerItemID: "seller", SellerRevision: 1, QualificationJSON: `{"buyerItemId":"buyer-within","buyerRevision":1,"sellerItemId":"seller","sellerRevision":1,"rankingGroup":"exact","price":{"comparable":true,"withinBudget":true,"budgetMax":"6000"}}`},
	}
	worker.config.Reranker = &supplyChainWorkerRerankerStub{orders: []SupplyChainMatchRerankOrder{{PairID: "over-budget", Rank: 1}, {PairID: "unknown-budget", Rank: 2}, {PairID: "within-budget", Rank: 3}}}
	trigger := SupplyChainMatchTriggerResult{Role: model.SupplyChainRoleSeller, Candidates: []SupplyChainMatchTriggerCandidate{
		{PairID: "over-budget", BuyerItemID: "buyer-over", BuyerRevision: 1, SellerItemID: "seller", SellerRevision: 1, Publishable: true, Evaluation: &SupplyChainMatchEvaluation{BuyerItemID: "buyer-over", BuyerRevision: 1, SellerItemID: "seller", SellerRevision: 1, RankingGroup: SupplyChainMatchRankingGroupExact, Price: SupplyChainMatchPriceEvaluation{Comparable: true, WithinBudget: supplyChainMatchWorkerTestBoolPointer(false), BudgetMax: "10000"}}},
		{PairID: "unknown-budget", BuyerItemID: "buyer-unknown", BuyerRevision: 1, SellerItemID: "seller", SellerRevision: 1, Publishable: true, Evaluation: &SupplyChainMatchEvaluation{BuyerItemID: "buyer-unknown", BuyerRevision: 1, SellerItemID: "seller", SellerRevision: 1, RankingGroup: SupplyChainMatchRankingGroupExact, Price: SupplyChainMatchPriceEvaluation{Comparable: true, BudgetMax: "8000"}}},
		{PairID: "within-budget", BuyerItemID: "buyer-within", BuyerRevision: 1, SellerItemID: "seller", SellerRevision: 1, Publishable: true, Evaluation: &SupplyChainMatchEvaluation{BuyerItemID: "buyer-within", BuyerRevision: 1, SellerItemID: "seller", SellerRevision: 1, RankingGroup: SupplyChainMatchRankingGroupExact, Price: SupplyChainMatchPriceEvaluation{Comparable: true, WithinBudget: supplyChainMatchWorkerTestBoolPointer(true), BudgetMax: "6000"}}},
	}}
	ordered, failure := worker.rerankPairs(context.Background(), 701, "task-1", pairs, []SupplyChainMatchTriggerResult{trigger})
	if failure != "" || len(ordered) != 3 || ordered[0].PairID != "within-budget" || ordered[1].PairID != "unknown-budget" || ordered[2].PairID != "over-budget" {
		t.Fatalf("known budget fit, unknown and over-budget outcomes must remain ordered distinctly, got ordered=%v failure=%q", ordered, failure)
	}
}

func TestSupplyChainMatchWorkerRerankerPricesAcrossTriggersBeforeTriggerOrder(t *testing.T) {
	worker := NewSupplyChainMatchWorker(SupplyChainMatchWorkerConfig{})
	pairs := []SupplyChainMatchPairResult{
		{PairID: "expensive-first-trigger", FitClass: "exact", BuyerItemID: "buyer-a", BuyerRevision: 1, SellerItemID: "seller-a", SellerRevision: 1, QualificationJSON: `{"buyerItemId":"buyer-a","buyerRevision":1,"sellerItemId":"seller-a","sellerRevision":1,"rankingGroup":"exact","price":{"comparable":true,"sellerMinPrice":"9000"}}`},
		{PairID: "lower-price-second-trigger", FitClass: "exact", BuyerItemID: "buyer-b", BuyerRevision: 1, SellerItemID: "seller-b", SellerRevision: 1, QualificationJSON: `{"buyerItemId":"buyer-b","buyerRevision":1,"sellerItemId":"seller-b","sellerRevision":1,"rankingGroup":"exact","price":{"comparable":true,"sellerMinPrice":"5000"}}`},
	}
	worker.config.Reranker = &supplyChainWorkerRerankerStub{orders: []SupplyChainMatchRerankOrder{{PairID: "expensive-first-trigger", Rank: 1}, {PairID: "lower-price-second-trigger", Rank: 2}}}
	triggers := []SupplyChainMatchTriggerResult{
		{Role: model.SupplyChainRoleBuyer, Candidates: []SupplyChainMatchTriggerCandidate{{PairID: "expensive-first-trigger", BuyerItemID: "buyer-a", BuyerRevision: 1, SellerItemID: "seller-a", SellerRevision: 1, Publishable: true, Evaluation: &SupplyChainMatchEvaluation{BuyerItemID: "buyer-a", BuyerRevision: 1, SellerItemID: "seller-a", SellerRevision: 1, RankingGroup: SupplyChainMatchRankingGroupExact}}}},
		{Role: model.SupplyChainRoleBuyer, Candidates: []SupplyChainMatchTriggerCandidate{{PairID: "lower-price-second-trigger", BuyerItemID: "buyer-b", BuyerRevision: 1, SellerItemID: "seller-b", SellerRevision: 1, Publishable: true, Evaluation: &SupplyChainMatchEvaluation{BuyerItemID: "buyer-b", BuyerRevision: 1, SellerItemID: "seller-b", SellerRevision: 1, RankingGroup: SupplyChainMatchRankingGroupExact}}}},
	}
	ordered, failure := worker.rerankPairs(context.Background(), 701, "task-1", pairs, triggers)
	if failure != "" || len(ordered) != 2 || ordered[0].PairID != "lower-price-second-trigger" || ordered[1].PairID != "expensive-first-trigger" {
		t.Fatalf("comparable price priority must span buyer triggers, got ordered=%v failure=%q", ordered, failure)
	}
}

func supplyChainMatchWorkerTestBoolPointer(value bool) *bool {
	return &value
}

func TestSupplyChainMatchWorkerRerankerDoesNotCompareDifferentPriceUnitsAcrossTriggers(t *testing.T) {
	worker := NewSupplyChainMatchWorker(SupplyChainMatchWorkerConfig{})
	pairs := []SupplyChainMatchPairResult{
		{PairID: "hourly-price", FitClass: "exact", BuyerItemID: "buyer-hourly", BuyerRevision: 1, SellerItemID: "seller-hourly", SellerRevision: 1, QualificationJSON: `{"buyerItemId":"buyer-hourly","buyerRevision":1,"sellerItemId":"seller-hourly","sellerRevision":1,"rankingGroup":"exact","price":{"comparable":true,"currency":"CNY","unit":"hour","billingBasis":"hourly","sellerMinPrice":"1000"}}`},
		{PairID: "project-price", FitClass: "exact", BuyerItemID: "buyer-project", BuyerRevision: 1, SellerItemID: "seller-project", SellerRevision: 1, QualificationJSON: `{"buyerItemId":"buyer-project","buyerRevision":1,"sellerItemId":"seller-project","sellerRevision":1,"rankingGroup":"exact","price":{"comparable":true,"currency":"CNY","unit":"project","billingBasis":"project","sellerMinPrice":"9000"}}`},
	}
	worker.config.Reranker = &supplyChainWorkerRerankerStub{orders: []SupplyChainMatchRerankOrder{{PairID: "project-price", Rank: 1}, {PairID: "hourly-price", Rank: 2}}}
	triggers := []SupplyChainMatchTriggerResult{
		{Role: model.SupplyChainRoleBuyer, Candidates: []SupplyChainMatchTriggerCandidate{{PairID: "project-price", BuyerItemID: "buyer-project", BuyerRevision: 1, SellerItemID: "seller-project", SellerRevision: 1, Publishable: true, Evaluation: &SupplyChainMatchEvaluation{BuyerItemID: "buyer-project", BuyerRevision: 1, SellerItemID: "seller-project", SellerRevision: 1, RankingGroup: SupplyChainMatchRankingGroupExact}}}},
		{Role: model.SupplyChainRoleBuyer, Candidates: []SupplyChainMatchTriggerCandidate{{PairID: "hourly-price", BuyerItemID: "buyer-hourly", BuyerRevision: 1, SellerItemID: "seller-hourly", SellerRevision: 1, Publishable: true, Evaluation: &SupplyChainMatchEvaluation{BuyerItemID: "buyer-hourly", BuyerRevision: 1, SellerItemID: "seller-hourly", SellerRevision: 1, RankingGroup: SupplyChainMatchRankingGroupExact}}}},
	}
	ordered, failure := worker.rerankPairs(context.Background(), 701, "task-1", pairs, triggers)
	if failure != "" || len(ordered) != 2 || ordered[0].PairID != "project-price" || ordered[1].PairID != "hourly-price" {
		t.Fatalf("different price units must retain deterministic trigger order, got ordered=%v failure=%q", ordered, failure)
	}
}

func TestSupplyChainMatchWorkerRerankerKeepsPriceDimensionOrderTransitive(t *testing.T) {
	worker := NewSupplyChainMatchWorker(SupplyChainMatchWorkerConfig{})
	pairs := []SupplyChainMatchPairResult{
		{PairID: "project-expensive", FitClass: "exact", BuyerItemID: "buyer-a", BuyerRevision: 1, SellerItemID: "seller-a", SellerRevision: 1, QualificationJSON: `{"buyerItemId":"buyer-a","buyerRevision":1,"sellerItemId":"seller-a","sellerRevision":1,"rankingGroup":"exact","price":{"comparable":true,"currency":"CNY","unit":"project","billingBasis":"project","sellerMinPrice":"9000"}}`},
		{PairID: "hourly", FitClass: "exact", BuyerItemID: "buyer-b", BuyerRevision: 1, SellerItemID: "seller-b", SellerRevision: 1, QualificationJSON: `{"buyerItemId":"buyer-b","buyerRevision":1,"sellerItemId":"seller-b","sellerRevision":1,"rankingGroup":"exact","price":{"comparable":true,"currency":"CNY","unit":"hour","billingBasis":"hourly","sellerMinPrice":"1000"}}`},
		{PairID: "project-cheap", FitClass: "exact", BuyerItemID: "buyer-c", BuyerRevision: 1, SellerItemID: "seller-c", SellerRevision: 1, QualificationJSON: `{"buyerItemId":"buyer-c","buyerRevision":1,"sellerItemId":"seller-c","sellerRevision":1,"rankingGroup":"exact","price":{"comparable":true,"currency":"CNY","unit":"project","billingBasis":"project","sellerMinPrice":"5000"}}`},
	}
	worker.config.Reranker = &supplyChainWorkerRerankerStub{orders: []SupplyChainMatchRerankOrder{
		{PairID: "hourly", Rank: 1},
		{PairID: "project-expensive", Rank: 2},
		{PairID: "project-cheap", Rank: 3},
	}}
	triggers := []SupplyChainMatchTriggerResult{
		{Role: model.SupplyChainRoleBuyer, Candidates: []SupplyChainMatchTriggerCandidate{
			{PairID: "project-expensive", BuyerItemID: "buyer-a", BuyerRevision: 1, SellerItemID: "seller-a", SellerRevision: 1, Publishable: true, Evaluation: &SupplyChainMatchEvaluation{BuyerItemID: "buyer-a", BuyerRevision: 1, SellerItemID: "seller-a", SellerRevision: 1, RankingGroup: SupplyChainMatchRankingGroupExact}},
		}},
		{Role: model.SupplyChainRoleBuyer, Candidates: []SupplyChainMatchTriggerCandidate{
			{PairID: "hourly", BuyerItemID: "buyer-b", BuyerRevision: 1, SellerItemID: "seller-b", SellerRevision: 1, Publishable: true, Evaluation: &SupplyChainMatchEvaluation{BuyerItemID: "buyer-b", BuyerRevision: 1, SellerItemID: "seller-b", SellerRevision: 1, RankingGroup: SupplyChainMatchRankingGroupExact}},
			{PairID: "project-cheap", BuyerItemID: "buyer-c", BuyerRevision: 1, SellerItemID: "seller-c", SellerRevision: 1, Publishable: true, Evaluation: &SupplyChainMatchEvaluation{BuyerItemID: "buyer-c", BuyerRevision: 1, SellerItemID: "seller-c", SellerRevision: 1, RankingGroup: SupplyChainMatchRankingGroupExact}},
		}},
	}
	ordered, failure := worker.rerankPairs(context.Background(), 701, "task-1", pairs, triggers)
	if failure != "" || len(ordered) != 3 || ordered[0].PairID != "project-cheap" || ordered[1].PairID != "project-expensive" || ordered[2].PairID != "hourly" {
		t.Fatalf("same-dimension price order and first-seen dimension order must be transitive, got ordered=%v failure=%q", ordered, failure)
	}
}

func TestSupplyChainMatchWorkerRerankerRejectsTriggerIdentityMismatch(t *testing.T) {
	worker := NewSupplyChainMatchWorker(SupplyChainMatchWorkerConfig{})
	pairs := []SupplyChainMatchPairResult{{
		PairID: "pair-1", FitClass: "exact", BuyerItemID: "buyer", BuyerRevision: 1, SellerItemID: "seller-1", SellerRevision: 1,
		QualificationJSON: `{"buyerItemId":"buyer","buyerRevision":1,"sellerItemId":"seller-1","sellerRevision":1,"rankingGroup":"exact"}`,
	}}
	reranker := &supplyChainWorkerRerankerStub{orders: []SupplyChainMatchRerankOrder{{PairID: "pair-1", Rank: 1}}}
	worker.config.Reranker = reranker
	trigger := SupplyChainMatchTriggerResult{Candidates: []SupplyChainMatchTriggerCandidate{{
		PairID: "pair-1", BuyerItemID: "buyer", BuyerRevision: 1, SellerItemID: "different-seller", SellerRevision: 1,
		Publishable: true, Evaluation: &SupplyChainMatchEvaluation{RankingGroup: SupplyChainMatchRankingGroupExact},
	}}}
	ordered, failure := worker.rerankPairs(context.Background(), 701, "task-1", pairs, []SupplyChainMatchTriggerResult{trigger})
	if failure != SupplyChainMatchWorkerFailureRerankInvalid || ordered != nil {
		t.Fatalf("trigger with a different pair identity must fail closed, got ordered=%v failure=%q", ordered, failure)
	}
}

type supplyChainWorkerRecallSelfStub struct {
	candidate repository.SupplyChainMatchRunRecallCandidate
}

func (stub *supplyChainWorkerRecallSelfStub) RecallSupplyChainMatchCandidates(_ context.Context, request repository.SupplyChainMatchRunRecallRequest) (repository.SupplyChainMatchRunRecallPage, error) {
	return repository.SupplyChainMatchRunRecallPage{Candidates: []repository.SupplyChainMatchRunRecallCandidate{{
		TenantID: request.TenantID, ItemID: request.TriggerItemID, Role: request.TargetRole,
		CustomerID: stub.candidate.CustomerID, SourceAccountID: stub.candidate.SourceAccountID, Revision: stub.candidate.Revision,
	}}}, nil
}

type supplyChainRuntimeFixture struct {
	t               *testing.T
	db              *gorm.DB
	ctx             context.Context
	tenantID        uint
	now             time.Time
	admin           model.SystemUser
	employee        model.SystemUser
	buyerAccount    model.ChannelAccount
	sellerAccount   model.ChannelAccount
	buyerAccountID  string
	sellerAccountID string
	group           model.SupplyChainAccountNotificationGroup
	scope           model.SupplyChainMatchScopeAuthorization
	agent           model.SupplyChainAgent
	buyerCustomer   model.Customer
	sellerCustomer  model.Customer
	buyerHub        model.MessageHub
	sellerHub       model.MessageHub
	buyerItem       model.SupplyChainItem
	buyerRevision   model.SupplyChainItemRevision
	buyerEvidence   model.SupplyChainItemEvidence
	sellerItem      model.SupplyChainItem
	sellerRevision  model.SupplyChainItemRevision
	sellerEvidence  model.SupplyChainItemEvidence
	task            model.SupplyChainTask
}

func newSupplyChainRuntimeFixture(t *testing.T) *supplyChainRuntimeFixture {
	t.Helper()
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(previousMode)
	})
	database := testutil.NewTestDB(t,
		&model.SystemUser{},
		&model.EmployeeNotifyPreference{},
		&model.BusinessAccountAuthorization{},
		&model.ChannelAccountAuthorization{},
		&model.ChannelGroup{},
		&model.ChannelAccount{},
		&model.Customer{},
		&model.CustomerTag{},
		&model.CustomerTagAssignment{},
		&model.MessageHub{},
		&model.SupplyChainAgent{},
		&model.SupplyChainAccountBinding{},
		&model.SupplyChainMatchScopeAuthorization{},
		&model.SupplyChainMatchScopeAuditEvent{},
		&model.SupplyChainItem{},
		&model.SupplyChainItemRevision{},
		&model.SupplyChainItemEvidence{},
		&model.SupplyChainTask{},
		&model.SupplyChainTaskItem{},
		&model.SupplyChainMatchTaskState{},
		&model.SupplyChainMatchItemTrigger{},
		&model.SupplyChainMatchPair{},
		&model.SupplyChainRecommendationContribution{},
		&model.SupplyChainNotificationEvent{},
		&model.SupplyChainNotificationTemplateRevision{},
		&model.SupplyChainNotificationTemplateState{},
		&model.SupplyChainNotificationTemplateRelease{},
		&model.SupplyChainNotificationRecipient{},
		&model.SupplyChainOutboxDelivery{},
		&model.SupplyChainOutboxDeliveryHistory{},
		&model.SupplyChainOutboxDeliveryPart{},
		&model.SupplyChainEmployeeAction{},
		&model.SupplyChainTraceEvent{},
		&model.SupplyChainConfigAudit{},
		&model.SupplyChainAccountNotificationGroup{},
		&model.SupplyChainAccountGroupAssignment{},
		&model.SupplyChainAccountGroupSnapshot{},
		&model.SupplyChainAccountGroupAudit{},
	)
	if err := migrations.NewSupplyChainMigration(database).Up(tenant.WithTenantID(context.Background(), 701)); err != nil {
		t.Fatal(err)
	}
	if err := migrations.NewSupplyChainAccountGroupsMigration(database).Up(tenant.WithTenantID(context.Background(), 701)); err != nil {
		t.Fatal(err)
	}
	if err := migrations.NewSupplyChainMatchItemTriggersMigration(database).Up(tenant.WithTenantID(context.Background(), 701)); err != nil {
		t.Fatal(err)
	}
	if err := migrations.NewSupplyChainOutboxDeliveryPartsMigration(database).Up(tenant.WithTenantID(context.Background(), 701)); err != nil {
		t.Fatal(err)
	}
	fixture := &supplyChainRuntimeFixture{
		t: t, db: database, tenantID: 701,
		now: time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC),
	}
	fixture.ctx = tenant.WithTenantID(context.Background(), fixture.tenantID)
	fixture.seed()
	return fixture
}

func (fixture *supplyChainRuntimeFixture) create(value any) {
	fixture.t.Helper()
	if err := fixture.db.WithContext(fixture.ctx).Create(value).Error; err != nil {
		fixture.t.Fatalf("create fixture row %T: %v", value, err)
	}
}

func (fixture *supplyChainRuntimeFixture) seed() {
	fixture.t.Helper()
	fixture.admin = model.SystemUser{TenantID: fixture.tenantID, Username: "worker-admin", Password: "test-password", Role: model.SystemUserRoleAdmin, Status: 1, Enabled: true, NotifyIdentities: model.JSONMap{"wecom": "worker-admin-wecom"}}
	fixture.employee = model.SystemUser{TenantID: fixture.tenantID, Username: "worker-employee", Password: "test-password", Role: model.SystemUserRoleUser, Status: 1, Enabled: true, NotifyIdentities: model.JSONMap{"wecom": "worker-employee-wecom", "feishu": "worker-employee-feishu"}}
	fixture.create(&fixture.admin)
	fixture.create(&fixture.employee)
	fixture.create(&model.ChannelGroup{
		TenantID: fixture.tenantID, Code: "wecom", Name: "企业微信", Enabled: true,
		Direction: "both", OutboundPath: "direct_api", MineMode: "direct",
		Transports: model.JSONStrings{"http"}, Capabilities: model.JSONMap{"webhook": true},
	})
	fixture.buyerAccount = model.ChannelAccount{TenantID: fixture.tenantID, GroupCode: "wecom", Name: "买方账号", Type: "dm", Status: 1, IdentifyCode: "worker-buyer-account", DataScope: "{}", OwnerUserIDs: model.JSONStrings{fmt.Sprintf("%d", fixture.employee.ID)}}
	fixture.sellerAccount = model.ChannelAccount{TenantID: fixture.tenantID, GroupCode: "wecom", Name: "卖方账号", Type: "dm", Status: 1, IdentifyCode: "worker-seller-account", DataScope: "{}", OwnerUserIDs: model.JSONStrings{fmt.Sprintf("%d", fixture.employee.ID)}}
	fixture.create(&fixture.buyerAccount)
	fixture.create(&fixture.sellerAccount)
	fixture.buyerAccountID = fmt.Sprintf("%d", fixture.buyerAccount.ID)
	fixture.sellerAccountID = fmt.Sprintf("%d", fixture.sellerAccount.ID)
	fixture.create(&model.BusinessAccountAuthorization{TenantID: fixture.tenantID, UserID: fixture.admin.ID, GroupCode: "wecom", AccountID: fixture.buyerAccountID, Scope: "read"})
	fixture.create(&model.BusinessAccountAuthorization{TenantID: fixture.tenantID, UserID: fixture.admin.ID, GroupCode: "wecom", AccountID: fixture.sellerAccountID, Scope: "read"})
	fixture.agent = model.SupplyChainAgent{TenantID: fixture.tenantID, Name: "worker-agent", Status: model.SupplyChainStatusActive, Version: 1}
	fixture.create(&fixture.agent)
	fixture.group = model.SupplyChainAccountNotificationGroup{TenantID: fixture.tenantID, GroupID: repository.SupplyChainAgentAutoGroupID(fixture.tenantID, fixture.agent.ID), Version: 1, CreatedBy: fixture.admin.ID}
	fixture.create(&fixture.group)
	fixture.create(&model.SupplyChainAccountBinding{TenantID: fixture.tenantID, ChannelAccountID: fixture.buyerAccountID, AgentID: fixture.agent.ID, AccountGroupID: fixture.group.GroupID, AccountGroupVersion: fixture.group.Version, Enabled: true, Version: 3})
	fixture.create(&model.SupplyChainAccountBinding{TenantID: fixture.tenantID, ChannelAccountID: fixture.sellerAccountID, AgentID: fixture.agent.ID, AccountGroupID: fixture.group.GroupID, AccountGroupVersion: fixture.group.Version, Enabled: true, Version: 4})
	fixture.create(&model.SupplyChainAccountGroupAssignment{TenantID: fixture.tenantID, ChannelAccountID: fixture.buyerAccountID, GroupID: fixture.group.GroupID, GroupVersion: fixture.group.Version})
	fixture.create(&model.SupplyChainAccountGroupAssignment{TenantID: fixture.tenantID, ChannelAccountID: fixture.sellerAccountID, GroupID: fixture.group.GroupID, GroupVersion: fixture.group.Version})
	fixture.create(&model.SupplyChainAccountGroupSnapshot{TenantID: fixture.tenantID, ChannelAccountID: fixture.buyerAccountID, GroupID: fixture.group.GroupID, GroupVersion: fixture.group.Version, EmployeeUserID: fixture.employee.ID, ChannelIdentity: model.SystemUserNotifyIdentity(&fixture.employee, model.LeadNotifyChannelWeCom), IdentitySource: "wecom"})
	fixture.create(&model.SupplyChainAccountGroupSnapshot{TenantID: fixture.tenantID, ChannelAccountID: fixture.sellerAccountID, GroupID: fixture.group.GroupID, GroupVersion: fixture.group.Version, EmployeeUserID: fixture.employee.ID, ChannelIdentity: model.SystemUserNotifyIdentity(&fixture.employee, model.LeadNotifyChannelWeCom), IdentitySource: "wecom"})
	effective := fixture.now.Add(-time.Hour)
	expires := fixture.now.Add(time.Hour)
	fixture.scope = model.SupplyChainMatchScopeAuthorization{
		ID: "worker-scope", TenantID: fixture.tenantID, AgentID: fixture.agent.ID, GrantedByUserID: fixture.admin.ID,
		GrantedToGroupID: fixture.group.GroupID, GroupVersion: fixture.group.Version,
		ExplicitAccountIDsJSON: "[]",
		AccountIDsJSON:         fmt.Sprintf(`["%s","%s"]`, fixture.buyerAccountID, fixture.sellerAccountID),
		Version:                1, Status: model.SupplyChainStatusActive, EffectiveAt: &effective, ExpiresAt: &expires,
	}
	fixture.create(&fixture.scope)
	fixture.seedTemplate()
	fixture.buyerCustomer = model.Customer{
		TenantID: fixture.tenantID, ID: "worker-buyer-customer", Name: "买方客户",
		UnifiedID:       leadMiningUnifiedIDFor("wechat", fixture.buyerAccountID, "worker-buyer-sender"),
		SourceAccountID: fixture.buyerAccountID, SourceChannel: "wechat",
		SourceConversationID: "worker-buyer-conv", SourceMessageID: "worker-buyer-msg", Industry: "美业",
	}
	fixture.sellerCustomer = model.Customer{
		TenantID: fixture.tenantID, ID: "worker-seller-customer", Name: "卖方客户",
		UnifiedID:       leadMiningUnifiedIDFor("wechat", fixture.sellerAccountID, "worker-seller-sender"),
		SourceAccountID: fixture.sellerAccountID, SourceChannel: "wechat",
		SourceConversationID: "worker-seller-conv", SourceMessageID: "worker-seller-msg", Industry: "美业",
	}
	fixture.create(&fixture.buyerCustomer)
	fixture.create(&fixture.sellerCustomer)
	occurred := fixture.now
	fixture.buyerHub = model.MessageHub{
		TenantID: fixture.tenantID, GroupCode: "wechat", AccountID: fixture.buyerAccountID,
		ConversationID: "worker-buyer-conv", MsgID: "worker-buyer-msg",
		Direction: "inbound", Status: "received", MsgType: "text",
		SenderID: "worker-buyer-sender", SenderName: "买方客户", Content: "需要上海美业抖音信息流投放",
		Visibility: "private", SentAt: fixture.now, OccurredAt: &occurred, TraceID: "worker-buyer-trace",
	}
	fixture.sellerHub = model.MessageHub{
		TenantID: fixture.tenantID, GroupCode: "wechat", AccountID: fixture.sellerAccountID,
		ConversationID: "worker-seller-conv", MsgID: "worker-seller-msg",
		Direction: "inbound", Status: "received", MsgType: "text",
		SenderID: "worker-seller-sender", SenderName: "卖方客户", Content: "承接上海美业抖音信息流投放",
		Visibility: "private", SentAt: fixture.now, OccurredAt: &occurred, TraceID: "worker-seller-trace",
	}
	fixture.create(&fixture.buyerHub)
	fixture.create(&fixture.sellerHub)
	fixture.buyerItem = model.SupplyChainItem{ID: "worker-buyer-item", TenantID: fixture.tenantID, CustomerID: fixture.buyerCustomer.ID, Role: model.SupplyChainRoleBuyer, SourceAccountID: fixture.buyerAccountID, PrincipalType: "self", Status: model.SupplyChainStatusActive, CurrentRevision: 1}
	fixture.sellerItem = model.SupplyChainItem{ID: "worker-seller-item", TenantID: fixture.tenantID, CustomerID: fixture.sellerCustomer.ID, Role: model.SupplyChainRoleSeller, SourceAccountID: fixture.sellerAccountID, PrincipalType: "self", Status: model.SupplyChainStatusActive, CurrentRevision: 1}
	fixture.create(&fixture.buyerItem)
	fixture.create(&fixture.sellerItem)
	fixture.buyerRevision = model.SupplyChainItemRevision{
		TenantID: fixture.tenantID, ItemID: fixture.buyerItem.ID, Revision: 1,
		Title: "抖音信息流投放", ProductServiceType: "抖音信息流投放", Description: "上海美业抖音信息流投放需求",
		SpecificationsJSON: `{}`, QuantityDeliveryJSON: `{"min_quantity":"1","max_quantity":"1"}`,
		LocationRemoteJSON: `{"location":"上海","delivery_mode":"onsite_required"}`,
		PriceJSON:          `{"status":"quoted","min_amount":"6000","max_amount":"8000","currency":"CNY","unit":"项目","billing_basis":"服务费"}`,
		TimeWindowJSON:     `{"start":"2026-12-20T00:00:00Z","end":"2026-12-28T00:00:00Z"}`,
		ConstraintsJSON:    `{}`,
	}
	fixture.sellerRevision = model.SupplyChainItemRevision{
		TenantID: fixture.tenantID, ItemID: fixture.sellerItem.ID, Revision: 1,
		Title: "抖音信息流投放承接", ProductServiceType: "抖音信息流投放", Description: "承接上海美业抖音信息流投放",
		SpecificationsJSON: `{}`, QuantityDeliveryJSON: `{"min_quantity":"1","max_quantity":"1"}`,
		LocationRemoteJSON: `{"location":"上海","delivery_mode":"onsite_only"}`,
		PriceJSON:          `{"status":"quoted","min_amount":"7000","max_amount":"7000","currency":"CNY","unit":"项目","billing_basis":"服务费"}`,
		TimeWindowJSON:     `{"start":"2026-12-20T00:00:00Z","end":"2026-12-27T00:00:00Z"}`,
		ConstraintsJSON:    `{}`,
	}
	fixture.create(&fixture.buyerRevision)
	fixture.create(&fixture.sellerRevision)
	fixture.buyerEvidence = model.SupplyChainItemEvidence{
		ID: "worker-buyer-evidence", TenantID: fixture.tenantID, ItemID: fixture.buyerItem.ID, ItemRevision: 1,
		SourceType: "system_message", ChannelAccountID: fixture.buyerAccountID, ConversationID: fixture.buyerHub.ConversationID,
		SystemMessageID: uint64(fixture.buyerHub.ID), ExternalEventID: fmt.Sprintf("hub:%d", fixture.buyerHub.ID),
		AuthorID: fixture.buyerHub.SenderID, SupportedField: "title", QuoteReference: "需要上海美业抖音信息流投放",
		ContentHash: "worker-buyer-evidence-hash", OccurredAt: fixture.now,
	}
	fixture.sellerEvidence = model.SupplyChainItemEvidence{
		ID: "worker-seller-evidence", TenantID: fixture.tenantID, ItemID: fixture.sellerItem.ID, ItemRevision: 1,
		SourceType: "system_message", ChannelAccountID: fixture.sellerAccountID, ConversationID: fixture.sellerHub.ConversationID,
		SystemMessageID: uint64(fixture.sellerHub.ID), ExternalEventID: fmt.Sprintf("hub:%d", fixture.sellerHub.ID),
		AuthorID: fixture.sellerHub.SenderID, SupportedField: "price", QuoteReference: "承接上海美业抖音信息流投放",
		ContentHash: "worker-seller-evidence-hash", OccurredAt: fixture.now,
	}
	fixture.create(&fixture.buyerEvidence)
	fixture.create(&fixture.sellerEvidence)
	fixture.task = model.SupplyChainTask{
		ID: "worker-task", TenantID: fixture.tenantID, EventID: "worker-event", SystemMessageID: uint64(fixture.buyerHub.ID),
		ChannelAccountID: fixture.buyerAccountID, AgentID: fixture.agent.ID, ConfigurationVersion: 1,
		AuthorizationID: fixture.scope.ID, AuthorizationVersion: fixture.scope.Version,
		AccountGroupID: fixture.group.GroupID, AccountGroupVersion: fixture.group.Version,
		Status: model.SupplyChainStatusRunning,
	}
	fixture.create(&fixture.task)
	fixture.create(&model.SupplyChainTaskItem{TenantID: fixture.tenantID, TaskID: fixture.task.ID, Ordinal: 1, ItemID: fixture.buyerItem.ID})
}

func (fixture *supplyChainRuntimeFixture) seedTemplate() {
	fixture.t.Helper()
	variables := []SupplyChainNotificationVariableSchema{{
		Name: SupplyChainNotificationDispatchVariableDetailURL, Type: SupplyChainNotificationVariableTypeLink,
		Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 256,
	}}
	raw, err := json.Marshal(variables)
	if err != nil {
		fixture.t.Fatal(err)
	}
	fixture.create(&model.SupplyChainNotificationTemplateRevision{
		ID: "worker-template-wecom-1", TenantID: fixture.tenantID, TemplateKey: "wecom", Version: 1,
		Title: "有一条新的供需线索待处理", Body: "请登录 {{ detail_url }} 查看并处理。",
		VariableSchemaJSON: string(raw), SensitivityPolicy: "internal", Status: "active", CreatedBy: fixture.admin.ID,
	})
	fixture.create(&model.SupplyChainNotificationTemplateState{
		TenantID: fixture.tenantID, TemplateKey: "wecom", ActiveVersion: 1, Disabled: false, Version: 1, UpdatedBy: fixture.admin.ID,
	})
}

func newSupplyChainLegacyGroupRuntimeFixture(t *testing.T) *supplyChainRuntimeFixture {
	t.Helper()
	fixture := newSupplyChainRuntimeFixture(t)
	legacyGroupID := "worker-legacy-group"
	fixture.create(&model.SupplyChainAccountNotificationGroup{TenantID: fixture.tenantID, GroupID: legacyGroupID, Version: 1, CreatedBy: fixture.admin.ID})
	if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainAccountBinding{}).
		Where("tenant_id = ?", fixture.tenantID).
		Updates(map[string]any{"account_group_id": legacyGroupID, "account_group_version": 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainAccountGroupAssignment{}).
		Where("tenant_id = ?", fixture.tenantID).
		Updates(map[string]any{"group_id": legacyGroupID, "group_version": 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainAccountGroupSnapshot{}).
		Where("tenant_id = ?", fixture.tenantID).
		Updates(map[string]any{"group_id": legacyGroupID, "group_version": 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainMatchScopeAuthorization{}).
		Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.scope.ID).
		Updates(map[string]any{"agent_id": 0, "granted_to_group_id": legacyGroupID, "group_version": 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainTask{}).
		Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.task.ID).
		Updates(map[string]any{"account_group_id": legacyGroupID, "account_group_version": 1}).Error; err != nil {
		t.Fatal(err)
	}
	fixture.group.GroupID = legacyGroupID
	fixture.group.Version = 1
	fixture.scope.AgentID = 0
	fixture.scope.GrantedToGroupID = legacyGroupID
	fixture.scope.GroupVersion = 1
	fixture.task.AccountGroupID = legacyGroupID
	fixture.task.AccountGroupVersion = 1
	return fixture
}

func (fixture *supplyChainRuntimeFixture) clock() time.Time {
	return fixture.now
}

func (fixture *supplyChainRuntimeFixture) context() context.Context {
	return tenant.WithTenantID(context.Background(), fixture.tenantID)
}

func (fixture *supplyChainRuntimeFixture) scopeReader() SupplyChainPersistedScopeReader {
	fixture.t.Helper()
	reader, ok := repository.NewSupplyChainScopeAdminRepositoryWithDB(fixture.db).(SupplyChainPersistedScopeReader)
	if !ok {
		fixture.t.Fatal("scope repository must implement persisted scope reader")
	}
	return reader
}

func (fixture *supplyChainRuntimeFixture) config(visibility SupplyChainNotificationVisibilityAuthorizer) SupplyChainMatchWorkerConfig {
	matchRepository := repository.NewSupplyChainMatchRunRepositoryWithDB(fixture.db)
	scopeReader := fixture.scopeReader()
	verifier := NewSupplyChainPersistedMatchScopeVerifier(scopeReader, fixture.clock)
	accessAuthorizer := NewSupplyChainProductionMatchAccessAuthorizer(
		matchRepository, scopeReader, repository.NewSupplyChainQuerySourceStoreWithDB(fixture.db), fixture.clock,
	)
	return SupplyChainMatchWorkerConfig{
		Enabled: true, Store: matchRepository, ItemTriggers: matchRepository, Recall: matchRepository,
		ScopeVerifier: verifier, AccessAuthorizer: accessAuthorizer,
		PublicationRepository:        repository.NewSupplyChainNotificationPublicationRepositoryWithDB(fixture.db),
		PublicationContextRepository: repository.NewSupplyChainNotificationAccountContextRepositoryWithDB(fixture.db),
		VisibilityAuthorizer:         visibility, Now: fixture.clock,
		LiveVerifier: repository.NewSupplyChainNotificationLiveVerifierWithDB(fixture.db),
	}
}

func (fixture *supplyChainRuntimeFixture) count(value any) int64 {
	fixture.t.Helper()
	var count int64
	if err := fixture.db.WithContext(fixture.ctx).Model(value).Where("tenant_id = ?", fixture.tenantID).Count(&count).Error; err != nil {
		fixture.t.Fatal(err)
	}
	return count
}

func supplyChainWorkerPairID(tenantID uint, buyerItemID string, buyerRevision uint, sellerItemID string, sellerRevision uint) string {
	canonical, err := json.Marshal(struct {
		TenantID       uint
		BuyerItemID    string
		BuyerRevision  uint
		SellerItemID   string
		SellerRevision uint
	}{tenantID, buyerItemID, buyerRevision, sellerItemID, sellerRevision})
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:])
}

func (fixture *supplyChainRuntimeFixture) pairID() string {
	return supplyChainWorkerPairID(fixture.tenantID, fixture.buyerItem.ID, 1, fixture.sellerItem.ID, 1)
}

func TestSupplyChainMatchWorkerDisabledFailsClosedWithoutWrites(t *testing.T) {
	fixture := newSupplyChainRuntimeFixture(t)
	worker := NewSupplyChainMatchWorker(SupplyChainMatchWorkerConfig{})
	result, err := worker.RunTaskMatch(fixture.context(), fixture.tenantID, fixture.task.ID)
	if !errors.Is(err, ErrSupplyChainMatchWorkerDisabled) {
		t.Fatalf("disabled worker must fail closed, got %v", err)
	}
	if result == nil || result.Status != "disabled" {
		t.Fatalf("unexpected disabled result %+v", result)
	}
	if fixture.count(&model.SupplyChainMatchPair{}) != 0 || fixture.count(&model.SupplyChainRecommendationContribution{}) != 0 ||
		fixture.count(&model.SupplyChainNotificationEvent{}) != 0 || fixture.count(&model.SupplyChainOutboxDelivery{}) != 0 {
		t.Fatal("disabled worker must not write business or outbox rows")
	}
}

func TestSupplyChainMatchWorkerPublishesPendingOutboxWithoutSending(t *testing.T) {
	fixture := newSupplyChainLegacyGroupRuntimeFixture(t)
	visibility := &supplyChainWorkerVisibilityStub{}
	worker := NewSupplyChainMatchWorker(fixture.config(visibility))
	result, err := worker.RunTaskMatch(fixture.context(), fixture.tenantID, fixture.task.ID)
	if err != nil {
		t.Fatalf("run match worker: %v", err)
	}
	if result == nil || result.Status != SupplyChainMatchRunStatusMatched || len(result.Publications) != 1 || len(result.Failures) != 0 {
		t.Fatalf("unexpected worker result %+v", result)
	}
	if fixture.count(&model.SupplyChainMatchPair{}) != 1 || fixture.count(&model.SupplyChainRecommendationContribution{}) != 2 ||
		fixture.count(&model.SupplyChainNotificationEvent{}) != 2 || fixture.count(&model.SupplyChainNotificationRecipient{}) != 2 ||
		fixture.count(&model.SupplyChainOutboxDelivery{}) != 2 {
		t.Fatalf("unexpected persisted rows pair=%d contribution=%d event=%d recipient=%d outbox=%d",
			fixture.count(&model.SupplyChainMatchPair{}), fixture.count(&model.SupplyChainRecommendationContribution{}),
			fixture.count(&model.SupplyChainNotificationEvent{}), fixture.count(&model.SupplyChainNotificationRecipient{}),
			fixture.count(&model.SupplyChainOutboxDelivery{}))
	}
	var pair model.SupplyChainMatchPair
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.pairID()).First(&pair).Error; err != nil {
		t.Fatal(err)
	}
	if (pair.Status != "notified" && pair.Status != "pending") || pair.BuyerRevision != 1 || pair.SellerRevision != 1 || pair.FitClass != "exact" {
		t.Fatalf("unexpected pair state %+v", pair)
	}
	var deliveries []model.SupplyChainOutboxDelivery
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ?", fixture.tenantID).Order("id ASC").Find(&deliveries).Error; err != nil {
		t.Fatal(err)
	}
	for _, delivery := range deliveries {
		if delivery.Status != "pending" || delivery.AttemptCount != 0 || delivery.IdempotencyKey == "" || delivery.LastAttemptKey != "" {
			t.Fatalf("worker must only create pending unsent outbox: %+v", delivery)
		}
	}
	if len(visibility.requests) != 2 {
		t.Fatalf("visibility authorizer must be called for each notification recipient, got %d", len(visibility.requests))
	}
	if fixture.count(&model.SupplyChainOutboxDeliveryHistory{}) != 0 {
		t.Fatal("worker must not record delivery outcomes")
	}
}

func TestSupplyChainMatchWorkerOptionalRerankerFailureBlocksPublication(t *testing.T) {
	fixture := newSupplyChainRuntimeFixture(t)
	visibility := &supplyChainWorkerVisibilityStub{}
	config := fixture.config(visibility)
	reranker := &supplyChainWorkerRerankerStub{err: errors.New("synthetic rerank unavailable")}
	config.Reranker = reranker
	result, err := NewSupplyChainMatchWorker(config).RunTaskMatch(fixture.context(), fixture.tenantID, fixture.task.ID)
	if err != nil {
		t.Fatalf("run worker with failing reranker: %v", err)
	}
	if result == nil || result.Status != SupplyChainMatchRunStatusTechnicalFailure || result.FailureCode != SupplyChainMatchWorkerFailureRerankFailed {
		t.Fatalf("reranker failure must fail closed before publication, got %+v", result)
	}
	if reranker.calls != 1 || len(reranker.requests) != 1 {
		t.Fatalf("reranker must be invoked once, got %d", reranker.calls)
	}
	if fixture.count(&model.SupplyChainNotificationEvent{}) != 0 || fixture.count(&model.SupplyChainNotificationRecipient{}) != 0 ||
		fixture.count(&model.SupplyChainOutboxDelivery{}) != 0 {
		t.Fatal("reranker failure must not publish notification or outbox rows")
	}
	if fixture.count(&model.SupplyChainMatchPair{}) != 1 || fixture.count(&model.SupplyChainRecommendationContribution{}) != 0 {
		t.Fatal("runtime pair persistence must remain intact and contributions require publication")
	}
}

type supplyChainWorkerMatchingModelResolverStub struct {
	model        string
	err          error
	calls        int
	tenantID     uint
	agentID      uint64
	agentVersion uint
}

func (stub *supplyChainWorkerMatchingModelResolverStub) ResolveSupplyChainMatchingModel(_ context.Context, tenantID uint, agentID uint64, agentVersion uint) (string, error) {
	stub.calls++
	stub.tenantID, stub.agentID, stub.agentVersion = tenantID, agentID, agentVersion
	if stub.err != nil {
		return "", stub.err
	}
	return stub.model, nil
}

type supplyChainWorkerMatchingPromptResolverStub struct {
	prompt       string
	err          error
	calls        int
	tenantID     uint
	agentID      uint64
	agentVersion uint
}

func (stub *supplyChainWorkerMatchingPromptResolverStub) ResolveSupplyChainMatchingPrompt(_ context.Context, tenantID uint, agentID uint64, agentVersion uint) (string, error) {
	stub.calls++
	stub.tenantID, stub.agentID, stub.agentVersion = tenantID, agentID, agentVersion
	if stub.err != nil {
		return "", stub.err
	}
	return stub.prompt, nil
}

func TestSupplyChainMatchWorkerPassesAgentAndResolvedModelToReranker(t *testing.T) {
	fixture := newSupplyChainRuntimeFixture(t)
	if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainTask{}).
		Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.task.ID).
		Update("agent_version", 1).Error; err != nil {
		t.Fatal(err)
	}
	visibility := &supplyChainWorkerVisibilityStub{}
	config := fixture.config(visibility)
	resolver := &supplyChainWorkerMatchingModelResolverStub{model: "  matching-model  "}
	promptResolver := &supplyChainWorkerMatchingPromptResolverStub{prompt: "  排序偏好  "}
	reranker := &supplyChainWorkerRerankerStub{}
	config.MatchingModelResolver = resolver
	config.MatchingPromptResolver = promptResolver
	config.Reranker = reranker
	result, err := NewSupplyChainMatchWorker(config).RunTaskMatch(fixture.context(), fixture.tenantID, fixture.task.ID)
	if err != nil {
		t.Fatalf("run worker with matching model: %v", err)
	}
	if result == nil || result.Status != SupplyChainMatchRunStatusMatched || len(result.Publications) != 1 {
		t.Fatalf("expected matched publication, got %+v", result)
	}
	if resolver.calls != 1 || resolver.tenantID != fixture.tenantID || resolver.agentID != fixture.agent.ID || resolver.agentVersion != 1 {
		t.Fatalf("resolver arguments mismatch: %+v", resolver)
	}
	if promptResolver.calls != 1 || promptResolver.tenantID != fixture.tenantID || promptResolver.agentID != fixture.agent.ID || promptResolver.agentVersion != 1 {
		t.Fatalf("prompt resolver arguments mismatch: %+v", promptResolver)
	}
	if reranker.calls != 1 || len(reranker.requests) != 1 {
		t.Fatalf("reranker must be called once, got %d", reranker.calls)
	}
	request := reranker.requests[0]
	if request.TenantID != fixture.tenantID || request.TaskID != fixture.task.ID || request.AgentID != fixture.agent.ID ||
		request.AgentVersion != 1 || request.Model != "matching-model" || request.MatchingPrompt != "排序偏好" || len(request.Candidates) != 1 {
		t.Fatalf("rerank request context mismatch: %+v", request)
	}
}

func TestSupplyChainMatchWorkerSkipsRerankerWhenMatchingModelEmpty(t *testing.T) {
	fixture := newSupplyChainRuntimeFixture(t)
	if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainTask{}).
		Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.task.ID).
		Update("agent_version", 1).Error; err != nil {
		t.Fatal(err)
	}
	visibility := &supplyChainWorkerVisibilityStub{}
	config := fixture.config(visibility)
	resolver := &supplyChainWorkerMatchingModelResolverStub{model: "   "}
	promptResolver := &supplyChainWorkerMatchingPromptResolverStub{prompt: "不应触发整排序偏好"}
	reranker := &supplyChainWorkerRerankerStub{}
	config.MatchingModelResolver = resolver
	config.MatchingPromptResolver = promptResolver
	config.Reranker = reranker
	result, err := NewSupplyChainMatchWorker(config).RunTaskMatch(fixture.context(), fixture.tenantID, fixture.task.ID)
	if err != nil {
		t.Fatalf("run worker without matching model: %v", err)
	}
	if result == nil || result.Status != SupplyChainMatchRunStatusMatched || len(result.Publications) != 1 {
		t.Fatalf("expected matched publication without rerank, got %+v", result)
	}
	if resolver.calls != 1 || resolver.agentID != fixture.agent.ID || resolver.agentVersion != 1 {
		t.Fatalf("resolver must still be consulted: %+v", resolver)
	}
	if reranker.calls != 0 {
		t.Fatalf("empty matching model must not invoke reranker, got %d calls", reranker.calls)
	}
	if promptResolver.calls != 0 {
		t.Fatalf("empty matching model must not resolve matching prompt for rerank, got %d calls", promptResolver.calls)
	}
}

func TestSupplyChainMatchWorkerMatchingModelResolutionFailureBlocksPublication(t *testing.T) {
	fixture := newSupplyChainRuntimeFixture(t)
	if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainTask{}).
		Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.task.ID).
		Update("agent_version", 1).Error; err != nil {
		t.Fatal(err)
	}
	visibility := &supplyChainWorkerVisibilityStub{}
	config := fixture.config(visibility)
	config.MatchingModelResolver = &supplyChainWorkerMatchingModelResolverStub{err: errors.New("synthetic resolver failure")}
	reranker := &supplyChainWorkerRerankerStub{}
	config.Reranker = reranker
	result, err := NewSupplyChainMatchWorker(config).RunTaskMatch(fixture.context(), fixture.tenantID, fixture.task.ID)
	if err != nil {
		t.Fatalf("run worker with resolver failure: %v", err)
	}
	if result == nil || result.Status != SupplyChainMatchRunStatusTechnicalFailure || result.FailureCode != SupplyChainMatchWorkerFailureRerankFailed {
		t.Fatalf("matching model resolution failure must fail closed, got %+v", result)
	}
	if reranker.calls != 0 {
		t.Fatalf("reranker must not be invoked after resolution failure, got %d", reranker.calls)
	}
	if fixture.count(&model.SupplyChainNotificationEvent{}) != 0 || fixture.count(&model.SupplyChainNotificationRecipient{}) != 0 ||
		fixture.count(&model.SupplyChainOutboxDelivery{}) != 0 {
		t.Fatal("matching model resolution failure must not publish notification or outbox rows")
	}
}

func TestSupplyChainMatchWorkerMatchingPromptResolutionFailureBlocksPublication(t *testing.T) {
	fixture := newSupplyChainRuntimeFixture(t)
	if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainTask{}).
		Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.task.ID).
		Update("agent_version", 1).Error; err != nil {
		t.Fatal(err)
	}
	visibility := &supplyChainWorkerVisibilityStub{}
	config := fixture.config(visibility)
	config.MatchingModelResolver = &supplyChainWorkerMatchingModelResolverStub{model: "matching-model"}
	config.MatchingPromptResolver = &supplyChainWorkerMatchingPromptResolverStub{err: errors.New("synthetic prompt resolver failure")}
	reranker := &supplyChainWorkerRerankerStub{}
	config.Reranker = reranker
	result, err := NewSupplyChainMatchWorker(config).RunTaskMatch(fixture.context(), fixture.tenantID, fixture.task.ID)
	if err != nil {
		t.Fatalf("run worker with prompt resolver failure: %v", err)
	}
	if result == nil || result.Status != SupplyChainMatchRunStatusTechnicalFailure || result.FailureCode != SupplyChainMatchWorkerFailureRerankFailed {
		t.Fatalf("matching prompt resolution failure must fail closed, got %+v", result)
	}
	if reranker.calls != 0 {
		t.Fatalf("reranker must not be invoked after prompt resolution failure, got %d", reranker.calls)
	}
	if fixture.count(&model.SupplyChainNotificationEvent{}) != 0 || fixture.count(&model.SupplyChainNotificationRecipient{}) != 0 ||
		fixture.count(&model.SupplyChainOutboxDelivery{}) != 0 {
		t.Fatal("matching prompt resolution failure must not publish notification or outbox rows")
	}
}

func TestSupplyChainMatchWorkerRerankerInvalidOutputBlockPublication(t *testing.T) {
	fixture := newSupplyChainRuntimeFixture(t)
	visibility := &supplyChainWorkerVisibilityStub{}
	config := fixture.config(visibility)
	config.Reranker = &supplyChainWorkerRerankerStub{err: ErrSupplyChainMatchRerankOutputInvalid}
	result, err := NewSupplyChainMatchWorker(config).RunTaskMatch(fixture.context(), fixture.tenantID, fixture.task.ID)
	if err != nil {
		t.Fatalf("run worker with invalid reranker output: %v", err)
	}
	if result == nil || result.Status != SupplyChainMatchRunStatusTechnicalFailure || result.FailureCode != SupplyChainMatchWorkerFailureRerankInvalid {
		t.Fatalf("invalid reranker output must fail closed with invalid code, got %+v", result)
	}
	if fixture.count(&model.SupplyChainNotificationEvent{}) != 0 || fixture.count(&model.SupplyChainOutboxDelivery{}) != 0 {
		t.Fatal("invalid reranker output must not publish notification or outbox rows")
	}
}

func TestSupplyChainMatchWorkerExcludesRevokedStaleExpiredCrossTenantAndSelfPairs(t *testing.T) {
	t.Run("revoked scope", func(t *testing.T) {
		fixture := newSupplyChainRuntimeFixture(t)
		if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainMatchScopeAuthorization{}).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.scope.ID).
			Updates(map[string]any{"status": model.SupplyChainStatusRevoked, "version": fixture.scope.Version + 1}).Error; err != nil {
			t.Fatal(err)
		}
		result, err := NewSupplyChainMatchWorker(fixture.config(&supplyChainWorkerVisibilityStub{})).RunTaskMatch(fixture.context(), fixture.tenantID, fixture.task.ID)
		if err != nil {
			t.Fatal(err)
		}
		if result == nil || result.Status != SupplyChainMatchRunStatusPermissionDenied || result.FailureCode != SupplyChainMatchRunFailureScopeDenied {
			t.Fatalf("revoked scope must be denied, got %+v", result)
		}
		if fixture.count(&model.SupplyChainMatchPair{}) != 0 || fixture.count(&model.SupplyChainNotificationEvent{}) != 0 || fixture.count(&model.SupplyChainOutboxDelivery{}) != 0 {
			t.Fatal("revoked scope must not persist pair or notification rows")
		}
	})
	t.Run("stale group version", func(t *testing.T) {
		fixture := newSupplyChainRuntimeFixture(t)
		if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainAccountNotificationGroup{}).
			Where("tenant_id = ? AND group_id = ?", fixture.tenantID, fixture.group.GroupID).
			Update("version", fixture.group.Version+1).Error; err != nil {
			t.Fatal(err)
		}
		result, err := NewSupplyChainMatchWorker(fixture.config(&supplyChainWorkerVisibilityStub{})).RunTaskMatch(fixture.context(), fixture.tenantID, fixture.task.ID)
		if err != nil {
			t.Fatal(err)
		}
		if result == nil || result.Status != SupplyChainMatchRunStatusPermissionDenied || result.FailureCode != SupplyChainMatchRunFailureScopeDenied {
			t.Fatalf("stale group version must be denied, got %+v", result)
		}
		if fixture.count(&model.SupplyChainNotificationEvent{}) != 0 || fixture.count(&model.SupplyChainOutboxDelivery{}) != 0 {
			t.Fatal("stale group version must not publish notifications")
		}
	})
	t.Run("expired item", func(t *testing.T) {
		fixture := newSupplyChainRuntimeFixture(t)
		expired := fixture.now.Add(-time.Minute)
		if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainItem{}).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.sellerItem.ID).Update("valid_until", expired).Error; err != nil {
			t.Fatal(err)
		}
		result, err := NewSupplyChainMatchWorker(fixture.config(&supplyChainWorkerVisibilityStub{})).RunTaskMatch(fixture.context(), fixture.tenantID, fixture.task.ID)
		if err != nil {
			t.Fatal(err)
		}
		if result == nil || result.Status == SupplyChainMatchRunStatusMatched || len(result.Publications) != 0 {
			t.Fatalf("expired candidate must be excluded, got %+v", result)
		}
		if fixture.count(&model.SupplyChainMatchPair{}) != 0 || fixture.count(&model.SupplyChainNotificationEvent{}) != 0 || fixture.count(&model.SupplyChainOutboxDelivery{}) != 0 {
			t.Fatal("expired candidate must not create pair or notification")
		}
	})
	t.Run("cross tenant candidate", func(t *testing.T) {
		fixture := newSupplyChainRuntimeFixture(t)
		if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainItem{}).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.sellerItem.ID).
			Update("status", "paused").Error; err != nil {
			t.Fatal(err)
		}
		foreign := model.SupplyChainItem{ID: "worker-foreign-seller", TenantID: fixture.tenantID + 1, CustomerID: fixture.sellerCustomer.ID, Role: model.SupplyChainRoleSeller, SourceAccountID: fixture.sellerAccountID, PrincipalType: "self", Status: model.SupplyChainStatusActive, CurrentRevision: 1}
		foreignCtx := tenant.WithTenantID(context.Background(), fixture.tenantID+1)
		if err := fixture.db.WithContext(foreignCtx).Create(&foreign).Error; err != nil {
			t.Fatal(err)
		}
		if err := fixture.db.WithContext(foreignCtx).Create(&model.SupplyChainItemRevision{TenantID: fixture.tenantID + 1, ItemID: foreign.ID, Revision: 1, Title: "foreign", ProductServiceType: "抖音信息流投放", Description: "foreign"}).Error; err != nil {
			t.Fatal(err)
		}
		result, err := NewSupplyChainMatchWorker(fixture.config(&supplyChainWorkerVisibilityStub{})).RunTaskMatch(fixture.context(), fixture.tenantID, fixture.task.ID)
		if err != nil {
			t.Fatal(err)
		}
		if result == nil || result.Status == SupplyChainMatchRunStatusMatched || len(result.Publications) != 0 {
			t.Fatalf("cross-tenant candidate must not match, got %+v", result)
		}
		if fixture.count(&model.SupplyChainMatchPair{}) != 0 || fixture.count(&model.SupplyChainNotificationEvent{}) != 0 {
			t.Fatal("cross-tenant candidate must not create pair or notification")
		}
	})
	t.Run("self pair", func(t *testing.T) {
		fixture := newSupplyChainRuntimeFixture(t)
		config := fixture.config(&supplyChainWorkerVisibilityStub{})
		config.Recall = &supplyChainWorkerRecallSelfStub{candidate: repository.SupplyChainMatchRunRecallCandidate{CustomerID: fixture.sellerCustomer.ID, SourceAccountID: fixture.sellerAccountID, Revision: 1}}
		result, err := NewSupplyChainMatchWorker(config).RunTaskMatch(fixture.context(), fixture.tenantID, fixture.task.ID)
		if err != nil {
			t.Fatal(err)
		}
		if result == nil || len(result.Publications) != 0 {
			t.Fatalf("self pair must not publish, got %+v", result)
		}
		if fixture.count(&model.SupplyChainMatchPair{}) != 0 || fixture.count(&model.SupplyChainNotificationEvent{}) != 0 {
			t.Fatal("self pair must not create pair or notification")
		}
	})
}

func TestSupplyChainMatchWorkerVisibleRevisionPublicationAndAdapters(t *testing.T) {
	fixture := newSupplyChainLegacyGroupRuntimeFixture(t)
	setVisible := func(item *model.SupplyChainItem, current, substantive uint) {
		t.Helper()
		if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainItem{}).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, item.ID).
			Updates(map[string]any{"current_revision": current, "substantive_revision": substantive}).Error; err != nil {
			t.Fatal(err)
		}
	}
	createRevision := func(itemID string, revision uint) {
		t.Helper()
		row := model.SupplyChainItemRevision{TenantID: fixture.tenantID, ItemID: itemID, Revision: revision, Title: "non-substantive", ProductServiceType: "抖音信息流投放", Description: "non-substantive"}
		if err := fixture.db.WithContext(fixture.ctx).Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	setVisible(&fixture.buyerItem, 2, 1)
	setVisible(&fixture.sellerItem, 2, 1)
	createRevision(fixture.buyerItem.ID, 2)
	createRevision(fixture.sellerItem.ID, 2)
	visibility := &supplyChainWorkerVisibilityStub{}
	worker := NewSupplyChainMatchWorker(fixture.config(visibility))
	result, err := worker.RunTaskMatch(fixture.context(), fixture.tenantID, fixture.task.ID)
	if err != nil {
		t.Fatalf("run match worker with non-substantive revisions: %v", err)
	}
	if result == nil || result.Status != SupplyChainMatchRunStatusMatched || len(result.Publications) != 1 || len(result.Failures) != 0 {
		t.Fatalf("non-substantive revisions must still publish, got %+v", result)
	}
	if fixture.count(&model.SupplyChainMatchPair{}) != 1 || fixture.count(&model.SupplyChainNotificationEvent{}) != 2 ||
		fixture.count(&model.SupplyChainNotificationRecipient{}) != 2 || fixture.count(&model.SupplyChainOutboxDelivery{}) != 2 {
		t.Fatalf("non-substantive publication row counts wrong pair=%d event=%d recipient=%d outbox=%d",
			fixture.count(&model.SupplyChainMatchPair{}), fixture.count(&model.SupplyChainNotificationEvent{}),
			fixture.count(&model.SupplyChainNotificationRecipient{}), fixture.count(&model.SupplyChainOutboxDelivery{}))
	}
	var pair model.SupplyChainMatchPair
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.pairID()).First(&pair).Error; err != nil {
		t.Fatal(err)
	}
	if pair.BuyerRevision != 1 || pair.SellerRevision != 1 || pair.Status != "notified" {
		t.Fatalf("published pair must pin visible revision one, got %+v", pair)
	}
	matchRepository := repository.NewSupplyChainMatchRunRepositoryWithDB(fixture.db)
	scopeReader := fixture.scopeReader()
	authorizer := NewSupplyChainProductionMatchAccessAuthorizer(
		matchRepository, scopeReader, repository.NewSupplyChainQuerySourceStoreWithDB(fixture.db), fixture.clock,
	)
	itemRequest := SupplyChainMatchItemAuthorizationRequest{
		TenantID: fixture.tenantID, ScopeID: fixture.scope.ID, ScopeVersion: fixture.scope.Version,
		GroupID: fixture.group.GroupID, GroupVersion: fixture.group.Version,
		ItemID: fixture.buyerItem.ID, Revision: 1, CustomerID: fixture.buyerCustomer.ID,
		Role: model.SupplyChainRoleBuyer, SourceAccountID: fixture.buyerAccountID,
	}
	sourceRequest := SupplyChainMatchSourceAuthorizationRequest{
		TenantID: fixture.tenantID, ScopeID: fixture.scope.ID, ScopeVersion: fixture.scope.Version,
		GroupID: fixture.group.GroupID, GroupVersion: fixture.group.Version,
		ItemID: fixture.buyerItem.ID, Revision: 1, EvidenceID: fixture.buyerEvidence.ID,
		SourceType: fixture.buyerEvidence.SourceType, ChannelAccountID: fixture.buyerEvidence.ChannelAccountID,
		ConversationID: fixture.buyerEvidence.ConversationID, SystemMessageID: fixture.buyerEvidence.SystemMessageID,
		ExternalEventID: fixture.buyerEvidence.ExternalEventID, AuthorID: fixture.buyerEvidence.AuthorID,
	}
	if allowed, err := authorizer.AuthorizeSupplyChainMatchItem(fixture.ctx, itemRequest); err != nil || !allowed {
		t.Fatalf("production item authorizer must allow visible revision one, allowed=%t err=%v", allowed, err)
	}
	if allowed, err := authorizer.AuthorizeSupplyChainMatchSource(fixture.ctx, sourceRequest); err != nil || !allowed {
		t.Fatalf("production source authorizer must allow visible revision one, allowed=%t err=%v", allowed, err)
	}
	setVisible(&fixture.buyerItem, 3, 3)
	createRevision(fixture.buyerItem.ID, 3)
	if allowed, err := authorizer.AuthorizeSupplyChainMatchItem(fixture.ctx, itemRequest); err != nil || allowed {
		t.Fatalf("substantive revision must reject old item revision, allowed=%t err=%v", allowed, err)
	}
	if allowed, err := authorizer.AuthorizeSupplyChainMatchSource(fixture.ctx, sourceRequest); err != nil || allowed {
		t.Fatalf("substantive revision must reject old source revision, allowed=%t err=%v", allowed, err)
	}
}

func TestSupplyChainMatchWorkerRequiresRealAuthorizationAdapters(t *testing.T) {
	fixture := newSupplyChainRuntimeFixture(t)
	config := fixture.config(&supplyChainWorkerVisibilityStub{})
	config.AccessAuthorizer = nil
	result, err := NewSupplyChainMatchWorker(config).RunTaskMatch(fixture.context(), fixture.tenantID, fixture.task.ID)
	if !errors.Is(err, ErrSupplyChainMatchWorkerUnavailable) {
		t.Fatalf("missing authorizer must fail closed, got %v", err)
	}
	if result == nil || result.Status != SupplyChainMatchRunStatusTechnicalFailure {
		t.Fatalf("unexpected unavailable result %+v", result)
	}
	if fixture.count(&model.SupplyChainMatchPair{}) != 0 || fixture.count(&model.SupplyChainOutboxDelivery{}) != 0 {
		t.Fatal("missing authorization adapter must not persist rows")
	}
}

func TestSupplyChainMatchProductionAccessAuthorizerRejectsCrossTenantAndExpired(t *testing.T) {
	fixture := newSupplyChainRuntimeFixture(t)
	matchRepository := repository.NewSupplyChainMatchRunRepositoryWithDB(fixture.db)
	scopeReader := fixture.scopeReader()
	authorizer := NewSupplyChainProductionMatchAccessAuthorizer(
		matchRepository, scopeReader, repository.NewSupplyChainQuerySourceStoreWithDB(fixture.db), fixture.clock,
	)
	itemRequest := SupplyChainMatchItemAuthorizationRequest{
		TenantID: fixture.tenantID, ScopeID: fixture.scope.ID, ScopeVersion: fixture.scope.Version,
		GroupID: fixture.group.GroupID, GroupVersion: fixture.group.Version,
		ItemID: fixture.buyerItem.ID, Revision: 1, CustomerID: fixture.buyerCustomer.ID,
		Role: model.SupplyChainRoleBuyer, SourceAccountID: fixture.buyerAccountID,
	}
	allowed, err := authorizer.AuthorizeSupplyChainMatchItem(fixture.ctx, itemRequest)
	if err != nil || !allowed {
		t.Fatalf("current authorized item must be allowed, allowed=%t err=%v", allowed, err)
	}
	foreign := itemRequest
	foreign.TenantID = fixture.tenantID + 1
	allowed, err = authorizer.AuthorizeSupplyChainMatchItem(fixture.ctx, foreign)
	if err != nil || allowed {
		t.Fatalf("cross-tenant item request must be denied, allowed=%t err=%v", allowed, err)
	}
	sourceRequest := SupplyChainMatchSourceAuthorizationRequest{
		TenantID: fixture.tenantID, ScopeID: fixture.scope.ID, ScopeVersion: fixture.scope.Version,
		GroupID: fixture.group.GroupID, GroupVersion: fixture.group.Version,
		ItemID: fixture.buyerItem.ID, Revision: 1, EvidenceID: fixture.buyerEvidence.ID,
		SourceType: fixture.buyerEvidence.SourceType, ChannelAccountID: fixture.buyerEvidence.ChannelAccountID,
		ConversationID: fixture.buyerEvidence.ConversationID, SystemMessageID: fixture.buyerEvidence.SystemMessageID,
		ExternalEventID: fixture.buyerEvidence.ExternalEventID, AuthorID: fixture.buyerEvidence.AuthorID,
	}
	allowed, err = authorizer.AuthorizeSupplyChainMatchSource(fixture.ctx, sourceRequest)
	if err != nil || !allowed {
		t.Fatalf("current source message must be allowed, allowed=%t err=%v", allowed, err)
	}
	if err := fixture.db.WithContext(fixture.ctx).Model(&model.MessageHub{}).
		Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.buyerHub.ID).Update("recalled_at", fixture.now).Error; err != nil {
		t.Fatal(err)
	}
	allowed, err = authorizer.AuthorizeSupplyChainMatchSource(fixture.ctx, sourceRequest)
	if err != nil || allowed {
		t.Fatalf("recalled source message must be denied, allowed=%t err=%v", allowed, err)
	}
}

func TestSupplyChainProductionNotificationVisibilityAuthorizerUsesCurrentPermissions(t *testing.T) {
	fixture := newSupplyChainRuntimeFixture(t)
	permission := NewCustomerPermissionService()
	sourceResolver := NewSupplyChainQuerySourcePermissionResolver(permission, repository.NewSupplyChainQuerySourceStoreWithDB(fixture.db))
	authorizer := NewSupplyChainProductionNotificationVisibilityAuthorizer(
		permission, sourceResolver, repository.NewSupplyChainMatchRunRepositoryWithDB(fixture.db), fixture.clock,
	)
	request := SupplyChainNotificationVisibilityRequest{
		TenantID: fixture.tenantID, EmployeeUserID: fixture.admin.ID,
		GroupID: fixture.group.GroupID, GroupVersion: fixture.group.Version,
		Buyer: SupplyChainNotificationVisibilitySide{
			CustomerID: fixture.buyerCustomer.ID, ItemID: fixture.buyerItem.ID, SourceAccountID: fixture.buyerAccountID,
			Sources: []SupplyChainNotificationVisibilitySource{{
				AccountID: fixture.buyerEvidence.ChannelAccountID, SessionID: fixture.buyerEvidence.ConversationID,
				MessageID: fmt.Sprintf("%d", fixture.buyerEvidence.SystemMessageID), AuthorID: fixture.buyerEvidence.AuthorID,
			}},
		},
		Seller: SupplyChainNotificationVisibilitySide{
			CustomerID: fixture.sellerCustomer.ID, ItemID: fixture.sellerItem.ID, SourceAccountID: fixture.sellerAccountID,
			Sources: []SupplyChainNotificationVisibilitySource{{
				AccountID: fixture.sellerEvidence.ChannelAccountID, SessionID: fixture.sellerEvidence.ConversationID,
				MessageID: fmt.Sprintf("%d", fixture.sellerEvidence.SystemMessageID), AuthorID: fixture.sellerEvidence.AuthorID,
			}},
		},
	}
	result, err := authorizer.AuthorizeSupplyChainNotificationVisibility(fixture.ctx, request)
	if err != nil {
		t.Fatalf("authorize admin visibility: %v", err)
	}
	if !result.Buyer.Proven || !result.Buyer.Customer || !result.Buyer.Item || len(result.Buyer.Sources) != 1 || !result.Buyer.Sources[0] ||
		!result.Seller.Proven || !result.Seller.Customer || !result.Seller.Item || len(result.Seller.Sources) != 1 || !result.Seller.Sources[0] {
		t.Fatalf("admin with all-account scope must have verified full visibility, got %+v", result)
	}
	request.EmployeeUserID = fixture.employee.ID
	result, err = authorizer.AuthorizeSupplyChainNotificationVisibility(fixture.ctx, request)
	if err != nil {
		t.Fatalf("authorize restricted employee visibility: %v", err)
	}
	if !result.Buyer.Proven || result.Buyer.Customer || result.Buyer.Item || len(result.Buyer.Sources) != 1 || result.Buyer.Sources[0] ||
		!result.Seller.Proven || result.Seller.Customer || result.Seller.Item || len(result.Seller.Sources) != 1 || result.Seller.Sources[0] {
		t.Fatalf("employee without grants must be proven but denied object/source visibility, got %+v", result)
	}
}

func TestSupplyChainProductionNotificationVisibilityAuthorizerAdminWithoutExplicitGrantsIsProvenDenied(t *testing.T) {
	fixture := newSupplyChainRuntimeFixture(t)
	adminWithoutGrants := model.SystemUser{
		TenantID: fixture.tenantID, Username: "worker-admin-without-grants", Password: "test-password",
		Role: model.SystemUserRoleAdmin, DataScope: model.DataScopeAll, Status: 1, Enabled: true,
		NotifyIdentities: model.JSONMap{"wecom": "worker-admin-without-grants-wecom"},
	}
	fixture.create(&adminWithoutGrants)
	permission := NewCustomerPermissionService()
	sourceResolver := NewSupplyChainQuerySourcePermissionResolver(permission, repository.NewSupplyChainQuerySourceStoreWithDB(fixture.db))
	authorizer := NewSupplyChainProductionNotificationVisibilityAuthorizer(
		permission, sourceResolver, repository.NewSupplyChainMatchRunRepositoryWithDB(fixture.db), fixture.clock,
	)
	request := SupplyChainNotificationVisibilityRequest{
		TenantID: fixture.tenantID, EmployeeUserID: adminWithoutGrants.ID,
		GroupID: fixture.group.GroupID, GroupVersion: fixture.group.Version,
		Buyer: SupplyChainNotificationVisibilitySide{
			CustomerID: fixture.buyerCustomer.ID, ItemID: fixture.buyerItem.ID, SourceAccountID: fixture.buyerAccountID,
			Sources: []SupplyChainNotificationVisibilitySource{{
				AccountID: fixture.buyerEvidence.ChannelAccountID, SessionID: fixture.buyerEvidence.ConversationID,
				MessageID: fmt.Sprintf("%d", fixture.buyerEvidence.SystemMessageID), AuthorID: fixture.buyerEvidence.AuthorID,
			}},
		},
		Seller: SupplyChainNotificationVisibilitySide{
			CustomerID: fixture.sellerCustomer.ID, ItemID: fixture.sellerItem.ID, SourceAccountID: fixture.sellerAccountID,
			Sources: []SupplyChainNotificationVisibilitySource{{
				AccountID: fixture.sellerEvidence.ChannelAccountID, SessionID: fixture.sellerEvidence.ConversationID,
				MessageID: fmt.Sprintf("%d", fixture.sellerEvidence.SystemMessageID), AuthorID: fixture.sellerEvidence.AuthorID,
			}},
		},
	}
	result, err := authorizer.AuthorizeSupplyChainNotificationVisibility(fixture.ctx, request)
	if err != nil {
		t.Fatalf("authorize admin without explicit grants: %v", err)
	}
	if !result.Buyer.Proven || result.Buyer.Customer || result.Buyer.Item || len(result.Buyer.Sources) != 1 || result.Buyer.Sources[0] ||
		!result.Seller.Proven || result.Seller.Customer || result.Seller.Item || len(result.Seller.Sources) != 1 || result.Seller.Sources[0] {
		t.Fatalf("admin role without explicit object grants must be proven but fully denied, got %+v", result)
	}
}

func TestSupplyChainProductionAdaptersCanonicalizeMergedCustomerAndRejectDeleted(t *testing.T) {
	fixture := newSupplyChainRuntimeFixture(t)
	originsJSON, err := json.Marshal([]model.Customer{fixture.buyerCustomer})
	if err != nil {
		t.Fatal(err)
	}
	primary := model.Customer{
		TenantID: fixture.tenantID, ID: "worker-merged-primary", UnifiedID: "worker:merged:primary",
		Name: "合并主客户", SourceChannel: "wechat", SourceAccountID: fixture.buyerAccountID,
		SourceConversationID: "worker-buyer-conv", SourceMessageID: "worker-buyer-msg",
		Industry: "美业", CRMOrigins: string(originsJSON),
	}
	fixture.create(&primary)
	if err := fixture.db.WithContext(fixture.ctx).Model(&model.Customer{}).
		Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.buyerCustomer.ID).
		UpdateColumn("merged_into_id", primary.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := fixture.db.WithContext(fixture.ctx).
		Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.buyerCustomer.ID).
		Delete(&model.Customer{}).Error; err != nil {
		t.Fatal(err)
	}
	matchRepository := repository.NewSupplyChainMatchRunRepositoryWithDB(fixture.db)
	scopeReader := fixture.scopeReader()
	accessAuthorizer := NewSupplyChainProductionMatchAccessAuthorizer(
		matchRepository, scopeReader, repository.NewSupplyChainQuerySourceStoreWithDB(fixture.db), fixture.clock,
	)
	itemAllowed, err := accessAuthorizer.AuthorizeSupplyChainMatchItem(fixture.ctx, SupplyChainMatchItemAuthorizationRequest{
		TenantID: fixture.tenantID, ScopeID: fixture.scope.ID, ScopeVersion: fixture.scope.Version,
		GroupID: fixture.group.GroupID, GroupVersion: fixture.group.Version,
		ItemID: fixture.buyerItem.ID, Revision: 1, CustomerID: primary.ID,
		Role: model.SupplyChainRoleBuyer, SourceAccountID: fixture.buyerAccountID,
	})
	if err != nil || !itemAllowed {
		t.Fatalf("merged customer item must allow canonical request, allowed=%t err=%v", itemAllowed, err)
	}
	permission := NewCustomerPermissionService()
	sourceResolver := NewSupplyChainQuerySourcePermissionResolver(permission, repository.NewSupplyChainQuerySourceStoreWithDB(fixture.db))
	visibility := NewSupplyChainProductionNotificationVisibilityAuthorizer(permission, sourceResolver, matchRepository, fixture.clock)
	request := SupplyChainNotificationVisibilityRequest{
		TenantID: fixture.tenantID, EmployeeUserID: fixture.admin.ID,
		GroupID: fixture.group.GroupID, GroupVersion: fixture.group.Version,
		Buyer: SupplyChainNotificationVisibilitySide{
			CustomerID: fixture.buyerCustomer.ID, ItemID: fixture.buyerItem.ID, SourceAccountID: fixture.buyerAccountID,
			Sources: []SupplyChainNotificationVisibilitySource{{
				AccountID: fixture.buyerEvidence.ChannelAccountID, SessionID: fixture.buyerEvidence.ConversationID,
				MessageID: fmt.Sprintf("%d", fixture.buyerEvidence.SystemMessageID), AuthorID: fixture.buyerEvidence.AuthorID,
			}},
		},
		Seller: SupplyChainNotificationVisibilitySide{
			CustomerID: fixture.sellerCustomer.ID, ItemID: fixture.sellerItem.ID, SourceAccountID: fixture.sellerAccountID,
			Sources: []SupplyChainNotificationVisibilitySource{{
				AccountID: fixture.sellerEvidence.ChannelAccountID, SessionID: fixture.sellerEvidence.ConversationID,
				MessageID: fmt.Sprintf("%d", fixture.sellerEvidence.SystemMessageID), AuthorID: fixture.sellerEvidence.AuthorID,
			}},
		},
	}
	result, err := visibility.AuthorizeSupplyChainNotificationVisibility(fixture.ctx, request)
	if err != nil {
		t.Fatalf("authorize merged visibility: %v", err)
	}
	if !result.Buyer.Customer || !result.Buyer.Item || !result.Buyer.Proven || len(result.Buyer.Sources) != 1 || !result.Buyer.Sources[0] {
		t.Fatalf("merged customer buyer side must remain visible canonically: %+v", result.Buyer)
	}
	if !result.Seller.Customer || !result.Seller.Item || len(result.Seller.Sources) != 1 || !result.Seller.Sources[0] {
		t.Fatalf("active seller side must remain visible: %+v", result.Seller)
	}
	if err := fixture.db.WithContext(fixture.ctx).
		Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.sellerCustomer.ID).
		Delete(&model.Customer{}).Error; err != nil {
		t.Fatal(err)
	}
	deletedVisibility, err := visibility.AuthorizeSupplyChainNotificationVisibility(fixture.ctx, request)
	if err != nil {
		t.Fatalf("authorize deleted visibility: %v", err)
	}
	if deletedVisibility.Seller.Customer || deletedVisibility.Seller.Item || len(deletedVisibility.Seller.Sources) != 1 || deletedVisibility.Seller.Sources[0] {
		t.Fatalf("deleted customer seller side must fail closed: %+v", deletedVisibility.Seller)
	}
	deletedItemAllowed, err := accessAuthorizer.AuthorizeSupplyChainMatchItem(fixture.ctx, SupplyChainMatchItemAuthorizationRequest{
		TenantID: fixture.tenantID, ScopeID: fixture.scope.ID, ScopeVersion: fixture.scope.Version,
		GroupID: fixture.group.GroupID, GroupVersion: fixture.group.Version,
		ItemID: fixture.sellerItem.ID, Revision: 1, CustomerID: fixture.sellerCustomer.ID,
		Role: model.SupplyChainRoleSeller, SourceAccountID: fixture.sellerAccountID,
	})
	if err != nil || deletedItemAllowed {
		t.Fatalf("deleted customer item must be denied, allowed=%t err=%v", deletedItemAllowed, err)
	}
}
