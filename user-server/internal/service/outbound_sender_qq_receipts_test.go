//go:build integration

package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	agent_runtime "hivemtk-user/internal/aiagent/agent/runtime"
	"hivemtk-user/internal/channelbot/qq"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/httpclient"
	"hivemtk-user/internal/pkg/tenant"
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
	beforeSend     func() error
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
			if platform.beforeSend != nil {
				if err := platform.beforeSend(); err != nil {
					platform.failures = append(platform.failures, err.Error())
				}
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
	correlationID string
	nativeID      string
	content       string
}

func newQQNativeReceiptFixture(t *testing.T, responseBody string) *qqNativeReceiptFixture {
	t.Helper()
	t.Setenv("CI", "1")
	t.Cleanup(DisableAIQuietHoursForTest(true))
	t.Cleanup(QQAPIBaseURLOverrideForTest("https://qq-native-receipts.invalid"))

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
	const tenantID uint = 630903
	ctx, cancel := context.WithTimeout(tenant.WithTenantID(context.Background(), tenantID), 30*time.Second)
	t.Cleanup(cancel)
	accountID := seedCanonicalOutboundAccount(t, database, tenantID, "qq", "qq-native-receipts-"+identity)
	accountNumber, err := strconv.ParseUint(accountID, 10, 64)
	if err != nil || accountNumber == 0 {
		t.Fatalf("隔离 canonical 账号 ID 非法: %q err=%v", accountID, err)
	}
	if err := database.WithContext(ctx).Create(&model.QQAccount{
		ID: uint(accountNumber), TenantID: tenantID, AccountName: "qq-native-receipts-" + identity,
		AppID: platform.applicationID, AppSecret: platform.secret, Status: 1,
	}).Error; err != nil {
		t.Fatalf("播种隔离 QQ 账号失败: %v", err)
	}
	correlationID := "qq-receipts-correlation-" + identity
	ctx = OutboundCorrelationToContext(ctx, correlationID)
	source := &model.MessageHub{
		TenantID: tenantID, Platform: "qq", AccountID: accountID,
		MsgID: "qq-internal-source-" + identity, Direction: "inbound", MsgType: model.MsgTypeText,
		ConversationID: platform.conversationID, SenderID: platform.conversationID,
		ReceiverID: accountID, Content: "synthetic inbound question", SentAt: time.Now(),
		Extra: model.JSONMap{"channel_msg_id": platform.sourceID, "account_namespace": "platform"},
	}
	if err := database.WithContext(ctx).Create(source).Error; err != nil {
		t.Fatalf("播种隔离入站消息失败: %v", err)
	}
	payload := &ParsedPayload{
		EventID: "qq-receipts-event-" + identity,
		Sender:  source.SenderID, ChatID: source.ConversationID, Content: source.Content,
	}
	t.Cleanup(func() { agent_runtime.ReleaseReply(payload.EventID) })
	fixture := &qqNativeReceiptFixture{
		ctx: ctx, database: database, source: source, payload: payload, platform: platform,
		accountID: accountID, correlationID: correlationID, nativeID: nativeID, content: platform.content,
		service: &WebhookService{
			messageHubRepo: repository.NewMessageHubRepositoryWithDB(database),
			delayedRepo:    repository.NewDelayedOutboundRepositoryWithDB(database),
			qqIntegration:  NewQQIntegrationService(),
			senders:        map[WebhookChannel]channelSender{},
		},
	}
	platform.beforeSend = func() error {
		var canonical model.MessageHub
		err := fixture.canonicalQuery().First(&canonical).Error
		if err != nil {
			return fmt.Errorf("实际发送前未找到 canonical: %w", err)
		}
		if canonical.ID == 0 || canonical.Status != OutboundStatusPending || canonical.Extra["canonical_outbound"] != true {
			return fmt.Errorf("实际发送前必须已有 pending canonical: %+v", canonical)
		}
		return nil
	}
	return fixture
}

