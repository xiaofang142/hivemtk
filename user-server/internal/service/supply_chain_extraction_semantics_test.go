package service

import (
	"errors"
	"testing"
	"time"
)

func TestValidateSupplyChainSemanticEvidencePreservesLiteralQuoteAndRejectsForgery(t *testing.T) {
	source := SupplyChainSemanticMessage{
		ID:             42,
		TenantID:       9,
		GroupCode:      "wechat",
		AccountID:      "account-a",
		ConversationID: "conversation-a",
		SenderID:       "sender-a",
		Direction:      "inbound",
		Content:        "刚才说错了，预算  8000元/项目",
		OccurredAt:     time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC),
	}
	evidence := SupplyChainSemanticEvidence{
		SourceType:      SupplyChainSemanticEvidenceModel,
		Field:           "price",
		Quote:           "预算  8000元/项目",
		SystemMessageID: 42,
		MessageRef:      "hub:42",
	}

	got, err := ValidateSupplyChainSemanticEvidence(evidence, []SupplyChainSemanticMessage{source}, []string{"price"})
	if err != nil {
		t.Fatalf("有效模型证据应通过校验，实际错误：%v", err)
	}
	if got.Quote != evidence.Quote || got.SystemMessageID != source.ID || got.MessageRef != "hub:42" || got.Field != "price" {
		t.Fatalf("证据必须保留字面原话与稳定来源关联，实际为 %+v", got)
	}

	manual := SupplyChainSemanticEvidence{
		SourceType:     SupplyChainSemanticEvidenceManual,
		Field:          "price",
		Quote:          "人工录入：预算八千元",
		ManualRecordID: "manual-record-7",
	}
	manualGot, err := ValidateSupplyChainSemanticEvidence(manual, nil, []string{"price"})
	if err != nil {
		t.Fatalf("有效人工证据应通过校验，实际错误：%v", err)
	}
	if manualGot.SystemMessageID != 0 || manualGot.MessageRef != "" || manualGot.ManualRecordID != "manual-record-7" || manualGot.Quote != manual.Quote {
		t.Fatalf("人工证据不得携带或伪造系统消息关联，实际为 %+v", manualGot)
	}

	tests := []struct {
		name     string
		evidence SupplyChainSemanticEvidence
		sources  []SupplyChainSemanticMessage
		fields   []string
	}{
		{name: "missing source type", evidence: SupplyChainSemanticEvidence{Field: "price", Quote: "预算  8000元/项目", SystemMessageID: 42, MessageRef: "hub:42"}, sources: []SupplyChainSemanticMessage{source}, fields: []string{"price"}},
		{name: "unknown source type", evidence: SupplyChainSemanticEvidence{SourceType: "inferred", Field: "price", Quote: "预算  8000元/项目"}, sources: []SupplyChainSemanticMessage{source}, fields: []string{"price"}},
		{name: "missing field", evidence: SupplyChainSemanticEvidence{SourceType: SupplyChainSemanticEvidenceModel, Quote: "预算  8000元/项目", SystemMessageID: 42, MessageRef: "hub:42"}, sources: []SupplyChainSemanticMessage{source}, fields: []string{"price"}},
		{name: "field not allowed", evidence: SupplyChainSemanticEvidence{SourceType: SupplyChainSemanticEvidenceModel, Field: "time_window", Quote: "预算  8000元/项目", SystemMessageID: 42, MessageRef: "hub:42"}, sources: []SupplyChainSemanticMessage{source}, fields: []string{"price"}},
		{name: "empty quote", evidence: SupplyChainSemanticEvidence{SourceType: SupplyChainSemanticEvidenceModel, Field: "price", Quote: " ", SystemMessageID: 42, MessageRef: "hub:42"}, sources: []SupplyChainSemanticMessage{source}, fields: []string{"price"}},
		{name: "forged quote", evidence: SupplyChainSemanticEvidence{SourceType: SupplyChainSemanticEvidenceModel, Field: "price", Quote: "预算9000元", SystemMessageID: 42, MessageRef: "hub:42"}, sources: []SupplyChainSemanticMessage{source}, fields: []string{"price"}},
		{name: "control char in quote", evidence: SupplyChainSemanticEvidence{SourceType: SupplyChainSemanticEvidenceModel, Field: "price", Quote: "预算\x00", SystemMessageID: 42, MessageRef: "hub:42"}, sources: []SupplyChainSemanticMessage{source}, fields: []string{"price"}},
		{name: "missing message id", evidence: SupplyChainSemanticEvidence{SourceType: SupplyChainSemanticEvidenceModel, Field: "price", Quote: "预算  8000元/项目", MessageRef: "hub:42"}, sources: []SupplyChainSemanticMessage{source}, fields: []string{"price"}},
		{name: "unmatched message id", evidence: SupplyChainSemanticEvidence{SourceType: SupplyChainSemanticEvidenceModel, Field: "price", Quote: "预算  8000元/项目", SystemMessageID: 99, MessageRef: "hub:99"}, sources: []SupplyChainSemanticMessage{source}, fields: []string{"price"}},
		{name: "forged message ref", evidence: SupplyChainSemanticEvidence{SourceType: SupplyChainSemanticEvidenceModel, Field: "price", Quote: "预算  8000元/项目", SystemMessageID: 42, MessageRef: "event:42"}, sources: []SupplyChainSemanticMessage{source}, fields: []string{"price"}},
		{name: "model evidence with manual record", evidence: SupplyChainSemanticEvidence{SourceType: SupplyChainSemanticEvidenceModel, Field: "price", Quote: "预算  8000元/项目", SystemMessageID: 42, MessageRef: "hub:42", ManualRecordID: "manual-1"}, sources: []SupplyChainSemanticMessage{source}, fields: []string{"price"}},
		{name: "manual evidence with system id", evidence: SupplyChainSemanticEvidence{SourceType: SupplyChainSemanticEvidenceManual, Field: "price", Quote: "人工录入", SystemMessageID: 42, ManualRecordID: "manual-1"}, fields: []string{"price"}},
		{name: "manual evidence with message ref", evidence: SupplyChainSemanticEvidence{SourceType: SupplyChainSemanticEvidenceManual, Field: "price", Quote: "人工录入", MessageRef: "hub:42", ManualRecordID: "manual-1"}, fields: []string{"price"}},
		{name: "manual evidence missing record", evidence: SupplyChainSemanticEvidence{SourceType: SupplyChainSemanticEvidenceManual, Field: "price", Quote: "人工录入"}, fields: []string{"price"}},
		{name: "manual evidence control record", evidence: SupplyChainSemanticEvidence{SourceType: SupplyChainSemanticEvidenceManual, Field: "price", Quote: "人工录入", ManualRecordID: "manual\x00"}, fields: []string{"price"}},
		{name: "empty allowed fields", evidence: evidence, sources: []SupplyChainSemanticMessage{source}, fields: nil},
		{name: "invalid source", evidence: evidence, sources: []SupplyChainSemanticMessage{{ID: 42, TenantID: 9}}, fields: []string{"price"}},
		{name: "duplicate source ids", evidence: evidence, sources: []SupplyChainSemanticMessage{source, source}, fields: []string{"price"}},
		{name: "outbound source", evidence: evidence, sources: []SupplyChainSemanticMessage{func() SupplyChainSemanticMessage { value := source; value.Direction = "outbound"; return value }()}, fields: []string{"price"}},
		{name: "zero source occurred time", evidence: evidence, sources: []SupplyChainSemanticMessage{func() SupplyChainSemanticMessage { value := source; value.OccurredAt = time.Time{}; return value }()}, fields: []string{"price"}},
		{name: "empty source content", evidence: evidence, sources: []SupplyChainSemanticMessage{func() SupplyChainSemanticMessage { value := source; value.Content = ""; return value }()}, fields: []string{"price"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := ValidateSupplyChainSemanticEvidence(test.evidence, test.sources, test.fields); !errors.Is(err, ErrInvalidSupplyChainSemanticInput) {
				t.Fatalf("非法证据应稳定拒绝，实际错误为 %v", err)
			}
		})
	}
}

