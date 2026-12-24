package repository_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

func supplyChainCustomerResolutionTestDatabase(t *testing.T) *gorm.DB {
	t.Helper()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	database := testutil.NewTestDB(t,
		&model.Customer{},
		&model.MessageHub{},
		&model.SupplyChainItem{},
		&model.SupplyChainItemEvidence{},
	)
	if database == nil {
		t.Fatal("test database unavailable")
	}
	return database
}

func TestSupplyChainCustomerResolutionResolvesMergedChains(t *testing.T) {
	database := supplyChainCustomerResolutionTestDatabase(t)
	ctx := tenant.WithTenantID(context.Background(), 81)
	createCustomer := func(customer model.Customer) {
		t.Helper()
		if err := database.WithContext(ctx).Create(&customer).Error; err != nil {
			t.Fatalf("seed customer failed: %v", err)
		}
	}
	softDelete := func(customerID string) {
		t.Helper()
		if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", 81, customerID).Delete(&model.Customer{}).Error; err != nil {
			t.Fatalf("soft delete customer failed: %v", err)
		}
	}
	primary := model.Customer{TenantID: 81, ID: "res-primary", UnifiedID: "res:primary", Name: "主客户", SourceAccountID: "acc-1"}
	secondary := model.Customer{TenantID: 81, ID: "res-secondary", UnifiedID: "res:secondary", Name: "副客户", SourceAccountID: "acc-2", MergedIntoID: primary.ID}
	createCustomer(primary)
	createCustomer(secondary)
	softDelete(secondary.ID)
	resolved, err := repository.ResolveSupplyChainCustomerByID(ctx, database, 81, secondary.ID)
	if err != nil || resolved == nil || resolved.ID != primary.ID || resolved.Name != primary.Name {
		t.Fatalf("single hop merge must resolve to primary, got %+v err=%v", resolved, err)
	}
	resolved, err = repository.ResolveSupplyChainCustomerByID(ctx, database, 81, primary.ID)
	if err != nil || resolved == nil || resolved.ID != primary.ID {
		t.Fatalf("primary customer must remain canonical, got %+v err=%v", resolved, err)
	}
	hopA := model.Customer{TenantID: 81, ID: "res-hop-a", UnifiedID: "res:hop-a", Name: "甲", MergedIntoID: "res-hop-b"}
	hopB := model.Customer{TenantID: 81, ID: "res-hop-b", UnifiedID: "res:hop-b", Name: "乙", MergedIntoID: primary.ID}
	createCustomer(hopA)
	createCustomer(hopB)
	softDelete(hopA.ID)
	softDelete(hopB.ID)
	resolved, err = repository.ResolveSupplyChainCustomerByID(ctx, database, 81, hopA.ID)
	if err != nil || resolved == nil || resolved.ID != primary.ID {
		t.Fatalf("multi hop merge must resolve to terminal primary, got %+v err=%v", resolved, err)
	}
	resolved, err = repository.ResolveSupplyChainCustomerForItem(ctx, database, 81, "res-item", hopA.ID, "acc-1")
	if err != nil || resolved == nil || resolved.ID != primary.ID {
		t.Fatalf("item resolution must resolve merged customer to primary, got %+v err=%v", resolved, err)
	}
}

