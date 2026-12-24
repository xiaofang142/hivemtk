package service

import (
	"testing"
	"time"

	"hivemtk-user/internal/model"
)

func TestNormalizeSupplyChainBuyerDraft(t *testing.T) {
	source := syntheticSupplyChainMessageHub()
	input := SupplyChainBuyerDraftInput{
		Role: model.SupplyChainRoleBuyer,
		SupplyChainDraftFields: SupplyChainDraftFields{
			Title:              " 上海美业投流 ",
			ProductServiceType: "广告投放",
			Description:        "预算八千元",
			Specifications:     []SupplyChainSpecificationDraft{{Name: "平台", Value: "抖音"}},
			Price:              "预算8000元/项目",
			TimeWindow:         "2027年3月",
			Evidence: []SupplyChainFieldEvidenceDraft{
				{Field: "title", Quote: "上海美业投流"},
				{Field: "product_service_type", Quote: "投流"},
				{Field: "description", Quote: "预算八千元"},
				{Field: "specifications.平台", Quote: "抖音"},
				{Field: "price", Quote: "预算8000元/项目"},
				{Field: "time_window", Quote: "2027年3月"},
			},
		},
	}

	got, err := NormalizeSupplyChainBuyerDraft(input, source)
	if err != nil {
		t.Fatalf("有效买方草稿应通过校验，实际错误：%v", err)
	}
	if got.Role != model.SupplyChainRoleBuyer || got.Status != "review_required" || got.SystemMessageID != uint64(source.ID) {
		t.Fatalf("买方草稿的角色、复核状态或来源消息错误：%+v", got)
	}
	if got.Title != "上海美业投流" || got.ProductServiceType != "广告投放" || len(got.Evidence) != 6 {
		t.Fatalf("买方字段未按预期规范化：%+v", got)
	}
	if got.Status == model.SupplyChainStatusActive {
		t.Fatalf("新提取条目不得默认为 active：%+v", got)
	}
}

func TestNormalizeSupplyChainSellerDraft(t *testing.T) {
	source := syntheticSupplyChainMessageHub()
	input := SupplyChainSellerDraftInput{
		Role: model.SupplyChainRoleSeller,
		SupplyChainDraftFields: SupplyChainDraftFields{
			Title:              "英语家教",
			ProductServiceType: "线上教学",
			Description:        "提供初中英语辅导",
			Evidence: []SupplyChainFieldEvidenceDraft{
				{Field: "title", Quote: "英语家教"},
				{Field: "product_service_type", Quote: "线上教学"},
				{Field: "description", Quote: "提供初中英语辅导"},
			},
		},
	}

	got, err := NormalizeSupplyChainSellerDraft(input, source)
	if err != nil {
		t.Fatalf("有效卖方草稿应通过校验，实际错误：%v", err)
	}
	if got.Role != model.SupplyChainRoleSeller || got.Status != "review_required" || got.SystemMessageID != uint64(source.ID) {
		t.Fatalf("卖方草稿的角色、复核状态或来源消息错误：%+v", got)
	}
}

func TestNormalizeSupplyChainDraftWithContextPreservesHistoricalEvidenceSource(t *testing.T) {
	trigger := syntheticSupplyChainMessageHub()
	trigger.ID = 41
	trigger.Content = "需要广告投放，预算八千元，2027年3月"
	historical := trigger
	historical.ID = 42
	historical.Content = "上海美业投流"
	input := SupplyChainDraftFields{
		Title:              "上海美业投流",
		ProductServiceType: "广告投放",
		Description:        "需要广告投放",
		Price:              "预算八千元",
		TimeWindow:         "2027年3月",
		Evidence: []SupplyChainFieldEvidenceDraft{
			{Field: "title", Quote: historical.Content, MessageRef: "hub:42"},
			{Field: "product_service_type", Quote: "广告投放", MessageRef: "hub:41"},
			{Field: "description", Quote: "需要广告投放", MessageRef: "hub:41"},
			{Field: "price", Quote: "预算八千元", MessageRef: "hub:41"},
			{Field: "time_window", Quote: "2027年3月", MessageRef: "hub:41"},
		},
	}
	contextMessages := []model.MessageHub{historical, trigger}
	got, err := NormalizeSupplyChainBuyerDraftWithContext(
		SupplyChainBuyerDraftInput{Role: model.SupplyChainRoleBuyer, SupplyChainDraftFields: input},
		trigger,
		contextMessages,
	)
	if err != nil {
		t.Fatalf("冻结上下文中的历史证据应通过归一化: %v", err)
	}
	if len(got.Evidence) != len(input.Evidence) || got.Evidence[0].SystemMessageID != uint64(historical.ID) || got.Evidence[0].MessageRef != "hub:42" {
		t.Fatalf("历史证据来源必须保持原消息归属: %+v", got.Evidence)
	}

	invalidCases := []struct {
		name  string
		ref   string
		quote string
	}{
		{name: "unknown message reference", ref: "hub:999", quote: historical.Content},
		{name: "quote from another message", ref: "hub:42", quote: "预算八千元"},
	}
	for _, invalidCase := range invalidCases {
		t.Run(invalidCase.name, func(t *testing.T) {
			invalidInput := input
			invalidInput.Evidence = append([]SupplyChainFieldEvidenceDraft(nil), input.Evidence...)
			invalidInput.Evidence[0].MessageRef = invalidCase.ref
			invalidInput.Evidence[0].Quote = invalidCase.quote
			if _, err := NormalizeSupplyChainBuyerDraftWithContext(
				SupplyChainBuyerDraftInput{Role: model.SupplyChainRoleBuyer, SupplyChainDraftFields: invalidInput},
				trigger,
				contextMessages,
			); err == nil {
				t.Fatalf("无效历史证据必须被拒绝: ref=%s quote=%s", invalidCase.ref, invalidCase.quote)
			}
		})
	}
}

