package service

import (
	"context"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/repository"
	"testing"
	"time"

	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

func setupCustomerSessionServiceTestDB(t *testing.T) *gorm.DB {
	database := testutil.NewTestDB(t,
		&model.CustomerSession{},
		&model.SessionMessage{},
		&model.AgentStatus{},
		&model.AISuggestion{},
		&model.QuickReply{},
		&model.SessionTag{},
		&model.UserBlacklist{},
	)
	db.SetTestDB(database)
	return database
}

func setupCustomerSessionService(t *testing.T) *CustomerSessionService {
	setupCustomerSessionServiceTestDB(t)
	return NewCustomerSessionService()
}

// TestNewCustomerSessionService 测试创建服务实例
func TestNewCustomerSessionService(t *testing.T) {
	service := NewCustomerSessionService()
	if service == nil {
		t.Fatal("Expected service instance, got nil")
	}
	if service.sessionRepo == nil {
		t.Error("Expected sessionRepo to be initialized")
	}
	if service.messageRepo == nil {
		t.Error("Expected messageRepo to be initialized")
	}
	if service.agentRepo == nil {
		t.Error("Expected agentRepo to be initialized")
	}
	if service.blacklistRepo == nil {
		t.Error("Expected blacklistRepo to be initialized")
	}
}

// TestCustomerSessionService_CreateSession_Success 测试创建会话成功
func TestCustomerSessionService_CreateSession_Success(t *testing.T) {
	service := setupCustomerSessionService(t)

	req := &CreateSessionRequest{
		GroupCode:  model.PlatformDouyin,
		AccountID:  "account_123",
		UserID:     "user_123",
		UserName:   "Test User",
		UserAvatar: "https://example.com/avatar.jpg",
		UserPhone:  "1234567890",
		UserEmail:  "test@example.com",
	}

	session, err := service.CreateSession(context.Background(), req)
	if err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}

	if session.SessionID == "" {
		t.Error("Expected SessionID to be set")
	}

	if session.GroupCode != normalizeServiceGroupCode(string(model.PlatformDouyin)) {
		t.Errorf("Expected platform sagex, got %v", session.GroupCode)
	}
	if session.Status != model.SessionStatusPending {
		t.Errorf("Expected status pending, got %v", session.Status)
	}
}

// TestCustomerSessionService_GetSessions_Success 测试获取会话列表
func TestCustomerSessionService_GetSessions_Success(t *testing.T) {
	service := setupCustomerSessionService(t)

	for i := 0; i < 5; i++ {
		req := &CreateSessionRequest{
			GroupCode: model.PlatformDouyin,
			AccountID: "account_" + string(rune('0'+i)),
			UserID:    "user_" + string(rune('0'+i)),
		}
		service.CreateSession(context.Background(), req)
	}

	sessions, total, err := service.GetSessions(context.Background(), model.SessionStatusPending, 1, 10)
	if err != nil {
		t.Fatalf("GetSessions failed: %v", err)
	}

	if total != 5 {
		t.Errorf("Expected total 5, got %d", total)
	}
	if len(sessions) != 5 {
		t.Errorf("Expected 5 sessions, got %d", len(sessions))
	}
}

// TestCustomerSessionService_GetSessionByID_Success 测试获取会话详情
func TestCustomerSessionService_GetSessionByID_Success(t *testing.T) {
	service := setupCustomerSessionService(t)

	req := &CreateSessionRequest{
		GroupCode: model.PlatformDouyin,
		AccountID: "account_123",
		UserID:    "user_123",
	}
	created, _ := service.CreateSession(context.Background(), req)

	session, err := service.GetSessionByID(context.Background(), created.ID)
	if err != nil {
		t.Fatalf("GetSessionByID failed: %v", err)
	}

	if session.SessionID != created.SessionID {
		t.Errorf("Expected session_id %s, got %s", created.SessionID, session.SessionID)
	}
}

// TestCustomerSessionService_GetSessionByID_SingleTenant 单租户访问验证
// 单租户私有部署：所有数据归当前部署实例所有，GetSessionByID 不再做跨租户权限校验。
func TestCustomerSessionService_GetSessionByID_SingleTenant(t *testing.T) {
	service := setupCustomerSessionService(t)

	req := &CreateSessionRequest{
		GroupCode: model.PlatformDouyin,
		AccountID: "account_123",
		UserID:    "user_123",
	}
	created, err := service.CreateSession(context.Background(), req)
	if err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}

	got, err := service.GetSessionByID(context.Background(), created.ID)
	if err != nil {
		t.Fatalf("GetSessionByID failed: %v", err)
	}
	if got == nil || got.ID != created.ID {
		t.Errorf("Expected session ID %d, got %v", created.ID, got)
	}
}

