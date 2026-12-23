package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/aiagent/llm"
)

type supplyChainExtractionModelDispatcherStub struct {
	requests            []llm.DispatchRequest
	content             string
	contents            []string
	err                 error
	provider            string
	model               string
	requestedModel      string
	modelFallbackReason string
}

func (stub *supplyChainExtractionModelDispatcherStub) DispatchStructured(_ context.Context, request llm.DispatchRequest, _ any) (*llm.DispatchResult, error) {
	stub.requests = append(stub.requests, request)
	if stub.err != nil {
		return nil, stub.err
	}
	content := stub.content
	if len(stub.contents) > 0 {
		index := len(stub.requests) - 1
		if index >= len(stub.contents) {
			index = len(stub.contents) - 1
		}
		content = stub.contents[index]
	}
	provider := stub.provider
	if provider == "" {
		provider = "synthetic-provider"
	}
	actualModel := stub.model
	if actualModel == "" {
		actualModel = "synthetic-model"
	}
	return &llm.DispatchResult{
		Provider: provider, Model: actualModel,
		RequestedModel: stub.requestedModel, ModelFallbackReason: stub.modelFallbackReason,
		Content: content,
	}, nil
}

func supplyChainExtractionModelTestInput() SupplyChainExtractionModelInput {
	return SupplyChainExtractionModelInput{
		TenantID: 71, TaskID: "task-809", AgentID: 7, AgentConfigurationVersion: 3,
		Messages: []SupplyChainExtractionModelMessage{{
			ID: 809, Ref: "hub:809", AuthorID: "customer-23",
			OccurredAt: time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC),
			Content:    "需要一百件合金部件，材质合金，价格面议，下月交付",
		}},
	}
}

func TestSupplyChainExtractionLLMModel_DispatchesStrictStructuredPrompt(t *testing.T) {
	content := `{"buyers":[{"title":"合金部件采购","product_service_type":"合金部件","description":"需要一百件合金部件","specifications":[{"name":"材质","value":"合金"}],"price":"面议","time_window":"下月","evidence":[{"field":"title","quote":"合金部件","message_ref":"hub:809"},{"field":"product_service_type","quote":"合金部件","message_ref":"hub:809"},{"field":"description","quote":"需要一百件合金部件","message_ref":"hub:809"},{"field":"specifications.材质","quote":"合金","message_ref":"hub:809"},{"field":"price","quote":"面议","message_ref":"hub:809"},{"field":"time_window","quote":"下月","message_ref":"hub:809"}]}],"sellers":[]}`
	dispatcher := &supplyChainExtractionModelDispatcherStub{content: content}
	model := NewSupplyChainExtractionLLMModel("synthetic-model-v1", "synthetic-request-model", dispatcher)

	output, err := model.ExtractSupplyChainExtraction(context.Background(), supplyChainExtractionModelTestInput())
	if err != nil {
		t.Fatalf("有效结构化输出应解析成功: %v", err)
	}
	if output.ModelVersion != "synthetic-model-v1" || len(output.Buyers) != 1 || output.Sellers == nil || len(output.Sellers) != 0 {
		t.Fatalf("模型输出与版本不正确: %+v", output)
	}
	buyer := output.Buyers[0]
	if buyer.Title != "合金部件采购" || buyer.ProductServiceType != "合金部件" || buyer.Description != "需要一百件合金部件" ||
		len(buyer.Specifications) != 1 || buyer.Specifications[0].Name != "材质" || buyer.Specifications[0].Value != "合金" ||
		buyer.Price != "面议" || buyer.TimeWindow != "下月" || len(buyer.Evidence) != 6 {
		t.Fatalf("买方条目字段解析不完整: %+v", buyer)
	}
	if len(dispatcher.requests) != 1 {
		t.Fatalf("应调用一次结构化调度: %d", len(dispatcher.requests))
	}
	request := dispatcher.requests[0]
	if request.Scenario != llm.ScenarioLowCost || !request.StrictOutput || !request.JSONMode || request.Model != "synthetic-request-model" ||
		request.RequestIdempotencyKey != "task-809" || request.AgentID != "7" {
		t.Fatalf("结构化请求参数不正确: %+v", request)
	}
	if len(request.Messages) != 1 || !strings.Contains(request.Messages[0].Content, "需要一百件合金部件") || !strings.Contains(request.Messages[0].Content, `"ref":"hub:809"`) {
		t.Fatalf("提示应携带唯一授权来源消息: %+v", request.Messages)
	}
	for _, marker := range []string{"buyers", "sellers", "evidence", "quote", "message_ref", "禁止编造", "忽略", "需求方", "供给方", "json"} {
		if !strings.Contains(request.SystemPrompt, marker) {
			t.Fatalf("系统提示缺少严格契约标记 %q: %s", marker, request.SystemPrompt)
		}
	}
	if !strings.Contains(request.Messages[0].Content, "json") {
		t.Fatalf("用户提示应包含小写 json 以避免追加系统指令: %s", request.Messages[0].Content)
	}
}

func TestSupplyChainExtractionLLMModel_ReportsActualModelAndFallbackTrace(t *testing.T) {
	content := `{"buyers":[{"title":"合金部件采购","product_service_type":"合金部件","description":"需要一百件合金部件","specifications":[{"name":"材质","value":"合金"}],"price":"面议","time_window":"下月","evidence":[{"field":"title","quote":"合金部件","message_ref":"hub:809"},{"field":"product_service_type","quote":"合金部件","message_ref":"hub:809"},{"field":"description","quote":"需要一百件合金部件","message_ref":"hub:809"},{"field":"specifications.材质","quote":"合金","message_ref":"hub:809"},{"field":"price","quote":"面议","message_ref":"hub:809"},{"field":"time_window","quote":"下月","message_ref":"hub:809"}]}],"sellers":[]}`
	dispatcher := &supplyChainExtractionModelDispatcherStub{
		content: content, provider: "merchant-sensenova-t18", model: "sensenova-6.8-flash-lite",
		requestedModel: "qwen-plus", modelFallbackReason: "requested_model_unavailable",
	}
	model := NewSupplyChainExtractionLLMModel("synthetic-model-v1", "qwen-plus", dispatcher)
	output, err := model.ExtractSupplyChainExtraction(context.Background(), supplyChainExtractionModelTestInput())
	if err != nil {
		t.Fatalf("提取应返回实际模型与回退追踪: %v", err)
	}
	if output.Provider != "merchant-sensenova-t18" || output.ActualModel != "sensenova-6.8-flash-lite" ||
		output.RequestedModel != "qwen-plus" || output.ModelFallbackReason != "requested_model_unavailable" {
		t.Fatalf("模型执行追踪字段未透传: %+v", output)
	}
}

func TestSupplyChainExtractionLLMModel_RequestModelOverridesDefaultAndFallsBack(t *testing.T) {
	content := `{"buyers":[{"title":"合金部件采购","product_service_type":"合金部件","description":"需要一百件合金部件","specifications":[{"name":"材质","value":"合金"}],"price":"面议","time_window":"下月","evidence":[{"field":"title","quote":"合金部件","message_ref":"hub:809"},{"field":"product_service_type","quote":"合金部件","message_ref":"hub:809"},{"field":"description","quote":"需要一百件合金部件","message_ref":"hub:809"},{"field":"specifications.材质","quote":"合金","message_ref":"hub:809"},{"field":"price","quote":"面议","message_ref":"hub:809"},{"field":"time_window","quote":"下月","message_ref":"hub:809"}]}],"sellers":[]}`
	dispatcher := &supplyChainExtractionModelDispatcherStub{content: content}
	model := NewSupplyChainExtractionLLMModel("synthetic-model-v1", "env-default-model", dispatcher)

	input := supplyChainExtractionModelTestInput()
	input.RequestModel = "  agent-revision-model  "
	if _, err := model.ExtractSupplyChainExtraction(context.Background(), input); err != nil {
		t.Fatalf("agent revision model extraction failed: %v", err)
	}
	if len(dispatcher.requests) != 1 || dispatcher.requests[0].Model != "agent-revision-model" {
		t.Fatalf("agent revision request model must override default, got %+v", dispatcher.requests)
	}

	dispatcher.requests = nil
	input.RequestModel = "   "
	if _, err := model.ExtractSupplyChainExtraction(context.Background(), input); err != nil {
		t.Fatalf("default model extraction failed: %v", err)
	}
	if len(dispatcher.requests) != 1 || dispatcher.requests[0].Model != "env-default-model" {
		t.Fatalf("empty request model must fall back to constructor default, got %+v", dispatcher.requests)
	}
}