func TestNormalizeSupplyChainDraftPreservesLiteralEvidenceWhitespace(t *testing.T) {
	source := syntheticSupplyChainMessageHub()
	source.Content = "采购  五十 件金属部件，提供金属部件，材质  不锈钢"
	input := SupplyChainDraftFields{
		Title:              "金属部件采购",
		ProductServiceType: "金属部件",
		Description:        "采购五十件金属部件",
		Specifications:     []SupplyChainSpecificationDraft{{Name: "材质", Value: "不锈钢"}},
		Evidence: []SupplyChainFieldEvidenceDraft{
			{Field: "title", Quote: "采购  五十 件金属部件"},
			{Field: "product_service_type", Quote: "提供金属部件"},
			{Field: "description", Quote: "采购  五十 件金属部件"},
			{Field: "specifications.材质", Quote: "材质  不锈钢"},
		},
	}

	got, err := normalizeSupplyChainDraft(model.SupplyChainRoleBuyer, input, source)
	if err != nil {
		t.Fatalf("保留来源原话的空白格式时应允许草稿规范化，实际错误：%v", err)
	}
	if got.Evidence[0].Quote != input.Evidence[0].Quote || got.Evidence[3].Quote != input.Evidence[3].Quote {
		t.Fatalf("字段证据必须保留来源中的字面原话，got=%+v", got.Evidence)
	}
}

func TestNormalizeSupplyChainDraftNormalizesStructuredFacts(t *testing.T) {
	source := syntheticSupplyChainMessageHub()
	occurredAt := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	source.OccurredAt = &occurredAt
	source.SentAt = occurredAt
	source.Content = "上海美业投流 广告投放 预算人民币8000元/项目 2027年3月 抖音"
	input := SupplyChainDraftFields{
		Title: "上海美业投流", ProductServiceType: "广告投放", Description: "上海美业投流",
		Price: "预算人民币8000元/项目",
		PriceFact: &SupplyChainPriceFact{
			Kind: SupplyChainPriceKindBudget, Currency: "CNY", Amount: "8000", Unit: "元",
			BillingPeriod: SupplyChainBillingPeriodProject, TaxIncluded: SupplyChainPriceTaxIncluded,
			RawExpression: "预算人民币8000元/项目",
		},
		TimeWindow:       "2027年3月",
		QuantityDelivery: map[string]string{"min_quantity": "2", "max_quantity": "2"},
		LocationRemote:   map[string]string{"location": "上海", "delivery_mode": "onsite_required"},
		Constraints:      map[string]any{"preferences": []string{"抖音"}},
		Evidence: []SupplyChainFieldEvidenceDraft{
			{Field: "title", Quote: "上海美业投流"},
			{Field: "product_service_type", Quote: "广告投放"},
			{Field: "description", Quote: "上海美业投流"},
			{Field: "price", Quote: "预算人民币8000元/项目"},
			{Field: "time_window", Quote: "2027年3月"},
		},
	}
	got, err := normalizeSupplyChainDraft(model.SupplyChainRoleBuyer, input, source)
	if err != nil {
		t.Fatalf("结构化草稿应通过校验: %v", err)
	}
	if got.PriceFact == nil || got.PriceFact.Kind != SupplyChainPriceKindBudget || got.PriceFact.Currency != "CNY" || got.PriceFact.Amount != "8000" {
		t.Fatalf("价格事实未保留: %+v", got.PriceFact)
	}
	if got.TimeWindowFact == nil || got.TimeWindowFact.Granularity != SupplyChainTimeGranularityMonth ||
		!got.TimeWindowFact.Earliest.Equal(time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)) ||
		!got.TimeWindowFact.Latest.Equal(time.Date(2027, 4, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("时间事实未按消息时间归一化: %+v", got.TimeWindowFact)
	}
	if got.QuantityDelivery["min_quantity"] != "2" || got.LocationRemote["location"] != "上海" ||
		len(got.Constraints) != 1 {
		t.Fatalf("数量地点约束未保留: %+v %+v %+v", got.QuantityDelivery, got.LocationRemote, got.Constraints)
	}
}

