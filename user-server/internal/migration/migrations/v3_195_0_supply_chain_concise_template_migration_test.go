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

func TestSupplyChainConciseTemplateMigrationStripsOnlyRetiredLinksIdempotently(t *testing.T) {
	database := testutil.NewTestDB(t,
		&model.SupplyChainNotificationTemplateRevision{},
		&model.SupplyChainNotificationTemplateState{},
		&model.SupplyChainNotificationTemplateRelease{},
	)
	systemCtx := tenant.WithSystemScope(context.Background())
	seed := func(value any) {
		t.Helper()
		if err := database.WithContext(systemCtx).Create(value).Error; err != nil {
			t.Fatalf("seed concise template migration fixture %T: %v", value, err)
		}
	}
	feishuBody := "需求方：{{ buyer_lead }}\n服务方：{{ seller_lead }}\n需求方证据：{{ buyer_evidence_url }}\n需求方会话：{{ buyer_conversation_url }}\n服务方证据：{{ seller_evidence_url }}\n服务方会话：{{ seller_conversation_url }}\n线索详情：{{ detail_url }}"
	feishuSchema := `[{"name":"buyer_lead","type":"text","required":true},{"name":"seller_lead","type":"text","required":true},{"name":"buyer_evidence_url","type":"url","required":false},{"name":"buyer_conversation_url","type":"url","required":false},{"name":"seller_evidence_url","type":"url","required":false},{"name":"seller_conversation_url","type":"url","required":false},{"name":"detail_url","type":"url","required":true}]`
	feishuRevision := model.SupplyChainNotificationTemplateRevision{
		ID: "concise-migration-feishu-5", TenantID: 912201, TemplateKey: "feishu", Version: 5,
		Title: "供应链撮合线索", Body: feishuBody, VariableSchemaJSON: feishuSchema,
		SensitivityPolicy: "full_lead", RenderMode: "multipart", Status: "active", CreatedBy: 7,
	}
	seed(&feishuRevision)
	seed(&model.SupplyChainNotificationTemplateState{TenantID: 912201, TemplateKey: "feishu", ActiveVersion: 5, Disabled: false, Version: 4, UpdatedBy: 7})

	conciseBody := "需求方：{{ buyer_lead }}\n服务方：{{ seller_lead }}\n线索详情：{{ detail_url }}"
	conciseSchema := `[{"name":"buyer_lead","type":"text"},{"name":"seller_lead","type":"text"},{"name":"detail_url","type":"url"}]`
	seed(&model.SupplyChainNotificationTemplateRevision{
		ID: "concise-migration-wecom-2", TenantID: 912201, TemplateKey: "wecom", Version: 2,
		Title: "已有精简模板", Body: conciseBody, VariableSchemaJSON: conciseSchema,
		SensitivityPolicy: "full_lead", RenderMode: "single", Status: "active", CreatedBy: 7,
	})
	seed(&model.SupplyChainNotificationTemplateState{TenantID: 912201, TemplateKey: "wecom", ActiveVersion: 2, Disabled: false, Version: 2, UpdatedBy: 7})

	seed(&model.SupplyChainNotificationTemplateRevision{
		ID: "concise-migration-disabled-1", TenantID: 912202, TemplateKey: "feishu", Version: 1,
		Title: "停用模板", Body: feishuBody, VariableSchemaJSON: feishuSchema,
		SensitivityPolicy: "full_lead", RenderMode: "multipart", Status: "active", CreatedBy: 0,
	})
	seed(&model.SupplyChainNotificationTemplateState{TenantID: 912202, TemplateKey: "feishu", ActiveVersion: 1, Disabled: true, Version: 1, UpdatedBy: 0})

	migrationInstance := NewSupplyChainConciseTemplateMigration(database)
	for range 2 {
		if err := migrationInstance.Up(context.Background()); err != nil {
			t.Fatalf("migration Up: %v", err)
		}
	}

	var feishuRevisions []model.SupplyChainNotificationTemplateRevision
	if err := database.WithContext(systemCtx).
		Where("tenant_id = ? AND template_key = ?", 912201, "feishu").
		Order("version ASC").Find(&feishuRevisions).Error; err != nil {
		t.Fatal(err)
	}
	if len(feishuRevisions) != 2 {
		t.Fatalf("expected original plus one concise revision, got %d", len(feishuRevisions))
	}
	created := feishuRevisions[1]
	if created.Version != 6 || created.Title != feishuRevision.Title ||
		created.SensitivityPolicy != feishuRevision.SensitivityPolicy ||
		created.RenderMode != feishuRevision.RenderMode || created.Status != "active" {
		t.Fatalf("concise revision must preserve template metadata: %+v", created)
	}
	wantBody := "需求方：{{ buyer_lead }}\n服务方：{{ seller_lead }}\n线索详情：{{ detail_url }}"
	if created.Body != wantBody {
		t.Fatalf("concise body mismatch:\ngot:  %q\nwant: %q", created.Body, wantBody)
	}
	var createdSchema any
	if err := json.Unmarshal([]byte(created.VariableSchemaJSON), &createdSchema); err != nil {
		t.Fatal(err)
	}
	wantSchema := `[{"name":"buyer_lead","type":"text","required":true},{"name":"seller_lead","type":"text","required":true},{"name":"detail_url","type":"url","required":true}]`
	var expectedSchema any
	if err := json.Unmarshal([]byte(wantSchema), &expectedSchema); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(createdSchema, expectedSchema) {
		t.Fatalf("concise schema mismatch: got %s want %s", created.VariableSchemaJSON, wantSchema)
	}
	var state model.SupplyChainNotificationTemplateState
	if err := database.WithContext(systemCtx).Where("tenant_id = ? AND template_key = ?", 912201, "feishu").First(&state).Error; err != nil {
		t.Fatal(err)
	}
	if state.ActiveVersion != 6 || state.Version != 5 || state.Disabled {
		t.Fatalf("concise template state invalid: %+v", state)
	}
	var release model.SupplyChainNotificationTemplateRelease
	if err := database.WithContext(systemCtx).Where("tenant_id = ? AND template_key = ?", 912201, "feishu").First(&release).Error; err != nil {
		t.Fatal(err)
	}
	if release.Action != "publish" || release.FromVersion != 5 || release.ToVersion != 6 {
		t.Fatalf("concise template release invalid: %+v", release)
	}

	var wecomCount int64
	if err := database.WithContext(systemCtx).Model(&model.SupplyChainNotificationTemplateRevision{}).
		Where("tenant_id = ? AND template_key = ?", 912201, "wecom").Count(&wecomCount).Error; err != nil {
		t.Fatal(err)
	}
	if wecomCount != 1 {
		t.Fatalf("already concise template must not receive a revision, got %d", wecomCount)
	}
	var disabledCount int64
	if err := database.WithContext(systemCtx).Model(&model.SupplyChainNotificationTemplateRevision{}).
		Where("tenant_id = ? AND template_key = ?", 912202, "feishu").Count(&disabledCount).Error; err != nil {
		t.Fatal(err)
	}
	if disabledCount != 1 {
		t.Fatalf("disabled template must not be rewritten, got %d revisions", disabledCount)
	}

	var nilMigration *SupplyChainConciseTemplateMigration
	if err := nilMigration.Up(context.Background()); err == nil {
		t.Fatal("nil migration must fail closed")
	}
	if err := NewSupplyChainConciseTemplateMigration(nil).Up(context.Background()); err == nil {
		t.Fatal("nil database must fail closed")
	}
	if err := NewSupplyChainConciseTemplateMigration(database).Up(nil); err == nil {
		t.Fatal("nil context must fail closed")
	}
	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, nil)
	registered, ok := registry.Get("v3.195.0")
	if _, matches := registered.(*SupplyChainConciseTemplateMigration); !ok || !matches {
		t.Fatalf("v3.195.0 must be registered, got exists=%t type=%T", ok, registered)
	}
	if registered.Version() != "v3.195.0" || registered.Name() == "" || registered.Description() == "" {
		t.Fatalf("migration metadata invalid: %s %s %s", registered.Version(), registered.Name(), registered.Description())
	}
}
