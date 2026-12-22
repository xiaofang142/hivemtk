package service

import (
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"time"

	"hivemtk-user/internal/model"
)

const SupplyChainMatchRuleVersion = "supply-chain-match-rule-v1"

var ErrInvalidSupplyChainMatchEvaluation = errors.New("invalid supply chain match evaluation input")

type SupplyChainMatchClassification string

const (
	SupplyChainMatchClassificationQualified           SupplyChainMatchClassification = "qualified"
	SupplyChainMatchClassificationIncompatible        SupplyChainMatchClassification = "incompatible"
	SupplyChainMatchClassificationPendingVerification SupplyChainMatchClassification = "pending_verification"
)

type SupplyChainMatchRankingGroup string

const (
	SupplyChainMatchRankingGroupExact               SupplyChainMatchRankingGroup = "exact"
	SupplyChainMatchRankingGroupPartial             SupplyChainMatchRankingGroup = "partial"
	SupplyChainMatchRankingGroupPendingConfirmation SupplyChainMatchRankingGroup = "pending_confirmation"
	SupplyChainMatchRankingGroupExcluded            SupplyChainMatchRankingGroup = "excluded"
)

const (
	SupplyChainMatchDeliveryOnsiteRequired = "onsite_required"
	SupplyChainMatchDeliveryOnsiteOnly     = "onsite_only"
	SupplyChainMatchDeliveryRemoteAllowed  = "remote_allowed"
	SupplyChainMatchDeliveryRemoteOnly     = "remote_only"
	SupplyChainMatchDeliveryUnknown        = "unknown"
)

type SupplyChainMatchPriceStatus string

const (
	SupplyChainMatchPriceUnspecified SupplyChainMatchPriceStatus = ""
	SupplyChainMatchPriceQuoted      SupplyChainMatchPriceStatus = "quoted"
	SupplyChainMatchPriceNegotiable  SupplyChainMatchPriceStatus = "negotiable"
	SupplyChainMatchPriceFree        SupplyChainMatchPriceStatus = "free"
	SupplyChainMatchPriceUnknown     SupplyChainMatchPriceStatus = "unknown"
)

const (
	SupplyChainMatchReasonHardConstraintsSatisfied = "hard_constraints_satisfied"
	SupplyChainMatchReasonPreferencesPartialFit    = "preferences_partial_fit"
	SupplyChainMatchReasonBuyerNotActive           = "buyer_not_active"
	SupplyChainMatchReasonSellerNotActive          = "seller_not_active"
	SupplyChainMatchReasonBuyerRoleInvalid         = "buyer_role_invalid"
	SupplyChainMatchReasonSellerRoleInvalid        = "seller_role_invalid"
	SupplyChainMatchReasonBuyerItemIDInvalid       = "buyer_item_id_invalid"
	SupplyChainMatchReasonSellerItemIDInvalid      = "seller_item_id_invalid"
	SupplyChainMatchReasonTenantMismatch           = "tenant_mismatch"
	SupplyChainMatchReasonSelfPairForbidden        = "self_pair_forbidden"
	SupplyChainMatchReasonBuyerRevisionInvalid     = "buyer_revision_invalid"
	SupplyChainMatchReasonSellerRevisionInvalid    = "seller_revision_invalid"
	SupplyChainMatchReasonBuyerNotYetValid         = "buyer_not_yet_valid"
	SupplyChainMatchReasonBuyerExpired             = "buyer_expired"
	SupplyChainMatchReasonBuyerValidityInvalid     = "buyer_validity_invalid"
	SupplyChainMatchReasonSellerNotYetValid        = "seller_not_yet_valid"
	SupplyChainMatchReasonSellerExpired            = "seller_expired"
	SupplyChainMatchReasonSellerValidityInvalid    = "seller_validity_invalid"
	SupplyChainMatchReasonCategoryMismatch         = "category_mismatch"
	SupplyChainMatchReasonCategoryUnknown          = "category_unknown"
	SupplyChainMatchReasonLocationMismatch         = "location_mismatch"
	SupplyChainMatchReasonLocationUnknown          = "location_unknown"
	SupplyChainMatchReasonDeliveryModeMismatch     = "delivery_mode_mismatch"
	SupplyChainMatchReasonDeliveryModeUnknown      = "delivery_mode_unknown"
	SupplyChainMatchReasonQuantityMismatch         = "quantity_mismatch"
	SupplyChainMatchReasonQuantityUnknown          = "quantity_unknown"
	SupplyChainMatchReasonQuantityUnitMismatch     = "quantity_unit_mismatch"
	SupplyChainMatchReasonHardConstraintsUnmet     = "hard_constraints_unmet"
	SupplyChainMatchReasonHardConstraintsUnknown   = "hard_constraints_unknown"
	SupplyChainMatchReasonTimeWindowMismatch       = "time_window_mismatch"
	SupplyChainMatchReasonTimeWindowUnknown        = "time_window_unknown"
	SupplyChainMatchReasonBudgetExceeded           = "budget_exceeded"
)

const (
	SupplyChainMatchPriceCodeComparable           = "price_comparable"
	SupplyChainMatchPriceCodeComparableFree       = "price_comparable_free"
	SupplyChainMatchPriceCodeMissing              = "price_missing"
	SupplyChainMatchPriceCodeUnknown              = "price_unknown"
	SupplyChainMatchPriceCodeNegotiable           = "price_negotiable"
	SupplyChainMatchPriceCodeFreeIncomparable     = "price_free_incomparable"
	SupplyChainMatchPriceCodeCurrencyMissing      = "price_currency_missing"
	SupplyChainMatchPriceCodeCurrencyMismatch     = "price_currency_mismatch"
	SupplyChainMatchPriceCodeUnitMissing          = "price_unit_missing"
	SupplyChainMatchPriceCodeUnitMismatch         = "price_unit_mismatch"
	SupplyChainMatchPriceCodeBillingBasisMissing  = "price_billing_basis_missing"
	SupplyChainMatchPriceCodeBillingBasisMismatch = "price_billing_basis_mismatch"
	SupplyChainMatchPriceCodeTaxBasisMismatch     = "price_tax_basis_mismatch"
	SupplyChainMatchPriceCodeBudgetExceeded       = "price_budget_exceeded"
)

