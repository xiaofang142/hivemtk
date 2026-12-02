//go:build integration

package controller

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"hivemtk-user/internal/bridge"
	"hivemtk-user/internal/channelgw"
	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelbus"
	dbutil "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenancyidx"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/service"
	ws "hivemtk-user/internal/websocket"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type inboundAcceptanceAccount struct {
	TenantID uint
	ID       string
	Code     string
}

type inboundAcceptanceFixture struct {
	database *gorm.DB
	accounts []inboundAcceptanceAccount
	tokens   map[uint]string
	dsn      string
	dir      string
	baseURL  string
	process  *exec.Cmd
	log      *os.File
	client   *http.Client
}

type inboundAcceptancePage[T any] struct {
	Code json.RawMessage `json:"code"`
	Data struct {
		List  []T   `json:"list"`
		Total int64 `json:"total"`
	} `json:"data"`
}

type inboundAcceptanceMessage struct {
	MsgID       string `json:"msg_id"`
	AccountID   string `json:"account_id"`
	Content     string `json:"content"`
	SourceState string `json:"source_state"`
	Direction   string `json:"direction"`
	IsGroup     bool   `json:"is_group"`
}

func TestInboxInboundAcceptanceProcess(t *testing.T) {
	dsn := os.Getenv("INBOX_ACCEPTANCE_CHILD_DSN")
	if dsn == "" {
		t.Skip("仅由隔离入站验收父进程启动")
	}
	database, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Error)})
	if err != nil {
		t.Fatal("打开隔离子进程数据库失败")
	}
	sqlDB, err := database.DB()
	if err != nil {
		t.Fatalf("获取子进程连接池失败：%v", err)
	}
	sqlDB.SetMaxOpenConns(32)
	sqlDB.SetMaxIdleConns(8)
	dbutil.SetTestDB(database)
	if err := tenancyidx.InitTenantRegistry(database); err != nil {
		t.Fatalf("子进程租户登记失败：%v", err)
	}
	tenancyidx.RegisterTenantCallbacks(database)
	tenant.SetMode(tenant.ModeOn)
	edition.ResetForTest(edition.TypeCustom)
	middleware.IsTestMode = false
	middleware.SetMenuGrantProvider(service.NewMenuService().GrantProvider)
	middleware.SetOwnerLookup(service.NewDataScopeService().LookupOwner)
	bridge.RegisterBridgeAccountRepo(bridge.NewBridgeAccountRepository(database))
	inbox := service.NewInboxService()
	ingress := service.NewInboxIngressService(service.NewBridgeAccountOutboundAuthorizer())
	ingress.SetInboxService(inbox)
	ingress.SetAutoReplyGate(service.NewAutoReplyService())
	handler := bridge.NewBridgeIngestHandler(ingress)
	controller := NewInboxController(inbox)
	router := gin.New()
	router.Use(gin.Recovery())
	bus := router.Group("/api/channelbus", middleware.InitGuard(), middleware.BridgeIngressGuard())
	bus.POST("/gateway", handler.HandleGateway)
	auth := router.Group("/api", middleware.JWTAuthMiddleware(), middleware.TenantMiddleware(), middleware.RoutePolicyGuard(), middleware.DataScopeGuard())
	auth.GET("/inbox/conversations", controller.List)
	auth.GET("/inbox/conversations/:id", controller.GetByID)
	auth.GET("/inbox/conversations/:id/messages", controller.GetMessages)
	auth.GET("/ws", ws.NewWSHandler().HandleWebSocket)
	server := httptest.NewServer(router)
	ready := os.NewFile(3, "inbox-acceptance-ready")
	if _, err := fmt.Fprintln(ready, server.URL); err != nil {
		t.Fatalf("写入子进程就绪地址失败：%v", err)
	}
	_ = ready.Close()
	select {}
}

