package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
)

func TestSupplyChainExtractionModelRepairsEmptyOptionalEvidenceWithoutRetry(t *testing.T) {
	content := "需要上海美业抖音信息流投放，12月27日开始两周，服务费预算人民币6000元/项目。"
	message := SupplyChainExtractionModelMessage{
		ID: 198743, Ref: "hub:198743", AuthorID: "sc-r4-50", OccurredAt: time.Date(2026, 12, 23, 9, 57, 0, 0, time.UTC),
		Content: content,
	}
	payload := `{"buyers":[{"title":"上海美业抖音信息流投放","product_service_type":"广告投放服务","description":"需要上海美业抖音信息流投放，12月27日开始两周，服务费预算人民币6000元/项目","specifications":[{"name":"行业","value":"美业"},{"name":"平台","value":"抖音"},{"name":"地域","value":"上海"}],"price":"服务费预算人民币6000元/项目","price_fact":{"kind":"budget","currency":"CNY","amount":"6000","unit":"项目","billing_period":"project","tax_included":"unknown","raw":"服务费预算人民币6000元/项目"},"time_window":"12月27日开始两周","time_window_fact":{"raw":"12月27日开始两周"},"quantity_delivery":{"quantity":"1","unit":"项目"},"location_remote":{"location":"上海","delivery_mode":"onsite_required"},"constraints":{},"evidence":[{"field":"title","quote":"需要上海美业抖音信息流投放","message_ref":"hub:198743"},{"field":"product_service_type","quote":"需要上海美业抖音信息流投放","message_ref":"hub:198743"},{"field":"description","quote":"需要上海美业抖音信息流投放，12月27日开始两周，服务费预算人民币6000元/项目","message_ref":"hub:198743"},{"field":"price","quote":"服务费预算人民币6000元/项目","message_ref":"hub:198743"},{"field":"time_window","quote":"12月27日开始两周","message_ref":"hub:198743"},{"field":"quantity_delivery","quote":"服务费预算人民币6000元/项目","message_ref":"hub:198743"},{"field":"location_remote","quote":"上海","message_ref":"hub:198743"},{"field":"constraints","quote":"上海美业","message_ref":"hub:198743"},{"field":"specifications.行业","quote":"美业","message_ref":"hub:198743"},{"field":"specifications.平台","quote":"抖音","message_ref":"hub:198743"},{"field":"specifications.地域","quote":"上海","message_ref":"hub:198743"}]}],"sellers":[]}`
	dispatcher := &supplyChainExtractionModelDispatcherStub{content: payload}
	llmModel := NewSupplyChainExtractionLLMModel("synthetic-model-v1", "", dispatcher)
	input := SupplyChainExtractionModelInput{
		TenantID: 18, TaskID: "task-r4", AgentID: 5, AgentConfigurationVersion: 1,
		Messages: []SupplyChainExtractionModelMessage{message},
	}
	output, err := llmModel.ExtractSupplyChainExtraction(context.Background(), input)
	if err != nil {
		t.Fatalf("empty optional constraints evidence must be repaired: %v", err)
	}
	if len(dispatcher.requests) != 1 {
		t.Fatalf("empty optional constraints evidence must not trigger model retry: %d", len(dispatcher.requests))
	}
	seenConstraintsEvidence := false
	for _, evidence := range output.Buyers[0].Evidence {
		if normalizeSupplyChainField(evidence.Field) == supplyChainEvidenceFieldConstraints {
			seenConstraintsEvidence = true
		}
	}
	if seenConstraintsEvidence {
		t.Fatalf("empty constraints must not keep constraints evidence: %+v", output.Buyers[0].Evidence)
	}
	source := followupTestSource(198743, content, "conv-r4")
	task := &model.SupplyChainTask{ID: "task-r4", TenantID: 18, SystemMessageID: 198743, ChannelAccountID: "47"}
	drafts, failure := buildSupplyChainTaskDrafts(context.Background(), task, &source, []model.MessageHub{source}, "model-v1",
		supplyChainExtractionResultPayload{Buyers: output.Buyers, Sellers: output.Sellers}, nil)
	if failure != "" || len(drafts) != 1 {
		t.Fatalf("repaired optional evidence must build draft: failure=%q drafts=%+v", failure, drafts)
	}
	if len(drafts[0].Constraints) != 0 || len(drafts[0].Specifications) != 3 {
		t.Fatalf("empty constraints must not become draft material: %+v", drafts[0])
	}
}

