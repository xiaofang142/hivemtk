package model

import (
	"context"
	"strings"
	"testing"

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