func (fixture *qqNativeReceiptFixture) canonicalQuery() *gorm.DB {
	return fixture.database.WithContext(fixture.ctx).
		Where("tenant_id = ? AND platform = ? AND account_id = ? AND conversation_id = ? AND direction = ? AND msg_id = ?",
			fixture.source.TenantID, "qq", fixture.accountID, fixture.source.ConversationID, "outbound",
			outboundHubMsgID(ChannelQQ, fixture.correlationID))
}

func (fixture *qqNativeReceiptFixture) canonical(t *testing.T) *model.MessageHub {
	t.Helper()
	var canonical model.MessageHub
	if err := fixture.canonicalQuery().First(&canonical).Error; err != nil {
		t.Fatalf("读取隔离 canonical 失败，不能视为目标业务断言 RED: %v", err)
	}
	return &canonical
}

func (fixture *qqNativeReceiptFixture) assertSingleCanonical(t *testing.T, canonical *model.MessageHub) {
	t.Helper()
	var rows []model.MessageHub
	if err := fixture.database.WithContext(fixture.ctx).
		Where("tenant_id = ? AND platform = ? AND account_id = ? AND conversation_id = ? AND direction = ?",
			fixture.source.TenantID, "qq", fixture.accountID, fixture.source.ConversationID, "outbound").
		Order("id").Find(&rows).Error; err != nil {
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
		Where("tenant_id = ? AND platform = ? AND account_id = ? AND conversation_id = ?",
			fixture.source.TenantID, "qq", fixture.accountID, fixture.source.ConversationID).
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
	if strings.Join(requests, "\n") != strings.Join(expected, "\n") {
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

func (fixture *qqNativeReceiptFixture) reenter(t *testing.T) (bool, error) {
	t.Helper()
	payload := *fixture.payload
	payload.EventID = "qq-receipts-reentry-" + uuid.NewString()
	t.Cleanup(func() { agent_runtime.ReleaseReply(payload.EventID) })
	return fixture.service.sendOutbound(fixture.ctx, ChannelQQ, fixture.accountID,
		&payload, fixture.content, fixture.source, nil)
}

func assertQQNativeTextReceipt(t *testing.T, receipts []OutboundArtifactReceipt, nativeID string) {
	t.Helper()
	if len(receipts) != 1 {
		t.Errorf("单条 QQ 文本必须保留一份原生回执，实际 %+v", receipts)
		return
	}
	if receipts[0].ArtifactID != "text" || receipts[0].PlatformMsgID != nativeID || receipts[0].Status != OutboundArtifactSent {
		t.Errorf("QQ 文本原生回执不符，期望发送 ID %q，实际 %+v", nativeID, receipts[0])
	}
}

func TestQQOutboundReceipts_SenderPreservesNativeID(t *testing.T) {
	fixture := newQQNativeReceiptFixture(t, "")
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
	sender := &QQOutboundSender{svc: fixture.service}
	result := sender.Send(outboundCanonicalToContext(fixture.ctx, canonical), &OutboundRequest{
		Channel: ChannelQQ, AccountID: fixture.accountID, Payload: fixture.payload,
		Content: fixture.content, Hub: canonical, Fail: fail, FailUntracked: fail,
	})
	fixture.assertHTTPCalls(t, 1)
	if sendErr != nil || result == nil {
		t.Fatalf("隔离 QQ 成功响应应返回 sender 结果，实际 result=%+v err=%v", result, sendErr)
	}
	if !result.Sent || result.Queued || result.Unknown || result.Partial {
		t.Errorf("单条带原生 ID 的成功响应状态不符: %+v", result)
	}
	if result.PlatformMsgID != fixture.nativeID {
		t.Errorf("QQ sender 丢失原生返回 ID，期望 %q，实际 %q", fixture.nativeID, result.PlatformMsgID)
	}
	assertQQNativeTextReceipt(t, result.Receipts, fixture.nativeID)
}

func TestQQOutboundReceipts_SingleCanonicalFact(t *testing.T) {
	fixture := newQQNativeReceiptFixture(t, "")
	sent, sendErr := fixture.send()
	fixture.assertHTTPCalls(t, 1)
	if !sent || sendErr != nil {
		t.Fatalf("带原生 ID 的隔离 QQ 发送应成功，实际 sent=%v err=%v", sent, sendErr)
	}
	canonical := fixture.canonical(t)
	fixture.assertSingleCanonical(t, canonical)
	fixture.assertNoRetry(t)
	if canonical.Status != OutboundStatusSent || canonical.PlatformMsgID != fixture.nativeID {
		t.Errorf("canonical 应结算为 sent 并保留原生 ID %q，实际 status=%q platform_msg_id=%q", fixture.nativeID, canonical.Status, canonical.PlatformMsgID)
	}
	assertQQNativeTextReceipt(t, readOutboundParityReceipts(t, canonical), fixture.nativeID)
}

func TestQQOutboundReceipts_EmptyNativeIDIsUnknownAndNotRetried(t *testing.T) {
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
			sent, sendErr := fixture.send()
			fixture.assertHTTPCalls(t, 1)
			if sent || sendErr == nil {
				t.Errorf("空原生回执不得普通成功，期望 sent=false 且返回错误，实际 sent=%v err=%v", sent, sendErr)
			}
			canonical := fixture.canonical(t)
			fixture.assertSingleCanonical(t, canonical)
			fixture.assertNoRetry(t)
			if canonical.Status != OutboundStatusUnknown || canonical.Extra["unknown"] != true || canonical.Extra["retryable"] != false {
				t.Errorf("空原生回执必须保留不可重试 unknown，实际 status=%q extra=%+v", canonical.Status, canonical.Extra)
			}
			if canonical.PlatformMsgID != "" {
				t.Errorf("空回执不得伪造平台消息号，实际 %q", canonical.PlatformMsgID)
			}
			for _, receipt := range readOutboundParityReceipts(t, canonical) {
				if strings.TrimSpace(receipt.PlatformMsgID) != "" || receipt.Status == OutboundArtifactSent {
					t.Errorf("空回执不得写入带消息号或 sent 的 artifact: %+v", receipt)
				}
			}
			sent, sendErr = fixture.reenter(t)
			if sent || sendErr == nil {
				t.Errorf("同 correlation 的 unknown 重入不得成功或重发，实际 sent=%v err=%v", sent, sendErr)
			}
			fixture.assertHTTPCalls(t, 1)
			after := fixture.canonical(t)
			if after.ID != canonical.ID || after.Status != OutboundStatusUnknown {
				t.Errorf("重入必须保留原 unknown 行，原 ID=%d，实际 ID=%d status=%q", canonical.ID, after.ID, after.Status)
			}
			fixture.assertSingleCanonical(t, after)
			fixture.assertNoRetry(t)
		})
	}
}

