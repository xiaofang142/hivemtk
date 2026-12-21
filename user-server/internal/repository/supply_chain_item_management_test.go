package repository_test

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/migration/migrations"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

func supplyChainManualItemTestDatabase(t *testing.T) *gorm.DB {
	t.Helper()
	database := supplyChainDraftTestDatabase(t)
	if err := migrations.NewSupplyChainMatchItemTriggersMigration(database).Up(tenant.WithTenantID(context.Background(), 1)); err != nil {
		t.Fatalf("应用手工条目撮合触发队列表迁移失败: %v", err)
	}
	return database
}

func supplyChainManualItemWrite() repository.SupplyChainManualItemWrite {
	return repository.SupplyChainManualItemWrite{
		Role: model.SupplyChainRoleBuyer, CustomerID: "customer-manual-1", SourceAccountID: "account-manual-1",
		Status: "review_required", Title: "采购合成钢材", ProductServiceType: "钢材", Description: "需要合成规格钢材",
		Specifications: map[string]string{"grade": "synthetic"}, QuantityDelivery: map[string]string{"quantity": "10"},
		LocationRemote: map[string]string{"city": "synthetic-city"}, Price: "1000", TimeWindow: "本周",
		Constraints: map[string]string{"hard": "delivery"}, StatusReason: "manual_entry",
		ActorID: "operator-7", OccurredAt: time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC),
		Evidence: []repository.SupplyChainManualEvidenceWrite{{Field: "title", Value: "人工录入采购合成钢材"}},
	}
}

func TestSupplyChainItemRepository_CreateManualItemWithManualEvidence(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	database := supplyChainManualItemTestDatabase(t)
	itemRepository := repository.NewSupplyChainItemRepositoryWithDB(database)
	ctx := tenant.WithTenantID(context.Background(), 81)
	item, err := itemRepository.CreateManualSupplyChainItem(ctx, 81, supplyChainManualItemWrite())
	if err != nil {
		t.Fatal(err)
	}
	if item.ID == "" || item.CurrentRevision != 1 || item.Status != "review_required" || item.Role != model.SupplyChainRoleBuyer {
		t.Fatalf("unexpected manual item: %+v", item)
	}
	var revision model.SupplyChainItemRevision
	if err := database.WithContext(ctx).Where("tenant_id = ? AND item_id = ? AND revision = ?", 81, item.ID, 1).First(&revision).Error; err != nil {
		t.Fatal(err)
	}
	if revision.ManualSource != "manual" || revision.StatusReason != "manual_entry" || revision.ExtractionTaskID != "" || revision.ModelVersion != "" || revision.ContentHash == "" {
		t.Fatalf("unexpected manual revision metadata: %+v", revision)
	}
	var evidence []model.SupplyChainItemEvidence
	if err := database.WithContext(ctx).Where("tenant_id = ? AND item_id = ? AND item_revision = ?", 81, item.ID, 1).Find(&evidence).Error; err != nil {
		t.Fatal(err)
	}
	if len(evidence) != 1 || evidence[0].SourceType != "manual" || evidence[0].AuthorID != "operator-7" || evidence[0].SystemMessageID != 0 || evidence[0].ChannelAccountID != "" || evidence[0].ConversationID != "" || evidence[0].ContentHash == "" {
		t.Fatalf("unexpected manual evidence: %+v", evidence)
	}
	var facts []model.SupplyChainKnowledgeFact
	if err := database.WithContext(ctx).Where("tenant_id = ? AND item_id = ?", 81, item.ID).Find(&facts).Error; err != nil || len(facts) != 1 || facts[0].SourceType != "manual" || facts[0].Field != "title" {
		t.Fatalf("unexpected manual knowledge fact: %+v err=%v", facts, err)
	}
	var events []model.SupplyChainProjectionEvent
	if err := database.WithContext(ctx).Where("tenant_id = ?", 81).Find(&events).Error; err != nil || len(events) != 2 {
		t.Fatalf("unexpected manual projection events: %+v err=%v", events, err)
	}
}

