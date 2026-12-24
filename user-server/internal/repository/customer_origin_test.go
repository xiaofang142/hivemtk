package repository

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

func TestCustomerOriginRepositoryCursorPaginationTenantIsolationAndCAS(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Customer{}, &model.MessageHub{})
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })
	ctx := tenant.WithTenantID(context.Background(), 18)
	otherCtx := tenant.WithTenantID(context.Background(), 19)
	base := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	repo := NewCustomerOriginRepairRepository()
	for _, customer := range []*model.Customer{
		{TenantID: 18, ID: "cust-c", UnifiedID: "wechat:wx-a", Name: "丙", Tags: "[]", ChurnRisk: "low", SourceChannel: "wechat", SourceAccountID: "acc-101", SourceConversationID: "conv-1", SourceMessageID: "old", FirstTouchAt: &base, LastTouchAt: &base},
		{TenantID: 18, ID: "cust-a", UnifiedID: "wechat:wx-b", Name: "甲", Tags: "[]", ChurnRisk: "low"},
		{TenantID: 18, ID: "cust-b", UnifiedID: "wechat:wx-c", Name: "乙", Tags: "[]", ChurnRisk: "low"},
		{TenantID: 18, ID: "cust-merged", UnifiedID: "wechat:wx-d", Name: "合并", Tags: "[]", ChurnRisk: "low", MergedIntoID: "cust-a"},
		{TenantID: 19, ID: "cust-other", UnifiedID: "wechat:wx-z", Name: "外租户", Tags: "[]", ChurnRisk: "low"},
	} {
		createCtx := ctx
		if customer.TenantID == 19 {
			createCtx = otherCtx
		}
		if err := database.WithContext(createCtx).Create(customer).Error; err != nil {
			t.Fatal(err)
		}
	}
	firstPage, err := repo.ListCustomers(ctx, CustomerOriginCustomerPage{Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(firstPage) != 2 || firstPage[0].ID != "cust-a" || firstPage[1].ID != "cust-b" {
		t.Fatalf("first customer page wrong: %+v", firstPage)
	}
	secondPage, err := repo.ListCustomers(ctx, CustomerOriginCustomerPage{AfterID: firstPage[1].ID, Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(secondPage) != 1 || secondPage[0].ID != "cust-c" {
		t.Fatalf("second customer page wrong: %+v", secondPage)
	}
	otherPage, err := repo.ListCustomers(otherCtx, CustomerOriginCustomerPage{Limit: 10})
	if err != nil || len(otherPage) != 1 || otherPage[0].ID != "cust-other" {
		t.Fatalf("tenant isolation failed: %+v err=%v", otherPage, err)
	}
	if _, err := repo.ListCustomers(context.Background(), CustomerOriginCustomerPage{}); err == nil {
		t.Fatal("missing tenant context must fail closed")
	}
	rows := []*model.MessageHub{
		{TenantID: 18, GroupCode: "wechat", AccountID: "acc-101", ConversationID: "conv-1", MsgID: "m-1", Direction: "inbound", MsgType: "text", SenderID: "wx-a", SentAt: base.Add(time.Minute)},
		{TenantID: 18, GroupCode: "wechat", AccountID: "acc-101", ConversationID: "conv-1", MsgID: "m-2", Direction: "inbound", MsgType: "text", SenderID: "wx-a", SentAt: base.Add(2 * time.Minute)},
		{TenantID: 18, GroupCode: "wechat", AccountID: "acc-101", ConversationID: "conv-1", MsgID: "m-3", Direction: "inbound", MsgType: "text", SenderID: "wx-a", SentAt: base.Add(3 * time.Minute)},
		{TenantID: 18, GroupCode: "wechat", AccountID: "acc-101", ConversationID: "conv-1", MsgID: "m-out", Direction: "outbound", MsgType: "text", SenderID: "wx-a", SentAt: base.Add(4 * time.Minute)},
		{TenantID: 18, GroupCode: "wechat", AccountID: "acc-102", ConversationID: "conv-1", MsgID: "m-account", Direction: "inbound", MsgType: "text", SenderID: "wx-a", SentAt: base.Add(4 * time.Minute)},
		{TenantID: 19, GroupCode: "wechat", AccountID: "acc-101", ConversationID: "conv-1", MsgID: "m-tenant", Direction: "inbound", MsgType: "text", SenderID: "wx-a", SentAt: base.Add(4 * time.Minute)},
		{TenantID: 18, GroupCode: "wechat", AccountID: "acc-101", ConversationID: "conv-1", MsgID: "m-deleted", Direction: "inbound", MsgType: "text", SenderID: "wx-a", SentAt: base.Add(5 * time.Minute), DeletedAt: gorm.DeletedAt{Time: base, Valid: true}},
	}
	for _, row := range rows {
		createCtx := ctx
		if row.TenantID == 19 {
			createCtx = otherCtx
		}
		if err := database.WithContext(createCtx).Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	var evidenceIDs []string
	afterID := uint(0)
	for {
		page, err := repo.ListEvidence(ctx, CustomerOriginEvidenceQuery{
			Platforms: []string{"wechat"}, AccountID: "acc-101", SenderID: "wx-a", ConversationID: "conv-1", AfterID: afterID, Limit: 2,
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(page) == 0 {
			break
		}
		for _, row := range page {
			evidenceIDs = append(evidenceIDs, row.MsgID)
		}
		afterID = page[len(page)-1].ID
		if len(page) < 2 {
			break
		}
	}
	if len(evidenceIDs) != 3 || evidenceIDs[0] != "m-1" || evidenceIDs[1] != "m-2" || evidenceIDs[2] != "m-3" {
		t.Fatalf("evidence cursor page wrong: %v", evidenceIDs)
	}
	sourceRows, err := repo.FindSourceMessages(ctx, "wechat", "acc-101", "conv-1", "m-1")
	if err != nil || len(sourceRows) != 1 || sourceRows[0].MsgID != "m-1" {
		t.Fatalf("source lookup failed: rows=%d err=%v", len(sourceRows), err)
	}
	original := CustomerOriginValues{
		SourceChannel: "wechat", SourceAccountID: "acc-101", SourceConversationID: "conv-1", SourceMessageID: "old",
		FirstTouchAt: &base, LastTouchAt: &base,
	}
	suggested := CustomerOriginValues{
		SourceChannel: "wechat", SourceAccountID: "acc-101", SourceConversationID: "conv-1", SourceMessageID: "m-1",
		FirstTouchAt: &base, LastTouchAt: &base,
	}
	newLast := base.Add(time.Hour)
	suggested.LastTouchAt = &newLast
	applied, err := repo.ApplyRepair(ctx, CustomerOriginApplyRequest{CustomerID: "cust-c", Original: original, Suggested: suggested})
	if err != nil || !applied {
		t.Fatalf("first apply should succeed: applied=%v err=%v", applied, err)
	}
	updated, err := repo.GetCustomer(ctx, "cust-c")
	if err != nil || updated.SourceMessageID != "m-1" || updated.LastTouchAt == nil || !updated.LastTouchAt.Equal(newLast) {
		t.Fatalf("customer not updated: %+v err=%v", updated, err)
	}
	staleApplied, err := repo.ApplyRepair(ctx, CustomerOriginApplyRequest{CustomerID: "cust-c", Original: original, Suggested: suggested})
	if err != nil || staleApplied {
		t.Fatalf("stale apply must be skipped: applied=%v err=%v", staleApplied, err)
	}
	restored, err := repo.RestoreRepair(ctx, CustomerOriginRestoreRequest{CustomerID: "cust-c", Applied: suggested, Original: original})
	if err != nil || !restored {
		t.Fatalf("restore should succeed: restored=%v err=%v", restored, err)
	}
	restoredRow, err := repo.GetCustomer(ctx, "cust-c")
	if err != nil || restoredRow.SourceMessageID != "old" || restoredRow.LastTouchAt == nil || !restoredRow.LastTouchAt.Equal(base) {
		t.Fatalf("customer not restored: %+v err=%v", restoredRow, err)
	}
	staleRestore, err := repo.RestoreRepair(ctx, CustomerOriginRestoreRequest{CustomerID: "cust-c", Applied: suggested, Original: original})
	if err != nil || staleRestore {
		t.Fatalf("stale restore must be skipped: restored=%v err=%v", staleRestore, err)
	}
}