type SupplyChainMatchPrice struct {
	Status       SupplyChainMatchPriceStatus
	MinAmount    string
	MaxAmount    string
	Currency     string
	Unit         string
	BillingBasis string
	TaxIncluded  *bool
}

type SupplyChainMatchTimeWindow struct {
	Raw     string
	Start   *time.Time
	End     *time.Time
	Unknown bool
}

type SupplyChainMatchBuyerFact struct {
	TenantID        uint
	ItemID          string
	CustomerID      string
	Role            string
	Revision        int64
	Status          string
	ValidFrom       *time.Time
	ValidUntil      *time.Time
	Title           string
	Description     string
	Category        string
	CategoryUnknown bool
	Location        string
	LocationUnknown bool
	DeliveryMode    string
	MinQuantity     string
	MaxQuantity     string
	QuantityUnit    string
	QuantityUnknown bool
	TimeWindow      SupplyChainMatchTimeWindow
	Budget          SupplyChainMatchPrice
	Specifications  []string
	Preferences     []string
	HardConstraints []string
}

type SupplyChainMatchSellerFact struct {
	TenantID           uint
	ItemID             string
	CustomerID         string
	Role               string
	Revision           int64
	Status             string
	ValidFrom          *time.Time
	ValidUntil         *time.Time
	Title              string
	Description        string
	Category           string
	CategoryUnknown    bool
	Location           string
	LocationUnknown    bool
	DeliveryMode       string
	MinQuantity        string
	MaxQuantity        string
	QuantityUnit       string
	QuantityUnknown    bool
	TimeWindow         SupplyChainMatchTimeWindow
	Price              SupplyChainMatchPrice
	Specifications     []string
	Attributes         []string
	HardConstraints    []string
	SemanticSimilarity float64
}

type SupplyChainMatchReason struct {
	Code    string
	Message string
}

type SupplyChainMatchPriceEvaluation struct {
	Comparable     bool
	Code           string
	Reason         string
	WithinBudget   *bool
	Currency       string
	Unit           string
	BillingBasis   string
	BudgetMin      string
	BudgetMax      string
	SellerMinPrice string
	SellerMaxPrice string
}

type SupplyChainMatchEvaluation struct {
	RuleVersion      string
	BuyerItemID      string
	BuyerRevision    int64
	SellerItemID     string
	SellerRevision   int64
	Classification   SupplyChainMatchClassification
	RankingGroup     SupplyChainMatchRankingGroup
	Reasons          []SupplyChainMatchReason
	UnmetPreferences []string
	Price            SupplyChainMatchPriceEvaluation
}

type SupplyChainMatchRankingInput struct {
	Buyer   SupplyChainMatchBuyerFact
	Sellers []SupplyChainMatchSellerFact
	Now     time.Time
}

type SupplyChainMatchRanking struct {
	RuleVersion              string
	BuyerItemID              string
	BuyerRevision            int64
	Results                  []SupplyChainMatchEvaluation
	QualifiedCount           int
	IncompatibleCount        int
	PendingVerificationCount int
}

type supplyChainMatchReasonSet struct {
	reasons      map[string]SupplyChainMatchReason
	incompatible bool
	pending      bool
}

type supplyChainMatchDecimalRange struct {
	min *big.Rat
	max *big.Rat
}

type supplyChainMatchRankedEvaluation struct {
	evaluation  SupplyChainMatchEvaluation
	priceKey    *big.Rat
	priceKeySet bool
	reasonKey   string
}

func newSupplyChainMatchReasonSet() *supplyChainMatchReasonSet {
	return &supplyChainMatchReasonSet{reasons: make(map[string]SupplyChainMatchReason)}
}

func (set *supplyChainMatchReasonSet) addIncompatible(code, message string) {
	if _, exists := set.reasons[code]; !exists {
		set.reasons[code] = SupplyChainMatchReason{Code: code, Message: message}
	}
	set.incompatible = true
}

func (set *supplyChainMatchReasonSet) addPending(code, message string) {
	if _, exists := set.reasons[code]; !exists {
		set.reasons[code] = SupplyChainMatchReason{Code: code, Message: message}
	}
	set.pending = true
}

func (set *supplyChainMatchReasonSet) addQualified(code, message string) {
	if _, exists := set.reasons[code]; !exists {
		set.reasons[code] = SupplyChainMatchReason{Code: code, Message: message}
	}
}

func (set *supplyChainMatchReasonSet) list() []SupplyChainMatchReason {
	reasons := make([]SupplyChainMatchReason, 0, len(set.reasons))
	for _, reason := range set.reasons {
		reasons = append(reasons, reason)
	}
	sort.Slice(reasons, func(first, second int) bool {
		return reasons[first].Code < reasons[second].Code
	})
	return reasons
}

func invalidSupplyChainMatchEvaluation(detail string) error {
	return fmt.Errorf("%w: %s", ErrInvalidSupplyChainMatchEvaluation, detail)
}

func parseSupplyChainMatchDecimal(value string) (*big.Rat, error) {
	text := strings.TrimSpace(value)
	if text == "" {
		return nil, nil
	}
	dotCount := 0
	digitCount := 0
	for _, character := range text {
		if character >= '0' && character <= '9' {
			digitCount++
			continue
		}
		if character == '.' && dotCount == 0 {
			dotCount++
			continue
		}
		return nil, invalidSupplyChainMatchEvaluation("malformed decimal value")
	}
	if digitCount == 0 {
		return nil, invalidSupplyChainMatchEvaluation("malformed decimal value")
	}
	parsed, ok := new(big.Rat).SetString(text)
	if !ok {
		return nil, invalidSupplyChainMatchEvaluation("malformed decimal value")
	}
	return parsed, nil
}