func newInboundAcceptanceFixture(t *testing.T, name string, accountCount int) *inboundAcceptanceFixture {
	t.Helper()
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOff)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	database := testutil.NewTestDB(t,
		&model.Channel{}, &model.ChannelAccount{}, &model.SystemUser{}, &model.RoleMenuPermission{},
		&model.MessageHub{}, &model.InboxConversation{}, &model.BridgeAccount{}, &model.PlatformChannelAccount{},
		&model.DelayedOutboundReply{}, &model.WebhookEvent{}, &model.IntegrationAccount{},
		&model.CustomerSession{}, &model.SessionMessage{}, &model.AISuggestion{}, &model.AgentStatus{},
		&model.Customer{}, &model.MessageTrace{}, &model.ChannelEventAudit{}, &model.ChannelInteraction{}, &model.ChannelRouteRule{}, &model.FeedbackRecordORM{})
	var databaseName string
	if err := database.Raw("SELECT current_database()").Scan(&databaseName).Error; err != nil {
		t.Fatalf("读取隔离数据库名称失败：%v", err)
	}
	if os.Getenv("POSTGRES_TEST_HOST") != "127.0.0.1" || os.Getenv("POSTGRES_TEST_PORT") != "8217" || databaseName == "user_db" {
		t.Fatal("入站进程验收仅允许127.0.0.1:8217专用测试数据库")
	}
	user := os.Getenv("POSTGRES_TEST_USER")
	if user == "" {
		user = "admin"
	}
	dsn := url.URL{Scheme: "postgres", User: url.UserPassword(user, os.Getenv("POSTGRES_TEST_PASSWORD")), Host: net.JoinHostPort("127.0.0.1", "8217"), Path: "/" + databaseName, RawQuery: "sslmode=disable"}
	f := &inboundAcceptanceFixture{database: database, tokens: make(map[uint]string), dsn: dsn.String(), dir: outboundAcceptanceDirectory(t, name), client: &http.Client{Timeout: 45 * time.Second}}
	channel := model.Channel{TenantID: 1, Name: "029隔离入站", Code: "douyin", Type: "dm", Enabled: true}
	if err := database.Create(&channel).Error; err != nil {
		t.Fatalf("创建入站全局渠道失败：%v", err)
	}
	if err := database.Model(&channel).UpdateColumn("tenant_id", 0).Error; err != nil {
		t.Fatalf("登记入站全局渠道失败：%v", err)
	}
	for tenantID := uint(1); tenantID <= 2; tenantID++ {
		admin := model.SystemUser{ID: 290100 + tenantID, TenantID: tenantID, Username: fmt.Sprintf("029-inbound-admin-%d", tenantID), Password: "unused", Role: "admin", DataScope: "all", Status: 1, Enabled: true}
		if err := database.Session(&gorm.Session{SkipHooks: true}).Create(&admin).Error; err != nil {
			t.Fatalf("创建隔离管理员失败：%v", err)
		}
		token, err := utils.NewJWTUtils(utils.DefaultJWTConfig).GenerateTokenForTenant(admin.ID, admin.Username, admin.Role, admin.DataScope, 0, 0, tenantID)
		if err != nil {
			t.Fatalf("签发入站验收JWT失败：%v", err)
		}
		f.tokens[tenantID] = token
		for index := 0; index < accountCount/2; index++ {
			account := model.ChannelAccount{TenantID: tenantID, ChannelID: channel.ID, Name: "同名账号🙂", Type: "dm", DataScope: "{}", Status: 1, IdentifyCode: fmt.Sprintf("029-inbound-%d-%d", tenantID, index), OwnerUserIDs: model.JSONStrings{}}
			if err := database.Create(&account).Error; err != nil {
				t.Fatalf("创建隔离入站账号失败：%v", err)
			}
			f.accounts = append(f.accounts, inboundAcceptanceAccount{TenantID: tenantID, ID: strconv.FormatUint(uint64(account.ID), 10), Code: account.IdentifyCode})
		}
	}
	t.Cleanup(func() {
		f.stop(t)
		f.client.CloseIdleConnections()
	})
	f.start(t)
	return f
}

