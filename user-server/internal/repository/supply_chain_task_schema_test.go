package repository

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"gorm.io/gorm"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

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

func TestSupplyChainTaskSchemaMetadataQueryUsesTenantBoundTransaction(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{})
	ctx := tenant.OnlyTenant(context.Background(), 41831)
	err := database.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		if !transaction.Migrator().HasTable("message_hub") {
			return errors.New("existing tenant-context table was not detected")
		}
		if transaction.Migrator().HasTable("supply_chain_schema_probe_missing") {
			return errors.New("missing table was detected")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("租户上下文中的 GORM migrator 表检查失败: %v", err)
	}
}

func TestSupplyChainTaskSchemaAvailableAcceptsAbsentAndCompleteSchemaAndRejectsPartialSchema(t *testing.T) {
	database := testutil.NewTestDB(t)
	tenantContext := tenant.OnlyTenant(context.Background(), 41832)
	systemContext := tenant.WithSystemScope(tenantContext)
	schemaName := fmt.Sprintf("supply_chain_probe_%d", time.Now().UnixNano())
	quotedSchemaName := `"` + schemaName + `"`
	if err := database.WithContext(systemContext).Exec("CREATE SCHEMA " + quotedSchemaName).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := database.WithContext(systemContext).Exec("DROP SCHEMA " + quotedSchemaName + " CASCADE").Error; err != nil {
			t.Errorf("drop isolated schema: %v", err)
		}
	})

	err := database.WithContext(tenantContext).Transaction(func(transaction *gorm.DB) error {
		if err := transaction.Exec("SET LOCAL search_path TO " + quotedSchemaName).Error; err != nil {
			return err
		}
		var currentSchema string
		if err := transaction.Raw("SELECT CURRENT_SCHEMA()").Scan(&currentSchema).Error; err != nil {
			return err
		}
		if currentSchema != schemaName {
			return fmt.Errorf("transaction schema = %q, want %q", currentSchema, schemaName)
		}
		available, err := supplyChainTaskSchemaAvailable(transaction.WithContext(tenantContext))
		if err != nil || available {
			return fmt.Errorf("empty isolated schema availability = (%t, %v), want (false, nil)", available, err)
		}

		if err := transaction.WithContext(systemContext).Exec("CREATE TABLE supply_chain_tasks (id text PRIMARY KEY)").Error; err != nil {
			return err
		}
		if _, err := supplyChainTaskSchemaAvailable(transaction.WithContext(tenantContext)); err == nil {
			return errors.New("partial isolated schema was accepted")
		}
		writer := supplyChainTaskTransactionWriter{transaction: transaction}
		binding, scope, version, err := writer.FindSupplyChainTaskAuthorization(tenantContext, 41832, "42")
		if err != nil || binding != nil || scope != nil || version != 0 {
			return fmt.Errorf("incomplete optional schema should skip task authorization: %v", err)
		}

		tableNames := []string{
			"supply_chain_account_bindings",
			"supply_chain_match_scope_authorizations",
			"supply_chain_agents",
			"supply_chain_tasks",
			"supply_chain_account_notification_groups",
			"supply_chain_account_group_assignments",
		}
		for _, tableName := range tableNames {
			if tableName == "supply_chain_tasks" {
				continue
			}
			if err := transaction.WithContext(systemContext).Exec("CREATE TABLE " + tableName + " (id text PRIMARY KEY)").Error; err != nil {
				return err
			}
		}
		available, err = supplyChainTaskSchemaAvailable(transaction.WithContext(tenantContext))
		if err != nil || !available {
			return fmt.Errorf("complete isolated schema availability = (%t, %v), want (true, nil)", available, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
