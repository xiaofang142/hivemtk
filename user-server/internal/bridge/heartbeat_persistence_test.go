package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelbus"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

type heartbeatFailingRepo struct {
	*recordingBridgeAccountRepo
}

func (r *heartbeatFailingRepo) MarkVerifiedAccountOnline(context.Context, string, string) error {
	return errors.New("online storage unavailable")
}

func TestHeartbeatRejectsUnresolvedIdentity(t *testing.T) {
	w := runHeartbeatRequest(t, &BridgeIngestHandler{}, "", "personalwx", "unverified")
	if w.Code != http.StatusNotFound {
		t.Fatalf("unverified heartbeat returned %d: %s", w.Code, w.Body.String())
	}
}

func TestHeartbeatProbeDoesNotClaimOnline(t *testing.T) {
	w := runHeartbeatRequest(t, &BridgeIngestHandler{}, "", "", "")
	var result map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusOK || result["online"] != false {
		t.Fatalf("transport probe claimed online state: %d %v", w.Code, result)
	}
}

func TestHeartbeatPropagatesOnlineWriteFailure(t *testing.T) {
	_, handler, fixture := newCanonicalAckHandler(t, "personalwx", "heartbeat-failure")
	previous := GlobalBridgeAccountRepo
	RegisterBridgeAccountRepo(&heartbeatFailingRepo{newRecordingBridgeAccountRepo()})
	t.Cleanup(func() { RegisterBridgeAccountRepo(previous) })
	w := runHeartbeatRequest(t, handler, fixture.Code, "personalwx", fixture.AccountID)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("failed online write returned %d: %s", w.Code, w.Body.String())
	}
}

func TestHeartbeatRegistersVerifiedAccount(t *testing.T) {
	db, handler, fixture := newCanonicalAckHandler(t, "personalwx", "heartbeat-first")
	previous := GlobalBridgeAccountRepo
	RegisterBridgeAccountRepo(NewBridgeAccountRepository(db))
	t.Cleanup(func() { RegisterBridgeAccountRepo(previous) })
	w := runHeartbeatRequest(t, handler, fixture.Code, "personalwx", fixture.AccountID)
	if w.Code != http.StatusOK {
		t.Fatalf("verified heartbeat returned %d: %s", w.Code, w.Body.String())
	}
	var account model.BridgeAccount
	if err := db.Where("channel = ? AND account_id = ?", "personalwx", fixture.AccountID).First(&account).Error; err != nil {
		t.Fatalf("heartbeat acknowledged without account row: %v", err)
	}
	if account.Status != "online" || account.LastSyncAt == nil {
		t.Fatalf("online state not persisted: %+v", account)
	}
}

func TestHeartbeatRejectsOtherAccount(t *testing.T) {
	_, handler, fixture := newCanonicalAckHandler(t, "personalwx", "heartbeat-mismatch")
	w := runHeartbeatRequest(t, handler, fixture.Code, "personalwx", "9999999")
	if w.Code != http.StatusForbidden {
		t.Fatalf("mismatched account returned %d: %s", w.Code, w.Body.String())
	}
}

func TestHeartbeatRefreshesOnlyTheVerifiedTenantAccount(t *testing.T) {
	database := testutil.NewTestDB(t, &model.BridgeAccount{})
	modeOn(t)
	previous := GlobalBridgeAccountRepo
	RegisterBridgeAccountRepo(NewBridgeAccountRepository(database))
	t.Cleanup(func() { RegisterBridgeAccountRepo(previous) })
	for _, tenantID := range []uint{baTenantA, baTenantB} {
		account := model.BridgeAccount{
			TenantID: tenantID, Channel: "douyin", AccountID: "shared", Status: "offline",
			UserID: 17, AgentID: 23, AccountName: "already registered",
		}
		if err := database.WithContext(baCtx(tenantID)).Create(&account).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := touchBridgeAccountOnline(tenant.WithSystemScope(t.Context()), "douyin", "unbound"); !errors.Is(err, ErrBridgeTenantUnresolved) {
		t.Errorf("expected unresolved tenant, got %v", err)
	}
	if err := touchBridgeAccountOnline(tenant.WithSystemScope(baCtx(baTenantA)), "douyin", "shared"); err != nil {
		t.Fatal(err)
	}
	accounts := baRawRows(t, database)
	if len(accounts) != 2 {
		t.Fatalf("expected exactly two registered accounts, got %d", len(accounts))
	}
	for _, account := range accounts {
		if account.UserID != 17 || account.AgentID != 23 || account.AccountName != "already registered" {
			t.Errorf("heartbeat changed owner, agent or name in tenant %d", account.TenantID)
		}
		if account.TenantID == baTenantA && (account.Status != "online" || account.LastSyncAt == nil) {
			t.Error("verified account was not marked online")
		}
		if account.TenantID == baTenantB && (account.Status != "offline" || account.LastSyncAt != nil) {
			t.Error("heartbeat changed the other tenant's account")
		}
	}
}

func TestTouchLastSyncRespectsDeadline(t *testing.T) {
	db := testutil.NewTestDB(t, &model.BridgeAccount{})
	seedBridgeAccountRow(t, db, "personalwx", "deadline", "offline", nil)
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	if err := NewBridgeAccountRepository(db).TouchLastSync(ctx, "personalwx", "deadline"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expired write context returned %v", err)
	}
}

func runHeartbeatRequest(t *testing.T, handler *BridgeIngestHandler, code, channel, account string) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(map[string]string{"schema_version": channelbus.SchemaVersion, "action": "heartbeat", "channel": channel, "account_id": account})
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/gateway", strings.NewReader(string(body)))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Request.Header.Set("X-Channel-Identify-Code", code)
	handler.HandleGateway(c)
	return w
}