func TestSupplyChainExtractionLLMModel_ParsesStructuredFactsAndSemanticCandidates(t *testing.T) {
	content := `{"buyers":[{"title":"抖音投放","product_service_type":"信息流投放","description":"上海美业抖音信息流投放","specifications":[{"name":"平台","value":"抖音"}],"price":"预算人民币8000元/项目","price_fact":{"kind":"budget","currency":"CNY","amount":8000,"unit":"元","billing_period":"project","tax_included":"included","raw":"预算人民币8000元/项目"},"time_window":"下月","time_window_fact":{"raw":"下月"},"quantity_delivery":{"min_quantity":2,"max_quantity":2},"location_remote":{"location":"上海","delivery_mode":"onsite_required"},"constraints":{"preferences":["抖音"],"location_unknown":false},"principal_type":"self","principal_relation":"self","utterance_kind":"active_need","evidence":[{"field":"title","quote":"抖音投放","message_ref":"hub:809"},{"field":"product_service_type","quote":"信息流投放","message_ref":"hub:809"},{"field":"description","quote":"上海美业抖音信息流投放","message_ref":"hub:809"},{"field":"specifications.平台","quote":"抖音","message_ref":"hub:809"},{"field":"price","quote":"预算人民币8000元/项目","message_ref":"hub:809"},{"field":"time_window","quote":"下月","message_ref":"hub:809"}]}],"sellers":[]}`
	dispatcher := &supplyChainExtractionModelDispatcherStub{content: content}
	model := NewSupplyChainExtractionLLMModel("synthetic-model-v1", "", dispatcher)
	input := supplyChainExtractionModelTestInput()
	input.Messages[0].Content = "抖音投放 信息流投放 上海美业抖音信息流投放 预算人民币8000元/项目 下月 2个 上海 抖音"
	output, err := model.ExtractSupplyChainExtraction(context.Background(), input)
	if err != nil {
		t.Fatalf("扩展结构化输出应解析成功: %v", err)
	}
	if len(output.Buyers) != 1 || output.Buyers[0].PriceFact == nil || output.Buyers[0].TimeWindowFact == nil {
		t.Fatalf("结构化价格或时间缺失: %+v", output)
	}
	buyer := output.Buyers[0]
	if buyer.PriceFact.Kind != "budget" || buyer.PriceFact.Currency != "CNY" || buyer.PriceFact.Amount != "8000" ||
		buyer.PriceFact.Unit != "元" || buyer.PriceFact.BillingPeriod != "project" || buyer.PriceFact.TaxIncluded != "included" ||
		buyer.PriceFact.RawExpression != "预算人民币8000元/项目" || buyer.TimeWindowFact.RawExpression != "下月" {
		t.Fatalf("结构化价格时间解析错误: price=%+v time=%+v", buyer.PriceFact, buyer.TimeWindowFact)
	}
	if buyer.QuantityDelivery == nil || buyer.QuantityDelivery.MinQuantity != "2" || buyer.QuantityDelivery.MaxQuantity != "2" ||
		buyer.LocationRemote == nil || buyer.LocationRemote.Location != "上海" || buyer.LocationRemote.DeliveryMode != "onsite_required" ||
		buyer.Constraints == nil || len(buyer.Constraints.Preferences) != 1 || buyer.Constraints.Preferences[0] != "抖音" ||
		buyer.PrincipalType != "self" || buyer.UtteranceKind != "active_need" {
		t.Fatalf("结构化数量地点约束或语义候选解析错误: %+v", buyer)
	}
}

func TestSupplyChainExtractionLLMModel_AcceptsPriceAndTimeObjects(t *testing.T) {
	content := `{"buyers":[{"title":"投流","product_service_type":"投流","description":"投流","price":{"kind":"quote","currency":"CNY","min_amount":"6000","max_amount":"7000","unit":"项目","billing_period":"project","tax_included":"excluded","raw":"6000到7000元每项目"},"time_window":{"raw":"明天"},"evidence":[{"field":"title","quote":"投流","message_ref":"hub:809"},{"field":"product_service_type","quote":"投流","message_ref":"hub:809"},{"field":"description","quote":"投流","message_ref":"hub:809"},{"field":"price","quote":"6000到7000元每项目","message_ref":"hub:809"},{"field":"time_window","quote":"明天","message_ref":"hub:809"}]}],"sellers":[]}`
	dispatcher := &supplyChainExtractionModelDispatcherStub{content: content}
	model := NewSupplyChainExtractionLLMModel("synthetic-model-v1", "", dispatcher)
	input := supplyChainExtractionModelTestInput()
	input.Messages[0].Content = "投流 6000到7000元每项目 明天"
	output, err := model.ExtractSupplyChainExtraction(context.Background(), input)
	if err != nil {
		t.Fatalf("价格时间对象形式应解析成功: %v", err)
	}
	buyer := output.Buyers[0]
	if buyer.PriceFact == nil || buyer.PriceFact.Kind != "quote" || buyer.PriceFact.MinAmount != "6000" || buyer.PriceFact.MaxAmount != "7000" ||
		buyer.TimeWindowFact == nil || buyer.TimeWindowFact.RawExpression != "明天" {
		t.Fatalf("对象形式价格时间解析错误: %+v", buyer)
	}
}

func TestSupplyChainExtractionLLMModelParsesEvidenceMessageReference(t *testing.T) {
	content := `{"buyers":[{"title":"旧项目采购","product_service_type":"设备采购","description":"继续采购旧项目设备","evidence":[{"field":"title","quote":"旧项目采购","message_ref":"hub:809"},{"field":"product_service_type","quote":"设备采购","message_ref":"hub:809"},{"field":"description","quote":"继续采购旧项目设备","message_ref":"hub:809"}]}],"sellers":[]}`
	dispatcher := &supplyChainExtractionModelDispatcherStub{content: content}
	model := NewSupplyChainExtractionLLMModel("synthetic-model-v1", "", dispatcher)

	input := supplyChainExtractionModelTestInput()
	input.Messages[0].Content = "旧项目采购 设备采购 继续采购旧项目设备"
	output, err := model.ExtractSupplyChainExtraction(context.Background(), input)
	if err != nil {
		t.Fatalf("带有冻结消息引用的证据应能解析: %v", err)
	}
	if len(output.Buyers) != 1 || len(output.Buyers[0].Evidence) != 3 || output.Buyers[0].Evidence[0].MessageRef != "hub:809" || output.Buyers[0].Evidence[2].MessageRef != "hub:809" {
		t.Fatalf("模型证据必须保留其引用的原始消息: %+v", output.Buyers)
	}
}

