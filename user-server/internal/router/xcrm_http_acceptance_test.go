//go:build integration

package router

import (
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strings"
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
		{&model.Company{}, "tags"},
		{&model.Contact{}, "tags"},
		{&model.Supplier{}, "tags"},
		{&model.ServiceProvider{}, "tags"},
		{&model.CustomerTagAssignment{}, "sources"},
		{&model.CustomerCompanyRelation{}, "source_account_id"},
		{&model.FollowupRecord{}, "source_account_id"},
		{&model.FollowupRecord{}, "opportunity_id"},
		{&model.FollowupRecord{}, "opportunity_ref"},
		{&model.FollowupRecord{}, "reminder_id"},
		{&model.FollowUpReminder{}, "source_account_id"},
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
	t.Run("PreserveLegacyFollowupReferences", func(t *testing.T) {
		tx := fixture.database.Begin()
		if tx.Error != nil {
			t.Fatal(tx.Error)
		}
		defer tx.Rollback()
		const table = "xcrm_legacy_followup_records"
		type legacyFollowup struct {
			ID            int64  `gorm:"primaryKey;autoIncrement"`
			TenantID      uint   `gorm:"not null;default:1;index"`
			RecordID      string `gorm:"type:varchar(32);not null;index"`
			OpportunityID *int64 `gorm:"index"`
			ReminderID    string `gorm:"type:varchar(32);not null;default:'';index"`
		}
		if err := tx.Table(table).Migrator().CreateTable(&legacyFollowup{}); err != nil {
			t.Fatal(err)
		}
		opportunityID := int64(4294967297)
		original := legacyFollowup{TenantID: 1, RecordID: "legacy", OpportunityID: &opportunityID, ReminderID: strings.Repeat("r", 32)}
		if err := tx.Table(table).Create(&original).Error; err != nil {
			t.Fatal(err)
		}
		if err := tx.Table(table).AutoMigrate(&model.FollowupRecord{}); err != nil {
			t.Fatal(err)
		}
		var migrated model.FollowupRecord
		if err := tx.Table(table).First(&migrated, original.ID).Error; err != nil {
			t.Fatal(err)
		}
		if migrated.OpportunityID == nil || *migrated.OpportunityID != opportunityID || migrated.ReminderID != original.ReminderID || migrated.OpportunityRef != "" || migrated.SourceAccountID != "" {
			t.Fatalf("旧跟进关联迁移错误 %+v", migrated)
		}
		created := model.FollowupRecord{TenantID: 1, RecordID: "new", ReminderID: strings.Repeat("n", 64), OpportunityRef: "opp_new", SourceAccountID: "11"}
		if err := tx.Table(table).Create(&created).Error; err != nil {
			t.Fatal(err)
		}
		var saved model.FollowupRecord
		if err := tx.Table(table).First(&saved, created.ID).Error; err != nil {
			t.Fatal(err)
		}
		if saved.ReminderID != created.ReminderID || saved.OpportunityRef != created.OpportunityRef || saved.SourceAccountID != created.SourceAccountID {
			t.Fatalf("新跟进关联回读错误 %+v", saved)
		}
	})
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
	t.Run("CrossOriginCSVReceipt", func(t *testing.T) {
		const origin = "https://console.example"
		previousOrigins := allowedCORSOrigins
		allowedCORSOrigins = []string{origin}
		t.Cleanup(func() { allowedCORSOrigins = previousOrigins })
		fixture.login(t, 2)
		request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, fixture.server.URL+"/api/manage/crm/export?format=csv&keyword=xcrm-no-match", nil)
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Origin", origin)
		request.Header.Set("Authorization", "Bearer "+fixture.tokens[2])
		response, err := fixture.server.Client().Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		headers := response.Header
		if response.StatusCode != http.StatusOK || !strings.HasPrefix(headers.Get("Content-Type"), "text/csv") || headers.Get("Access-Control-Allow-Origin") != origin {
			t.Fatalf("跨域 CSV 响应不符 HTTP=%d type=%q origin=%q", response.StatusCode, headers.Get("Content-Type"), headers.Get("Access-Control-Allow-Origin"))
		}
		exposed := strings.Split(headers.Get("Access-Control-Expose-Headers"), ",")
		for _, name := range []string{"X-Export-Job-ID", "X-Total-Count", "X-Sensitive-Masked"} {
			if !slices.ContainsFunc(exposed, func(value string) bool { return strings.EqualFold(strings.TrimSpace(value), name) }) {
				t.Errorf("浏览器无法读取 %s", name)
			}
		}
		masked := headers.Get("X-Sensitive-Masked")
		if !strings.HasPrefix(headers.Get("X-Export-Job-ID"), "exp_") || headers.Get("X-Total-Count") != "0" || (masked != "true" && masked != "false") {
			t.Fatal("空结果导出缺少有效批次、零行总数或脱敏标记")
		}
	})
}