func TestSupplyChainItemRepository_AppendManualRevisionPreservesOriginalEvidence(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	database := supplyChainManualItemTestDatabase(t)
	itemRepository := repository.NewSupplyChainItemRepositoryWithDB(database)
	ctx := tenant.WithTenantID(context.Background(), 82)
	item, err := itemRepository.CreateManualSupplyChainItem(ctx, 82, supplyChainManualItemWrite())
	if err != nil {
		t.Fatal(err)
	}
	next := supplyChainManualItemWrite()
	next.Title = "采购合成钢材修订"
	next.Description = "需要合成规格钢材，数量改为二十"
	next.Status = "active"
	next.StatusReason = "manual_correction"
	next.ActorID = "operator-8"
	next.Evidence = []repository.SupplyChainManualEvidenceWrite{{Field: "description", Value: "人工修订数量为二十"}}
	updated, err := itemRepository.AppendManualSupplyChainRevision(ctx, 82, item.ID, next)
	if err != nil {
		t.Fatal(err)
	}
	if updated.ID != item.ID || updated.CurrentRevision != 2 || updated.Status != "active" || updated.Role != model.SupplyChainRoleBuyer {
		t.Fatalf("unexpected updated item: %+v", updated)
	}
	var revisions []model.SupplyChainItemRevision
	if err := database.WithContext(ctx).Where("tenant_id = ? AND item_id = ?", 82, item.ID).Order("revision ASC").Find(&revisions).Error; err != nil {
		t.Fatal(err)
	}
	if len(revisions) != 2 || revisions[0].Title != "采购合成钢材" || revisions[1].Title != "采购合成钢材修订" || revisions[1].ManualSource != "manual" || revisions[1].StatusReason != "manual_correction" {
		t.Fatalf("unexpected revisions: %+v", revisions)
	}
	var originalEvidence []model.SupplyChainItemEvidence
	if err := database.WithContext(ctx).Where("tenant_id = ? AND item_id = ? AND item_revision = ?", 82, item.ID, 1).Find(&originalEvidence).Error; err != nil {
		t.Fatal(err)
	}
	if len(originalEvidence) != 1 || originalEvidence[0].QuoteReference != "人工录入采购合成钢材" || originalEvidence[0].AuthorID != "operator-7" {
		t.Fatalf("original evidence was changed: %+v", originalEvidence)
	}
	var revisedEvidence []model.SupplyChainItemEvidence
	if err := database.WithContext(ctx).Where("tenant_id = ? AND item_id = ? AND item_revision = ?", 82, item.ID, 2).Find(&revisedEvidence).Error; err != nil {
		t.Fatal(err)
	}
	if len(revisedEvidence) != 1 || revisedEvidence[0].SourceType != "manual" || revisedEvidence[0].AuthorID != "operator-8" || revisedEvidence[0].SystemMessageID != 0 {
		t.Fatalf("unexpected revised evidence: %+v", revisedEvidence)
	}
}

func TestSupplyChainItemRepository_TransitionStatusCreatesTraceableManualRevision(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	database := supplyChainManualItemTestDatabase(t)
	itemRepository := repository.NewSupplyChainItemRepositoryWithDB(database)
	ctx := tenant.WithTenantID(context.Background(), 83)
	item, err := itemRepository.CreateManualSupplyChainItem(ctx, 83, supplyChainManualItemWrite())
	if err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{"active", "paused", "fulfilled", "reopened"} {
		nextStatus := status
		if status == "reopened" {
			nextStatus = "active"
		}
		updated, err := itemRepository.TransitionSupplyChainItemStatus(ctx, 83, item.ID, nextStatus, "status_"+status, "operator-9")
		if err != nil {
			t.Fatalf("transition to %s failed: %v", status, err)
		}
		if updated.Status != nextStatus {
			t.Fatalf("expected status %s, got %s", nextStatus, updated.Status)
		}
	}
	var revisions []model.SupplyChainItemRevision
	if err := database.WithContext(ctx).Where("tenant_id = ? AND item_id = ?", 83, item.ID).Order("revision ASC").Find(&revisions).Error; err != nil {
		t.Fatal(err)
	}
	if len(revisions) != 5 || revisions[4].StatusReason != "status_reopened" || revisions[4].ManualSource != "manual_status" {
		t.Fatalf("unexpected status revisions: %+v", revisions)
	}
	var statusEvidence []model.SupplyChainItemEvidence
	if err := database.WithContext(ctx).Where("tenant_id = ? AND item_id = ? AND item_revision = ? AND supported_field = ?", 83, item.ID, 5, "status").Find(&statusEvidence).Error; err != nil {
		t.Fatal(err)
	}
	if len(statusEvidence) != 1 || statusEvidence[0].SourceType != "manual" || statusEvidence[0].AuthorID != "operator-9" || statusEvidence[0].SystemMessageID != 0 {
		t.Fatalf("unexpected status evidence: %+v", statusEvidence)
	}
}

