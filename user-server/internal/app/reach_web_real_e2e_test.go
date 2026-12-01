package app

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	dbpkg "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/testutil"
)

// TestReachWebSend_RealEndToEnd 真实打通网页客服渠道
func TestReachWebSend_RealEndToEnd(t *testing.T) {
	db := testutil.NewTestDB(t,
		&model.CustomerSession{},
		&model.SessionMessage{},
		&model.AgentStatus{},
		&model.AISuggestion{},
	)
	// SendWeb 链路经无参构造走全局 GetDB()，必须注入本用例的库。
	dbpkg.SetTestDB(db)
	t.Cleanup(func() { dbpkg.SetTestDB(nil) })

	sessionID := "real-web-session-001"
	visitorID := "real-visitor-001"

	now := time.Now()
	session := &model.CustomerSession{
		SessionID:   sessionID,
		Platform:    "web",
		AccountID:   "acc-1",
		UserID:      visitorID,
		UserName:    "真实访客",
		Status:      model.SessionStatusAIHandling,
		HandlerType: model.HandlerTypeAI,
		CreatedAt:   now,
	}
	if err := db.Create(session).Error; err != nil {
		t.Fatalf("插入真实会话失败：%v", err)
	}

	adapter := NewIntegrationReachAdapterFromDB(db)
	const pushContent = "【智能体】您好，这款全自动纸吸管采用食品级原纸，可降解更环保～"
	msgID, err := adapter.SendWeb(context.Background(), sessionID, pushContent)
	if err != nil {
		t.Fatalf("SendWeb 真实调用失败：%v", err)
	}
	if msgID == "" {
		t.Fatalf("SendWeb 应返回非空 msgID")
	}
	t.Logf("✅ SendWeb 真实返回 msgID=%s", msgID)

	var dbMsg model.SessionMessage
	if qErr := db.Where("session_id = ? AND content = ?", sessionID, pushContent).
		First(&dbMsg).Error; qErr != nil {
		t.Fatalf("消息未真实落库 session_messages：%v", qErr)
	}
	if dbMsg.SenderType != "agent" {
		t.Fatalf("落库消息 sender_type 应为 agent，实际 %q", dbMsg.SenderType)
	}
	if dbMsg.SenderName != "客服" {
		t.Fatalf("落库消息 sender_name 应为 客服，实际 %q", dbMsg.SenderName)
	}
	t.Logf("✅ 消息真实落库 session_messages(id=%d, sender=%s)", dbMsg.ID, dbMsg.SenderName)

	var updated model.CustomerSession
	if qErr := db.Where("session_id = ?", sessionID).First(&updated).Error; qErr != nil {
		t.Fatalf("查询会话失败：%v", qErr)
	}
	if updated.LastMessage != pushContent {
		t.Fatalf("会话 LastMessage 未被真实更新，实际 %q", updated.LastMessage)
	}
	if updated.HumanReplyCount != 1 {
		t.Fatalf("会话 HumanReplyCount 应 +1，实际 %d", updated.HumanReplyCount)
	}
	t.Logf("✅ 会话 LastMessage/HumanReplyCount 真实更新")

	_, errNotFound := adapter.SendWeb(context.Background(), "non-existent-session", "内容")
	if errNotFound == nil {
		t.Fatalf("会话不存在时 SendWeb 应返回错误，实际静默成功")
	}
	t.Logf("✅ 会话不存在真实返回错误：%v", errNotFound)
}
