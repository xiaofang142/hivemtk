//go:build integration

package router

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
)

func TestInboxPolicyBridgeHTTPAcceptance(t *testing.T) {
	if os.Getenv("BRIDGE_HTTP_ACCEPTANCE") != "1" {
		t.Skip("需要BRIDGE_HTTP_ACCEPTANCE=1运行隔离Bridge HTTP验收")
	}
	f := newRouterInboxAcceptance(t)
	f.login(t, 1)
	f.login(t, 2)
	accounts := make([]dto.ChannelAccountDetail, 0, 3)
	for index, tenantID := range []uint{1, 1, 2} {
		response, _, _ := f.request(t, http.MethodPost, "/api/channel-accounts", tenantID, f.accountPayload("029-bridge-http-"+strconv.Itoa(index)), "", http.StatusOK, "0")
		created := decodeRouterAcceptance[dto.ChannelAccountOption](t, response.Data)
		account := f.detail(t, tenantID, created.ID)
		if account.ID == 0 || account.IdentifyCode == "" || account.GroupReplyEnabled || account.GroupLeadEnabled || account.PrivateReplyEnabled || account.PrivateLeadEnabled {
			t.Fatal("隔离账号或默认关闭策略不完整")
		}
		accounts = append(accounts, account)
		row := model.MessageHub{
			TenantID: tenantID, GroupCode: "sagex", AccountID: strconv.FormatUint(uint64(account.ID), 10),
			MsgID: "029-bridge-http-outbound", ConversationID: "029-bridge-http-outbound-thread",
			Direction: "outbound", MsgType: "text", Content: "029隔离下发🙂", Status: "pending",
		}
		if err := f.database.Create(&row).Error; err != nil {
			t.Fatalf("创建隔离出站消息失败：%v", err)
		}
	}
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	report := os.Getenv("OUTBOUND_ACCEPTANCE_REPORT_DIR")
	if report == "" {
		report = t.TempDir()
	}
	if err := os.MkdirAll(report, 0700); err != nil {
		t.Fatal(err)
	}
	config := map[string]any{
		"baseUrl": f.server.URL, "channel": "douyin", "tenantId": 1,
		"accountId": strconv.FormatUint(uint64(accounts[0].ID), 10), "identifyCode": accounts[0].IdentifyCode,
		"otherAccountId":       strconv.FormatUint(uint64(accounts[1].ID), 10),
		"otherTenantAccountId": strconv.FormatUint(uint64(accounts[2].ID), 10),
		"outboundMsgId":        "029-bridge-http-outbound", "outboundContent": "029隔离下发🙂",
	}
	encoded, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(t.TempDir(), "bridge-http.json")
	if err := os.WriteFile(configPath, encoded, 0600); err != nil {
		t.Fatal(err)
	}
	resultPath := filepath.Join(report, "bridge-vitest.json")
	bridgeRoot := os.Getenv("BRIDGE_REPO_DIR")
	if bridgeRoot == "" {
		bridgeRoot = filepath.Join(root, "..", "hivemtk-bridge")
	}
	bridgeRoot, err = filepath.Abs(bridgeRoot)
	if err != nil {
		t.Fatal(err)
	}
	clientPath := filepath.Join(bridgeRoot, "test", "p3h-e2e.test.js")
	clientSource, err := os.ReadFile(clientPath)
	if err != nil {
		t.Skipf("Bridge 仓库不可用（%s），跳过实际 HTTP 验收：%v", bridgeRoot, err)
	}
	clientHash := sha256.Sum256(clientSource)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, "npm", "exec", "--no", "--", "vitest", "run", "test/p3h-e2e.test.js", "--reporter=json", "--outputFile="+resultPath)
	command.Dir = bridgeRoot
	command.Env = append(os.Environ(), "HIVEMTK_E2E_BASE_URL="+f.server.URL, "HIVEMTK_E2E_CONFIG="+configPath)
	output, runErr := command.CombinedOutput()
	if err := os.WriteFile(filepath.Join(report, "bridge-vitest.log"), output, 0600); err != nil {
		t.Fatal(err)
	}
	currentSource, err := os.ReadFile(clientPath)
	if err != nil {
		t.Fatal(err)
	}
	if sha256.Sum256(currentSource) != clientHash {
		t.Fatal("实际HTTP验收期间Bridge测试源码发生变化")
	}
	if err := os.WriteFile(filepath.Join(report, "bridge-client.sha256"), []byte(fmt.Sprintf("%x  test/p3h-e2e.test.js\n", clientHash)), 0600); err != nil {
		t.Fatal(err)
	}
	if runErr != nil {
		t.Errorf("Bridge实际HTTP用例执行失败：%v，日志：%s", runErr, filepath.Join(report, "bridge-vitest.log"))
	}
	raw, err := os.ReadFile(resultPath)
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Total   int `json:"numTotalTests"`
		Passed  int `json:"numPassedTests"`
		Pending int `json:"numPendingTests"`
		Failed  int `json:"numFailedTests"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	if result.Total != 9 || result.Passed != 9 || result.Pending != 0 || result.Failed != 0 {
		t.Errorf("实际HTTP验收不得跳过或空跑：total=%d passed=%d pending=%d failed=%d", result.Total, result.Passed, result.Pending, result.Failed)
	}
	for index, account := range accounts {
		var row model.MessageHub
		if err := f.database.Where("tenant_id = ? AND group_code = ? AND account_id = ? AND msg_id = ?", []uint{1, 1, 2}[index], "sagex", strconv.FormatUint(uint64(account.ID), 10), config["outboundMsgId"]).First(&row).Error; err != nil {
			t.Fatal(err)
		}
		if index == 0 {
			if row.Status != "delivered" || row.PushAttempts != 1 || row.SentAt.IsZero() || row.ClaimedAt == nil {
				t.Errorf("有效领取、执行许可和ACK未持久完成：status=%s attempts=%d", row.Status, row.PushAttempts)
			}
		} else if row.Status != "pending" || row.PushAttempts != 0 || row.ClaimedAt != nil {
			t.Error("同消息ID的其他账号或租户被错误领取或确认")
		}
	}
	var inbound []model.MessageHub
	if err := f.database.Where("group_code = ? AND direction = ?", "sagex", "inbound").Order("id").Find(&inbound).Error; err != nil {
		t.Fatal(err)
	}
	if len(inbound) != 2 {
		t.Fatalf("入站重报未准确去重：实际=%d，期望=2", len(inbound))
	}
	expectedContent := map[string]bool{"029隔离上报1🙂": false, "029隔离上报2🙂": false}
	for _, row := range inbound {
		seen, expected := expectedContent[row.Content]
		if row.TenantID != 1 || row.AccountID != config["accountId"] || !expected || seen || row.Status != "received" {
			t.Fatal("入站账号、租户、正文或received状态不正确")
		}
		expectedContent[row.Content] = true
	}
	response, _, _ := f.request(t, http.MethodGet, "/api/inbox/conversations?group_code=douyin&account_id="+config["accountId"].(string)+"&page_size=200", 1, nil, "", http.StatusOK, "0")
	conversations := decodeRouterAcceptance[routerAcceptancePage[model.InboxConversation]](t, response.Data)
	var conversationID uint
	for _, conversation := range conversations.List {
		if conversation.ConversationID == inbound[0].ConversationID {
			if conversation.TenantID != 1 || conversation.AccountID != config["accountId"] || conversation.TotalCount != 2 {
				t.Fatal("实际收件箱会话的账号、租户或消息数量错误")
			}
			conversationID = conversation.ID
		}
	}
	if conversationID == 0 {
		t.Fatal("上报ACK后的首次收件箱补读缺少入站会话")
	}
	path := fmt.Sprintf("/api/inbox/conversations/%d/messages?page_size=200", conversationID)
	response, _, _ = f.request(t, http.MethodGet, path, 1, nil, "", http.StatusOK, "0")
	page := decodeRouterAcceptance[routerAcceptancePage[struct {
		MsgID       string `json:"msg_id"`
		AccountID   string `json:"account_id"`
		Content     string `json:"content"`
		SourceState string `json:"source_state"`
	}]](t, response.Data)
	if page.Total != 2 || len(page.List) != 2 || page.List[0].MsgID == page.List[1].MsgID {
		t.Fatal("收件箱HTTP补读消息丢失或重复")
	}
	for _, message := range page.List {
		seen, expected := expectedContent[message.Content]
		if message.AccountID != config["accountId"] || !expected || !seen || message.SourceState != "complete" {
			t.Fatal("收件箱HTTP补读消息跨账号、正文改变或状态降级")
		}
		expectedContent[message.Content] = false
	}
	f.request(t, http.MethodGet, path, 2, nil, "", http.StatusNotFound, "")
	t.Logf("入站去重及收件箱HTTP补读已验证；Bridge客户端total=%d passed=%d pending=%d failed=%d；证据：%s", result.Total, result.Passed, result.Pending, result.Failed, report)
}
