package service

import (
	"testing"

	"hivemtk-user/internal/model"
)

func TestSupplyChainWorkerExistingSemanticItemLookup(t *testing.T) {
	fixture := newSupplyChainWorkerFixture(t, "task-existing-lookup")
	item := SupplyChainExtractionModelItem{
		Title: "合金部件采购", ProductServiceType: "合金部件", Description: "需要一百件合金部件",
		Evidence: []SupplyChainExtractionModelEvidence{
			workerModelEvidence("title", "合金部件"), workerModelEvidence("product_service_type", "合金部件"),
			workerModelEvidence("description", "需要一百件合金部件"),
		},
	}
	modelStub := &supplyChainWorkerModelStub{outputs: []SupplyChainExtractionModelOutput{{
		ModelVersion: "synthetic-model-v1", Buyers: []SupplyChainExtractionModelItem{item}, Sellers: []SupplyChainExtractionModelItem{},
	}}}
	worker := fixture.worker(modelStub, nil, nil)
	result, err := worker.RunSupplyChainExtractionTaskOnce(fixture.ctx, supplyChainWorkerTenantID, fixture.taskID)
	if err != nil || result == nil || result.ItemCount != 1 {
		t.Fatalf("base extraction failed: result=%+v err=%v", result, err)
	}
	rows, lookupErr := worker.taskRepository.ListSupplyChainExistingSemanticItems(fixture.ctx, supplyChainWorkerTenantID, supplyChainWorkerCustomerID, model.SupplyChainRoleBuyer, supplyChainWorkerAccountID)
	if lookupErr != nil {
		t.Fatalf("lookup existing items failed: %v", lookupErr)
	}
	if len(rows) != 1 || rows[0].ItemID != result.ItemIDs[0] || rows[0].ConversationID != fixture.hub.ConversationID || rows[0].Title == "" {
		t.Fatalf("existing lookup mismatch: rows=%+v", rows)
	}
	loaded := worker.loadExistingSemanticItems(fixture.ctx, supplyChainWorkerTenantID, &fixture.hub)
	if len(loaded) != 1 || loaded[0].ConversationID != fixture.hub.ConversationID {
		t.Fatalf("worker existing semantic items mismatch: %+v", loaded)
	}
}
