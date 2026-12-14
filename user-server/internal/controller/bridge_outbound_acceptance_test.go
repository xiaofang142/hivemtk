//go:build integration

package controller

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"hivemtk-user/internal/bridge"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/pkg/testutil/outboundfixture"
	"hivemtk-user/internal/service"
)

type outboundAcceptanceAccount struct {
	AccountID string `json:"accountId"`
	Token     string `json:"token"`
}

type outboundAcceptanceConfig struct {
	ServerURL        string                      `json:"serverURL"`
	DownlinkURL      string                      `json:"downlinkURL"`
	Accounts         []outboundAcceptanceAccount `json:"accounts"`
	BatchSize        int                         `json:"batchSize"`
	ExpectedMessages int                         `json:"expectedMessages"`
	OutputPath       string                      `json:"outputPath"`
	JournalPath      string                      `json:"journalPath,omitempty"`
	ExecutionPath    string                      `json:"executionPath,omitempty"`
}

func outboundAcceptanceFixture(t *testing.T, accountCount, messagesPerAccount int) (*gorm.DB, outboundAcceptanceConfig) {
	t.Helper()
	database := testutil.NewTestDB(t, &model.Channel{}, &model.ChannelAccount{}, &model.MessageHub{}, &model.BridgeAccount{}, &model.MessageTrace{}).
		WithContext(tenant.WithTenantID(t.Context(), 1))
	outboundfixture.Migrate(t, database)
	previousEdition := edition.Current()
	edition.ResetForTest(edition.TypeCustom)
	t.Cleanup(func() { edition.ResetForTest(previousEdition) })
	previousOnlineStore := bridge.GlobalBridgeAccountRepo
	bridge.RegisterBridgeAccountRepo(bridge.NewBridgeAccountRepository(database))
	t.Cleanup(func() { bridge.RegisterBridgeAccountRepo(previousOnlineStore) })
	channel := model.Channel{TenantID: 1, Name: "douyin", Code: "douyin", Type: "dm", Enabled: true}
	if err := database.Create(&channel).Error; err != nil {
		t.Fatalf("创建隔离渠道失败：%v", err)
	}
	config := outboundAcceptanceConfig{BatchSize: messagesPerAccount, ExpectedMessages: accountCount * messagesPerAccount}
	for accountIndex := 0; accountIndex < accountCount; accountIndex++ {
		account := model.ChannelAccount{
			TenantID: 1, ChannelID: channel.ID, Name: fmt.Sprintf("029-acceptance-%d", accountIndex),
			IdentifyCode: fmt.Sprintf("029-acceptance-%d", accountIndex), Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{},
		}
		if err := database.Create(&account).Error; err != nil {
			t.Fatalf("创建隔离账号失败：%v", err)
		}
		accountID := strconv.FormatUint(uint64(account.ID), 10)
		config.Accounts = append(config.Accounts, outboundAcceptanceAccount{AccountID: accountID, Token: account.IdentifyCode})
		rows := make([]model.MessageHub, 0, messagesPerAccount)
		for messageIndex := 0; messageIndex < messagesPerAccount; messageIndex++ {
			conversation := fmt.Sprintf("029-conversation-%d-%d", accountIndex, messageIndex)
			rows = append(rows, model.MessageHub{
				TenantID: 1, Platform: "douyin", AccountID: accountID,
				MsgID: fmt.Sprintf("029-message-%d-%d", accountIndex, messageIndex), ConversationID: conversation, ReceiverID: conversation,
				Direction: "outbound", MsgType: "text", Content: "029验收消息🙂 " + conversation, Status: "pending",
			})
		}
		outboundfixture.HumanReplies(t, database, rows)
		if err := database.CreateInBatches(rows, 100).Error; err != nil {
			t.Fatalf("创建隔离出站消息失败：%v", err)
		}
	}
	svc := service.NewInboxIngressService(func(context.Context, string, string, string, time.Time) error { return nil })
	handler := bridge.NewBridgeIngestHandler(svc)
	router := gin.New()
	router.GET("/api/channelbus/outbox", handler.GetBridgeOutbox)
	router.POST("/api/channelbus/outbox/commit", NewBridgeOutboundController(svc).Commit)
	router.POST("/api/channelbus/outbox/ack", handler.AckBridgeOutbox)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	config.ServerURL = server.URL
	bridgeRoot := os.Getenv("BRIDGE_REPO_DIR")
	if bridgeRoot == "" {
		bridgeRoot = filepath.Join("..", "..", "..", "..", "hivemtk-bridge")
	}
	downlinkPath, err := filepath.Abs(filepath.Join(bridgeRoot, "src", "core", "downlink.js"))
	if err != nil {
		t.Fatalf("定位当前Bridge核心失败：%v", err)
	}
	if _, err := os.Stat(downlinkPath); err != nil {
		t.Skipf("Bridge 仓库不可用（%s），跳过出站验收：%v", downlinkPath, err)
	}
	config.DownlinkURL = (&url.URL{Scheme: "file", Path: downlinkPath}).String()
	return database, config
}