func TestNormalizeSupplyChainDraftRejectsInvalidStructuredFacts(t *testing.T) {
	source := syntheticSupplyChainMessageHub()
	base := SupplyChainDraftFields{
		Title: "合成服务", ProductServiceType: "咨询", Description: "提供项目咨询",
		Price: "预算8000元/项目", TimeWindow: "2027年3月",
		Evidence: []SupplyChainFieldEvidenceDraft{
			{Field: "title", Quote: "合成服务"},
			{Field: "product_service_type", Quote: "咨询"},
			{Field: "description", Quote: "提供项目咨询"},
			{Field: "price", Quote: "预算8000元/项目"},
			{Field: "time_window", Quote: "2027年3月"},
		},
	}
	invalid := []SupplyChainDraftFields{
		func() SupplyChainDraftFields {
			value := base
			value.PriceFact = &SupplyChainPriceFact{Kind: SupplyChainPriceKindBudget, Currency: "CNY", Amount: "abc", Unit: "元", BillingPeriod: SupplyChainBillingPeriodProject, TaxIncluded: SupplyChainPriceTaxIncluded, RawExpression: "面议"}
			return value
		}(),
		func() SupplyChainDraftFields {
			value := base
			value.Price = ""
			value.Evidence = append([]SupplyChainFieldEvidenceDraft(nil), base.Evidence[:3]...)
			value.LocationRemote = map[string]string{"location": "上海", "delivery_mode": "onsite_only"}
			return value
		}(),
		func() SupplyChainDraftFields {
			value := base
			value.QuantityDelivery = map[string]string{"min_quantity": "5", "max_quantity": "2"}
			return value
		}(),
		func() SupplyChainDraftFields {
			value := base
			value.Constraints = map[string]any{"unknown_field": true}
			return value
		}(),
	}
	for index, fields := range invalid {
		if _, err := normalizeSupplyChainDraft(model.SupplyChainRoleBuyer, fields, source); err == nil {
			t.Fatalf("非法结构化字段 %d 应拒绝", index)
		}
	}
}

