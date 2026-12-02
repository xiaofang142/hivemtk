package websocket

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
)

type Hub struct {
	connections map[uint]map[string]*Client
	register    chan *Client
	unregister  chan *Client
	broadcast   chan *envelopeFrame
	mu          sync.RWMutex
}

type envelopeFrame struct {
	tenantID uint
	agentID  string
	bytes    []byte
}

type Client struct {
	hub       *Hub
	send      chan []byte
	agentID   string
	agentName string
	tenantID  uint
	done      chan struct{}
	closeOnce sync.Once
}

func (c *Client) TenantID() uint { return c.tenantID }

func (c *Client) Close() {
	c.closeOnce.Do(func() {
		close(c.done)
	})
}

func (c *Client) Done() <-chan struct{} { return c.done }

func (c *Client) isClosed() bool {
	select {
	case <-c.done:
		return true
	default:
		return false
	}
}

func (c *Client) trySend(payload []byte) bool {
	if c.isClosed() {
		return false
	}
	select {
	case c.send <- payload:
		return true
	case <-c.done:
		return false
	default:
		return false
	}
}

type Message struct {
	Type    string          `json:"type"`
	AgentID string          `json:"agent_id"`
	Payload json.RawMessage `json:"payload"`
}

func NewHub() *Hub {
	return &Hub{
		connections: make(map[uint]map[string]*Client),
		register:    make(chan *Client, 256),
		unregister:  make(chan *Client, 256),
		broadcast:   make(chan *envelopeFrame, 1024),
	}
}

func (h *Hub) bucketLocked(tenantID uint) map[string]*Client {
	b, ok := h.connections[tenantID]
	if !ok {
		b = make(map[string]*Client)
		h.connections[tenantID] = b
	}
	return b
}

func (h *Hub) dropLocked(tenantID uint, agentID string) (*Client, bool) {
	b, ok := h.connections[tenantID]
	if !ok {
		return nil, false
	}
	existing, ok := b[agentID]
	if !ok {
		return nil, false
	}
	delete(b, agentID)
	if len(b) == 0 {
		delete(h.connections, tenantID)
	}
	return existing, true
}

func (h *Hub) allClientsLocked() []*Client {
	n := 0
	for _, b := range h.connections {
		n += len(b)
	}
	clients := make([]*Client, 0, n)
	for _, b := range h.connections {
		for _, client := range b {
			clients = append(clients, client)
		}
	}
	return clients
}

func (h *Hub) Run() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case client := <-h.register:
			h.mu.Lock()
			if prev, ok := h.dropLocked(client.tenantID, client.agentID); ok {
				prev.Close()
			}
			h.bucketLocked(client.tenantID)[client.agentID] = client
			h.mu.Unlock()
			logger.GetLogger().Info().Str("agent_id", client.agentID).Uint("tenant_id", client.tenantID).Msg("agent connected")

		case client := <-h.unregister:
			h.mu.Lock()
			if existing, ok := h.dropLocked(client.tenantID, client.agentID); ok && existing == client {
				existing.Close()
			}
			h.mu.Unlock()
			logger.GetLogger().Info().Str("agent_id", client.agentID).Uint("tenant_id", client.tenantID).Msg("agent disconnected")

		case frame := <-h.broadcast:
			h.mu.RLock()
			var targets []*Client
			if frame.tenantID == 0 {
				targets = h.allClientsLocked()
			} else if b, ok := h.connections[frame.tenantID]; ok {
				if client, ok := b[frame.agentID]; ok {
					targets = []*Client{client}
				}
			}
			h.mu.RUnlock()

			for _, client := range targets {
				if !client.trySend(frame.bytes) {
					logger.GetLogger().Warn().Str("agent_id", frame.agentID).Uint("tenant_id", client.tenantID).Msg("ws send buffer full or closed, frame dropped")
				}
			}

		case <-ticker.C:
			h.mu.RLock()
			clients := h.allClientsLocked()
			h.mu.RUnlock()

			for _, client := range clients {
				if !client.trySend([]byte(`{"type":"heartbeat"}`)) {
					if client.isClosed() {
						continue
					}

					logger.GetLogger().Warn().Str("agent_id", client.agentID).Msg("ws heartbeat dropped, marking offline")
					h.mu.Lock()
					if existing, ok := h.dropLocked(client.tenantID, client.agentID); ok && existing == client {
						existing.Close()
					}
					h.mu.Unlock()
				}
			}
		}
	}
}

func (h *Hub) Register(client *Client) {
	h.register <- client
}

func (h *Hub) Unregister(client *Client) {
	h.unregister <- client
}

func resolveSendTenant(ctx context.Context, op string) (uint, error) {
	if !tenant.IsMultiTenant() {
		return 0, nil
	}
	id, ok := tenant.FromContext(ctx)
	if !ok {
		logger.GetLogger().Warn().Str("op", op).
			Msg("[ws] on 模式下推送缺租户上下文，已拒绝（绝不退化成全实例推送）")
		return 0, fmt.Errorf("[ws] %s 缺租户上下文（TENANT_MODE=on 下 fail-closed）", op)
	}
	return id, nil
}