func TestQQOutboundReceipts_MissingSourceIDRejectsWithoutNetwork(t *testing.T) {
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
			fixture := newQQNativeReceiptFixture(t, "")
			delete(fixture.source.Extra, "channel_msg_id")
			if test.sourceID != nil {
				fixture.source.Extra["channel_msg_id"] = test.sourceID
			}
			if err := fixture.database.WithContext(fixture.ctx).Model(fixture.source).
				Where("tenant_id = ?", fixture.source.TenantID).Update("extra", fixture.source.Extra).Error; err != nil {
				t.Fatalf("保存缺原生源 ID 的隔离入站消息失败: %v", err)
			}
			sent, sendErr := fixture.send()
			fixture.assertHTTPCalls(t, 0)
			if sent || sendErr == nil {
				t.Fatalf("缺原生源 ID 必须发送前拒绝，实际 sent=%v err=%v", sent, sendErr)
			}
			channelErr := AsChannelError(sendErr)
			if channelErr == nil || channelErr.Category != CategoryBadRequest || channelErr.Retryable {
				t.Errorf("缺原生源 ID 必须不可重试 bad_request，实际 %+v", channelErr)
			}
			canonical := fixture.canonical(t)
			if canonical.Status != OutboundStatusSendFailed || canonical.PlatformMsgID != "" {
				t.Errorf("发送前拒绝不得写成功事实或平台消息号: %+v", canonical)
			}
			fixture.assertSingleCanonical(t, canonical)
			fixture.assertNoRetry(t)
		})
	}
}

