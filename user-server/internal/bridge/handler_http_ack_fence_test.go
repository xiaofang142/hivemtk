package bridge

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"

	"github.com/gin-gonic/gin"
)

func TestAckBridgeOutbox_ClaimFenceValidation(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*BridgeOutboxAckRequest)
		code   int
	}{
		{name: "current scoped claim", code: http.StatusOK},
		{name: "missing items", mutate: func(req *BridgeOutboxAckRequest) { req.Items = nil }, code: http.StatusBadRequest},
		{name: "invalid claimed_at", mutate: func(req *BridgeOutboxAckRequest) { req.Items[0].ClaimedAt = "yesterday" }, code: http.StatusBadRequest},
		{name: "empty claimed_at", mutate: func(req *BridgeOutboxAckRequest) { req.Items[0].ClaimedAt = "" }, code: http.StatusBadRequest},
		{name: "missing attempt", mutate: func(req *BridgeOutboxAckRequest) { req.Items[0].PushAttempts = 0 }, code: http.StatusBadRequest},
		{name: "legacy ids", mutate: func(req *BridgeOutboxAckRequest) { req.MsgIDs = []string{"m1"} }, code: http.StatusBadRequest},
		{
			name: "legacy fence with valid items",
			mutate: func(req *BridgeOutboxAckRequest) {
				req.Fence = map[string]string{"m1": req.Items[0].ClaimedAt}
			},
			code: http.StatusBadRequest,
		},
		{
			name: "malformed fence with valid items",
			mutate: func(req *BridgeOutboxAckRequest) {
				req.Fence = map[string]string{"m1": "not-a-time"}
			},
			code: http.StatusBadRequest,
		},
		{
			name: "invalid second item rejects whole batch",
			mutate: func(req *BridgeOutboxAckRequest) {
				item := req.Items[0]
				item.MsgID = "m2"
				item.ClaimedAt = "yesterday"
				req.Items = append(req.Items, item)
			},
			code: http.StatusBadRequest,
		},
		{
			name: "top level status cannot supply item status",
			mutate: func(req *BridgeOutboxAckRequest) {
				req.Status = "delivered"
				req.Items[0].Status = ""
			},
			code: http.StatusBadRequest,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			database, handler, fixture := newCanonicalAckHandler(t, "douyin", "claim-fence")
			claimed := time.Now().UTC().Truncate(time.Microsecond)
			row := model.MessageHub{TenantID: fixture.TenantID, GroupCode: "douyin", AccountID: fixture.AccountID,
				MsgID: "m1", ConversationID: "c1", Direction: "outbound", MsgType: "text",
				Status: "committing", ClaimedAt: &claimed, PushAttempts: 3}
			if err := database.Create(&row).Error; err != nil {
				t.Fatal(err)
			}
			req := BridgeOutboxAckRequest{V: dto.BridgeOutboundProtocol, Items: []BridgeOutboxAckItem{{
				TenantID: fixture.TenantID, Platform: "douyin", AccountID: fixture.AccountID,
				MsgID: row.MsgID, ConversationID: row.ConversationID, ClaimedAt: claimed.Format(time.RFC3339Nano),
				PushAttempts: row.PushAttempts, Status: "delivered",
			}}}
			if tc.mutate != nil {
				tc.mutate(&req)
			}
			body, err := json.Marshal(req)
			if err != nil {
				t.Fatal(err)
			}
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPost, "/api/channelbus/outbox/ack?channel=douyin&account_id="+fixture.AccountID, strings.NewReader(string(body)))
			c.Request.Header.Set("Content-Type", "application/json")
			c.Request.Header.Set("X-Channel-Identify-Code", fixture.Code)
			handler.AckBridgeOutbox(c)
			if w.Code != tc.code {
				t.Fatalf("ACK栅栏响应应为%d，实际%d：%s", tc.code, w.Code, w.Body.String())
			}
			wantStatus := "committing"
			if tc.code == http.StatusOK {
				wantStatus = "delivered"
			}
			if err := database.First(&row, row.ID).Error; err != nil || row.Status != wantStatus {
				t.Fatalf("ACK后状态应为%s，实际%s，err=%v", wantStatus, row.Status, err)
			}
		})
	}
}