func TestSupplyChainItemRepository_EnforcesExpectedVersionAndLegalStatusTransitions(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	database := supplyChainManualItemTestDatabase(t)
	itemRepository := repository.NewSupplyChainItemRepositoryWithDB(database)
	ctx := tenant.WithTenantID(context.Background(), 85)
	item, err := itemRepository.CreateManualSupplyChainItem(ctx, 85, supplyChainManualItemWrite())
	if err != nil {
		t.Fatal(err)
	}
	staleAppend := supplyChainManualItemWrite()
	staleAppend.ExpectedVersion = 2
	if _, err := itemRepository.AppendManualSupplyChainRevision(ctx, 85, item.ID, staleAppend); err == nil {
		t.Fatal("stale append version must conflict")
	}
	validAppend := supplyChainManualItemWrite()
	validAppend.ExpectedVersion = 1
	validAppend.Status = "active"
	updated, err := itemRepository.AppendManualSupplyChainRevision(ctx, 85, item.ID, validAppend)
	if err != nil || updated.CurrentRevision != 2 || updated.Status != "active" {
		t.Fatalf("valid versioned append failed: item=%+v err=%v", updated, err)
	}
	versionedTransition, ok := itemRepository.(interface {
		TransitionSupplyChainItemStatusWithVersion(context.Context, uint, string, uint, string, string, string) (*model.SupplyChainItem, error)
	})
	if !ok {
		t.Fatal("repository must support versioned status transitions")
	}
	if _, err := versionedTransition.TransitionSupplyChainItemStatusWithVersion(ctx, 85, item.ID, 1, "paused", "stale", "operator-1"); err == nil {
		t.Fatal("stale transition version must conflict")
	}
	if _, err := versionedTransition.TransitionSupplyChainItemStatusWithVersion(ctx, 85, item.ID, 2, "paused", "pause", "operator-1"); err != nil {
		t.Fatalf("valid transition failed: %v", err)
	}
	if _, err := versionedTransition.TransitionSupplyChainItemStatusWithVersion(ctx, 85, item.ID, 3, "paused", "same", "operator-1"); err == nil {
		t.Fatal("same status transition must be rejected")
	}
	if _, err := versionedTransition.TransitionSupplyChainItemStatusWithVersion(ctx, 85, item.ID, 3, "archived", "archive", "operator-1"); err != nil {
		t.Fatalf("paused to archived should be allowed: %v", err)
	}
	if _, err := versionedTransition.TransitionSupplyChainItemStatusWithVersion(ctx, 85, item.ID, 4, "active", "restore archived", "operator-1"); err == nil {
		t.Fatal("archived item must not transition to active")
	}
}

func TestSupplyChainItemRepository_RejectsInvalidManualWritesAtomically(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	database := supplyChainManualItemTestDatabase(t)
	itemRepository := repository.NewSupplyChainItemRepositoryWithDB(database)
	ctx := tenant.WithTenantID(context.Background(), 84)
	for name, mutate := range map[string]func(*repository.SupplyChainManualItemWrite){
		"missing_actor":    func(write *repository.SupplyChainManualItemWrite) { write.ActorID = "" },
		"missing_evidence": func(write *repository.SupplyChainManualItemWrite) { write.Evidence = nil },
		"invalid_status":   func(write *repository.SupplyChainManualItemWrite) { write.Status = "bogus" },
		"missing_title":    func(write *repository.SupplyChainManualItemWrite) { write.Title = "" },
	} {
		write := supplyChainManualItemWrite()
		mutate(&write)
		if _, err := itemRepository.CreateManualSupplyChainItem(ctx, 84, write); err == nil {
			t.Fatalf("%s should be rejected", name)
		}
	}
	wrongTenant := tenant.WithTenantID(context.Background(), 85)
	if _, err := itemRepository.CreateManualSupplyChainItem(wrongTenant, 84, supplyChainManualItemWrite()); err == nil {
		t.Fatal("tenant mismatch should be rejected")
	}
	if _, err := itemRepository.CreateManualSupplyChainItem(tenant.WithSystemScope(ctx), 84, supplyChainManualItemWrite()); err == nil {
		t.Fatal("system scope should be rejected")
	}
	var itemCount int64
	if err := database.WithContext(ctx).Model(&model.SupplyChainItem{}).Where("tenant_id = ?", 84).Count(&itemCount).Error; err != nil {
		t.Fatal(err)
	}
	if itemCount != 0 {
		t.Fatalf("invalid manual writes created %d items", itemCount)
	}
	if _, err := itemRepository.AppendManualSupplyChainRevision(ctx, 84, "missing-item", supplyChainManualItemWrite()); err == nil {
		t.Fatal("missing item revision should be rejected")
	}
	if _, err := itemRepository.TransitionSupplyChainItemStatus(ctx, 84, "missing-item", "paused", "reason", "operator-9"); err == nil {
		t.Fatal("missing item transition should be rejected")
	}
	var revisionCount int64
	if err := database.WithContext(ctx).Model(&model.SupplyChainItemRevision{}).Where("tenant_id = ?", 84).Count(&revisionCount).Error; err != nil {
		t.Fatal(err)
	}
	if revisionCount != 0 {
		t.Fatalf("invalid manual writes created %d revisions", revisionCount)
	}
}