func TestQQOutboundReceipts_ExistingUnknownIsNotResent(t *testing.T) {
	fixture := newQQNativeReceiptFixture(t, "")
	lifecycle := newOutboundLifecycle(fixture.service.ensureOutboundLifecycleStore())
	canonical, err := lifecycle.Begin(fixture.ctx, outboundLifecycleRequest{
		Channel: ChannelQQ, AccountID: fixture.accountID, Payload: fixture.payload,
		Content: fixture.content, Source: fixture.source, Origin: OutboundOriginAI,
	})
	if err != nil {
		t.Fatalf("准备隔离 unknown 前置行失败: %v", err)
	}
	canonical, err = lifecycle.Settle(fixture.ctx, canonical, &OutboundResult{Unknown: true}, nil)
	if err != nil || canonical == nil || canonical.Status != OutboundStatusUnknown {
		t.Fatalf("通过真实 lifecycle 预置 unknown 失败: row=%+v err=%v", canonical, err)
	}
	sent, sendErr := fixture.reenter(t)
	fixture.assertHTTPCalls(t, 0)
	if sent || sendErr == nil || !strings.Contains(sendErr.Error(), "unknown") {
		t.Errorf("既有 unknown 必须明确拒绝重发，实际 sent=%v err=%v", sent, sendErr)
	}
	after := fixture.canonical(t)
	if after.ID != canonical.ID || after.Status != OutboundStatusUnknown || after.PlatformMsgID != "" {
		t.Errorf("unknown 重入改变原出站事实: %+v", after)
	}
	fixture.assertSingleCanonical(t, after)
	fixture.assertNoRetry(t)
}

func TestQQOutboundReceipts_MultipartPreservesEveryReceiptWithoutReplay(t *testing.T) {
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
			sent, sendErr := fixture.send()
			fixture.assertHTTPCalls(t, 2)
			canonical := fixture.canonical(t)
			fixture.assertSingleCanonical(t, canonical)
			fixture.assertNoRetry(t)
			if canonical.PlatformMsgID != firstNativeID {
				t.Errorf("分块回复丢失首条已确认平台消息号: %+v", canonical)
			}
			receipts := readOutboundParityReceipts(t, canonical)
			if len(receipts) != 2 {
				t.Errorf("每个实际提交分块必须各有回执，实际 %+v", receipts)
			} else {
				if receipts[0].ArtifactID == "" || receipts[1].ArtifactID == "" || receipts[0].ArtifactID == receipts[1].ArtifactID {
					t.Errorf("分块回执必须具有独立稳定身份: %+v", receipts)
				}
				if receipts[0].PlatformMsgID != firstNativeID || receipts[0].Status != OutboundArtifactSent {
					t.Errorf("第一分块原生成功回执丢失: %+v", receipts[0])
				}
				if receipts[1].Status != secondStatus {
					t.Errorf("第二分块状态不符，期望 %q，实际 %+v", secondStatus, receipts[1])
				}
				if scenario == "complete" && receipts[1].PlatformMsgID != secondNativeID {
					t.Errorf("第二分块原生 ID 丢失: %+v", receipts[1])
				}
				if scenario != "complete" && receipts[1].PlatformMsgID != "" {
					t.Errorf("第二分块未获得回执，不得复用首条 ID: %+v", receipts[1])
				}
			}
			if scenario == "complete" {
				if !sent || sendErr != nil || canonical.Status != OutboundStatusSent {
					t.Errorf("全部分块确认后应成功: sent=%v err=%v canonical=%+v", sent, sendErr, canonical)
				}
			} else if sent || sendErr == nil || canonical.Status != OutboundStatusUnknown || canonical.Extra["partial"] != true || canonical.Extra["retryable"] != false {
				t.Errorf("部分提交必须保留不可自动重试的分块事实: sent=%v err=%v canonical=%+v", sent, sendErr, canonical)
			}
			sent, sendErr = fixture.reenter(t)
			if scenario == "complete" && (!sent || sendErr != nil) {
				t.Errorf("已确认整批回复重入应幂等成功: sent=%v err=%v", sent, sendErr)
			}
			if scenario != "complete" && (sent || sendErr == nil) {
				t.Errorf("部分提交重入必须拒绝整批重发: sent=%v err=%v", sent, sendErr)
			}
			fixture.assertHTTPCalls(t, 2)
			after := fixture.canonical(t)
			if after.ID != canonical.ID || after.Status != canonical.Status {
				t.Errorf("重入改变原分块回复事实: before=%+v after=%+v", canonical, after)
			}
			fixture.assertSingleCanonical(t, after)
			fixture.assertNoRetry(t)
		})
	}
}

