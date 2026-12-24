package bridge

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil/outboundfixture"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"
)

func TestCompanionOutboxLogsExcludeCredentialsAndPayload(t *testing.T) {
	database, handler, fixture := newCanonicalAckHandler(t, "personal_wx", "companion-private-log")
	handler.ingress = service.NewInboxIngressService(func(context.Context, string, string, string, time.Time) error { return nil })
	useRecordingRepo(t)
	hub := model.MessageHub{
		TenantID: fixture.TenantID, GroupCode: "personal_wx", AccountID: fixture.AccountID,
		ConversationID: "private-conversation", MsgID: "private-message", Direction: "outbound",
		Status: "pending", MsgType: "text", Content: "private-message-body-sentinel",
		MediaURL: "https://example.invalid/private-media-sentinel",
		Extra:    model.JSONMap{"private_extra": "private-extra-sentinel"},
	}
	outboundfixture.HumanReply(t, database, &hub)
	if err := database.Create(&hub).Error; err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	globalLogger := logger.GetLogger()
	previous := *globalLogger
	*globalLogger = zerolog.New(&output).Level(zerolog.InfoLevel)
	t.Cleanup(func() { *globalLogger = previous })
	query := url.Values{
		"channel": {"personal_wx"}, "account_id": {fixture.AccountID},
		"v":             {"4"},
		"identify_code": {fixture.Code}, "token": {"private-query-token-sentinel"},
		"unknown_secret": {"private-query-extra-sentinel"},
	}.Encode()
	poll := httptest.NewRecorder()
	pollContext, _ := gin.CreateTestContext(poll)
	pollContext.Request = httptest.NewRequest(http.MethodGet, "/outbox?"+query, nil)
	pollContext.Request.Header.Set("X-Channel-Identify-Code", fixture.Code)
	handler.GetBridgeOutbox(pollContext)
	if poll.Code != http.StatusOK || !strings.Contains(poll.Body.String(), hub.Content) {
		t.Fatalf("poll response=%d %s", poll.Code, poll.Body.String())
	}
	if err := database.First(&hub, hub.ID).Error; err != nil {
		t.Fatal(err)
	}
	if hub.ClaimedAt == nil {
		t.Fatal("轮询必须返回可核对的租约")
	}
	body := protocol4AckBody(t, fixture, hub.GroupCode, *hub.ClaimedAt, BridgeOutboxAckItem{MsgID: hub.MsgID, ConversationID: hub.ConversationID, Status: "failed", Error: "private-ack-error-sentinel"})
	ack := httptest.NewRecorder()
	ackContext, _ := gin.CreateTestContext(ack)
	ackContext.Request = httptest.NewRequest(http.MethodPost, "/outbox/ack?"+query, strings.NewReader(body))
	ackContext.Request.Header.Set("Content-Type", "application/json")
	ackContext.Request.Header.Set("X-Channel-Identify-Code", fixture.Code)
	handler.AckBridgeOutbox(ackContext)
	if ack.Code != http.StatusOK {
		t.Fatalf("ack response=%d %s", ack.Code, ack.Body.String())
	}
	logs := output.String()
	for _, event := range []string{"http_outbox_request", "http_outbox_response", "http_outbox_ack_request", "http_outbox_ack_response"} {
		if !strings.Contains(logs, event) {
			t.Errorf("missing log event %s", event)
		}
	}
	for _, private := range []string{
		fixture.Code, "private-query-token-sentinel", "private-query-extra-sentinel",
		hub.Content, hub.MediaURL, "private-extra-sentinel", "private-ack-error-sentinel",
	} {
		if strings.Contains(logs, private) {
			t.Errorf("private value was written to info logs: %q", private)
		}
	}
}