func TestEvaluateSupplyChainUtteranceSeparatesNegativeResolvedProxyAndContinuation(t *testing.T) {
	t.Run("withdrawal with explicit target", func(t *testing.T) {
		got, err := EvaluateSupplyChainUtterance(SupplyChainUtteranceInput{
			Text:                 "我不要投流了",
			CandidateItemIDs:     []string{"item-ad", "item-tutor"},
			ExplicitTargetItemID: "item-ad",
		})
		if err != nil {
			t.Fatalf("明确否定应可判定，实际错误：%v", err)
		}
		if got.Kind != SupplyChainUtteranceWithdrawal || got.TargetScope != SupplyChainTargetScopeExplicit ||
			len(got.TargetItemIDs) != 1 || got.TargetItemIDs[0] != "item-ad" ||
			got.DesiredStatus != SupplyChainSemanticStatusWithdrawn || got.EligibleForRecommendation ||
			got.RequiresReview || !got.PreservesUnrelatedItems || !got.EvidenceRetained {
			t.Fatalf("明确否定只应撤回对应条目并保留其他需求，实际为 %+v", got)
		}
	})

	t.Run("withdrawal with ambiguous scope reviews instead of withdrawing all", func(t *testing.T) {
		got, err := EvaluateSupplyChainUtterance(SupplyChainUtteranceInput{
			Text:             "这些都不要了",
			CandidateItemIDs: []string{"item-ad", "item-tutor"},
		})
		if err != nil {
			t.Fatalf("范围不明确否定应进入复核而非报错，实际错误：%v", err)
		}
		if got.Kind != SupplyChainUtteranceWithdrawal || got.TargetScope != SupplyChainTargetScopeMultipleCandidates ||
			len(got.TargetItemIDs) != 0 || got.DesiredStatus != SupplyChainSemanticStatusReviewRequired ||
			!got.RequiresReview || got.AllowsActivation || got.EligibleForRecommendation || !got.PreservesUnrelatedItems {
			t.Fatalf("范围不明确否定不得撤销所有需求，实际为 %+v", got)
		}
	})

	t.Run("withdrawal without candidates", func(t *testing.T) {
		got, err := EvaluateSupplyChainUtterance(SupplyChainUtteranceInput{Text: "不需要了"})
		if err != nil {
			t.Fatalf("无候选否定应进入复核，实际错误：%v", err)
		}
		if got.TargetScope != SupplyChainTargetScopeNone || got.DesiredStatus != SupplyChainSemanticStatusReviewRequired || !got.RequiresReview {
			t.Fatalf("无候选否定应进入复核，实际为 %+v", got)
		}
	})

	t.Run("resolved with single candidate", func(t *testing.T) {
		got, err := EvaluateSupplyChainUtterance(SupplyChainUtteranceInput{
			Text:             "这次已经找到了",
			CandidateItemIDs: []string{"item-tutor"},
		})
		if err != nil {
			t.Fatalf("明确已解决应可判定，实际错误：%v", err)
		}
		if got.Kind != SupplyChainUtteranceResolved || got.TargetScope != SupplyChainTargetScopeSingleCandidate ||
			got.DesiredStatus != SupplyChainSemanticStatusFulfilled || got.RequiresReview ||
			got.EligibleForRecommendation || !got.PreservesUnrelatedItems {
			t.Fatalf("已解决对应需求应置 fulfilled 并排除新推荐，实际为 %+v", got)
		}
	})

	t.Run("resolved with ambiguous scope", func(t *testing.T) {
		got, err := EvaluateSupplyChainUtterance(SupplyChainUtteranceInput{
			Text:             "已经解决了",
			CandidateItemIDs: []string{"item-a", "item-b"},
		})
		if err != nil {
			t.Fatalf("范围不明确已解决应进入复核，实际错误：%v", err)
		}
		if got.DesiredStatus != SupplyChainSemanticStatusReviewRequired || !got.RequiresReview || len(got.TargetItemIDs) != 0 {
			t.Fatalf("范围不明确已解决不得批量标记，实际为 %+v", got)
		}
	})

	t.Run("current self need allows activation", func(t *testing.T) {
		got, err := EvaluateSupplyChainUtterance(SupplyChainUtteranceInput{Text: "我这边需要上海美业投流"})
		if err != nil {
			t.Fatalf("当前明确需求应可判定，实际错误：%v", err)
		}
		if got.Kind != SupplyChainUtteranceActiveNeed || got.PrincipalType != SupplyChainSemanticPrincipalSelf ||
			got.DesiredStatus != SupplyChainSemanticStatusActive || !got.AllowsActivation || !got.CurrentIntent ||
			!got.EligibleForRecommendation || got.RequiresReview || !got.EvidenceRetained {
			t.Fatalf("当前本人明确需求应允许激活，实际为 %+v", got)
		}
	})

	t.Run("third party resource without proxy authorization enters review", func(t *testing.T) {
		got, err := EvaluateSupplyChainUtterance(SupplyChainUtteranceInput{Text: "朋友有老师资源"})
		if err != nil {
			t.Fatalf("第三方资源应可判定，实际错误：%v", err)
		}
		if got.Kind != SupplyChainUtteranceThirdPartyResource || got.PrincipalType != SupplyChainSemanticPrincipalThirdParty ||
			got.PrincipalRelation != "friend" || got.DesiredStatus != SupplyChainSemanticStatusReviewRequired ||
			!got.RequiresReview || got.AllowsActivation || got.EligibleForRecommendation || !got.EvidenceRetained {
			t.Fatalf("无代理授权的第三方资源必须进入复核，实际为 %+v", got)
		}
	})

	t.Run("third party resource ignoring caller proxy flag enters review", func(t *testing.T) {
		got, err := EvaluateSupplyChainUtterance(SupplyChainUtteranceInput{
			Text:                       "朋友有老师资源",
			ExplicitProxyAuthorization: true,
		})
		if err != nil {
			t.Fatalf("第三方资源应可判定，实际错误：%v", err)
		}
		if got.PrincipalType != SupplyChainSemanticPrincipalThirdParty || got.DesiredStatus != SupplyChainSemanticStatusReviewRequired ||
			got.AllowsActivation || !got.RequiresReview || got.EligibleForRecommendation {
			t.Fatalf("调用方传入代理授权标记不得替代原文信号，实际为 %+v", got)
		}
	})

	t.Run("third party resource with contact marker but no proxy signal enters review", func(t *testing.T) {
		got, err := EvaluateSupplyChainUtterance(SupplyChainUtteranceInput{Text: "朋友有老师资源，可以直接联系我"})
		if err != nil {
			t.Fatalf("第三方资源应可判定，实际错误：%v", err)
		}
		if got.PrincipalType != SupplyChainSemanticPrincipalThirdParty || got.DesiredStatus != SupplyChainSemanticStatusReviewRequired ||
			got.AllowsActivation || !got.RequiresReview || got.EligibleForRecommendation {
			t.Fatalf("缺少托付原文信号的第三方资源不得自动激活，实际为 %+v", got)
		}
	})

	t.Run("proxy request with direct contact allows activation", func(t *testing.T) {
		got, err := EvaluateSupplyChainUtterance(SupplyChainUtteranceInput{Text: "朋友托我找老师，可以直接联系我"})
		if err != nil {
			t.Fatalf("明确代理请求应可判定，实际错误：%v", err)
		}
		if got.Kind != SupplyChainUtteranceProxyRequest || got.PrincipalType != SupplyChainSemanticPrincipalAuthorizedProxy ||
			got.PrincipalRelation != "friend" || !got.AllowsActivation || got.RequiresReview ||
			got.DesiredStatus != SupplyChainSemanticStatusActive || !got.CurrentIntent {
			t.Fatalf("明确代理意图且可直接联系时应区分实际主体并允许激活，实际为 %+v", got)
		}
	})

	t.Run("proxy request without explicit authorization enters review", func(t *testing.T) {
		got, err := EvaluateSupplyChainUtterance(SupplyChainUtteranceInput{Text: "朋友托我找老师"})
		if err != nil {
			t.Fatalf("缺少联系授权的代理请求应进入复核，实际错误：%v", err)
		}
		if got.PrincipalType != SupplyChainSemanticPrincipalAuthorizedProxy || got.AllowsActivation ||
			!got.RequiresReview || got.DesiredStatus != SupplyChainSemanticStatusReviewRequired {
			t.Fatalf("缺少明确代理授权时不得直接激活，实际为 %+v", got)
		}
	})

	t.Run("correction targets existing item without activating", func(t *testing.T) {
		got, err := EvaluateSupplyChainUtterance(SupplyChainUtteranceInput{
			Text:                 "刚才说错了，预算是八千",
			CandidateItemIDs:     []string{"item-ad"},
			ExplicitTargetItemID: "item-ad",
		})
		if err != nil {
			t.Fatalf("更正表达应可判定，实际错误：%v", err)
		}
		if got.Kind != SupplyChainUtteranceCorrection || !got.Correction || got.TargetScope != SupplyChainTargetScopeExplicit ||
			len(got.TargetItemIDs) != 1 || got.TargetItemIDs[0] != "item-ad" || got.RequiresReview ||
			got.DesiredStatus == SupplyChainSemanticStatusActive || got.AllowsActivation || !got.EvidenceRetained {
			t.Fatalf("更正应指向原条目进入修订而非直接激活，实际为 %+v", got)
		}
	})

	t.Run("continuation add links original and adds independent item", func(t *testing.T) {
		got, err := EvaluateSupplyChainUtterance(SupplyChainUtteranceInput{
			Text:                 "上次那个还要，再加一个英语老师",
			CandidateItemIDs:     []string{"item-tutor"},
			ExplicitTargetItemID: "item-tutor",
		})
		if err != nil {
			t.Fatalf("延续新增表达应可判定，实际错误：%v", err)
		}
		if got.Kind != SupplyChainUtteranceContinuationAdd || !got.RequiresLinkedItem || !got.RequiresNewIndependentItem ||
			len(got.TargetItemIDs) != 1 || got.TargetItemIDs[0] != "item-tutor" || got.RequiresReview ||
			!got.AllowsActivation || got.DesiredStatus != SupplyChainSemanticStatusActive || !got.EvidenceRetained {
			t.Fatalf("延续新增必须关联原需求并创建独立新条目而非按标题合并，实际为 %+v", got)
		}
	})

	t.Run("continuation add with ambiguous link enters review", func(t *testing.T) {
		got, err := EvaluateSupplyChainUtterance(SupplyChainUtteranceInput{
			Text:             "再加一个英语老师",
			CandidateItemIDs: []string{"item-a", "item-b"},
		})
		if err != nil {
			t.Fatalf("关联不确定的新增应进入复核，实际错误：%v", err)
		}
		if !got.RequiresLinkedItem || !got.RequiresNewIndependentItem || !got.RequiresReview ||
			got.AllowsActivation || got.DesiredStatus != SupplyChainSemanticStatusReviewRequired {
			t.Fatalf("关联不确定时不得自动合并或激活，实际为 %+v", got)
		}
	})

	t.Run("non current expressions never auto activate", func(t *testing.T) {
		tests := []struct {
			name string
			text string
			kind SupplyChainUtteranceKind
		}{
			{name: "historical", text: "之前说过要投流", kind: SupplyChainUtteranceHistorical},
			{name: "hypothetical", text: "如果朋友有老师资源就好了", kind: SupplyChainUtteranceHypothetical},
			{name: "question", text: "还能找老师吗？", kind: SupplyChainUtteranceQuestion},
			{name: "quoted", text: "转发：朋友有老师资源", kind: SupplyChainUtteranceQuoted},
		}
		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				got, err := EvaluateSupplyChainUtterance(SupplyChainUtteranceInput{Text: test.text})
				if err != nil {
					t.Fatalf("非当前意图表达应保留并判定，实际错误：%v", err)
				}
				if got.Kind != test.kind || got.CurrentIntent || got.AllowsActivation || !got.RequiresReview ||
					got.EligibleForRecommendation || got.DesiredStatus == SupplyChainSemanticStatusActive || !got.EvidenceRetained {
					t.Fatalf("历史/假设/反问/引用不得自动激活，实际为 %+v", got)
				}
			})
		}
	})

	t.Run("invalid input rejected", func(t *testing.T) {
		tests := []SupplyChainUtteranceInput{
			{Text: ""},
			{Text: "   "},
			{Text: "需要\x00服务"},
			{Text: "需要服务", CandidateItemIDs: []string{""}},
			{Text: "需要服务", CandidateItemIDs: []string{"item-a", " item-a "}},
			{Text: "需要服务", CandidateItemIDs: []string{"item-a"}, ExplicitTargetItemID: "item-b"},
			{Text: "需要服务", ExplicitTargetItemID: "item-a"},
		}
		for _, input := range tests {
			if _, err := EvaluateSupplyChainUtterance(input); !errors.Is(err, ErrInvalidSupplyChainSemanticInput) {
				t.Fatalf("非法表达输入应稳定拒绝：%+v，实际错误 %v", input, err)
			}
		}
	})
}

