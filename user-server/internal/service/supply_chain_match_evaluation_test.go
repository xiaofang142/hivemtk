package service

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

func supplyChainMatchTestNow() time.Time {
	return time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
}

func supplyChainMatchTestTimePtr(value time.Time) *time.Time {
	return &value
}

func supplyChainMatchTestBuyer() SupplyChainMatchBuyerFact {
	return SupplyChainMatchBuyerFact{
		TenantID:     17,
		ItemID:       "buyer-001",
		CustomerID:   "customer-a",
		Role:         "buyer",
		Revision:     2,
		Status:       "active",
		ValidFrom:    supplyChainMatchTestTimePtr(time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)),
		ValidUntil:   supplyChainMatchTestTimePtr(time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)),
		Category:     "抖音信息流投放",
		Location:     "上海",
		DeliveryMode: SupplyChainMatchDeliveryOnsiteRequired,
		MinQuantity:  "1",
		MaxQuantity:  "1",
		TimeWindow:   SupplyChainMatchTimeWindow{Start: supplyChainMatchTestTimePtr(time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)), End: supplyChainMatchTestTimePtr(time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC))},
		Budget:       SupplyChainMatchPrice{Status: SupplyChainMatchPriceQuoted, MinAmount: "6000", MaxAmount: "8000", Currency: "CNY", Unit: "项目", BillingBasis: "服务费"},
		Preferences:  nil,
	}
}

func supplyChainMatchTestSeller() SupplyChainMatchSellerFact {
	return SupplyChainMatchSellerFact{
		TenantID:     17,
		ItemID:       "seller-001",
		CustomerID:   "customer-b",
		Role:         "seller",
		Revision:     3,
		Status:       "active",
		ValidFrom:    supplyChainMatchTestTimePtr(time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)),
		ValidUntil:   supplyChainMatchTestTimePtr(time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)),
		Category:     "抖音信息流投放",
		Location:     "上海",
		DeliveryMode: SupplyChainMatchDeliveryOnsiteOnly,
		MinQuantity:  "1",
		MaxQuantity:  "1",
		TimeWindow:   SupplyChainMatchTimeWindow{Start: supplyChainMatchTestTimePtr(time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)), End: supplyChainMatchTestTimePtr(time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC))},
		Price:        SupplyChainMatchPrice{Status: SupplyChainMatchPriceQuoted, MinAmount: "7000", MaxAmount: "7000", Currency: "CNY", Unit: "项目", BillingBasis: "服务费"},
		Attributes:   nil,
	}
}

func supplyChainMatchReasonCodes(reasons []SupplyChainMatchReason) []string {
	codes := make([]string, len(reasons))
	for index, reason := range reasons {
		codes[index] = reason.Code
	}
	return codes
}

func TestEvaluateSupplyChainMatchQualifiesComparableWithinBudget(t *testing.T) {
	buyer := supplyChainMatchTestBuyer()
	buyer.Preferences = []string{"美业", "短视频"}
	seller := supplyChainMatchTestSeller()
	seller.Attributes = []string{"短视频", "美业"}
	seller.SemanticSimilarity = 0.2

	result, err := EvaluateSupplyChainMatch(buyer, seller, supplyChainMatchTestNow())
	if err != nil {
		t.Fatalf("qualified match evaluation failed: %v", err)
	}
	if result.RuleVersion != SupplyChainMatchRuleVersion {
		t.Fatalf("unexpected rule version: got %q want %q", result.RuleVersion, SupplyChainMatchRuleVersion)
	}
	if result.BuyerItemID != "buyer-001" || result.BuyerRevision != 2 || result.SellerItemID != "seller-001" || result.SellerRevision != 3 {
		t.Fatalf("unexpected pair identity: %+v", result)
	}
	if result.Classification != SupplyChainMatchClassificationQualified || result.RankingGroup != SupplyChainMatchRankingGroupExact {
		t.Fatalf("expected qualified exact match, got classification=%q group=%q reasons=%v", result.Classification, result.RankingGroup, result.Reasons)
	}
	if !reflect.DeepEqual(supplyChainMatchReasonCodes(result.Reasons), []string{SupplyChainMatchReasonHardConstraintsSatisfied}) {
		t.Fatalf("unexpected reasons: %+v", result.Reasons)
	}
	if !result.Price.Comparable || result.Price.Code != SupplyChainMatchPriceCodeComparable || result.Price.WithinBudget == nil || !*result.Price.WithinBudget {
		t.Fatalf("expected comparable within-budget price, got %+v", result.Price)
	}
	if result.Price.BudgetMax != "8000" || result.Price.SellerMinPrice != "7000" || result.Price.Currency != "CNY" || result.Price.Unit != "项目" || result.Price.BillingBasis != "服务费" {
		t.Fatalf("unexpected price detail: %+v", result.Price)
	}
}

func TestEvaluateSupplyChainMatchHandlesHardConstraintMismatchDespiteSemanticSimilarity(t *testing.T) {
	testCases := []struct {
		name               string
		mutate             func(*SupplyChainMatchBuyerFact, *SupplyChainMatchSellerFact)
		wantCode           string
		wantGroup          SupplyChainMatchRankingGroup
		wantClassification SupplyChainMatchClassification
	}{
		{
			name: "category mismatch",
			mutate: func(_ *SupplyChainMatchBuyerFact, seller *SupplyChainMatchSellerFact) {
				seller.Category = "小红书投放"
			},
			wantCode:           SupplyChainMatchReasonCategoryMismatch,
			wantGroup:          SupplyChainMatchRankingGroupPendingConfirmation,
			wantClassification: SupplyChainMatchClassificationPendingVerification,
		},
		{
			name: "location mismatch",
			mutate: func(_ *SupplyChainMatchBuyerFact, seller *SupplyChainMatchSellerFact) {
				seller.Location = "北京"
			},
			wantCode:           SupplyChainMatchReasonLocationMismatch,
			wantGroup:          SupplyChainMatchRankingGroupExcluded,
			wantClassification: SupplyChainMatchClassificationIncompatible,
		},
		{
			name: "delivery mode mismatch",
			mutate: func(_ *SupplyChainMatchBuyerFact, seller *SupplyChainMatchSellerFact) {
				seller.DeliveryMode = SupplyChainMatchDeliveryRemoteOnly
			},
			wantCode:           SupplyChainMatchReasonDeliveryModeMismatch,
			wantGroup:          SupplyChainMatchRankingGroupExcluded,
			wantClassification: SupplyChainMatchClassificationIncompatible,
		},
		{
			name: "quantity mismatch",
			mutate: func(buyer *SupplyChainMatchBuyerFact, seller *SupplyChainMatchSellerFact) {
				buyer.MinQuantity = "20"
				buyer.MaxQuantity = "30"
				seller.MinQuantity = "1"
				seller.MaxQuantity = "10"
			},
			wantCode:           SupplyChainMatchReasonQuantityMismatch,
			wantGroup:          SupplyChainMatchRankingGroupExcluded,
			wantClassification: SupplyChainMatchClassificationIncompatible,
		},
		{
			name: "time window mismatch",
			mutate: func(_ *SupplyChainMatchBuyerFact, seller *SupplyChainMatchSellerFact) {
				seller.TimeWindow = SupplyChainMatchTimeWindow{
					Start: supplyChainMatchTestTimePtr(time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)),
					End:   supplyChainMatchTestTimePtr(time.Date(2027, 1, 4, 0, 0, 0, 0, time.UTC)),
				}
			},
			wantCode:           SupplyChainMatchReasonTimeWindowMismatch,
			wantGroup:          SupplyChainMatchRankingGroupExcluded,
			wantClassification: SupplyChainMatchClassificationIncompatible,
		},
		{
			name: "budget exceeded",
			mutate: func(_ *SupplyChainMatchBuyerFact, seller *SupplyChainMatchSellerFact) {
				seller.Price.MinAmount = "9000"
				seller.Price.MaxAmount = "9000"
			},
			wantCode:           SupplyChainMatchReasonBudgetExceeded,
			wantGroup:          SupplyChainMatchRankingGroupExcluded,
			wantClassification: SupplyChainMatchClassificationIncompatible,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			buyer := supplyChainMatchTestBuyer()
			seller := supplyChainMatchTestSeller()
			testCase.mutate(&buyer, &seller)
			seller.SemanticSimilarity = 1.0

			result, err := EvaluateSupplyChainMatch(buyer, seller, supplyChainMatchTestNow())
			if err != nil {
				t.Fatalf("mismatch evaluation returned error: %v", err)
			}
			if result.Classification != testCase.wantClassification || result.RankingGroup != testCase.wantGroup {
				t.Fatalf("expected classification=%q group=%q, got classification=%q group=%q reasons=%v", testCase.wantClassification, testCase.wantGroup, result.Classification, result.RankingGroup, result.Reasons)
			}
			found := false
			for _, reason := range result.Reasons {
				if reason.Code == testCase.wantCode {
					found = true
				}
				if reason.Code == SupplyChainMatchReasonHardConstraintsSatisfied {
					t.Fatalf("incompatible result must not claim constraints satisfied: %+v", result.Reasons)
				}
			}
			if !found {
				t.Fatalf("missing reason code %q in %+v", testCase.wantCode, result.Reasons)
			}
			if testCase.wantCode == SupplyChainMatchReasonBudgetExceeded {
				if result.Price.WithinBudget == nil || *result.Price.WithinBudget {
					t.Fatalf("budget exceeded price must mark within budget false: %+v", result.Price)
				}
				if result.Price.Code != SupplyChainMatchPriceCodeBudgetExceeded {
					t.Fatalf("expected budget exceeded price code, got %+v", result.Price)
				}
			}
		})
	}
}