func (fixture *qqNativeReceiptFixture) assertHTTPSequence(t *testing.T) {
	t.Helper()
	requests, failures := fixture.platform.snapshot()
	if strings.Join(requests, "\n") != strings.Join(fixture.platform.expectedOrder, "\n") {
		t.Errorf("认证与消息 HTTP 序列不符，期望 %v，实际 %v", fixture.platform.expectedOrder, requests)
	}
	if len(failures) != 0 {
		t.Errorf("隔离 HTTP 脚本未成立，不能视为业务 RED: %v", failures)
	}
}

func TestQQOutboundReceipts_InitialTokenRateLimitQueuesOneSafeRetry(t *testing.T) {
	suppressedRetryPolling := false
	dispatchOnce.Do(func() { suppressedRetryPolling = true })
	if suppressedRetryPolling {
		t.Cleanup(func() { dispatchOnce = sync.Once{} })
	}
	fixture := newQQNativeReceiptFixture(t, "")
	fixture.platform.tokenResponses = []string{`{"code":100001,"message":"rate limit exceeded"}`}
	fixture.platform.tokenStatuses = []int{http.StatusOK}
	fixture.platform.expectedOrder = []string{
		"POST https://qq-native-receipts.invalid/app/getAppAccessToken",
	}
	startedAt := time.Now()
	sent, sendErr := fixture.send()
	fixture.assertHTTPSequence(t)
	if sent || sendErr == nil {
		t.Errorf("首 token 限流必须在消息 POST 前失败，实际 sent=%v err=%v", sent, sendErr)
	}
	channelErr := AsChannelError(sendErr)
	if channelErr == nil || channelErr.Category != "rate_limited" || !channelErr.Retryable {
		t.Errorf("首 token 限流必须保留 rate_limited/Retryable=true，实际 %+v", channelErr)
	}
	canonical := fixture.canonical(t)
	fixture.assertSingleCanonical(t, canonical)
	if canonical.Status != OutboundStatusPending || canonical.Extra["retryable"] != true || canonical.Extra["send_failed_category"] != "rate_limited" {
		t.Errorf("尚无消息 POST 的 token 限流应保留 pending/retryable，实际 status=%q extra=%+v", canonical.Status, canonical.Extra)
	}
	if canonical.PlatformMsgID != "" || canonical.Extra["partial"] == true || canonical.Extra["unknown"] == true {
		t.Errorf("消息发送前认证失败不得产生原生 ID、partial 或 unknown: %+v", canonical)
	}
	for _, receipt := range readOutboundParityReceipts(t, canonical) {
		if receipt.PlatformMsgID != "" || receipt.Status == OutboundArtifactSent || receipt.Status == OutboundArtifactUnknown {
			t.Errorf("首 token 失败没有提交消息，不能记录已发或未知回执: %+v", receipt)
		}
	}
	var retries []DelayedOutboundReply
	if err := fixture.database.WithContext(fixture.ctx).
		Where("tenant_id = ? AND platform = ? AND account_id = ? AND conversation_id = ?",
			fixture.source.TenantID, "qq", fixture.accountID, fixture.source.ConversationID).
		Order("id").Find(&retries).Error; err != nil {
		t.Fatalf("读取首 token 限流后的整个隔离会话重试队列失败: %v", err)
	}
	if len(retries) != 1 {
		t.Errorf("首 token 限流应且仅应进入一次安全重试，实际 %d 条: %+v", len(retries), retries)
	} else {
		retry := retries[0]
		if retry.Status != model.DelayedStatusPending || retry.Kind != model.DelayedKindSendRetry || retry.Attempts != 0 {
			t.Errorf("首次安全重试必须为 pending/send_retry 且 Attempts=0: %+v", retry)
		}
		if retry.CorrelationID != fixture.correlationID || retry.Content != fixture.content || retry.SenderID != fixture.source.SenderID || retry.Origin != string(OutboundOriginAI) {
			t.Errorf("安全重试必须保留原逻辑回复、正文与被动目标身份: %+v", retry)
		}
		if retry.HubExtra["correlation_id"] != fixture.correlationID || retry.HubExtra["source_message_id"] != fixture.source.MsgID || retry.HubExtra["channel_msg_id"] != fixture.platform.sourceID {
			t.Errorf("安全重试不得丢失 correlation、内部来源或原生入站 ID: %+v", retry.HubExtra)
		}
		if !strings.Contains(retry.LastError, "100001") || retry.SendAt.Before(startedAt.Add(time.Minute)) {
			t.Errorf("安全重试必须保留 token 限流原因并退避后调度: %+v", retry)
		}
		if retry.SentAt != nil || retry.ClaimToken != "" || retry.ClaimedAt != nil || retry.LeaseUntil != nil {
			t.Errorf("本用例只检查首次入队，不得已认领或重投消息: %+v", retry)
		}
	}
	fixture.assertHTTPSequence(t)
}