func TestEvaluateSupplyChainPrincipal(t *testing.T) {
	tests := []struct {
		name             string
		input            SupplyChainPrincipalInput
		requiresReview   bool
		allowsActivation bool
		proxyAuthorized  bool
		principalType    string
	}{
		{name: "self", input: SupplyChainPrincipalInput{PrincipalType: SupplyChainSemanticPrincipalSelf, Relation: "self"}, principalType: SupplyChainSemanticPrincipalSelf, allowsActivation: true},
		{name: "unknown", input: SupplyChainPrincipalInput{PrincipalType: SupplyChainSemanticPrincipalUnknown, Relation: "unknown"}, principalType: SupplyChainSemanticPrincipalUnknown, requiresReview: true},
		{name: "third party unauthorized", input: SupplyChainPrincipalInput{PrincipalType: SupplyChainSemanticPrincipalThirdParty, Relation: "friend"}, principalType: SupplyChainSemanticPrincipalThirdParty, requiresReview: true},
		{name: "third party authorized", input: SupplyChainPrincipalInput{PrincipalType: SupplyChainSemanticPrincipalThirdParty, Relation: "friend", ProxyAuthorization: true, ClearProxyIntent: true}, principalType: SupplyChainSemanticPrincipalThirdParty, allowsActivation: true, proxyAuthorized: true},
		{name: "third party missing clear intent", input: SupplyChainPrincipalInput{PrincipalType: SupplyChainSemanticPrincipalThirdParty, Relation: "friend", ProxyAuthorization: true}, principalType: SupplyChainSemanticPrincipalThirdParty, requiresReview: true, proxyAuthorized: true},
		{name: "authorized proxy clear", input: SupplyChainPrincipalInput{PrincipalType: SupplyChainSemanticPrincipalAuthorizedProxy, Relation: "friend", ProxyAuthorization: true, ClearProxyIntent: true}, principalType: SupplyChainSemanticPrincipalAuthorizedProxy, allowsActivation: true, proxyAuthorized: true},
		{name: "authorized proxy missing authorization", input: SupplyChainPrincipalInput{PrincipalType: SupplyChainSemanticPrincipalAuthorizedProxy, Relation: "friend", ClearProxyIntent: true}, principalType: SupplyChainSemanticPrincipalAuthorizedProxy, requiresReview: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := EvaluateSupplyChainPrincipal(test.input)
			if err != nil {
				t.Fatalf("有效主体输入不应报错：%v", err)
			}
			if got.PrincipalType != test.principalType || got.RequiresReview != test.requiresReview ||
				got.AllowsActivation != test.allowsActivation || got.ProxyAuthorized != test.proxyAuthorized {
				t.Fatalf("主体归属判定错误，实际为 %+v", got)
			}
		})
	}
	invalid := []SupplyChainPrincipalInput{
		{PrincipalType: "", Relation: "self"},
		{PrincipalType: "agent", Relation: "friend"},
		{PrincipalType: SupplyChainSemanticPrincipalSelf, Relation: " "},
		{PrincipalType: SupplyChainSemanticPrincipalThirdParty, Relation: "friend\x00"},
	}
	for _, input := range invalid {
		if _, err := EvaluateSupplyChainPrincipal(input); !errors.Is(err, ErrInvalidSupplyChainSemanticInput) {
			t.Fatalf("非法主体输入应稳定拒绝：%+v，实际错误 %v", input, err)
		}
	}
}

func TestNormalizeSupplyChainPriceDistinguishesKindsAndValidatesCanonical(t *testing.T) {
	budget, err := NormalizeSupplyChainPrice(SupplyChainPriceDraft{
		Kind:          SupplyChainPriceKindBudget,
		Currency:      "cny",
		Amount:        "008000.00",
		Unit:          "元",
		BillingPeriod: SupplyChainBillingPeriodProject,
		TaxIncluded:   SupplyChainPriceTaxIncluded,
		RawExpression: "预算8000元/项目（含税）",
	})
	if err != nil {
		t.Fatalf("有效预算应规范化，实际错误：%v", err)
	}
	if budget.Kind != SupplyChainPriceKindBudget || budget.Currency != "CNY" || budget.Amount != "8000" ||
		budget.Unit != "元" || budget.BillingPeriod != SupplyChainBillingPeriodProject ||
		budget.TaxIncluded != SupplyChainPriceTaxIncluded || budget.RawExpression != "预算8000元/项目（含税）" {
		t.Fatalf("预算规范化结果错误：%+v", budget)
	}

	quote, err := NormalizeSupplyChainPrice(SupplyChainPriceDraft{
		Kind:          SupplyChainPriceKindQuote,
		Currency:      "CNY",
		MinAmount:     "0600.50",
		MaxAmount:     "800.00",
		Unit:          "课时",
		BillingPeriod: SupplyChainBillingPeriodSession,
		TaxIncluded:   SupplyChainPriceTaxExcluded,
		RawExpression: "每课时600.5至800元不含税",
	})
	if err != nil {
		t.Fatalf("有效区间报价应规范化，实际错误：%v", err)
	}
	if quote.MinAmount != "600.5" || quote.MaxAmount != "800" || quote.Amount != "" {
		t.Fatalf("区间报价十进制边界规范化错误：%+v", quote)
	}

	aliasedCurrency, err := NormalizeSupplyChainPrice(SupplyChainPriceDraft{
		Kind: SupplyChainPriceKindBudget, Currency: "人民币", Amount: "8000", MinAmount: "8000.00", MaxAmount: "8000",
		Unit: "项目", BillingPeriod: SupplyChainBillingPeriodProject, TaxIncluded: SupplyChainPriceTaxUnknown,
		RawExpression: "服务费预算人民币8000元/项目",
	})
	if err != nil {
		t.Fatalf("人民币币种与相同的金额/区间边界应规范化，实际错误：%v", err)
	}
	if aliasedCurrency.Currency != "CNY" || aliasedCurrency.Amount != "8000" || aliasedCurrency.MinAmount != "" || aliasedCurrency.MaxAmount != "" {
		t.Fatalf("币种别名与等价区间规范化错误：%+v", aliasedCurrency)
	}
	equalRange, err := NormalizeSupplyChainPrice(SupplyChainPriceDraft{
		Kind: SupplyChainPriceKindQuote, Currency: "RMB", MinAmount: "7000", MaxAmount: "7000.00",
		Unit: "项目", BillingPeriod: SupplyChainBillingPeriodProject, TaxIncluded: SupplyChainPriceTaxUnknown,
		RawExpression: "人民币7000元/项目",
	})
	if err != nil || equalRange.Currency != "CNY" || equalRange.Amount != "7000" || equalRange.MinAmount != "" || equalRange.MaxAmount != "" {
		t.Fatalf("相等区间应折叠为单一金额：%+v err=%v", equalRange, err)
	}

	for _, draft := range []SupplyChainPriceDraft{
		{Kind: SupplyChainPriceKindNegotiable, RawExpression: "面议"},
		{Kind: SupplyChainPriceKindFree, RawExpression: "免费"},
		{Kind: SupplyChainPriceKindUnknown, RawExpression: "价格未知"},
	} {
		fact, err := NormalizeSupplyChainPrice(draft)
		if err != nil {
			t.Fatalf("面议/免费/未知应可独立表示：%+v，实际错误 %v", draft, err)
		}
		if fact.Kind != draft.Kind || fact.TaxIncluded != SupplyChainPriceTaxUnknown || fact.Currency != "" || fact.Amount != "" || fact.RawExpression != draft.RawExpression {
			t.Fatalf("非数值价格口径必须独立且不得伪造数值：%+v", fact)
		}
	}

	invalid := []SupplyChainPriceDraft{
		{Kind: "", RawExpression: "未知"},
		{Kind: "estimate", RawExpression: "约八千"},
		{Kind: SupplyChainPriceKindBudget, Currency: "CNY", Amount: "8000", Unit: "元", BillingPeriod: SupplyChainBillingPeriodProject, TaxIncluded: SupplyChainPriceTaxIncluded},
		{Kind: SupplyChainPriceKindBudget, Currency: "CNY", Unit: "元", BillingPeriod: SupplyChainBillingPeriodProject, TaxIncluded: SupplyChainPriceTaxIncluded, RawExpression: "预算未知"},
		{Kind: SupplyChainPriceKindBudget, Currency: "CNY", Amount: "-1", Unit: "元", BillingPeriod: SupplyChainBillingPeriodProject, TaxIncluded: SupplyChainPriceTaxIncluded, RawExpression: "预算-1"},
		{Kind: SupplyChainPriceKindBudget, Currency: "CNY", Amount: "0", Unit: "元", BillingPeriod: SupplyChainBillingPeriodProject, TaxIncluded: SupplyChainPriceTaxIncluded, RawExpression: "预算0"},
		{Kind: SupplyChainPriceKindBudget, Currency: "CNY", Amount: "abc", Unit: "元", BillingPeriod: SupplyChainBillingPeriodProject, TaxIncluded: SupplyChainPriceTaxIncluded, RawExpression: "预算abc"},
		{Kind: SupplyChainPriceKindBudget, Currency: "CNY", Amount: "8000", MinAmount: "6000", Unit: "元", BillingPeriod: SupplyChainBillingPeriodProject, TaxIncluded: SupplyChainPriceTaxIncluded, RawExpression: "预算8000"},
		{Kind: SupplyChainPriceKindQuote, Currency: "CNY", MinAmount: "900", MaxAmount: "800", Unit: "元", BillingPeriod: SupplyChainBillingPeriodProject, TaxIncluded: SupplyChainPriceTaxIncluded, RawExpression: "800至900"},
		{Kind: SupplyChainPriceKindBudget, Currency: "CNY", Amount: "8000", Unit: "", BillingPeriod: SupplyChainBillingPeriodProject, TaxIncluded: SupplyChainPriceTaxIncluded, RawExpression: "预算8000"},
		{Kind: SupplyChainPriceKindBudget, Currency: "CNY", Amount: "8000", Unit: "元", BillingPeriod: "", TaxIncluded: SupplyChainPriceTaxIncluded, RawExpression: "预算8000"},
		{Kind: SupplyChainPriceKindBudget, Currency: "CNY", Amount: "8000", Unit: "元", BillingPeriod: "fortnight", TaxIncluded: SupplyChainPriceTaxIncluded, RawExpression: "预算8000"},
		{Kind: SupplyChainPriceKindBudget, Currency: "CNY", Amount: "8000", Unit: "元", BillingPeriod: SupplyChainBillingPeriodProject, TaxIncluded: "", RawExpression: "预算8000"},
		{Kind: SupplyChainPriceKindBudget, Currency: "CNY", Amount: "8000", Unit: "元", BillingPeriod: SupplyChainBillingPeriodProject, TaxIncluded: "deducted", RawExpression: "预算8000"},
		{Kind: SupplyChainPriceKindNegotiable, Amount: "8000", RawExpression: "面议"},
		{Kind: SupplyChainPriceKindFree, Currency: "CNY", RawExpression: "免费"},
		{Kind: SupplyChainPriceKindUnknown, MinAmount: "1", RawExpression: "未知"},
		{Kind: SupplyChainPriceKindNegotiable, RawExpression: "面议\x00"},
		{Kind: SupplyChainPriceKindFree, RawExpression: "免费", TaxIncluded: SupplyChainPriceTaxIncluded},
	}
	for _, draft := range invalid {
		if _, err := NormalizeSupplyChainPrice(draft); !errors.Is(err, ErrInvalidSupplyChainSemanticInput) {
			t.Fatalf("非法价格草稿应稳定拒绝：%+v，实际错误 %v", draft, err)
		}
	}

	sameDifferentRaw, err := NormalizeSupplyChainPrice(SupplyChainPriceDraft{
		Kind:          SupplyChainPriceKindBudget,
		Currency:      "CNY",
		Amount:        "8000",
		Unit:          "元",
		BillingPeriod: SupplyChainBillingPeriodProject,
		TaxIncluded:   SupplyChainPriceTaxIncluded,
		RawExpression: "总预算八千元整",
	})
	if err != nil {
		t.Fatalf("同义改写预算应可规范化，实际错误：%v", err)
	}
	if !SupplyChainPriceValuesEqual(budget, sameDifferentRaw) {
		t.Fatalf("价格语义相同仅原始措辞改写不得判定为实质变化")
	}
	changed := budget
	changed.Amount = "9000"
	if SupplyChainPriceValuesEqual(budget, changed) {
		t.Fatalf("不同预算金额必须判定为语义变化")
	}
	forged := budget
	forged.Currency = "RMB1"
	if SupplyChainPriceValuesEqual(budget, forged) {
		t.Fatalf("非法价格事实应 fail-closed 判定不相等")
	}
}