func TestSupplyChainItemRepository_StatusTransitionKeepsSubstantiveRevisionPinned(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	database := supplyChainManualItemTestDatabase(t)
	itemRepository := repository.NewSupplyChainItemRepositoryWithDB(database)
	ctx := tenant.WithTenantID(context.Background(), 86)
	item, err := itemRepository.CreateManualSupplyChainItem(ctx, 86, supplyChainManualItemWrite())
	if err != nil {
		t.Fatal(err)
	}
	if item.SubstantiveRevision != 1 {
		t.Fatalf("expected substantive revision 1 on create, got %d", item.SubstantiveRevision)
	}
	var firstRevision model.SupplyChainItemRevision
	if err := database.WithContext(ctx).Where("tenant_id = ? AND item_id = ? AND revision = ?", 86, item.ID, 1).First(&firstRevision).Error; err != nil {
		t.Fatal(err)
	}
	if firstRevision.SubstantiveHash == "" {
		t.Fatal("first revision must carry substantive hash")
	}

	updated, err := itemRepository.TransitionSupplyChainItemStatus(ctx, 86, item.ID, "active", "status_active", "operator-9")
	if err != nil {
		t.Fatal(err)
	}
	if updated.SubstantiveRevision != 1 {
		t.Fatalf("status-only transition must keep substantive revision pinned, got %d", updated.SubstantiveRevision)
	}
	var secondRevision model.SupplyChainItemRevision
	if err := database.WithContext(ctx).Where("tenant_id = ? AND item_id = ? AND revision = ?", 86, item.ID, 2).First(&secondRevision).Error; err != nil {
		t.Fatal(err)
	}
	if secondRevision.SubstantiveHash != firstRevision.SubstantiveHash {
		t.Fatalf("status-only revision must reuse substantive hash: %s vs %s", secondRevision.SubstantiveHash, firstRevision.SubstantiveHash)
	}

	substantiveAppend := supplyChainManualItemWrite()
	substantiveAppend.ExpectedVersion = updated.CurrentRevision
	substantiveAppend.Status = "active"
	substantiveAppend.Title = "采购合成钢材（加急）"
	substantiveAppend.Price = "每吨人民币9000元"
	appended, err := itemRepository.AppendManualSupplyChainRevision(ctx, 86, item.ID, substantiveAppend)
	if err != nil {
		t.Fatal(err)
	}
	if appended.SubstantiveRevision != 3 || appended.CurrentRevision != 3 {
		t.Fatalf("substantive append must advance both pointers, got substantive=%d current=%d", appended.SubstantiveRevision, appended.CurrentRevision)
	}

	nonSubstantiveAppend := substantiveAppend
	nonSubstantiveAppend.ExpectedVersion = appended.CurrentRevision
	nonSubstantiveAppend.Title = "采购合成钢材（加急） "
	reAppended, err := itemRepository.AppendManualSupplyChainRevision(ctx, 86, item.ID, nonSubstantiveAppend)
	if err != nil {
		t.Fatal(err)
	}
	if reAppended.SubstantiveRevision != 3 || reAppended.CurrentRevision != 4 {
		t.Fatalf("whitespace-only append must not advance substantive pointer, got substantive=%d current=%d", reAppended.SubstantiveRevision, reAppended.CurrentRevision)
	}
}