func (f *inboundAcceptanceFixture) start(t *testing.T) {
	t.Helper()
	readReady, writeReady, err := os.Pipe()
	if err != nil {
		t.Fatalf("创建子进程就绪管道失败：%v", err)
	}
	defer readReady.Close()
	f.log, err = os.OpenFile(filepath.Join(f.dir, "server.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatalf("打开入站服务证据日志失败：%v", err)
	}
	f.process = exec.Command(os.Args[0], "-test.run=^TestInboxInboundAcceptanceProcess$", "-test.timeout=8m")
	f.process.Env = append(os.Environ(), "INBOX_ACCEPTANCE_CHILD_DSN="+f.dsn)
	f.process.ExtraFiles = []*os.File{writeReady}
	f.process.Stdout, f.process.Stderr = f.log, f.log
	if err := f.process.Start(); err != nil {
		_ = writeReady.Close()
		t.Fatalf("启动真实Go入站子进程失败：%v", err)
	}
	_ = writeReady.Close()
	result := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(readReady).ReadString('\n')
		result <- strings.TrimSpace(line)
	}()
	select {
	case address := <-result:
		if !strings.HasPrefix(address, "http://127.0.0.1:") {
			t.Fatalf("入站服务未就绪，检查证据日志：%s", filepath.Join(f.dir, "server.log"))
		}
		f.baseURL = address
	case <-time.After(30 * time.Second):
		t.Fatal("等待入站子进程就绪超时")
	}
}

func (f *inboundAcceptanceFixture) stop(t *testing.T) {
	t.Helper()
	if f.process == nil || f.process.Process == nil {
		return
	}
	pid := f.process.Process.Pid
	if err := f.process.Process.Kill(); err != nil {
		t.Errorf("终止本轮入站子进程失败：%v", err)
	}
	err := f.process.Wait()
	exit, exited := err.(*exec.ExitError)
	var status syscall.WaitStatus
	if exited {
		status, exited = exit.ProcessState.Sys().(syscall.WaitStatus)
	}
	if !exited || !status.Signaled() || status.Signal() != syscall.SIGKILL {
		t.Errorf("入站子进程未按预期被SIGKILL：pid=%d err=%v", pid, err)
	}
	_ = f.log.Close()
	f.process = nil
	t.Logf("独立Go入站服务已终止：pid=%d，原数据库保留", pid)
}

func inboundAcceptanceEvents(start, count int, group bool) []*channelgw.IngestMessage {
	messages := make([]*channelgw.IngestMessage, 0, count)
	base := time.Now().Add(-time.Minute).UnixMilli()
	for index := start; index < start+count; index++ {
		messages = append(messages, &channelgw.IngestMessage{
			EventID: fmt.Sprintf("mh:029abcde#%d", index+1), ConversationID: "029-shared-conversation", SenderID: fmt.Sprintf("029-member-%d", index%4), SenderName: "同名成员🙂", SenderType: "customer", MsgType: "text", Content: fmt.Sprintf("029入站消息-%04d-中文🙂", index), Timestamp: base + int64(index), OccurredAt: base + int64(index), ClientSeq: int64(index + 1), Direction: "inbound", IsGroup: group, GroupID: "029-shared-conversation", GroupName: "同名群🙂",
			Extra: map[string]any{"direction_observed": true, "direction_source": "dom"},
		})
	}
	return messages
}

