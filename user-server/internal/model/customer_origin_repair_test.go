package model

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestCustomerOriginRepairItem_CustomerID128RoundTrip(t *testing.T) {
	database := testutil.NewTestDB(t, &CustomerOriginRepairBatch{}, &CustomerOriginRepairItem{})
	if database.Dialector.Name() != "postgres" {
		t.Fatal("客户来源修复 ID 往返必须使用真实 PostgreSQL")
	}
	ctx := tenant.WithTenantID(context.Background(), 7301)
	batch := &CustomerOriginRepairBatch{TenantID: 7301, ID: strings.Repeat("b", 64)}
	if err := database.WithContext(ctx).Create(batch).Error; err != nil {
		t.Fatalf("写入 64 字符批次 ID 失败: %v", err)
	}
	item := &CustomerOriginRepairItem{
		TenantID: 7301, BatchID: batch.ID, CustomerID: strings.Repeat("c", 128), Status: "applied",
	}
	if err := database.WithContext(ctx).Create(item).Error; err != nil {
		t.Fatalf("写入 128 字符 CustomerID 失败: %v", err)
	}
	var stored CustomerOriginRepairItem
	if err := database.WithContext(ctx).Where("tenant_id = ? AND batch_id = ? AND customer_id = ?", 7301, batch.ID, item.CustomerID).Take(&stored).Error; err != nil {
		t.Fatalf("读取 128 字符 CustomerID 失败: %v", err)
	}
	if stored.ID != item.ID || stored.TenantID != item.TenantID || stored.CustomerID != item.CustomerID || stored.BatchID != batch.ID {
		t.Fatalf("来源修复记录未完整往返: stored=%+v", stored)
	}
	columns, err := database.WithContext(ctx).Migrator().ColumnTypes(&CustomerOriginRepairItem{})
	if err != nil {
		t.Fatalf("读取 PostgreSQL 列宽失败: %v", err)
	}
	widths := map[string]int64{}
	for _, column := range columns {
		if length, ok := column.Length(); ok {
			widths[column.Name()] = length
		}
	}
	if widths["customer_id"] != 128 || widths["batch_id"] != 64 {
		t.Fatalf("列宽应为 customer_id=128、batch_id=64，实际 %+v", widths)
	}
}

type customerOriginRepairItemBeforeCustomerIDWiden struct {
	TenantID         uint      `gorm:"not null;default:1;index"`
	ID               uint      `gorm:"primaryKey;autoIncrement"`
	BatchID          string    `gorm:"type:varchar(64);not null;index"`
	CustomerID       string    `gorm:"type:varchar(64);not null;index"`
	Status           string    `gorm:"type:varchar(32);not null;index"`
	Reason           string    `gorm:"type:text;not null;default:''"`
	OriginalSnapshot string    `gorm:"type:jsonb;not null;default:'{}'"`
	AppliedSnapshot  string    `gorm:"type:jsonb;not null;default:'{}'"`
	EvidenceJSON     string    `gorm:"type:jsonb;not null;default:'{}'"`
	RollbackReason   string    `gorm:"type:text;not null;default:''"`
	CreatedAt        time.Time `gorm:"autoCreateTime"`
	UpdatedAt        time.Time `gorm:"autoUpdateTime"`
	RolledBackAt     *time.Time
}

func (customerOriginRepairItemBeforeCustomerIDWiden) TableName() string {
	return "customer_origin_repair_items"
}

