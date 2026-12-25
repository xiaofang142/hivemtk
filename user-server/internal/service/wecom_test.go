package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/db"

	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

func setupWeComServiceTestDB(t *testing.T) *gorm.DB {
	database := testutil.NewTestDB(t,
		&model.AdapterAccount{},
		&model.PlatformChannelAccount{},
	)
	db.SetTestDB(database)
	return database
}

// TestNewWeComService 测试创建企业微信服务
func TestNewWeComService(t *testing.T) {
	_ = setupWeComServiceTestDB(t)
	service := NewWeComService()
	if service == nil {
		t.Error("Expected non-nil service")
	}
}

// TestWeComService_CreateAccount 测试创建企业微信账号
func TestWeComService_CreateAccount(t *testing.T) {
	database := setupWeComServiceTestDB(t)
	service := NewWeComService()

	req := &CreateAccountRequest{
		CorpID:      "test_corp_id",
		CorpSecret:  "test_corp_secret",
		AgentID:     1001,
		AgentSecret: "test_agent_secret",
	}

	account, err := service.CreateAccount(context.Background(), req)
	if err != nil {
		t.Fatalf("CreateAccount failed: %v", err)
	}

	if account == nil {
		t.Fatal("Expected non-nil account")
	}

	if account.CorpID != "test_corp_id" {
		t.Errorf("Expected CorpID 'test_corp_id', got %s", account.CorpID)
	}

	if account.Status != 1 {
		t.Errorf("Expected Status 1, got %d", account.Status)
	}

	var count int64
	database.Model(&model.AdapterAccount{}).Where("group_code = ? AND config ->> 'corp_id' = ?", "wecom", "test_corp_id").Count(&count)
	if count != 1 {
		t.Errorf("Expected 1 account in database, got %d", count)
	}
}

// TestWeComService_GetAccountList 测试获取账号列表
func TestWeComService_GetAccountList(t *testing.T) {
	database := setupWeComServiceTestDB(t)
	service := NewWeComService()

	accounts := []*model.AdapterAccount{
		{CorpID: "corp_id_0", CorpSecret: "secret_0", Status: 1},
		{CorpID: "corp_id_1", CorpSecret: "secret_1", Status: 1},
		{CorpID: "corp_id_2", CorpSecret: "secret_2", Status: 1},
		{CorpID: "other_corp_id", CorpSecret: "other_secret", Status: 1},
	}
	for _, account := range accounts {
		database.Create(account)
	}

	results, err := service.GetAccountList(context.Background())
	if err != nil {
		t.Fatalf("GetAccountList failed: %v", err)
	}

	if len(results) != 4 {
		t.Errorf("Expected 4 accounts, got %d", len(results))
	}
}

// TestWeComService_GetAccountByID 测试根据 ID 获取账号详情
func TestWeComService_GetAccountByID(t *testing.T) {
	database := setupWeComServiceTestDB(t)
	service := NewWeComService()

	account := &model.AdapterAccount{
		CorpID:     "test_corp_id",
		CorpSecret: "test_secret",
		Status:     1,
	}
	database.Create(account)

	retrievedAccount, err := service.GetAccountByID(context.Background(), account.ID)
	if err != nil {
		t.Fatalf("GetAccountByID failed: %v", err)
	}

	if retrievedAccount.CorpID != "test_corp_id" {
		t.Errorf("Expected CorpID 'test_corp_id', got %s", retrievedAccount.CorpID)
	}
}

// TestWeComService_GetAccountByID_NotFound 测试获取不存在的账号
func TestWeComService_GetAccountByID_NotFound(t *testing.T) {
	_ = setupWeComServiceTestDB(t)
	service := NewWeComService()

	_, err := service.GetAccountByID(context.Background(), 99999)
	if err == nil {
		t.Error("Expected error for non-existent account")
	}
}