func TestEvaluateSupplyChainMatchMarksUnknownAsPendingVerification(t *testing.T) {
	buyer := supplyChainMatchTestBuyer()
	buyer.CategoryUnknown = true
	buyer.LocationUnknown = true
	buyer.TimeWindow.Unknown = true
	seller := supplyChainMatchTestSeller()
	seller.QuantityUnknown = true

	result, err := EvaluateSupplyChainMatch(buyer, seller, supplyChainMatchTestNow())
	if err != nil {
		t.Fatalf("pending evaluation returned error: %v", err)
	}
	if result.Classification != SupplyChainMatchClassificationPendingVerification || result.RankingGroup != SupplyChainMatchRankingGroupPendingConfirmation {
		t.Fatalf("unknown hard constraints must be pending verification, got classification=%q group=%q reasons=%v", result.Classification, result.RankingGroup, result.Reasons)
	}
	wantCodes := []string{
		SupplyChainMatchReasonCategoryUnknown,
		SupplyChainMatchReasonLocationUnknown,
		SupplyChainMatchReasonQuantityUnknown,
		SupplyChainMatchReasonTimeWindowUnknown,
	}
	if !reflect.DeepEqual(supplyChainMatchReasonCodes(result.Reasons), wantCodes) {
		t.Fatalf("pending reasons must be sorted deterministically: got %v want %v", supplyChainMatchReasonCodes(result.Reasons), wantCodes)
	}

	t.Run("missing seller location is pending", func(t *testing.T) {
		buyer := supplyChainMatchTestBuyer()
		seller := supplyChainMatchTestSeller()
		seller.LocationUnknown = true
		result, err := EvaluateSupplyChainMatch(buyer, seller, supplyChainMatchTestNow())
		if err != nil {
			t.Fatalf("evaluation returned error: %v", err)
		}
		if result.Classification != SupplyChainMatchClassificationPendingVerification || result.RankingGroup != SupplyChainMatchRankingGroupPendingConfirmation {
			t.Fatalf("unknown seller location must be pending, got %+v", result)
		}
		if !reflect.DeepEqual(supplyChainMatchReasonCodes(result.Reasons), []string{SupplyChainMatchReasonLocationUnknown}) {
			t.Fatalf("unexpected reasons: %+v", result.Reasons)
		}
	})

	t.Run("missing seller quantity is pending", func(t *testing.T) {
		buyer := supplyChainMatchTestBuyer()
		seller := supplyChainMatchTestSeller()
		seller.MinQuantity = ""
		seller.MaxQuantity = ""
		result, err := EvaluateSupplyChainMatch(buyer, seller, supplyChainMatchTestNow())
		if err != nil {
			t.Fatalf("evaluation returned error: %v", err)
		}
		if result.Classification != SupplyChainMatchClassificationPendingVerification {
			t.Fatalf("missing seller quantity must be pending, got %+v", result)
		}
		if !reflect.DeepEqual(supplyChainMatchReasonCodes(result.Reasons), []string{SupplyChainMatchReasonQuantityUnknown}) {
			t.Fatalf("unexpected reasons: %+v", result.Reasons)
		}
	})

	t.Run("definite mismatch wins over unknown", func(t *testing.T) {
		buyer := supplyChainMatchTestBuyer()
		buyer.CategoryUnknown = true
		seller := supplyChainMatchTestSeller()
		seller.Location = "北京"
		result, err := EvaluateSupplyChainMatch(buyer, seller, supplyChainMatchTestNow())
		if err != nil {
			t.Fatalf("evaluation returned error: %v", err)
		}
		if result.Classification != SupplyChainMatchClassificationIncompatible || result.RankingGroup != SupplyChainMatchRankingGroupExcluded {
			t.Fatalf("definite mismatch must be incompatible, got %+v", result)
		}
		wantCodes := []string{SupplyChainMatchReasonCategoryUnknown, SupplyChainMatchReasonLocationMismatch}
		if !reflect.DeepEqual(supplyChainMatchReasonCodes(result.Reasons), wantCodes) {
			t.Fatalf("unexpected reasons: got %v want %v", supplyChainMatchReasonCodes(result.Reasons), wantCodes)
		}
	})
}