func supplyChainMatchQuantityRange(minText, maxText string) (supplyChainMatchDecimalRange, error) {
	minValue, err := parseSupplyChainMatchDecimal(minText)
	if err != nil {
		return supplyChainMatchDecimalRange{}, err
	}
	maxValue, err := parseSupplyChainMatchDecimal(maxText)
	if err != nil {
		return supplyChainMatchDecimalRange{}, err
	}
	if minValue != nil && maxValue != nil && minValue.Cmp(maxValue) > 0 {
		return supplyChainMatchDecimalRange{}, invalidSupplyChainMatchEvaluation("quantity range is inverted")
	}
	return supplyChainMatchDecimalRange{min: minValue, max: maxValue}, nil
}

func validateSupplyChainMatchTimeWindow(window SupplyChainMatchTimeWindow) error {
	if window.Start != nil && window.End != nil && !window.End.After(*window.Start) {
		return invalidSupplyChainMatchEvaluation("time window end must be after start")
	}
	return nil
}

func validateSupplyChainMatchPrice(price SupplyChainMatchPrice) error {
	switch price.Status {
	case SupplyChainMatchPriceUnspecified, SupplyChainMatchPriceQuoted, SupplyChainMatchPriceNegotiable, SupplyChainMatchPriceFree, SupplyChainMatchPriceUnknown:
	default:
		return invalidSupplyChainMatchEvaluation("unknown price status")
	}
	if price.Status != SupplyChainMatchPriceQuoted {
		return nil
	}
	minValue, err := parseSupplyChainMatchDecimal(price.MinAmount)
	if err != nil {
		return err
	}
	maxValue, err := parseSupplyChainMatchDecimal(price.MaxAmount)
	if err != nil {
		return err
	}
	if minValue == nil && maxValue == nil {
		return invalidSupplyChainMatchEvaluation("quoted price requires an amount")
	}
	if minValue != nil && maxValue != nil && minValue.Cmp(maxValue) > 0 {
		return invalidSupplyChainMatchEvaluation("price range is inverted")
	}
	return nil
}

func validateSupplyChainMatchBuyer(buyer SupplyChainMatchBuyerFact) error {
	switch buyer.DeliveryMode {
	case "", SupplyChainMatchDeliveryOnsiteRequired, SupplyChainMatchDeliveryRemoteAllowed, SupplyChainMatchDeliveryRemoteOnly, SupplyChainMatchDeliveryUnknown:
	default:
		return invalidSupplyChainMatchEvaluation("unknown buyer delivery mode")
	}
	if _, err := supplyChainMatchQuantityRange(buyer.MinQuantity, buyer.MaxQuantity); err != nil {
		return err
	}
	if err := validateSupplyChainMatchTimeWindow(buyer.TimeWindow); err != nil {
		return err
	}
	return validateSupplyChainMatchPrice(buyer.Budget)
}

func validateSupplyChainMatchSeller(seller SupplyChainMatchSellerFact) error {
	switch seller.DeliveryMode {
	case "", SupplyChainMatchDeliveryOnsiteOnly, SupplyChainMatchDeliveryRemoteAllowed, SupplyChainMatchDeliveryRemoteOnly, SupplyChainMatchDeliveryUnknown:
	default:
		return invalidSupplyChainMatchEvaluation("unknown seller delivery mode")
	}
	if _, err := supplyChainMatchQuantityRange(seller.MinQuantity, seller.MaxQuantity); err != nil {
		return err
	}
	if err := validateSupplyChainMatchTimeWindow(seller.TimeWindow); err != nil {
		return err
	}
	return validateSupplyChainMatchPrice(seller.Price)
}

func EvaluateSupplyChainMatch(buyer SupplyChainMatchBuyerFact, seller SupplyChainMatchSellerFact, now time.Time) (SupplyChainMatchEvaluation, error) {
	if now.IsZero() {
		return SupplyChainMatchEvaluation{}, invalidSupplyChainMatchEvaluation("current time is required")
	}
	if err := validateSupplyChainMatchBuyer(buyer); err != nil {
		return SupplyChainMatchEvaluation{}, err
	}
	if err := validateSupplyChainMatchSeller(seller); err != nil {
		return SupplyChainMatchEvaluation{}, err
	}

	reasons := newSupplyChainMatchReasonSet()
	evaluateSupplyChainMatchEligibility(buyer, seller, now, reasons)
	evaluateSupplyChainMatchCategory(buyer, seller, reasons)
	evaluateSupplyChainMatchLocationAndDelivery(buyer, seller, reasons)
	evaluateSupplyChainMatchQuantity(buyer, seller, reasons)
	evaluateSupplyChainMatchHardConstraints(buyer, seller, reasons)
	evaluateSupplyChainMatchTimeWindow(buyer, seller, reasons)
	priceEvaluation := evaluateSupplyChainMatchPrice(buyer, seller)
	if priceEvaluation.WithinBudget != nil && !*priceEvaluation.WithinBudget {
		reasons.addIncompatible(SupplyChainMatchReasonBudgetExceeded, "卖方报价超出买方预算上限")
	}

	unmetPreferences := evaluateSupplyChainMatchPreferences(buyer.Preferences, seller.Attributes)
	classification := SupplyChainMatchClassificationQualified
	rankingGroup := SupplyChainMatchRankingGroupExact
	switch {
	case reasons.incompatible:
		classification = SupplyChainMatchClassificationIncompatible
		rankingGroup = SupplyChainMatchRankingGroupExcluded
	case reasons.pending:
		classification = SupplyChainMatchClassificationPendingVerification
		rankingGroup = SupplyChainMatchRankingGroupPendingConfirmation
	case len(unmetPreferences) > 0:
		rankingGroup = SupplyChainMatchRankingGroupPartial
		reasons.addQualified(SupplyChainMatchReasonPreferencesPartialFit, "部分偏好未满足")
	default:
		reasons.addQualified(SupplyChainMatchReasonHardConstraintsSatisfied, "全部硬约束已满足")
	}

	return SupplyChainMatchEvaluation{
		RuleVersion:      SupplyChainMatchRuleVersion,
		BuyerItemID:      strings.TrimSpace(buyer.ItemID),
		BuyerRevision:    buyer.Revision,
		SellerItemID:     strings.TrimSpace(seller.ItemID),
		SellerRevision:   seller.Revision,
		Classification:   classification,
		RankingGroup:     rankingGroup,
		Reasons:          reasons.list(),
		UnmetPreferences: unmetPreferences,
		Price:            priceEvaluation,
	}, nil
}