// TestCustomerSessionService_AssignSession_Success 测试分配会话成功
func TestCustomerSessionService_AssignSession_Success(t *testing.T) {
	service := setupCustomerSessionService(t)

	agent := &model.AgentStatus{
		AgentID:        123,
		AgentName:      "客服 A",
		Status:         "online",
		MaxSessions:    5,
		ActiveSessions: 0,
	}
	service.agentRepo.Create(context.Background(), agent)

	sessionReq := &CreateSessionRequest{
		GroupCode: model.PlatformDouyin,
		AccountID: "account_123",
		UserID:    "user_123",
	}
	session, _ := service.CreateSession(context.Background(), sessionReq)

	assignReq := &AssignSessionRequest{
		SessionID: session.ID,
		AgentID:   123,
	}
	err := service.AssignSession(context.Background(), assignReq)
	if err != nil {
		t.Fatalf("AssignSession failed: %v", err)
	}

	updated, _ := service.GetSessionByID(context.Background(), session.ID)
	if updated.AgentID != 123 {
		t.Errorf("Expected agent_id 123, got %d", updated.AgentID)
	}
}

// TestCustomerSessionService_AssignSession_AgentNotFound 测试客服不存在
func TestCustomerSessionService_AssignSession_AgentNotFound(t *testing.T) {
	service := setupCustomerSessionService(t)

	req := &CreateSessionRequest{
		GroupCode: model.PlatformDouyin,
		AccountID: "account_123",
		UserID:    "user_123",
	}
	session, _ := service.CreateSession(context.Background(), req)

	assignReq := &AssignSessionRequest{
		SessionID: session.ID,
		AgentID:   999999,
	}
	err := service.AssignSession(context.Background(), assignReq)
	if err == nil {
		t.Error("Expected error for non-existent agent")
	}
}

// TestCustomerSessionService_AssignSession_AgentOffline 测试客服离线
func TestCustomerSessionService_AssignSession_AgentOffline(t *testing.T) {
	service := setupCustomerSessionService(t)

	agent := &model.AgentStatus{
		AgentID:        123,
		AgentName:      "客服 A",
		Status:         "offline",
		MaxSessions:    5,
		ActiveSessions: 0,
	}
	service.agentRepo.Create(context.Background(), agent)

	req := &CreateSessionRequest{
		GroupCode: model.PlatformDouyin,
		AccountID: "account_123",
		UserID:    "user_123",
	}
	session, _ := service.CreateSession(context.Background(), req)

	assignReq := &AssignSessionRequest{
		SessionID: session.ID,
		AgentID:   123,
	}
	err := service.AssignSession(context.Background(), assignReq)
	if err == nil {
		t.Error("Expected error for offline agent")
	}
}

// TestCustomerSessionService_AutoAssign_Success 测试自动分配会话
func TestCustomerSessionService_AutoAssign_Success(t *testing.T) {
	service := setupCustomerSessionService(t)
	now := time.Now()

	agent := &model.AgentStatus{
		AgentID:        123,
		AgentName:      "客服 A",
		Status:         "online",
		MaxSessions:    5,
		ActiveSessions: 0,
		LastActiveAt:   &now,
	}
	service.agentRepo.Create(context.Background(), agent)

	req := &CreateSessionRequest{
		GroupCode: model.PlatformDouyin,
		AccountID: "account_123",
		UserID:    "user_123",
	}
	session, _ := service.CreateSession(context.Background(), req)

	err := service.AutoAssign(context.Background(), session.ID)
	if err != nil {
		t.Fatalf("AutoAssign failed: %v", err)
	}

	updated, _ := service.GetSessionByID(context.Background(), session.ID)
	if updated.AgentID != 123 {
		t.Errorf("Expected agent_id 123, got %d", updated.AgentID)
	}
}

// TestCustomerSessionService_AutoAssign_NoAgents 测试无可用客服
func TestCustomerSessionService_AutoAssign_NoAgents(t *testing.T) {
	service := setupCustomerSessionService(t)

	req := &CreateSessionRequest{
		GroupCode: model.PlatformDouyin,
		AccountID: "account_123",
		UserID:    "user_123",
	}
	session, _ := service.CreateSession(context.Background(), req)

	err := service.AutoAssign(context.Background(), session.ID)
	if err == nil {
		t.Error("Expected error for no available agents")
	}
}

// TestCustomerSessionService_SendMessage_Success 测试发送消息成功
func TestCustomerSessionService_SendMessage_Success(t *testing.T) {
	service := setupCustomerSessionService(t)

	req := &CreateSessionRequest{
		GroupCode: model.PlatformDouyin,
		AccountID: "account_123",
		UserID:    "user_123",
	}
	session, _ := service.CreateSession(context.Background(), req)

	msgReq := &SendMessageRequest{
		SessionID:  session.SessionID,
		Content:    "Hello, World!",
		SenderType: "user",
		SenderID:   "user_123",
	}
	message, err := service.SendMessage(context.Background(), msgReq)
	if err != nil {
		t.Fatalf("SendMessage failed: %v", err)
	}

	if message.Content != "Hello, World!" {
		t.Errorf("Expected content 'Hello, World!', got '%s'", message.Content)
	}
	if message.SenderType != "user" {
		t.Errorf("Expected sender_type 'user', got '%s'", message.SenderType)
	}
}