func TestEvaluateSupplyChainMatchEnforcesEligibilityRules(t *testing.T) {
	testCases := []struct {
		name     string
		mutate   func(*SupplyChainMatchBuyerFact, *SupplyChainMatchSellerFact)
		wantCode string
	}{
		{
			name: "buyer not active",
			mutate: func(buyer *SupplyChainMatchBuyerFact, _ *SupplyChainMatchSellerFact) {
				buyer.Status = "review_required"
			},
			wantCode: SupplyChainMatchReasonBuyerNotActive,
		},
		{
			name: "seller not active",
			mutate: func(_ *SupplyChainMatchBuyerFact, seller *SupplyChainMatchSellerFact) {
				seller.Status = "fulfilled"
			},
			wantCode: SupplyChainMatchReasonSellerNotActive,
		},
		{
			name: "buyer role invalid",
			mutate: func(buyer *SupplyChainMatchBuyerFact, _ *SupplyChainMatchSellerFact) {
				buyer.Role = "seller"
			},
			wantCode: SupplyChainMatchReasonBuyerRoleInvalid,
		},
		{
			name: "seller role invalid",
			mutate: func(_ *SupplyChainMatchBuyerFact, seller *SupplyChainMatchSellerFact) {
				seller.Role = "buyer"
			},
			wantCode: SupplyChainMatchReasonSellerRoleInvalid,
		},
		{
			name: "tenant mismatch",
			mutate: func(_ *SupplyChainMatchBuyerFact, seller *SupplyChainMatchSellerFact) {
				seller.TenantID = 29
			},
			wantCode: SupplyChainMatchReasonTenantMismatch,
		},
		{
			name: "self pair forbidden",
			mutate: func(buyer *SupplyChainMatchBuyerFact, seller *SupplyChainMatchSellerFact) {
				seller.ItemID = buyer.ItemID
			},
			wantCode: SupplyChainMatchReasonSelfPairForbidden,
		},
		{
			name: "buyer revision invalid",
			mutate: func(buyer *SupplyChainMatchBuyerFact, _ *SupplyChainMatchSellerFact) {
				buyer.Revision = 0
			},
			wantCode: SupplyChainMatchReasonBuyerRevisionInvalid,
		},
		{
			name: "seller revision invalid",
			mutate: func(_ *SupplyChainMatchBuyerFact, seller *SupplyChainMatchSellerFact) {
				seller.Revision = -1
			},
			wantCode: SupplyChainMatchReasonSellerRevisionInvalid,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			buyer := supplyChainMatchTestBuyer()
			seller := supplyChainMatchTestSeller()
			testCase.mutate(&buyer, &seller)
			result, err := EvaluateSupplyChainMatch(buyer, seller, supplyChainMatchTestNow())
			if err != nil {
				t.Fatalf("eligibility evaluation returned error: %v", err)
			}
			if result.Classification != SupplyChainMatchClassificationIncompatible || result.RankingGroup != SupplyChainMatchRankingGroupExcluded {
				t.Fatalf("ineligible item must be incompatible, got classification=%q group=%q reasons=%v", result.Classification, result.RankingGroup, result.Reasons)
			}
			found := false
			for _, reason := range result.Reasons {
				if reason.Code == testCase.wantCode {
					found = true
				}
			}
			if !found {
				t.Fatalf("missing reason code %q in %+v", testCase.wantCode, result.Reasons)
			}
		})
	}
}