func evaluateSupplyChainMatchEligibility(buyer SupplyChainMatchBuyerFact, seller SupplyChainMatchSellerFact, now time.Time, reasons *supplyChainMatchReasonSet) {
	buyerItemID := strings.TrimSpace(buyer.ItemID)
	sellerItemID := strings.TrimSpace(seller.ItemID)
	if buyer.TenantID == 0 || seller.TenantID == 0 || buyer.TenantID != seller.TenantID {
		reasons.addIncompatible(SupplyChainMatchReasonTenantMismatch, "租户不一致")
	}
	if buyerItemID == "" {
		reasons.addIncompatible(SupplyChainMatchReasonBuyerItemIDInvalid, "买方条目编号无效")
	}
	if sellerItemID == "" {
		reasons.addIncompatible(SupplyChainMatchReasonSellerItemIDInvalid, "卖方条目编号无效")
	}
	if buyerItemID != "" && buyerItemID == sellerItemID {
		reasons.addIncompatible(SupplyChainMatchReasonSelfPairForbidden, "拒绝自身配对")
	}
	if strings.TrimSpace(buyer.Role) != model.SupplyChainRoleBuyer {
		reasons.addIncompatible(SupplyChainMatchReasonBuyerRoleInvalid, "买方条目角色无效")
	}
	if strings.TrimSpace(seller.Role) != model.SupplyChainRoleSeller {
		reasons.addIncompatible(SupplyChainMatchReasonSellerRoleInvalid, "卖方条目角色无效")
	}
	if strings.TrimSpace(buyer.Status) != model.SupplyChainStatusActive {
		reasons.addIncompatible(SupplyChainMatchReasonBuyerNotActive, "买方条目未处于 active 状态")
	}
	if strings.TrimSpace(seller.Status) != model.SupplyChainStatusActive {
		reasons.addIncompatible(SupplyChainMatchReasonSellerNotActive, "卖方条目未处于 active 状态")
	}
	if buyer.Revision <= 0 {
		reasons.addIncompatible(SupplyChainMatchReasonBuyerRevisionInvalid, "买方条目修订无效")
	}
	if seller.Revision <= 0 {
		reasons.addIncompatible(SupplyChainMatchReasonSellerRevisionInvalid, "卖方条目修订无效")
	}
	evaluateSupplyChainMatchValidity(
		buyer.ValidFrom,
		buyer.ValidUntil,
		now,
		SupplyChainMatchReasonBuyerNotYetValid,
		SupplyChainMatchReasonBuyerExpired,
		SupplyChainMatchReasonBuyerValidityInvalid,
		reasons,
	)
	evaluateSupplyChainMatchValidity(
		seller.ValidFrom,
		seller.ValidUntil,
		now,
		SupplyChainMatchReasonSellerNotYetValid,
		SupplyChainMatchReasonSellerExpired,
		SupplyChainMatchReasonSellerValidityInvalid,
		reasons,
	)
}

func evaluateSupplyChainMatchValidity(
	validFrom *time.Time,
	validUntil *time.Time,
	now time.Time,
	notYetValidCode string,
	expiredCode string,
	invalidRangeCode string,
	reasons *supplyChainMatchReasonSet,
) {
	if validFrom != nil && validUntil != nil && !validUntil.After(*validFrom) {
		reasons.addIncompatible(invalidRangeCode, "有效期区间无效")
	}
	if validFrom != nil && now.Before(*validFrom) {
		reasons.addIncompatible(notYetValidCode, "条目尚未生效")
	}
	if validUntil != nil && !now.Before(*validUntil) {
		reasons.addIncompatible(expiredCode, "条目已过有效期")
	}
}

func evaluateSupplyChainMatchCategory(buyer SupplyChainMatchBuyerFact, seller SupplyChainMatchSellerFact, reasons *supplyChainMatchReasonSet) {
	buyerCategory := strings.TrimSpace(buyer.Category)
	sellerCategory := strings.TrimSpace(seller.Category)
	if buyer.CategoryUnknown {
		reasons.addPending(SupplyChainMatchReasonCategoryUnknown, "买方类别待核实")
		return
	}
	if buyerCategory == "" {
		return
	}
	if seller.CategoryUnknown || sellerCategory == "" {
		reasons.addPending(SupplyChainMatchReasonCategoryUnknown, "卖方类别待核实")
		return
	}
	if !strings.EqualFold(buyerCategory, sellerCategory) {
		if supplyChainMatchCategoryCompatible(buyerCategory, sellerCategory) {
			return
		}
		reasons.addPending(SupplyChainMatchReasonCategoryMismatch, "类别不完全一致，待确认")
	}
}