// TestCustomerSessionService_SendMessage_SessionNotFound 测试会话不存在
func TestCustomerSessionService_SendMessage_SessionNotFound(t *testing.T) {
	service := setupCustomerSessionService(t)

	req := &SendMessageRequest{
		SessionID:  "non_existent_session",
		Content:    "Hello",
		SenderType: "user",
	}
	_, err := service.SendMessage(context.Background(), req)
	if err == nil {
		t.Error("Expected error for non-existent session")
	}
}

// TestCustomerSessionService_GetMessages_Success 测试获取消息列表
func TestCustomerSessionService_GetMessages_Success(t *testing.T) {
	service := setupCustomerSessionService(t)

	sessionReq := &CreateSessionRequest{
		GroupCode: model.PlatformDouyin,
		AccountID: "account_123",
		UserID:    "user_123",
	}
	session, _ := service.CreateSession(context.Background(), sessionReq)

	for i := 0; i < 5; i++ {
		msgReq := &SendMessageRequest{
			SessionID:  session.SessionID,
			Content:    "Message " + string(rune('0'+i)),
			SenderType: "user",
		}
		service.SendMessage(context.Background(), msgReq)
	}

	messages, total, err := service.GetMessages(context.Background(), session.SessionID, 1, 10)
	if err != nil {
		t.Fatalf("GetMessages failed: %v", err)
	}

	if total != 5 {
		t.Errorf("Expected total 5, got %d", total)
	}
	if len(messages) != 5 {
		t.Errorf("Expected 5 messages, got %d", len(messages))
	}
}

// TestCustomerSessionService_UpdateSessionStatus_Success 测试更新会话状态
func TestCustomerSessionService_UpdateSessionStatus_Success(t *testing.T) {
	service := setupCustomerSessionService(t)

	req := &CreateSessionRequest{
		GroupCode: model.PlatformDouyin,
		AccountID: "account_123",
		UserID:    "user_123",
	}
	session, _ := service.CreateSession(context.Background(), req)

	agent := &model.AgentStatus{
		AgentID:        123,
		AgentName:      "客服 A",
		Status:         "online",
		MaxSessions:    5,
		ActiveSessions: 1,
	}
	service.agentRepo.Create(context.Background(), agent)
	service.sessionRepo.AssignAgent(context.Background(), session.ID, 123, "客服 A")

	err := service.UpdateSessionStatus(context.Background(), session.ID, model.SessionStatusResolved)
	if err != nil {
		t.Fatalf("UpdateSessionStatus failed: %v", err)
	}

	updated, _ := service.GetSessionByID(context.Background(), session.ID)
	if updated.Status != model.SessionStatusResolved {
		t.Errorf("Expected status resolved, got %v", updated.Status)
	}
}

// TestCustomerSessionService_RateSession_Success 测试评价会话
func TestCustomerSessionService_RateSession_Success(t *testing.T) {
	service := setupCustomerSessionService(t)

	req := &CreateSessionRequest{
		GroupCode: model.PlatformDouyin,
		AccountID: "account_123",
		UserID:    "user_123",
	}
	session, _ := service.CreateSession(context.Background(), req)

	err := service.RateSession(context.Background(), session.ID, 5, "Excellent service!")
	if err != nil {
		t.Fatalf("RateSession failed: %v", err)
	}

	updated, _ := service.GetSessionByID(context.Background(), session.ID)
	if updated.Rating != 5 {
		t.Errorf("Expected rating 5, got %d", updated.Rating)
	}
	if updated.RatingComment != "Excellent service!" {
		t.Errorf("Expected comment 'Excellent service!', got '%s'", updated.RatingComment)
	}
}

// TestCustomerSessionService_TransferSession_Success 测试转接会话
func TestCustomerSessionService_TransferSession_Success(t *testing.T) {
	service := setupCustomerSessionService(t)

	agent1 := &model.AgentStatus{
		AgentID:        123,
		AgentName:      "客服 A",
		Status:         "online",
		MaxSessions:    5,
		ActiveSessions: 1,
	}
	agent2 := &model.AgentStatus{
		AgentID:        456,
		AgentName:      "客服 B",
		Status:         "online",
		MaxSessions:    5,
		ActiveSessions: 0,
	}
	service.agentRepo.Create(context.Background(), agent1)
	service.agentRepo.Create(context.Background(), agent2)

	sessionReq := &CreateSessionRequest{
		GroupCode: model.PlatformDouyin,
		AccountID: "account_123",
		UserID:    "user_123",
	}
	session, _ := service.CreateSession(context.Background(), sessionReq)
	service.sessionRepo.AssignAgent(context.Background(), session.ID, 123, "客服 A")

	err := service.TransferSession(context.Background(), session.ID, 456)
	if err != nil {
		t.Fatalf("TransferSession failed: %v", err)
	}

	updated, _ := service.GetSessionByID(context.Background(), session.ID)
	if updated.AgentID != 456 {
		t.Errorf("Expected agent_id 456, got %d", updated.AgentID)
	}
}