func TestSupplyChainCustomerResolutionFailsClosedOnInvalidChains(t *testing.T) {
	database := supplyChainCustomerResolutionTestDatabase(t)
	ctx := tenant.WithTenantID(context.Background(), 82)
	otherTenantCtx := tenant.WithTenantID(context.Background(), 83)
	createCustomer := func(rowCtx context.Context, customer model.Customer) {
		t.Helper()
		if err := database.WithContext(rowCtx).Create(&customer).Error; err != nil {
			t.Fatalf("seed customer failed: %v", err)
		}
	}
	createCustomer(ctx, model.Customer{TenantID: 82, ID: "cycle-a", UnifiedID: "cycle:a", Name: "甲", MergedIntoID: "cycle-b"})
	createCustomer(ctx, model.Customer{TenantID: 82, ID: "cycle-b", UnifiedID: "cycle:b", Name: "乙", MergedIntoID: "cycle-a"})
	if _, err := repository.ResolveSupplyChainCustomerByID(ctx, database, 82, "cycle-a"); !errors.Is(err, repository.ErrSupplyChainNotificationDetailForbidden) ||
		!errors.Is(err, repository.ErrSupplyChainCustomerResolutionInvalid) {
		t.Fatalf("cycle must fail closed, got %v", err)
	}
	createCustomer(ctx, model.Customer{TenantID: 82, ID: "depth-8-primary", UnifiedID: "depth:8:primary", Name: "八跳主", MergedIntoID: ""})
	previousID := "depth-8-primary"
	for index := 7; index >= 0; index-- {
		currentID := fmt.Sprintf("depth-node-%d", index)
		createCustomer(ctx, model.Customer{TenantID: 82, ID: currentID, UnifiedID: "depth:node:" + currentID, Name: currentID, MergedIntoID: previousID})
		previousID = currentID
	}
	resolved, err := repository.ResolveSupplyChainCustomerByID(ctx, database, 82, "depth-node-0")
	if err != nil || resolved == nil || resolved.ID != "depth-8-primary" {
		t.Fatalf("eight hop chain must resolve, got %+v err=%v", resolved, err)
	}
	createCustomer(ctx, model.Customer{TenantID: 82, ID: "depth-9-primary", UnifiedID: "depth:9:primary", Name: "九跳主", MergedIntoID: ""})
	previousID = "depth-9-primary"
	for index := 8; index >= 0; index-- {
		currentID := fmt.Sprintf("depth-nine-node-%d", index)
		createCustomer(ctx, model.Customer{TenantID: 82, ID: currentID, UnifiedID: "depth:nine:" + currentID, Name: currentID, MergedIntoID: previousID})
		previousID = currentID
	}
	if _, err := repository.ResolveSupplyChainCustomerByID(ctx, database, 82, "depth-nine-node-0"); !errors.Is(err, repository.ErrSupplyChainNotificationDetailForbidden) ||
		!errors.Is(err, repository.ErrSupplyChainCustomerResolutionInvalid) {
		t.Fatalf("over depth chain must fail closed, got %v", err)
	}
	createCustomer(ctx, model.Customer{TenantID: 82, ID: "deleted-primary", UnifiedID: "deleted:primary", Name: "已删除主", MergedIntoID: ""})
	createCustomer(ctx, model.Customer{TenantID: 82, ID: "deleted-secondary", UnifiedID: "deleted:secondary", Name: "已删除副", MergedIntoID: "deleted-primary"})
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", 82, "deleted-primary").Delete(&model.Customer{}).Error; err != nil {
		t.Fatalf("soft delete primary failed: %v", err)
	}
	if _, err := repository.ResolveSupplyChainCustomerByID(ctx, database, 82, "deleted-secondary"); !errors.Is(err, repository.ErrSupplyChainNotificationDetailForbidden) ||
		!errors.Is(err, repository.ErrSupplyChainCustomerDeleted) {
		t.Fatalf("soft deleted terminal must fail closed, got %v", err)
	}
	if _, err := repository.ResolveSupplyChainCustomerByID(ctx, database, 82, "deleted-primary"); !errors.Is(err, repository.ErrSupplyChainCustomerDeleted) {
		t.Fatalf("direct soft deleted customer must fail closed, got %v", err)
	}
	createCustomer(otherTenantCtx, model.Customer{TenantID: 83, ID: "cross-tenant-primary", UnifiedID: "cross:primary", Name: "跨租户主", MergedIntoID: ""})
	createCustomer(ctx, model.Customer{TenantID: 82, ID: "cross-tenant-secondary", UnifiedID: "cross:secondary", Name: "跨租户副", MergedIntoID: "cross-tenant-primary"})
	if _, err := repository.ResolveSupplyChainCustomerByID(ctx, database, 82, "cross-tenant-secondary"); !errors.Is(err, repository.ErrSupplyChainNotificationDetailForbidden) ||
		!errors.Is(err, repository.ErrSupplyChainCustomerResolutionInvalid) {
		t.Fatalf("cross tenant merge target must fail closed, got %v", err)
	}
	createCustomer(ctx, model.Customer{TenantID: 82, ID: "empty-name-primary", UnifiedID: "empty:primary", Name: " ", MergedIntoID: ""})
	createCustomer(ctx, model.Customer{TenantID: 82, ID: "empty-name-secondary", UnifiedID: "empty:secondary", Name: "有名副", MergedIntoID: "empty-name-primary"})
	if _, err := repository.ResolveSupplyChainCustomerByID(ctx, database, 82, "empty-name-secondary"); !errors.Is(err, repository.ErrSupplyChainNotificationDetailForbidden) ||
		!errors.Is(err, repository.ErrSupplyChainCustomerResolutionInvalid) {
		t.Fatalf("unnamed canonical customer must fail closed, got %v", err)
	}
}

