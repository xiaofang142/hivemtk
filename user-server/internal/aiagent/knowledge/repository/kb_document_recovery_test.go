package repository

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/aiagent/knowledge/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

func setupKBDocumentRecoveryDB(t *testing.T) *gorm.DB {
	t.Helper()
	db := testutil.NewTestDB(t, &model.KBDocument{})
	if db == nil {
		t.Fatal("卡死文档扫描测试必须连接专用测试库")
	}
	if err := db.Exec("TRUNCATE TABLE kb_documents RESTART IDENTITY").Error; err != nil {
		t.Fatalf("truncate kb_documents: %v", err)
	}
	return db
}

func TestKBDocumentRepository_StaleProcessingSweep(t *testing.T) {
	db := setupKBDocumentRecoveryDB(t)
	repo := NewKBDocumentRepository(db)
	ctx := context.Background()
	now := time.Now()
	cutoff := now.Add(-30 * time.Minute)

	docs := []*model.KBDocument{
		{TenantID: 1, Title: "stale-processing-1", Status: model.KBDocumentStatusProcessing, UpdatedAt: now.Add(-40 * time.Minute)},
		{TenantID: 1, Title: "stale-processing-2", Status: model.KBDocumentStatusProcessing, UpdatedAt: now.Add(-35 * time.Minute)},
		{TenantID: 1, Title: "fresh-processing", Status: model.KBDocumentStatusProcessing, UpdatedAt: now.Add(-5 * time.Minute)},
		{TenantID: 1, Title: "stale-indexed", Status: model.KBDocumentStatusIndexed, UpdatedAt: now.Add(-40 * time.Minute)},
		{TenantID: 1, Title: "stale-pending", Status: model.KBDocumentStatusPending, UpdatedAt: now.Add(-40 * time.Minute)},
	}
	if err := db.Create(&docs).Error; err != nil {
		t.Fatalf("创建文档: %v", err)
	}

	firstPage, err := repo.ListStaleProcessingIDs(ctx, cutoff, 0, 1)
	if err != nil {
		t.Fatalf("首页查询: %v", err)
	}
	if len(firstPage) != 1 || firstPage[0] != docs[0].ID {
		t.Fatalf("首页应只返回最旧的卡死文档 %d，实际 %v", docs[0].ID, firstPage)
	}
	rest, err := repo.ListStaleProcessingIDs(ctx, cutoff, firstPage[0], 10)
	if err != nil {
		t.Fatalf("游标查询: %v", err)
	}
	if len(rest) != 1 || rest[0] != docs[1].ID {
		t.Fatalf("游标后应只返回 %d，实际 %v（非处理中或未超时的不许出现）", docs[1].ID, rest)
	}

	failed, err := repo.FailStaleProcessing(ctx, docs[2].ID, cutoff, "不应命中")
	if err != nil {
		t.Fatalf("新鲜文档 CAS: %v", err)
	}
	if failed {
		t.Fatal("updated_at 新的处理中文档不得被判定卡死")
	}

	failed, err = repo.FailStaleProcessing(ctx, docs[0].ID, cutoff, "处理超时")
	if err != nil {
		t.Fatalf("卡死文档 CAS: %v", err)
	}
	if !failed {
		t.Fatal("超时处理中文档应被置为失败")
	}
	var stored model.KBDocument
	if err := db.First(&stored, docs[0].ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Status != model.KBDocumentStatusFailed || stored.ErrorMsg != "处理超时" {
		t.Fatalf("终态应为 failed/处理超时，实际 %s/%q", stored.Status, stored.ErrorMsg)
	}

	again, err := repo.FailStaleProcessing(ctx, docs[0].ID, cutoff, "处理超时")
	if err != nil {
		t.Fatalf("重复 CAS: %v", err)
	}
	if again {
		t.Fatal("已失败的文档不得被重复收敛")
	}
}

func TestKBDocumentRepository_StaleProcessingSweepTenantIsolation(t *testing.T) {
	db := setupKBDocumentRecoveryDB(t)
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	repo := NewKBDocumentRepository(db)
	ctx7 := tenant.WithTenantID(context.Background(), 7)
	ctx8 := tenant.WithTenantID(context.Background(), 8)
	now := time.Now()
	cutoff := now.Add(-30 * time.Minute)

	doc7 := &model.KBDocument{TenantID: 7, Title: "tenant-7", Status: model.KBDocumentStatusProcessing, UpdatedAt: now.Add(-40 * time.Minute)}
	doc8 := &model.KBDocument{TenantID: 8, Title: "tenant-8", Status: model.KBDocumentStatusProcessing, UpdatedAt: now.Add(-40 * time.Minute)}
	if err := db.WithContext(ctx7).Create(doc7).Error; err != nil {
		t.Fatalf("创建租户7文档: %v", err)
	}
	if err := db.WithContext(ctx8).Create(doc8).Error; err != nil {
		t.Fatalf("创建租户8文档: %v", err)
	}

	ids, err := repo.ListStaleProcessingIDs(ctx7, cutoff, 0, 10)
	if err != nil {
		t.Fatalf("租户7查询: %v", err)
	}
	if len(ids) != 1 || ids[0] != doc7.ID {
		t.Fatalf("租户7只应看到自己的文档 %d，实际 %v", doc7.ID, ids)
	}

	failed, err := repo.FailStaleProcessing(ctx7, doc8.ID, cutoff, "跨租户不应命中")
	if err != nil {
		t.Fatalf("跨租户 CAS: %v", err)
	}
	if failed {
		t.Fatal("租户7的扫描不得收敛租户8的文档")
	}
	var stored model.KBDocument
	if err := db.WithContext(ctx8).First(&stored, doc8.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Status != model.KBDocumentStatusProcessing {
		t.Fatalf("租户8文档不应被改动，实际 %s", stored.Status)
	}

	failed, err = repo.FailStaleProcessing(ctx7, doc7.ID, cutoff, "处理超时")
	if err != nil {
		t.Fatalf("租户7 CAS: %v", err)
	}
	if !failed {
		t.Fatal("租户7自己的卡死文档应被置为失败")
	}
}