func (f *inboundAcceptanceFixture) sendReport(account inboundAcceptanceAccount, messages []*channelgw.IngestMessage) ([]*channelgw.IngestAck, time.Duration, error) {
	payload, err := json.Marshal(bridge.UnifiedChannelGatewayRequest{Action: "report", SchemaVersion: channelbus.SchemaVersion, Channel: "douyin", AccountID: account.ID, Messages: messages})
	if err != nil {
		return nil, 0, err
	}
	request, err := http.NewRequest(http.MethodPost, f.baseURL+"/api/channelbus/gateway", bytes.NewReader(payload))
	if err != nil {
		return nil, 0, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Channel-Identify-Code", account.Code)
	started := time.Now()
	response, err := f.client.Do(request)
	if err != nil {
		return nil, 0, err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	elapsed := time.Since(started)
	if err != nil {
		return nil, elapsed, err
	}
	var result bridge.UnifiedChannelGatewayResponse
	if response.StatusCode != http.StatusOK || json.Unmarshal(data, &result) != nil || result.Status != "ok" || result.Truncated != 0 || len(result.Acks) != len(messages) {
		return nil, elapsed, fmt.Errorf("入站HTTP应完整返回逐条ACK：status=%d body=%s", response.StatusCode, data)
	}
	for index, ack := range result.Acks {
		if ack == nil || ack.EventID != messages[index].EventID {
			return nil, elapsed, fmt.Errorf("逐条ACK身份不符：account=%s index=%d got=%+v", account.ID, index, ack)
		}
	}
	return result.Acks, elapsed, nil
}

func (f *inboundAcceptanceFixture) report(account inboundAcceptanceAccount, messages []*channelgw.IngestMessage, expected string) (time.Duration, error) {
	acks, elapsed, err := f.sendReport(account, messages)
	if err != nil {
		return elapsed, err
	}
	for index, ack := range acks {
		if ack.Status != expected {
			return elapsed, fmt.Errorf("逐条ACK不符：account=%s index=%d got=%+v want=%s", account.ID, index, ack, expected)
		}
	}
	return elapsed, nil
}

type inboundAcceptanceDelivery struct {
	Requests          int
	Accepted          int
	Duplicates        int
	Retries           int
	FullBodyMillis    []float64
	VisibilityMillis  []float64
	CompletionSeconds float64
}

func (f *inboundAcceptanceFixture) deliver(account inboundAcceptanceAccount, messages []*channelgw.IngestMessage) (inboundAcceptanceDelivery, error) {
	result := inboundAcceptanceDelivery{}
	started := time.Now()
	pending := messages
	for attempt := 0; len(pending) > 0 && attempt < 12 && time.Since(started) < time.Minute; attempt++ {
		acks, elapsed, err := f.sendReport(account, pending)
		result.Requests++
		result.FullBodyMillis = append(result.FullBodyMillis, float64(elapsed)/float64(time.Millisecond))
		if err != nil {
			return result, err
		}
		var retry []*channelgw.IngestMessage
		var confirmed []*channelgw.IngestMessage
		for index, ack := range acks {
			switch ack.Status {
			case "accepted", "duplicate":
				if ack.Code != "" {
					return result, fmt.Errorf("成功ACK不应携带错误码：account=%s ack=%+v", account.ID, ack)
				}
				confirmed = append(confirmed, pending[index])
				if ack.Status == "accepted" {
					result.Accepted++
				} else {
					result.Duplicates++
				}
			case "retry":
				if ack.Code != "INGRESS_FAILED" {
					return result, fmt.Errorf("重试ACK错误码不符：account=%s ack=%+v", account.ID, ack)
				}
				result.Retries++
				retry = append(retry, pending[index])
			default:
				return result, fmt.Errorf("入站事件未获得可恢复ACK：account=%s ack=%+v", account.ID, ack)
			}
		}
		if len(confirmed) > 0 {
			visibility, err := f.checkBatchVisibility(account, confirmed)
			if err != nil {
				return result, err
			}
			result.VisibilityMillis = append(result.VisibilityMillis, float64(visibility)/float64(time.Millisecond))
		}
		pending = retry
		if len(pending) > 0 {
			time.Sleep(time.Duration(attempt+1) * 40 * time.Millisecond)
		}
	}
	result.CompletionSeconds = time.Since(started).Seconds()
	if len(pending) > 0 || result.Accepted+result.Duplicates != len(messages) {
		return result, fmt.Errorf("有界重投后仍有未确认消息：account=%s pending=%d result=%+v", account.ID, len(pending), result)
	}
	return result, nil
}

func (f *inboundAcceptanceFixture) readResponse(tenantID uint, path string, target any, status int) error {
	request, err := http.NewRequest(http.MethodGet, f.baseURL+path, nil)
	if err != nil {
		return fmt.Errorf("创建收件箱查询失败：%w", err)
	}
	request.Header.Set("Authorization", "Bearer "+f.tokens[tenantID])
	response, err := f.client.Do(request)
	if err != nil {
		return fmt.Errorf("收件箱真实HTTP查询失败：%w", err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil || response.StatusCode != status {
		return fmt.Errorf("收件箱查询状态不符：got=%d want=%d err=%v body=%s", response.StatusCode, status, err, data)
	}
	if target != nil {
		if err := json.Unmarshal(data, target); err != nil {
			return fmt.Errorf("解析收件箱查询失败：%w body=%s", err, data)
		}
	}
	return nil
}

func (f *inboundAcceptanceFixture) get(t *testing.T, tenantID uint, path string, target any, status int) {
	t.Helper()
	if err := f.readResponse(tenantID, path, target, status); err != nil {
		t.Fatal(err)
	}
}

func (f *inboundAcceptanceFixture) checkBatchVisibility(account inboundAcceptanceAccount, messages []*channelgw.IngestMessage) (time.Duration, error) {
	started := time.Now()
	var conversations inboundAcceptancePage[model.InboxConversation]
	if err := f.readResponse(account.TenantID, "/api/inbox/conversations?platform=douyin&account_id="+account.ID+"&page_size=200", &conversations, http.StatusOK); err != nil {
		return time.Since(started), err
	}
	if string(conversations.Code) != "0" || conversations.Data.Total != 1 || len(conversations.Data.List) != 1 {
		return time.Since(started), fmt.Errorf("ACK后首次查询未返回已持久化会话：account=%s response=%+v", account.ID, conversations)
	}
	conversation := conversations.Data.List[0]
	if conversation.TenantID != account.TenantID || conversation.AccountID != account.ID || conversation.TotalCount < len(messages) || conversation.TotalCount > 64 || conversation.UnreadCount != conversation.TotalCount {
		return time.Since(started), fmt.Errorf("ACK后首次查询会话归属或计数不符：account=%s conversation=%+v", account.ID, conversation)
	}
	var page inboundAcceptancePage[inboundAcceptanceMessage]
	if err := f.readResponse(account.TenantID, fmt.Sprintf("/api/inbox/conversations/%d/messages?page_size=200", conversation.ID), &page, http.StatusOK); err != nil {
		return time.Since(started), err
	}
	if string(page.Code) != "0" || page.Data.Total < int64(len(messages)) || page.Data.Total != int64(len(page.Data.List)) {
		return time.Since(started), fmt.Errorf("ACK后首次查询未完整返回线程：account=%s response=%+v", account.ID, page)
	}
	visible := make(map[string]bool)
	for _, message := range page.Data.List {
		if visible[message.MsgID] || message.AccountID != account.ID || message.SourceState != "complete" || message.Direction != "inbound" || !message.IsGroup {
			return time.Since(started), fmt.Errorf("ACK后线程出现重复、串号或查询降级：account=%s message=%+v", account.ID, message)
		}
		visible[message.MsgID] = true
	}
	for _, message := range messages {
		if !visible[message.EventID] {
			return time.Since(started), fmt.Errorf("已accepted消息在首次线程查询中不可见：account=%s event=%s", account.ID, message.EventID)
		}
	}
	return time.Since(started), nil
}

func (f *inboundAcceptanceFixture) assertInbox(t *testing.T, account inboundAcceptanceAccount, expected int) uint {
	t.Helper()
	var conversations inboundAcceptancePage[model.InboxConversation]
	f.get(t, account.TenantID, "/api/inbox/conversations?platform=douyin&account_id="+account.ID+"&page_size=200", &conversations, http.StatusOK)
	if string(conversations.Code) != "0" || conversations.Data.Total != 1 || len(conversations.Data.List) != 1 {
		t.Fatalf("账号应立即可见一个群会话：account=%s response=%+v", account.ID, conversations)
	}
	conversation := conversations.Data.List[0]
	if conversation.AccountID != account.ID || conversation.TotalCount != expected || conversation.UnreadCount != expected {
		t.Fatalf("群成员应按整个群累计且去重：account=%s got=%+v want=%d", account.ID, conversation, expected)
	}
	var page inboundAcceptancePage[inboundAcceptanceMessage]
	f.get(t, account.TenantID, fmt.Sprintf("/api/inbox/conversations/%d/messages?page_size=200", conversation.ID), &page, http.StatusOK)
	if string(page.Code) != "0" || page.Data.Total != int64(expected) || len(page.Data.List) != expected {
		t.Fatalf("收件箱线程应包含全部已确认消息：got=%+v want=%d", page, expected)
	}
	seen := make(map[string]bool)
	for _, message := range page.Data.List {
		if seen[message.MsgID] || message.AccountID != account.ID || message.SourceState != "complete" || message.Direction != "inbound" || !message.IsGroup || !strings.Contains(message.Content, "中文🙂") {
			t.Fatalf("线程消息发生重复、串号或来源查询失败：%+v", message)
		}
		seen[message.MsgID] = true
	}
	return conversation.ID
}

func TestInboxInboundAcceptance_ConcurrentAccountsAndImmediateVisibility(t *testing.T) {
	f := newInboundAcceptanceFixture(t, "inbound-load", 32)
	var wait sync.WaitGroup
	var mu sync.Mutex
	var durations []float64
	var visibilityDurations []float64
	var batchCompletionSeconds []float64
	var requests, accepted, duplicates, retries int
	failures := make(chan error, 64)
	started := time.Now()
	for _, account := range f.accounts {
		for batch := 0; batch < 2; batch++ {
			wait.Add(1)
			go func(account inboundAcceptanceAccount, start int) {
				defer wait.Done()
				messages := inboundAcceptanceEvents(start, 32, true)
				delivery, err := f.deliver(account, messages)
				if err == nil {
					_, err = f.report(account, messages, "duplicate")
				}
				if err != nil {
					failures <- err
				}
				mu.Lock()
				durations = append(durations, delivery.FullBodyMillis...)
				visibilityDurations = append(visibilityDurations, delivery.VisibilityMillis...)
				batchCompletionSeconds = append(batchCompletionSeconds, delivery.CompletionSeconds)
				requests += delivery.Requests
				accepted += delivery.Accepted
				duplicates += delivery.Duplicates
				retries += delivery.Retries
				mu.Unlock()
			}(account, batch*32)
		}
	}
	wait.Wait()
	close(failures)
	for err := range failures {
		t.Error(err)
	}
	if t.Failed() {
		t.FailNow()
	}
	if accepted+duplicates != 2048 {
		t.Fatalf("重投后所有唯一事件必须获得持久成功ACK：accepted=%d duplicate=%d", accepted, duplicates)
	}
	loadElapsed := time.Since(started)
	var count int64
	if err := f.database.Model(&model.MessageHub{}).Count(&count).Error; err != nil || count != 2048 {
		t.Fatalf("持久入站必须恰好2048条：count=%d err=%v", count, err)
	}
	visibilityStarted := time.Now()
	for _, account := range f.accounts {
		id := f.assertInbox(t, account, 64)
		f.get(t, 3-account.TenantID, fmt.Sprintf("/api/inbox/conversations/%d/messages", id), nil, http.StatusNotFound)
	}
	sort.Float64s(durations)
	sort.Float64s(visibilityDurations)
	sort.Float64s(batchCompletionSeconds)
	report := map[string]any{"passed": true, "accounts": 32, "tenants": 2, "concurrent_reports": 64, "unique_messages": count, "delivery_accepted_acks": accepted, "delivery_duplicate_acks": duplicates, "replay_duplicate_acks": 2048, "retry_acks": retries, "delivery_http_requests": requests, "replay_http_requests": 64, "load_seconds": loadElapsed.Seconds(), "unique_messages_per_second": 2048 / loadElapsed.Seconds(), "report_full_body_ms_p50_p95_p99": []float64{durations[len(durations)/2], durations[len(durations)*95/100], durations[len(durations)*99/100]}, "ack_to_first_complete_inbox_read_ms_p50_p95_p99": []float64{visibilityDurations[len(visibilityDurations)/2], visibilityDurations[len(visibilityDurations)*95/100], visibilityDurations[len(visibilityDurations)*99/100]}, "batch_completion_seconds_p50_p95_p99": []float64{batchCompletionSeconds[len(batchCompletionSeconds)/2], batchCompletionSeconds[len(batchCompletionSeconds)*95/100], batchCompletionSeconds[len(batchCompletionSeconds)*99/100]}, "immediate_acknowledged_subset_reads": len(visibilityDurations), "all_inbox_queries_seconds": time.Since(visibilityStarted).Seconds()}
	data, _ := json.MarshalIndent(report, "", "  ")
	if err := os.WriteFile(filepath.Join(f.dir, "load-report.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	t.Log(string(data))
}

func TestInboxInboundAcceptance_TransactionFailureMustRetry(t *testing.T) {
	f := newInboundAcceptanceFixture(t, "inbound-transaction", 2)
	if err := f.database.Exec(`CREATE FUNCTION reject_029_inbox() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION '029 injected inbox transaction failure'; END $$`).Error; err != nil {
		t.Fatalf("创建隔离事务故障函数失败：%v", err)
	}
	t.Cleanup(func() { f.database.Exec("DROP FUNCTION IF EXISTS reject_029_inbox() CASCADE") })
	if err := f.database.Exec(`CREATE TRIGGER reject_029_inbox BEFORE INSERT OR UPDATE ON inbox_conversations FOR EACH ROW EXECUTE FUNCTION reject_029_inbox()`).Error; err != nil {
		t.Fatalf("创建隔离事务故障触发器失败：%v", err)
	}
	messages := inboundAcceptanceEvents(0, 1, true)
	if _, err := f.report(f.accounts[0], messages, "retry"); err != nil {
		t.Fatal(err)
	}
	for _, table := range []any{&model.MessageHub{}, &model.InboxConversation{}} {
		var count int64
		if err := f.database.Model(table).Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("事务失败不得留下消息或收件箱半条数据：count=%d err=%v", count, err)
		}
	}
	if err := f.database.Exec("DROP TRIGGER reject_029_inbox ON inbox_conversations").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := f.report(f.accounts[0], messages, "accepted"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.report(f.accounts[0], messages, "duplicate"); err != nil {
		t.Fatal(err)
	}
	f.assertInbox(t, f.accounts[0], 1)
	t.Log("真实PostgreSQL事务失败返回retry且两表均回滚；同一事件重试accepted，再次重试duplicate，收件箱仅一条")
}

func (f *inboundAcceptanceFixture) connect(t *testing.T, tenantID uint) (*websocket.Conn, <-chan string) {
	t.Helper()
	address := strings.Replace(f.baseURL, "http://", "ws://", 1) + fmt.Sprintf("/api/ws?agent_id=%d", 290100+tenantID)
	connection, response, err := websocket.DefaultDialer.Dial(address, http.Header{"Authorization": []string{"Bearer " + f.tokens[tenantID]}})
	if err != nil {
		if response != nil {
			t.Fatalf("真实WebSocket认证握手失败：status=%d err=%v", response.StatusCode, err)
		}
		t.Fatalf("真实WebSocket连接失败：%v", err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	events := make(chan string, 32)
	go func() {
		defer close(events)
		for {
			var frame struct {
				Payload struct {
					Type    string `json:"type"`
					Payload struct {
						MsgID string `json:"msg_id"`
					} `json:"payload"`
				} `json:"payload"`
			}
			if err := connection.ReadJSON(&frame); err != nil {
				return
			}
			if frame.Payload.Type == ws.TypeNewMessage {
				events <- frame.Payload.Payload.MsgID
			}
		}
	}()
	return connection, events
}

func awaitInboundAcceptanceEvent(t *testing.T, events <-chan string, expected string) {
	t.Helper()
	select {
	case id, ok := <-events:
		if !ok || id != expected {
			t.Fatalf("WebSocket消息身份不符：got=%q want=%q connected=%v", id, expected, ok)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("等待已持久化消息的WebSocket通知超时：%s", expected)
	}
}

func TestInboxInboundAcceptance_ProcessRestartAndWebSocketRecovery(t *testing.T) {
	f := newInboundAcceptanceFixture(t, "inbound-restart", 2)
	connection, events := f.connect(t, 1)
	_, otherEvents := f.connect(t, 2)
	messages := inboundAcceptanceEvents(0, 1, true)
	if _, err := f.report(f.accounts[0], messages, "accepted"); err != nil {
		t.Fatal(err)
	}
	awaitInboundAcceptanceEvent(t, events, messages[0].EventID)
	_ = connection.Close()
	if _, err := f.report(f.accounts[0], inboundAcceptanceEvents(1, 1, true), "accepted"); err != nil {
		t.Fatal(err)
	}
	f.stop(t)
	f.client.CloseIdleConnections()
	f.start(t)
	f.assertInbox(t, f.accounts[0], 2)
	if _, err := f.report(f.accounts[0], messages, "duplicate"); err != nil {
		t.Fatal(err)
	}
	_, recoveredEvents := f.connect(t, 1)
	_, recoveredOtherEvents := f.connect(t, 2)
	next := inboundAcceptanceEvents(2, 1, true)
	if _, err := f.report(f.accounts[0], next, "accepted"); err != nil {
		t.Fatal(err)
	}
	awaitInboundAcceptanceEvent(t, recoveredEvents, next[0].EventID)
	f.assertInbox(t, f.accounts[0], 3)
	select {
	case id := <-recoveredOtherEvents:
		t.Fatalf("其他租户不应收到消息：%q", id)
	case <-time.After(150 * time.Millisecond):
	}
	for id := range otherEvents {
		t.Fatalf("重启前其他租户不应收到消息：%q", id)
	}
	t.Log("真实WebSocket断线期间消息经HTTP查询补齐；Go服务SIGKILL后使用原PostgreSQL重启，旧事件duplicate且新事件实时通知，租户事件隔离通过")
}
