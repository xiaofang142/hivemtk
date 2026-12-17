package migrations

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestModelDispatchEvidenceMigration_RegistersAfterWeComVersion(t *testing.T) {
	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, nil)
	registered, exists := registry.Get("v3.165.0")
	if _, matches := registered.(*ModelDispatchEvidenceMigration); !exists || !matches {
		t.Fatalf("证据迁移应独立注册为 v3.165.0，实际 exists=%t migration=%T", exists, registered)
	}
	weCom, weComExists := registry.Get("v3.164.0")
	if _, matches := weCom.(*WeComChannelSplitMigration); !weComExists || !matches {
		t.Fatalf("企微迁移必须保留为 v3.164.0，实际 exists=%t migration=%T", weComExists, weCom)
	}
	pendingEvidence := 0
	for _, pending := range registry.GetPending([]string{"v3.164.0"}) {
		if _, matches := pending.(*ModelDispatchEvidenceMigration); matches {
			pendingEvidence++
		}
	}
	if pendingEvidence != 1 {
		t.Fatalf("已执行企微 v3.164.0 不得覆盖证据迁移，待执行数量=%d", pendingEvidence)
	}
}

func TestModelDispatchEvidenceMigration_PreservesUnknownHistoryAndIsIdempotent(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ModelDispatchOutcome{}, &model.ModelDispatchAttempt{})
	t.Run("upgrade_and_restore_after_context_cancel", func(t *testing.T) {
		ctx := tenant.WithTenantID(t.Context(), 7)
		schema := database.WithContext(tenant.WithSystemScope(ctx)).Migrator()
		if err := schema.DropColumn(&model.ModelDispatchOutcome{}, "EvidenceJSON"); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if ctx.Err() == nil {
				t.Error("回归必须覆盖子测试上下文已取消的 cleanup 阶段")
			}
			cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			cleanupSchema := database.WithContext(tenant.WithSystemScope(cleanupCtx)).Migrator()
			if !cleanupSchema.HasColumn(&model.ModelDispatchOutcome{}, "EvidenceJSON") {
				if err := cleanupSchema.AddColumn(&model.ModelDispatchOutcome{}, "EvidenceJSON"); err != nil {
					t.Errorf("恢复测试表形状失败: %v", err)
				}
			}
		})
		legacy := model.ModelDispatchOutcome{TenantID: 7, RequestID: "historical-unresolved"}
		if err := database.WithContext(ctx).Omit("EvidenceJSON").Create(&legacy).Error; err != nil {
			t.Fatal(err)
		}
		migration := NewModelDispatchEvidenceMigration(database)
		for index := 0; index < 2; index++ {
			if err := migration.Up(ctx); err != nil {
				t.Fatal(err)
			}
		}
		if !schema.HasColumn(&model.ModelDispatchOutcome{}, "EvidenceJSON") {
			t.Fatal("应增加证据列")
		}
		var stored model.ModelDispatchOutcome
		if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", 7, legacy.ID).Take(&stored).Error; err != nil {
			t.Fatal(err)
		}
		if stored.RequestID != legacy.RequestID || stored.EvidenceJSON != "" {
			t.Fatalf("历史授权必须仍为未知，实际 %+v", stored)
		}
		if err := migration.Down(ctx); err != nil {
			t.Fatal(err)
		}
		if !schema.HasColumn(&model.ModelDispatchOutcome{}, "EvidenceJSON") {
			t.Fatal("回退不得删除审计列")
		}
		if err := schema.DropColumn(&model.ModelDispatchOutcome{}, "EvidenceJSON"); err != nil {
			t.Fatal(err)
		}
	})
	ctx := tenant.WithTenantID(t.Context(), 7)
	if !database.WithContext(tenant.WithSystemScope(ctx)).Migrator().HasColumn(&model.ModelDispatchOutcome{}, "EvidenceJSON") {
		t.Fatal("子测试上下文取消后的 cleanup 必须恢复证据列")
	}
	var restored model.ModelDispatchOutcome
	if err := database.WithContext(ctx).Where("tenant_id = ? AND request_id = ?", 7, "historical-unresolved").Take(&restored).Error; err != nil {
		t.Fatal(err)
	}
	if restored.EvidenceJSON != "" {
		t.Fatal("cleanup 恢复列后历史证据仍应为空")
	}
}