// TestCustomerSessionService_TagSession_Success 测试标记会话
func TestCustomerSessionService_TagSession_Success(t *testing.T) {
	service := setupCustomerSessionService(t)

	req := &CreateSessionRequest{
		GroupCode: model.PlatformDouyin,
		AccountID: "account_123",
		UserID:    "user_123",
	}
	session, _ := service.CreateSession(context.Background(), req)

	tags := []string{"urgent", "vip", "complaint"}
	err := service.TagSession(context.Background(), session.ID, tags)
	if err != nil {
		t.Fatalf("TagSession failed: %v", err)
	}

	updated, _ := service.GetSessionByID(context.Background(), session.ID)
	if updated.Tags == "" {
		t.Error("Expected tags to be set")
	}
}

// TestAgentStatusService_CreateAgent_Success 测试创建客服成功
func TestAgentStatusService_CreateAgent_Success(t *testing.T) {
	setupCustomerSessionService(t)
	agentService := NewAgentStatusService(repository.NewAgentStatusRepositoryWithDB(db.GetDB()), repository.NewCustomerSessionRepositoryWithDB(db.GetDB()))

	req := &CreateAgentRequest{
		AgentID:     123,
		AgentName:   "客服 A",
		MaxSessions: 10,
	}

	agent, err := agentService.CreateAgent(context.Background(), req)
	if err != nil {
		t.Fatalf("CreateAgent failed: %v", err)
	}

	if agent.AgentID != 123 {
		t.Errorf("Expected agent_id 123, got %d", agent.AgentID)
	}
	if agent.AgentName != "客服 A" {
		t.Errorf("Expected agent_name '客服 A', got '%s'", agent.AgentName)
	}
	if agent.Status != "offline" {
		t.Errorf("Expected status 'offline', got '%s'", agent.Status)
	}
}

// TestAgentStatusService_GetAgentStatus_Success 测试获取客服状态
func TestAgentStatusService_GetAgentStatus_Success(t *testing.T) {
	service := setupCustomerSessionService(t)
	agentService := NewAgentStatusService(repository.NewAgentStatusRepositoryWithDB(db.GetDB()), repository.NewCustomerSessionRepositoryWithDB(db.GetDB()))

	agent := &model.AgentStatus{
		AgentID:        123,
		AgentName:      "客服 A",
		Status:         "online",
		MaxSessions:    5,
		ActiveSessions: 2,
	}
	service.agentRepo.Create(context.Background(), agent)

	retrieved, err := agentService.GetAgentStatus(context.Background(), 123)
	if err != nil {
		t.Fatalf("GetAgentStatus failed: %v", err)
	}

	if retrieved.AgentID != 123 {
		t.Errorf("Expected agent_id 123, got %d", retrieved.AgentID)
	}
	if retrieved.Status != "online" {
		t.Errorf("Expected status 'online', got '%s'", retrieved.Status)
	}
}

// TestAgentStatusService_GetOnlineAgents_Success 测试获取在线客服列表
func TestAgentStatusService_GetOnlineAgents_Success(t *testing.T) {
	service := setupCustomerSessionService(t)
	agentService := NewAgentStatusService(repository.NewAgentStatusRepositoryWithDB(db.GetDB()), repository.NewCustomerSessionRepositoryWithDB(db.GetDB()))

	agent1 := &model.AgentStatus{
		AgentID:     123,
		AgentName:   "客服 A",
		Status:      "online",
		MaxSessions: 5,
	}
	agent2 := &model.AgentStatus{
		AgentID:     456,
		AgentName:   "客服 B",
		Status:      "offline",
		MaxSessions: 5,
	}
	service.agentRepo.Create(context.Background(), agent1)
	service.agentRepo.Create(context.Background(), agent2)

	if err := agentService.GoOnline(context.Background(), 123); err != nil {
		t.Fatalf("GoOnline failed: %v", err)
	}

	agents, err := agentService.GetOnlineAgents(context.Background())
	if err != nil {
		t.Fatalf("GetOnlineAgents failed: %v", err)
	}

	if len(agents) != 1 {
		t.Errorf("Expected 1 online agent, got %d", len(agents))
	}
	if agents[0].AgentID != 123 {
		t.Errorf("Expected agent_id 123, got %d", agents[0].AgentID)
	}
}

// TestAgentStatusService_GoOnline_Success 测试客服上线
func TestAgentStatusService_GoOnline_Success(t *testing.T) {
	service := setupCustomerSessionService(t)
	agentService := NewAgentStatusService(repository.NewAgentStatusRepositoryWithDB(db.GetDB()), repository.NewCustomerSessionRepositoryWithDB(db.GetDB()))

	agent := &model.AgentStatus{
		AgentID:     123,
		AgentName:   "客服 A",
		Status:      "offline",
		MaxSessions: 5,
	}
	service.agentRepo.Create(context.Background(), agent)

	err := agentService.GoOnline(context.Background(), 123)
	if err != nil {
		t.Fatalf("GoOnline failed: %v", err)
	}

	updated, _ := agentService.GetAgentStatus(context.Background(), 123)
	if updated.Status != "online" {
		t.Errorf("Expected status 'online', got '%s'", updated.Status)
	}
}

