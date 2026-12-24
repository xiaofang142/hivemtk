package repository_test

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

func supplyChainLeadMarkTestDatabase(t *testing.T) *gorm.DB {
	t.Helper()
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(previous)
	})
	database := testutil.NewTestDB(t,
		&model.Customer{},
		&model.MessageHub{},
		&model.SupplyChainItem{},
		&model.SupplyChainItemEvidence{},
		&model.SupplyChainTask{},
		&model.SupplyChainTaskItem{},
	)
	if database == nil {
		t.Fatal("test database unavailable")
	}
	return database
}

func TestSupplyChainLeadMarkRepositoryListsCandidatesBySystemMessageID(t *testing.T) {
	database := supplyChainLeadMarkTestDatabase(t)
	ctx71 := tenant.WithTenantID(context.Background(), 71)
	ctx72 := tenant.WithTenantID(context.Background(), 72)
	mustCreate := func(ctx context.Context, value any) {
		t.Helper()
		if err := database.WithContext(ctx).Create(value).Error; err != nil {
			t.Fatalf("seed fixture failed: %v", err)
		}
	}
	hub71 := model.MessageHub{
		TenantID: 71, GroupCode: "sagex", AccountID: "101", ConversationID: "conv-a",
		MsgID: "msg-a", Direction: "inbound", MsgType: "text", SenderID: "member-a",
	}
	hub72 := model.MessageHub{
		TenantID: 72, GroupCode: "sagex", AccountID: "101", ConversationID: "conv-72",
		MsgID: "msg-72", Direction: "inbound", MsgType: "text", SenderID: "member-72",
	}
	mustCreate(ctx71, &hub71)
	mustCreate(ctx72, &hub72)
	mustCreate(ctx71, &model.SupplyChainTask{
		ID: "task-a", TenantID: 71, EventID: "event-a",
		SystemMessageID: uint64(hub71.ID), ChannelAccountID: "101", Status: model.SupplyChainStatusComplete,
	})
	mustCreate(ctx72, &model.SupplyChainTask{
		ID: "task-other-tenant", TenantID: 72, EventID: "event-72",
		SystemMessageID: uint64(hub72.ID), ChannelAccountID: "101", Status: model.SupplyChainStatusComplete,
	})
	mustCreate(ctx72, &model.SupplyChainTask{
		ID: "task-shared-message", TenantID: 72, EventID: "event-shared",
		SystemMessageID: uint64(hub71.ID), ChannelAccountID: "101", Status: model.SupplyChainStatusComplete,
	})
	items := []model.SupplyChainItem{
		{ID: "item-b", TenantID: 71, CustomerID: "customer-b", Role: model.SupplyChainRoleSeller, SourceAccountID: "101"},
		{ID: "item-a", TenantID: 71, CustomerID: "customer-a", Role: model.SupplyChainRoleBuyer, SourceAccountID: "101"},
		{ID: "item-other-tenant", TenantID: 72, CustomerID: "customer-72", Role: model.SupplyChainRoleBuyer, SourceAccountID: "101"},
		{ID: "item-shared-message", TenantID: 72, CustomerID: "customer-72-shared", Role: model.SupplyChainRoleBuyer, SourceAccountID: "101"},
	}
	for index := range items {
		ctx := ctx71
		if items[index].TenantID == 72 {
			ctx = ctx72
		}
		mustCreate(ctx, &items[index])
	}
	mustCreate(ctx71, &model.SupplyChainTaskItem{TenantID: 71, TaskID: "task-a", Ordinal: 1, ItemID: "item-b"})
	mustCreate(ctx71, &model.SupplyChainTaskItem{TenantID: 71, TaskID: "task-a", Ordinal: 2, ItemID: "item-a"})
	mustCreate(ctx72, &model.SupplyChainTaskItem{TenantID: 72, TaskID: "task-other-tenant", Ordinal: 1, ItemID: "item-other-tenant"})
	mustCreate(ctx72, &model.SupplyChainTaskItem{TenantID: 72, TaskID: "task-shared-message", Ordinal: 1, ItemID: "item-shared-message"})
	leadMarkRepository := repository.NewSupplyChainLeadMarkRepositoryWithDB(database)
	rows, err := leadMarkRepository.ListSupplyChainLeadMarkCandidates(ctx71, 71, []int64{int64(hub71.ID)})
	if err != nil {
		t.Fatalf("list candidates failed: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("expected two tenant-scoped candidate rows, got %+v", rows)
	}
	expected := []repository.SupplyChainLeadMarkCandidateRow{
		{
			MessageHubID: int64(hub71.ID), TaskChannelAccountID: "101", ItemID: "item-a",
			ItemRole: model.SupplyChainRoleBuyer, ItemCustomerID: "customer-a", ItemSourceAccountID: "101",
		},
		{
			MessageHubID: int64(hub71.ID), TaskChannelAccountID: "101", ItemID: "item-b",
			ItemRole: model.SupplyChainRoleSeller, ItemCustomerID: "customer-b", ItemSourceAccountID: "101",
		},
	}
	for index, want := range expected {
		if rows[index] != want {
			t.Fatalf("candidate row %d mismatch: got %+v want %+v", index, rows[index], want)
		}
	}
	otherRows, err := leadMarkRepository.ListSupplyChainLeadMarkCandidates(ctx72, 72, []int64{int64(hub72.ID)})
	if err != nil {
		t.Fatalf("list other tenant candidates failed: %v", err)
	}
	if len(otherRows) != 1 || otherRows[0].ItemID != "item-other-tenant" {
		t.Fatalf("expected only other tenant candidate, got %+v", otherRows)
	}
	sharedMessageIDRows, err := leadMarkRepository.ListSupplyChainLeadMarkCandidates(ctx72, 72, []int64{int64(hub71.ID)})
	if err != nil {
		t.Fatalf("list shared message id candidates failed: %v", err)
	}
	if len(sharedMessageIDRows) != 1 || sharedMessageIDRows[0].ItemID != "item-shared-message" {
		t.Fatalf("tenant filter must isolate same system_message_id rows, got %+v", sharedMessageIDRows)
	}
}

func TestSupplyChainLeadMarkRepositoryRejectsInvalidScopeAndMessageHubIDs(t *testing.T) {
	database := supplyChainLeadMarkTestDatabase(t)
	leadMarkRepository := repository.NewSupplyChainLeadMarkRepositoryWithDB(database)
	validCtx := tenant.WithTenantID(context.Background(), 71)
	for _, invalid := range []struct {
		name     string
		ctx      context.Context
		tenantID uint
	}{
		{"nil context", nil, 71},
		{"missing tenant", context.Background(), 71},
		{"tenant mismatch", tenant.WithTenantID(context.Background(), 72), 71},
		{"system scope", tenant.WithSystemScope(validCtx), 71},
		{"zero tenant", validCtx, 0},
	} {
		t.Run(invalid.name, func(t *testing.T) {
			if _, err := leadMarkRepository.ListSupplyChainLeadMarkCandidates(invalid.ctx, invalid.tenantID, []int64{1}); !errors.Is(err, repository.ErrSupplyChainLeadMarkScopeInvalid) {
				t.Fatalf("list must reject invalid scope, got %v", err)
			}
			if _, err := leadMarkRepository.LoadSupplyChainLeadMarkMessageHubs(invalid.ctx, invalid.tenantID, []int64{1}); !errors.Is(err, repository.ErrSupplyChainLeadMarkScopeInvalid) {
				t.Fatalf("load hubs must reject invalid scope, got %v", err)
			}
			if _, err := leadMarkRepository.ResolveSupplyChainLeadMarkCustomer(invalid.ctx, invalid.tenantID, "item-1", "customer-1", "101"); !errors.Is(err, repository.ErrSupplyChainLeadMarkScopeInvalid) {
				t.Fatalf("resolve customer must reject invalid scope, got %v", err)
			}
		})
	}
	overLimit := make([]int64, repository.SupplyChainLeadMarkMessageHubIDLimit+1)
	for index := range overLimit {
		overLimit[index] = int64(index + 1)
	}
	for _, invalidIDs := range [][]int64{nil, {}, {0}, {-1}, overLimit} {
		if _, err := leadMarkRepository.ListSupplyChainLeadMarkCandidates(validCtx, 71, invalidIDs); !errors.Is(err, repository.ErrSupplyChainLeadMarkInputInvalid) {
			t.Fatalf("list must reject invalid IDs %v, got %v", invalidIDs, err)
		}
		if _, err := leadMarkRepository.LoadSupplyChainLeadMarkMessageHubs(validCtx, 71, invalidIDs); !errors.Is(err, repository.ErrSupplyChainLeadMarkInputInvalid) {
			t.Fatalf("load hubs must reject invalid IDs %v, got %v", invalidIDs, err)
		}
	}
	if _, err := leadMarkRepository.ResolveSupplyChainLeadMarkCustomer(validCtx, 71, "", "customer-1", "101"); !errors.Is(err, repository.ErrSupplyChainLeadMarkInputInvalid) {
		t.Fatalf("resolve customer must reject empty item ID, got %v", err)
	}
	if _, err := leadMarkRepository.ResolveSupplyChainLeadMarkCustomer(validCtx, 71, "item-1", "", "101"); !errors.Is(err, repository.ErrSupplyChainLeadMarkInputInvalid) {
		t.Fatalf("resolve customer must reject empty customer ID, got %v", err)
	}
	var nilRepository *repository.SupplyChainLeadMarkRepository
	if _, err := nilRepository.ListSupplyChainLeadMarkCandidates(validCtx, 71, []int64{1}); !errors.Is(err, repository.ErrSupplyChainLeadMarkScopeInvalid) {
		t.Fatalf("nil repository must fail closed, got %v", err)
	}
}

func TestSupplyChainLeadMarkRepositoryLoadsMessageHubsWithinTenant(t *testing.T) {
	database := supplyChainLeadMarkTestDatabase(t)
	ctx71 := tenant.WithTenantID(context.Background(), 71)
	ctx72 := tenant.WithTenantID(context.Background(), 72)
	hub71 := model.MessageHub{
		TenantID: 71, GroupCode: "sagex", AccountID: "101", ConversationID: "conv-a",
		MsgID: "msg-a", Direction: "inbound", MsgType: "text", SenderID: "member-a",
	}
	hub72 := model.MessageHub{
		TenantID: 72, GroupCode: "sagex", AccountID: "101", ConversationID: "conv-72",
		MsgID: "msg-72", Direction: "inbound", MsgType: "text", SenderID: "member-72",
	}
	if err := database.WithContext(ctx71).Create(&hub71).Error; err != nil {
		t.Fatalf("seed hub 71 failed: %v", err)
	}
	if err := database.WithContext(ctx72).Create(&hub72).Error; err != nil {
		t.Fatalf("seed hub 72 failed: %v", err)
	}
	leadMarkRepository := repository.NewSupplyChainLeadMarkRepositoryWithDB(database)
	hubs, err := leadMarkRepository.LoadSupplyChainLeadMarkMessageHubs(ctx71, 71, []int64{int64(hub71.ID), int64(hub72.ID)})
	if err != nil {
		t.Fatalf("load hubs failed: %v", err)
	}
	if len(hubs) != 1 {
		t.Fatalf("expected only tenant 71 hub, got %+v", hubs)
	}
	loaded, exists := hubs[int64(hub71.ID)]
	if !exists || loaded.TenantID != 71 || loaded.GroupCode != "sagex" || loaded.AccountID != "101" ||
		loaded.ConversationID != "conv-a" || loaded.MsgID != "msg-a" || loaded.SenderID != "member-a" ||
		loaded.Direction != "inbound" {
		t.Fatalf("loaded hub mismatch: %+v", loaded)
	}
}

func TestSupplyChainLeadMarkRepositoryResolvesCustomerForItem(t *testing.T) {
	database := supplyChainLeadMarkTestDatabase(t)
	ctx71 := tenant.WithTenantID(context.Background(), 71)
	customers := []model.Customer{
		{TenantID: 71, ID: "customer-a", UnifiedID: "qq:member-a", Name: "客户甲", SourceAccountID: "101"},
		{TenantID: 71, ID: "customer-primary", UnifiedID: "qq:legacy-member", Name: "历史客户", SourceAccountID: "101"},
		{TenantID: 72, ID: "customer-other", UnifiedID: "qq:member-other", Name: "跨租户客户", SourceAccountID: "101"},
	}
	for index := range customers {
		ctx := ctx71
		if customers[index].TenantID == 72 {
			ctx = tenant.WithTenantID(context.Background(), 72)
		}
		if err := database.WithContext(ctx).Create(&customers[index]).Error; err != nil {
			t.Fatalf("seed customer failed: %v", err)
		}
	}
	leadMarkRepository := repository.NewSupplyChainLeadMarkRepositoryWithDB(database)
	resolved, err := leadMarkRepository.ResolveSupplyChainLeadMarkCustomer(ctx71, 71, "item-a", "customer-a", "101")
	if err != nil || resolved == nil || resolved.ID != "customer-a" || resolved.Name != "客户甲" {
		t.Fatalf("direct customer resolution failed: customer=%+v err=%v", resolved, err)
	}
	resolved, err = leadMarkRepository.ResolveSupplyChainLeadMarkCustomer(ctx71, 71, "item-a", "legacy-member", "101")
	if err != nil || resolved == nil || resolved.ID != "customer-primary" {
		t.Fatalf("unified ID customer resolution failed: customer=%+v err=%v", resolved, err)
	}
	if _, err := leadMarkRepository.ResolveSupplyChainLeadMarkCustomer(ctx71, 71, "item-a", "missing-customer", "101"); !errors.Is(err, repository.ErrSupplyChainNotificationDetailForbidden) {
		t.Fatalf("missing customer must be forbidden, got %v", err)
	}
	if _, err := leadMarkRepository.ResolveSupplyChainLeadMarkCustomer(ctx71, 71, "item-a", "customer-other", "101"); !errors.Is(err, repository.ErrSupplyChainNotificationDetailForbidden) {
		t.Fatalf("cross-tenant customer must be forbidden, got %v", err)
	}
}