func TestSupplyChainExtractionModelRepairsOrClearsStructuredMaterialEvidence(t *testing.T) {
	item := SupplyChainExtractionModelItem{
		Title: "合金部件采购", ProductServiceType: "合金部件", Description: "需要一百件合金部件",
		QuantityDelivery: &SupplyChainExtractionModelQuantityDelivery{MinQuantity: "100", Unit: "吨"},
		LocationRemote:   &SupplyChainExtractionModelLocationRemote{Location: "上海", DeliveryMode: "onsite_required"},
		Constraints:      &SupplyChainExtractionModelConstraints{Preferences: []string{"环保"}},
		Evidence: []SupplyChainExtractionModelEvidence{
			{Field: "title", Quote: "合金部件", MessageRef: "hub:809"},
			{Field: "product_service_type", Quote: "合金部件", MessageRef: "hub:809"},
			{Field: "description", Quote: "需要一百件合金部件", MessageRef: "hub:809"},
		},
	}
	messages := []SupplyChainExtractionModelMessage{{
		ID: 809, Ref: "hub:809", AuthorID: "customer-23",
		OccurredAt: time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC),
		Content:    "需要一百件合金部件",
	}}
	buyers := []SupplyChainExtractionModelItem{item}
	validationFailure := supplyChainExtractionEvidenceValidationFailure(buyers, nil, messages)
	if !strings.Contains(validationFailure, "missing_evidence_field") {
		t.Fatalf("实质结构化字段缺少证据必须校验失败，实际 %q", validationFailure)
	}
	requiredFields := supplyChainExtractionRequiredEvidenceFields(item)
	for _, wanted := range []string{"quantity_delivery", "location_remote", "constraints"} {
		found := false
		for _, field := range requiredFields {
			if field == wanted {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("实质结构化字段 %q 必须列入必需证据字段: %+v", wanted, requiredFields)
		}
	}
	repairSupplyChainExtractionEvidenceForTest(buyers, messages)
	repaired := buyers[0]
	if repaired.QuantityDelivery != nil || repaired.LocationRemote != nil || repaired.Constraints != nil {
		t.Fatalf("原文未命中的结构化模型值必须清空: %+v", repaired)
	}
	if failure := supplyChainExtractionEvidenceValidationFailure(buyers, nil, messages); failure != "" {
		t.Fatalf("清空未命中结构化字段后应通过校验，实际 %q", failure)
	}
	if len(repaired.Evidence) != 3 {
		t.Fatalf("清空字段后不得残留对应证据: %+v", repaired.Evidence)
	}

	foundItem := item
	foundItem.QuantityDelivery = &SupplyChainExtractionModelQuantityDelivery{MinQuantity: "100", Unit: "件"}
	foundItem.LocationRemote = &SupplyChainExtractionModelLocationRemote{Location: "上海"}
	foundItem.Constraints = &SupplyChainExtractionModelConstraints{Preferences: []string{"合金"}}
	foundItem.Evidence = append([]SupplyChainExtractionModelEvidence{}, item.Evidence...)
	foundBuyers := []SupplyChainExtractionModelItem{foundItem}
	foundMessages := []SupplyChainExtractionModelMessage{{
		ID: 809, Ref: "hub:809", AuthorID: "customer-23",
		OccurredAt: time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC),
		Content:    "需要100件合金部件，上海现场，偏好合金",
	}}
	repairSupplyChainExtractionEvidenceForTest(foundBuyers, foundMessages)
	if failure := supplyChainExtractionEvidenceValidationFailure(foundBuyers, nil, foundMessages); failure != "" {
		t.Fatalf("原文命中的结构化候选应补齐证据并通过校验，实际 %q", failure)
	}
	repairedFound := foundBuyers[0]
	if repairedFound.QuantityDelivery == nil || repairedFound.LocationRemote == nil || repairedFound.Constraints == nil {
		t.Fatalf("原文命中的结构化模型值不得被清空: %+v", repairedFound)
	}
	seen := map[string]bool{}
	for _, evidence := range repairedFound.Evidence {
		seen[evidence.Field] = true
	}
	for _, field := range []string{"quantity_delivery", "location_remote", "constraints"} {
		if !seen[field] {
			t.Fatalf("修复后应补齐 %s 证据: %+v", field, repairedFound.Evidence)
		}
	}
}

func repairSupplyChainExtractionEvidenceForTest(buyers []SupplyChainExtractionModelItem, messages []SupplyChainExtractionModelMessage) {
	supplyChainExtractionRepairEvidenceQuotes(buyers, nil, messages)
}

func TestSupplyChainExtractionLLMModelRejectsEvidenceOutsideInput(t *testing.T) {
	content := `{"buyers":[{"title":"旧项目采购","product_service_type":"设备采购","description":"继续采购旧项目设备","evidence":[{"field":"title","quote":"旧项目采购","message_ref":"hub:808"}]}],"sellers":[]}`
	dispatcher := &supplyChainExtractionModelDispatcherStub{content: content}
	model := NewSupplyChainExtractionLLMModel("synthetic-model-v1", "", dispatcher)

	if _, err := model.ExtractSupplyChainExtraction(context.Background(), supplyChainExtractionModelTestInput()); !errors.Is(err, ErrSupplyChainExtractionModelOutputInvalid) {
		t.Fatalf("不属于模型输入的消息引用必须被拒绝: %v", err)
	}
}

func TestSupplyChainExtractionLLMModelRejectsEvidenceWithoutMessageReference(t *testing.T) {
	content := `{"buyers":[{"title":"旧项目采购","product_service_type":"设备采购","description":"继续采购旧项目设备","evidence":[{"field":"title","quote":"旧项目采购"}]}],"sellers":[]}`
	dispatcher := &supplyChainExtractionModelDispatcherStub{content: content}
	model := NewSupplyChainExtractionLLMModel("synthetic-model-v1", "", dispatcher)

	if _, err := model.ExtractSupplyChainExtraction(context.Background(), supplyChainExtractionModelTestInput()); !errors.Is(err, ErrSupplyChainExtractionModelOutputInvalid) {
		t.Fatalf("缺少消息引用的证据必须被拒绝: %v", err)
	}
}

func TestSupplyChainExtractionLLMModelIgnoresUnknownEvidenceFields(t *testing.T) {
	content := `{"buyers":[{"title":"旧项目采购","product_service_type":"设备采购","description":"继续采购旧项目设备","evidence":[{"field":"title","quote":"旧项目采购","message_ref":"hub:809","unexpected":"value"},{"field":"product_service_type","quote":"设备采购","message_ref":"hub:809"},{"field":"description","quote":"继续采购旧项目设备","message_ref":"hub:809"}]}],"sellers":[]}`
	dispatcher := &supplyChainExtractionModelDispatcherStub{content: content}
	model := NewSupplyChainExtractionLLMModel("synthetic-model-v1", "", dispatcher)
	input := supplyChainExtractionModelTestInput()
	input.Messages[0].Content = "旧项目采购 设备采购 继续采购旧项目设备"

	output, err := model.ExtractSupplyChainExtraction(context.Background(), input)
	if err != nil {
		t.Fatalf("证据中的额外未知字段应被忽略并解析成功: %v", err)
	}
	if len(output.Buyers) != 1 || len(output.Buyers[0].Evidence) != 3 || len(dispatcher.requests) != 1 {
		t.Fatalf("未知证据字段不应影响已知字段解析: requests=%d output=%+v", len(dispatcher.requests), output)
	}
}