func TestResolveSupplyChainTimeWindowUsesMessageTimeAndPreservesRawExpression(t *testing.T) {
	location := time.FixedZone("UTC+8", 8*3600)
	messageTime := time.Date(2026, 12, 18, 10, 30, 0, 0, location)

	tomorrow, err := ResolveSupplyChainTimeWindow(SupplyChainTimeWindowInput{
		Expression:  "明天",
		MessageTime: messageTime,
		Location:    location,
	})
	if err != nil {
		t.Fatalf("相对日期应可解析，实际错误：%v", err)
	}
	wantTomorrowStart := time.Date(2026, 12, 19, 0, 0, 0, 0, location)
	if tomorrow.RawExpression != "明天" || !tomorrow.Earliest.Equal(wantTomorrowStart) ||
		!tomorrow.Latest.Equal(wantTomorrowStart.Add(24*time.Hour)) || tomorrow.Granularity != SupplyChainTimeGranularityDay {
		t.Fatalf("明天必须按消息发送时间解析而非重试日，实际为 %+v", tomorrow)
	}

	nextWednesday, err := ResolveSupplyChainTimeWindow(SupplyChainTimeWindowInput{
		Expression:  "下周三",
		MessageTime: messageTime,
		Location:    location,
	})
	if err != nil {
		t.Fatalf("下周日期应可解析，实际错误：%v", err)
	}
	wantWednesday := time.Date(2026, 12, 23, 0, 0, 0, 0, location)
	if !nextWednesday.Earliest.Equal(wantWednesday) || !nextWednesday.Latest.Equal(wantWednesday.Add(24*time.Hour)) {
		t.Fatalf("下周三解析错误，实际为 %+v", nextWednesday)
	}

	march, err := ResolveSupplyChainTimeWindow(SupplyChainTimeWindowInput{
		Expression:  "2027年3月",
		MessageTime: messageTime,
		Location:    location,
	})
	if err != nil {
		t.Fatalf("绝对月份应可解析，实际错误：%v", err)
	}
	if march.Granularity != SupplyChainTimeGranularityMonth ||
		!march.Earliest.Equal(time.Date(2027, 3, 1, 0, 0, 0, 0, location)) ||
		!march.Latest.Equal(time.Date(2027, 4, 1, 0, 0, 0, 0, location)) {
		t.Fatalf("2027年3月解析错误，实际为 %+v", march)
	}

	day, err := ResolveSupplyChainTimeWindow(SupplyChainTimeWindowInput{
		Expression:  "2027-03-15",
		MessageTime: messageTime,
		Location:    location,
	})
	if err != nil {
		t.Fatalf("绝对日期应可解析，实际错误：%v", err)
	}
	if !day.Earliest.Equal(time.Date(2027, 3, 15, 0, 0, 0, 0, location)) ||
		!day.Latest.Equal(time.Date(2027, 3, 16, 0, 0, 0, 0, location)) {
		t.Fatalf("绝对日期解析错误，实际为 %+v", day)
	}

	instant, err := ResolveSupplyChainTimeWindow(SupplyChainTimeWindowInput{
		Expression:  "2027-03-15T09:00:00Z",
		MessageTime: messageTime,
		Location:    location,
	})
	if err != nil {
		t.Fatalf("绝对时刻应可解析，实际错误：%v", err)
	}
	if instant.Granularity != SupplyChainTimeGranularityInstant || !instant.Earliest.Equal(instant.Latest) ||
		!instant.Earliest.Equal(time.Date(2027, 3, 15, 9, 0, 0, 0, time.UTC)) {
		t.Fatalf("绝对时刻解析错误，实际为 %+v", instant)
	}

	retryLater, err := ResolveSupplyChainTimeWindow(SupplyChainTimeWindowInput{
		Expression:  "明天",
		MessageTime: messageTime.Add(72 * time.Hour),
		Location:    location,
	})
	if err != nil {
		t.Fatalf("不同消息时间解析应成功：%v", err)
	}
	if retryLater.Earliest.Equal(tomorrow.Earliest) || !retryLater.Earliest.Equal(tomorrow.Earliest.Add(72*time.Hour)) {
		t.Fatalf("相对时间必须锚定各自消息时间，实际为 %+v", retryLater)
	}

	invalid := []SupplyChainTimeWindowInput{
		{Expression: "", MessageTime: messageTime, Location: location},
		{Expression: "明天", MessageTime: time.Time{}, Location: location},
		{Expression: "明天", MessageTime: messageTime, Location: nil},
		{Expression: "2026-02-30", MessageTime: messageTime, Location: location},
		{Expression: "下下下周", MessageTime: messageTime, Location: location},
		{Expression: "明天\x00", MessageTime: messageTime, Location: location},
		{Expression: "2027年13月", MessageTime: messageTime, Location: location},
	}
	for _, input := range invalid {
		if _, err := ResolveSupplyChainTimeWindow(input); !errors.Is(err, ErrInvalidSupplyChainSemanticInput) {
			t.Fatalf("非法时间输入应稳定拒绝：%+v，实际错误 %v", input, err)
		}
	}

	rawChanged := tomorrow
	rawChanged.RawExpression = "次日"
	if !SupplyChainTimeWindowValuesEqual(tomorrow, rawChanged) {
		t.Fatalf("原始措辞变化但绝对时间相同不得判定为实质变化")
	}
	shifted := tomorrow
	shifted.Earliest = shifted.Earliest.Add(24 * time.Hour)
	shifted.Latest = shifted.Latest.Add(24 * time.Hour)
	if SupplyChainTimeWindowValuesEqual(tomorrow, shifted) {
		t.Fatalf("绝对时间偏移必须判定为实质变化")
	}
	invalidFact := tomorrow
	invalidFact.Latest = invalidFact.Earliest.Add(-time.Hour)
	if SupplyChainTimeWindowValuesEqual(tomorrow, invalidFact) {
		t.Fatalf("非法时间事实应 fail-closed 判定不相等")
	}
}

