package repository_test

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/migration/migrations"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestSupplyChainProjectionWorker_MaterializesItemAndCustomerProjection(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	const tenantID uint = 77
	database := testutil.NewTestDB(t,
		&model.SupplyChainItem{}, &model.SupplyChainItemRevision{}, &model.SupplyChainItemEvidence{},
		&model.SupplyChainKnowledgeFact{}, &model.SupplyChainProjectionEvent{},
		&model.SupplyChainItemProjection{}, &model.SupplyChainCustomerProfileProjection{},
	)
	ctx := tenant.WithTenantID(context.Background(), tenantID)
	if err := migrations.NewSupplyChainMigration(database).Up(ctx); err != nil {
		t.Fatal(err)
	}
	validFrom := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	validUntil := time.Date(2027, 1, 18, 0, 0, 0, 0, time.UTC)
	item := model.SupplyChainItem{ID: "projection-item", TenantID: tenantID, CustomerID: "projection-customer", Role: model.SupplyChainRoleBuyer, SourceAccountID: "projection-account", PrincipalType: "self", Status: model.SupplyChainStatusActive, CurrentRevision: 1, ValidFrom: &validFrom, ValidUntil: &validUntil}
	if err := database.WithContext(ctx).Create(&item).Error; err != nil {
		t.Fatal(err)
	}
	revision := model.SupplyChainItemRevision{TenantID: tenantID, ItemID: item.ID, Revision: 1, Title: "抖音信息流投放", ProductServiceType: "抖音投流", Description: "上海美业预算八千元", SpecificationsJSON: `{"投放地区":"上海","素材":"口播"}`, PriceJSON: `{"status":"budget","min_amount":"6000","max_amount":"8000","currency":"CNY","unit":"项目"}`, TimeWindowJSON: `{"start":"2026-12-20T00:00:00Z","end":"2026-12-28T00:00:00Z"}`, LocationRemoteJSON: `{"location":"上海","delivery_mode":"onsite_required"}`, ConstraintsJSON: `{}`, ContentHash: "projection-hash", ModelVersion: "synthetic-model-v1"}
	if err := database.WithContext(ctx).Create(&revision).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Create(&model.SupplyChainKnowledgeFact{TenantID: tenantID, CustomerID: item.CustomerID, ItemID: item.ID, ItemRevision: 1, EvidenceID: "projection-evidence", Field: "description", Value: "上海美业预算八千元", SourceType: "system_message"}).Error; err != nil {
		t.Fatal(err)
	}
	events := []model.SupplyChainProjectionEvent{
		{TenantID: tenantID, EventKey: "item-index:projection-item:1", Kind: "item_index", AggregateType: "item", AggregateID: item.ID, AggregateRevision: 1, Status: "pending"},
		{TenantID: tenantID, EventKey: "customer-profile:projection-customer:projection-item:1", Kind: "customer_profile", AggregateType: "customer", AggregateID: item.CustomerID, AggregateRevision: 1, Status: "pending"},
	}
	if err := database.WithContext(ctx).Create(&events).Error; err != nil {
		t.Fatal(err)
	}
	projectionRepository := repository.NewSupplyChainProjectionRepositoryWithDB(database)
	report, err := projectionRepository.ProcessPendingSupplyChainProjectionEvents(ctx, tenantID, time.Now().UTC(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if report.Processed != 2 || report.Succeeded != 2 || report.Failed != 0 {
		var debugEvents []model.SupplyChainProjectionEvent
		_ = database.WithContext(ctx).Where("tenant_id = ?", tenantID).Find(&debugEvents).Error
		t.Fatalf("unexpected projection report: %+v events=%+v", report, debugEvents)
	}
	var stored model.SupplyChainItemProjection
	if err := database.WithContext(ctx).Where("tenant_id = ? AND item_id = ?", tenantID, item.ID).First(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Revision != 1 || stored.Role != model.SupplyChainRoleBuyer || stored.Status != model.SupplyChainStatusActive ||
		stored.CustomerID != item.CustomerID || stored.SourceAccountID != item.SourceAccountID ||
		stored.PriceStatus != "budget" || stored.Currency != "CNY" || stored.MinAmount != "6000" || stored.MaxAmount != "8000" ||
		stored.Unit != "项目" || stored.EvidenceCount != 1 || stored.LocationText == "" || stored.SpecificationText == "" ||
		!supplyChainProjectionTestContains(stored.KeywordText, "抖音信息流投放") || !supplyChainProjectionTestContains(stored.KeywordText, "上海") {
		t.Fatalf("projection mismatch: %+v", stored)
	}
	var profile model.SupplyChainCustomerProfileProjection
	if err := database.WithContext(ctx).Where("tenant_id = ? AND customer_id = ?", tenantID, item.CustomerID).First(&profile).Error; err != nil {
		t.Fatal(err)
	}
	if profile.ItemCount != 1 || profile.BuyerCount != 1 || profile.SellerCount != 0 || profile.ActiveCount != 1 ||
		!supplyChainProjectionTestContains(profile.KeywordText, "上海") || profile.SummaryJSON == "" {
		t.Fatalf("customer profile mismatch: %+v", profile)
	}
	second, err := projectionRepository.ProcessPendingSupplyChainProjectionEvents(ctx, tenantID, time.Now().UTC(), 10)
	if err != nil || second.Processed != 0 {
		t.Fatalf("processed events must not repeat: report=%+v err=%v", second, err)
	}
}

func TestSupplyChainProjectionWorker_StaleEventDoesNotOverwriteAndFailuresStop(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	const tenantID uint = 78
	database := testutil.NewTestDB(t,
		&model.SupplyChainItem{}, &model.SupplyChainItemRevision{}, &model.SupplyChainItemEvidence{},
		&model.SupplyChainKnowledgeFact{}, &model.SupplyChainProjectionEvent{},
		&model.SupplyChainItemProjection{}, &model.SupplyChainCustomerProfileProjection{},
	)
	ctx := tenant.WithTenantID(context.Background(), tenantID)
	if err := migrations.NewSupplyChainMigration(database).Up(ctx); err != nil {
		t.Fatal(err)
	}
	item := model.SupplyChainItem{ID: "stale-item", TenantID: tenantID, CustomerID: "stale-customer", Role: model.SupplyChainRoleSeller, SourceAccountID: "stale-account", Status: model.SupplyChainStatusActive, CurrentRevision: 2}
	if err := database.WithContext(ctx).Create(&item).Error; err != nil {
		t.Fatal(err)
	}
	revisions := []model.SupplyChainItemRevision{
		{TenantID: tenantID, ItemID: item.ID, Revision: 1, Title: "旧标题", ProductServiceType: "服务", Description: "旧描述", SpecificationsJSON: "{}", PriceJSON: `{"raw":"旧价"}`, TimeWindowJSON: "{}", LocationRemoteJSON: "{}", ConstraintsJSON: "{}"},
		{TenantID: tenantID, ItemID: item.ID, Revision: 2, Title: "新标题", ProductServiceType: "服务", Description: "新描述", SpecificationsJSON: "{}", PriceJSON: `{"raw":"新价"}`, TimeWindowJSON: "{}", LocationRemoteJSON: "{}", ConstraintsJSON: "{}"},
	}
	if err := database.WithContext(ctx).Create(&revisions).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Create(&model.SupplyChainItemProjection{TenantID: tenantID, ItemID: item.ID, Revision: 2, CustomerID: item.CustomerID, Role: item.Role, SourceAccountID: item.SourceAccountID, Status: item.Status, KeywordText: "新标题"}).Error; err != nil {
		t.Fatal(err)
	}
	events := []model.SupplyChainProjectionEvent{
		{TenantID: tenantID, EventKey: "item-index:stale-item:1", Kind: "item_index", AggregateType: "item", AggregateID: item.ID, AggregateRevision: 1, Status: "pending"},
		{TenantID: tenantID, EventKey: "item-index:missing-item:1", Kind: "item_index", AggregateType: "item", AggregateID: "missing-item", AggregateRevision: 1, Status: "pending"},
	}
	if err := database.WithContext(ctx).Create(&events).Error; err != nil {
		t.Fatal(err)
	}
	projectionRepository := repository.NewSupplyChainProjectionRepositoryWithDB(database)
	report, err := projectionRepository.ProcessPendingSupplyChainProjectionEvents(ctx, tenantID, time.Now().UTC(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if report.Processed != 2 || report.Succeeded != 1 || report.Failed != 1 {
		t.Fatalf("unexpected stale/failure report: %+v", report)
	}
	var stored model.SupplyChainItemProjection
	if err := database.WithContext(ctx).Where("tenant_id = ? AND item_id = ?", tenantID, item.ID).First(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Revision != 2 || stored.KeywordText != "新标题" {
		t.Fatalf("stale event must not downgrade projection: %+v", stored)
	}
	var failedEvent model.SupplyChainProjectionEvent
	if err := database.WithContext(ctx).Where("tenant_id = ? AND aggregate_id = ?", tenantID, "missing-item").First(&failedEvent).Error; err != nil {
		t.Fatal(err)
	}
	if failedEvent.Status != "failed" || failedEvent.Attempts != 1 || failedEvent.LastError == "" {
		t.Fatalf("missing projection target must be visible failed event: %+v", failedEvent)
	}
	eventsCount, err := projectionRepository.RebuildSupplyChainProjections(ctx, tenantID, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if eventsCount != 2 {
		t.Fatalf("rebuild must enqueue item and customer profile events, got %d", eventsCount)
	}
	rebuilt, err := projectionRepository.ProcessPendingSupplyChainProjectionEvents(ctx, tenantID, time.Now().UTC(), 10)
	if err != nil || rebuilt.Processed != 2 {
		t.Fatalf("rebuilt events must process: report=%+v err=%v", rebuilt, err)
	}
}

func supplyChainProjectionTestContains(value, fragment string) bool {
	for index := 0; index+len(fragment) <= len(value); index++ {
		if value[index:index+len(fragment)] == fragment {
			return true
		}
	}
	return false
}

func TestSupplyChainProjectionWorkerCanonicalizesMergedCustomerAndHidesDeleted(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	const tenantID uint = 79
	database := testutil.NewTestDB(t,
		&model.Customer{},
		&model.SupplyChainItem{}, &model.SupplyChainItemRevision{}, &model.SupplyChainItemEvidence{},
		&model.SupplyChainKnowledgeFact{}, &model.SupplyChainProjectionEvent{},
		&model.SupplyChainItemProjection{}, &model.SupplyChainCustomerProfileProjection{},
	)
	ctx := tenant.WithTenantID(context.Background(), tenantID)
	if err := migrations.NewSupplyChainMigration(database).Up(ctx); err != nil {
		t.Fatal(err)
	}
	create := func(row any) {
		t.Helper()
		if err := database.WithContext(ctx).Create(row).Error; err != nil {
			t.Fatalf("seed fixture failed: %v", err)
		}
	}
	create(&model.Customer{TenantID: tenantID, ID: "proj-primary-79", UnifiedID: "proj:primary:79", Name: "合并主客户", SourceAccountID: "acct-79"})
	create(&model.Customer{TenantID: tenantID, ID: "proj-secondary-79", UnifiedID: "proj:secondary:79", Name: "合并副客户", SourceAccountID: "acct-79", MergedIntoID: "proj-primary-79"})
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, "proj-secondary-79").Delete(&model.Customer{}).Error; err != nil {
		t.Fatal(err)
	}
	create(&model.Customer{TenantID: tenantID, ID: "proj-deleted-79", UnifiedID: "proj:deleted:79", Name: "已删除客户", SourceAccountID: "acct-79"})
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, "proj-deleted-79").Delete(&model.Customer{}).Error; err != nil {
		t.Fatal(err)
	}
	items := []model.SupplyChainItem{
		{ID: "proj-item-primary", TenantID: tenantID, CustomerID: "proj-primary-79", Role: model.SupplyChainRoleBuyer, SourceAccountID: "acct-79", Status: model.SupplyChainStatusActive, CurrentRevision: 1},
		{ID: "proj-item-merged", TenantID: tenantID, CustomerID: "proj-secondary-79", Role: model.SupplyChainRoleBuyer, SourceAccountID: "acct-79", Status: model.SupplyChainStatusActive, CurrentRevision: 1},
		{ID: "proj-item-deleted", TenantID: tenantID, CustomerID: "proj-deleted-79", Role: model.SupplyChainRoleBuyer, SourceAccountID: "acct-79", Status: model.SupplyChainStatusActive, CurrentRevision: 1},
	}
	for index := range items {
		create(&items[index])
		create(&model.SupplyChainItemRevision{
			TenantID: tenantID, ItemID: items[index].ID, Revision: 1,
			Title: "投影条目" + items[index].ID, ProductServiceType: "投流", Description: "投影描述",
			SpecificationsJSON: `{}`, PriceJSON: `{"raw":"1000"}`, TimeWindowJSON: `{}`, LocationRemoteJSON: `{}`, ConstraintsJSON: `{}`,
		})
		create(&model.SupplyChainProjectionEvent{
			TenantID: tenantID, EventKey: "item-index:" + items[index].ID + ":1",
			Kind: "item_index", AggregateType: "item", AggregateID: items[index].ID,
			AggregateRevision: 1, Status: "pending",
		})
	}
	create(&model.SupplyChainProjectionEvent{
		TenantID: tenantID, EventKey: "customer-profile-merged:proj-secondary-79",
		Kind: "customer_profile", AggregateType: "customer", AggregateID: "proj-secondary-79",
		AggregateRevision: 1, Status: "pending",
	})
	projectionRepository := repository.NewSupplyChainProjectionRepositoryWithDB(database)
	report, err := projectionRepository.ProcessPendingSupplyChainProjectionEvents(ctx, tenantID, time.Now().UTC(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if report.Processed != 4 || report.Succeeded != 4 || report.Failed != 0 {
		t.Fatalf("unexpected projection report: %+v", report)
	}
	var stored []model.SupplyChainItemProjection
	if err := database.WithContext(ctx).Where("tenant_id = ?", tenantID).Order("item_id ASC").Find(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if len(stored) != 2 {
		t.Fatalf("deleted customer item projection must be absent, got %+v", stored)
	}
	for _, projection := range stored {
		if projection.CustomerID != "proj-primary-79" {
			t.Fatalf("merged item projection must use canonical customer, got %+v", projection)
		}
	}
	var primaryProfile model.SupplyChainCustomerProfileProjection
	if err := database.WithContext(ctx).Where("tenant_id = ? AND customer_id = ?", tenantID, "proj-primary-79").First(&primaryProfile).Error; err != nil {
		t.Fatal(err)
	}
	if primaryProfile.ItemCount != 2 || primaryProfile.BuyerCount != 2 || primaryProfile.ActiveCount != 2 {
		t.Fatalf("canonical customer profile must aggregate merged items once: %+v", primaryProfile)
	}
	var secondaryProfiles int64
	if err := database.WithContext(ctx).Model(&model.SupplyChainCustomerProfileProjection{}).
		Where("tenant_id = ? AND customer_id = ?", tenantID, "proj-secondary-79").Count(&secondaryProfiles).Error; err != nil {
		t.Fatal(err)
	}
	if secondaryProfiles != 0 {
		t.Fatalf("merged secondary profile must be invalidated, got %d", secondaryProfiles)
	}
}