func TestCustomerOriginRepairItem_UpgradePreservesExistingRecords(t *testing.T) {
	legacyDatabase := testutil.NewTestDB(t, &CustomerOriginRepairBatch{}, &customerOriginRepairItemBeforeCustomerIDWiden{})
	if legacyDatabase.Dialector.Name() != "postgres" {
		t.Fatal("客户来源修复存量升级必须使用真实 PostgreSQL")
	}
	database := testutil.NewTestDB(t)
	schema := database.WithContext(tenant.WithSystemScope(context.Background()))
	t.Cleanup(func() {
		if err := schema.AutoMigrate(&CustomerOriginRepairItem{}); err != nil {
			t.Errorf("恢复当前客户来源修复列宽失败: %v", err)
		}
	})
	if err := schema.Migrator().AlterColumn(&customerOriginRepairItemBeforeCustomerIDWiden{}, "CustomerID"); err != nil {
		t.Fatalf("建立旧版 CustomerID 列宽失败: %v", err)
	}
	requireColumnWidths := func(customerIDWidth int64) {
		t.Helper()
		columns, err := schema.Migrator().ColumnTypes(&CustomerOriginRepairItem{})
		if err != nil {
			t.Fatalf("读取 PostgreSQL 升级列宽失败: %v", err)
		}
		widths := map[string]int64{}
		for _, column := range columns {
			if length, ok := column.Length(); ok {
				widths[column.Name()] = length
			}
		}
		if widths["customer_id"] != customerIDWidth || widths["batch_id"] != 64 {
			t.Fatalf("列宽应为 customer_id=%d、batch_id=64，实际 %+v", customerIDWidth, widths)
		}
	}
	requireColumnWidths(64)
	ctx := tenant.WithTenantID(context.Background(), 7301)
	batch := &CustomerOriginRepairBatch{TenantID: 7301, ID: strings.Repeat("b", 64)}
	if err := legacyDatabase.WithContext(ctx).Create(batch).Error; err != nil {
		t.Fatalf("创建旧修复批次失败: %v", err)
	}
	createdAt := time.Date(2026, 12, 17, 1, 0, 0, 0, time.UTC)
	rolledBackAt := createdAt.Add(time.Hour)
	existing := &customerOriginRepairItemBeforeCustomerIDWiden{
		TenantID: 7301, BatchID: batch.ID, CustomerID: strings.Repeat("c", 64), Status: "rolled_back",
		Reason: "合成来源修复", OriginalSnapshot: `{"source_channel":"qq","source_account_id":"41"}`,
		AppliedSnapshot: `{"source_channel":"wechat","source_account_id":"42"}`, EvidenceJSON: `{"hub_id":17}`,
		RollbackReason: "合成回滚", CreatedAt: createdAt, UpdatedAt: rolledBackAt, RolledBackAt: &rolledBackAt,
	}
	if err := legacyDatabase.WithContext(ctx).Create(existing).Error; err != nil {
		t.Fatalf("写入升级前修复记录失败: %v", err)
	}
	var before CustomerOriginRepairItem
	if err := legacyDatabase.WithContext(ctx).Where("tenant_id = ? AND id = ?", 7301, existing.ID).Take(&before).Error; err != nil {
		t.Fatalf("读取升级前修复记录失败: %v", err)
	}
	legacyPool, err := legacyDatabase.DB()
	if err != nil {
		t.Fatalf("获取升级前连接池失败: %v", err)
	}
	if err := legacyPool.Close(); err != nil {
		t.Fatalf("关闭升级前连接池失败: %v", err)
	}
	if err := schema.AutoMigrate(&CustomerOriginRepairItem{}); err != nil {
		t.Fatalf("原地升级 CustomerID 至 128 失败: %v", err)
	}
	requireColumnWidths(128)
	var migrated CustomerOriginRepairItem
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", 7301, existing.ID).Take(&migrated).Error; err != nil {
		t.Fatalf("读取升级后旧修复记录失败: %v", err)
	}
	if !reflect.DeepEqual(before, migrated) {
		t.Fatalf("升级不得改写旧记录任何字段: before=%+v after=%+v", before, migrated)
	}
	created := &CustomerOriginRepairItem{TenantID: 7301, BatchID: batch.ID, CustomerID: strings.Repeat("n", 128), Status: "applied"}
	if err := database.WithContext(ctx).Create(created).Error; err != nil {
		t.Fatalf("升级后写入 128 字符 CustomerID 失败: %v", err)
	}
	var stored CustomerOriginRepairItem
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", 7301, created.ID).Take(&stored).Error; err != nil {
		t.Fatalf("升级后读取新修复记录失败: %v", err)
	}
	if stored.ID <= existing.ID || stored.CustomerID != created.CustomerID || stored.BatchID != batch.ID {
		t.Fatalf("升级后新记录 ID、CustomerID 或批次不完整: stored=%+v", stored)
	}
	var count int64
	if err := database.WithContext(ctx).Model(&CustomerOriginRepairItem{}).Where("tenant_id = ? AND batch_id = ?", 7301, batch.ID).Count(&count).Error; err != nil || count != 2 {
		t.Fatalf("升级后应保留新旧两条记录: count=%d err=%v", count, err)
	}
}