func outboundAcceptanceDirectory(t *testing.T, name string) string {
	t.Helper()
	directory := os.Getenv("OUTBOUND_ACCEPTANCE_REPORT_DIR")
	if directory == "" {
		return t.TempDir()
	}
	directory = filepath.Join(directory, name)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		t.Fatalf("创建验收证据目录失败：%v", err)
	}
	return directory
}

func runOutboundAcceptanceClient(t *testing.T, config outboundAcceptanceConfig, mode, directory string) map[string]json.RawMessage {
	t.Helper()
	config.OutputPath = filepath.Join(directory, mode+"-report.json")
	configPath := filepath.Join(directory, mode+"-config.json")
	encoded, err := json.Marshal(config)
	if err != nil {
		t.Fatalf("编码验收客户端配置失败：%v", err)
	}
	if err := os.WriteFile(configPath, encoded, 0o600); err != nil {
		t.Fatalf("写入验收客户端配置失败：%v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, "node", "testdata/bridge_outbound_acceptance.mjs", configPath, mode)
	output, runErr := command.CombinedOutput()
	if err := os.WriteFile(filepath.Join(directory, mode+"-client.log"), output, 0o600); err != nil {
		t.Fatalf("保存客户端日志失败：%v", err)
	}
	expectedInterruption := false
	if mode == "crash" && command.ProcessState != nil {
		status, ok := command.ProcessState.Sys().(syscall.WaitStatus)
		expectedInterruption = ok && status.Signaled() && status.Signal() == syscall.SIGKILL
	}
	if (mode == "crash" && !expectedInterruption) || (mode != "crash" && runErr != nil) {
		t.Fatalf("真实HTTP客户端验收失败：mode=%s err=%v output=%s report=%s", mode, runErr, output, config.OutputPath)
	}
	data, err := os.ReadFile(config.OutputPath)
	if err != nil {
		t.Fatalf("读取客户端验收结果失败：%v", err)
	}
	var report map[string]json.RawMessage
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatalf("解析客户端验收结果失败：%v", err)
	}
	if mode == "crash" {
		if string(report["interrupted"]) != "true" {
			t.Fatalf("中断夹具未到达提交后的持久阶段：%s", data)
		}
	} else if string(report["passed"]) != "true" {
		t.Fatalf("客户端未报告完整验收成功：%s", data)
	}
	t.Logf("真实HTTP客户端mode=%s executed=%s commits=%s acks=%s elapsed_ms=%s report=%s", mode,
		report["executed"], report["commitRequests"], report["ackRequests"], report["elapsedMs"], config.OutputPath)
	return report
}

func TestBridgeOutboundAcceptance_ConcurrentHTTP(t *testing.T) {
	database, config := outboundAcceptanceFixture(t, 32, 64)
	config.BatchSize = 32
	directory := outboundAcceptanceDirectory(t, "concurrent")
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	started := time.Now()
	report := runOutboundAcceptanceClient(t, config, "load", directory)
	runtime.ReadMemStats(&after)
	var onlineAccounts int64
	if err := database.Model(&model.BridgeAccount{}).
		Where("tenant_id = ? AND channel = ? AND status = ? AND last_sync_at IS NOT NULL", 1, "douyin", "online").
		Count(&onlineAccounts).Error; err != nil {
		t.Fatalf("读取并发拉取后的账号在线状态失败：%v", err)
	}
	if onlineAccounts != int64(len(config.Accounts)) {
		t.Fatalf("并发拉取未刷新全部账号的在线状态：got=%d want=%d", onlineAccounts, len(config.Accounts))
	}
	var rows []model.MessageHub
	if err := database.Where("direction = ?", "outbound").Find(&rows).Error; err != nil {
		t.Fatalf("读取承载验收最终消息失败：%v", err)
	}
	if len(rows) != config.ExpectedMessages {
		t.Fatalf("最终消息数量不符：got=%d want=%d", len(rows), config.ExpectedMessages)
	}
	for _, row := range rows {
		if row.Status != "delivered" || row.PushAttempts != 1 || row.ClaimedAt == nil {
			t.Fatalf("消息必须一次领取并成功送达：id=%d status=%s attempts=%d", row.ID, row.Status, row.PushAttempts)
		}
	}
	sqlDatabase, err := database.DB()
	if err != nil {
		t.Fatalf("读取连接池统计失败：%v", err)
	}
	resources := map[string]any{
		"elapsed_ms": time.Since(started).Milliseconds(), "accounts": len(config.Accounts),
		"clients": len(config.Accounts) * 2, "messages": len(rows), "gomaxprocs": runtime.GOMAXPROCS(0),
		"go_heap_inuse_bytes": after.HeapInuse, "go_sys_bytes": after.Sys,
		"go_allocated_bytes": after.TotalAlloc - before.TotalAlloc, "go_goroutines": runtime.NumGoroutine(),
		"database_pool": sqlDatabase.Stats(), "client": report,
	}
	encoded, err := json.MarshalIndent(resources, "", "  ")
	if err != nil {
		t.Fatalf("编码承载验收资源统计失败：%v", err)
	}
	if err := os.WriteFile(filepath.Join(directory, "resources.json"), encoded, 0o600); err != nil {
		t.Fatalf("保存承载验收资源统计失败：%v", err)
	}
}

func TestBridgeOutboundAcceptance_HTTPResponseLoss(t *testing.T) {
	for _, test := range []struct {
		name   string
		status string
	}{
		{name: "permit-loss", status: "unknown"},
		{name: "ack-loss", status: "delivered"},
		{name: "preflight-failure", status: "failed"},
	} {
		t.Run(test.name, func(t *testing.T) {
			database, config := outboundAcceptanceFixture(t, 1, 1)
			directory := outboundAcceptanceDirectory(t, test.name)
			runOutboundAcceptanceClient(t, config, test.name, directory)
			var row model.MessageHub
			if err := database.Where("direction = ?", "outbound").First(&row).Error; err != nil {
				t.Fatalf("读取故障验收最终消息失败：%v", err)
			}
			if row.Status != test.status || row.PushAttempts != 1 {
				t.Fatalf("故障消息状态或领取次数不符：status=%s want=%s attempts=%d", row.Status, test.status, row.PushAttempts)
			}
		})
	}
}

func TestBridgeOutboundAcceptance_ProcessRestart(t *testing.T) {
	database, config := outboundAcceptanceFixture(t, 1, 1)
	directory := outboundAcceptanceDirectory(t, "restart")
	config.JournalPath = filepath.Join(directory, "delivery-journal.json")
	config.ExecutionPath = filepath.Join(directory, "synthetic-executions.json")
	runOutboundAcceptanceClient(t, config, "crash", directory)
	var row model.MessageHub
	if err := database.Where("direction = ?", "outbound").First(&row).Error; err != nil {
		t.Fatalf("读取进程中断后的消息失败：%v", err)
	}
	if row.Status != "committing" || row.PushAttempts != 1 {
		t.Fatalf("中断必须发生在唯一许可之后：status=%s attempts=%d", row.Status, row.PushAttempts)
	}
	runOutboundAcceptanceClient(t, config, "recover", directory)
	if err := database.Where("direction = ?", "outbound").First(&row, row.ID).Error; err != nil {
		t.Fatalf("读取新进程恢复后的消息失败：%v", err)
	}
	if row.Status != "unknown" || row.PushAttempts != 1 {
		t.Fatalf("新进程必须仅补unknown ACK且禁止重新领取：status=%s attempts=%d", row.Status, row.PushAttempts)
	}
}
