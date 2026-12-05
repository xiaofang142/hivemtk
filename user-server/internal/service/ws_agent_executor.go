package service

import (
	"context"
	"errors"
	"strconv"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/websocket"
)

type WSAgentExecutor struct {
	svc *CustomerSessionService
}

func NewWSAgentExecutor(svc *CustomerSessionService) *WSAgentExecutor {
	return &WSAgentExecutor{svc: svc}
}

var _ websocket.AgentSessionExecutor = (*WSAgentExecutor)(nil)

func (e *WSAgentExecutor) MarkSessionRead(ctx context.Context, agentID uint, sessionID string) error {
	if sessionID == "" {
		return errors.New("session_id is empty")
	}
	if e.svc == nil || e.svc.messageRepo == nil {
		return errors.New("message repository unavailable")
	}
	return e.svc.messageRepo.MarkAsRead(ctx, sessionID, time.Now())
}

func (e *WSAgentExecutor) TakeoverSession(ctx context.Context, agentID uint, sessionID string, reason string) error {
	if sessionID == "" {
		return errors.New("session_id is empty")
	}
	id, err := e.resolveSessionID(ctx, sessionID)
	if err != nil {
		return err
	}
	return e.svc.TakeoverByAgent(ctx, &TakeoverRequest{
		SessionID: id,
		AgentID:   agentID,
		Reason:    reason,
	})
}

func (e *WSAgentExecutor) TransferSession(ctx context.Context, fromAgentID uint, sessionID string, toAgentID uint) error {
	if sessionID == "" {
		return errors.New("session_id is empty")
	}
	if toAgentID == 0 {
		return errors.New("target_agent_id required")
	}
	id, err := e.resolveSessionID(ctx, sessionID)
	if err != nil {
		return err
	}
	sess, err := e.svc.GetSessionByID(ctx, id)
	if err != nil {
		return errors.New("会话不存在")
	}
	if sess.AgentID != fromAgentID {
		return errors.New("无权操作：会话不属于该坐席")
	}
	return e.svc.TransferSession(ctx, id, toAgentID)
}

func (e *WSAgentExecutor) CloseSession(ctx context.Context, agentID uint, sessionID string) error {
	if sessionID == "" {
		return errors.New("session_id is empty")
	}
	id, err := e.resolveSessionID(ctx, sessionID)
	if err != nil {
		return err
	}
	sess, err := e.svc.GetSessionByID(ctx, id)
	if err != nil {
		return errors.New("会话不存在")
	}
	if sess.AgentID != 0 && sess.AgentID != agentID {
		return errors.New("无权操作：会话不属于该坐席")
	}
	return e.svc.UpdateSessionStatus(ctx, id, model.SessionStatusClosed)
}

func (e *WSAgentExecutor) resolveSessionID(ctx context.Context, raw string) (uint, error) {
	if n, err := strconv.ParseUint(raw, 10, 32); err == nil {
		return uint(n), nil
	}
	sess, err := e.svc.sessionRepo.GetBySessionID(ctx, raw)
	if err != nil || sess == nil {
		return 0, errors.New("会话不存在")
	}
	return sess.ID, nil
}
