package repository

import "testing"

func TestValidateSupplyChainTaskSchemaTables(t *testing.T) {
	if err := validateSupplyChainTaskSchemaTables(0, 6); err != nil {
		t.Fatalf("完全未迁移的可选功能应能安全跳过: %v", err)
	}
	if err := validateSupplyChainTaskSchemaTables(1, 6); err == nil {
		t.Fatal("供应链 schema 部分缺失时必须返回结构错误")
	}
	if err := validateSupplyChainTaskSchemaTables(6, 6); err != nil {
		t.Fatalf("完整 schema 应可用: %v", err)
	}
}