func (h *Hub) enqueue(tenantID uint, agentID string, bytes []byte) {
	h.broadcast <- &envelopeFrame{tenantID: tenantID, agentID: agentID, bytes: bytes}
}

func (h *Hub) SendToAgentCtx(ctx context.Context, agentID string, messageType string, payload any) error {
	tid, err := resolveSendTenant(ctx, "SendToAgent "+messageType)
	if err != nil {
		return err
	}
	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	env := MustEnvelope(NextSeq(), messageType, payloadBytes)
	bytes, err := env.MarshalBytes()
	if err != nil {
		return err
	}
	h.enqueue(tid, agentID, bytes)
	return nil
}

func (h *Hub) sendToAgentWithEnvelopeCtx(ctx context.Context, agentID string, env *Envelope) error {
	if env == nil {
		return nil
	}
	tid, err := resolveSendTenant(ctx, "SendToAgent "+env.Type)
	if err != nil {
		return err
	}
	bytes, err := env.MarshalBytes()
	if err != nil {
		return err
	}
	h.enqueue(tid, agentID, bytes)
	return nil
}

func (h *Hub) BroadcastToMerchant(ctx context.Context, merchantID string, messageType string, payload any) error {
	_ = merchantID
	tid, err := resolveSendTenant(ctx, "BroadcastToMerchant "+messageType)
	if err != nil {
		return err
	}
	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	for _, agentID := range h.agentIDsForTenant(tid) {
		env := MustEnvelope(NextSeq(), messageType, payloadBytes)
		bytes, err := env.MarshalBytes()
		if err != nil {
			continue
		}
		h.enqueue(tid, agentID, bytes)
	}
	return nil
}

func (h *Hub) agentIDsForTenant(tid uint) []string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if tid == 0 {
		agentIDs := make([]string, 0, len(h.connections))
		for _, client := range h.allClientsLocked() {
			agentIDs = append(agentIDs, client.agentID)
		}
		return agentIDs
	}
	b := h.connections[tid]
	agentIDs := make([]string, 0, len(b))
	for agentID := range b {
		agentIDs = append(agentIDs, agentID)
	}
	return agentIDs
}

func (h *Hub) IsAgentOnline(ctx context.Context, agentID string) bool {
	tid, err := resolveSendTenant(ctx, "IsAgentOnline")
	if err != nil {
		return false
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	if tid == 0 {
		for _, b := range h.connections {
			if _, ok := b[agentID]; ok {
				return true
			}
		}
		return false
	}
	_, ok := h.connections[tid][agentID]
	return ok
}

func (h *Hub) GetOnlineAgents(ctx context.Context) []string {
	tid, err := resolveSendTenant(ctx, "GetOnlineAgents")
	if err != nil {
		return nil
	}
	h.mu.RLock()
	defer h.mu.RUnlock()

	var pool []*Client
	if tid == 0 {
		pool = h.allClientsLocked()
	} else {
		pool = make([]*Client, 0, len(h.connections[tid]))
		for _, client := range h.connections[tid] {
			pool = append(pool, client)
		}
	}

	agents := make([]string, 0, len(pool))
	for _, client := range pool {
		agents = append(agents, client.agentID)
	}
	return agents
}

func (h *Hub) GetOnlineCount(ctx context.Context) int {
	tid, err := resolveSendTenant(ctx, "GetOnlineCount")
	if err != nil {
		return 0
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	if tid == 0 {
		return len(h.allClientsLocked())
	}
	return len(h.connections[tid])
}

func NewWSClient(hub *Hub, agentID, agentName string) *Client {
	return NewAgentClient(hub, agentID, agentName)
}

func NewAgentClient(hub *Hub, agentID, agentName string) *Client {
	return &Client{
		hub:       hub,
		send:      make(chan []byte, 256),
		agentID:   agentID,
		agentName: agentName,
		done:      make(chan struct{}),
	}
}

func (c *Client) SendChan() <-chan []byte {
	return c.send
}

var globalHub *Hub
var once sync.Once

func GetHub() *Hub {
	once.Do(func() {
		globalHub = NewHub()
		go globalHub.Run()
	})
	return globalHub
}

func NotifyNewSession(ctx context.Context, agentID string, sessionData any) error {
	return GetHub().SendToAgentCtx(ctx, agentID, "new_session", sessionData)
}

func NotifyNewMessage(ctx context.Context, agentID string, messageData any) error {
	return GetHub().SendToAgentCtx(ctx, agentID, "new_message", messageData)
}

func NotifySessionUpdate(ctx context.Context, agentID string, sessionData any) error {
	return GetHub().SendToAgentCtx(ctx, agentID, "session_update", sessionData)
}

func BroadcastAgentStatus(ctx context.Context, statusData any) error {
	return GetHub().BroadcastToMerchant(ctx, "", "agent_status", statusData)
}
