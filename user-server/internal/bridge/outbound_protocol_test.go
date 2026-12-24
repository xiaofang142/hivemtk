package bridge

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/service"
)

func protocol4AckBody(t *testing.T, fixture bridgeIdentifyFixture, platform string, claimed time.Time, items ...BridgeOutboxAckItem) string {
	t.Helper()
	for i := range items {
		items[i].TenantID = fixture.TenantID
		items[i].Platform = platform
		items[i].AccountID = fixture.AccountID
		items[i].ClaimedAt = claimed.Format(time.RFC3339Nano)
		items[i].PushAttempts = 1
	}
	body, err := json.Marshal(BridgeOutboxAckRequest{V: dto.BridgeOutboundProtocol, Items: items})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func TestOutboundProtocol_RejectsLegacyBeforeClaimOrAck(t *testing.T) {
	database, handler, fixture := newCanonicalAckHandler(t, "douyin", "legacy-rejected")
	row := model.MessageHub{TenantID: fixture.TenantID, GroupCode: "douyin", AccountID: fixture.AccountID, MsgID: "legacy", ConversationID: "conversation", Direction: "outbound", MsgType: "text", Status: "pending"}
	if err := database.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(method, "/outbox?channel=douyin&account_id="+fixture.AccountID, strings.NewReader(`{"msg_ids":["legacy"]}`))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Request.Header.Set("X-Channel-Identify-Code", fixture.Code)
		if method == http.MethodGet {
			handler.GetBridgeOutbox(c)
		} else {
			handler.AckBridgeOutbox(c)
		}
		if w.Code != http.StatusUpgradeRequired {
			t.Fatalf("旧协议必须426且不得领取或确认：method=%s code=%d body=%s", method, w.Code, w.Body.String())
		}
	}
	if err := database.First(&row, row.ID).Error; err != nil || row.Status != "pending" || row.ClaimedAt != nil {
		t.Fatalf("旧协议不得改写状态：row=%+v err=%v", row, err)
	}
}

func TestOutboundProtocol_DispositionKeepsConversationFence(t *testing.T) {
	recorder := &ackDispositionRecorder{}
	handler := NewBridgeIngestHandler(nil)
	handler.SetOutboxAckDisposition(recorder)
	handler.applyAckDispositions(context.Background(), "douyin", "42", &BridgeOutboxAckRequest{
		V: 4,
		Items: []BridgeOutboxAckItem{
			{MsgID: "same", ConversationID: "current", Status: "delivered"},
			{MsgID: "same", ConversationID: "cancelled", Status: "delivered"},
		},
	}, &service.AckOutboundResult{Items: []service.AckOutboundItem{
		{MsgID: "same", ConversationID: "current", Status: "acked"},
		{MsgID: "same", ConversationID: "cancelled", Status: "stale_claim"},
	}})
	if len(recorder.inputs) != 1 || recorder.inputs[0].ConversationID != "current" {
		t.Fatalf("跨会话同msg_id不得绕过ACK栅栏推进处置：%+v", recorder.inputs)
	}
}

func TestOutboundProtocol_PartialScopeRejectedBeforeAnyAck(t *testing.T) {
	database, handler, fixture := newCanonicalAckHandler(t, "douyin", "partial-scope")
	claimed := time.Now().UTC().Truncate(time.Microsecond)
	row := model.MessageHub{TenantID: fixture.TenantID, GroupCode: "douyin", AccountID: fixture.AccountID, MsgID: "partial", ConversationID: "conversation", Direction: "outbound", MsgType: "text", Status: "committing", ClaimedAt: &claimed, PushAttempts: 1}
	if err := database.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/outbox/ack?channel=douyin&account_id="+fixture.AccountID, strings.NewReader(`{"v":4,"items":[{"msg_id":"partial","conversation_id":"conversation","status":"delivered"}]}`))
	c.Request = c.Request.WithContext(context.Background())
	c.Request.Header.Set("Content-Type", "application/json")
	c.Request.Header.Set("X-Channel-Identify-Code", fixture.Code)
	handler.AckBridgeOutbox(c)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("缺失scope/claim必须400：code=%d body=%s", w.Code, w.Body.String())
	}
	if err := database.First(&row, row.ID).Error; err != nil || row.Status != "committing" {
		t.Fatalf("非法ACK不得终结许可：status=%s err=%v", row.Status, err)
	}
}