func TestEvaluateSupplyChainMatchValidityBoundaries(t *testing.T) {
	now := supplyChainMatchTestNow()

	t.Run("buyer valid from boundary is inclusive", func(t *testing.T) {
		buyer := supplyChainMatchTestBuyer()
		buyer.ValidFrom = supplyChainMatchTestTimePtr(now)
		seller := supplyChainMatchTestSeller()
		result, err := EvaluateSupplyChainMatch(buyer, seller, now)
		if err != nil {
			t.Fatalf("evaluation returned error: %v", err)
		}
		if result.Classification != SupplyChainMatchClassificationQualified {
			t.Fatalf("valid_from equal to now must be eligible, got %+v", result)
		}
	})

	t.Run("buyer valid until boundary is exclusive", func(t *testing.T) {
		buyer := supplyChainMatchTestBuyer()
		buyer.ValidUntil = supplyChainMatchTestTimePtr(now)
		seller := supplyChainMatchTestSeller()
		result, err := EvaluateSupplyChainMatch(buyer, seller, now)
		if err != nil {
			t.Fatalf("evaluation returned error: %v", err)
		}
		if result.Classification != SupplyChainMatchClassificationIncompatible {
			t.Fatalf("valid_until equal to now must be expired, got %+v", result)
		}
		if !reflect.DeepEqual(supplyChainMatchReasonCodes(result.Reasons), []string{SupplyChainMatchReasonBuyerExpired}) {
			t.Fatalf("unexpected reasons: %+v", result.Reasons)
		}
	})

	t.Run("seller valid from boundary is inclusive", func(t *testing.T) {
		buyer := supplyChainMatchTestBuyer()
		seller := supplyChainMatchTestSeller()
		seller.ValidFrom = supplyChainMatchTestTimePtr(now)
		result, err := EvaluateSupplyChainMatch(buyer, seller, now)
		if err != nil {
			t.Fatalf("evaluation returned error: %v", err)
		}
		if result.Classification != SupplyChainMatchClassificationQualified {
			t.Fatalf("seller valid_from equal to now must be eligible, got %+v", result)
		}
	})

	t.Run("seller valid until boundary is exclusive", func(t *testing.T) {
		buyer := supplyChainMatchTestBuyer()
		seller := supplyChainMatchTestSeller()
		seller.ValidUntil = supplyChainMatchTestTimePtr(now)
		result, err := EvaluateSupplyChainMatch(buyer, seller, now)
		if err != nil {
			t.Fatalf("evaluation returned error: %v", err)
		}
		if result.Classification != SupplyChainMatchClassificationIncompatible {
			t.Fatalf("seller valid_until equal to now must be expired, got %+v", result)
		}
		if !reflect.DeepEqual(supplyChainMatchReasonCodes(result.Reasons), []string{SupplyChainMatchReasonSellerExpired}) {
			t.Fatalf("unexpected reasons: %+v", result.Reasons)
		}
	})

	t.Run("not yet valid", func(t *testing.T) {
		buyer := supplyChainMatchTestBuyer()
		buyer.ValidFrom = supplyChainMatchTestTimePtr(now.Add(time.Nanosecond))
		seller := supplyChainMatchTestSeller()
		result, err := EvaluateSupplyChainMatch(buyer, seller, now)
		if err != nil {
			t.Fatalf("evaluation returned error: %v", err)
		}
		if result.Classification != SupplyChainMatchClassificationIncompatible {
			t.Fatalf("future valid_from must be ineligible, got %+v", result)
		}
		if !reflect.DeepEqual(supplyChainMatchReasonCodes(result.Reasons), []string{SupplyChainMatchReasonBuyerNotYetValid}) {
			t.Fatalf("unexpected reasons: %+v", result.Reasons)
		}
	})

	t.Run("invalid validity range", func(t *testing.T) {
		buyer := supplyChainMatchTestBuyer()
		buyer.ValidFrom = supplyChainMatchTestTimePtr(now.Add(time.Hour))
		buyer.ValidUntil = supplyChainMatchTestTimePtr(now.Add(time.Hour))
		seller := supplyChainMatchTestSeller()
		result, err := EvaluateSupplyChainMatch(buyer, seller, now)
		if err != nil {
			t.Fatalf("evaluation returned error: %v", err)
		}
		if result.Classification != SupplyChainMatchClassificationIncompatible {
			t.Fatalf("invalid validity range must be ineligible, got %+v", result)
		}
		found := false
		for _, reason := range result.Reasons {
			if reason.Code == SupplyChainMatchReasonBuyerValidityInvalid {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing validity invalid reason: %+v", result.Reasons)
		}
	})

	t.Run("open ended validity is allowed", func(t *testing.T) {
		buyer := supplyChainMatchTestBuyer()
		buyer.ValidFrom = nil
		buyer.ValidUntil = nil
		seller := supplyChainMatchTestSeller()
		result, err := EvaluateSupplyChainMatch(buyer, seller, now)
		if err != nil {
			t.Fatalf("evaluation returned error: %v", err)
		}
		if result.Classification != SupplyChainMatchClassificationQualified {
			t.Fatalf("open ended validity must be eligible, got %+v", result)
		}
	})
}

func TestEvaluateSupplyChainMatchPriceComparability(t *testing.T) {
	testCases := []struct {
		name           string
		mutate         func(*SupplyChainMatchBuyerFact, *SupplyChainMatchSellerFact)
		wantComparable bool
		wantCode       string
	}{
		{
			name: "currency mismatch",
			mutate: func(_ *SupplyChainMatchBuyerFact, seller *SupplyChainMatchSellerFact) {
				seller.Price.Currency = "USD"
			},
			wantComparable: false,
			wantCode:       SupplyChainMatchPriceCodeCurrencyMismatch,
		},
		{
			name: "unit mismatch",
			mutate: func(buyer *SupplyChainMatchBuyerFact, seller *SupplyChainMatchSellerFact) {
				buyer.Budget.Unit = "元/小时"
				seller.Price.Unit = "元/次"
			},
			wantComparable: false,
			wantCode:       SupplyChainMatchPriceCodeUnitMismatch,
		},
		{
			name: "billing basis mismatch",
			mutate: func(_ *SupplyChainMatchBuyerFact, seller *SupplyChainMatchSellerFact) {
				seller.Price.BillingBasis = "总价"
			},
			wantComparable: false,
			wantCode:       SupplyChainMatchPriceCodeBillingBasisMismatch,
		},
		{
			name: "missing currency",
			mutate: func(_ *SupplyChainMatchBuyerFact, seller *SupplyChainMatchSellerFact) {
				seller.Price.Currency = ""
			},
			wantComparable: false,
			wantCode:       SupplyChainMatchPriceCodeCurrencyMissing,
		},
		{
			name: "missing unit",
			mutate: func(_ *SupplyChainMatchBuyerFact, seller *SupplyChainMatchSellerFact) {
				seller.Price.Unit = " "
			},
			wantComparable: false,
			wantCode:       SupplyChainMatchPriceCodeUnitMissing,
		},
		{
			name: "missing billing basis",
			mutate: func(_ *SupplyChainMatchBuyerFact, seller *SupplyChainMatchSellerFact) {
				seller.Price.BillingBasis = ""
			},
			wantComparable: false,
			wantCode:       SupplyChainMatchPriceCodeBillingBasisMissing,
		},
		{
			name: "seller negotiable",
			mutate: func(_ *SupplyChainMatchBuyerFact, seller *SupplyChainMatchSellerFact) {
				seller.Price = SupplyChainMatchPrice{Status: SupplyChainMatchPriceNegotiable, Currency: "CNY", Unit: "项目", BillingBasis: "服务费"}
			},
			wantComparable: false,
			wantCode:       SupplyChainMatchPriceCodeNegotiable,
		},
		{
			name: "seller unknown price",
			mutate: func(_ *SupplyChainMatchBuyerFact, seller *SupplyChainMatchSellerFact) {
				seller.Price = SupplyChainMatchPrice{Status: SupplyChainMatchPriceUnknown}
			},
			wantComparable: false,
			wantCode:       SupplyChainMatchPriceCodeUnknown,
		},
		{
			name: "seller missing price",
			mutate: func(_ *SupplyChainMatchBuyerFact, seller *SupplyChainMatchSellerFact) {
				seller.Price = SupplyChainMatchPrice{}
			},
			wantComparable: false,
			wantCode:       SupplyChainMatchPriceCodeMissing,
		},
		{
			name: "buyer missing budget",
			mutate: func(buyer *SupplyChainMatchBuyerFact, _ *SupplyChainMatchSellerFact) {
				buyer.Budget = SupplyChainMatchPrice{}
			},
			wantComparable: false,
			wantCode:       SupplyChainMatchPriceCodeMissing,
		},
		{
			name: "free versus quoted",
			mutate: func(buyer *SupplyChainMatchBuyerFact, _ *SupplyChainMatchSellerFact) {
				buyer.Budget = SupplyChainMatchPrice{Status: SupplyChainMatchPriceFree}
			},
			wantComparable: false,
			wantCode:       SupplyChainMatchPriceCodeFreeIncomparable,
		},
		{
			name: "both free",
			mutate: func(buyer *SupplyChainMatchBuyerFact, seller *SupplyChainMatchSellerFact) {
				buyer.Budget = SupplyChainMatchPrice{Status: SupplyChainMatchPriceFree}
				seller.Price = SupplyChainMatchPrice{Status: SupplyChainMatchPriceFree}
			},
			wantComparable: true,
			wantCode:       SupplyChainMatchPriceCodeComparableFree,
		},
		{
			name: "budget equality is within budget",
			mutate: func(_ *SupplyChainMatchBuyerFact, seller *SupplyChainMatchSellerFact) {
				seller.Price.MinAmount = "8000"
				seller.Price.MaxAmount = "8000"
			},
			wantComparable: true,
			wantCode:       SupplyChainMatchPriceCodeComparable,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			buyer := supplyChainMatchTestBuyer()
			seller := supplyChainMatchTestSeller()
			testCase.mutate(&buyer, &seller)
			result, err := EvaluateSupplyChainMatch(buyer, seller, supplyChainMatchTestNow())
			if err != nil {
				t.Fatalf("price evaluation returned error: %v", err)
			}
			if result.Classification != SupplyChainMatchClassificationQualified || result.RankingGroup != SupplyChainMatchRankingGroupExact {
				t.Fatalf("incomparable price must keep candidate qualified, got classification=%q group=%q reasons=%+v", result.Classification, result.RankingGroup, result.Reasons)
			}
			if result.Price.Comparable != testCase.wantComparable || result.Price.Code != testCase.wantCode {
				t.Fatalf("unexpected price evaluation: got comparable=%v code=%q reason=%q want comparable=%v code=%q", result.Price.Comparable, result.Price.Code, result.Price.Reason, testCase.wantComparable, testCase.wantCode)
			}
			if result.Price.Reason == "" {
				t.Fatalf("price evaluation must explain comparability: %+v", result.Price)
			}
			if testCase.wantCode != SupplyChainMatchPriceCodeComparableFree && result.Price.SellerMinPrice == "0" {
				t.Fatalf("empty or incomparable price must not be treated as zero: %+v", result.Price)
			}
		})
	}
}

func TestEvaluateSupplyChainMatchPreferencesAreSoftAndLocalized(t *testing.T) {
	buyer := supplyChainMatchTestBuyer()
	buyer.Preferences = []string{" 美业 ", "剪辑", "美业"}
	seller := supplyChainMatchTestSeller()
	seller.Attributes = []string{"美业"}

	result, err := EvaluateSupplyChainMatch(buyer, seller, supplyChainMatchTestNow())
	if err != nil {
		t.Fatalf("preference evaluation returned error: %v", err)
	}
	if result.Classification != SupplyChainMatchClassificationQualified || result.RankingGroup != SupplyChainMatchRankingGroupPartial {
		t.Fatalf("unmet preferences must stay qualified partial fit, got classification=%q group=%q reasons=%+v", result.Classification, result.RankingGroup, result.Reasons)
	}
	if !reflect.DeepEqual(result.UnmetPreferences, []string{"剪辑"}) {
		t.Fatalf("unexpected unmet preferences: %v", result.UnmetPreferences)
	}
	if !reflect.DeepEqual(supplyChainMatchReasonCodes(result.Reasons), []string{SupplyChainMatchReasonPreferencesPartialFit}) {
		t.Fatalf("unexpected reasons: %+v", result.Reasons)
	}

	t.Run("matching preferences are case insensitive", func(t *testing.T) {
		buyer := supplyChainMatchTestBuyer()
		buyer.Preferences = []string{"Ads"}
		seller := supplyChainMatchTestSeller()
		seller.Attributes = []string{" ads "}
		result, err := EvaluateSupplyChainMatch(buyer, seller, supplyChainMatchTestNow())
		if err != nil {
			t.Fatalf("preference evaluation returned error: %v", err)
		}
		if result.RankingGroup != SupplyChainMatchRankingGroupExact || len(result.UnmetPreferences) != 0 {
			t.Fatalf("matched preferences should be exact fit, got %+v", result)
		}
	})
}

