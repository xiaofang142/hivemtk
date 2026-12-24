package router

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils"
)

func TestDelayedOutboundReconciliationIsTenantScopedAndIdempotent(t *testing.T) {
	setTenantModeForTest(t, tenant.ModeOn)
	engine, database := gateEngineAndDB(t)
	installCommercialGateProbe(t, &commercialGateProbe{moduleEnabled: true, tenantContextOK: true})
	if err := database.AutoMigrate(&model.DelayedOutboundReply{}, &model.OperationLog{}); err != nil {
		t.Fatal(err)
	}
	const otherTenantID = 8042
	sendAt := time.Now().UTC().Add(-time.Hour).Truncate(time.Microsecond)
	rows := []*model.DelayedOutboundReply{
		{TenantID: tenant.DefaultTenantID, GroupCode: "douyin", AccountID: "audit-account", CorrelationID: "audit-first", Status: model.DelayedStatusUnknown, SendAt: sendAt, Content: "private-message-body"},
		{TenantID: tenant.DefaultTenantID, GroupCode: "douyin", AccountID: "audit-account", CorrelationID: "audit-second", Status: model.DelayedStatusUnknown, SendAt: sendAt.Add(time.Minute)},
		{TenantID: otherTenantID, GroupCode: "douyin", AccountID: "audit-account", CorrelationID: "audit-other-tenant", Status: model.DelayedStatusUnknown, SendAt: sendAt},
		{TenantID: tenant.DefaultTenantID, GroupCode: "douyin", AccountID: "audit-account", CorrelationID: "audit-pending", Status: model.DelayedStatusPending, SendAt: sendAt.Add(2 * time.Hour)},
	}
	systemDatabase := database.WithContext(tenant.WithSystemScope(t.Context()))
	if err := systemDatabase.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	_, admin := gateTokens(t)
	staff := gateRoleToken(t, "customer_service")
	otherAdmin, err := utils.NewJWTUtils(utils.DefaultJWTConfig).
		GenerateTokenForTenant(2, "other-admin", "admin", "", 0, 0, otherTenantID)
	if err != nil {
		t.Fatal(err)
	}

	const listPath = "/api/inbox/delayed-outbound-unknown"
	for token, wantStatus := range map[string]int{"": http.StatusUnauthorized, staff: http.StatusForbidden} {
		if status, body := callUnk5(t, engine, http.MethodGet, listPath, token, ""); status != wantStatus {
			t.Fatalf("list access: HTTP %d, want %d: %s", status, wantStatus, body)
		}
	}
	assertList := func(token, query string, wantTotal int, wantID uint) {
		t.Helper()
		status, body := callUnk5(t, engine, http.MethodGet, listPath+query, token, "")
		var response struct {
			Data struct {
				Total int `json:"total"`
				Rows  []struct {
					ID uint `json:"id"`
				} `json:"rows"`
			} `json:"data"`
		}
		if status != http.StatusOK || json.Unmarshal([]byte(body), &response) != nil ||
			response.Data.Total != wantTotal || len(response.Data.Rows) != 1 || response.Data.Rows[0].ID != wantID ||
			strings.Contains(body, "private-message-body") || strings.Contains(body, `"claim_token"`) {
			t.Fatalf("list result: HTTP %d, want total=%d and id=%d without body or claim token: %s", status, wantTotal, wantID, body)
		}
	}
	assertList(admin, "?limit=1", 2, rows[0].ID)
	assertList(admin, "?limit=1&offset=1", 2, rows[1].ID)
	assertList(otherAdmin, "", 1, rows[2].ID)

	reconcile := func(token string, rowID uint, target, evidence string, wantStatus int, wantAffected string) {
		t.Helper()
		request, err := json.Marshal(map[string]any{"id": rowID, "target": target, "evidence": evidence})
		if err != nil {
			t.Fatal(err)
		}
		status, body := callUnk5(t, engine, http.MethodPost, listPath+"/reconcile", token, string(request))
		if status != wantStatus || (wantAffected != "" && !strings.Contains(body, wantAffected)) {
			t.Fatalf("reconcile row %d: HTTP %d, want %d %s: %s", rowID, status, wantStatus, wantAffected, body)
		}
	}
	const evidence = "channel-receipt:test-ack-123"
	reconcile("", rows[0].ID, model.DelayedStatusSent, evidence, http.StatusUnauthorized, "")
	reconcile(staff, rows[0].ID, model.DelayedStatusSent, evidence, http.StatusForbidden, "")
	reconcile(admin, 0, model.DelayedStatusSent, evidence, http.StatusBadRequest, "")
	reconcile(admin, rows[0].ID, model.DelayedStatusSent, " \t ", http.StatusBadRequest, "")
	reconcile(admin, rows[0].ID, model.DelayedStatusFailed, evidence, http.StatusBadRequest, "")
	reconcile(admin, rows[2].ID, model.DelayedStatusSent, evidence, http.StatusOK, `"affected":0`)
	reconcile(admin, rows[3].ID, model.DelayedStatusSent, evidence, http.StatusOK, `"affected":0`)
	reconcile(admin, rows[0].ID, model.DelayedStatusSent, evidence, http.StatusOK, `"affected":1`)
	reconcile(admin, rows[0].ID, model.DelayedStatusSuperseded, "not-the-original-evidence", http.StatusOK, `"affected":0`)
	if err := systemDatabase.Exec(`ALTER TABLE operation_logs ADD CONSTRAINT reject_failed_evidence CHECK (detail <> 'blocked-evidence')`).Error; err != nil {
		t.Fatal(err)
	}
	reconcile(admin, rows[1].ID, model.DelayedStatusPending, "blocked-evidence", http.StatusInternalServerError, "")
	assertList(admin, "", 1, rows[1].ID)
	assertList(otherAdmin, "", 1, rows[2].ID)

	var reconciled model.DelayedOutboundReply
	if err := systemDatabase.First(&reconciled, rows[0].ID).Error; err != nil {
		t.Fatal(err)
	}
	if reconciled.Status != model.DelayedStatusSent || reconciled.SentAt == nil ||
		!strings.Contains(reconciled.LastError, "gate-admin") || !strings.Contains(reconciled.LastError, evidence) ||
		strings.Contains(reconciled.LastError, "not-the-original-evidence") {
		t.Fatalf("reconciliation evidence or transition missing: status=%s sent=%v note=%q", reconciled.Status, reconciled.SentAt, reconciled.LastError)
	}
	const requeueEvidence = "channel-receipt:test-not-sent"
	reconcile(admin, rows[1].ID, model.DelayedStatusPending, requeueEvidence, http.StatusOK, `"affected":1`)
	var requeued model.DelayedOutboundReply
	if err := systemDatabase.First(&requeued, rows[1].ID).Error; err != nil {
		t.Fatal(err)
	}
	if requeued.Status != model.DelayedStatusPending || !requeued.SendAt.After(rows[1].SendAt) {
		t.Fatalf("confirmed unsent row was not requeued: status=%s send_at=%v", requeued.Status, requeued.SendAt)
	}
	var audit []model.OperationLog
	if err := systemDatabase.Where("action = ? AND resource = ?", "reconcile", "delayed_outbound").Order("id ASC").Find(&audit).Error; err != nil {
		t.Fatal(err)
	}
	if len(audit) != 2 {
		t.Fatalf("want one audit row per successful transition, got %d", len(audit))
	}
	for index, want := range []struct{ target, evidence string }{{model.DelayedStatusSent, evidence}, {model.DelayedStatusPending, requeueEvidence}} {
		entry := audit[index]
		if entry.TenantID != tenant.DefaultTenantID || entry.UserID != 1 || entry.Username != "gate-admin" ||
			entry.ResourceID != fmt.Sprint(rows[index].ID) || entry.OldValue != model.DelayedStatusUnknown ||
			entry.NewValue != want.target || entry.Detail != want.evidence {
			t.Fatalf("incorrect audit record: %+v", entry)
		}
	}
}