func supplyChainMatchCategoryCompatible(buyerCategory, sellerCategory string) bool {
	normalize := func(v string) string {
		r := strings.NewReplacer("服务", "", "业务", "", "项目", "", " ", "", "　", "", "/", "", "、", "", "，", ",")
		return strings.ToLower(r.Replace(strings.TrimSpace(v)))
	}
	b := normalize(buyerCategory)
	s := normalize(sellerCategory)
	if b == "" || s == "" {
		return false
	}
	if b == s || strings.Contains(b, s) || strings.Contains(s, b) {
		return true
	}
	return false
}

func evaluateSupplyChainMatchLocationAndDelivery(buyer SupplyChainMatchBuyerFact, seller SupplyChainMatchSellerFact, reasons *supplyChainMatchReasonSet) {
	buyerLocation := strings.TrimSpace(buyer.Location)
	sellerLocation := strings.TrimSpace(seller.Location)
	buyerMode := buyer.DeliveryMode
	sellerMode := seller.DeliveryMode
	if buyerLocation == "" && !buyer.LocationUnknown && buyerMode == "" {
		return
	}
	if buyerMode == SupplyChainMatchDeliveryUnknown {
		reasons.addPending(SupplyChainMatchReasonDeliveryModeUnknown, "买方交付方式待核实")
		return
	}
	if buyerMode == SupplyChainMatchDeliveryRemoteOnly {
		switch sellerMode {
		case SupplyChainMatchDeliveryRemoteOnly, SupplyChainMatchDeliveryRemoteAllowed:
			return
		case SupplyChainMatchDeliveryOnsiteOnly, SupplyChainMatchDeliveryOnsiteRequired:
			reasons.addIncompatible(SupplyChainMatchReasonDeliveryModeMismatch, "买方仅接受远程，卖方不提供远程")
			return
		default:
			reasons.addPending(SupplyChainMatchReasonDeliveryModeUnknown, "卖方交付方式待核实")
			return
		}
	}
	if buyerMode == SupplyChainMatchDeliveryRemoteAllowed {
		switch sellerMode {
		case SupplyChainMatchDeliveryRemoteOnly, SupplyChainMatchDeliveryRemoteAllowed:
			return
		case SupplyChainMatchDeliveryOnsiteOnly:
			evaluateSupplyChainMatchOnsiteLocation(buyerLocation, buyer.LocationUnknown, sellerLocation, seller.LocationUnknown, reasons)
			return
		default:
			reasons.addPending(SupplyChainMatchReasonDeliveryModeUnknown, "卖方交付方式待核实")
			return
		}
	}

	onsiteRequired := buyerMode == SupplyChainMatchDeliveryOnsiteRequired || (buyerMode == "" && buyerLocation != "")
	if !onsiteRequired {
		if buyer.LocationUnknown {
			reasons.addPending(SupplyChainMatchReasonLocationUnknown, "买方地点待核实")
		}
		return
	}
	if buyer.LocationUnknown {
		reasons.addPending(SupplyChainMatchReasonLocationUnknown, "买方地点待核实")
		return
	}
	switch sellerMode {
	case SupplyChainMatchDeliveryOnsiteOnly, SupplyChainMatchDeliveryRemoteAllowed:
		evaluateSupplyChainMatchOnsiteLocation(buyerLocation, false, sellerLocation, seller.LocationUnknown, reasons)
	case SupplyChainMatchDeliveryRemoteOnly:
		reasons.addIncompatible(SupplyChainMatchReasonDeliveryModeMismatch, "买方需要线下，卖方仅提供远程")
	default:
		reasons.addPending(SupplyChainMatchReasonDeliveryModeUnknown, "卖方交付方式待核实")
	}
}

func evaluateSupplyChainMatchOnsiteLocation(
	buyerLocation string,
	buyerLocationUnknown bool,
	sellerLocation string,
	sellerLocationUnknown bool,
	reasons *supplyChainMatchReasonSet,
) {
	if buyerLocationUnknown {
		reasons.addPending(SupplyChainMatchReasonLocationUnknown, "买方地点待核实")
		return
	}
	if buyerLocation == "" {
		return
	}
	if sellerLocationUnknown || sellerLocation == "" {
		reasons.addPending(SupplyChainMatchReasonLocationUnknown, "卖方地点待核实")
		return
	}
	if !strings.EqualFold(buyerLocation, sellerLocation) {
		reasons.addIncompatible(SupplyChainMatchReasonLocationMismatch, "地点不符合")
	}
}

func evaluateSupplyChainMatchQuantity(buyer SupplyChainMatchBuyerFact, seller SupplyChainMatchSellerFact, reasons *supplyChainMatchReasonSet) {
	buyerHasConstraint := strings.TrimSpace(buyer.MinQuantity) != "" || strings.TrimSpace(buyer.MaxQuantity) != "" || buyer.QuantityUnknown
	if !buyerHasConstraint {
		return
	}
	if buyer.QuantityUnknown {
		reasons.addPending(SupplyChainMatchReasonQuantityUnknown, "买方数量待核实")
		return
	}
	if seller.QuantityUnknown || (strings.TrimSpace(seller.MinQuantity) == "" && strings.TrimSpace(seller.MaxQuantity) == "") {
		reasons.addPending(SupplyChainMatchReasonQuantityUnknown, "卖方数量待核实")
		return
	}
	buyerRange, err := supplyChainMatchQuantityRange(buyer.MinQuantity, buyer.MaxQuantity)
	if err != nil {
		return
	}
	sellerRange, err := supplyChainMatchQuantityRange(seller.MinQuantity, seller.MaxQuantity)
	if err != nil {
		return
	}
	if buyer.QuantityUnit != "" && seller.QuantityUnit != "" && !strings.EqualFold(strings.TrimSpace(buyer.QuantityUnit), strings.TrimSpace(seller.QuantityUnit)) {
		reasons.addIncompatible(SupplyChainMatchReasonQuantityUnitMismatch, "数量单位不一致")
		return
	}
	if buyerRange.min != nil && sellerRange.max != nil && buyerRange.min.Cmp(sellerRange.max) > 0 {
		reasons.addIncompatible(SupplyChainMatchReasonQuantityMismatch, "数量区间不重叠")
		return
	}
	if sellerRange.min != nil && buyerRange.max != nil && sellerRange.min.Cmp(buyerRange.max) > 0 {
		reasons.addIncompatible(SupplyChainMatchReasonQuantityMismatch, "数量区间不重叠")
	}
}