func TestEvaluateSupplyChainMatchDeliveryAndLocationRules(t *testing.T) {
	testCases := []struct {
		name               string
		mutate             func(*SupplyChainMatchBuyerFact, *SupplyChainMatchSellerFact)
		wantClassification SupplyChainMatchClassification
		wantCode           string
	}{
		{
			name: "remote only pair ignores location",
			mutate: func(buyer *SupplyChainMatchBuyerFact, seller *SupplyChainMatchSellerFact) {
				buyer.DeliveryMode = SupplyChainMatchDeliveryRemoteOnly
				buyer.Location = "上海"
				seller.DeliveryMode = SupplyChainMatchDeliveryRemoteOnly
				seller.Location = "北京"
			},
			wantClassification: SupplyChainMatchClassificationQualified,
			wantCode:           SupplyChainMatchReasonHardConstraintsSatisfied,
		},
		{
			name: "remote allowed buyer accepts remote only seller",
			mutate: func(buyer *SupplyChainMatchBuyerFact, seller *SupplyChainMatchSellerFact) {
				buyer.DeliveryMode = SupplyChainMatchDeliveryRemoteAllowed
				seller.DeliveryMode = SupplyChainMatchDeliveryRemoteOnly
				seller.Location = ""
			},
			wantClassification: SupplyChainMatchClassificationQualified,
			wantCode:           SupplyChainMatchReasonHardConstraintsSatisfied,
		},
		{
			name: "remote allowed buyer accepts onsite seller in location",
			mutate: func(buyer *SupplyChainMatchBuyerFact, seller *SupplyChainMatchSellerFact) {
				buyer.DeliveryMode = SupplyChainMatchDeliveryRemoteAllowed
				seller.DeliveryMode = SupplyChainMatchDeliveryOnsiteOnly
				seller.Location = "上海"
			},
			wantClassification: SupplyChainMatchClassificationQualified,
			wantCode:           SupplyChainMatchReasonHardConstraintsSatisfied,
		},
		{
			name: "remote allowed buyer rejects onsite seller elsewhere",
			mutate: func(buyer *SupplyChainMatchBuyerFact, seller *SupplyChainMatchSellerFact) {
				buyer.DeliveryMode = SupplyChainMatchDeliveryRemoteAllowed
				seller.DeliveryMode = SupplyChainMatchDeliveryOnsiteOnly
				seller.Location = "北京"
			},
			wantClassification: SupplyChainMatchClassificationIncompatible,
			wantCode:           SupplyChainMatchReasonLocationMismatch,
		},
		{
			name: "onsite buyer rejects remote only seller",
			mutate: func(_ *SupplyChainMatchBuyerFact, seller *SupplyChainMatchSellerFact) {
				seller.DeliveryMode = SupplyChainMatchDeliveryRemoteOnly
			},
			wantClassification: SupplyChainMatchClassificationIncompatible,
			wantCode:           SupplyChainMatchReasonDeliveryModeMismatch,
		},
		{
			name: "onsite buyer requires seller delivery mode",
			mutate: func(_ *SupplyChainMatchBuyerFact, seller *SupplyChainMatchSellerFact) {
				seller.DeliveryMode = ""
			},
			wantClassification: SupplyChainMatchClassificationPendingVerification,
			wantCode:           SupplyChainMatchReasonDeliveryModeUnknown,
		},
		{
			name: "onsite buyer requires known seller location",
			mutate: func(_ *SupplyChainMatchBuyerFact, seller *SupplyChainMatchSellerFact) {
				seller.LocationUnknown = true
			},
			wantClassification: SupplyChainMatchClassificationPendingVerification,
			wantCode:           SupplyChainMatchReasonLocationUnknown,
		},
		{
			name: "unknown buyer location is pending",
			mutate: func(buyer *SupplyChainMatchBuyerFact, _ *SupplyChainMatchSellerFact) {
				buyer.LocationUnknown = true
			},
			wantClassification: SupplyChainMatchClassificationPendingVerification,
			wantCode:           SupplyChainMatchReasonLocationUnknown,
		},
		{
			name: "unknown buyer delivery mode is pending",
			mutate: func(buyer *SupplyChainMatchBuyerFact, _ *SupplyChainMatchSellerFact) {
				buyer.DeliveryMode = SupplyChainMatchDeliveryUnknown
			},
			wantClassification: SupplyChainMatchClassificationPendingVerification,
			wantCode:           SupplyChainMatchReasonDeliveryModeUnknown,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			buyer := supplyChainMatchTestBuyer()
			seller := supplyChainMatchTestSeller()
			testCase.mutate(&buyer, &seller)
			result, err := EvaluateSupplyChainMatch(buyer, seller, supplyChainMatchTestNow())
			if err != nil {
				t.Fatalf("delivery evaluation returned error: %v", err)
			}
			if result.Classification != testCase.wantClassification {
				t.Fatalf("unexpected classification: got %q want %q reasons=%+v", result.Classification, testCase.wantClassification, result.Reasons)
			}
			found := false
			for _, reason := range result.Reasons {
				if reason.Code == testCase.wantCode {
					found = true
				}
			}
			if !found {
				t.Fatalf("missing reason code %q in %+v", testCase.wantCode, result.Reasons)
			}
		})
	}
}