// TestAgentStatusService_GoOffline_Success 测试客服下线
func TestAgentStatusService_GoOffline_Success(t *testing.T) {
	service := setupCustomerSessionService(t)
	agentService := NewAgentStatusService(repository.NewAgentStatusRepositoryWithDB(db.GetDB()), repository.NewCustomerSessionRepositoryWithDB(db.GetDB()))

	agent := &model.AgentStatus{
		AgentID:        123,
		AgentName:      "客服 A",
		Status:         "online",
		MaxSessions:    5,
		ActiveSessions: 0,
	}
	service.agentRepo.Create(context.Background(), agent)

	err := agentService.GoOffline(context.Background(), 123)
	if err != nil {
		t.Fatalf("GoOffline failed: %v", err)
	}

	updated, _ := agentService.GetAgentStatus(context.Background(), 123)
	if updated.Status != "offline" {
		t.Errorf("Expected status 'offline', got '%s'", updated.Status)
	}
}

// TestAgentStatusService_GoOffline_WithActiveSessions 测试有活跃会话时下线
func TestAgentStatusService_GoOffline_WithActiveSessions(t *testing.T) {
	service := setupCustomerSessionService(t)
	agentService := NewAgentStatusService(repository.NewAgentStatusRepositoryWithDB(db.GetDB()), repository.NewCustomerSessionRepositoryWithDB(db.GetDB()))

	agent := &model.AgentStatus{
		AgentID:        123,
		AgentName:      "客服 A",
		Status:         "online",
		MaxSessions:    5,
		ActiveSessions: 2,
	}
	service.agentRepo.Create(context.Background(), agent)

	err := agentService.GoOffline(context.Background(), 123)
	if err == nil {
		t.Error("Expected error for active sessions")
	}
}

// TestAISuggestionService_GetSuggestions_Success 测试获取 AI 建议列表
func TestAISuggestionService_GetSuggestions_Success(t *testing.T) {
	service := setupCustomerSessionService(t)
	suggestionService := NewAISuggestionService()

	sessionReq := &CreateSessionRequest{
		GroupCode: model.PlatformDouyin,
		AccountID: "account_123",
		UserID:    "user_123",
	}
	session, _ := service.CreateSession(context.Background(), sessionReq)

	for i := 0; i < 3; i++ {
		seed := &model.AISuggestion{
			SessionID:  session.SessionID,
			MessageID:  1,
			Suggestion: "Suggestion " + string(rune('0'+i)),
			Confidence: 0.9,
			Source:     "ai-model",
		}
		if err := suggestionService.suggestionRepo.Create(context.Background(), seed); err != nil {
			t.Fatalf("预置 AI 建议失败: %v", err)
		}
	}

	suggestions, err := suggestionService.GetSuggestions(context.Background(), session.SessionID)
	if err != nil {
		t.Fatalf("GetSuggestions failed: %v", err)
	}

	if len(suggestions) != 3 {
		t.Errorf("Expected 3 suggestions, got %d", len(suggestions))
	}
}

// TestAISuggestionService_UseSuggestion_Success 测试使用 AI 建议
func TestAISuggestionService_UseSuggestion_Success(t *testing.T) {
	service := setupCustomerSessionService(t)
	suggestionService := NewAISuggestionService()

	sessionReq := &CreateSessionRequest{
		GroupCode: model.PlatformDouyin,
		AccountID: "account_123",
		UserID:    "user_123",
	}
	session, _ := service.CreateSession(context.Background(), sessionReq)

	seed := &model.AISuggestion{
		SessionID:  session.SessionID,
		MessageID:  1,
		Suggestion: "这是建议",
		Confidence: 0.9,
		Source:     "ai-model",
	}
	if err := suggestionService.suggestionRepo.Create(context.Background(), seed); err != nil {
		t.Fatalf("预置 AI 建议失败: %v", err)
	}

	err := suggestionService.UseSuggestion(context.Background(), seed.ID, 123)
	if err != nil {
		t.Fatalf("UseSuggestion failed: %v", err)
	}

	suggestions, _ := suggestionService.suggestionRepo.GetBySessionID(context.Background(), session.SessionID)
	if len(suggestions) == 0 || !suggestions[0].IsUsed {
		t.Error("Expected suggestion to be marked as used")
	}
}

// TestQuickReplyService_CreateReply_Success 测试创建快捷回复
func TestQuickReplyService_CreateReply_Success(t *testing.T) {
	setupCustomerSessionService(t)
	replyService := NewQuickReplyService()

	req := &CreateReplyRequest{
		Category:  "问候语",
		Title:     "你好",
		Content:   "您好，有什么可以帮助您的吗？",
		SortOrder: 1,
		IsPublic:  boolPtr(true),
	}

	reply, err := replyService.CreateReply(context.Background(), 123, req)
	if err != nil {
		t.Fatalf("CreateReply failed: %v", err)
	}

	if reply.Category != "问候语" {
		t.Errorf("Expected category '问候语', got '%s'", reply.Category)
	}
	if reply.Title != "你好" {
		t.Errorf("Expected title '你好', got '%s'", reply.Title)
	}
	if reply.CreatedBy != 123 {
		t.Errorf("Expected created_by 123, got %d", reply.CreatedBy)
	}
}