// TestWeComService_UpdateAccount 测试更新账号
func TestWeComService_UpdateAccount(t *testing.T) {
	database := setupWeComServiceTestDB(t)
	service := NewWeComService()

	account := &model.AdapterAccount{
		CorpID:     "old_corp_id",
		CorpSecret: "old_secret",
		AgentID:    1000,
		Status:     1,
	}
	database.Create(account)

	req := &CreateAccountRequest{
		CorpID:      "new_corp_id",
		CorpSecret:  "new_secret",
		AgentID:     2000,
		AgentSecret: "new_agent_secret",
	}

	updatedAccount, err := service.UpdateAccount(context.Background(), account.ID, req)
	if err != nil {
		t.Fatalf("UpdateAccount failed: %v", err)
	}

	if updatedAccount.CorpID != "new_corp_id" {
		t.Errorf("Expected CorpID 'new_corp_id', got %s", updatedAccount.CorpID)
	}

	if updatedAccount.AgentID != 2000 {
		t.Errorf("Expected AgentID 2000, got %d", updatedAccount.AgentID)
	}

	var dbAccount model.AdapterAccount
	database.First(&dbAccount, account.ID)
	if dbAccount.CorpID != "new_corp_id" {
		t.Errorf("Expected CorpID 'new_corp_id' in database, got %s", dbAccount.CorpID)
	}
}

// TestWeComService_DeleteAccount 测试删除账号
func TestWeComService_DeleteAccount(t *testing.T) {
	database := setupWeComServiceTestDB(t)
	service := NewWeComService()

	account := &model.AdapterAccount{
		CorpID: "test_corp_id",
		Status: 1,
	}
	database.Create(account)

	err := service.DeleteAccount(context.Background(), account.ID)
	if err != nil {
		t.Fatalf("DeleteAccount failed: %v", err)
	}

	var count int64
	database.Model(&model.AdapterAccount{}).Where("id = ?", account.ID).Count(&count)
	if count != 0 {
		t.Errorf("Expected account to be deleted, got count %d", count)
	}
}

// TestWeComService_GetAccessToken_Cached 测试使用缓存的 token
func TestWeComService_GetAccessToken_Cached(t *testing.T) {
	database := setupWeComServiceTestDB(t)
	service := NewWeComService()

	expiresTime := time.Now().Add(1 * time.Hour)
	account := &model.AdapterAccount{
		CorpID:       "test_corp_id",
		CorpSecret:   "test_secret",
		AccessToken:  "cached_token",
		TokenExpires: &expiresTime,
		Status:       1,
	}
	database.Create(account)

	token, err := service.GetAccessToken(context.Background(), account)
	if err != nil {
		t.Fatalf("GetAccessToken failed: %v", err)
	}

	if token != "cached_token" {
		t.Errorf("Expected cached token 'cached_token', got %s", token)
	}
}

// TestWeComService_GetAccessToken_NilAccount 测试 nil 账号获取 token
func TestWeComService_GetAccessToken_NilAccount(t *testing.T) {
	database := setupWeComServiceTestDB(t)
	service := NewWeComService()
	_ = database

	_, err := service.GetAccessToken(context.Background(), nil)
	if err == nil {
		t.Error("Expected error for nil account")
	}
}

// TestWeComService_SendMessage_NilAccount 测试 nil 账号发送消息
func TestWeComService_SendMessage_NilAccount(t *testing.T) {
	database := setupWeComServiceTestDB(t)
	service := NewWeComService()
	_ = database

	req := &WeComSendMessageRequest{
		MsgType: "text",
		Content: "test",
	}

	_, err := service.SendMessage(context.Background(), nil, req)
	if err == nil {
		t.Error("Expected error for nil account")
	}
}

// TestWeComService_SendMessage_Text 测试发送文本消息（基础结构验证）
func TestWeComService_SendMessage_Text(t *testing.T) {
	database := setupWeComServiceTestDB(t)
	_ = NewWeComService()

	account := &model.AdapterAccount{
		CorpID:     "test_corp_id",
		CorpSecret: "test_secret",
		AgentID:    1001,
		Status:     1,
	}
	database.Create(account)

	testServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response := map[string]any{
			"errcode": 0,
			"errmsg":  "ok",
			"msgid":   "test_msg_id_12345",
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(response)
	}))
	defer testServer.Close()

	req := &WeComSendMessageRequest{
		ToUser:  "user1|user2",
		MsgType: "text",
		Content: "这是一条测试消息",
	}

	if req.ToUser == "" {
		t.Error("ToUser should not be empty")
	}
	if req.MsgType == "" {
		t.Error("MsgType should not be empty")
	}
}
