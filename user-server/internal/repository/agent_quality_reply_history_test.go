package repository

import (
	"context"
	"fmt"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

func TestAgentQualityReviewReplyHistoryUsesReceiptAccountScope(t *testing.T) {
	database, ctx, store := historyReplyRepositoryFixture(t)
	source := historyReplySource(t, database, ctx, 701, "account-a", "review-account")
	historyReplyBoundary(t, database, ctx, source.ID)
	if isolated, err := store.IsolateHistoryReplySource(ctx, nil, &source, time.Now()); err != nil || !isolated {
		t.Fatalf("隔离失败：%v %v", isolated, err)
	}
	if err := database.Model(&model.AgentQualityReview{}).Where("tenant_id = ? AND work_id = ?", 7, fmt.Sprint(source.ID)).
		Update("checkpoint_json", `{"account_id":999}`).Error; err != nil {
		t.Fatal(err)
	}
	repo := NewAgentQualitySampleRepository(database)
	for _, scenario := range []struct {
		name     string
		tenantID uint
		accounts []uint
		account  uint
		count    int
	}{
		{"owner", 7, []uint{91}, 0, 1},
		{"other_account", 7, []uint{999}, 0, 0},
		{"intersection", 7, []uint{91}, 999, 0},
		{"other_tenant", 8, []uint{91}, 0, 0},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			rows, count, err := repo.ListReviewRecords(tenant.OnlyTenant(context.Background(), scenario.tenantID), AgentQualityReviewFilter{
				Kind: "failure", Module: "reply", AccountIDs: scenario.accounts, AccountID: scenario.account})
			if err != nil || len(rows) != scenario.count || count != int64(scenario.count) {
				t.Fatalf("账号范围结果与预期不符：%+v %d %v", rows, count, err)
			}
			if len(rows) > 0 && (rows[0].AccountID != 91 || rows[0].Module != "reply" || rows[0].Failure.WorkType != model.AgentWorkTypeReplyRecoverySource) {
				t.Fatalf("checkpoint 不得伪造账号归属：%+v", rows[0])
			}
		})
	}
}