// TestQuickReplyService_UpdateReply_Success 测试更新快捷回复
func TestQuickReplyService_UpdateReply_Success(t *testing.T) {
	setupCustomerSessionService(t)
	replyService := NewQuickReplyService()

	createReq := &CreateReplyRequest{
		Category: "问候语",
		Title:    "你好",
		Content:  "您好",
		IsPublic: boolPtr(true),
	}
	created, _ := replyService.CreateReply(context.Background(), 123, createReq)

	updateReq := &CreateReplyRequest{
		Category: "常用语",
		Title:    "您好！",
		Content:  "您好，有什么可以帮助您的吗？",
		IsPublic: boolPtr(true),
	}
	updated, err := replyService.UpdateReply(context.Background(), created.ID, updateReq)
	if err != nil {
		t.Fatalf("UpdateReply failed: %v", err)
	}

	if updated.Category != "常用语" {
		t.Errorf("Expected category '常用语', got '%s'", updated.Category)
	}
	if updated.Title != "您好！" {
		t.Errorf("Expected title '您好！', got '%s'", updated.Title)
	}
}

// TestQuickReplyService_DeleteReply_Success 测试删除快捷回复
func TestQuickReplyService_DeleteReply_Success(t *testing.T) {
	setupCustomerSessionService(t)
	replyService := NewQuickReplyService()

	req := &CreateReplyRequest{
		Category: "问候语",
		Title:    "你好",
		Content:  "您好",
		IsPublic: boolPtr(true),
	}
	created, _ := replyService.CreateReply(context.Background(), 123, req)

	err := replyService.DeleteReply(context.Background(), created.ID)
	if err != nil {
		t.Fatalf("DeleteReply failed: %v", err)
	}

	_, err = replyService.replyRepo.GetByID(context.Background(), created.ID)
	if err == nil {
		t.Error("Expected error after deletion")
	}
}

// TestQuickReplyService_GetReplies_Success 测试获取快捷回复列表
func TestQuickReplyService_GetReplies_Success(t *testing.T) {
	setupCustomerSessionService(t)
	replyService := NewQuickReplyService()

	for i := 0; i < 3; i++ {
		req := &CreateReplyRequest{
			Category: "问候语",
			Title:    "问候 " + string(rune('0'+i)),
			Content:  "内容",
			IsPublic: boolPtr(true),
		}
		replyService.CreateReply(context.Background(), 123, req)
	}

	replies, err := replyService.GetReplies(context.Background(), "问候语")
	if err != nil {
		t.Fatalf("GetReplies failed: %v", err)
	}

	if len(replies) != 3 {
		t.Errorf("Expected 3 replies, got %d", len(replies))
	}
}

// TestQuickReplyService_GetCategories_Success 测试获取分类列表
func TestQuickReplyService_GetCategories_Success(t *testing.T) {
	setupCustomerSessionService(t)
	replyService := NewQuickReplyService()

	req1 := &CreateReplyRequest{
		Category: "问候语",
		Title:    "你好",
		Content:  "您好",
		IsPublic: boolPtr(true),
	}
	req2 := &CreateReplyRequest{
		Category: "结束语",
		Title:    "再见",
		Content:  "再见",
		IsPublic: boolPtr(true),
	}
	replyService.CreateReply(context.Background(), 123, req1)
	replyService.CreateReply(context.Background(), 123, req2)

	categories, err := replyService.GetCategories(context.Background())
	if err != nil {
		t.Fatalf("GetCategories failed: %v", err)
	}

	if len(categories) != 2 {
		t.Errorf("Expected 2 categories, got %d", len(categories))
	}
}

// TestSessionTagService_CreateTag_Success 测试创建标签
func TestSessionTagService_CreateTag_Success(t *testing.T) {
	setupCustomerSessionService(t)
	tagService := NewSessionTagService()

	req := &CreateTagRequest{
		Name:      "VIP",
		Color:     "#FFD700",
		SortOrder: 1,
	}

	tag, err := tagService.CreateTag(context.Background(), req)
	if err != nil {
		t.Fatalf("CreateTag failed: %v", err)
	}

	if tag.Name != "VIP" {
		t.Errorf("Expected name 'VIP', got '%s'", tag.Name)
	}
	if tag.Color != "#FFD700" {
		t.Errorf("Expected color '#FFD700', got '%s'", tag.Color)
	}
}

// TestSessionTagService_CreateTag_DefaultColor 测试默认颜色
func TestSessionTagService_CreateTag_DefaultColor(t *testing.T) {
	setupCustomerSessionService(t)
	tagService := NewSessionTagService()

	req := &CreateTagRequest{
		Name:      "普通",
		SortOrder: 1,
	}

	tag, err := tagService.CreateTag(context.Background(), req)
	if err != nil {
		t.Fatalf("CreateTag failed: %v", err)
	}

	if tag.Color != "#1890ff" {
		t.Errorf("Expected default color '#1890ff', got '%s'", tag.Color)
	}
}

