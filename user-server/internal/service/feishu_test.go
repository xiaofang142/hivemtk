package service

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/httpclient"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

func setupFeishuTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	database := testutil.NewTestDB(t,
		&model.FeishuAccount{},
		&model.FeishuMessage{},
		&model.FeishuCustomer{},
		&model.MessageHub{},
		&model.InboxConversation{},
	)
	db.SetTestDB(database)
	return database
}

type feishuMockTransport struct {
	code int
}

func (m feishuMockTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	var body []byte
	status := http.StatusOK
	switch r.URL.Path {
	case "/open-apis/im/v1/messages":
		if m.code == 0 {
			body = []byte(`{"code":0,"msg":"success","data":{"message_id":"om_test_123","msg_id":"om_test_123"}}`)
		} else {
			body = []byte(`{"code":9999,"msg":"api error","data":{}}`)
			status = http.StatusInternalServerError
		}
	case "/open-apis/auth/v3/tenant_access_token/internal":
		body = []byte(`{"code":0,"msg":"ok","tenant_access_token":"fake_token","expire":7200}`)
	default:
		body = []byte(`{"code":0,"msg":"ok"}`)
	}
	return &http.Response{
		StatusCode: status,
		Status:     fmt.Sprintf("%d %s", status, http.StatusText(status)),
		Body:       io.NopCloser(bytes.NewReader(body)),
		Header:     make(http.Header),
	}, nil
}

func newFeishuTestAccount(t *testing.T, database *gorm.DB) *model.FeishuAccount {
	t.Helper()
	exp := time.Now().Add(time.Hour)
	acc := &model.FeishuAccount{
		AccountName:  "test-feishu",
		AppID:        "cli_test_app",
		AppSecret:    "test_secret",
		AccessToken:  "valid-token",
		TokenExpires: &exp,
		Status:       1,
	}
	if err := database.Create(acc).Error; err != nil {
		t.Fatalf("create feishu account: %v", err)
	}
	return acc
}

func TestFeishuIntegrationService_SendMessage(t *testing.T) {
	database := setupFeishuTestDB(t)
	svc := NewFeishuIntegrationService(repository.NewFeishuAccountRepositoryWithDB(database), repository.NewFeishuMessageRepositoryWithDB(database))
	acc := newFeishuTestAccount(t, database)

	orig := httpclient.Client
	httpclient.Client = &http.Client{Transport: feishuMockTransport{}}
	defer func() { httpclient.Client = orig }()

	if err := svc.SendMessage(context.Background(), acc.ID, "ou_abc123", "你好，飞书", "open_id", ""); err != nil {
		t.Fatalf("SendMessage 失败: %v", err)
	}

	var fm model.FeishuMessage
	if err := database.Where("account_id = ?", acc.ID).First(&fm).Error; err != nil {
		t.Fatalf("未找到飞书出站消息: %v", err)
	}
	if !strings.HasPrefix(fm.MsgID, "feishu-out-") {
		t.Errorf("期望 MsgID 以 feishu-out- 开头, 实际=%q", fm.MsgID)
	}

	var hub model.MessageHub
	if err := database.Where("account_id = ? AND direction = ?", uintToStr(acc.ID), "outbound").First(&hub).Error; err != nil {
		t.Fatalf("未找到消息中台出站记录: %v", err)
	}
	if hub.Content != "你好，飞书" {
		t.Errorf("期望中台内容=你好，飞书, 实际=%q", hub.Content)
	}
}

func TestFeishuIntegrationService_SendMessage_APIError(t *testing.T) {
	database := setupFeishuTestDB(t)
	svc := NewFeishuIntegrationService(repository.NewFeishuAccountRepositoryWithDB(database), repository.NewFeishuMessageRepositoryWithDB(database))
	acc := newFeishuTestAccount(t, database)

	orig := httpclient.Client
	httpclient.Client = &http.Client{Transport: feishuMockTransport{code: 9999}}
	defer func() { httpclient.Client = orig }()

	err := svc.SendMessage(context.Background(), acc.ID, "ou_abc123", "你好", "open_id", "")
	if err == nil {
		t.Fatal("期望 SendMessage 返回错误，实际为 nil")
	}

	var updated model.FeishuAccount
	if err := database.First(&updated, acc.ID).Error; err != nil {
		t.Fatalf("读取账号失败: %v", err)
	}
	if updated.LastErrorMsg == "" {
		t.Error("期望账号 LastErrorMsg 被记录")
	}
}

func TestFeishuIntegrationService_IngestMessage(t *testing.T) {
	database := setupFeishuTestDB(t)
	svc := NewFeishuIntegrationService(repository.NewFeishuAccountRepositoryWithDB(database), repository.NewFeishuMessageRepositoryWithDB(database))
	acc := newFeishuTestAccount(t, database)

	hub, conv, err := svc.IngestMessage(context.Background(), &FeishuIngestRequest{
		AccountID: acc.ID,
		OpenID:    "ou_sender",
		Name:      "张三",
		MsgType:   "text",
		Content:   "hi",
		ChatType:  "p2p",
	})
	if err != nil {
		t.Fatalf("IngestMessage 失败: %v", err)
	}
	if hub == nil {
		t.Fatal("期望返回非空 MessageHub")
	}
	if hub.SenderID != "ou_sender" || hub.SenderName != "张三" {
		t.Errorf("期望 sender=ou_sender/张三, 实际=%q/%q", hub.SenderID, hub.SenderName)
	}
	if conv == nil {
		t.Fatal("期望返回非空 InboxConversation")
	}
}

func uintToStr(v uint) string {
	return strconv.FormatUint(uint64(v), 10)
}
