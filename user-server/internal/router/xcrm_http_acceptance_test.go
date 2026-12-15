//go:build integration

package router

import (
	"os"
	"os/exec"
	"testing"

	"hivemtk-user/internal/model"
)

func TestXCRMProductionSchemaAndHTTP(t *testing.T) {
	fixture := newRouterInboxAcceptance(t)
	schema := fixture.database.Migrator()
	for _, field := range []struct {
		model  any
		column string
	}{
		{&model.Customer{}, "crm_origins"},
		{&model.Customer{}, "business_type"},
		{&model.Customer{}, "requirement_category"},
		{&model.CustomerTagAssignment{}, "sources"},
		{&model.FollowupRecord{}, "opportunity_id"},
		{&model.FollowupRecord{}, "opportunity_ref"},
		{&model.FollowUpReminder{}, "plan_record_id"},
		{&model.ExternalOrder{}, "source_account_id"},
	} {
		if !schema.HasColumn(field.model, field.column) {
			t.Fatalf("生产迁移缺少 %T.%s", field.model, field.column)
		}
	}
	if !schema.HasIndex(&model.ExternalOrder{}, "idx_external_orders_source_account_id") {
		t.Fatal("生产迁移缺少订单来源账号索引")
	}
	var databaseName string
	if err := fixture.database.Raw("SELECT current_database()").Scan(&databaseName).Error; err != nil {
		t.Fatal(err)
	}
	command := exec.CommandContext(t.Context(), "python3", "../../../scripts/api_verify_full.py", "crm")
	command.Env = append(os.Environ(),
		"HIVEMTK_BASE="+fixture.server.URL,
		"HIVEMTK_ADMIN=029-router-admin-1", "HIVEMTK_ADMIN_PASS="+fixture.password,
		"HIVEMTK_DB_HOST=127.0.0.1", "HIVEMTK_DB_PORT=8217", "HIVEMTK_DB_NAME="+databaseName,
		"HIVEMTK_DB_USER="+os.Getenv("POSTGRES_TEST_USER"),
		"HIVEMTK_DB_PASSWORD="+os.Getenv("POSTGRES_TEST_PASSWORD"),
		"HIVEMTK_ALLOW_EXTERNAL_AI=", "NO_PROXY=127.0.0.1", "no_proxy=127.0.0.1",
	)
	output, err := command.CombinedOutput()
	t.Log(string(output))
	if err != nil {
		t.Fatal(err)
	}
}