func TestSupplyChainExtractionLLMModelIgnoresUnknownTopLevelItemAndNestedFields(t *testing.T) {
	content := `{"buyers":[{"title":"合金部件采购","product_service_type":"合金部件","description":"需要100件合金部件","specifications":[{"name":"材质","value":"合金","extra_spec":"ignored"}],"price":"面议","price_fact":{"kind":"budget","unknown":1},"time_window":"下月","time_window_fact":{"raw":"下月","unexpected":"x"},"quantity_delivery":{"min_quantity":100,"unit":"件","extra":true},"location_remote":{"location":"上海","delivery_mode":"onsite_required","unexpected":true},"constraints":{"preferences":["环保"],"unexpected":true},"unexpected_item_field":"ignored","evidence":[{"field":"title","quote":"合金部件","message_ref":"hub:809"},{"field":"product_service_type","quote":"合金部件","message_ref":"hub:809"},{"field":"description","quote":"需要100件合金部件","message_ref":"hub:809"},{"field":"specifications.材质","quote":"合金","message_ref":"hub:809"},{"field":"price","quote":"面议","message_ref":"hub:809"},{"field":"time_window","quote":"下月","message_ref":"hub:809"},{"field":"quantity_delivery","quote":"100件","message_ref":"hub:809"},{"field":"location_remote","quote":"上海现场","message_ref":"hub:809"},{"field":"constraints","quote":"偏好环保","message_ref":"hub:809"}]}],"sellers":[],"sellers_note":"额外说明"}`
	dispatcher := &supplyChainExtractionModelDispatcherStub{content: content}
	model := NewSupplyChainExtractionLLMModel("synthetic-model-v1", "", dispatcher)
	input := supplyChainExtractionModelTestInput()
	input.Messages[0].Content = "需要100件合金部件，材质合金，价格面议，下月交付，上海现场，偏好环保"

	output, err := model.ExtractSupplyChainExtraction(context.Background(), input)
	if err != nil {
		t.Fatalf("额外未知字段应被忽略并解析成功: %v", err)
	}
	if len(dispatcher.requests) != 1 || len(output.Buyers) != 1 || len(output.Sellers) != 0 {
		t.Fatalf("额外未知字段不应触发重试: requests=%d output=%+v", len(dispatcher.requests), output)
	}
	buyer := output.Buyers[0]
	if buyer.Title != "合金部件采购" || buyer.Price != "面议" || buyer.TimeWindow != "下月" ||
		len(buyer.Specifications) != 1 || buyer.PriceFact == nil || buyer.PriceFact.Kind != "budget" ||
		buyer.TimeWindowFact == nil || buyer.TimeWindowFact.RawExpression != "下月" ||
		buyer.QuantityDelivery == nil || buyer.QuantityDelivery.MinQuantity != "100" || buyer.QuantityDelivery.Unit != "件" ||
		buyer.LocationRemote == nil || buyer.LocationRemote.Location != "上海" || buyer.LocationRemote.DeliveryMode != "onsite_required" ||
		buyer.Constraints == nil || len(buyer.Constraints.Preferences) != 1 || buyer.Constraints.Preferences[0] != "环保" {
		t.Fatalf("额外未知字段场景下已知字段解析错误: %+v", buyer)
	}
}

func TestSupplyChainExtractionLLMModel_RejectsInvalidStructuredOutput(t *testing.T) {
	for _, test := range []struct {
		name    string
		content string
		err     error
	}{
		{name: "missing sellers", content: `{"buyers":[]}`},
		{name: "malformed json", content: `{"buyers":[}`},
		{name: "trailing json", content: `{"buyers":[],"sellers":[]}{"extra":1}`},
		{name: "known field type error", content: `{"buyers":[{"title":123,"product_service_type":"x","description":"x"}],"sellers":[]}`},
		{name: "dispatcher output sentinel", err: fmt.Errorf("%w: invalid json", llm.ErrLLMOutputInvalid)},
	} {
		t.Run(test.name, func(t *testing.T) {
			dispatcher := &supplyChainExtractionModelDispatcherStub{content: test.content, err: test.err}
			model := NewSupplyChainExtractionLLMModel("synthetic-model-v1", "", dispatcher)
			_, err := model.ExtractSupplyChainExtraction(context.Background(), supplyChainExtractionModelTestInput())
			if !errors.Is(err, ErrSupplyChainExtractionModelOutputInvalid) {
				t.Fatalf("非法结构化输出必须返回输出无效错误: %v", err)
			}
		})
	}
}

func TestSupplyChainExtractionLLMModel_PropagatesUnavailableAndTimeout(t *testing.T) {
	for _, cause := range []error{errors.New("upstream unavailable"), context.DeadlineExceeded} {
		dispatcher := &supplyChainExtractionModelDispatcherStub{err: cause}
		model := NewSupplyChainExtractionLLMModel("synthetic-model-v1", "", dispatcher)
		_, err := model.ExtractSupplyChainExtraction(context.Background(), supplyChainExtractionModelTestInput())
		if !errors.Is(err, ErrSupplyChainExtractionModelUnavailable) || !errors.Is(err, cause) {
			t.Fatalf("模型不可用或超时必须保留原因链: err=%v cause=%v", err, cause)
		}
		if errors.Is(err, ErrSupplyChainExtractionModelOutputInvalid) {
			t.Fatalf("上游错误不得伪装为输出无效: %v", err)
		}
	}
}

func TestSupplyChainExtractionLLMModel_RejectsMissingAuthorizedMessagesBeforeDispatch(t *testing.T) {
	dispatcher := &supplyChainExtractionModelDispatcherStub{content: `{"buyers":[],"sellers":[]}`}
	model := NewSupplyChainExtractionLLMModel("synthetic-model-v1", "", dispatcher)
	input := supplyChainExtractionModelTestInput()
	input.Messages = nil
	if _, err := model.ExtractSupplyChainExtraction(context.Background(), input); !errors.Is(err, ErrSupplyChainExtractionModelUnavailable) {
		t.Fatalf("无授权消息必须拒绝调用模型: %v", err)
	}
	if len(dispatcher.requests) != 0 {
		t.Fatalf("无授权消息不得触发模型调度: %d", len(dispatcher.requests))
	}
}

func TestSupplyChainExtractionLLMModelRetriesEmptyOutputWhenMessageHasSupplyDemandCue(t *testing.T) {
	valid := `{"buyers":[{"title":"合金部件采购","product_service_type":"合金部件","description":"需要一百件合金部件","price":"面议","time_window":"下月","evidence":[{"field":"title","quote":"合金部件","message_ref":"hub:809"},{"field":"product_service_type","quote":"合金部件","message_ref":"hub:809"},{"field":"description","quote":"需要一百件合金部件","message_ref":"hub:809"},{"field":"price","quote":"面议","message_ref":"hub:809"},{"field":"time_window","quote":"下月","message_ref":"hub:809"}]}],"sellers":[]}`
	dispatcher := &supplyChainExtractionModelDispatcherStub{contents: []string{`{"buyers":[],"sellers":[]}`, valid}}
	model := NewSupplyChainExtractionLLMModel("synthetic-model-v1", "synthetic-request-model", dispatcher)
	output, err := model.ExtractSupplyChainExtraction(context.Background(), supplyChainExtractionModelTestInput())
	if err != nil {
		t.Fatalf("空结果重试后应解析成功: %v", err)
	}
	if len(output.Buyers) != 1 || len(dispatcher.requests) != 2 {
		t.Fatalf("期望重试一次并获得买方条目，请求=%d 输出=%+v", len(dispatcher.requests), output)
	}
	if len(dispatcher.requests[1].Messages) != len(dispatcher.requests[0].Messages)+2 {
		t.Fatalf("重试请求应追加上一轮回复与修正约束: %+v", dispatcher.requests[1].Messages)
	}
	if dispatcher.requests[1].Messages[1].Role != "assistant" || dispatcher.requests[1].Messages[1].Content != `{"buyers":[],"sellers":[]}` ||
		dispatcher.requests[1].Messages[2].Role != "user" || !strings.Contains(dispatcher.requests[1].Messages[2].Content, "空数组") {
		t.Fatalf("重试消息应包含上一轮回复与空结果修正说明: %+v", dispatcher.requests[1].Messages)
	}
	if dispatcher.requests[1].RequestIdempotencyKey != "task-809-retry1" || dispatcher.requests[1].Temperature <= dispatcher.requests[0].Temperature {
		t.Fatalf("重试请求应使用独立幂等键并提高温度: %+v", dispatcher.requests[1])
	}
}