// TestSessionTagService_UpdateTag_Success 测试更新标签
func TestSessionTagService_UpdateTag_Success(t *testing.T) {
	setupCustomerSessionService(t)
	tagService := NewSessionTagService()

	createReq := &CreateTagRequest{
		Name:      "旧标签",
		Color:     "#1890ff",
		SortOrder: 1,
	}
	created, _ := tagService.CreateTag(context.Background(), createReq)

	updateReq := &CreateTagRequest{
		Name:      "新标签",
		Color:     "#FF0000",
		SortOrder: 2,
	}
	updated, err := tagService.UpdateTag(context.Background(), created.ID, updateReq)
	if err != nil {
		t.Fatalf("UpdateTag failed: %v", err)
	}

	if updated.Name != "新标签" {
		t.Errorf("Expected name '新标签', got '%s'", updated.Name)
	}
	if updated.Color != "#FF0000" {
		t.Errorf("Expected color '#FF0000', got '%s'", updated.Color)
	}
}

// TestSessionTagService_DeleteTag_Success 测试删除标签
func TestSessionTagService_DeleteTag_Success(t *testing.T) {
	setupCustomerSessionService(t)
	tagService := NewSessionTagService()

	req := &CreateTagRequest{
		Name:      "测试标签",
		Color:     "#1890ff",
		SortOrder: 1,
	}
	created, _ := tagService.CreateTag(context.Background(), req)

	err := tagService.DeleteTag(context.Background(), created.ID)
	if err != nil {
		t.Fatalf("DeleteTag failed: %v", err)
	}

	_, err = tagService.tagRepo.GetByID(context.Background(), created.ID)
	if err == nil {
		t.Error("Expected error after deletion")
	}
}

// TestSessionTagService_GetTags_Success 测试获取标签列表
func TestSessionTagService_GetTags_Success(t *testing.T) {
	setupCustomerSessionService(t)
	tagService := NewSessionTagService()

	codes := []string{"tag_a", "tag_b", "tag_c"}
	for i := 0; i < 3; i++ {
		req := &CreateTagRequest{
			Name:      "标签 " + string(rune('0'+i)),
			Code:      codes[i],
			Color:     "#1890ff",
			SortOrder: i,
		}
		if _, err := tagService.CreateTag(context.Background(), req); err != nil {
			t.Fatalf("CreateTag[%d] failed: %v", i, err)
		}
	}

	tags, err := tagService.GetTags(context.Background())
	if err != nil {
		t.Fatalf("GetTags failed: %v", err)
	}

	if len(tags) != 3 {
		t.Errorf("Expected 3 tags, got %d", len(tags))
	}
}

// TestGenerateSessionID 测试生成会话 ID
func TestGenerateSessionID(t *testing.T) {
	id1 := generateSessionID()
	id2 := generateSessionID()

	if id1 == "" {
		t.Error("Expected non-empty session ID")
	}
	if id2 == "" {
		t.Error("Expected non-empty session ID")
	}
	if id1 == id2 {
		t.Error("Expected unique session IDs")
	}
}

// TestAutoCloseStaleSessions_OnlyStaleActiveClosed 验证只有「活跃但超过 TTL」的会话被关闭
//
// 场景：
//   - sessionA: 25h 前有 last_message_at，状态 ai_handling → 应被关闭
//   - sessionB: 1h 前有 last_message_at，状态 ai_handling → 应保留
//   - sessionC: 25h 前 created_at，last_message_at 为空，状态 pending → 应被关闭
//   - sessionD: 25h 前 last_message_at，状态 closed → 不应被重复处理
func TestAutoCloseStaleSessions_OnlyStaleActiveClosed(t *testing.T) {
	db := setupCustomerSessionServiceTestDB(t)
	repo := repository.NewCustomerSessionRepositoryWithDB(db)
	svc := NewCustomerSessionService()

	now := time.Now()
	veryOld := now.Add(-25 * time.Hour)
	recent := now.Add(-1 * time.Hour)

	mk := func(id string, status model.SessionStatus, lastAt *time.Time) *model.CustomerSession {
		s := &model.CustomerSession{
			SessionID:     "sess_" + id,
			GroupCode:     model.PlatformDouyin,
			AccountID:     "acc1",
			UserID:        id,
			Status:        status,
			HandlerType:   model.HandlerTypeAI,
			LastMessage:   "hello",
			LastMessageBy: "user",
			CreatedAt:     veryOld,
		}
		if lastAt != nil {
			s.LastMessageAt = lastAt
		}
		return s
	}

	sA := mk("A", model.SessionStatusAIHandling, &veryOld)
	sB := mk("B", model.SessionStatusAIHandling, &recent)
	sC := mk("C", model.SessionStatusPending, nil)
	sD := mk("D", model.SessionStatusClosed, &veryOld)

	for _, s := range []*model.CustomerSession{sA, sB, sC, sD} {
		if err := repo.Create(context.Background(), s); err != nil {
			t.Fatalf("seed %s failed: %v", s.UserID, err)
		}
	}

	closed, err := svc.AutoCloseStaleSessions(context.Background())
	if err != nil {
		t.Fatalf("AutoCloseStaleSessions failed: %v", err)
	}
	if closed != 2 {
		t.Errorf("expected 2 closed, got %d", closed)
	}

	verify := func(userID string, wantStatus model.SessionStatus) {
		got, err := repo.GetByUserID(context.Background(), userID)
		if err != nil || len(got) == 0 {
			t.Fatalf("verify %s: not found err=%v", userID, err)
		}
		if got[0].Status != wantStatus {
			t.Errorf("user %s: status=%s, want %s", userID, got[0].Status, wantStatus)
		}
	}
	verify("A", model.SessionStatusClosed)
	verify("B", model.SessionStatusAIHandling)
	verify("C", model.SessionStatusClosed)
	verify("D", model.SessionStatusClosed)
}

