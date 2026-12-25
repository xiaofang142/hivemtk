//go:build integration

package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	agent_runtime "hivemtk-user/internal/aiagent/agent/runtime"
	"hivemtk-user/internal/capregistry"
	"hivemtk-user/internal/channelbot/qq"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/httpclient"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/tracing"
	"hivemtk-user/internal/repository"
)

type qqNativeReceiptHTTP struct {
	mu             sync.Mutex
	applicationID  string
	secret         string
	sourceID       string
	conversationID string
	content        string
	responseBody   string
	chunkContents  []string
	chunkResponses []string
	chunkStatuses  []int
	sendCount      int
	tokenResponses []string
	tokenStatuses  []int
	tokenCount     int
	expectedOrder  []string
	requests       []string
	failures       []string
}

func (platform *qqNativeReceiptHTTP) RoundTrip(request *http.Request) (*http.Response, error) {
	platform.mu.Lock()
	defer platform.mu.Unlock()

	platform.requests = append(platform.requests, request.Method+" "+request.URL.String())
	if len(platform.expectedOrder) > 0 {
		requestIndex := len(platform.requests) - 1
		if requestIndex >= len(platform.expectedOrder) || platform.requests[requestIndex] != platform.expectedOrder[requestIndex] {
			platform.failures = append(platform.failures, fmt.Sprintf("认证与消息 HTTP 顺序不符，第 %d 个请求为 %s", requestIndex+1, platform.requests[requestIndex]))
		}
	}
	var payload map[string]any
	if request.Body != nil {
		defer request.Body.Close()
		if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
			platform.failures = append(platform.failures, "请求 JSON 无法解析: "+err.Error())
		}
	}
	recorder := httptest.NewRecorder()
	recorder.Header().Set("Content-Type", "application/json")
	responseBody := `{"code":99001,"message":"unexpected isolated request"}`
	validRequest := request.Method == http.MethodPost && request.URL.Scheme == "https" && request.URL.Host == "qq-native-receipts.invalid"
	if validRequest {
		switch request.URL.Path {
		case "/app/getAppAccessToken":
			tokenIndex := platform.tokenCount
			platform.tokenCount++
			if payload["appId"] != platform.applicationID || payload["clientSecret"] != platform.secret {
				platform.failures = append(platform.failures, "token 请求未使用当前隔离账号的合成凭据")
			}
			responseBody = `{"access_token":"qq-native-receipts-token","expires_in":7200}`
			if len(platform.tokenResponses) > 0 {
				if tokenIndex >= len(platform.tokenResponses) {
					platform.failures = append(platform.failures, "发生未登记的额外 token 请求")
					responseBody = `{"code":99002,"message":"unexpected isolated token request"}`
					recorder.WriteHeader(http.StatusBadGateway)
				} else {
					responseBody = platform.tokenResponses[tokenIndex]
					if tokenIndex < len(platform.tokenStatuses) && platform.tokenStatuses[tokenIndex] != 0 {
						recorder.WriteHeader(platform.tokenStatuses[tokenIndex])
					}
				}
			}
		case "/v2/users/" + platform.conversationID + "/messages":
			chunkIndex := platform.sendCount
			platform.sendCount++
			expectedContent := platform.content
			if len(platform.chunkContents) > 0 {
				if chunkIndex >= len(platform.chunkContents) {
					platform.failures = append(platform.failures, "发生未登记的额外分块发送")
				} else {
					expectedContent = platform.chunkContents[chunkIndex]
				}
			}
			if request.Header.Get("Authorization") != "QQBot qq-native-receipts-token" {
				platform.failures = append(platform.failures, "发送授权头与隔离 token 不符")
			}
			if payload["msg_id"] != platform.sourceID || payload["content"] != expectedContent || payload["msg_seq"] != float64(chunkIndex+1) {
				platform.failures = append(platform.failures, fmt.Sprintf("发送目标、正文或序号不符: %+v", payload))
			}
			responseBody = platform.responseBody
			if len(platform.chunkResponses) > 0 {
				if chunkIndex >= len(platform.chunkResponses) {
					platform.failures = append(platform.failures, "缺少该分块的隔离平台响应")
				} else {
					responseBody = platform.chunkResponses[chunkIndex]
				}
			}
			if chunkIndex < len(platform.chunkStatuses) && platform.chunkStatuses[chunkIndex] != 0 {
				recorder.WriteHeader(platform.chunkStatuses[chunkIndex])
			}
		default:
			validRequest = false
		}
	}
	if !validRequest {
		platform.failures = append(platform.failures, "拒绝未登记的渠道 HTTP: "+request.Method+" "+request.URL.String())
		recorder.WriteHeader(http.StatusBadGateway)
	}
	_, _ = recorder.WriteString(responseBody)
	response := recorder.Result()
	response.Request = request
	return response, nil
}

func (platform *qqNativeReceiptHTTP) snapshot() ([]string, []string) {
	platform.mu.Lock()
	defer platform.mu.Unlock()
	return append([]string(nil), platform.requests...), append([]string(nil), platform.failures...)
}

type qqNativeReceiptFixture struct {
	ctx           context.Context
	database      *gorm.DB
	service       *WebhookService
	source        *model.MessageHub
	payload       *ParsedPayload
	platform      *qqNativeReceiptHTTP
	accountID     string
	qqAccountID   uint
	correlationID string
	nativeID      string
	content       string
}