func evaluateSupplyChainMatchHardConstraints(buyer SupplyChainMatchBuyerFact, seller SupplyChainMatchSellerFact, reasons *supplyChainMatchReasonSet) {
	if len(buyer.HardConstraints) > 0 {
		sellerTokens := supplyChainMatchSellerHardConstraintTokens(seller)
		if !supplyChainHardConstraintsSatisfied(buyer.HardConstraints, sellerTokens) {
			if supplyChainHardConstraintTokensEmpty(sellerTokens) {
				reasons.addPending(SupplyChainMatchReasonHardConstraintsUnknown, "卖方能力信息待核实")
			} else {
				reasons.addIncompatible(SupplyChainMatchReasonHardConstraintsUnmet, "买方硬约束未满足")
			}
		}
	}
	if len(seller.HardConstraints) > 0 {
		buyerTokens := supplyChainMatchBuyerHardConstraintTokens(buyer)
		if !supplyChainHardConstraintsSatisfied(seller.HardConstraints, buyerTokens) {
			if supplyChainHardConstraintTokensEmpty(buyerTokens) {
				reasons.addPending(SupplyChainMatchReasonHardConstraintsUnknown, "买方条件信息待核实")
			} else {
				reasons.addIncompatible(SupplyChainMatchReasonHardConstraintsUnmet, "卖方硬约束未满足")
			}
		}
	}
}

func supplyChainMatchSellerHardConstraintTokens(seller SupplyChainMatchSellerFact) []string {
	tokens := append([]string(nil), seller.Attributes...)
	tokens = append(tokens, seller.Title, seller.Description, seller.Category, seller.Location, seller.DeliveryMode, seller.TimeWindow.Raw)
	tokens = append(tokens, seller.Specifications...)
	return tokens
}

func supplyChainMatchBuyerHardConstraintTokens(buyer SupplyChainMatchBuyerFact) []string {
	tokens := append([]string(nil), buyer.Preferences...)
	tokens = append(tokens, buyer.Title, buyer.Description, buyer.Category, buyer.Location, buyer.DeliveryMode, buyer.TimeWindow.Raw)
	tokens = append(tokens, buyer.Specifications...)
	return tokens
}

func supplyChainHardConstraintTokensEmpty(tokens []string) bool {
	for _, token := range tokens {
		if strings.TrimSpace(token) != "" {
			return false
		}
	}
	return true
}

