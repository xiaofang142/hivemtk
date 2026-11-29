package websocket

import (
	"sync"

	"hivemtk-user/internal/pkg/utils/logger"
)

// 访客连接上限（OWASP WebSocket 指南：per-user / per-tenant 连接数上限）。
// 变量形式便于用例把上限压到很小来验拒绝路径；<=0 视为不限。
var (
	visitorClientCap          = 10000 // 全实例访客连接总数
	visitorClientCapPerTenant = 2000  // 单租户访客连接数（tenantID==0 只受全局上限约束）
)

var (
	visitorClientsMu sync.RWMutex
	visitorClients   = make(map[string]*Client)
)

// RegisterVisitorClient 注册访客客户端（导出，供跨包集成测试模拟前端在线）。
// 同 session 顶替时关闭旧连接；上限拒绝时静默丢弃（导出入口不返回错误）。
func RegisterVisitorClient(c *Client) {
	prev, ok := registerVisitorClient(c)
	if !ok {
		logger.Warnf("[WebSocket] 访客连接数已达上限，拒绝注册 session=%s tenant=%d", c.sessionID, c.tenantID)
		return
	}
	if prev != nil {
		prev.Close()
	}
}

// registerVisitorClient 注册访客连接。
//
// 返回值：
//   - prev：被本连接顶替的旧连接（同 session 重连）。调用方必须在锁外 prev.Close()，
//     否则旧连接永远留在 writePump 里（send 无人再写）——一条 TCP + 1 个 goroutine 泄漏；
//   - ok：是否接纳。超过全实例/单租户上限时拒绝，注册表不变。
func registerVisitorClient(c *Client) (prev *Client, ok bool) {
	visitorClientsMu.Lock()
	defer visitorClientsMu.Unlock()

	existing, hasExisting := visitorClients[c.sessionID]
	if !hasExisting {
		// 只有新增连接才涨总量；顶替不增加连接数，不应被上限误拒
		if visitorClientCap > 0 && len(visitorClients) >= visitorClientCap {
			return nil, false
		}
		if c.tenantID != 0 && visitorClientCapPerTenant > 0 &&
			countVisitorClientsByTenantLocked(c.tenantID) >= visitorClientCapPerTenant {
			return nil, false
		}
	}
	visitorClients[c.sessionID] = c
	if hasExisting && existing != c {
		return existing, true
	}
	return nil, true
}

// countVisitorClientsByTenantLocked 统计某租户的在线访客连接。调用方必须持锁。
func countVisitorClientsByTenantLocked(tenantID uint) int {
	n := 0
	for _, client := range visitorClients {
		if client.tenantID == tenantID {
			n++
		}
	}
	return n
}

// UnregisterVisitorClient 注销访客客户端（导出，供跨包集成测试）
func UnregisterVisitorClient(c *Client) {
	unregisterVisitorClient(c)
}

func unregisterVisitorClient(c *Client) {
	visitorClientsMu.Lock()
	defer visitorClientsMu.Unlock()
	if existing, ok := visitorClients[c.sessionID]; ok && existing == c {
		delete(visitorClients, c.sessionID)
	}
}

func getVisitorClient(sessionID string) *Client {
	visitorClientsMu.RLock()
	defer visitorClientsMu.RUnlock()
	return visitorClients[sessionID]
}

// VisitorClientCount 当前在线访客连接数（观测/用例用）
func VisitorClientCount() int {
	visitorClientsMu.RLock()
	defer visitorClientsMu.RUnlock()
	return len(visitorClients)
}

// IsVisitorOnline 判断访客是否在线（存在活跃 WebSocket 连接）
// 用于发送坐席/AI 回复时区分实时推送与离线补发，避免重复投递
func IsVisitorOnline(sessionID string) bool {
	return getVisitorClient(sessionID) != nil
}