func newQQNativeReceiptFixture(t *testing.T, responseBody string) *qqNativeReceiptFixture {
	t.Helper()
	t.Setenv("CI", "1")
	const tenantID uint = 630903
	globalConfigParamMu.RLock()
	previousConfig := globalConfigParam
	globalConfigParamMu.RUnlock()
	t.Cleanup(func() { SetGlobalForTest(previousConfig) })
	t.Cleanup(QQAPIBaseURLOverrideForTest("https://qq-native-receipts.invalid"))
	if tenant.IsMultiTenant() {
		config := GlobalConfigParam()
		const baseKey = "channelbot.qq_api_base_url"
		config.mu.Lock()
		config.cache[tenantCachePrefix(tenantID)+baseKey] = config.cache[baseKey]
		config.mu.Unlock()
	}

	identity := uuid.NewString()
	platform := &qqNativeReceiptHTTP{
		applicationID:  "synthetic-qq-app-" + identity,
		secret:         "synthetic-qq-secret-" + identity,
		sourceID:       "qq-native-in-" + identity,
		conversationID: "qq-receipts-user-" + identity,
		content:        "QQ receipt isolation " + identity,
	}
	nativeID := "qq-native-out-" + identity
	if responseBody == "" {
		responseBody = fmt.Sprintf(`{"code":0,"data":{"msg_id":%q}}`, nativeID)
	}
	platform.responseBody = responseBody

	previousDefaultTransport := http.DefaultTransport
	previousDefaultClient := http.DefaultClient
	previousSharedClient := httpclient.Client
	previousQQClient := qqAPIHTTPClient
	isolatedClient := &http.Client{
		Timeout:   10 * time.Second,
		Transport: platform,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	http.DefaultTransport = platform
	http.DefaultClient = isolatedClient
	httpclient.Client = isolatedClient
	qqAPIHTTPClient = isolatedClient
	t.Cleanup(func() {
		http.DefaultTransport = previousDefaultTransport
		http.DefaultClient = previousDefaultClient
		httpclient.Client = previousSharedClient
		qqAPIHTTPClient = previousQQClient
	})
	t.Cleanup(func() {
		_, failures := platform.snapshot()
		if len(failures) != 0 {
			t.Errorf("隔离 HTTP 夹具不满足前置条件，不能视为业务 RED: %v", failures)
		}
	})

	database := senderTestDB(t)
	ctx, cancel := context.WithTimeout(tenant.WithTenantID(context.Background(), tenantID), 30*time.Second)
	t.Cleanup(cancel)
	accountID := seedCanonicalOutboundAccount(t, database, tenantID, "qq", "qq-native-receipts-"+identity)
	accountNumber, err := strconv.ParseUint(accountID, 10, 64)
	if err != nil || accountNumber == 0 {
		t.Fatalf("隔离 canonical 账号 ID 非法: %q err=%v", accountID, err)
	}
	if err := database.WithContext(ctx).Model(&model.ChannelAccount{}).
		Where("tenant_id = ? AND id = ?", tenantID, accountNumber).
		Updates(map[string]any{"auto_reply_agent_id": 1, "private_reply_enabled": true}).Error; err != nil {
		t.Fatalf("配置隔离账号自动回复策略失败: %v", err)
	}
	if err := database.WithContext(ctx).Create(&model.AdapterAccount{
		ID: uint(accountNumber), TenantID: tenantID, GroupCode: "sagex", AccountName: "qq-native-receipts-" + identity,
		AppID: platform.applicationID, AppSecret: platform.secret, Status: 1,
	}).Error; err != nil {
		t.Fatalf("播种隔离 QQ 账号失败: %v", err)
	}
	correlationID := "qq-receipts-correlation-" + identity
	ctx = OutboundCorrelationToContext(ctx, correlationID)
	source := &model.MessageHub{
		TenantID: tenantID, GroupCode: "qq", AccountID: accountID,
		MsgID: "qq-internal-source-" + identity, Direction: "inbound", Status: "received", MsgType: model.MsgTypeText,
		ConversationID: platform.conversationID, SenderID: platform.conversationID,
		ReceiverID: accountID, Content: "synthetic inbound question", SentAt: time.Now(),
		Extra: model.JSONMap{"channel_msg_id": platform.sourceID, "account_namespace": "platform"},
	}
	if err := database.WithContext(ctx).Create(source).Error; err != nil {
		t.Fatalf("播种隔离入站消息失败: %v", err)
	}
	source.Extra["turn_id"] = tracing.BusinessTurnID(tenantID, source.GroupCode, accountID, source.ConversationID, source.MsgID)
	if err := database.WithContext(ctx).Model(source).Where("tenant_id = ?", tenantID).Update("extra", source.Extra).Error; err != nil {
		t.Fatalf("保存隔离入站回合标识失败: %v", err)
	}
	payload := &ParsedPayload{
		EventID: "qq-receipts-event-" + identity,
		Sender:  source.SenderID, ChatID: source.ConversationID, Content: source.Content,
	}
	t.Cleanup(func() { agent_runtime.ReleaseReply(payload.EventID) })
	return &qqNativeReceiptFixture{
		ctx: ctx, database: database, source: source, payload: payload, platform: platform,
		accountID: accountID, qqAccountID: uint(accountNumber), correlationID: correlationID,
		nativeID: nativeID, content: platform.content,
		service: &WebhookService{
			messageHubRepo: repository.NewMessageHubRepositoryWithDB(database),
			delayedRepo:    repository.NewDelayedOutboundRepositoryWithDB(database),
			qqIntegration:  NewQQIntegrationService(),
			senders:        map[WebhookChannel]channelSender{},
		},
	}
}

func newQQBridgeReceiptFixture(t *testing.T) *qqNativeReceiptFixture {
	t.Helper()
	fixture := newQQNativeReceiptFixture(t, "")
	useLegacyBridgeFixture(t)
	fixture.ctx = localBridgeSubmitContextCustomEdition(t, fixture.ctx, "qq", fixture.accountID, model.MsgTypeText)
	return fixture
}

func (fixture *qqNativeReceiptFixture) outboundQuery() *gorm.DB {
	return fixture.database.WithContext(fixture.ctx).
		Where("tenant_id = ? AND group_code = ? AND account_id = ? AND conversation_id = ? AND direction = ?",
			fixture.source.TenantID, fixture.source.GroupCode, fixture.accountID, fixture.source.ConversationID, "outbound")
}

func (fixture *qqNativeReceiptFixture) canonical(t *testing.T) *model.MessageHub {
	t.Helper()
	var canonical model.MessageHub
	if err := fixture.outboundQuery().Where("msg_id = ?", outboundHubMsgID(ChannelQQ, fixture.correlationID)).First(&canonical).Error; err != nil {
		t.Fatalf("读取隔离 canonical 失败，不能视为目标业务断言 RED: %v", err)
	}
	return &canonical
}

func (fixture *qqNativeReceiptFixture) assertSingleCanonical(t *testing.T, canonical *model.MessageHub) {
	t.Helper()
	var rows []model.MessageHub
	if err := fixture.outboundQuery().Order("id").Find(&rows).Error; err != nil {
		t.Fatalf("读取整个隔离会话出站事实失败: %v", err)
	}
	if len(rows) != 1 || rows[0].ID != canonical.ID {
		t.Errorf("一次逻辑回复只能有一条 canonical 本地出站事实，实际 %d 条: %+v", len(rows), rows)
	}
	if canonical.Extra["canonical_outbound"] != true || canonical.Extra["correlation_id"] != fixture.correlationID || canonical.Extra["source_message_id"] != fixture.source.MsgID {
		t.Errorf("canonical 身份或内部源关系丢失: %+v", canonical.Extra)
	}
}

func (fixture *qqNativeReceiptFixture) assertNoRetry(t *testing.T) {
	t.Helper()
	var retries int64
	if err := fixture.database.WithContext(fixture.ctx).Model(&DelayedOutboundReply{}).
		Where("tenant_id = ? AND group_code = ? AND account_id = ? AND conversation_id = ?",
			fixture.source.TenantID, fixture.source.GroupCode, fixture.accountID, fixture.source.ConversationID).
		Count(&retries).Error; err != nil {
		t.Fatalf("查询隔离出站重试队列失败: %v", err)
	}
	if retries != 0 {
		t.Errorf("本逻辑回复不得自动入重试队列，实际 %d 条", retries)
	}
}

func (fixture *qqNativeReceiptFixture) assertHTTPCalls(t *testing.T, sends int) {
	t.Helper()
	requests, failures := fixture.platform.snapshot()
	expected := []string{}
	if sends > 0 {
		expected = append(expected, "POST https://qq-native-receipts.invalid/app/getAppAccessToken")
		for send := 0; send < sends; send++ {
			expected = append(expected, "POST https://qq-native-receipts.invalid/v2/users/"+fixture.source.ConversationID+"/messages")
		}
	}
	if !slices.Equal(requests, expected) {
		t.Errorf("隔离渠道 HTTP 序列不符，期望 %v，实际 %v", expected, requests)
	}
	if len(failures) != 0 {
		t.Errorf("渠道 HTTP 夹具断言失败: %v", failures)
	}
}

func (fixture *qqNativeReceiptFixture) send() (bool, error) {
	return fixture.service.sendOutbound(fixture.ctx, ChannelQQ, fixture.accountID,
		fixture.payload, fixture.content, fixture.source, nil)
}

func (fixture *qqNativeReceiptFixture) sendSDK(t *testing.T) (qq.MessageSendResult, error) {
	t.Helper()
	result, sendErr := fixture.service.qqIntegration.SendMessageWithReceipts(fixture.ctx, fixture.qqAccountID,
		fixture.source.ConversationID, QQOutboundMsgID(fixture.source), fixture.content)
	var outboundCount int64
	if err := fixture.outboundQuery().Model(&model.MessageHub{}).Count(&outboundCount).Error; err != nil || outboundCount != 0 {
		t.Fatalf("SDK 回执接口不得另建出站行，实际 %d 条，err=%v", outboundCount, err)
	}
	fixture.assertNoRetry(t)
	return result, sendErr
}

func (fixture *qqNativeReceiptFixture) reenter(t *testing.T) (bool, error) {
	t.Helper()
	payload := *fixture.payload
	payload.EventID = "qq-receipts-reentry-" + uuid.NewString()
	t.Cleanup(func() { agent_runtime.ReleaseReply(payload.EventID) })
	return fixture.service.sendOutbound(fixture.ctx, ChannelQQ, fixture.accountID,
		&payload, fixture.content, fixture.source, nil)
}

func (fixture *qqNativeReceiptFixture) assertBridgePending(t *testing.T, content string) *model.MessageHub {
	t.Helper()
	fixture.assertHTTPCalls(t, 0)
	canonical := fixture.canonical(t)
	fixture.assertSingleCanonical(t, canonical)
	fixture.assertNoRetry(t)
	if canonical.Status != OutboundStatusPending || canonical.ClaimedAt != nil || canonical.PushAttempts != 0 {
		t.Fatalf("QQ 入队后应等待桥端首次认领，实际 %+v", canonical)
	}
	if canonical.PlatformMsgID != "" || len(readOutboundParityReceipts(t, canonical)) != 0 || canonical.Extra["unknown"] == true || canonical.Extra["partial"] == true {
		t.Fatalf("桥端认领前不得生成平台投递结果，实际 %+v", canonical)
	}
	if canonical.SenderID != fixture.accountID || canonical.ReceiverID != fixture.source.SenderID || canonical.Content != content || canonical.Extra["target_type"] != "private" {
		t.Fatalf("QQ 桥接私聊账号、目标或正文不符，期望正文 %q，实际 %+v", content, canonical)
	}
	return canonical
}

func TestQQOutboundReceipts_BridgeSenderQueuesWithoutNativeID(t *testing.T) {
	fixture := newQQBridgeReceiptFixture(t)
	sender, ok := fixture.service.outboundSenderFor(ChannelQQ)
	if _, bridge := sender.(*bridgeOutboxSender); !ok || !bridge {
		t.Fatalf("QQ 应由 bridgeOutboxSender 承接，实际 %T", sender)
	}
	lifecycle := newOutboundLifecycle(fixture.service.ensureOutboundLifecycleStore())
	canonical, err := lifecycle.Begin(fixture.ctx, outboundLifecycleRequest{
		Channel: ChannelQQ, AccountID: fixture.accountID, Payload: fixture.payload,
		Content: fixture.content, Source: fixture.source, Origin: OutboundOriginAI,
	})
	if err != nil {
		t.Fatalf("准备真实 pending canonical 失败: %v", err)
	}
	var sendErr error
	fail := func(err error) { sendErr = err }
	result := sender.Send(outboundCanonicalToContext(fixture.ctx, canonical), &OutboundRequest{
		Channel: ChannelQQ, AccountID: fixture.accountID, Payload: fixture.payload,
		Content: fixture.content, Hub: canonical, Fail: fail, FailUntracked: fail,
	})
	if sendErr != nil || result == nil || !result.Queued || result.Sent || result.Unknown || result.Partial {
		t.Fatalf("QQ 桥接 sender 只能确认入队，实际 result=%+v err=%v", result, sendErr)
	}
	if result.PlatformMsgID != "" || len(result.Receipts) != 0 {
		t.Fatalf("桥接入队不得伪造原生回执，实际 %+v", result)
	}
	if row := fixture.assertBridgePending(t, fixture.content); row.ID != canonical.ID {
		t.Fatalf("sender 必须复用已有出站行，期望 ID=%d，实际 %d", canonical.ID, row.ID)
	}
}

func TestQQOutboundReceipts_SingleCanonicalFact(t *testing.T) {
	fixture := newQQBridgeReceiptFixture(t)
	if queued, err := fixture.send(); !queued || err != nil {
		t.Fatalf("QQ 桥接入队应成功，实际 queued=%v err=%v", queued, err)
	}
	canonical := fixture.assertBridgePending(t, fixture.content)
	if QQOutboundMsgID(canonical) != fixture.platform.sourceID {
		t.Fatalf("QQ 入站原生锚点未随出站行保留，实际 %+v", canonical.Extra)
	}
	if queued, err := fixture.send(); queued || err != nil {
		t.Fatalf("相同 EventID 必须幂等跳过，实际 queued=%v err=%v", queued, err)
	}
	if after := fixture.assertBridgePending(t, fixture.content); after.ID != canonical.ID {
		t.Fatalf("相同 EventID 改变了待投行，期望 ID=%d，实际 %d", canonical.ID, after.ID)
	}
	queued, err := fixture.reenter(t)
	channelErr := AsChannelError(err)
	if queued || channelErr == nil || channelErr.Category != CategoryBadRequest || channelErr.Retryable || !strings.Contains(channelErr.Raw, "duplicate") {
		t.Fatalf("新事件同文案必须拒绝重复入队，实际 queued=%v err=%v", queued, err)
	}
	var rows []model.MessageHub
	if err := fixture.outboundQuery().Order("id").Find(&rows).Error; err != nil {
		t.Fatalf("查询重复入队后的出站行失败 %v", err)
	}
	if len(rows) != 2 || rows[0].ID != canonical.ID || rows[0].Status != OutboundStatusPending ||
		rows[1].Status != "failed" || rows[1].Extra["delivery_kind"] != "audit" || rows[1].Extra["duplicate_of"] != canonical.MsgID {
		t.Fatalf("同文案重入只能留下原待投行及指向它的审计行，实际 %+v", rows)
	}
	fixture.assertHTTPCalls(t, 0)
	fixture.assertNoRetry(t)
}

func TestQQOutboundReceipts_BridgeAckIsTerminalAndIdempotent(t *testing.T) {
	for _, status := range []string{model.BridgeAckStatusDelivered, model.BridgeAckStatusUnknown, model.BridgeAckStatusFailed} {
		t.Run(status, func(t *testing.T) {
			fixture := newQQBridgeReceiptFixture(t)
			batches := repository.NewReplyMessageBatchRepositoryWithDB(fixture.database)
			identity := repository.ReplyMessageBatchIdentity{CanonicalAccountID: fixture.qqAccountID, GroupCode: "qq", Namespace: "platform", AccountID: fixture.accountID, ConversationID: fixture.source.ConversationID}
			if err := batches.Register(fixture.ctx, identity, int64(fixture.source.ID)); err != nil {
				t.Fatal(err)
			}
			batch, err := batches.Claim(fixture.ctx, identity, 1, time.Minute)
			if err != nil || batch == nil {
				t.Fatalf("未认领 QQ 入站批次，错误 %v", err)
			}
			fixture.ctx = context.WithValue(fixture.ctx, replyMessageBatchClaimContextKey{}, &replyMessageBatchClaim{repository: batches, identity: identity, batch: batch})
			if queued, err := fixture.send(); !queued || err != nil {
				t.Fatalf("QQ 桥接入队应成功，实际 queued=%v err=%v", queued, err)
			}
			canonical := fixture.assertBridgePending(t, fixture.content)
			ingress := NewInboxIngressService(capregistry.AuthorizeBridgeSubmission)
			rows, err := ingress.ClaimPendingOutbound(fixture.ctx, "qq", fixture.accountID, 2)
			if err != nil || len(rows) != 1 || rows[0].ID != canonical.ID || rows[0].Status != "inflight" || rows[0].PushAttempts != 1 {
				t.Fatalf("QQ outbox 应仅认领原待投行一次，实际 rows=%+v err=%v", rows, err)
			}
			items := commitOutboundAckItems(t, ingress, fixture.ctx, rows...)
			items[0].Status = status
			ack, err := ingress.AckOutboundClaims(fixture.ctx, "qq", fixture.accountID, items)
			if err != nil || ack == nil || ack.AffectedCount != 1 || len(ack.Items) != 1 || ack.Items[0].TerminalStatus != status {
				t.Fatalf("首次 ACK 应结算为 %q，实际 ack=%+v err=%v", status, ack, err)
			}
			ack, err = ingress.AckOutboundClaims(fixture.ctx, "qq", fixture.accountID, items)
			if err != nil || ack == nil || ack.AffectedCount != 0 || ack.DuplicateCount != 1 {
				t.Fatalf("同租约 ACK 重入不得重复结算，实际 ack=%+v err=%v", ack, err)
			}
			if status == model.BridgeAckStatusUnknown {
				if queued, err := fixture.reenter(t); queued || err == nil || !strings.Contains(err.Error(), "unknown") {
					t.Fatalf("桥端确认 unknown 后同一逻辑回复不得重发，实际 queued=%v err=%v", queued, err)
				}
			}
			rows, err = ingress.ClaimPendingOutbound(fixture.ctx, "qq", fixture.accountID, 2)
			if err != nil || len(rows) != 0 {
				t.Fatalf("终态 %q 不得再次认领，实际 rows=%+v err=%v", status, rows, err)
			}
			after := fixture.canonical(t)
			if after.ID != canonical.ID || after.Status != status || after.PushAttempts != 1 || after.PlatformMsgID != "" || len(readOutboundParityReceipts(t, after)) != 0 {
				t.Fatalf("桥接 ACK 不得改变出站身份、重复下发或伪造 SDK 回执，实际 %+v", after)
			}
			if status == model.BridgeAckStatusUnknown && after.PushError != "ack_unknown" {
				t.Fatalf("未知投递必须保留桥端 ACK 来源，实际 %q", after.PushError)
			}
			fixture.assertSingleCanonical(t, after)
			fixture.assertNoRetry(t)
			fixture.assertHTTPCalls(t, 0)
		})
	}
}

func TestQQOutboundReceipts_SDKPreservesNativeID(t *testing.T) {
	fixture := newQQNativeReceiptFixture(t, "")
	result, err := fixture.sendSDK(t)
	fixture.assertHTTPCalls(t, 1)
	if err != nil || result.Unknown || result.Partial || result.PlatformMsgID != fixture.nativeID {
		t.Fatalf("QQ SDK 应返回单条原生 ID %q，实际 result=%+v err=%v", fixture.nativeID, result, err)
	}
	want := qq.MessageReceipt{ArtifactID: "text", PlatformMsgID: fixture.nativeID, Status: OutboundArtifactSent}
	if len(result.Receipts) != 1 || result.Receipts[0] != want {
		t.Fatalf("单条 QQ SDK 回执应为 %+v，实际 %+v", want, result.Receipts)
	}
}

func TestQQOutboundReceipts_SDKEmptyNativeIDIsUnknownAndNotRetried(t *testing.T) {
	tests := []struct {
		name         string
		responseBody string
	}{
		{name: "missing_data", responseBody: `{"code":0}`},
		{name: "missing_msg_id", responseBody: `{"code":0,"data":{}}`},
		{name: "empty_msg_id", responseBody: `{"code":0,"data":{"msg_id":""}}`},
		{name: "blank_msg_id", responseBody: `{"code":0,"data":{"msg_id":"   "}}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fixture := newQQNativeReceiptFixture(t, test.responseBody)
			result, sendErr := fixture.sendSDK(t)
			fixture.assertHTTPCalls(t, 1)
			if sendErr == nil || !result.Unknown || result.Partial || result.PlatformMsgID != "" || len(result.Receipts) != 1 {
				t.Fatalf("空原生 ID 应返回错误及一份 unknown 回执，实际 result=%+v err=%v", result, sendErr)
			}
			receipt := result.Receipts[0]
			if receipt.ArtifactID != "text" || receipt.Status != OutboundArtifactUnknown || receipt.PlatformMsgID != "" || receipt.Error == "" {
				t.Fatalf("空原生 ID 必须保留未知原因且不得伪造消息号，实际 %+v", receipt)
			}
		})
	}
}

func TestQQOutboundReceipts_BridgeQueuesWithoutValidNativeAnchor(t *testing.T) {
	tests := []struct {
		name     string
		sourceID any
	}{
		{name: "missing"},
		{name: "empty", sourceID: ""},
		{name: "wrong_type", sourceID: uint64(630903)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fixture := newQQBridgeReceiptFixture(t)
			delete(fixture.source.Extra, "channel_msg_id")
			if test.sourceID != nil {
				fixture.source.Extra["channel_msg_id"] = test.sourceID
			}
			if err := fixture.database.WithContext(fixture.ctx).Model(fixture.source).
				Where("tenant_id = ?", fixture.source.TenantID).Update("extra", fixture.source.Extra).Error; err != nil {
				t.Fatalf("保存缺原生源 ID 的隔离入站消息失败: %v", err)
			}
			if queued, err := fixture.send(); !queued || err != nil {
				t.Fatalf("QQ 桥接应允许无官方锚点入队，实际 queued=%v err=%v", queued, err)
			}
			canonical := fixture.assertBridgePending(t, fixture.content)
			if anchor := QQOutboundMsgID(canonical); anchor != "" {
				t.Fatalf("缺失或无效的入站锚点不得转换为原生 ID，实际 %q", anchor)
			}
		})
	}
}

func TestQQOutboundReceipts_ExistingUnknownIsNotResent(t *testing.T) {
	fixture := newQQBridgeReceiptFixture(t)
	lifecycle := newOutboundLifecycle(fixture.service.ensureOutboundLifecycleStore())
	canonical, err := lifecycle.Begin(fixture.ctx, outboundLifecycleRequest{
		Channel: ChannelQQ, AccountID: fixture.accountID, Payload: fixture.payload,
		Content: fixture.content, Source: fixture.source, Origin: OutboundOriginAI,
	})
	if err != nil {
		t.Fatalf("准备隔离 unknown 前置行失败: %v", err)
	}
	receipts := []OutboundArtifactReceipt{
		{ArtifactID: "text:1", Status: OutboundArtifactSent, PlatformMsgID: fixture.nativeID},
		{ArtifactID: "text:2", Status: OutboundArtifactUnknown, Error: "missing native receipt"},
	}
	canonical, err = lifecycle.Settle(fixture.ctx, canonical, &OutboundResult{Partial: true, Unknown: true, Receipts: receipts}, nil)
	if err != nil || canonical == nil || canonical.Status != OutboundStatusUnknown {
		t.Fatalf("通过真实 lifecycle 预置 unknown 失败: row=%+v err=%v", canonical, err)
	}
	sent, sendErr := fixture.reenter(t)
	fixture.assertHTTPCalls(t, 0)
	if sent || sendErr == nil || !strings.Contains(sendErr.Error(), "unknown") {
		t.Errorf("既有 unknown 必须明确拒绝重发，实际 sent=%v err=%v", sent, sendErr)
	}
	after := fixture.canonical(t)
	if after.ID != canonical.ID || after.Status != OutboundStatusUnknown || after.PlatformMsgID != fixture.nativeID ||
		after.Extra["partial"] != true || after.Extra["unknown"] != true || after.Extra["retryable"] != false {
		t.Fatalf("unknown 重入改变前缀确认事实或未知终态，实际 %+v", after)
	}
	if got := readOutboundParityReceipts(t, after); !slices.Equal(got, receipts) {
		t.Fatalf("禁止重发时必须原样保留分块回执，期望 %+v，实际 %+v", receipts, got)
	}
	fixture.assertSingleCanonical(t, after)
	fixture.assertNoRetry(t)
}

func TestQQOutboundReceipts_SDKMultipartPreservesEveryReceiptWithoutReplay(t *testing.T) {
	for _, scenario := range []string{"complete", "second_receipt_missing", "second_rejected"} {
		t.Run(scenario, func(t *testing.T) {
			fixture := newQQNativeReceiptFixture(t, "")
			firstNativeID := fixture.nativeID + "-first"
			secondNativeID := fixture.nativeID + "-second"
			fixture.platform.chunkContents = []string{strings.Repeat("片", qq.QQMessageMaxLenEffective()), "尾"}
			fixture.content = strings.Join(fixture.platform.chunkContents, "")
			fixture.platform.chunkResponses = []string{
				fmt.Sprintf(`{"code":0,"data":{"msg_id":%q}}`, firstNativeID),
				fmt.Sprintf(`{"code":0,"data":{"msg_id":%q}}`, secondNativeID),
			}
			secondStatus := OutboundArtifactSent
			if scenario == "second_receipt_missing" {
				fixture.platform.chunkResponses[1] = `{"code":0,"data":{}}`
				secondStatus = OutboundArtifactUnknown
			}
			if scenario == "second_rejected" {
				fixture.platform.chunkResponses[1] = `{"code":400340,"message":"isolated content rejected"}`
				fixture.platform.chunkStatuses = []int{http.StatusOK, http.StatusBadRequest}
				secondStatus = OutboundArtifactFailed
			}
			result, sendErr := fixture.sendSDK(t)
			fixture.assertHTTPCalls(t, 2)
			if result.PlatformMsgID != firstNativeID || len(result.Receipts) != 2 {
				t.Fatalf("分块回复应保留首条已确认消息号和两份回执，实际 %+v", result)
			}
			first, second := result.Receipts[0], result.Receipts[1]
			if first.ArtifactID != "text:1" || first.PlatformMsgID != firstNativeID || first.Status != OutboundArtifactSent || first.Error != "" {
				t.Fatalf("第一分块原生成功回执丢失，实际 %+v", first)
			}
			if second.ArtifactID != "text:2" || second.Status != secondStatus {
				t.Fatalf("第二分块应独立记录状态 %q，实际 %+v", secondStatus, second)
			}
			if scenario == "complete" {
				if sendErr != nil || result.Partial || result.Unknown || second.PlatformMsgID != secondNativeID || second.Error != "" {
					t.Fatalf("全部分块确认后应保留两个原生 ID，实际 result=%+v err=%v", result, sendErr)
				}
			} else if sendErr == nil || !result.Partial || !result.Unknown || second.PlatformMsgID != "" || second.Error == "" {
				t.Fatalf("部分提交应标记 partial/unknown 并保留第二块错误，实际 result=%+v err=%v", result, sendErr)
			}
		})
	}
}

func (fixture *qqNativeReceiptFixture) assertHTTPSequence(t *testing.T) {
	t.Helper()
	requests, failures := fixture.platform.snapshot()
	if !slices.Equal(requests, fixture.platform.expectedOrder) {
		t.Errorf("认证与消息 HTTP 序列不符，期望 %v，实际 %v", fixture.platform.expectedOrder, requests)
	}
	if len(failures) != 0 {
		t.Errorf("隔离 HTTP 脚本未成立，不能视为业务 RED: %v", failures)
	}
}

func TestQQOutboundReceipts_SDKInitialTokenRateLimitStopsBeforeMessagePost(t *testing.T) {
	fixture := newQQNativeReceiptFixture(t, "")
	fixture.platform.tokenResponses = []string{`{"code":100001,"message":"rate limit exceeded"}`}
	fixture.platform.tokenStatuses = []int{http.StatusOK}
	fixture.platform.expectedOrder = []string{
		"POST https://qq-native-receipts.invalid/app/getAppAccessToken",
	}
	result, sendErr := fixture.sendSDK(t)
	fixture.assertHTTPSequence(t)
	if sendErr == nil || result.PlatformMsgID != "" || result.Partial || result.Unknown || len(result.Receipts) != 1 {
		t.Fatalf("首 token 限流应在消息提交前失败，实际 result=%+v err=%v", result, sendErr)
	}
	receipt := result.Receipts[0]
	if receipt.ArtifactID != "text" || receipt.Status != OutboundArtifactFailed || receipt.PlatformMsgID != "" || !strings.Contains(receipt.Error, "100001") {
		t.Fatalf("首 token 失败应只保留限流错误，实际 %+v", receipt)
	}
}

func TestQQOutboundReceipts_SDKConfirmedPrefixTokenRefreshFailureIsUnknownWithoutReplay(t *testing.T) {
	fixture := newQQNativeReceiptFixture(t, "")
	firstNativeID := fixture.nativeID + "-confirmed-prefix"
	fixture.platform.chunkContents = []string{strings.Repeat("片", qq.QQMessageMaxLenEffective()), "尾"}
	fixture.content = strings.Join(fixture.platform.chunkContents, "")
	fixture.platform.tokenResponses = []string{
		`{"access_token":"qq-native-receipts-token","expires_in":7200}`,
		`{"code":100001,"message":"rate limit exceeded"}`,
	}
	fixture.platform.tokenStatuses = []int{http.StatusOK, http.StatusOK}
	fixture.platform.chunkResponses = []string{
		fmt.Sprintf(`{"code":0,"data":{"msg_id":%q}}`, firstNativeID),
		`{"code":401,"message":"isolated token expired"}`,
	}
	fixture.platform.chunkStatuses = []int{http.StatusOK, http.StatusUnauthorized}
	fixture.platform.expectedOrder = []string{
		"POST https://qq-native-receipts.invalid/app/getAppAccessToken",
		"POST https://qq-native-receipts.invalid/v2/users/" + fixture.source.ConversationID + "/messages",
		"POST https://qq-native-receipts.invalid/v2/users/" + fixture.source.ConversationID + "/messages",
		"POST https://qq-native-receipts.invalid/app/getAppAccessToken",
	}
	result, sendErr := fixture.sendSDK(t)
	fixture.assertHTTPSequence(t)
	if sendErr == nil || !result.Partial || !result.Unknown || result.PlatformMsgID != firstNativeID || len(result.Receipts) != 2 {
		t.Fatalf("首块确认后刷新 token 失败必须保留前缀和 partial/unknown，实际 result=%+v err=%v", result, sendErr)
	}
	first, second := result.Receipts[0], result.Receipts[1]
	if first.ArtifactID != "text:1" || first.PlatformMsgID != firstNativeID || first.Status != OutboundArtifactSent {
		t.Fatalf("已确认前缀的成功回执丢失，实际 %+v", first)
	}
	if second.ArtifactID != "text:2" || second.PlatformMsgID != "" || second.Status != OutboundArtifactUnknown || !strings.Contains(second.Error, "100001") {
		t.Fatalf("第二块必须独立保留刷新失败且不得复用首块 ID，实际 %+v", second)
	}
}

func TestQQOutboundReceipts_RecoversPassiveAnchorFromCanonicalInboundRow(t *testing.T) {
	fixture := newQQBridgeReceiptFixture(t)
	inMemory := *fixture.source
	inMemory.Extra = model.JSONMap{"account_namespace": "platform"}
	sent, sendErr := fixture.service.sendOutbound(fixture.ctx, ChannelQQ, fixture.accountID,
		fixture.payload, fixture.content, &inMemory, nil)
	if !sent || sendErr != nil {
		t.Fatalf("canonical 入站行持有被动回复锚点时出站必须成功: sent=%v err=%v", sent, sendErr)
	}
	canonical := fixture.assertBridgePending(t, fixture.content)
	if got, _ := canonical.Extra["channel_msg_id"].(string); got != fixture.platform.sourceID {
		t.Errorf("canonical Extra.channel_msg_id = %q, want %q（回查结果必须随建行落库，重试才不丢锚点）", got, fixture.platform.sourceID)
	}
	if QQOutboundMsgID(&inMemory) != "" {
		t.Fatalf("补全锚点不应修改入参，实际 %+v", inMemory.Extra)
	}
}

func TestQQOutboundReceipts_GatewaySourceWithoutAnchorQueuesPlainText(t *testing.T) {
	fixture := newQQBridgeReceiptFixture(t)
	delete(fixture.source.Extra, "channel_msg_id")
	fixture.source.Extra["account_namespace"] = "channel"
	fixture.source.Extra["bridge"] = true
	if err := fixture.database.WithContext(fixture.ctx).Model(fixture.source).
		Where("tenant_id = ?", fixture.source.TenantID).Update("extra", fixture.source.Extra).Error; err != nil {
		t.Fatalf("保存网关来源入站消息失败: %v", err)
	}
	plainText := fixture.content
	fixture.content = "**" + plainText + "**"
	if queued, err := fixture.send(); !queued || err != nil {
		t.Fatalf("网关来源无官方锚点时应正常入队，实际 queued=%v err=%v", queued, err)
	}
	canonical := fixture.assertBridgePending(t, plainText)
	if QQOutboundMsgID(canonical) != "" || canonical.Extra["account_namespace"] != "channel" || canonical.Extra["bridge"] != true {
		t.Fatalf("桥接入队应保留网关账号来源且不得伪造官方锚点，实际 %+v", canonical.Extra)
	}
}

func TestQQPassiveAnchorHydrationRejectsCrossTenantSource(t *testing.T) {
	fixture := newQQNativeReceiptFixture(t, "")
	crossTenantHub := &model.MessageHub{
		TenantID: fixture.source.TenantID + 1,
		Extra:    model.JSONMap{"source_message_id": fixture.source.MsgID},
	}
	hydrated := fixture.service.hydrateQQPassiveReplyAnchor(fixture.ctx, ChannelQQ, fixture.accountID, crossTenantHub)
	if got := QQOutboundMsgID(hydrated); got != "" {
		t.Errorf("跨租户不得借用被动回复锚点，实际 %q", got)
	}
	if hydrated != crossTenantHub {
		t.Error("拒绝时不得替换原 hub")
	}
}

func TestQQPassiveAnchorHydrationRequiresInboundSource(t *testing.T) {
	fixture := newQQNativeReceiptFixture(t, "")
	if err := fixture.database.WithContext(fixture.ctx).Model(fixture.source).
		Where("tenant_id = ?", fixture.source.TenantID).Update("direction", "outbound").Error; err != nil {
		t.Fatalf("改写来源行方向失败: %v", err)
	}
	hub := &model.MessageHub{
		TenantID: fixture.source.TenantID,
		Extra:    model.JSONMap{"source_message_id": fixture.source.MsgID},
	}
	hydrated := fixture.service.hydrateQQPassiveReplyAnchor(fixture.ctx, ChannelQQ, fixture.accountID, hub)
	if got := QQOutboundMsgID(hydrated); got != "" {
		t.Errorf("出站来源行不得充当被动回复锚点，实际 %q", got)
	}
}