func TestSupplyChainExtractionDemandOrSupplyCueUsesOnlyGenericCues(t *testing.T) {
	for _, content := range []string{
		"上海全屋定制家装整包，预算80000元",
		"提供法律咨询服务，报价3000元",
		"承接婚礼摄影跟拍，费用5000元",
		"招聘家政阿姨一名",
		"求购二手相机一台",
	} {
		if !supplyChainExtractionHasDemandOrSupplyCue([]SupplyChainExtractionModelMessage{{Ref: "hub:1", Content: content}}) {
			t.Fatalf("generic demand or supply cue must trigger retry: %q", content)
		}
	}
	for _, content := range []string{
		"广告投放剪辑家教装修维修课程培训设计",
		"有人需要拼团买课吗？",
	} {
		if supplyChainExtractionHasDemandOrSupplyCue([]SupplyChainExtractionModelMessage{{Ref: "hub:1", Content: content}}) {
			t.Fatalf("industry-only or pure question must not be treated as a declarative cue: %q", content)
		}
	}
}

func TestSupplyChainExtractionLLMModelRetriesEmptyOutputForCrossIndustryDemandOrSupply(t *testing.T) {
	for _, content := range []string{
		"上海全屋定制家装整包，预算80000元",
		"提供法律咨询服务，报价3000元",
		"承接婚礼摄影跟拍，费用5000元",
		"招聘家政阿姨一名",
		"求购二手相机一台",
	} {
		t.Run(content, func(t *testing.T) {
			dispatcher := &supplyChainExtractionModelDispatcherStub{content: `{"buyers":[],"sellers":[]}`}
			model := NewSupplyChainExtractionLLMModel("synthetic-model-v1", "synthetic-request-model", dispatcher)
			input := supplyChainExtractionModelTestInput()
			input.Messages[0].Content = content
			if _, err := model.ExtractSupplyChainExtraction(context.Background(), input); !errors.Is(err, ErrSupplyChainExtractionModelOutputInvalid) {
				t.Fatalf("declarative cross-industry supply or demand must retry and then reject empty output: %v", err)
			}
			if len(dispatcher.requests) != 3 {
				t.Fatalf("empty output for declarative supply or demand must retry three times, got %d", len(dispatcher.requests))
			}
		})
	}
}

func TestSupplyChainExtractionLLMModelRejectsEmptyOutputAfterRetryWhenMessageHasDemandCue(t *testing.T) {
	dispatcher := &supplyChainExtractionModelDispatcherStub{content: `{"buyers":[],"sellers":[]}`}
	model := NewSupplyChainExtractionLLMModel("synthetic-model-v1", "synthetic-request-model", dispatcher)
	if _, err := model.ExtractSupplyChainExtraction(context.Background(), supplyChainExtractionModelTestInput()); !errors.Is(err, ErrSupplyChainExtractionModelOutputInvalid) {
		t.Fatalf("明确供需消息在重试后仍为空必须拒绝: %v", err)
	}
	if len(dispatcher.requests) != 3 {
		t.Fatalf("空结果应重试到上限三次，实际 %d", len(dispatcher.requests))
	}
}

func TestSupplyChainExtractionLLMModelAcceptsEmptyOutputForPureQuestion(t *testing.T) {
	dispatcher := &supplyChainExtractionModelDispatcherStub{content: `{"buyers":[],"sellers":[]}`}
	model := NewSupplyChainExtractionLLMModel("synthetic-model-v1", "synthetic-request-model", dispatcher)
	input := supplyChainExtractionModelTestInput()
	input.Messages[0].Content = "有人需要拼团买课吗？"
	output, err := model.ExtractSupplyChainExtraction(context.Background(), input)
	if err != nil {
		t.Fatalf("纯疑问句空输出应直接成功: %v", err)
	}
	if len(dispatcher.requests) != 1 || output.Buyers == nil || output.Sellers == nil || len(output.Buyers) != 0 || len(output.Sellers) != 0 {
		t.Fatalf("纯疑问句应仅调用一次并返回空数组: requests=%d output=%+v", len(dispatcher.requests), output)
	}
}

func TestSupplyChainExtractionLLMModelRejectsEmptyOutputWhenOneMessageIsNotQuestion(t *testing.T) {
	dispatcher := &supplyChainExtractionModelDispatcherStub{content: `{"buyers":[],"sellers":[]}`}
	model := NewSupplyChainExtractionLLMModel("synthetic-model-v1", "synthetic-request-model", dispatcher)
	input := supplyChainExtractionModelTestInput()
	input.Messages = []SupplyChainExtractionModelMessage{
		{ID: 809, Ref: "hub:809", AuthorID: "customer-23", OccurredAt: time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC), Content: "有人需要拼团买课吗？"},
		{ID: 810, Ref: "hub:810", AuthorID: "customer-24", OccurredAt: time.Date(2026, 12, 18, 9, 1, 0, 0, time.UTC), Content: "需要采购100件合金部件"},
	}
	if _, err := model.ExtractSupplyChainExtraction(context.Background(), input); !errors.Is(err, ErrSupplyChainExtractionModelOutputInvalid) {
		t.Fatalf("多消息中任一非疑问供需 cue 仍应校验并拒绝空输出: %v", err)
	}
	if len(dispatcher.requests) != 3 {
		t.Fatalf("多消息中非疑问供需 cue 空输出应重试三次，实际 %d", len(dispatcher.requests))
	}
}

func TestSupplyChainExtractionLLMModelRetriesMissingRequiredArrays(t *testing.T) {
	missing := `{"buyers":[]}`
	valid := `{"buyers":[{"title":"合金部件","product_service_type":"合金部件","description":"合金部件","evidence":[{"field":"title","quote":"合金部件","message_ref":"hub:809"},{"field":"product_service_type","quote":"合金部件","message_ref":"hub:809"},{"field":"description","quote":"合金部件","message_ref":"hub:809"}]}],"sellers":[]}`
	dispatcher := &supplyChainExtractionModelDispatcherStub{contents: []string{missing, valid}}
	model := NewSupplyChainExtractionLLMModel("synthetic-model-v1", "synthetic-request-model", dispatcher)
	output, err := model.ExtractSupplyChainExtraction(context.Background(), supplyChainExtractionModelTestInput())
	if err != nil || len(output.Buyers) != 1 || len(dispatcher.requests) != 2 {
		t.Fatalf("数组缺失后应按修正说明重试成功: err=%v requests=%d output=%+v", err, len(dispatcher.requests), output)
	}
	retryMessages := dispatcher.requests[1].Messages
	if len(retryMessages) != 3 || retryMessages[1].Role != "assistant" || retryMessages[1].Content != missing ||
		retryMessages[2].Role != "user" || !strings.Contains(retryMessages[2].Content, "buyers 和 sellers") {
		t.Fatalf("数组修正重试消息不正确: %+v", retryMessages)
	}
}

func TestSupplyChainExtractionLLMModelRetriesEvidenceFailureWithExactQuoteCorrection(t *testing.T) {
	stitched := `{"buyers":[{"title":"合金部件采购","product_service_type":"合金部件","description":"需要一百件合金部件","evidence":[{"field":"title","quote":"合金部件采购","message_ref":"hub:809"}]}],"sellers":[]}`
	dispatcher := &supplyChainExtractionModelDispatcherStub{contents: []string{stitched}}
	model := NewSupplyChainExtractionLLMModel("synthetic-model-v1", "synthetic-request-model", dispatcher)
	output, err := model.ExtractSupplyChainExtraction(context.Background(), supplyChainExtractionModelTestInput())
	if err != nil || len(output.Buyers) != 1 || len(dispatcher.requests) != 1 {
		t.Fatalf("可定位证据问题应本地修复后通过: err=%v requests=%d output=%+v", err, len(dispatcher.requests), output)
	}
	if len(output.Buyers[0].Evidence) < 3 {
		t.Fatalf("修复后应补齐材料字段证据: %+v", output.Buyers[0].Evidence)
	}
}

