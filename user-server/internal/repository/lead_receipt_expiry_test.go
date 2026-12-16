package repository

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestExpireStalePendingLeadReceiptsOnlyClosesExpiredPending(t *testing.T) {
	database := testutil.NewTestDB(t, &model.LeadAnalysisReceipt{})
	ctx := tenant.OnlyTenant(context.Background(), 7)
	now := time.Now()
	receipts := []model.LeadAnalysisReceipt{
		{TenantID: 7, HubID: 1, Module: "lead", ScopeID: "scope", State: "pending", ReceivedAt: now.Add(-8 * 24 * time.Hour)},
		{TenantID: 7, HubID: 2, Module: "lead", ScopeID: "scope", State: "pending", ReceivedAt: now.Add(-24 * time.Hour)},
		{TenantID: 7, HubID: 3, Module: "lead", ScopeID: "scope", State: "frozen", ReceivedAt: now.Add(-8 * 24 * time.Hour)},
		{TenantID: 8, HubID: 4, Module: "lead", ScopeID: "scope", State: "pending", ReceivedAt: now.Add(-8 * 24 * time.Hour)},
	}
	for i := range receipts {
		if err := database.Create(&receipts[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	repo := NewLeadAnalysisCycleRepositoryWithDB(database)
	expired, err := repo.ExpireStalePendingReceipts(ctx, now.Add(-7*24*time.Hour))
	if err != nil || expired != 1 {
		t.Fatalf("expired=%d err=%v want 1", expired, err)
	}
	var rows []model.LeadAnalysisReceipt
	if err := database.Order("hub_id").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if rows[0].State != "review" || rows[0].ResultCode != "pending_expired" || rows[1].State != "pending" || rows[2].State != "frozen" || rows[3].State != "pending" {
		t.Fatalf("unexpected receipt states: %+v", rows)
	}
}