func TestEvaluateSupplyChainCorrectionPriceTimeLockAndRevisionConflict(t *testing.T) {
	source := SupplyChainSemanticMessage{
		ID:             100,
		TenantID:       9,
		GroupCode:      "wechat",
		AccountID:      "account-a",
		ConversationID: "conversation-a",
		SenderID:       "sender-a",
		Direction:      "inbound",
		Content:        "刚才说错了，预算八千元，下周三上门",
		OccurredAt:     time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC),
	}
	location := time.FixedZone("UTC+8", 8*3600)
	oldPrice, err := NormalizeSupplyChainPrice(SupplyChainPriceDraft{Kind: SupplyChainPriceKindBudget, Currency: "CNY", Amount: "6000", Unit: "元", BillingPeriod: SupplyChainBillingPeriodProject, TaxIncluded: SupplyChainPriceTaxIncluded, RawExpression: "预算6000元"})
	if err != nil {
		t.Fatalf("构造旧价格失败：%v", err)
	}
	newPrice, err := NormalizeSupplyChainPrice(SupplyChainPriceDraft{Kind: SupplyChainPriceKindBudget, Currency: "CNY", Amount: "8000", Unit: "元", BillingPeriod: SupplyChainBillingPeriodProject, TaxIncluded: SupplyChainPriceTaxIncluded, RawExpression: "预算八千元"})
	if err != nil {
		t.Fatalf("构造新价格失败：%v", err)
	}
	equivalentPrice, err := NormalizeSupplyChainPrice(SupplyChainPriceDraft{Kind: SupplyChainPriceKindBudget, Currency: "CNY", Amount: "6000", Unit: "元", BillingPeriod: SupplyChainBillingPeriodProject, TaxIncluded: SupplyChainPriceTaxIncluded, RawExpression: "总预算六千元整"})
	if err != nil {
		t.Fatalf("构造同义价格失败：%v", err)
	}
	oldTime, err := ResolveSupplyChainTimeWindow(SupplyChainTimeWindowInput{Expression: "明天", MessageTime: time.Date(2026, 12, 18, 10, 0, 0, 0, location), Location: location})
	if err != nil {
		t.Fatalf("构造旧时间失败：%v", err)
	}
	newTime, err := ResolveSupplyChainTimeWindow(SupplyChainTimeWindowInput{Expression: "下周三", MessageTime: time.Date(2026, 12, 18, 10, 0, 0, 0, location), Location: location})
	if err != nil {
		t.Fatalf("构造新时间失败：%v", err)
	}
	modelPriceEvidence := SupplyChainSemanticEvidence{
		SourceType:      SupplyChainSemanticEvidenceModel,
		Field:           "price",
		Quote:           "预算八千元",
		SystemMessageID: 100,
		MessageRef:      "hub:100",
	}
	modelTimeEvidence := SupplyChainSemanticEvidence{
		SourceType:      SupplyChainSemanticEvidenceModel,
		Field:           "time_window",
		Quote:           "下周三上门",
		SystemMessageID: 100,
		MessageRef:      "hub:100",
	}
	baseInput := SupplyChainCorrectionInput{
		TenantID:         9,
		ItemID:           "item-ad",
		CustomerID:       "customer-a",
		Role:             SupplyChainSemanticRoleBuyer,
		CurrentRevision:  3,
		BaseRevision:     3,
		Field:            SupplyChainCorrectionFieldPrice,
		CurrentValue:     SupplyChainCorrectionValue{Price: &oldPrice},
		ProposedValue:    SupplyChainCorrectionValue{Price: &newPrice},
		SourceType:       SupplyChainSemanticEvidenceModel,
		ExtractionTaskID: "task-1",
		ModelVersion:     "model-v1",
		Sources:          []SupplyChainSemanticMessage{source},
		Evidence:         []SupplyChainSemanticEvidence{modelPriceEvidence},
	}

	t.Run("price correction creates revision and invalidates old value", func(t *testing.T) {
		got, err := EvaluateSupplyChainCorrection(baseInput)
		if err != nil {
			t.Fatalf("有效价格更正应成功，实际错误：%v", err)
		}
		if !got.Applied || !got.Changed || !got.RevisionRequired || got.NextRevision != 4 || got.Conflict ||
			got.RequiresReview || !got.OldValueInvalidated || !got.CorrectionChainRetained || got.ManualLockPreserved ||
			len(got.Evidence) != 1 || got.Evidence[0].Quote != modelPriceEvidence.Quote ||
			got.Evidence[0].SystemMessageID != source.ID || got.PreviousCanonical == got.ProposedCanonical {
			t.Fatalf("价格更正必须生成新修订使旧价格失效并保留证据链，实际为 %+v", got)
		}
	})

	t.Run("time correction creates revision", func(t *testing.T) {
		input := baseInput
		input.Field = SupplyChainCorrectionFieldTimeWindow
		input.CurrentValue = SupplyChainCorrectionValue{TimeWindow: &oldTime}
		input.ProposedValue = SupplyChainCorrectionValue{TimeWindow: &newTime}
		input.Evidence = []SupplyChainSemanticEvidence{modelTimeEvidence}
		got, err := EvaluateSupplyChainCorrection(input)
		if err != nil {
			t.Fatalf("有效时间更正应成功，实际错误：%v", err)
		}
		if !got.Applied || !got.RevisionRequired || got.NextRevision != 4 || !got.OldValueInvalidated ||
			!got.CorrectionChainRetained || len(got.Evidence) != 1 || got.Evidence[0].Field != "time_window" {
			t.Fatalf("时间更正必须生成新修订并使旧时间失效，实际为 %+v", got)
		}
	})

	t.Run("same semantic price with different wording is not material", func(t *testing.T) {
		input := baseInput
		input.ProposedValue = SupplyChainCorrectionValue{Price: &equivalentPrice}
		got, err := EvaluateSupplyChainCorrection(input)
		if err != nil {
			t.Fatalf("同义价格重述不应报错：%v", err)
		}
		if got.Applied || got.Changed || got.RevisionRequired || got.NextRevision != 3 || got.OldValueInvalidated ||
			got.CorrectionChainRetained || got.Conflict || got.RequiresReview || len(got.Evidence) != 1 {
			t.Fatalf("同义改写不得产生新修订或使旧值失效，实际为 %+v", got)
		}
	})

	t.Run("manual lock blocks model overwrite and keeps new evidence", func(t *testing.T) {
		input := baseInput
		input.LockedFields = []string{SupplyChainCorrectionFieldPrice}
		got, err := EvaluateSupplyChainCorrection(input)
		if err != nil {
			t.Fatalf("锁定冲突应作为业务冲突返回而非输入错误：%v", err)
		}
		if got.Applied || !got.Conflict || got.ConflictCode != SupplyChainCorrectionConflictManualLock ||
			!got.RequiresReview || !got.ManualLockPreserved || got.NextRevision != 3 || got.RevisionRequired ||
			got.OldValueInvalidated || got.CorrectionChainRetained ||
			len(got.Evidence) != 1 || got.Evidence[0].Quote != "预算八千元" || got.PreviousCanonical == got.ProposedCanonical {
			t.Fatalf("人工锁定字段不得被模型覆盖且必须保留冲突证据，实际为 %+v", got)
		}
	})

	t.Run("locked field with identical model value has no conflict", func(t *testing.T) {
		input := baseInput
		input.LockedFields = []string{SupplyChainCorrectionFieldPrice}
		input.ProposedValue = SupplyChainCorrectionValue{Price: &oldPrice}
		got, err := EvaluateSupplyChainCorrection(input)
		if err != nil {
			t.Fatalf("与锁定值一致的模型证据不应报错：%v", err)
		}
		if got.Applied || got.Conflict || got.RequiresReview || got.NextRevision != 3 || len(got.Evidence) != 1 {
			t.Fatalf("与锁定值一致时不得改写锁定字段或制造冲突，实际为 %+v", got)
		}
	})

	t.Run("manual edit can update locked field", func(t *testing.T) {
		input := baseInput
		input.LockedFields = []string{SupplyChainCorrectionFieldPrice}
		input.SourceType = SupplyChainSemanticEvidenceManual
		input.ExtractionTaskID = ""
		input.ModelVersion = ""
		input.ManualSource = "operator-7"
		input.Sources = nil
		input.Evidence = []SupplyChainSemanticEvidence{{
			SourceType:     SupplyChainSemanticEvidenceManual,
			Field:          "price",
			Quote:          "人工更正预算为八千元",
			ManualRecordID: "manual-record-9",
		}}
		got, err := EvaluateSupplyChainCorrection(input)
		if err != nil {
			t.Fatalf("人工编辑锁定字段应允许，实际错误：%v", err)
		}
		if !got.Applied || got.Conflict || !got.RevisionRequired || got.NextRevision != 4 ||
			!got.OldValueInvalidated || !got.ManualLockPreserved || got.SourceType != SupplyChainSemanticEvidenceManual {
			t.Fatalf("人工编辑锁定字段应生成修订并保持锁定，实际为 %+v", got)
		}
		if len(got.Evidence) != 1 || got.Evidence[0].ManualRecordID != "manual-record-9" || got.Evidence[0].SystemMessageID != 0 {
			t.Fatalf("人工修订证据不得伪造系统消息 ID，实际为 %+v", got.Evidence)
		}
	})

	t.Run("stale base revision conflicts without applying", func(t *testing.T) {
		input := baseInput
		input.BaseRevision = 2
		got, err := EvaluateSupplyChainCorrection(input)
		if err != nil {
			t.Fatalf("过期修订应以冲突结果返回：%v", err)
		}
		if got.Applied || !got.Conflict || got.ConflictCode != SupplyChainCorrectionConflictStaleRevision ||
			!got.RequiresReview || got.NextRevision != 3 || got.OldValueInvalidated ||
			got.CorrectionChainRetained || len(got.Evidence) != 1 {
			t.Fatalf("过期基版本不得应用或使旧值失效，实际为 %+v", got)
		}
	})

	t.Run("invalid inputs rejected", func(t *testing.T) {
		badPrice := newPrice
		badPrice.Amount = "not-a-decimal"
		badTime := newTime
		badTime.Latest = badTime.Earliest.Add(-time.Hour)
		wrongFieldEvidence := modelPriceEvidence
		wrongFieldEvidence.Field = "time_window"
		manualOnModel := modelPriceEvidence
		manualOnModel.SourceType = SupplyChainSemanticEvidenceManual
		manualOnModel.SystemMessageID = 0
		manualOnModel.MessageRef = ""
		manualOnModel.ManualRecordID = "manual-1"
		otherTenantSource := source
		otherTenantSource.TenantID = 10
		tests := []struct {
			name   string
			mutate func(*SupplyChainCorrectionInput)
		}{
			{name: "zero tenant", mutate: func(value *SupplyChainCorrectionInput) { value.TenantID = 0 }},
			{name: "missing item id", mutate: func(value *SupplyChainCorrectionInput) { value.ItemID = " " }},
			{name: "missing customer", mutate: func(value *SupplyChainCorrectionInput) { value.CustomerID = "" }},
			{name: "invalid role", mutate: func(value *SupplyChainCorrectionInput) { value.Role = "unknown" }},
			{name: "zero current revision", mutate: func(value *SupplyChainCorrectionInput) { value.CurrentRevision = 0 }},
			{name: "zero base revision", mutate: func(value *SupplyChainCorrectionInput) { value.BaseRevision = 0 }},
			{name: "base revision ahead", mutate: func(value *SupplyChainCorrectionInput) { value.BaseRevision = 4 }},
			{name: "unknown field", mutate: func(value *SupplyChainCorrectionInput) { value.Field = "unknown_field" }},
			{name: "price field with text value", mutate: func(value *SupplyChainCorrectionInput) { value.CurrentValue = SupplyChainCorrectionValue{Text: "6000"} }},
			{name: "price field with forged fact", mutate: func(value *SupplyChainCorrectionInput) {
				value.ProposedValue = SupplyChainCorrectionValue{Price: &badPrice}
			}},
			{name: "price field with extra time", mutate: func(value *SupplyChainCorrectionInput) { value.ProposedValue.TimeWindow = &newTime }},
			{name: "time field with invalid fact", mutate: func(value *SupplyChainCorrectionInput) {
				value.Field = SupplyChainCorrectionFieldTimeWindow
				value.CurrentValue = SupplyChainCorrectionValue{TimeWindow: &oldTime}
				value.ProposedValue = SupplyChainCorrectionValue{TimeWindow: &badTime}
				value.Evidence = []SupplyChainSemanticEvidence{modelTimeEvidence}
			}},
			{name: "time field with price value", mutate: func(value *SupplyChainCorrectionInput) {
				value.Field = SupplyChainCorrectionFieldTimeWindow
				value.CurrentValue = SupplyChainCorrectionValue{TimeWindow: &oldTime}
				value.ProposedValue = SupplyChainCorrectionValue{Price: &newPrice}
				value.Evidence = []SupplyChainSemanticEvidence{modelTimeEvidence}
			}},
			{name: "text field with price value", mutate: func(value *SupplyChainCorrectionInput) {
				value.Field = SupplyChainCorrectionFieldTitle
				value.Evidence = []SupplyChainSemanticEvidence{func() SupplyChainSemanticEvidence { item := modelPriceEvidence; item.Field = "title"; return item }()}
			}},
			{name: "missing evidence", mutate: func(value *SupplyChainCorrectionInput) { value.Evidence = nil }},
			{name: "evidence wrong field", mutate: func(value *SupplyChainCorrectionInput) {
				value.Evidence = []SupplyChainSemanticEvidence{wrongFieldEvidence}
			}},
			{name: "model evidence source type mismatch", mutate: func(value *SupplyChainCorrectionInput) { value.Evidence = []SupplyChainSemanticEvidence{manualOnModel} }},
			{name: "model evidence quote absent", mutate: func(value *SupplyChainCorrectionInput) {
				item := modelPriceEvidence
				item.Quote = "预算九千元"
				value.Evidence = []SupplyChainSemanticEvidence{item}
			}},
			{name: "model evidence source tenant mismatch", mutate: func(value *SupplyChainCorrectionInput) {
				value.Sources = []SupplyChainSemanticMessage{otherTenantSource}
			}},
			{name: "model evidence missing source", mutate: func(value *SupplyChainCorrectionInput) { value.Sources = nil }},
			{name: "model missing task id", mutate: func(value *SupplyChainCorrectionInput) { value.ExtractionTaskID = "" }},
			{name: "model missing model version", mutate: func(value *SupplyChainCorrectionInput) { value.ModelVersion = "" }},
			{name: "model with manual source", mutate: func(value *SupplyChainCorrectionInput) { value.ManualSource = "operator-1" }},
			{name: "manual missing manual source", mutate: func(value *SupplyChainCorrectionInput) {
				value.SourceType = SupplyChainSemanticEvidenceManual
				value.ExtractionTaskID = ""
				value.ModelVersion = ""
				value.Evidence = []SupplyChainSemanticEvidence{{SourceType: SupplyChainSemanticEvidenceManual, Field: "price", Quote: "人工", ManualRecordID: "manual-1"}}
			}},
			{name: "invalid locked field", mutate: func(value *SupplyChainCorrectionInput) { value.LockedFields = []string{"unknown_field"} }},
			{name: "duplicate locked field", mutate: func(value *SupplyChainCorrectionInput) { value.LockedFields = []string{"price", " price "} }},
			{name: "unknown source type", mutate: func(value *SupplyChainCorrectionInput) { value.SourceType = "inferred" }},
		}
		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				input := baseInput
				test.mutate(&input)
				if _, err := EvaluateSupplyChainCorrection(input); !errors.Is(err, ErrInvalidSupplyChainSemanticInput) {
					t.Fatalf("非法更正输入应稳定拒绝，实际错误为 %v", err)
				}
			})
		}
	})
}

