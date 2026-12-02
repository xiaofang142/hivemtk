package repository

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestLeadMiningHitRepository_PreservesExplicitCompleteness(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })
	database := testutil.NewTestDB(t, &model.LeadMiningHit{})
	if database == nil {
		t.Fatal("真实 PostgreSQL 测试库不可达")
	}
	repo := NewLeadMiningHitRepositoryWithDB(database)
	ctx := tenant.WithTenantID(context.Background(), 7301)
	hits := []*model.LeadMiningHit{
		{TenantID: 7301, JudgementID: "completeness-regression", Type: "keyword", Complete: true},
		{TenantID: 7301, JudgementID: "completeness-regression", Type: "llm", Complete: false, Degraded: true},
		{TenantID: 7301, JudgementID: "completeness-regression", Type: "semantic", Complete: false},
	}
	expected := []bool{true, false, false}
	if err := repo.CreateBatch(ctx, hits); err != nil {
		t.Fatalf("写入混合完整性证据失败：%v", err)
	}
	for i, hit := range hits {
		if hit.Complete != expected[i] {
			t.Errorf("调用方第 %d 条完整性期望 %t，实际 %t", i, expected[i], hit.Complete)
		}
		if hit.ID <= 0 || hit.CreatedAt.IsZero() {
			t.Errorf("第 %d 条证据缺少生成 ID 或创建时间：ID=%d，时间为空=%t", i, hit.ID, hit.CreatedAt.IsZero())
		}
	}
	stored, err := repo.ListByJudgement(ctx, "completeness-regression")
	if err != nil {
		t.Fatalf("读取证据失败：%v", err)
	}
	if len(stored) != len(hits) {
		t.Fatalf("证据数量期望 %d，实际 %d", len(hits), len(stored))
	}
	for i, hit := range stored {
		if hit.Complete != expected[i] {
			t.Errorf("落库第 %d 条完整性期望 %t，实际 %t", i, expected[i], hit.Complete)
		}
		if hit.ID != hits[i].ID || hit.TenantID != 7301 || hit.Degraded != hits[i].Degraded {
			t.Errorf("第 %d 条证据 ID、租户或降级标记未保留", i)
		}
	}
	otherCtx := tenant.WithTenantID(context.Background(), 7302)
	otherRows, err := repo.ListByJudgement(otherCtx, "completeness-regression")
	if err != nil {
		t.Fatalf("另一租户读取失败：%v", err)
	}
	if len(otherRows) != 0 {
		t.Fatalf("另一租户不应读取到证据，实际 %d 条", len(otherRows))
	}
}

type leadHitLegacyDefault struct {
	ID       int64 `gorm:"primaryKey;autoIncrement"`
	Complete bool  `gorm:"column:complete;not null;default:true"`
}

func (leadHitLegacyDefault) TableName() string { return "lead_mining_hits" }

func TestLeadMiningHitRepository_UpgradesDefaultWithoutChangingEvidence(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })
	database := testutil.NewTestDB(t, &model.LeadMiningHit{})
	if database == nil {
		t.Fatal("真实 PostgreSQL 测试库不可达")
	}
	schema := database.WithContext(tenant.WithSystemScope(context.Background()))
	if err := schema.Migrator().AlterColumn(&leadHitLegacyDefault{}, "Complete"); err != nil {
		t.Fatalf("设置旧表默认值失败：%v", err)
	}
	repo := NewLeadMiningHitRepositoryWithDB(database)
	ctx := tenant.WithTenantID(context.Background(), 7301)
	existing := &model.LeadMiningHit{TenantID: 7301, JudgementID: "before-default-upgrade", Type: "keyword", Complete: true}
	if err := repo.CreateBatch(ctx, []*model.LeadMiningHit{existing}); err != nil {
		t.Fatalf("保存迁移前证据失败：%v", err)
	}
	if err := schema.AutoMigrate(&model.LeadMiningHit{}); err != nil {
		t.Fatalf("升级默认值失败：%v", err)
	}
	columns, err := schema.Migrator().ColumnTypes(&model.LeadMiningHit{})
	if err != nil {
		t.Fatalf("读取列默认值失败：%v", err)
	}
	found := false
	for _, column := range columns {
		if column.Name() == "complete" {
			value, ok := column.DefaultValue()
			if !ok || value != "false" {
				t.Fatalf("迁移后完整性默认值期望 false，实际 %q，存在=%t", value, ok)
			}
			found = true
		}
	}
	if !found {
		t.Fatal("迁移后缺少完整性字段")
	}
	rows, err := repo.ListByJudgement(ctx, "before-default-upgrade")
	if err != nil {
		t.Fatalf("读取迁移前证据失败：%v", err)
	}
	if len(rows) != 1 || rows[0].ID != existing.ID || !rows[0].Complete {
		t.Fatalf("默认值迁移不应改写已有完整证据，实际 %+v", rows)
	}
}