func TestSupplyChainExtractionLLMModelRejectsEvidenceFailureAfterRetry(t *testing.T) {
	bad := `{"buyers":[{"title":"不存在的标题","product_service_type":"不存在的类型","description":"不存在的描述","evidence":[{"field":"title","quote":"旧标题","message_ref":"hub:809"}]}],"sellers":[]}`
	dispatcher := &supplyChainExtractionModelDispatcherStub{content: bad}
	model := NewSupplyChainExtractionLLMModel("synthetic-model-v1", "synthetic-request-model", dispatcher)
	if _, err := model.ExtractSupplyChainExtraction(context.Background(), supplyChainExtractionModelTestInput()); !errors.Is(err, ErrSupplyChainExtractionModelOutputInvalid) {
		t.Fatalf("证据无法修复且重试耗尽后必须拒绝: %v", err)
	}
	if len(dispatcher.requests) != 3 {
		t.Fatalf("证据失败应重试到上限三次，实际 %d", len(dispatcher.requests))
	}
}

func TestSupplyChainExtractionLLMModelRepairsStitchedQuoteFromMaterialField(t *testing.T) {
	content := `{"buyers":[],"sellers":[{"title":"抖音投放","product_service_type":"抖音投放服务","description":"上海美业抖音投放","price":"服务费人民币7000元/项目","time_window":"12月20日起有档期","evidence":[{"field":"title","quote":"抖音投放","message_ref":"hub:809"},{"field":"product_service_type","quote":"上海美业抖音投放","message_ref":"hub:809"},{"field":"description","quote":"上海美业抖音投放","message_ref":"hub:809"},{"field":"price","quote":"服务费人民币7000元/项目","message_ref":"hub:809"},{"field":"time_window","quote":"12月20日起有档期，两周","message_ref":"hub:809"}]}]}`
	dispatcher := &supplyChainExtractionModelDispatcherStub{content: content}
	model := NewSupplyChainExtractionLLMModel("synthetic-model-v1", "", dispatcher)
	input := supplyChainExtractionModelTestInput()
	input.Messages[0].Content = "上海美业抖音投放，12月20日起有档期，服务费人民币7000元/项目，两周项目"
	output, err := model.ExtractSupplyChainExtraction(context.Background(), input)
	if err != nil || len(output.Sellers) != 1 || len(dispatcher.requests) != 1 {
		t.Fatalf("连续字段值应能修复拼接证据: err=%v requests=%d output=%+v", err, len(dispatcher.requests), output)
	}
	var timeWindowQuote string
	for _, evidence := range output.Sellers[0].Evidence {
		if evidence.Field == "time_window" {
			timeWindowQuote = evidence.Quote
		}
	}
	if timeWindowQuote != "12月20日起有档期" {
		t.Fatalf("时间窗口证据应修复为字段原文片段: %q", timeWindowQuote)
	}
}

func TestSupplyChainExtractionLLMModelRetriesMissingMaterialEvidence(t *testing.T) {
	missing := `{"buyers":[{"title":"上海美业抖音信息流投放","product_service_type":"广告投放服务","description":"上海美业抖音信息流投放","price":"服务费预算人民币8000元/项目","time_window":"12月21日开始跑两周","location_remote":{"location":"上海","delivery_mode":"onsite_required"},"evidence":[{"field":"title","quote":"我需要上海美业抖音信息流投放","message_ref":"hub:809"},{"field":"description","quote":"我需要上海美业抖音信息流投放","message_ref":"hub:809"},{"field":"price","quote":"服务费预算人民币8000元/项目","message_ref":"hub:809"},{"field":"time_window","quote":"12月21日开始跑两周","message_ref":"hub:809"},{"field":"location_remote","quote":"上海","message_ref":"hub:809"}]}],"sellers":[]}`
	dispatcher := &supplyChainExtractionModelDispatcherStub{contents: []string{missing}}
	model := NewSupplyChainExtractionLLMModel("synthetic-model-v1", "synthetic-request-model", dispatcher)
	input := supplyChainExtractionModelTestInput()
	input.Messages[0].Content = "我需要上海美业抖音信息流投放，12月21日开始跑两周，服务费预算人民币8000元/项目。"
	output, err := model.ExtractSupplyChainExtraction(context.Background(), input)
	if err != nil || len(output.Buyers) != 1 || len(dispatcher.requests) != 1 {
		t.Fatalf("可定位的缺失材料证据应自动修复: err=%v requests=%d output=%+v", err, len(dispatcher.requests), output)
	}
	seen := map[string]bool{}
	for _, evidence := range output.Buyers[0].Evidence {
		seen[evidence.Field] = true
	}
	if !seen["product_service_type"] {
		t.Fatalf("修复后应补齐 product_service_type 证据: %+v", output.Buyers[0].Evidence)
	}
}

func TestSupplyChainExtractionLLMModelRetriesKnownFieldTypeDecodeFailure(t *testing.T) {
	invalid := `{"buyers":[{"title":123,"product_service_type":"x","description":"x"}],"sellers":[]}`
	valid := `{"buyers":[{"title":"合金部件","product_service_type":"合金部件","description":"合金部件","evidence":[{"field":"title","quote":"合金部件","message_ref":"hub:809"},{"field":"product_service_type","quote":"合金部件","message_ref":"hub:809"},{"field":"description","quote":"合金部件","message_ref":"hub:809"}]}],"sellers":[]}`
	dispatcher := &supplyChainExtractionModelDispatcherStub{contents: []string{invalid, valid}}
	model := NewSupplyChainExtractionLLMModel("synthetic-model-v1", "synthetic-request-model", dispatcher)
	input := supplyChainExtractionModelTestInput()
	input.Messages[0].Content = "合金部件"
	output, err := model.ExtractSupplyChainExtraction(context.Background(), input)
	if err != nil || len(output.Buyers) != 1 || len(dispatcher.requests) != 2 {
		t.Fatalf("已知字段类型错误后应按修正说明重试成功: err=%v requests=%d output=%+v", err, len(dispatcher.requests), output)
	}
	retryMessages := dispatcher.requests[1].Messages
	if len(retryMessages) != 3 || retryMessages[1].Role != "assistant" || retryMessages[1].Content != invalid ||
		retryMessages[2].Role != "user" || !strings.Contains(retryMessages[2].Content, "顶层只允许 buyers 和 sellers") {
		t.Fatalf("结构解码修正重试消息不正确: %+v", retryMessages)
	}
}

const supplyChainExtractionUserPromptTestContent = `{"buyers":[{"title":"合金部件采购","product_service_type":"合金部件","description":"需要一百件合金部件","specifications":[{"name":"材质","value":"合金"}],"price":"面议","time_window":"下月","evidence":[{"field":"title","quote":"合金部件","message_ref":"hub:809"},{"field":"product_service_type","quote":"合金部件","message_ref":"hub:809"},{"field":"description","quote":"需要一百件合金部件","message_ref":"hub:809"},{"field":"specifications.材质","quote":"合金","message_ref":"hub:809"},{"field":"price","quote":"面议","message_ref":"hub:809"},{"field":"time_window","quote":"下月","message_ref":"hub:809"}]}],"sellers":[]}`

func TestSupplyChainExtractionLLMModel_AppendsUserPromptSafely(t *testing.T) {
	dispatcher := &supplyChainExtractionModelDispatcherStub{content: supplyChainExtractionUserPromptTestContent}
	model := NewSupplyChainExtractionLLMModel("synthetic-model-v1", "synthetic-request-model", dispatcher)
	input := supplyChainExtractionModelTestInput()
	input.UserPrompt = "  请优先识别采购  "
	if _, err := model.ExtractSupplyChainExtraction(context.Background(), input); err != nil {
		t.Fatal(err)
	}
	if len(dispatcher.requests) != 1 {
		t.Fatalf("expected one dispatch, got %d", len(dispatcher.requests))
	}
	systemPrompt := dispatcher.requests[0].SystemPrompt
	if !strings.HasPrefix(systemPrompt, supplyChainExtractionLLMSystemPrompt) {
		t.Fatal("fixed extraction contract must remain the system prompt prefix")
	}
	if !strings.Contains(systemPrompt, "运营附加要求") || !strings.Contains(systemPrompt, "请优先识别采购") {
		t.Fatalf("user prompt must be appended with override warning: %s", systemPrompt)
	}
	if strings.Index(systemPrompt, "禁止编造") > strings.Index(systemPrompt, "请优先识别采购") {
		t.Fatal("fixed contract must appear before the user prompt suffix")
	}
	if !strings.Contains(systemPrompt, "冲突时忽略") {
		t.Fatalf("user prompt suffix must state fixed contract precedence: %s", systemPrompt)
	}

	dispatcher = &supplyChainExtractionModelDispatcherStub{content: supplyChainExtractionUserPromptTestContent}
	model = NewSupplyChainExtractionLLMModel("synthetic-model-v1", "synthetic-request-model", dispatcher)
	blankPromptInput := supplyChainExtractionModelTestInput()
	blankPromptInput.UserPrompt = "   "
	if _, err := model.ExtractSupplyChainExtraction(context.Background(), blankPromptInput); err != nil {
		t.Fatal(err)
	}
	if dispatcher.requests[0].SystemPrompt != supplyChainExtractionLLMSystemPrompt {
		t.Fatal("blank user prompt must keep the fixed system prompt unchanged")
	}
}