func TestResolveSupplyChainAssociationDoesNotMergeSameTitle(t *testing.T) {
	existing := []SupplyChainExistingSemanticItem{
		{ItemID: "item-1", TenantID: 9, CustomerID: "customer-a", Role: SupplyChainSemanticRoleBuyer, SourceAccountID: "account-a", Title: "英语家教", CurrentRevision: 2, Status: SupplyChainSemanticStatusActive},
		{ItemID: "item-2", TenantID: 9, CustomerID: "customer-b", Role: SupplyChainSemanticRoleBuyer, SourceAccountID: "account-a", Title: "英语家教", CurrentRevision: 1, Status: SupplyChainSemanticStatusActive},
	}
	base := SupplyChainAssociationInput{
		TenantID:         9,
		CustomerID:       "customer-a",
		Role:             SupplyChainSemanticRoleBuyer,
		SourceAccountID:  "account-a",
		Title:            "英语家教",
		ExistingItems:    existing,
		ExpectedRevision: 2,
	}

	t.Run("same title creates independent item", func(t *testing.T) {
		input := base
		input.Intent = SupplyChainAssociationCreateNew
		input.ExpectedRevision = 0
		got, err := ResolveSupplyChainAssociation(input)
		if err != nil {
			t.Fatalf("新建同名需求应成功，实际错误：%v", err)
		}
		if got.Action != SupplyChainAssociationActionCreateIndependent || !got.NewIndependentItem || got.LinkedItemID != "" ||
			got.PreservesLinkedItem || got.RequiresReview || got.VerifiedCustomer || got.VerifiedRevision {
			t.Fatalf("同名不同需求不得合并，实际为 %+v", got)
		}
	})

	t.Run("correction without verified link reviews instead of merging by title", func(t *testing.T) {
		input := base
		input.Intent = SupplyChainAssociationCorrectItem
		input.ExpectedRevision = 0
		got, err := ResolveSupplyChainAssociation(input)
		if err != nil {
			t.Fatalf("缺少明确关联的更正应进入复核，实际错误：%v", err)
		}
		if got.Action != SupplyChainAssociationActionReviewRequired || got.NewIndependentItem ||
			got.LinkedItemID != "" || !got.RequiresReview || got.VerifiedCustomer || got.VerifiedRole || got.VerifiedSource || got.VerifiedRevision {
			t.Fatalf("更正缺少显式关联时不得按标题合并，实际为 %+v", got)
		}
	})

	t.Run("linked add without verified link still creates independent item under review", func(t *testing.T) {
		input := base
		input.Intent = SupplyChainAssociationAddLinkedItem
		input.ExpectedRevision = 0
		got, err := ResolveSupplyChainAssociation(input)
		if err != nil {
			t.Fatalf("关联不确定的延续新增应可复核，实际错误：%v", err)
		}
		if got.Action != SupplyChainAssociationActionReviewRequired || !got.NewIndependentItem ||
			!got.RequiresReview || got.LinkedItemID != "" || got.PreservesLinkedItem {
			t.Fatalf("延续新增不得按同名标题自动关联，实际为 %+v", got)
		}
	})

	t.Run("verified correction link", func(t *testing.T) {
		input := base
		input.Intent = SupplyChainAssociationCorrectItem
		input.LinkedItemID = "item-1"
		input.ExpectedRevision = 2
		got, err := ResolveSupplyChainAssociation(input)
		if err != nil {
			t.Fatalf("核验通过的更正关联应成功，实际错误：%v", err)
		}
		if got.Action != SupplyChainAssociationActionCorrectItem || got.LinkedItemID != "item-1" ||
			got.NewIndependentItem || !got.PreservesLinkedItem || got.RequiresReview ||
			!got.VerifiedCustomer || !got.VerifiedRole || !got.VerifiedSource || !got.VerifiedRevision {
			t.Fatalf("核验通过的更正关联结果错误：%+v", got)
		}
	})

	t.Run("verified linked independent item", func(t *testing.T) {
		input := base
		input.Intent = SupplyChainAssociationAddLinkedItem
		input.LinkedItemID = "item-1"
		input.ExpectedRevision = 2
		got, err := ResolveSupplyChainAssociation(input)
		if err != nil {
			t.Fatalf("核验通过的延续新增应成功，实际错误：%v", err)
		}
		if got.Action != SupplyChainAssociationActionCreateLinkedItem || got.LinkedItemID != "item-1" ||
			!got.NewIndependentItem || !got.PreservesLinkedItem || got.RequiresReview ||
			!got.VerifiedCustomer || !got.VerifiedRole || !got.VerifiedSource || !got.VerifiedRevision {
			t.Fatalf("延续新增必须保留原条目并创建独立新条目，实际为 %+v", got)
		}
	})

	t.Run("unverified associations rejected", func(t *testing.T) {
		tests := []struct {
			name   string
			mutate func(*SupplyChainAssociationInput)
		}{
			{name: "missing linked id", mutate: func(value *SupplyChainAssociationInput) {
				value.Intent = SupplyChainAssociationCorrectItem
				value.LinkedItemID = "item-missing"
			}},
			{name: "wrong tenant", mutate: func(value *SupplyChainAssociationInput) {
				value.Intent = SupplyChainAssociationCorrectItem
				value.LinkedItemID = "item-1"
				value.TenantID = 10
			}},
			{name: "wrong customer", mutate: func(value *SupplyChainAssociationInput) {
				value.Intent = SupplyChainAssociationCorrectItem
				value.LinkedItemID = "item-1"
				value.CustomerID = "customer-b"
			}},
			{name: "wrong role", mutate: func(value *SupplyChainAssociationInput) {
				value.Intent = SupplyChainAssociationCorrectItem
				value.LinkedItemID = "item-1"
				value.Role = SupplyChainSemanticRoleSeller
			}},
			{name: "wrong source account", mutate: func(value *SupplyChainAssociationInput) {
				value.Intent = SupplyChainAssociationCorrectItem
				value.LinkedItemID = "item-1"
				value.SourceAccountID = "account-b"
			}},
			{name: "wrong revision", mutate: func(value *SupplyChainAssociationInput) {
				value.Intent = SupplyChainAssociationCorrectItem
				value.LinkedItemID = "item-1"
				value.ExpectedRevision = 1
			}},
			{name: "zero expected revision", mutate: func(value *SupplyChainAssociationInput) {
				value.Intent = SupplyChainAssociationCorrectItem
				value.LinkedItemID = "item-1"
				value.ExpectedRevision = 0
			}},
			{name: "link another customer same title", mutate: func(value *SupplyChainAssociationInput) {
				value.Intent = SupplyChainAssociationCorrectItem
				value.LinkedItemID = "item-2"
			}},
			{name: "create with linked id", mutate: func(value *SupplyChainAssociationInput) {
				value.Intent = SupplyChainAssociationCreateNew
				value.LinkedItemID = "item-1"
			}},
			{name: "create with expected revision", mutate: func(value *SupplyChainAssociationInput) { value.Intent = SupplyChainAssociationCreateNew }},
			{name: "invalid intent", mutate: func(value *SupplyChainAssociationInput) { value.Intent = "merge_by_title" }},
			{name: "missing title", mutate: func(value *SupplyChainAssociationInput) {
				value.Intent = SupplyChainAssociationCreateNew
				value.Title = " "
			}},
			{name: "invalid role", mutate: func(value *SupplyChainAssociationInput) {
				value.Intent = SupplyChainAssociationCreateNew
				value.Role = "both"
			}},
			{name: "zero tenant", mutate: func(value *SupplyChainAssociationInput) {
				value.Intent = SupplyChainAssociationCreateNew
				value.TenantID = 0
			}},
			{name: "duplicate existing ids", mutate: func(value *SupplyChainAssociationInput) {
				value.Intent = SupplyChainAssociationCreateNew
				value.ExistingItems = []SupplyChainExistingSemanticItem{existing[0], existing[0]}
			}},
			{name: "invalid existing role", mutate: func(value *SupplyChainAssociationInput) {
				value.Intent = SupplyChainAssociationCreateNew
				item := existing[0]
				item.Role = "both"
				value.ExistingItems = []SupplyChainExistingSemanticItem{item}
			}},
			{name: "invalid existing status", mutate: func(value *SupplyChainAssociationInput) {
				value.Intent = SupplyChainAssociationCreateNew
				item := existing[0]
				item.Status = "unknown"
				value.ExistingItems = []SupplyChainExistingSemanticItem{item}
			}},
		}
		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				input := base
				test.mutate(&input)
				if _, err := ResolveSupplyChainAssociation(input); !errors.Is(err, ErrInvalidSupplyChainSemanticInput) {
					t.Fatalf("未核验或非法关联必须稳定拒绝，实际错误为 %v", err)
				}
			})
		}
	})
}