func supplyChainHardConstraintsSatisfied(constraints, tokens []string) bool {
	normalizedTokens := make([]string, 0, len(tokens))
	for _, token := range tokens {
		if value := strings.ToLower(strings.TrimSpace(token)); value != "" {
			normalizedTokens = append(normalizedTokens, value)
		}
	}
	for _, constraint := range constraints {
		required := strings.ToLower(strings.TrimSpace(constraint))
		if required == "" || supplyChainHardConstraintCoveredByStructuredPrice(required) {
			continue
		}
		matched := false
		for _, token := range normalizedTokens {
			if token == required || strings.Contains(token, required) || strings.Contains(required, token) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

func supplyChainHardConstraintCoveredByStructuredPrice(constraint string) bool {
	for _, marker := range []string{"预算", "报价", "价格", "费用", "免费", "面议"} {
		if strings.Contains(constraint, marker) {
			return true
		}
	}
	if strings.Contains(constraint, "元/") || strings.Contains(constraint, "元每") {
		return true
	}
	runes := []rune(constraint)
	for index, r := range runes {
		if r != '元' || index == 0 {
			continue
		}
		previous := index - 1
		for previous >= 0 && (runes[previous] == ' ' || runes[previous] == '\t') {
			previous--
		}
		digit := previous
		for digit >= 0 && (runes[digit] >= '0' && runes[digit] <= '9' || runes[digit] == '.') {
			digit--
		}
		if digit < previous {
			return true
		}
	}
	return false
}

func evaluateSupplyChainMatchTimeWindow(buyer SupplyChainMatchBuyerFact, seller SupplyChainMatchSellerFact, reasons *supplyChainMatchReasonSet) {
	buyerHasConstraint := buyer.TimeWindow.Start != nil || buyer.TimeWindow.End != nil || buyer.TimeWindow.Unknown
	if !buyerHasConstraint {
		return
	}
	if buyer.TimeWindow.Unknown {
		reasons.addPending(SupplyChainMatchReasonTimeWindowUnknown, "买方时间窗口待核实")
		return
	}
	if seller.TimeWindow.Unknown || (seller.TimeWindow.Start == nil && seller.TimeWindow.End == nil) {
		reasons.addPending(SupplyChainMatchReasonTimeWindowUnknown, "卖方时间窗口待核实")
		return
	}
	buyerEnd := buyer.TimeWindow.End
	sellerStart := seller.TimeWindow.Start
	buyerStart := buyer.TimeWindow.Start
	sellerEnd := seller.TimeWindow.End
	if buyerEnd != nil && sellerStart != nil && !sellerStart.Before(*buyerEnd) {
		reasons.addIncompatible(SupplyChainMatchReasonTimeWindowMismatch, "时间窗口不重叠")
		return
	}
	if sellerEnd != nil && buyerStart != nil && !buyerStart.Before(*sellerEnd) {
		reasons.addIncompatible(SupplyChainMatchReasonTimeWindowMismatch, "时间窗口不重叠")
	}
}

func evaluateSupplyChainMatchPrice(buyer SupplyChainMatchBuyerFact, seller SupplyChainMatchSellerFact) SupplyChainMatchPriceEvaluation {
	buyerPrice := buyer.Budget
	sellerPrice := seller.Price
	if buyerPrice.Status == SupplyChainMatchPriceQuoted && sellerPrice.Status == SupplyChainMatchPriceQuoted {
		buyerCurrency := strings.TrimSpace(buyerPrice.Currency)
		sellerCurrency := strings.TrimSpace(sellerPrice.Currency)
		if buyerCurrency == "" || sellerCurrency == "" {
			return supplyChainMatchIncomparablePrice(SupplyChainMatchPriceCodeCurrencyMissing, "缺少币种，价格不可比")
		}
		if !strings.EqualFold(buyerCurrency, sellerCurrency) {
			return supplyChainMatchIncomparablePrice(SupplyChainMatchPriceCodeCurrencyMismatch, "币种不一致，价格不可比")
		}
		buyerUnit := strings.TrimSpace(buyerPrice.Unit)
		sellerUnit := strings.TrimSpace(sellerPrice.Unit)
		if buyerUnit == "" || sellerUnit == "" {
			return supplyChainMatchIncomparablePrice(SupplyChainMatchPriceCodeUnitMissing, "缺少计价单位，价格不可比")
		}
		if !strings.EqualFold(buyerUnit, sellerUnit) {
			return supplyChainMatchIncomparablePrice(SupplyChainMatchPriceCodeUnitMismatch, "计价单位不一致，价格不可比")
		}
		buyerBasis := strings.TrimSpace(buyerPrice.BillingBasis)
		sellerBasis := strings.TrimSpace(sellerPrice.BillingBasis)
		if buyerBasis == "" || sellerBasis == "" {
			return supplyChainMatchIncomparablePrice(SupplyChainMatchPriceCodeBillingBasisMissing, "缺少计费口径，价格不可比")
		}
		if !strings.EqualFold(buyerBasis, sellerBasis) {
			return supplyChainMatchIncomparablePrice(SupplyChainMatchPriceCodeBillingBasisMismatch, "计费口径不一致，价格不可比")
		}
		if buyerPrice.TaxIncluded != nil && sellerPrice.TaxIncluded != nil && *buyerPrice.TaxIncluded != *sellerPrice.TaxIncluded {
			return supplyChainMatchIncomparablePrice(SupplyChainMatchPriceCodeTaxBasisMismatch, "含税口径不一致，价格不可比")
		}
		sellerMinText := strings.TrimSpace(sellerPrice.MinAmount)
		sellerMaxText := strings.TrimSpace(sellerPrice.MaxAmount)
		sellerLowestText := sellerMinText
		if sellerLowestText == "" {
			sellerLowestText = sellerMaxText
		}
		budgetMinText := strings.TrimSpace(buyerPrice.MinAmount)
		budgetMaxText := strings.TrimSpace(buyerPrice.MaxAmount)
		evaluation := SupplyChainMatchPriceEvaluation{
			Comparable:     true,
			Code:           SupplyChainMatchPriceCodeComparable,
			Reason:         "币种、单位与计费口径一致，价格可比",
			Currency:       buyerCurrency,
			Unit:           buyerUnit,
			BillingBasis:   buyerBasis,
			BudgetMin:      budgetMinText,
			BudgetMax:      budgetMaxText,
			SellerMinPrice: sellerLowestText,
			SellerMaxPrice: sellerMaxText,
		}
		if budgetMaxText != "" && sellerLowestText != "" {
			budgetCap, budgetErr := parseSupplyChainMatchDecimal(budgetMaxText)
			sellerLowest, sellerErr := parseSupplyChainMatchDecimal(sellerLowestText)
			if budgetErr == nil && sellerErr == nil && budgetCap != nil && sellerLowest != nil {
				withinBudget := sellerLowest.Cmp(budgetCap) <= 0
				evaluation.WithinBudget = &withinBudget
				if withinBudget {
					evaluation.Reason = "币种、单位与计费口径一致，价格可比且在预算内"
				} else {
					evaluation.Code = SupplyChainMatchPriceCodeBudgetExceeded
					evaluation.Reason = "币种、单位与计费口径一致，价格可比但超出预算上限"
				}
			}
		}
		return evaluation
	}
	if buyerPrice.Status == SupplyChainMatchPriceFree && sellerPrice.Status == SupplyChainMatchPriceFree {
		return SupplyChainMatchPriceEvaluation{
			Comparable: true,
			Code:       SupplyChainMatchPriceCodeComparableFree,
			Reason:     "双方均为免费",
		}
	}
	if buyerPrice.Status == SupplyChainMatchPriceFree || sellerPrice.Status == SupplyChainMatchPriceFree {
		return supplyChainMatchIncomparablePrice(SupplyChainMatchPriceCodeFreeIncomparable, "免费与报价不可比")
	}
	if buyerPrice.Status == SupplyChainMatchPriceNegotiable || sellerPrice.Status == SupplyChainMatchPriceNegotiable {
		return supplyChainMatchIncomparablePrice(SupplyChainMatchPriceCodeNegotiable, "面议价格不可比")
	}
	if buyerPrice.Status == SupplyChainMatchPriceUnknown || sellerPrice.Status == SupplyChainMatchPriceUnknown {
		return supplyChainMatchIncomparablePrice(SupplyChainMatchPriceCodeUnknown, "未知价格不可比")
	}
	return supplyChainMatchIncomparablePrice(SupplyChainMatchPriceCodeMissing, "缺少价格，不按零元参与比较")
}

func supplyChainMatchIncomparablePrice(code, reason string) SupplyChainMatchPriceEvaluation {
	return SupplyChainMatchPriceEvaluation{Comparable: false, Code: code, Reason: reason}
}

func evaluateSupplyChainMatchPreferences(preferences []string, attributes []string) []string {
	if len(preferences) == 0 {
		return nil
	}
	attributeSet := make(map[string]struct{}, len(attributes))
	for _, attribute := range attributes {
		key := strings.ToLower(strings.TrimSpace(attribute))
		if key != "" {
			attributeSet[key] = struct{}{}
		}
	}
	unmetValues := make(map[string]string)
	for _, preference := range preferences {
		trimmed := strings.TrimSpace(preference)
		if trimmed == "" {
			continue
		}
		key := strings.ToLower(trimmed)
		if _, matched := attributeSet[key]; matched {
			continue
		}
		if _, exists := unmetValues[key]; !exists {
			unmetValues[key] = trimmed
		}
	}
	if len(unmetValues) == 0 {
		return nil
	}
	unmet := make([]string, 0, len(unmetValues))
	for _, value := range unmetValues {
		unmet = append(unmet, value)
	}
	sort.Strings(unmet)
	return unmet
}

func RankSupplyChainMatchCandidates(input SupplyChainMatchRankingInput) (SupplyChainMatchRanking, error) {
	if input.Now.IsZero() {
		return SupplyChainMatchRanking{}, invalidSupplyChainMatchEvaluation("current time is required")
	}
	if err := validateSupplyChainMatchBuyer(input.Buyer); err != nil {
		return SupplyChainMatchRanking{}, err
	}
	ranked := make([]supplyChainMatchRankedEvaluation, 0, len(input.Sellers))
	qualifiedCount := 0
	incompatibleCount := 0
	pendingCount := 0
	for _, seller := range input.Sellers {
		evaluation, err := EvaluateSupplyChainMatch(input.Buyer, seller, input.Now)
		if err != nil {
			return SupplyChainMatchRanking{}, err
		}
		switch evaluation.Classification {
		case SupplyChainMatchClassificationQualified:
			qualifiedCount++
		case SupplyChainMatchClassificationIncompatible:
			incompatibleCount++
		case SupplyChainMatchClassificationPendingVerification:
			pendingCount++
		}
		priceKey, priceKeySet := supplyChainMatchEvaluationPriceKey(evaluation)
		ranked = append(ranked, supplyChainMatchRankedEvaluation{
			evaluation:  evaluation,
			priceKey:    priceKey,
			priceKeySet: priceKeySet,
			reasonKey:   supplyChainMatchEvaluationReasonKey(evaluation),
		})
	}
	sort.SliceStable(ranked, func(first, second int) bool {
		return supplyChainMatchRankedEvaluationLess(ranked[first], ranked[second])
	})
	results := make([]SupplyChainMatchEvaluation, len(ranked))
	for index, entry := range ranked {
		results[index] = entry.evaluation
	}
	return SupplyChainMatchRanking{
		RuleVersion:              SupplyChainMatchRuleVersion,
		BuyerItemID:              strings.TrimSpace(input.Buyer.ItemID),
		BuyerRevision:            input.Buyer.Revision,
		Results:                  results,
		QualifiedCount:           qualifiedCount,
		IncompatibleCount:        incompatibleCount,
		PendingVerificationCount: pendingCount,
	}, nil
}

func supplyChainMatchEvaluationPriceKey(evaluation SupplyChainMatchEvaluation) (*big.Rat, bool) {
	if !evaluation.Price.Comparable {
		return nil, false
	}
	if evaluation.Price.SellerMinPrice == "" {
		return new(big.Rat), true
	}
	parsed, err := parseSupplyChainMatchDecimal(evaluation.Price.SellerMinPrice)
	if err != nil || parsed == nil {
		return new(big.Rat), true
	}
	return parsed, true
}

func supplyChainMatchEvaluationReasonKey(evaluation SupplyChainMatchEvaluation) string {
	codes := make([]string, len(evaluation.Reasons))
	for index, reason := range evaluation.Reasons {
		codes[index] = reason.Code
	}
	return strings.Join(codes, ",")
}

func supplyChainMatchRankingGroupOrder(group SupplyChainMatchRankingGroup) int {
	switch group {
	case SupplyChainMatchRankingGroupExact:
		return 0
	case SupplyChainMatchRankingGroupPartial:
		return 1
	case SupplyChainMatchRankingGroupPendingConfirmation:
		return 2
	default:
		return 3
	}
}

func supplyChainMatchRankedEvaluationLess(first, second supplyChainMatchRankedEvaluation) bool {
	firstGroup := supplyChainMatchRankingGroupOrder(first.evaluation.RankingGroup)
	secondGroup := supplyChainMatchRankingGroupOrder(second.evaluation.RankingGroup)
	if firstGroup != secondGroup {
		return firstGroup < secondGroup
	}
	if first.evaluation.Price.Comparable != second.evaluation.Price.Comparable {
		return first.evaluation.Price.Comparable
	}
	if first.evaluation.Price.Comparable && first.priceKeySet && second.priceKeySet && first.priceKey != nil && second.priceKey != nil {
		if comparison := first.priceKey.Cmp(second.priceKey); comparison != 0 {
			return comparison < 0
		}
	}
	if first.evaluation.SellerItemID != second.evaluation.SellerItemID {
		return first.evaluation.SellerItemID < second.evaluation.SellerItemID
	}
	if first.evaluation.SellerRevision != second.evaluation.SellerRevision {
		return first.evaluation.SellerRevision < second.evaluation.SellerRevision
	}
	if first.reasonKey != second.reasonKey {
		return first.reasonKey < second.reasonKey
	}
	if first.evaluation.Price.Code != second.evaluation.Price.Code {
		return first.evaluation.Price.Code < second.evaluation.Price.Code
	}
	return first.evaluation.Price.Reason < second.evaluation.Price.Reason
}