// TestGetActiveByUserID_RespectsTTL 验证 GetActiveByUserID 受 24h TTL 约束
//
// 场景：用户 user_X 有一个 25h 前的活跃会话 + 1h 前的活跃会话，
// GetActiveByUserID 应只返回 1h 内的（避免复用陈旧上下文）。
func TestGetActiveByUserID_RespectsTTL(t *testing.T) {
	db := setupCustomerSessionServiceTestDB(t)
	repo := repository.NewCustomerSessionRepositoryWithDB(db)

	now := time.Now()
	veryOld := now.Add(-25 * time.Hour)
	recent := now.Add(-1 * time.Hour)

	old := &model.CustomerSession{
		SessionID:     "sess_old",
		GroupCode:     model.PlatformDouyin,
		AccountID:     "tg_acc",
		UserID:        "user_X",
		Status:        model.SessionStatusAIHandling,
		LastMessageAt: &veryOld,
		CreatedAt:     veryOld,
		LastMessage:   "old",
		LastMessageBy: "user",
	}
	newer := &model.CustomerSession{
		SessionID:     "sess_new",
		GroupCode:     model.PlatformDouyin,
		AccountID:     "tg_acc",
		UserID:        "user_X",
		Status:        model.SessionStatusAIHandling,
		LastMessageAt: &recent,
		CreatedAt:     recent,
		LastMessage:   "new",
		LastMessageBy: "user",
	}
	for _, s := range []*model.CustomerSession{old, newer} {
		if err := repo.Create(context.Background(), s); err != nil {
			t.Fatalf("seed failed: %v", err)
		}
	}

	got, err := repo.GetActiveByUserID(context.Background(), "user_X")
	if err != nil {
		t.Fatalf("GetActiveByUserID failed: %v", err)
	}
	if got == nil {
		t.Fatal("expected at least one active session within TTL, got nil")
	}
	if got.SessionID != "sess_new" {
		t.Errorf("expected sess_new (within TTL), got %s", got.SessionID)
	}
}

// TestGetActiveByOneID_CrossPlatformMerge 验证 OneID 跨渠道合并（S3-1）
//
// 场景：用户在网页端创建了一个 OneID=phone:138xxx 的活跃会话，
// 后续从 Telegram 进入时 SenderID 不同（tg_user_99），但 OneID 相同。
// 业务希望复用前一会话。
func TestGetActiveByOneID_CrossPlatformMerge(t *testing.T) {
	db := setupCustomerSessionServiceTestDB(t)
	repo := repository.NewCustomerSessionRepositoryWithDB(db)

	now := time.Now()
	web := &model.CustomerSession{
		SessionID:     "sess_web",
		GroupCode:     model.PlatformWebEmbed,
		AccountID:     "web_acc",
		UserID:        "web_user_42",
		OneID:         "phone:13800001234",
		Status:        model.SessionStatusAIHandling,
		LastMessageAt: &now,
		CreatedAt:     now,
		LastMessage:   "网页端上一条消息",
		LastMessageBy: "user",
	}
	if err := repo.Create(context.Background(), web); err != nil {
		t.Fatalf("seed web session failed: %v", err)
	}

	got, err := repo.GetActiveByOneID(context.Background(), "phone:13800001234")
	if err != nil {
		t.Fatalf("GetActiveByOneID failed: %v", err)
	}
	if got == nil {
		t.Fatal("expected hit on OneID, got nil")
	}
	if got.SessionID != "sess_web" {
		t.Errorf("expected sess_web, got %s", got.SessionID)
	}

	if got, _ := repo.GetActiveByOneID(context.Background(), ""); got != nil {
		t.Errorf("empty OneID should return nil, got %+v", got)
	}
	if got, _ := repo.GetActiveByOneID(context.Background(), "phone:99999999"); got != nil {
		t.Errorf("unknown OneID should return nil, got %+v", got)
	}
}

// TestCreateSession_StoresOneID 验证 CreateSession 持久化 OneID
func TestCreateSession_StoresOneID(t *testing.T) {
	svc := setupCustomerSessionService(t)
	req := &CreateSessionRequest{
		GroupCode: model.PlatformDouyin,
		AccountID: "acc_1",
		UserID:    "user_1",
		OneID:     "phone:13800001234",
	}
	sess, err := svc.CreateSession(context.Background(), req)
	if err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}
	if sess.OneID != "phone:13800001234" {
		t.Errorf("expected OneID stored, got %q", sess.OneID)
	}
}