func TestEvaluateSupplyChainStatusTransitionReactivationAndLegality(t *testing.T) {
	t.Run("review activates with valid evidence clear ownership and current intent", func(t *testing.T) {
		got, err := EvaluateSupplyChainStatusTransition(SupplyChainStatusTransitionInput{
			CurrentStatus:     SupplyChainSemanticStatusReviewRequired,
			TargetStatus:      SupplyChainSemanticStatusActive,
			Trigger:           SupplyChainStatusTriggerEvidenceSubmitted,
			CurrentRevision:   1,
			EvidenceValid:     true,
			OwnershipResolved: true,
			CurrentIntent:     true,
		})
		if err != nil {
			t.Fatalf("合法复核激活不应报错：%v", err)
		}
		if !got.Allowed || got.NextStatus != SupplyChainSemanticStatusActive || !got.RequiresRevision ||
			got.NextRevision != 2 || got.ReactivationEvent || !got.EligibleForRecommendation ||
			got.AuditAction != SupplyChainStatusAuditTransition {
			t.Fatalf("复核通过应进入 active 并产生修订，实际为 %+v", got)
		}
	})

	t.Run("review cannot activate when prerequisites missing", func(t *testing.T) {
		tests := []SupplyChainStatusTransitionInput{
			{CurrentStatus: SupplyChainSemanticStatusReviewRequired, TargetStatus: SupplyChainSemanticStatusActive, Trigger: SupplyChainStatusTriggerEvidenceSubmitted, CurrentRevision: 1, OwnershipResolved: true, CurrentIntent: true},
			{CurrentStatus: SupplyChainSemanticStatusReviewRequired, TargetStatus: SupplyChainSemanticStatusActive, Trigger: SupplyChainStatusTriggerEvidenceSubmitted, CurrentRevision: 1, EvidenceValid: true, CurrentIntent: true},
			{CurrentStatus: SupplyChainSemanticStatusReviewRequired, TargetStatus: SupplyChainSemanticStatusActive, Trigger: SupplyChainStatusTriggerEvidenceSubmitted, CurrentRevision: 1, EvidenceValid: true, OwnershipResolved: true},
		}
		for _, input := range tests {
			got, err := EvaluateSupplyChainStatusTransition(input)
			if err != nil {
				t.Fatalf("前置条件不足应返回不允许而非输入错误：%v", err)
			}
			if got.Allowed || got.NextStatus != SupplyChainSemanticStatusReviewRequired || got.EligibleForRecommendation ||
				got.ReactivationEvent || got.NextRevision != 1 || got.RequiresRevision {
				t.Fatalf("缺少证据/归属/当前意图时不得激活，实际为 %+v", got)
			}
		}
	})

	t.Run("ambiguous evidence review keeps non active and records revision", func(t *testing.T) {
		got, err := EvaluateSupplyChainStatusTransition(SupplyChainStatusTransitionInput{
			CurrentStatus:   SupplyChainSemanticStatusReviewRequired,
			TargetStatus:    SupplyChainSemanticStatusReviewRequired,
			Trigger:         SupplyChainStatusTriggerAmbiguousEvidence,
			CurrentRevision: 1,
			EvidenceValid:   true,
		})
		if err != nil {
			t.Fatalf("模糊证据进入复核不应报错：%v", err)
		}
		if !got.Allowed || got.NextStatus != SupplyChainSemanticStatusReviewRequired || !got.RequiresRevision ||
			got.NextRevision != 2 || got.ReactivationEvent || got.EligibleForRecommendation {
			t.Fatalf("模糊证据必须停留在复核且不可推荐，实际为 %+v", got)
		}
	})

	t.Run("manual pause and resume require actor and reason", func(t *testing.T) {
		paused, err := EvaluateSupplyChainStatusTransition(SupplyChainStatusTransitionInput{
			CurrentStatus:   SupplyChainSemanticStatusActive,
			TargetStatus:    SupplyChainSemanticStatusPaused,
			Trigger:         SupplyChainStatusTriggerManualPause,
			CurrentRevision: 2,
			ActorID:         7,
			Reason:          "客户要求暂停推荐",
		})
		if err != nil {
			t.Fatalf("人工暂停不应报错：%v", err)
		}
		if !paused.Allowed || paused.NextStatus != SupplyChainSemanticStatusPaused || paused.EligibleForRecommendation ||
			paused.ReactivationEvent || paused.NextRevision != 3 {
			t.Fatalf("人工暂停应进入 paused 且排除推荐，实际为 %+v", paused)
		}
		resumed, err := EvaluateSupplyChainStatusTransition(SupplyChainStatusTransitionInput{
			CurrentStatus:     SupplyChainSemanticStatusPaused,
			TargetStatus:      SupplyChainSemanticStatusActive,
			Trigger:           SupplyChainStatusTriggerManualResume,
			CurrentRevision:   3,
			ActorID:           7,
			Reason:            "客户恢复需求",
			EvidenceValid:     true,
			OwnershipResolved: true,
		})
		if err != nil {
			t.Fatalf("人工恢复不应报错：%v", err)
		}
		if !resumed.Allowed || resumed.NextStatus != SupplyChainSemanticStatusActive || !resumed.EligibleForRecommendation ||
			resumed.ReactivationEvent || resumed.NextRevision != 4 {
			t.Fatalf("人工恢复应回到 active 且非终态重激活事件，实际为 %+v", resumed)
		}
	})

	t.Run("resolved and withdrawal observed separate from active", func(t *testing.T) {
		fulfilled, err := EvaluateSupplyChainStatusTransition(SupplyChainStatusTransitionInput{
			CurrentStatus:   SupplyChainSemanticStatusActive,
			TargetStatus:    SupplyChainSemanticStatusFulfilled,
			Trigger:         SupplyChainStatusTriggerResolvedObserved,
			CurrentRevision: 2,
			EvidenceValid:   true,
		})
		if err != nil {
			t.Fatalf("已解决迁移不应报错：%v", err)
		}
		if !fulfilled.Allowed || fulfilled.NextStatus != SupplyChainSemanticStatusFulfilled ||
			fulfilled.EligibleForRecommendation || fulfilled.ReactivationEvent || fulfilled.NextRevision != 3 {
			t.Fatalf("已解决必须排除推荐并保留历史，实际为 %+v", fulfilled)
		}
		withdrawn, err := EvaluateSupplyChainStatusTransition(SupplyChainStatusTransitionInput{
			CurrentStatus:   SupplyChainSemanticStatusActive,
			TargetStatus:    SupplyChainSemanticStatusWithdrawn,
			Trigger:         SupplyChainStatusTriggerWithdrawalObserved,
			CurrentRevision: 2,
			EvidenceValid:   true,
		})
		if err != nil {
			t.Fatalf("撤回迁移不应报错：%v", err)
		}
		if !withdrawn.Allowed || withdrawn.NextStatus != SupplyChainSemanticStatusWithdrawn ||
			withdrawn.EligibleForRecommendation || withdrawn.ReactivationEvent || withdrawn.NextRevision != 3 {
			t.Fatalf("否定撤回必须与有效条目分离，实际为 %+v", withdrawn)
		}
	})

	t.Run("terminal states require explicit new intent or manual restore", func(t *testing.T) {
		automatic, err := EvaluateSupplyChainStatusTransition(SupplyChainStatusTransitionInput{
			CurrentStatus:     SupplyChainSemanticStatusFulfilled,
			TargetStatus:      SupplyChainSemanticStatusActive,
			Trigger:           SupplyChainStatusTriggerEvidenceSubmitted,
			CurrentRevision:   4,
			EvidenceValid:     true,
			OwnershipResolved: true,
			CurrentIntent:     true,
		})
		if err != nil {
			t.Fatalf("终态自动恢复应返回不允许而非输入错误：%v", err)
		}
		if automatic.Allowed || automatic.NextStatus != SupplyChainSemanticStatusFulfilled ||
			automatic.ReactivationEvent || automatic.EligibleForRecommendation || automatic.NextRevision != 4 {
			t.Fatalf("fulfilled 不得被普通新证据自动恢复，实际为 %+v", automatic)
		}
		explicit, err := EvaluateSupplyChainStatusTransition(SupplyChainStatusTransitionInput{
			CurrentStatus:     SupplyChainSemanticStatusWithdrawn,
			TargetStatus:      SupplyChainSemanticStatusActive,
			Trigger:           SupplyChainStatusTriggerExplicitNewIntent,
			CurrentRevision:   4,
			EvidenceValid:     true,
			OwnershipResolved: true,
			CurrentIntent:     true,
		})
		if err != nil {
			t.Fatalf("明确新意图恢复不应报错：%v", err)
		}
		if !explicit.Allowed || explicit.NextStatus != SupplyChainSemanticStatusActive || !explicit.ReactivationEvent ||
			!explicit.RequiresRevision || explicit.NextRevision != 5 || !explicit.EligibleForRecommendation ||
			explicit.AuditAction != SupplyChainStatusAuditReactivation {
			t.Fatalf("终态明确新意图必须留下修订与独立重激活事件，实际为 %+v", explicit)
		}
		manual, err := EvaluateSupplyChainStatusTransition(SupplyChainStatusTransitionInput{
			CurrentStatus:     SupplyChainSemanticStatusExpired,
			TargetStatus:      SupplyChainSemanticStatusActive,
			Trigger:           SupplyChainStatusTriggerManualRestore,
			CurrentRevision:   5,
			ActorID:           9,
			Reason:            "人工复核有效期后恢复",
			EvidenceValid:     true,
			OwnershipResolved: true,
		})
		if err != nil {
			t.Fatalf("人工恢复终态不应报错：%v", err)
		}
		if !manual.Allowed || !manual.ReactivationEvent || manual.NextStatus != SupplyChainSemanticStatusActive ||
			manual.NextRevision != 6 || !manual.EligibleForRecommendation {
			t.Fatalf("人工恢复终态必须产生重激活事件，实际为 %+v", manual)
		}
		archivedAutomatic, err := EvaluateSupplyChainStatusTransition(SupplyChainStatusTransitionInput{
			CurrentStatus:     SupplyChainSemanticStatusArchived,
			TargetStatus:      SupplyChainSemanticStatusActive,
			Trigger:           SupplyChainStatusTriggerExplicitNewIntent,
			CurrentRevision:   6,
			EvidenceValid:     true,
			OwnershipResolved: true,
			CurrentIntent:     true,
		})
		if err != nil {
			t.Fatalf("归档自动恢复应返回不允许：%v", err)
		}
		if archivedAutomatic.Allowed || archivedAutomatic.NextStatus != SupplyChainSemanticStatusArchived {
			t.Fatalf("归档不得被自动新意图直接恢复，实际为 %+v", archivedAutomatic)
		}
		archivedManual, err := EvaluateSupplyChainStatusTransition(SupplyChainStatusTransitionInput{
			CurrentStatus:     SupplyChainSemanticStatusArchived,
			TargetStatus:      SupplyChainSemanticStatusActive,
			Trigger:           SupplyChainStatusTriggerManualRestore,
			CurrentRevision:   6,
			ActorID:           9,
			Reason:            "人工复核归档条目",
			EvidenceValid:     true,
			OwnershipResolved: true,
		})
		if err != nil {
			t.Fatalf("归档人工恢复不应报错：%v", err)
		}
		if !archivedManual.Allowed || !archivedManual.ReactivationEvent || archivedManual.NextStatus != SupplyChainSemanticStatusActive {
			t.Fatalf("归档人工恢复应产生重激活事件，实际为 %+v", archivedManual)
		}
	})

	t.Run("illegal transitions rejected", func(t *testing.T) {
		tests := []SupplyChainStatusTransitionInput{
			{CurrentStatus: SupplyChainSemanticStatusReviewRequired, TargetStatus: SupplyChainSemanticStatusActive, Trigger: SupplyChainStatusTriggerExpiryObserved, CurrentRevision: 1},
			{CurrentStatus: SupplyChainSemanticStatusPaused, TargetStatus: SupplyChainSemanticStatusActive, Trigger: SupplyChainStatusTriggerEvidenceSubmitted, CurrentRevision: 1, EvidenceValid: true, OwnershipResolved: true, CurrentIntent: true},
			{CurrentStatus: SupplyChainSemanticStatusFulfilled, TargetStatus: SupplyChainSemanticStatusWithdrawn, Trigger: SupplyChainStatusTriggerWithdrawalObserved, CurrentRevision: 1, EvidenceValid: true},
			{CurrentStatus: SupplyChainSemanticStatusArchived, TargetStatus: SupplyChainSemanticStatusPaused, Trigger: SupplyChainStatusTriggerManualPause, CurrentRevision: 1, ActorID: 1, Reason: "暂停归档"},
			{CurrentStatus: SupplyChainSemanticStatusActive, TargetStatus: SupplyChainSemanticStatusFulfilled, Trigger: SupplyChainStatusTriggerResolvedObserved, CurrentRevision: 1},
			{CurrentStatus: SupplyChainSemanticStatusPaused, TargetStatus: SupplyChainSemanticStatusActive, Trigger: SupplyChainStatusTriggerExplicitNewIntent, CurrentRevision: 1, EvidenceValid: true, OwnershipResolved: true, CurrentIntent: true},
		}
		for _, input := range tests {
			got, err := EvaluateSupplyChainStatusTransition(input)
			if err != nil {
				t.Fatalf("非法状态迁移应返回不允许结果：%+v，错误 %v", input, err)
			}
			if got.Allowed || got.NextStatus != input.CurrentStatus || got.NextRevision != input.CurrentRevision ||
				got.EligibleForRecommendation || got.ReactivationEvent || got.RequiresRevision {
				t.Fatalf("非法状态迁移不得生效：输入 %+v，实际 %+v", input, got)
			}
		}
	})

	t.Run("invalid transition input rejected", func(t *testing.T) {
		tests := []SupplyChainStatusTransitionInput{
			{CurrentStatus: "unknown", TargetStatus: SupplyChainSemanticStatusActive, Trigger: SupplyChainStatusTriggerEvidenceSubmitted, CurrentRevision: 1},
			{CurrentStatus: SupplyChainSemanticStatusReviewRequired, TargetStatus: "unknown", Trigger: SupplyChainStatusTriggerEvidenceSubmitted, CurrentRevision: 1},
			{CurrentStatus: SupplyChainSemanticStatusReviewRequired, TargetStatus: SupplyChainSemanticStatusActive, Trigger: "unknown", CurrentRevision: 1},
			{CurrentStatus: SupplyChainSemanticStatusReviewRequired, TargetStatus: SupplyChainSemanticStatusActive, Trigger: SupplyChainStatusTriggerEvidenceSubmitted, CurrentRevision: 0},
			{CurrentStatus: SupplyChainSemanticStatusActive, TargetStatus: SupplyChainSemanticStatusPaused, Trigger: SupplyChainStatusTriggerManualPause, CurrentRevision: 1, Reason: "缺少操作者"},
			{CurrentStatus: SupplyChainSemanticStatusActive, TargetStatus: SupplyChainSemanticStatusPaused, Trigger: SupplyChainStatusTriggerManualPause, CurrentRevision: 1, ActorID: 2},
			{CurrentStatus: SupplyChainSemanticStatusActive, TargetStatus: SupplyChainSemanticStatusPaused, Trigger: SupplyChainStatusTriggerManualPause, CurrentRevision: 1, ActorID: 2, Reason: " "},
			{CurrentStatus: SupplyChainSemanticStatusActive, TargetStatus: SupplyChainSemanticStatusPaused, Trigger: SupplyChainStatusTriggerManualPause, CurrentRevision: 1, ActorID: 2, Reason: "非法\x00原因"},
			{CurrentStatus: SupplyChainSemanticStatusReviewRequired, TargetStatus: SupplyChainSemanticStatusActive, Trigger: SupplyChainStatusTriggerEvidenceSubmitted, CurrentRevision: ^uint(0), EvidenceValid: true, OwnershipResolved: true, CurrentIntent: true},
		}
		for _, input := range tests {
			if _, err := EvaluateSupplyChainStatusTransition(input); !errors.Is(err, ErrInvalidSupplyChainSemanticInput) {
				t.Fatalf("非法状态迁移输入应稳定拒绝：%+v，实际错误 %v", input, err)
			}
		}
	})
}