func TestSupplyChainExtractionModelRepairsDuplicateAndInvalidSpecifications(t *testing.T) {
	content := "上海美业抖音投放，平台抖音，行业美业"
	messages := []SupplyChainExtractionModelMessage{{
		ID: 809, Ref: "hub:809", AuthorID: "customer-1", OccurredAt: time.Now().UTC(), Content: content,
	}}
	item := SupplyChainExtractionModelItem{
		Title: " 上海美业抖音投放 ", ProductServiceType: "广告投放", Description: "上海美业抖音投放",
		Specifications: []SupplyChainExtractionModelSpecification{
			{Name: "行业", Value: "美业"}, {Name: " 行业 ", Value: "其他"}, {Name: "", Value: "无效"}, {Name: "平台", Value: " 抖音 "},
		},
		QuantityDelivery: &SupplyChainExtractionModelQuantityDelivery{},
		LocationRemote:   &SupplyChainExtractionModelLocationRemote{},
		Constraints:      &SupplyChainExtractionModelConstraints{},
		Evidence: []SupplyChainExtractionModelEvidence{
			{Field: "title", Quote: "上海美业抖音投放", MessageRef: "hub:809"},
			{Field: "product_service_type", Quote: "上海美业抖音投放", MessageRef: "hub:809"},
			{Field: "description", Quote: "上海美业抖音投放", MessageRef: "hub:809"},
			{Field: "specifications.行业", Quote: "美业", MessageRef: "hub:809"},
			{Field: "specifications.行业", Quote: "行业", MessageRef: "hub:809"},
			{Field: "specifications.平台", Quote: "抖音", MessageRef: "hub:809"},
			{Field: "quantity_delivery", Quote: "上海美业", MessageRef: "hub:809"},
			{Field: "location_remote", Quote: "上海美业", MessageRef: "hub:809"},
			{Field: "constraints", Quote: "上海美业", MessageRef: "hub:809"},
		},
	}
	buyers := []SupplyChainExtractionModelItem{item}
	supplyChainExtractionRepairEvidenceQuotes(buyers, nil, messages)
	repaired := buyers[0]
	if repaired.Title != "上海美业抖音投放" || len(repaired.Specifications) != 2 ||
		repaired.Specifications[0].Name != "行业" || repaired.Specifications[0].Value != "美业" ||
		repaired.Specifications[1].Name != "平台" || repaired.Specifications[1].Value != "抖音" {
		t.Fatalf("duplicate or invalid specifications were not repaired: %+v", repaired)
	}
	for _, evidence := range repaired.Evidence {
		field := normalizeSupplyChainField(evidence.Field)
		if field == supplyChainEvidenceFieldQuantityDelivery || field == supplyChainEvidenceFieldLocationRemote || field == supplyChainEvidenceFieldConstraints {
			t.Fatalf("empty optional evidence must be dropped: %+v", repaired.Evidence)
		}
	}
	if failure := supplyChainExtractionEvidenceValidationFailure(buyers, nil, messages); failure != "" {
		t.Fatalf("repaired item must pass validation: %q", failure)
	}
}

