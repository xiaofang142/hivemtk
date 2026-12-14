package bridge

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil/outboundfixture"
	"hivemtk-user/internal/service"
)

func TestOutboxOnlineWriteFailureDoesNotClaim(t *testing.T) {
	database, handler, fixture := newCanonicalAckHandler(t, "personal_wx", "outbox-online-failure")
	handler.ingress = service.NewInboxIngressService(func(context.Context, string, string, string, time.Time) error { return nil })
	previous := GlobalBridgeAccountRepo
	RegisterBridgeAccountRepo(&heartbeatFailingRepo{newRecordingBridgeAccountRepo()})
	t.Cleanup(func() { RegisterBridgeAccountRepo(previous) })
	hub := model.MessageHub{
		TenantID: fixture.TenantID, Platform: "personal_wx", AccountID: fixture.AccountID,
		ConversationID: "outbox-online-failure", MsgID: "outbox-online-failure",
		Direction: "outbound", Status: "pending", MsgType: "text", Content: "pending test reply",
	}
	outboundfixture.HumanReply(t, database, &hub)
	if err := database.Create(&hub).Error; err != nil {
		t.Fatal(err)
	}
	w := requestOutboxWithIdentity(t, handler, fixture)
	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("online write failure returned %d: %s", w.Code, w.Body.String())
	}
	var stored model.MessageHub
	if err := database.First(&stored, hub.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Status != "pending" || stored.ClaimedAt != nil || stored.PushAttempts != 0 {
		t.Fatalf("online write failure claimed pending row: status=%s claimed=%t attempts=%d", stored.Status, stored.ClaimedAt != nil, stored.PushAttempts)
	}
}

func TestOutboxRequiresOnlineStorage(t *testing.T) {
	_, handler, fixture := newCanonicalAckHandler(t, "personal_wx", "outbox-online-unavailable")
	previous := GlobalBridgeAccountRepo
	RegisterBridgeAccountRepo(nil)
	t.Cleanup(func() { RegisterBridgeAccountRepo(previous) })
	w := requestOutboxWithIdentity(t, handler, fixture)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("missing online storage returned %d: %s", w.Code, w.Body.String())
	}
}

func TestOutboxPersistsOnlineStateBeforeEmptyResponse(t *testing.T) {
	database, handler, fixture := newCanonicalAckHandler(t, "personal_wx", "outbox-online-success")
	if err := database.AutoMigrate(&model.BridgeAccount{}); err != nil {
		t.Fatal(err)
	}
	previous := GlobalBridgeAccountRepo
	RegisterBridgeAccountRepo(NewBridgeAccountRepository(database))
	t.Cleanup(func() { RegisterBridgeAccountRepo(previous) })
	w := requestOutboxWithIdentity(t, handler, fixture)
	var response struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusOK || response.Status != "ok" {
		t.Fatalf("verified poll returned %d: %s", w.Code, w.Body.String())
	}
	var account model.BridgeAccount
	if err := database.Where("channel = ? AND account_id = ?", "personal_wx", fixture.AccountID).First(&account).Error; err != nil {
		t.Fatal(err)
	}
	if account.Status != "online" || account.LastSyncAt == nil {
		t.Fatalf("successful poll did not persist online state: status=%s synced=%t", account.Status, account.LastSyncAt != nil)
	}
}

func requestOutboxWithIdentity(t *testing.T, handler *BridgeIngestHandler, fixture bridgeIdentifyFixture) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/outbox?"+url.Values{"channel": {"personal_wx"}, "account_id": {fixture.AccountID}, "v": {"4"}}.Encode(), nil)
	c.Request.Header.Set("X-Channel-Identify-Code", fixture.Code)
	handler.GetBridgeOutbox(c)
	return w
}