func TestEvaluateSupplyChainMatchQuantityAndTimeWindowBoundaries(t *testing.T) {
	t.Run("quantity ranges overlap", func(t *testing.T) {
		buyer := supplyChainMatchTestBuyer()
		buyer.MinQuantity = "2"
		buyer.MaxQuantity = "10"
		seller := supplyChainMatchTestSeller()
		seller.MinQuantity = "5"
		seller.MaxQuantity = "20"
		result, err := EvaluateSupplyChainMatch(buyer, seller, supplyChainMatchTestNow())
		if err != nil {
			t.Fatalf("quantity evaluation returned error: %v", err)
		}
		if result.Classification != SupplyChainMatchClassificationQualified {
			t.Fatalf("overlapping quantity ranges must qualify, got %+v", result)
		}
	})

	t.Run("quantity boundary equality overlaps", func(t *testing.T) {
		buyer := supplyChainMatchTestBuyer()
		buyer.MinQuantity = ""
		buyer.MaxQuantity = "10"
		seller := supplyChainMatchTestSeller()
		seller.MinQuantity = "10"
		seller.MaxQuantity = ""
		result, err := EvaluateSupplyChainMatch(buyer, seller, supplyChainMatchTestNow())
		if err != nil {
			t.Fatalf("quantity evaluation returned error: %v", err)
		}
		if result.Classification != SupplyChainMatchClassificationQualified {
			t.Fatalf("touching quantity ranges must overlap, got %+v", result)
		}
	})

	t.Run("touching time windows do not overlap", func(t *testing.T) {
		buyer := supplyChainMatchTestBuyer()
		buyer.TimeWindow = SupplyChainMatchTimeWindow{
			Start: supplyChainMatchTestTimePtr(time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)),
			End:   supplyChainMatchTestTimePtr(time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)),
		}
		seller := supplyChainMatchTestSeller()
		seller.TimeWindow = SupplyChainMatchTimeWindow{
			Start: supplyChainMatchTestTimePtr(time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)),
			End:   supplyChainMatchTestTimePtr(time.Date(2027, 1, 4, 0, 0, 0, 0, time.UTC)),
		}
		result, err := EvaluateSupplyChainMatch(buyer, seller, supplyChainMatchTestNow())
		if err != nil {
			t.Fatalf("time window evaluation returned error: %v", err)
		}
		if result.Classification != SupplyChainMatchClassificationIncompatible {
			t.Fatalf("touching time windows must not overlap, got %+v", result)
		}
		if !reflect.DeepEqual(supplyChainMatchReasonCodes(result.Reasons), []string{SupplyChainMatchReasonTimeWindowMismatch}) {
			t.Fatalf("unexpected reasons: %+v", result.Reasons)
		}
	})

	t.Run("open ended seller time window overlaps", func(t *testing.T) {
		buyer := supplyChainMatchTestBuyer()
		buyer.TimeWindow = SupplyChainMatchTimeWindow{
			Start: supplyChainMatchTestTimePtr(time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)),
			End:   supplyChainMatchTestTimePtr(time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)),
		}
		seller := supplyChainMatchTestSeller()
		seller.TimeWindow = SupplyChainMatchTimeWindow{
			Start: nil,
			End:   supplyChainMatchTestTimePtr(time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)),
		}
		result, err := EvaluateSupplyChainMatch(buyer, seller, supplyChainMatchTestNow())
		if err != nil {
			t.Fatalf("time window evaluation returned error: %v", err)
		}
		if result.Classification != SupplyChainMatchClassificationQualified {
			t.Fatalf("open ended overlapping time window must qualify, got %+v", result)
		}
	})

	t.Run("unknown seller time window is pending", func(t *testing.T) {
		buyer := supplyChainMatchTestBuyer()
		seller := supplyChainMatchTestSeller()
		seller.TimeWindow = SupplyChainMatchTimeWindow{Unknown: true}
		result, err := EvaluateSupplyChainMatch(buyer, seller, supplyChainMatchTestNow())
		if err != nil {
			t.Fatalf("time window evaluation returned error: %v", err)
		}
		if result.Classification != SupplyChainMatchClassificationPendingVerification {
			t.Fatalf("unknown time window must be pending, got %+v", result)
		}
		if !reflect.DeepEqual(supplyChainMatchReasonCodes(result.Reasons), []string{SupplyChainMatchReasonTimeWindowUnknown}) {
			t.Fatalf("unexpected reasons: %+v", result.Reasons)
		}
	})
}

func TestEvaluateSupplyChainMatchRejectsInvalidInput(t *testing.T) {
	testCases := []struct {
		name   string
		mutate func(*SupplyChainMatchBuyerFact, *SupplyChainMatchSellerFact)
		now    time.Time
	}{
		{
			name: "zero current time",
			mutate: func(_ *SupplyChainMatchBuyerFact, _ *SupplyChainMatchSellerFact) {
			},
			now: time.Time{},
		},
		{
			name: "malformed quantity",
			mutate: func(buyer *SupplyChainMatchBuyerFact, _ *SupplyChainMatchSellerFact) {
				buyer.MinQuantity = "twenty"
			},
			now: supplyChainMatchTestNow(),
		},
		{
			name: "inverted quantity range",
			mutate: func(buyer *SupplyChainMatchBuyerFact, _ *SupplyChainMatchSellerFact) {
				buyer.MinQuantity = "10"
				buyer.MaxQuantity = "2"
			},
			now: supplyChainMatchTestNow(),
		},
		{
			name: "quoted price without amount",
			mutate: func(_ *SupplyChainMatchBuyerFact, seller *SupplyChainMatchSellerFact) {
				seller.Price.MinAmount = ""
				seller.Price.MaxAmount = ""
			},
			now: supplyChainMatchTestNow(),
		},
		{
			name: "malformed price",
			mutate: func(_ *SupplyChainMatchBuyerFact, seller *SupplyChainMatchSellerFact) {
				seller.Price.MinAmount = "7,000"
			},
			now: supplyChainMatchTestNow(),
		},
		{
			name: "inverted time window",
			mutate: func(buyer *SupplyChainMatchBuyerFact, _ *SupplyChainMatchSellerFact) {
				buyer.TimeWindow.End = buyer.TimeWindow.Start
			},
			now: supplyChainMatchTestNow(),
		},
		{
			name: "invalid buyer delivery mode",
			mutate: func(buyer *SupplyChainMatchBuyerFact, _ *SupplyChainMatchSellerFact) {
				buyer.DeliveryMode = "hybrid"
			},
			now: supplyChainMatchTestNow(),
		},
		{
			name: "invalid seller delivery mode",
			mutate: func(_ *SupplyChainMatchBuyerFact, seller *SupplyChainMatchSellerFact) {
				seller.DeliveryMode = SupplyChainMatchDeliveryOnsiteRequired
			},
			now: supplyChainMatchTestNow(),
		},
		{
			name: "invalid price status",
			mutate: func(_ *SupplyChainMatchBuyerFact, seller *SupplyChainMatchSellerFact) {
				seller.Price.Status = "approximate"
			},
			now: supplyChainMatchTestNow(),
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			buyer := supplyChainMatchTestBuyer()
			seller := supplyChainMatchTestSeller()
			testCase.mutate(&buyer, &seller)
			_, err := EvaluateSupplyChainMatch(buyer, seller, testCase.now)
			if !errors.Is(err, ErrInvalidSupplyChainMatchEvaluation) {
				t.Fatalf("invalid input must return ErrInvalidSupplyChainMatchEvaluation, got %v", err)
			}
		})
	}
}