func TestQQOutboundReceipts_ConfirmedPrefixTokenRefreshFailureIsUnknownWithoutReplay(t *testing.T) {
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
	sent, sendErr := fixture.send()
	fixture.assertHTTPSequence(t)
	canonical := fixture.canonical(t)
	fixture.assertSingleCanonical(t, canonical)
	fixture.assertNoRetry(t)
	if sent || sendErr == nil || canonical.Status != OutboundStatusUnknown || canonical.Extra["partial"] != true || canonical.Extra["unknown"] != true || canonical.Extra["retryable"] != false {
		t.Errorf("已确认前缀后的 token 刷新失败必须保留 partial/unknown 且禁止整批重试: sent=%v err=%v canonical=%+v", sent, sendErr, canonical)
	}
	if canonical.PlatformMsgID != firstNativeID {
		t.Errorf("后续认证失败不得丢失已确认前缀原生 ID %q: %+v", firstNativeID, canonical)
	}
	receipts := readOutboundParityReceipts(t, canonical)
	if len(receipts) != 2 {
		t.Errorf("确认首块和实际 POST 后收到 401 的第二块必须各有回执，实际 %+v", receipts)
	} else {
		if receipts[0].ArtifactID == "" || receipts[1].ArtifactID == "" || receipts[0].ArtifactID == receipts[1].ArtifactID {
			t.Errorf("认证刷新失败不得混淆两个分块的稳定身份: %+v", receipts)
		}
		if receipts[0].PlatformMsgID != firstNativeID || receipts[0].Status != OutboundArtifactSent {
			t.Errorf("已确认前缀的成功回执丢失: %+v", receipts[0])
		}
		if receipts[1].PlatformMsgID != "" || (receipts[1].Status != OutboundArtifactFailed && receipts[1].Status != OutboundArtifactUnknown) || !strings.Contains(receipts[1].Error, "100001") {
			t.Errorf("第二块必须独立保留认证刷新失败，不得伪造成功或借用首块 ID: %+v", receipts[1])
		}
	}
	beforeReceipts, err := json.Marshal(receipts)
	if err != nil {
		t.Fatalf("保存重入前分块回执快照失败: %v", err)
	}
	sent, sendErr = fixture.reenter(t)
	fixture.assertHTTPSequence(t)
	if sent || sendErr == nil || !strings.Contains(sendErr.Error(), "unknown") {
		t.Errorf("新 EventID、同 correlation 的 partial/unknown 必须拒绝重放: sent=%v err=%v", sent, sendErr)
	}
	after := fixture.canonical(t)
	if after.ID != canonical.ID || after.Status != OutboundStatusUnknown || after.PlatformMsgID != firstNativeID || after.Extra["partial"] != true || after.Extra["unknown"] != true || after.Extra["retryable"] != false {
		t.Errorf("重入不得改变前缀确认事实或 unknown 终态: before=%+v after=%+v", canonical, after)
	}
	afterReceipts, err := json.Marshal(readOutboundParityReceipts(t, after))
	if err != nil {
		t.Fatalf("读取重入后分块回执快照失败: %v", err)
	}
	if string(afterReceipts) != string(beforeReceipts) {
		t.Errorf("禁止重放时必须原样保留全部 artifact 身份和回执: before=%s after=%s", beforeReceipts, afterReceipts)
	}
	fixture.assertSingleCanonical(t, after)
	fixture.assertNoRetry(t)
}

