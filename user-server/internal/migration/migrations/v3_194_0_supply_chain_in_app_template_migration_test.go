package migrations

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestSupplyChainInAppTemplateMigrationSeedsMissingTemplatesIdempotently(t *testing.T) {
	database := testutil.NewTestDB(t,
		&model.SupplyChainNotificationTemplateRevision{},
		&model.SupplyChainNotificationTemplateState{},
		&model.SupplyChainNotificationTemplateRelease{},
	)
	systemCtx := tenant.WithSystemScope(context.Background())
	seed := func(value any) {
		t.Helper()
		if err := database.WithContext(systemCtx).Create(value).Error; err != nil {
			t.Fatalf("seed template migration fixture %T: %v", value, err)
		}
	}
	sourceRevision := model.SupplyChainNotificationTemplateRevision{
		ID: "in-app-migration-source-feishu-1", TenantID: 912194, TemplateKey: "feishu", Version: 5,
		Title: "供应链撮合线索", Body: "需求方：{{ buyer_lead }}\n服务方：{{ seller_lead }}\n详情：{{ detail_url }}",
		VariableSchemaJSON: `[{"name":"buyer_lead","type":"text","required":true,"max_length":200000,"min_length":1,"sensitivity":"internal"}]`,
		SensitivityPolicy:  "full_lead", RenderMode: "multipart", Status: "active", CreatedBy: 0,
	}
	seed(&sourceRevision)
	seed(&model.SupplyChainNotificationTemplateState{TenantID: 912194, TemplateKey: "feishu", ActiveVersion: 5, Disabled: false, Version: 1, UpdatedBy: 0})
	seed(&model.SupplyChainNotificationTemplateRevision{
		ID: "in-app-migration-existing-in-app-1", TenantID: 912195, TemplateKey: "in_app", Version: 1,
		Title: "已有站内模板", Body: "{{ detail_url }}", VariableSchemaJSON: `[]`,
		SensitivityPolicy: "full_lead", RenderMode: "single", Status: "active", CreatedBy: 0,
	})
	seed(&model.SupplyChainNotificationTemplateState{TenantID: 912195, TemplateKey: "in_app", ActiveVersion: 1, Disabled: false, Version: 1, UpdatedBy: 0})
	seed(&model.SupplyChainNotificationTemplateState{TenantID: 912196, TemplateKey: "wecom", ActiveVersion: 1, Disabled: true, Version: 1, UpdatedBy: 0})
	migrationInstance := NewSupplyChainInAppTemplateMigration(database)
	for range 2 {
		if err := migrationInstance.Up(context.Background()); err != nil {
			t.Fatalf("migration Up: %v", err)
		}
	}
	var createdRevision model.SupplyChainNotificationTemplateRevision
	if err := database.WithContext(systemCtx).Where("tenant_id = ? AND template_key = ? AND version = ?", 912194, "in_app", 1).First(&createdRevision).Error; err != nil {
		t.Fatalf("default in_app revision missing: %v", err)
	}
	var createdSchema, sourceSchema any
	if err := json.Unmarshal([]byte(createdRevision.VariableSchemaJSON), &createdSchema); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(sourceRevision.VariableSchemaJSON), &sourceSchema); err != nil {
		t.Fatal(err)
	}
	if createdRevision.Title != sourceRevision.Title || createdRevision.Body != sourceRevision.Body ||
		!reflect.DeepEqual(createdSchema, sourceSchema) ||
		createdRevision.SensitivityPolicy != sourceRevision.SensitivityPolicy || createdRevision.RenderMode != sourceRevision.RenderMode || createdRevision.Status != "active" {
		t.Fatalf("default in_app revision must clone active source template: %+v", createdRevision)
	}
	var state model.SupplyChainNotificationTemplateState
	if err := database.WithContext(systemCtx).Where("tenant_id = ? AND template_key = ?", 912194, "in_app").First(&state).Error; err != nil {
		t.Fatal(err)
	}
	if state.ActiveVersion != 1 || state.Disabled || state.Version != 1 {
		t.Fatalf("default in_app state invalid: %+v", state)
	}
	var releaseCount int64
	if err := database.WithContext(systemCtx).Model(&model.SupplyChainNotificationTemplateRelease{}).
		Where("tenant_id = ? AND template_key = ?", 912194, "in_app").Count(&releaseCount).Error; err != nil {
		t.Fatal(err)
	}
	if releaseCount != 1 {
		t.Fatalf("default in_app template must record a single publish release, got %d", releaseCount)
	}
	var existingCount int64
	if err := database.WithContext(systemCtx).Model(&model.SupplyChainNotificationTemplateRevision{}).
		Where("tenant_id = ? AND template_key = ?", 912195, "in_app").Count(&existingCount).Error; err != nil {
		t.Fatal(err)
	}
	if existingCount != 1 {
		t.Fatalf("existing in_app template must not be duplicated, got %d", existingCount)
	}
	var disabledSourceCount int64
	if err := database.WithContext(systemCtx).Model(&model.SupplyChainNotificationTemplateState{}).
		Where("tenant_id = ? AND template_key = ?", 912196, "in_app").Count(&disabledSourceCount).Error; err != nil {
		t.Fatal(err)
	}
	if disabledSourceCount != 0 {
		t.Fatalf("disabled source template tenant must not receive a default in_app template, got %d", disabledSourceCount)
	}
	var nilMigration *SupplyChainInAppTemplateMigration
	if err := nilMigration.Up(context.Background()); err == nil {
		t.Fatal("nil migration must fail closed")
	}
	if err := NewSupplyChainInAppTemplateMigration(nil).Up(context.Background()); err == nil {
		t.Fatal("nil database must fail closed")
	}
	if err := NewSupplyChainInAppTemplateMigration(database).Up(nil); err == nil {
		t.Fatal("nil context must fail closed")
	}
	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, nil)
	registered, ok := registry.Get("v3.194.0")
	if _, matches := registered.(*SupplyChainInAppTemplateMigration); !ok || !matches {
		t.Fatalf("v3.194.0 must be registered, got exists=%t type=%T", ok, registered)
	}
	if registered.Version() != "v3.194.0" || registered.Name() == "" || registered.Description() == "" {
		t.Fatalf("migration metadata invalid: %s %s %s", registered.Version(), registered.Name(), registered.Description())
	}
}