func TestRankSupplyChainMatchCandidatesOrdersFitGroupBeforePriceAndIsOrderIndependent(t *testing.T) {
	buyer := supplyChainMatchTestBuyer()
	buyer.Preferences = []string{"美业"}
	now := supplyChainMatchTestNow()

	exactLow := supplyChainMatchTestSeller()
	exactLow.ItemID = "seller-exact-low"
	exactLow.Price.MinAmount = "7000"
	exactLow.Price.MaxAmount = "7000"
	exactLow.Attributes = []string{"美业"}

	exactHigh := supplyChainMatchTestSeller()
	exactHigh.ItemID = "seller-exact-high"
	exactHigh.Price.MinAmount = "8000"
	exactHigh.Price.MaxAmount = "8000"
	exactHigh.Attributes = []string{"美业"}

	exactComparableTieA := supplyChainMatchTestSeller()
	exactComparableTieA.ItemID = "seller-a"
	exactComparableTieA.Price.MinAmount = "7500"
	exactComparableTieA.Price.MaxAmount = "7500"
	exactComparableTieA.Attributes = []string{"美业"}

	exactComparableTieZ := supplyChainMatchTestSeller()
	exactComparableTieZ.ItemID = "seller-z"
	exactComparableTieZ.Price.MinAmount = "7500"
	exactComparableTieZ.Price.MaxAmount = "7500"
	exactComparableTieZ.Attributes = []string{"美业"}

	exactIncomparable := supplyChainMatchTestSeller()
	exactIncomparable.ItemID = "seller-exact-incomparable"
	exactIncomparable.Price = SupplyChainMatchPrice{Status: SupplyChainMatchPriceNegotiable, Currency: "CNY", Unit: "项目", BillingBasis: "服务费"}
	exactIncomparable.Attributes = []string{"美业"}

	partialCheap := supplyChainMatchTestSeller()
	partialCheap.ItemID = "seller-partial-cheap"
	partialCheap.Price.MinAmount = "1000"
	partialCheap.Price.MaxAmount = "1000"
	partialCheap.Attributes = nil

	pendingCheap := supplyChainMatchTestSeller()
	pendingCheap.ItemID = "seller-pending-cheap"
	pendingCheap.Price.MinAmount = "500"
	pendingCheap.Price.MaxAmount = "500"
	pendingCheap.QuantityUnknown = true
	pendingCheap.Attributes = []string{"美业"}

	excludedPenny := supplyChainMatchTestSeller()
	excludedPenny.ItemID = "seller-excluded-penny"
	excludedPenny.Category = "小红书投放"
	excludedPenny.Price.MinAmount = "100"
	excludedPenny.Price.MaxAmount = "100"
	excludedPenny.Attributes = []string{"美业"}

	sellers := []SupplyChainMatchSellerFact{
		exactHigh,
		excludedPenny,
		pendingCheap,
		exactComparableTieZ,
		exactLow,
		partialCheap,
		exactIncomparable,
		exactComparableTieA,
	}

	ranking, err := RankSupplyChainMatchCandidates(SupplyChainMatchRankingInput{Buyer: buyer, Sellers: sellers, Now: now})
	if err != nil {
		t.Fatalf("ranking failed: %v", err)
	}
	if ranking.RuleVersion != SupplyChainMatchRuleVersion {
		t.Fatalf("unexpected rule version: got %q", ranking.RuleVersion)
	}
	if ranking.BuyerItemID != buyer.ItemID || ranking.BuyerRevision != buyer.Revision {
		t.Fatalf("unexpected ranking identity: %+v", ranking)
	}
	wantOrder := []string{
		"seller-exact-low",
		"seller-a",
		"seller-z",
		"seller-exact-high",
		"seller-exact-incomparable",
		"seller-partial-cheap",
		"seller-excluded-penny",
		"seller-pending-cheap",
	}
	gotOrder := make([]string, len(ranking.Results))
	for index, result := range ranking.Results {
		gotOrder[index] = result.SellerItemID
	}
	if !reflect.DeepEqual(gotOrder, wantOrder) {
		t.Fatalf("unexpected candidate order: got %v want %v", gotOrder, wantOrder)
	}
	wantGroups := []SupplyChainMatchRankingGroup{
		SupplyChainMatchRankingGroupExact,
		SupplyChainMatchRankingGroupExact,
		SupplyChainMatchRankingGroupExact,
		SupplyChainMatchRankingGroupExact,
		SupplyChainMatchRankingGroupExact,
		SupplyChainMatchRankingGroupPartial,
		SupplyChainMatchRankingGroupPendingConfirmation,
		SupplyChainMatchRankingGroupPendingConfirmation,
	}
	gotGroups := make([]SupplyChainMatchRankingGroup, len(ranking.Results))
	for index, result := range ranking.Results {
		gotGroups[index] = result.RankingGroup
	}
	if !reflect.DeepEqual(gotGroups, wantGroups) {
		t.Fatalf("unexpected ranking groups: got %v want %v", gotGroups, wantGroups)
	}
	if ranking.QualifiedCount != 6 || ranking.PendingVerificationCount != 2 || ranking.IncompatibleCount != 0 {
		t.Fatalf("unexpected counts: %+v", ranking)
	}

	reversed := make([]SupplyChainMatchSellerFact, len(sellers))
	for index := range sellers {
		reversed[len(sellers)-1-index] = sellers[index]
	}
	reversedRanking, err := RankSupplyChainMatchCandidates(SupplyChainMatchRankingInput{Buyer: buyer, Sellers: reversed, Now: now})
	if err != nil {
		t.Fatalf("reversed ranking failed: %v", err)
	}
	if !reflect.DeepEqual(ranking, reversedRanking) {
		t.Fatalf("ranking must not depend on input order:\nfirst=%+v\nreversed=%+v", ranking, reversedRanking)
	}

	repeatedEvaluation, err := EvaluateSupplyChainMatch(buyer, exactLow, now)
	if err != nil {
		t.Fatalf("repeated evaluation failed: %v", err)
	}
	repeatedEvaluationAgain, err := EvaluateSupplyChainMatch(buyer, exactLow, now)
	if err != nil {
		t.Fatalf("second repeated evaluation failed: %v", err)
	}
	if !reflect.DeepEqual(repeatedEvaluation, repeatedEvaluationAgain) {
		t.Fatalf("same input must produce identical output: first=%+v second=%+v", repeatedEvaluation, repeatedEvaluationAgain)
	}
}