func TestNormalizeSupplyChainLocationRemoteMapsRoleEquivalentDeliveryModes(t *testing.T) {
	seller, err := NormalizeSupplyChainLocationRemote(SupplyChainSemanticRoleSeller, map[string]string{"location": "上海", "delivery_mode": "onsite_required"})
	if err != nil || seller["delivery_mode"] != SupplyChainMatchDeliveryOnsiteOnly {
		t.Fatalf("卖方 onsite_required 应规范为 onsite_only: %+v err=%v", seller, err)
	}
	buyer, err := NormalizeSupplyChainLocationRemote(SupplyChainSemanticRoleBuyer, map[string]string{"location": "上海", "delivery_mode": "onsite_only"})
	if err != nil || buyer["delivery_mode"] != SupplyChainMatchDeliveryOnsiteRequired {
		t.Fatalf("买方 onsite_only 应规范为 onsite_required: %+v err=%v", buyer, err)
	}
}

func TestNormalizeSupplyChainPriceMapsEveryTimeToSession(t *testing.T) {
	fact, err := NormalizeSupplyChainPrice(SupplyChainPriceDraft{
		Kind: SupplyChainPriceKindQuote, Currency: "CNY", Amount: "280", Unit: "次",
		BillingPeriod: SupplyChainBillingPeriodOneTime, TaxIncluded: SupplyChainPriceTaxUnknown, RawExpression: "每次280元",
	})
	if err != nil {
		t.Fatalf("normalize price failed: %v", err)
	}
	if fact.BillingPeriod != SupplyChainBillingPeriodSession {
		t.Fatalf("每次 price must normalize to session billing period, got %q", fact.BillingPeriod)
	}
}