func TestNormalizeSupplyChainDraftRejectsInvalidInput(t *testing.T) {
	validFields := SupplyChainDraftFields{
		Title:              "合成服务",
		ProductServiceType: "咨询",
		Description:        "提供项目咨询",
		Evidence: []SupplyChainFieldEvidenceDraft{
			{Field: "title", Quote: "合成服务"},
			{Field: "product_service_type", Quote: "咨询"},
			{Field: "description", Quote: "提供项目咨询"},
		},
	}
	tests := []struct {
		name   string
		fields SupplyChainDraftFields
		role   string
		source model.MessageHub
	}{
		{name: "invalid buyer role", fields: validFields, role: "unknown", source: syntheticSupplyChainMessageHub()},
		{name: "invalid role", fields: validFields, role: "unknown", source: syntheticSupplyChainMessageHub()},
		{name: "missing title", fields: func() SupplyChainDraftFields { value := validFields; value.Title = " "; return value }(), role: model.SupplyChainRoleBuyer, source: syntheticSupplyChainMessageHub()},
		{name: "missing product service type", fields: func() SupplyChainDraftFields { value := validFields; value.ProductServiceType = ""; return value }(), role: model.SupplyChainRoleBuyer, source: syntheticSupplyChainMessageHub()},
		{name: "empty material facts", fields: SupplyChainDraftFields{Title: "资源", ProductServiceType: "服务", Evidence: []SupplyChainFieldEvidenceDraft{{Field: "title", Quote: "资源"}, {Field: "product_service_type", Quote: "服务"}}}, role: model.SupplyChainRoleBuyer, source: syntheticSupplyChainMessageHub()},
		{name: "missing field evidence", fields: func() SupplyChainDraftFields { value := validFields; value.Evidence = value.Evidence[:2]; return value }(), role: model.SupplyChainRoleBuyer, source: syntheticSupplyChainMessageHub()},
		{name: "empty evidence quote", fields: func() SupplyChainDraftFields { value := validFields; value.Evidence[0].Quote = " "; return value }(), role: model.SupplyChainRoleBuyer, source: syntheticSupplyChainMessageHub()},
		{name: "quote absent from source", fields: func() SupplyChainDraftFields {
			value := validFields
			value.Evidence[2].Quote = "不存在的原话"
			return value
		}(), role: model.SupplyChainRoleBuyer, source: syntheticSupplyChainMessageHub()},
		{name: "zero message id", fields: validFields, role: model.SupplyChainRoleBuyer, source: model.MessageHub{TenantID: 9, GroupCode: "wechat", AccountID: "synthetic-account", ConversationID: "synthetic-conversation", SenderID: "synthetic-sender", Direction: "inbound", Content: "合成服务 咨询 提供项目咨询"}},
		{name: "outbound message", fields: validFields, role: model.SupplyChainRoleBuyer, source: func() model.MessageHub {
			value := syntheticSupplyChainMessageHub()
			value.Direction = "outbound"
			return value
		}()},
		{name: "missing source identity", fields: validFields, role: model.SupplyChainRoleBuyer, source: func() model.MessageHub { value := syntheticSupplyChainMessageHub(); value.AccountID = ""; return value }()},
		{name: "malformed specification", fields: func() SupplyChainDraftFields {
			value := validFields
			value.Specifications = []SupplyChainSpecificationDraft{{Name: "尺寸", Value: " "}}
			value.Evidence = append(value.Evidence, SupplyChainFieldEvidenceDraft{Field: "specifications.尺寸", Quote: "尺寸"})
			return value
		}(), role: model.SupplyChainRoleBuyer, source: syntheticSupplyChainMessageHub()},
		{name: "duplicate normalized specification", fields: func() SupplyChainDraftFields {
			value := validFields
			value.Specifications = []SupplyChainSpecificationDraft{{Name: " 尺寸 ", Value: "大"}, {Name: "尺寸", Value: "大"}}
			value.Evidence = append(value.Evidence, SupplyChainFieldEvidenceDraft{Field: "specifications.尺寸", Quote: "尺寸"})
			return value
		}(), role: model.SupplyChainRoleBuyer, source: syntheticSupplyChainMessageHub()},
		{name: "duplicate normalized evidence field", fields: func() SupplyChainDraftFields {
			value := validFields
			value.Evidence = append(value.Evidence, SupplyChainFieldEvidenceDraft{Field: " TITLE ", Quote: "合成服务"})
			return value
		}(), role: model.SupplyChainRoleBuyer, source: syntheticSupplyChainMessageHub()},
		{name: "malformed title value", fields: func() SupplyChainDraftFields { value := validFields; value.Title = "名称\x00异常"; return value }(), role: model.SupplyChainRoleBuyer, source: syntheticSupplyChainMessageHub()},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := normalizeSupplyChainDraft(test.role, test.fields, test.source)
			if err == nil {
				t.Fatalf("不合法的合成草稿应被拒绝：%s", test.name)
			}
		})
	}

	if _, err := NormalizeSupplyChainBuyerDraft(SupplyChainBuyerDraftInput{Role: model.SupplyChainRoleSeller, SupplyChainDraftFields: validFields}, syntheticSupplyChainMessageHub()); err == nil {
		t.Fatal("买方入口应拒绝卖方角色")
	}
	if _, err := NormalizeSupplyChainSellerDraft(SupplyChainSellerDraftInput{Role: model.SupplyChainRoleBuyer, SupplyChainDraftFields: validFields}, syntheticSupplyChainMessageHub()); err == nil {
		t.Fatal("卖方入口应拒绝买方角色")
	}
}

func syntheticSupplyChainMessageHub() model.MessageHub {
	return model.MessageHub{
		ID:             41,
		TenantID:       9,
		GroupCode:      "wechat",
		AccountID:      "synthetic-account",
		ConversationID: "synthetic-conversation",
		SenderID:       "synthetic-sender",
		Direction:      "inbound",
		Content:        "上海美业投流 广告投放 预算八千元 抖音 预算8000元/项目 2027年3月 英语家教 线上教学 提供初中英语辅导 合成服务 咨询 提供项目咨询 尺寸 大",
	}
}