func TestQQOutboundReceipts_RecoversPassiveAnchorFromCanonicalInboundRow(t *testing.T) {
	fixture := newQQNativeReceiptFixture(t, "")
	inMemory := *fixture.source
	inMemory.Extra = model.JSONMap{"account_namespace": "platform"}
	sent, sendErr := fixture.service.sendOutbound(fixture.ctx, ChannelQQ, fixture.accountID,
		fixture.payload, fixture.content, &inMemory, nil)
	if !sent || sendErr != nil {
		t.Fatalf("canonical 入站行持有被动回复锚点时出站必须成功: sent=%v err=%v", sent, sendErr)
	}
	fixture.assertHTTPCalls(t, 1)
	canonical := fixture.canonical(t)
	if got, _ := canonical.Extra["channel_msg_id"].(string); got != fixture.platform.sourceID {
		t.Errorf("canonical Extra.channel_msg_id = %q, want %q（回查结果必须随建行落库，重试才不丢锚点）", got, fixture.platform.sourceID)
	}
	if canonical.Status != OutboundStatusSent {
		t.Errorf("canonical status = %q, want sent", canonical.Status)
	}
}

func TestQQOutboundReceipts_GatewaySourceWithoutAnchorNamesTheSource(t *testing.T) {
	fixture := newQQNativeReceiptFixture(t, "")
	delete(fixture.source.Extra, "channel_msg_id")
	fixture.source.Extra["account_namespace"] = "channel"
	fixture.source.Extra["bridge"] = true
	if err := fixture.database.WithContext(fixture.ctx).Model(fixture.source).
		Where("tenant_id = ?", fixture.source.TenantID).Update("extra", fixture.source.Extra).Error; err != nil {
		t.Fatalf("保存网关来源入站消息失败: %v", err)
	}
	sent, sendErr := fixture.send()
	fixture.assertHTTPCalls(t, 0)
	if sent || sendErr == nil {
		t.Fatalf("网关来源且无官方锚点必须发送前拒绝: sent=%v err=%v", sent, sendErr)
	}
	channelErr := AsChannelError(sendErr)
	if channelErr == nil || channelErr.Category != CategoryBadRequest || channelErr.Retryable {
		t.Errorf("必须不可重试 bad_request，实际 %+v", channelErr)
	}
	if !strings.Contains(sendErr.Error(), "SageX") {
		t.Errorf("失败原因必须点名 SageX/网关来源，实际 %q", sendErr.Error())
	}
	canonical := fixture.canonical(t)
	if canonical.Status != OutboundStatusSendFailed || canonical.PlatformMsgID != "" {
		t.Errorf("发送前拒绝不得写成功事实: %+v", canonical)
	}
	fixture.assertNoRetry(t)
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