func TestEvaluateSupplyChainMatchHardConstraintsUseListingFacts(t *testing.T) {
	now := supplyChainMatchTestNow()
	final3Buyer := func() SupplyChainMatchBuyerFact {
		buyer := supplyChainMatchTestBuyer()
		buyer.ItemID = "buyer-final3"
		buyer.Title = "上海静安区高中物理一对一家教"
		buyer.Description = "需要上海静安区高中物理一对一家教"
		buyer.Category = "家教服务"
		buyer.Location = "上海静安区"
		buyer.DeliveryMode = SupplyChainMatchDeliveryOnsiteRequired
		buyer.Specifications = []string{"高中", "高中物理", "一对一", "重点中学教学经验"}
		buyer.Preferences = []string{"希望有重点中学教学经验"}
		buyer.HardConstraints = []string{"上海静安区", "高中物理", "每周二晚上"}
		return buyer
	}
	final3Seller := func() SupplyChainMatchSellerFact {
		seller := supplyChainMatchTestSeller()
		seller.ItemID = "seller-final3"
		seller.Title = "上海静安区高中物理一对一家教"
		seller.Description = "提供上海静安区高中物理一对一家教"
		seller.Category = "家教服务"
		seller.Location = "上海静安区"
		seller.DeliveryMode = SupplyChainMatchDeliveryOnsiteOnly
		seller.Specifications = []string{"高中", "物理", "一对一", "重点中学教学经验"}
		seller.TimeWindow.Raw = "每周二晚上"
		return seller
	}

	t.Run("buyer hard constraints matched by seller listing facts", func(t *testing.T) {
		result, err := EvaluateSupplyChainMatch(final3Buyer(), final3Seller(), now)
		if err != nil {
			t.Fatalf("evaluation failed: %v", err)
		}
		if result.Classification != SupplyChainMatchClassificationQualified {
			t.Fatalf("seller listing facts must satisfy buyer hard constraints, got classification=%q group=%q reasons=%+v", result.Classification, result.RankingGroup, result.Reasons)
		}
		for _, reason := range result.Reasons {
			if reason.Code == SupplyChainMatchReasonHardConstraintsUnmet || reason.Code == SupplyChainMatchReasonHardConstraintsUnknown {
				t.Fatalf("matched listing facts must not produce hard constraint failure: %+v", result.Reasons)
			}
		}
	})

	t.Run("seller hard constraints matched by buyer listing facts", func(t *testing.T) {
		buyer := final3Buyer()
		buyer.Preferences = nil
		buyer.TimeWindow.Raw = "每周二晚上"
		seller := final3Seller()
		seller.HardConstraints = []string{"上海静安区", "高中物理", "每周二晚上"}
		result, err := EvaluateSupplyChainMatch(buyer, seller, now)
		if err != nil {
			t.Fatalf("evaluation failed: %v", err)
		}
		if result.Classification != SupplyChainMatchClassificationQualified || result.RankingGroup != SupplyChainMatchRankingGroupExact {
			t.Fatalf("buyer listing facts must satisfy seller hard constraints, got classification=%q group=%q reasons=%+v", result.Classification, result.RankingGroup, result.Reasons)
		}
		if !reflect.DeepEqual(supplyChainMatchReasonCodes(result.Reasons), []string{SupplyChainMatchReasonHardConstraintsSatisfied}) {
			t.Fatalf("unexpected reasons: %+v", result.Reasons)
		}
	})

	t.Run("unmatched hard constraint stays incompatible", func(t *testing.T) {
		buyer := final3Buyer()
		buyer.HardConstraints = append(buyer.HardConstraints, "北京朝阳")
		result, err := EvaluateSupplyChainMatch(buyer, final3Seller(), now)
		if err != nil {
			t.Fatalf("evaluation failed: %v", err)
		}
		if result.Classification != SupplyChainMatchClassificationIncompatible || result.RankingGroup != SupplyChainMatchRankingGroupExcluded {
			t.Fatalf("genuinely unmet hard constraint must be excluded, got classification=%q group=%q reasons=%+v", result.Classification, result.RankingGroup, result.Reasons)
		}
		found := false
		for _, reason := range result.Reasons {
			if reason.Code == SupplyChainMatchReasonHardConstraintsUnmet {
				found = true
			}
		}
		if !found {
			t.Fatalf("unmet hard constraint reason missing: %+v", result.Reasons)
		}
	})

	t.Run("candidate without listing tokens stays pending", func(t *testing.T) {
		buyer := SupplyChainMatchBuyerFact{
			TenantID: 17, ItemID: "buyer-pending", CustomerID: "customer-a", Role: "buyer",
			Revision: 1, Status: "active", HardConstraints: []string{"高中物理"},
		}
		seller := SupplyChainMatchSellerFact{
			TenantID: 17, ItemID: "seller-pending", CustomerID: "customer-b", Role: "seller",
			Revision: 1, Status: "active",
		}
		result, err := EvaluateSupplyChainMatch(buyer, seller, now)
		if err != nil {
			t.Fatalf("evaluation failed: %v", err)
		}
		if result.Classification != SupplyChainMatchClassificationPendingVerification || result.RankingGroup != SupplyChainMatchRankingGroupPendingConfirmation {
			t.Fatalf("empty listing tokens must stay pending, got classification=%q group=%q reasons=%+v", result.Classification, result.RankingGroup, result.Reasons)
		}
		if !reflect.DeepEqual(supplyChainMatchReasonCodes(result.Reasons), []string{SupplyChainMatchReasonHardConstraintsUnknown}) {
			t.Fatalf("unexpected pending reasons: %+v", result.Reasons)
		}
	})

	t.Run("buyer without listing tokens stays pending for seller hard constraints", func(t *testing.T) {
		buyer := SupplyChainMatchBuyerFact{
			TenantID: 17, ItemID: "buyer-pending", CustomerID: "customer-a", Role: "buyer",
			Revision: 1, Status: "active",
		}
		seller := SupplyChainMatchSellerFact{
			TenantID: 17, ItemID: "seller-pending", CustomerID: "customer-b", Role: "seller",
			Revision: 1, Status: "active", HardConstraints: []string{"高中物理"},
		}
		result, err := EvaluateSupplyChainMatch(buyer, seller, now)
		if err != nil {
			t.Fatalf("evaluation failed: %v", err)
		}
		if result.Classification != SupplyChainMatchClassificationPendingVerification || result.RankingGroup != SupplyChainMatchRankingGroupPendingConfirmation {
			t.Fatalf("empty buyer tokens must stay pending, got classification=%q group=%q reasons=%+v", result.Classification, result.RankingGroup, result.Reasons)
		}
		if !reflect.DeepEqual(supplyChainMatchReasonCodes(result.Reasons), []string{SupplyChainMatchReasonHardConstraintsUnknown}) {
			t.Fatalf("unexpected pending reasons: %+v", result.Reasons)
		}
	})
}

func TestEvaluateSupplyChainMatchIgnoresBudgetPhraseInHardConstraints(t *testing.T) {
	now := supplyChainMatchTestNow()
	buyer := supplyChainMatchTestBuyer()
	buyer.Category = "宠物美容上门服务"
	buyer.Title = "上海浦东宠物美容上门服务需求"
	buyer.Description = "需要上海浦东宠物美容上门服务，每次预算300元，周末可以上门。"
	buyer.Location = "上海浦东"
	buyer.DeliveryMode = SupplyChainMatchDeliveryOnsiteRequired
	buyer.HardConstraints = []string{"上海浦东", "每次预算300元"}
	buyer.Budget = SupplyChainMatchPrice{Status: SupplyChainMatchPriceQuoted, MinAmount: "300", MaxAmount: "300", Currency: "CNY", Unit: "次", BillingBasis: "每次"}
	seller := supplyChainMatchTestSeller()
	seller.Category = "宠物美容服务"
	seller.Title = "上海浦东宠物美容上门服务"
	seller.Description = "提供上海浦东宠物美容上门服务，每次280元，周末可以上门。"
	seller.Location = "上海浦东"
	seller.DeliveryMode = SupplyChainMatchDeliveryOnsiteOnly
	seller.Price = SupplyChainMatchPrice{Status: SupplyChainMatchPriceQuoted, MinAmount: "280", MaxAmount: "280", Currency: "CNY", Unit: "次", BillingBasis: "每次"}
	result, err := EvaluateSupplyChainMatch(buyer, seller, now)
	if err != nil {
		t.Fatalf("evaluation failed: %v", err)
	}
	if result.Classification == SupplyChainMatchClassificationIncompatible || result.RankingGroup == SupplyChainMatchRankingGroupExcluded {
		t.Fatalf("budget phrase in hard constraints must not exclude affordable seller: %+v", result)
	}
	for _, reason := range result.Reasons {
		if reason.Code == SupplyChainMatchReasonHardConstraintsUnmet {
			t.Fatalf("budget phrase must be handled by structured price evaluation: %+v", result.Reasons)
		}
	}
}

func TestEvaluateSupplyChainMatchDoesNotSkipNonPriceConstraintContainingYuan(t *testing.T) {
	buyer := supplyChainMatchTestBuyer()
	buyer.HardConstraints = []string{"元认知教学经验"}
	seller := supplyChainMatchTestSeller()
	seller.Attributes = []string{"普通教学"}
	result, err := EvaluateSupplyChainMatch(buyer, seller, supplyChainMatchTestNow())
	if err != nil {
		t.Fatalf("evaluation failed: %v", err)
	}
	if result.Classification != SupplyChainMatchClassificationIncompatible || result.RankingGroup != SupplyChainMatchRankingGroupExcluded {
		t.Fatalf("non-price constraint containing 元 must remain enforced, got classification=%q group=%q reasons=%+v", result.Classification, result.RankingGroup, result.Reasons)
	}
}
