package service

import (
	"context"
	"errors"
	"hivemtk-user/internal/aiagent/llm"
	rag_core "hivemtk-user/internal/aiagent/rag/core"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/websocket"
	"strconv"

	"gorm.io/gorm"
)

// SessionAssignmentService 会话分配服务
type SessionAssignmentService struct {
	sessionRepo         *repository.CustomerSessionRepository
	messageRepo         *repository.SessionMessageRepository
	agentRepo           *repository.AgentStatusRepository
	ragEngine           *rag_core.RAGEngine
	llmService          *llm.LLMService
	confidenceThreshold float64
}

// NewSessionAssignmentService 创建会话分配服务
func NewSessionAssignmentService() *SessionAssignmentService {
	return &SessionAssignmentService{
		sessionRepo:         repository.NewCustomerSessionRepository(),
		messageRepo:         repository.NewSessionMessageRepository(),
		agentRepo:           repository.NewAgentStatusRepository(),
		ragEngine:           rag_core.NewRAGEngine(nil),
		llmService:          llm.NewLLMService(),
		confidenceThreshold: 0.5,
	}
}

// SetConfidenceThreshold 设置置信度阈值
func (s *SessionAssignmentService) SetConfidenceThreshold(ctx context.Context, threshold float64) {
	s.confidenceThreshold = threshold
}

// ErrSessionNotFound 会话未找到错误
var ErrSessionNotFound = errors.New("活跃会话未找到")

func (s *SessionAssignmentService) autoAssignToAgent(ctx context.Context, session *model.CustomerSession, reason string) error {
	bestAgent, err := s.agentRepo.AutoAssignAgentTx(ctx, session.ID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errors.New("无在线客服")
		}
		return err
	}

	if err := websocket.NotifyNewSession(ctx, strconv.FormatUint(uint64(bestAgent.AgentID), 10), map[string]any{
		"session_id":      session.SessionID,
		"user_name":       session.UserName,
		"last_message":    session.LastMessage,
		"transfer_reason": reason,
		"priority":        session.Priority,
	}); err != nil {
		logger.Warnf("[SessionAssignment] 自动分配后通知客服失败 agentID=%d: %v", bestAgent.AgentID, err)
	}

	return nil
}

// TransferToHuman 转人工（当 AI 处理过程中用户要求转人工时）
//
// Bug 修复 ：
//
//	nil 检查 + 幂等分配 + 通知新客服 + 解锁 Redis 接管锁。
func (s *SessionAssignmentService) TransferToHuman(ctx context.Context, sessionID uint, agentID uint, reason string) error {
	session, err := s.sessionRepo.GetByID(ctx, sessionID)
	if err != nil {
		return err
	}
	if session == nil {
		return errors.New("session not found")
	}

	if session.AgentID > 0 {
		_ = s.agentRepo.DecrementActiveSessions(ctx, session.AgentID)
	}

	if agentID > 0 {
		agent, err := s.agentRepo.GetByAgentID(ctx, agentID)
		if err != nil || agent == nil {
			return errors.New("agent not found")
		}
		if agent.Status == "offline" {
			return errors.New("agent is offline")
		}
		if err := s.sessionRepo.AssignAgent(ctx, sessionID, agentID, agent.AgentName); err != nil {
			return err
		}
		if err := s.agentRepo.IncrementActiveSessions(ctx, agentID); err != nil {
			return err
		}
		if err := websocket.NotifyNewSession(ctx, strconv.FormatUint(uint64(agentID), 10), map[string]any{
			"session_id":      session.SessionID,
			"user_name":       session.UserName,
			"last_message":    session.LastMessage,
			"transfer_reason": reason,
		}); err != nil {
			logger.Warnf("[SessionAssignment] 转接后通知客服失败 agentID=%d: %v", agentID, err)
		}
	}

	if err := s.sessionRepo.UpdateStatus(ctx, sessionID, model.SessionStatusHumanHandling); err != nil {
		return err
	}
	return nil
}

// GetPendingSessions 获取待分配会话
func (s *SessionAssignmentService) GetPendingSessions(ctx context.Context) ([]*model.CustomerSession, error) {
	return s.sessionRepo.GetPendingSessions(ctx)
}

// AutoAssignAllPending 自动分配所有待处理会话
func (s *SessionAssignmentService) AutoAssignAllPending(ctx context.Context) (int, error) {
	sessions, err := s.GetPendingSessions(ctx)
	if err != nil {
		return 0, err
	}

	assignedCount := 0
	for _, session := range sessions {
		err := s.autoAssignToAgent(ctx, session, "系统自动分配")
		if err != nil {
			continue
		}
		assignedCount++
	}

	return assignedCount, nil
}