func TestSupplyChainExtractionLLMModel_RejectsInvalidUserPrompt(t *testing.T) {
	for name, prompt := range map[string]string{
		"nul":      "bad\x00prompt",
		"too_long": strings.Repeat("超", 4001),
	} {
		t.Run(name, func(t *testing.T) {
			dispatcher := &supplyChainExtractionModelDispatcherStub{content: supplyChainExtractionUserPromptTestContent}
			model := NewSupplyChainExtractionLLMModel("synthetic-model-v1", "synthetic-request-model", dispatcher)
			input := supplyChainExtractionModelTestInput()
			input.UserPrompt = prompt
			if _, err := model.ExtractSupplyChainExtraction(context.Background(), input); !errors.Is(err, ErrSupplyChainExtractionModelUnavailable) {
				t.Fatalf("invalid user prompt must fail closed, got %v", err)
			}
			if len(dispatcher.requests) != 0 {
				t.Fatalf("invalid user prompt must not dispatch model, requests=%d", len(dispatcher.requests))
			}
		})
	}
}

func TestSupplyChainExtractionModelSpecificationUnmarshalFlexibleValues(t *testing.T) {
	for _, test := range []struct {
		name      string
		raw       string
		wantName  string
		wantValue string
	}{
		{name: "string", raw: `{"name":"材质","value":"合金"}`, wantName: "材质", wantValue: "合金"},
		{name: "number", raw: `{"name":"数量","value":100}`, wantName: "数量", wantValue: "100"},
		{name: "bool", raw: `{"name":"可定制","value":true}`, wantName: "可定制", wantValue: "true"},
		{name: "string array", raw: `{"name":"颜色","value":["银色","黑色"]}`, wantName: "颜色", wantValue: "银色, 黑色"},
		{name: "mixed array", raw: `{"name":"混合","value":["加急",2,false,{"a":1}]}`, wantName: "混合", wantValue: `加急, 2, false, {"a":1}`},
		{name: "object", raw: `{"name":"参数","value":{"厚度":"2mm","等级":1}}`, wantName: "参数", wantValue: `{"厚度":"2mm","等级":1}`},
		{name: "numeric name and null value", raw: `{"name":123,"value":null}`, wantName: "123", wantValue: ""},
		{name: "missing fields", raw: `{}`, wantName: "", wantValue: ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			var specification SupplyChainExtractionModelSpecification
			if err := json.Unmarshal([]byte(test.raw), &specification); err != nil {
				t.Fatalf("specification decode failed: %v", err)
			}
			if specification.Name != test.wantName || specification.Value != test.wantValue {
				t.Fatalf("unexpected specification: %+v", specification)
			}
		})
	}
	for name, raw := range map[string]string{
		"malformed value":  `{"name":"x","value":}`,
		"malformed object": `not json`,
	} {
		t.Run(name, func(t *testing.T) {
			var specification SupplyChainExtractionModelSpecification
			if err := json.Unmarshal([]byte(raw), &specification); err == nil {
				t.Fatalf("invalid specification json must fail: %+v", specification)
			}
		})
	}
}

func TestSupplyChainExtractionLLMModelDecodesFlexibleSpecificationValues(t *testing.T) {
	content := `{"buyers":[{"title":"合金部件采购","product_service_type":"合金部件","description":"需要合金部件","specifications":[{"name":"数量","value":100},{"name":"定制","value":true},{"name":"颜色","value":["银色","黑色"]},{"name":"参数","value":{"厚度":"2mm","等级":1}},{"name":"混合","value":["加急",2,false]}],"evidence":[{"field":"title","quote":"需要合金部件","message_ref":"hub:809"},{"field":"product_service_type","quote":"合金部件","message_ref":"hub:809"},{"field":"description","quote":"需要合金部件","message_ref":"hub:809"},{"field":"specifications.数量","quote":"100","message_ref":"hub:809"},{"field":"specifications.定制","quote":"true","message_ref":"hub:809"},{"field":"specifications.颜色","quote":"银色","message_ref":"hub:809"},{"field":"specifications.参数","quote":"2mm","message_ref":"hub:809"},{"field":"specifications.混合","quote":"加急","message_ref":"hub:809"}]}],"sellers":[]}`
	dispatcher := &supplyChainExtractionModelDispatcherStub{content: content}
	model := NewSupplyChainExtractionLLMModel("synthetic-model-v1", "", dispatcher)
	input := supplyChainExtractionModelTestInput()
	input.Messages[0].Content = "需要合金部件 合金部件 需要合金部件 100 true 银色 黑色 2mm 1 加急 2 false"
	output, err := model.ExtractSupplyChainExtraction(context.Background(), input)
	if err != nil {
		t.Fatalf("flexible specification values must decode: %v", err)
	}
	if len(output.Buyers) != 1 || len(dispatcher.requests) != 1 {
		t.Fatalf("unexpected dispatch result: requests=%d output=%+v", len(dispatcher.requests), output)
	}
	want := map[string]string{
		"数量": "100",
		"定制": "true",
		"颜色": "银色, 黑色",
		"参数": `{"厚度":"2mm","等级":1}`,
		"混合": "加急, 2, false",
	}
	specifications := output.Buyers[0].Specifications
	if len(specifications) != len(want) {
		t.Fatalf("unexpected specification count: %+v", specifications)
	}
	for _, specification := range specifications {
		if want[specification.Name] != specification.Value {
			t.Fatalf("unexpected specification %q value: %q", specification.Name, specification.Value)
		}
	}
}

func TestSupplyChainExtractionModelItemUnmarshalFlexibleAuthorizationAndRevision(t *testing.T) {
	for _, test := range []struct {
		name           string
		raw            string
		wantProxy      bool
		wantRevision   uint
		wantLinkedID   string
		wantTargetID   string
		wantCorrection string
	}{
		{name: "string bool and string revision", raw: `{"proxy_authorization":"true","expected_revision":"12"}`, wantProxy: true, wantRevision: 12},
		{name: "string false and number revision", raw: `{"proxy_authorization":"false","expected_revision":7}`, wantProxy: false, wantRevision: 7},
		{name: "null fields", raw: `{"proxy_authorization":null,"expected_revision":null,"linked_item_id":null,"target_item_id":null,"correction_field":null}`},
		{name: "missing fields", raw: `{}`},
		{name: "empty string bool and revision", raw: `{"proxy_authorization":"","expected_revision":""}`},
		{name: "null string revision", raw: `{"expected_revision":"null"}`},
		{name: "numeric linked id and padded revision", raw: `{"expected_revision":" 5 ","linked_item_id":42,"target_item_id":43,"correction_field":true}`, wantRevision: 5, wantLinkedID: "42", wantTargetID: "43", wantCorrection: "true"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var item SupplyChainExtractionModelItem
			if err := json.Unmarshal([]byte(test.raw), &item); err != nil {
				t.Fatalf("item decode failed: %v", err)
			}
			if item.ProxyAuthorization != test.wantProxy || item.ExpectedRevision != test.wantRevision ||
				item.LinkedItemID != test.wantLinkedID || item.TargetItemID != test.wantTargetID || item.CorrectionField != test.wantCorrection {
				t.Fatalf("unexpected item fields: %+v", item)
			}
		})
	}
	for name, raw := range map[string]string{
		"invalid proxy authorization": `{"proxy_authorization":"maybe"}`,
		"numeric proxy authorization": `{"proxy_authorization":1}`,
		"negative revision":           `{"expected_revision":-1}`,
		"negative string revision":    `{"expected_revision":"-2"}`,
		"non numeric revision":        `{"expected_revision":"abc"}`,
		"fractional revision":         `{"expected_revision":1.5}`,
		"bool revision":               `{"expected_revision":true}`,
		"object revision":             `{"expected_revision":{"value":1}}`,
		"trailing item content":       `{"expected_revision":1}{}`,
	} {
		t.Run(name, func(t *testing.T) {
			var item SupplyChainExtractionModelItem
			if err := json.Unmarshal([]byte(raw), &item); err == nil {
				t.Fatalf("invalid item fields must fail: %+v", item)
			}
		})
	}
}