func TestSupplyChainExtractionModelAcceptsScalarConstraintListFields(t *testing.T) {
	content := "需要上海浦东钟表维修上门服务，每次预算320元，周末可以上门。"
	message := SupplyChainExtractionModelMessage{
		ID: 198810, Ref: "hub:198810", AuthorID: "sc-tutor-47", OccurredAt: time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC),
		Content: content,
	}
	payload := `{"buyers":[{"title":"上海浦东钟表维修上门服务","product_service_type":"钟表维修","description":"需要上海浦东钟表维修上门服务，每次预算320元，周末可以上门","specifications":[{"name":"地区","value":"上海浦东"}],"price":"每次预算320元","time_window":"周末可以上门","constraints":{"preferences":"周末上门","hard_constraints":"预算不超过320元","attributes":"上海浦东"},"evidence":[{"field":"title","quote":"上海浦东钟表维修上门服务","message_ref":"hub:198810"},{"field":"product_service_type","quote":"钟表维修","message_ref":"hub:198810"},{"field":"description","quote":"需要上海浦东钟表维修上门服务，每次预算320元，周末可以上门","message_ref":"hub:198810"},{"field":"specifications.地区","quote":"上海浦东","message_ref":"hub:198810"},{"field":"price","quote":"每次预算320元","message_ref":"hub:198810"},{"field":"time_window","quote":"周末可以上门","message_ref":"hub:198810"},{"field":"constraints","quote":"周末可以上门","message_ref":"hub:198810"}]}],"sellers":[]}`
	dispatcher := &supplyChainExtractionModelDispatcherStub{content: payload}
	llmModel := NewSupplyChainExtractionLLMModel("synthetic-model-v1", "", dispatcher)
	input := SupplyChainExtractionModelInput{
		TenantID: 18, TaskID: "task-scalar-constraints", AgentID: 5, AgentConfigurationVersion: 1,
		Messages: []SupplyChainExtractionModelMessage{message},
	}
	output, err := llmModel.ExtractSupplyChainExtraction(context.Background(), input)
	if err != nil {
		t.Fatalf("scalar constraint list fields must decode without schema failure: %v", err)
	}
	if len(dispatcher.requests) != 1 || len(output.Buyers) != 1 || output.Buyers[0].Constraints == nil {
		t.Fatalf("scalar constraints must produce one parsed buyer in one attempt: requests=%d output=%+v", len(dispatcher.requests), output)
	}
	constraints := output.Buyers[0].Constraints
	if len(constraints.Preferences) != 1 || constraints.Preferences[0] != "周末上门" ||
		len(constraints.HardConstraints) != 1 || constraints.HardConstraints[0] != "预算不超过320元" ||
		len(constraints.Attributes) != 1 || constraints.Attributes[0] != "上海浦东" {
		t.Fatalf("scalar constraints must become single-item lists: %+v", constraints)
	}
}

func TestSupplyChainExtractionModelRejectsEmptyCoreMaterialAndRepairsControlQuote(t *testing.T) {
	content := "需要上海美业\n抖音投放"
	messages := []SupplyChainExtractionModelMessage{{
		ID: 809, Ref: "hub:809", AuthorID: "customer-1", OccurredAt: time.Now().UTC(), Content: content,
	}}
	blank := SupplyChainExtractionModelItem{
		Title: " ", ProductServiceType: "广告投放", Description: "需要上海美业抖音投放",
		Evidence: []SupplyChainExtractionModelEvidence{
			{Field: "title", Quote: "上海美业", MessageRef: "hub:809"},
			{Field: "product_service_type", Quote: "上海美业", MessageRef: "hub:809"},
			{Field: "description", Quote: "上海美业", MessageRef: "hub:809"},
		},
	}
	blankBuyers := []SupplyChainExtractionModelItem{blank}
	if failure := supplyChainExtractionEvidenceValidationFailure(blankBuyers, nil, messages); !strings.Contains(failure, "invalid_material") {
		t.Fatalf("blank core material must fail validation before worker build: %q", failure)
	}
	controlQuote := SupplyChainExtractionModelItem{
		Title: "上海美业抖音投放", ProductServiceType: "广告投放", Description: "需要上海美业抖音投放",
		Evidence: []SupplyChainExtractionModelEvidence{
			{Field: "title", Quote: "上海美业", MessageRef: "hub:809"},
			{Field: "product_service_type", Quote: "上海美业", MessageRef: "hub:809"},
			{Field: "description", Quote: "需要上海美业\n抖音投放", MessageRef: "hub:809"},
		},
	}
	controlBuyers := []SupplyChainExtractionModelItem{controlQuote}
	supplyChainExtractionRepairEvidenceQuotes(controlBuyers, nil, messages)
	for _, evidence := range controlBuyers[0].Evidence {
		if !supplyChainTextValid(evidence.Quote) {
			t.Fatalf("control character quote must be repaired: %+v", controlBuyers[0].Evidence)
		}
	}
	if failure := supplyChainExtractionEvidenceValidationFailure(controlBuyers, nil, messages); failure != "" {
		t.Fatalf("control quote item must pass after repair: %q", failure)
	}
}
