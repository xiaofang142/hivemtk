package bridge

import (
	"context"
	"hivemtk-user/internal/capregistry"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const unk4Platform = "sagex"
const unk4Channel = "douyin_web" // HTTP 入参走别名，platform 是规范名（与 p3d 测试同款双名夹具）
const unk4Account = "1"
const unk4Conv = "conv_unk4"

func newUnknownAckHandler(t *testing.T) (*gorm.DB, *BridgeIngestHandler, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	database, h, fixture := newCanonicalAckHandler(t, unk4Channel, "unknown-ack")
	if err := database.Exec("DELETE FROM message_hub WHERE group_code = ?", unk4Platform).Error; err != nil {
		t.Fatalf("清理失败: %v", err)
	}
	h.ingress = service.NewInboxIngressService(capregistry.AuthorizeBridgeSubmission)
	return database, h, fixture.Code
}

func doAckRequest(t *testing.T, h *BridgeIngestHandler, identifyCode, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest("POST", "/api/bridge/outbox/ack?channel="+unk4Channel+"&account_id="+unk4Account, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Channel-Identify-Code", identifyCode)
	rr := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rr)
	c.Request = req
	h.AckBridgeOutbox(c)
	return rr
}

func seedAckPendingRow(t *testing.T, h *BridgeIngestHandler, msgID string) {
	t.Helper()
	hub := &model.MessageHub{
		GroupCode:      unk4Platform,
		AccountID:      unk4Account,
		ConversationID: unk4Conv,
		MsgID:          msgID,
		MsgType:        "text",
		Content:        msgID,
		Direction:      "outbound",
		Status:         "pending",
	}
	if err := h.ingress.DeliverOutbound(localBridgeDeliveryContext(t, tenant.WithTenantID(context.Background(), 1), unk4Platform, unk4Account, "text", ""), hub); err != nil {
		t.Fatalf("seed 失败: %v", err)
	}
}

func readAckRow(t *testing.T, db *gorm.DB, msgID string) (status, pushError string) {
	t.Helper()
	var row struct {
		Status    string
		PushError string
	}
	if err := db.Model(&model.MessageHub{}).
		Select("status, push_error").
		Where("group_code = ? AND msg_id = ?", unk4Platform, msgID).
		Scan(&row).Error; err != nil {
		t.Fatalf("回读 %s 失败: %v", msgID, err)
	}
	return row.Status, row.PushError
}

func TestAckBridgeOutbox_UnknownStatus_V1Body(t *testing.T) {
	db, h, identifyCode := newUnknownAckHandler(t)
	seedAckPendingRow(t, h, "mh:unk4-v1")

	rr := doAckRequest(t, h, identifyCode, `{"msg_ids":["mh:unk4-v1"],"status":"unknown"}`)
	if rr.Code != http.StatusUpgradeRequired {
		t.Fatalf("无scope旧ACK必须426，实际 %d: %s", rr.Code, rr.Body.String())
	}
	status, pushError := readAckRow(t, db, "mh:unk4-v1")
	if status != "pending" || pushError != "" {
		t.Errorf("旧ACK不得改写行: status=%q push_error=%q", status, pushError)
	}
}

func TestAckBridgeOutbox_UnknownStatus_ScopedItems(t *testing.T) {
	db, h, identifyCode := newUnknownAckHandler(t)
	seedAckPendingRow(t, h, "mh:unk4-v2")
	claimed := time.Now().UTC().Truncate(time.Microsecond)
	if err := db.Model(&model.MessageHub{}).Where("msg_id = ?", "mh:unk4-v2").Updates(map[string]any{"status": "committing", "claimed_at": claimed, "push_attempts": 1}).Error; err != nil {
		t.Fatal(err)
	}

	body := protocol4AckBody(t, bridgeIdentifyFixture{TenantID: 1, AccountID: unk4Account}, unk4Platform, claimed, BridgeOutboxAckItem{MsgID: "mh:unk4-v2", ConversationID: unk4Conv, Status: "unknown"})
	rr := doAckRequest(t, h, identifyCode, body)
	if rr.Code != http.StatusOK {
		t.Fatalf("期望 200，实际 %d: %s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), `"unknown_items_count":1`) {
		t.Errorf("响应缺少 unknown_items_count=1\n实际: %s", rr.Body.String())
	}
	status, pushError := readAckRow(t, db, "mh:unk4-v2")
	if status != model.BridgeAckStatusUnknown || pushError != "ack_unknown" {
		t.Errorf("行未落 unknown 终态: status=%q push_error=%q", status, pushError)
	}
}

func TestAckBridgeOutbox_BogusStatus_Still400(t *testing.T) {
	db, h, identifyCode := newUnknownAckHandler(t)
	seedAckPendingRow(t, h, "mh:unk4-bad")

	rr := doAckRequest(t, h, identifyCode, `{"msg_ids":["mh:unk4-bad"],"status":"sent"}`)
	if rr.Code != http.StatusUpgradeRequired {
		t.Fatalf("v1必须先拒绝协议，实际 %d: %s", rr.Code, rr.Body.String())
	}

	body := protocol4AckBody(t, bridgeIdentifyFixture{TenantID: 1, AccountID: unk4Account}, unk4Platform, time.Now(), BridgeOutboxAckItem{MsgID: "mh:unk4-bad", ConversationID: unk4Conv, Status: "sent"})
	rr = doAckRequest(t, h, identifyCode, body)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("v4 items status=sent期望400，实际 %d: %s", rr.Code, rr.Body.String())
	}

	if status, _ := readAckRow(t, db, "mh:unk4-bad"); status != "pending" {
		t.Errorf("拒绝后行不得翻转: status=%q", status)
	}
}

func TestAckBridgeOutbox_LegacyDelivered_Rejected(t *testing.T) {
	db, h, identifyCode := newUnknownAckHandler(t)
	seedAckPendingRow(t, h, "mh:unk4-leg")

	rr := doAckRequest(t, h, identifyCode, `{"msg_ids":["mh:unk4-leg"],"status":"delivered"}`)
	if rr.Code != http.StatusUpgradeRequired {
		t.Fatalf("旧delivered ACK必须426，实际 %d: %s", rr.Code, rr.Body.String())
	}
	if status, pushError := readAckRow(t, db, "mh:unk4-leg"); status != "pending" || pushError != "" {
		t.Errorf("旧ACK不得翻转状态: status=%q push_error=%q", status, pushError)
	}
}