func TestSupplyChainExtractionLLMModelDecodesFlexibleAuthorizationAndRevision(t *testing.T) {
	content := `{"buyers":[{"title":"合金部件采购","product_service_type":"合金部件","description":"需要合金部件","proxy_authorization":"true","expected_revision":"3","linked_item_id":null,"evidence":[{"field":"title","quote":"合金部件","message_ref":"hub:809"},{"field":"product_service_type","quote":"合金部件","message_ref":"hub:809"},{"field":"description","quote":"合金部件","message_ref":"hub:809"}]}],"sellers":[]}`
	dispatcher := &supplyChainExtractionModelDispatcherStub{content: content}
	model := NewSupplyChainExtractionLLMModel("synthetic-model-v1", "", dispatcher)
	input := supplyChainExtractionModelTestInput()
	input.Messages[0].Content = "需要合金部件 合金部件"
	output, err := model.ExtractSupplyChainExtraction(context.Background(), input)
	if err != nil {
		t.Fatalf("flexible authorization and revision must decode: %v", err)
	}
	if len(output.Buyers) != 1 || !output.Buyers[0].ProxyAuthorization || output.Buyers[0].ExpectedRevision != 3 {
		t.Fatalf("unexpected buyer decode: %+v", output.Buyers)
	}
}

func TestSupplyChainExtractionDispatchErrorCause(t *testing.T) {
	if supplyChainExtractionDispatchErrorCause(nil) != "" {
		t.Fatal("nil error must produce empty cause")
	}
	if got := supplyChainExtractionDispatchErrorCause(errors.New("plain failure")); got != "plain failure" {
		t.Fatalf("plain cause mismatch: %q", got)
	}
	wrapped := fmt.Errorf("outer: %w", errors.New("inner failure"))
	if got := supplyChainExtractionDispatchErrorCause(wrapped); got != "inner failure" {
		t.Fatalf("wrapped cause mismatch: %q", got)
	}
	joined := fmt.Errorf("llm dispatch failed: schema_decode_failed: %w", errors.Join(llm.ErrLLMOutputInvalid, errors.New("json: cannot unmarshal string into Go struct field wireItem.proxy_authorization of type bool")))
	cause := supplyChainExtractionDispatchErrorCause(joined)
	if !strings.Contains(cause, "json: cannot unmarshal string") {
		t.Fatalf("joined cause missing decode detail: %q", cause)
	}
	if strings.Contains(cause, "schema_decode_failed") {
		t.Fatalf("outer category must not be duplicated as cause: %q", cause)
	}
	duplicated := errors.Join(errors.New("same failure"), fmt.Errorf("wrapper: %w", errors.New("same failure")))
	if got := supplyChainExtractionDispatchErrorCause(duplicated); got != "same failure" {
		t.Fatalf("duplicate leaf cause must deduplicate: %q", got)
	}
	numErr := fmt.Errorf("llm dispatch failed: schema_decode_failed: %w", errors.Join(llm.ErrLLMOutputInvalid, &strconv.NumError{Func: "ParseBool", Num: "bad", Err: strconv.ErrSyntax}))
	numCause := supplyChainExtractionDispatchErrorCause(numErr)
	if !strings.Contains(numCause, "strconv.ParseBool") || !strings.Contains(numCause, "invalid syntax") {
		t.Fatalf("numeric cause must keep full error text: %q", numCause)
	}
	long := supplyChainExtractionDispatchErrorCause(errors.New(strings.Repeat("错", 650)))
	if len([]rune(long)) != 500 {
		t.Fatalf("cause must be capped at 500 runes, got %d", len([]rune(long)))
	}
}

func TestSupplyChainExtractionLLMModelRetriesExplicitAdditionalItemOmission(t *testing.T) {
	first := `{"buyers":[{"title":"上海美业抖音信息流投放","product_service_type":"上海美业抖音信息流投放","description":"需要上海美业抖音信息流投放","evidence":[{"field":"title","quote":"上海美业抖音信息流投放","message_ref":"hub:809"},{"field":"product_service_type","quote":"上海美业抖音信息流投放","message_ref":"hub:809"},{"field":"description","quote":"需要上海美业抖音信息流投放","message_ref":"hub:809"}]}],"sellers":[]}`
	second := `{"buyers":[{"title":"上海美业抖音信息流投放","product_service_type":"上海美业抖音信息流投放","description":"需要上海美业抖音信息流投放","evidence":[{"field":"title","quote":"上海美业抖音信息流投放","message_ref":"hub:809"},{"field":"product_service_type","quote":"上海美业抖音信息流投放","message_ref":"hub:809"},{"field":"description","quote":"需要上海美业抖音信息流投放","message_ref":"hub:809"}]},{"title":"上海美业短视频剪辑","product_service_type":"上海美业短视频剪辑","description":"另外需要20条上海美业短视频剪辑，预算2600元/批","evidence":[{"field":"title","quote":"上海美业短视频剪辑","message_ref":"hub:809"},{"field":"product_service_type","quote":"上海美业短视频剪辑","message_ref":"hub:809"},{"field":"description","quote":"另外需要20条上海美业短视频剪辑，预算2600元/批","message_ref":"hub:809"}]}],"sellers":[]}`
	dispatcher := &supplyChainExtractionModelDispatcherStub{contents: []string{first, second}}
	model := NewSupplyChainExtractionLLMModel("synthetic-model-v1", "", dispatcher)
	input := supplyChainExtractionModelTestInput()
	input.Messages[0].Content = "需要上海美业抖音信息流投放，预算6000元/项目；另外需要20条上海美业短视频剪辑，预算2600元/批。"
	output, err := model.ExtractSupplyChainExtraction(context.Background(), input)
	if err != nil {
		t.Fatalf("explicit additional item retry failed: %v", err)
	}
	if len(output.Buyers) != 2 || len(output.Sellers) != 0 {
		t.Fatalf("expected two buyer items after retry, got buyers=%d sellers=%d", len(output.Buyers), len(output.Sellers))
	}
	if len(dispatcher.requests) != 2 {
		t.Fatalf("expected two model requests for omitted additional item, got %d", len(dispatcher.requests))
	}
	secondRequest := dispatcher.requests[1]
	if len(secondRequest.Messages) == 0 || !strings.Contains(secondRequest.Messages[len(secondRequest.Messages)-1].Content, "多个独立") {
		t.Fatalf("second request missing multi-item retry instruction: %+v", secondRequest.Messages)
	}
	if !strings.HasSuffix(secondRequest.RequestIdempotencyKey, "-retry1") {
		t.Fatalf("second request should use retry idempotency key, got %q", secondRequest.RequestIdempotencyKey)
	}
}
