package bridge

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

func submitGatewayReport(t *testing.T, handler *BridgeIngestHandler, identifyCode, body string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, "/api/channelbus/gateway", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Channel-Identify-Code", identifyCode)
	response := httptest.NewRecorder()
	requestContext, _ := gin.CreateTestContext(response)
	requestContext.Request = request
	handler.HandleGateway(requestContext)
	return response
}

func decodeGatewayReport(t *testing.T, response *httptest.ResponseRecorder) UnifiedChannelGatewayResponse {
	t.Helper()
	if response.Code != http.StatusOK {
		t.Fatalf("期望网关受理请求，实际状态 %d，响应 %s", response.Code, response.Body.String())
	}
	var report UnifiedChannelGatewayResponse
	if err := json.Unmarshal(response.Body.Bytes(), &report); err != nil {
		t.Fatalf("解析网关回执失败: %v", err)
	}
	return report
}

func TestGatewayReport_RejectsNonCanonicalSchemaBeforeIngress(t *testing.T) {
	for _, schemaVersion := range []string{"", "1.0", "2.0"} {
		t.Run(fmt.Sprintf("schema_%q", schemaVersion), func(t *testing.T) {
			called := false
			handler := &BridgeIngestHandler{mockHandle: func(context.Context, *model.MessageEvent) (*service.InboxIngressResult, error) {
				called = true
				return &service.InboxIngressResult{Accepted: true}, nil
			}}
			response := submitGatewayReport(t, handler, "unused", fmt.Sprintf(`{"schema_version":%q,"action":"report","channel":"qq","messages":[]}`, schemaVersion))
			if response.Code != http.StatusBadRequest || called || !strings.Contains(response.Body.String(), "unsupported schema_version") {
				t.Fatalf("期望非法协议在入栈前被拒绝，状态 %d，调用 %v，响应 %s", response.Code, called, response.Body.String())
			}
		})
	}
}

func TestGatewaySageXReport_DuplicateEventsUsePersistedInboxIdentity(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Channel{}, &model.ChannelAccount{}, &model.MessageHub{}, &model.ChannelRouteRule{}, &model.FeedbackRecordORM{})
	modeOn(t)
	fixture := seedCanonicalBridgeFixture(t, database, 18, "qq", "duplicate-inbox-identity")
	handler := NewBridgeIngestHandler(service.NewInboxIngressService())
	body := `{"schema_version":"hivemtk.channel.v1","action":"report","channel":"qq","messages":[{"event_id":"same-notification","conversation_id":"chat","sender_id":"peer","sender_type":"unknown","msg_type":"text","content":"hello","client_source":"sagex"},{"event_id":"same-notification","conversation_id":"chat","sender_id":"peer","sender_type":"unknown","msg_type":"text","content":"hello","client_source":"sagex"}]}`
	first := decodeGatewayReport(t, submitGatewayReport(t, handler, fixture.Code, body))
	if len(first.Acks) != 2 || first.Acks[0].EventID != "same-notification" || first.Acks[0].Status != "accepted" || first.Acks[1].Status != "duplicate" {
		t.Fatalf("期望同批逐条 accepted/duplicate，实际 %+v", first.Acks)
	}
	replayed := decodeGatewayReport(t, submitGatewayReport(t, handler, fixture.Code, body))
	if len(replayed.Acks) != 2 || replayed.Acks[0].Status != "duplicate" || replayed.Acks[1].Status != "duplicate" {
		t.Fatalf("期望重发全部 duplicate，实际 %+v", replayed.Acks)
	}
	ctx := tenant.WithTenantID(context.Background(), fixture.TenantID)
	var persisted []model.MessageHub
	if err := database.WithContext(ctx).Where("platform = ? AND account_id = ? AND msg_id = ?", "qq", fixture.AccountID, "same-notification").Find(&persisted).Error; err != nil {
		t.Fatal(err)
	}
	if len(persisted) != 1 || persisted[0].Content != "hello" || persisted[0].Extra["sagex"] != true {
		t.Fatalf("期望只保存一条原文及 SageX 来源，实际 %+v", persisted)
	}
}

func TestGatewaySageXReport_ContentUsesCurrentInboxPolicy(t *testing.T) {
	for _, contentCase := range []struct {
		name, content, msgType, mediaURL string
		persistedRows                    int
	}{
		{"image_placeholder", "[图片]", "text", "", 0},
		{"audio_placeholder", "[语音]", "text", "", 0},
		{"image_with_media", "[图片]", "image", "/media/test-image.png", 1},
		{"empty_unrecognized_notification", "", "text", "", 1},
		{"legacy_multi_image_text", "[3张图片]", "text", "", 1},
	} {
		t.Run(contentCase.name, func(t *testing.T) {
			database := testutil.NewTestDB(t, &model.Channel{}, &model.ChannelAccount{}, &model.MessageHub{}, &model.ChannelRouteRule{}, &model.FeedbackRecordORM{})
			modeOn(t)
			fixture := seedCanonicalBridgeFixture(t, database, 18, "personal_wx", contentCase.name)
			handler := NewBridgeIngestHandler(service.NewInboxIngressService())
			body := fmt.Sprintf(`{"schema_version":"hivemtk.channel.v1","action":"report","channel":"personal_wx","messages":[{"event_id":"content-policy","conversation_id":"chat","sender_id":"peer","sender_type":"unknown","msg_type":%q,"content":%q,"media_url":%q,"client_source":"sagex"}]}`, contentCase.msgType, contentCase.content, contentCase.mediaURL)
			report := decodeGatewayReport(t, submitGatewayReport(t, handler, fixture.Code, body))
			if len(report.Acks) != 1 || report.Acks[0].Status != "accepted" {
				t.Fatalf("期望现行 Inbox 策略受理，实际 %+v", report.Acks)
			}
			ctx := tenant.WithTenantID(context.Background(), fixture.TenantID)
			var persisted []model.MessageHub
			if err := database.WithContext(ctx).Where("platform = ? AND account_id = ? AND msg_id = ?", "personal_wx", fixture.AccountID, "content-policy").Find(&persisted).Error; err != nil {
				t.Fatal(err)
			}
			if len(persisted) != contentCase.persistedRows {
				t.Fatalf("期望 %d 条消息，实际 %d 条", contentCase.persistedRows, len(persisted))
			}
			if len(persisted) > 0 && (persisted[0].Content != contentCase.content || persisted[0].MediaURL != contentCase.mediaURL || persisted[0].IsAIReply) {
				t.Fatalf("期望原文及媒体地址保持、无 AI 回复，实际 %+v", persisted[0])
			}
		})
	}
}