func TestSupplyChainCustomerResolutionSupportsLegacyIdentifiersAndEvidenceFallback(t *testing.T) {
	database := supplyChainCustomerResolutionTestDatabase(t)
	ctx := tenant.WithTenantID(context.Background(), 84)
	create := func(row any) {
		t.Helper()
		if err := database.WithContext(ctx).Create(row).Error; err != nil {
			t.Fatalf("seed fixture failed: %v", err)
		}
	}
	create(&model.Customer{TenantID: 84, ID: "legacy-primary", UnifiedID: "douyin:legacy-sender", Name: "历史主客户", SourceAccountID: "acc-legacy"})
	resolved, err := repository.ResolveSupplyChainCustomerByID(ctx, database, 84, "legacy-sender")
	if err != nil || resolved == nil || resolved.ID != "legacy-primary" {
		t.Fatalf("unified suffix fallback must resolve canonical customer, got %+v err=%v", resolved, err)
	}
	create(&model.Customer{TenantID: 84, ID: "suffix-primary", UnifiedID: "suffix:primary", Name: "后缀主", SourceAccountID: "acc-suffix"})
	create(&model.Customer{TenantID: 84, ID: "suffix-secondary", UnifiedID: "qq:suffix-sender", Name: "后缀副", SourceAccountID: "acc-suffix", MergedIntoID: "suffix-primary"})
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", 84, "suffix-secondary").Delete(&model.Customer{}).Error; err != nil {
		t.Fatalf("soft delete suffix secondary failed: %v", err)
	}
	resolved, err = repository.ResolveSupplyChainCustomerByID(ctx, database, 84, "suffix-sender")
	if err != nil || resolved == nil || resolved.ID != "suffix-primary" {
		t.Fatalf("merged unified suffix candidate must resolve canonical primary, got %+v err=%v", resolved, err)
	}
	create(&model.Customer{TenantID: 84, ID: "evidence-primary", UnifiedID: "evidence:primary", Name: "证据主", SourceAccountID: "acc-evidence"})
	create(&model.Customer{
		TenantID: 84, ID: "evidence-secondary", UnifiedID: "evidence:secondary", Name: "证据副", SourceAccountID: "acc-evidence",
		SourceChannel: "wechat", SourceConversationID: "conv-evidence", SourceMessageID: "msg-evidence", MergedIntoID: "evidence-primary",
	})
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", 84, "evidence-secondary").Delete(&model.Customer{}).Error; err != nil {
		t.Fatalf("soft delete evidence secondary failed: %v", err)
	}
	hub := model.MessageHub{
		TenantID: 84, GroupCode: "wechat", AccountID: "acc-evidence", ConversationID: "conv-evidence",
		MsgID: "msg-evidence", Direction: "inbound", SenderID: "sender-evidence",
	}
	create(&hub)
	create(&model.SupplyChainItem{ID: "evidence-item", TenantID: 84, CustomerID: "legacy-raw-customer-id", Role: model.SupplyChainRoleBuyer, SourceAccountID: "acc-evidence", Status: model.SupplyChainStatusActive, CurrentRevision: 1})
	create(&model.SupplyChainItemEvidence{ID: "evidence-row", TenantID: 84, ItemID: "evidence-item", ItemRevision: 1, SourceType: "system_message", ChannelAccountID: "acc-evidence", ConversationID: "conv-evidence", SystemMessageID: uint64(hub.ID), AuthorID: "sender-evidence", SupportedField: "title", QuoteReference: "raw"})
	resolved, err = repository.ResolveSupplyChainCustomerForItem(ctx, database, 84, "evidence-item", "legacy-raw-customer-id", "acc-evidence")
	if err != nil || resolved == nil || resolved.ID != "evidence-primary" {
		t.Fatalf("item evidence fallback must resolve canonical primary, got %+v err=%v", resolved, err)
	}
	create(&model.Customer{TenantID: 84, ID: "conversation-primary", UnifiedID: "personal_wx_v2:hashed-sender", Name: "会话主", SourceAccountID: "acc-conv", SourceConversationID: "conv-continued", SourceMessageID: "msg-first"})
	secondHub := model.MessageHub{
		TenantID: 84, GroupCode: "personal_wx", AccountID: "acc-conv", ConversationID: "conv-continued",
		MsgID: "msg-second", Direction: "inbound", SenderID: "sender-continued",
	}
	create(&secondHub)
	create(&model.SupplyChainItem{ID: "conversation-item", TenantID: 84, CustomerID: "sender-continued", Role: model.SupplyChainRoleBuyer, SourceAccountID: "acc-conv", Status: model.SupplyChainStatusActive, CurrentRevision: 2})
	create(&model.SupplyChainItemEvidence{ID: "conversation-row", TenantID: 84, ItemID: "conversation-item", ItemRevision: 2, SourceType: "system_message", ChannelAccountID: "acc-conv", ConversationID: "conv-continued", SystemMessageID: uint64(secondHub.ID), AuthorID: "sender-continued", SupportedField: "title", QuoteReference: "raw"})
	resolved, err = repository.ResolveSupplyChainCustomerForItem(ctx, database, 84, "conversation-item", "sender-continued", "acc-conv")
	if err != nil || resolved == nil || resolved.ID != "conversation-primary" {
		t.Fatalf("non-group conversation fallback must resolve customer for later messages, got %+v err=%v", resolved, err)
	}
	create(&model.Customer{TenantID: 84, ID: "ambiguous-a", Name: "歧义甲", SourceAccountID: "acc-amb", SourceConversationID: "conv-amb", SourceMessageID: "first-a"})
	create(&model.Customer{TenantID: 84, ID: "ambiguous-b", Name: "歧义乙", SourceAccountID: "acc-amb", SourceConversationID: "conv-amb", SourceMessageID: "first-b"})
	ambHub := model.MessageHub{TenantID: 84, GroupCode: "personal_wx", AccountID: "acc-amb", ConversationID: "conv-amb", MsgID: "msg-amb", Direction: "inbound", SenderID: "sender-amb"}
	create(&ambHub)
	create(&model.SupplyChainItem{ID: "ambiguous-item", TenantID: 84, CustomerID: "sender-amb", Role: model.SupplyChainRoleBuyer, SourceAccountID: "acc-amb", Status: model.SupplyChainStatusActive, CurrentRevision: 1})
	create(&model.SupplyChainItemEvidence{ID: "ambiguous-row", TenantID: 84, ItemID: "ambiguous-item", ItemRevision: 1, SourceType: "system_message", ChannelAccountID: "acc-amb", ConversationID: "conv-amb", SystemMessageID: uint64(ambHub.ID), AuthorID: "sender-amb", SupportedField: "title", QuoteReference: "raw"})
	if resolved, err := repository.ResolveSupplyChainCustomerForItem(ctx, database, 84, "ambiguous-item", "sender-amb", "acc-amb"); resolved != nil || !errors.Is(err, repository.ErrSupplyChainNotificationDetailForbidden) {
		t.Fatalf("ambiguous conversation customer fallback must fail closed, got %+v err=%v", resolved, err)
	}
	if _, err := repository.ResolveSupplyChainCustomerForItem(ctx, database, 84, "missing-item", "missing-customer", "acc-missing"); !errors.Is(err, repository.ErrSupplyChainNotificationDetailForbidden) {
		t.Fatalf("missing customer resolution must be forbidden, got %v", err)
	}
}
