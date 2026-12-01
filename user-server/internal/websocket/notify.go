package websocket

import (
	"context"
	"strconv"
)

// 消息类型常量（统一管理）
const (
	TypeNewSession    = "new_session"
	TypeNewMessage    = "new_message"
	TypeSessionUpdate = "session_update"

	TypeWelcome     = "welcome"
	TypeMessage     = "message"
	TypeAgentJoined = "agent_joined"
	TypeAITyping    = "ai_typing"
	TypeError       = "error"
	TypePong        = "pong"
)

// SendToAgent 发送消息给指定客服（坐席 ID 为 uint）
//
// 内部走 Envelope：分配全局 seq 编号，便于客户端排序 / 丢包检测。
// 不自动 track ACK（agent 端仅用 seq 做排序）。
// ctx 必带租户：坐席 ID 只在租户内有意义（on 模式无租户 ⇒ fail-closed，见 resolveSendTenant）。
func SendToAgent(ctx context.Context, messageType string, payload any, agentID uint) error {
	agentIDStr := strconv.FormatUint(uint64(agentID), 10)
	env := MustEnvelope(NextSeq(), messageType, payload)
	return GetHub().sendToAgentWithEnvelopeCtx(ctx, agentIDStr, env)
}

// BroadcastToAll 广播给所有坐席
//
// ctx 必带租户：on 模式下只发本租户（on 无租户 ⇒ fail-closed）。
func BroadcastToAll(ctx context.Context, messageType string, payload any) error {
	return GetHub().BroadcastToAllCtx(ctx, messageType, payload)
}

// BroadcastToAgents 广播给所有坐席（排除访客）
//
// ctx 必带租户：on 模式下只发本租户（on 无租户 ⇒ fail-closed）。
// 租户过滤是硬性语义：不加过滤时，访客会话开场/转人工时 service 层广播的
// session 详情会推给全实例所有坐席，租户 B 的工作台会弹出租户 A 的会话。
func BroadcastToAgents(ctx context.Context, messageType string, payload any) error {
	return GetHub().BroadcastToAgentsCtx(ctx, messageType, payload)
}

// BroadcastToAllCtx 广播给 ctx 租户下的所有客户端（off 模式 = 全实例，语义不变）
//
// 走 Envelope 统一分配 seq：保证全站消息序号单调递增。
// agent 端不自动 Track ACK（agent 端仅用 seq 做排序，不维护待 ACK 队列）。
func (h *Hub) BroadcastToAllCtx(ctx context.Context, messageType string, payload any) error {
	tid, err := resolveSendTenant(ctx, "BroadcastToAll "+messageType)
	if err != nil {
		return err
	}
	env := MustEnvelope(NextSeq(), messageType, payload)
	bytes, err := env.MarshalBytes()
	if err != nil {
		return err
	}

	h.mu.RLock()
	pool := h.allClientsLocked()
	if tid != 0 {
		pool = make([]*Client, 0, len(h.connections[tid]))
		for _, client := range h.connections[tid] {
			pool = append(pool, client)
		}
	}
	h.mu.RUnlock()

	for _, client := range pool {
		client.trySend(bytes)
	}

	return nil
}

// BroadcastToAgentsCtx 广播给 ctx 租户下的所有坐席（不含访客）
//
// 走 Envelope 统一分配 seq：保证全站消息序号单调递增。
func (h *Hub) BroadcastToAgentsCtx(ctx context.Context, messageType string, payload any) error {
	tid, err := resolveSendTenant(ctx, "BroadcastToAgents "+messageType)
	if err != nil {
		return err
	}
	env := MustEnvelope(NextSeq(), messageType, payload)
	bytes, err := env.MarshalBytes()
	if err != nil {
		return err
	}

	h.mu.RLock()
	pool := h.allClientsLocked()
	if tid != 0 {
		pool = make([]*Client, 0, len(h.connections[tid]))
		for _, client := range h.connections[tid] {
			pool = append(pool, client)
		}
	}
	h.mu.RUnlock()

	for _, client := range pool {
		client.trySend(bytes)
	}
	return nil
}
