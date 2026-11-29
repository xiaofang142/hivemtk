package websocket

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"hivemtk-user/internal/config"
	"hivemtk-user/internal/pkg/security"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/service/translation"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"gorm.io/gorm"
)

// VisitorWSHandler 访客 WebSocket 处理器
//
// 端点：GET /api/ws/visitor
// 参数：
//   - session_id  必填
//   - visitor_id  必填
//   - channel_id  可选（缺失时使用 default）
//
// 私域部署模式：无需鉴权，自己网站直连。
// AppKey/Channel 解析由 AppKeyResolve 中间件完成（HTTP API）；WS 端为公开端点。
//
// 每个访客连接分配独立的 trace_id（可由前端通过 X-Trace-Id 透传，或自动生成），
// 并绑定 module=websocket，使该连接生命周期内的所有日志共享同一追踪标识。
//
// 下行消息类型（type 字段）：
//   - welcome            接入欢迎
//   - message            AI/坐席消息
//   - offline_messages   离线消息批量（连接时推送一次）
//   - agent_joined       坐席接管
//   - session_closed     会话关闭
//   - ai_typing          AI 正在输入
//   - error              错误通知
//   - pong               心跳响应
//
// 上行消息类型：
//   - ping        心跳
//   - delivered   标记消息已投递（防止重连重复拉取）
//   - close       关闭
type VisitorWSHandler struct {
	hub          *Hub
	db           *gorm.DB
	langResolver *translation.LangConfigResolver
}

// NewVisitorWSHandler 创建访客 WebSocket 处理器
func NewVisitorWSHandler(db *gorm.DB) *VisitorWSHandler {
	return &VisitorWSHandler{hub: GetHub(), db: db}
}

// SetLangResolver 注入多语言解析器（v1.2 出海方案）。
// 未注入时仍可正常工作，ctx 中语言走默认 zh 兜底。
func (h *VisitorWSHandler) SetLangResolver(r *translation.LangConfigResolver) {
	h.langResolver = r
}

var upgraderVisitor = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin: func(r *http.Request) bool {
		origin := r.Header.Get("Origin")
		if origin == "" {
			return true
		}

		// 同源放行：嵌入式客服页（/chat/embed/*，如 workapi.xapptool.cn）与 API
		// 同域，访客 WS 就从该域发起。白名单按部署域维护，漏配新域名时同源也必须
		// 能连（跨源仍走白名单/私网判定，见下）。
		if config.IsSameOriginWS(origin, r) {
			return true
		}

		if isAllowedOrigin(r) {
			return true
		}

		return isPrivateHostWSOrigin(origin)
	},
}

// isPrivateHostWSOrigin 判定 Origin 是否属于本机/内网开发场景（访客 WS 的
// 第二道 Origin 防线；第一道是 visitor_token 强校验）。
//
// 原实现用 strings.HasPrefix(origin, "http://localhost") / "http://10." / "http://172."
// 等前缀匹配，可被冒牌域名伪造：
//   - "http://localhost.attacker.tld" 命中 "http://localhost" 前缀
//   - "http://10.evil.com" 命中 "http://10." 前缀
//   - "http://172.99.99.99"（公网 IP！）命中 "http://172." 前缀
//
// 改为解析 URL 后对 host 部分精确判定：localhost 主机名，或可解析为 IP 且
// 属于回环/私网段（127/8、10/8、172.16-31、192.168/16、::1）。
func isPrivateHostWSOrigin(rawOrigin string) bool {
	u, err := url.Parse(rawOrigin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	host := u.Hostname()
	if host == "" {
		return false
	}
	if host == "localhost" {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate()
	}
	return false
}

func (h *VisitorWSHandler) HandleVisitorWebSocket(c *gin.Context) {
	sessionID := strings.TrimSpace(c.Query("session_id"))
	visitorID := strings.TrimSpace(c.Query("visitor_id"))
	channelID := strings.TrimSpace(c.Query("channel_id"))
	if channelID == "" {
		channelID = "default"
	}

	ctx := logger.WithTraceID(c.Request.Context(), c.GetHeader("X-Trace-Id"))
	ctx = logger.WithModule(ctx, "websocket")

	// channel_id query 是 channel_ref（SDK/安装引导以 appKey 作 ref）：先在
	// token 校验前交给渠道解析归一化为渠道行自身的 channel_id —— visitor_token
	// 绑定的就是后者（见 service.OpenSession → GenerateVisitorToken(channel.ChannelID,…)），
	// 不归一化会让 app_key 形 ref 因 token 渠道不匹配被 403。解析结果随后还用于
	// 访客连接租户绑定，避免二次查库。
	var resolvedChannel *VisitorChannelView
	if visitorChannelResolver != nil {
		if ch, err := visitorChannelResolver.ResolveByChannelID(ctx, channelID); err == nil && ch != nil {
			resolvedChannel = ch
			if canonical := strings.TrimSpace(ch.ChannelID); canonical != "" {
				channelID = canonical
			}
		}
	}

	visitorToken := strings.TrimSpace(c.Query("visitor_token"))
	if visitorToken == "" {
		visitorToken = strings.TrimSpace(c.Query("token"))
	}
	// 一次性 ticket 优先（2026-11-15 审计 L7）：visitor_token 此前只能走 URL query
	// （进网关/反代 access log）。ticket 由 /api/chat/public/ws-ticket 经
	// visitor_token 头校验后铸造，绑定 (channel, visitor, session) 三元组且单次
	// 消费；命中即视为身份已认证，跳过下面的 visitor_token 复核。
	if tk := strings.TrimSpace(c.Query("ticket")); tk != "" {
		claims, ok := utils.ConsumeWSTicket(tk)
		if !ok || !claims.Visitor {
			logger.Ctx(ctx).Warn().Str("session_id", sessionID).Str("visitor_id", visitorID).Msg("WebSocket 连接 ticket 无效或已消费，已拒绝")
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid or consumed ticket"})
			return
		}
		// 绑定核对：ticket 三元组必须与连接参数一致，防转用到他人会话
		if claims.ChannelID != channelID || claims.VisitorID != visitorID || claims.SessionID != sessionID {
			logger.Ctx(ctx).Warn().Str("session_id", sessionID).Str("visitor_id", visitorID).Msg("WebSocket 连接 ticket 身份绑定不符，已拒绝")
			c.JSON(http.StatusForbidden, gin.H{"error": "ticket identity mismatch"})
			return
		}
	} else if visitorToken == "" && sessionID != "" && visitorID != "" {
		// fail-closed：session_id/visitor_id 已给出但缺 token 一律拒绝，
		// 防止凭 session_id 冒连他人会话接收坐席/AI 回复
		logger.Ctx(ctx).Warn().Str("session_id", sessionID).Str("visitor_id", visitorID).Msg("WebSocket 连接无 visitor_token，已拒绝")
		c.JSON(http.StatusUnauthorized, gin.H{"error": "visitor_token required"})
		return
	}
	if visitorToken != "" {
		secretKey, serr := getVisitorTokenSecret()
		if serr != nil {
			logger.Ctx(ctx).Error().Err(serr).Msg("visitor token 密钥未配置，拒绝连接")
			c.JSON(http.StatusInternalServerError, gin.H{"error": "server visitor token secret not configured"})
			return
		}
		if err := security.ValidateVisitorToken(secretKey, visitorToken, channelID, visitorID, sessionID); err != nil {
			logger.Ctx(ctx).Warn().Str("session_id", sessionID).Str("visitor_id", visitorID).Err(err).Msg("visitor_token 验证失败，拒绝 WebSocket 连接")
			c.JSON(http.StatusForbidden, gin.H{
				"error": "visitor_token 无效或已过期",
			})
			return
		}
	}

	sinceSeq := uint64(0)

	if c.Query("epoch") == CurrentEpoch() {
		if s := strings.TrimSpace(c.Query("since_seq")); s != "" {
			if n, err := strconv.ParseUint(s, 10, 64); err == nil {
				sinceSeq = n
			}
		}
	} else {
		logger.Ctx(ctx).Info().Str("client_epoch", c.Query("epoch")).Str("server_epoch", CurrentEpoch()).
			Msg("[WS] epoch mismatch on query, full resync")
	}

	if sessionID == "" || visitorID == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "缺少必要参数：session_id / visitor_id",
		})
		return
	}

	ctx = injectLangToCtx(ctx, h.langResolver, channelID, 0)

	conn, err := upgraderVisitor.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		logger.Ctx(ctx).Error().Err(err).Str("session_id", sessionID).Str("visitor_id", visitorID).Msg("ws upgrade failed")
		return
	}

	client := NewVisitorClient(h.hub, sessionID, visitorID, channelID)
	// 访客连接租户绑定（specs/001-saas-multi-tenant T024/T026）：
	// 访客无 JWT，租户经 channel 归属解析（chat_channels.tenant_id 行自证）；
	// 上方归一化若已取到渠道行则直接复用，避免二次查库。
	// 解析失败/未装配时静默降级为无绑定（0），下游写入由列默认值兜底（off 模式等价现状）。
	if resolvedChannel != nil && resolvedChannel.TenantID != 0 {
		client.tenantID = resolvedChannel.TenantID
		ctx = tenant.WithTenantID(ctx, resolvedChannel.TenantID)
	}
	client.hub = h.hub
	// 注册即顶替同 session 旧连接（旧连接必须关，见 registerVisitorClient），
	// 超过全实例/单租户连接上限则拒绝本次升级。
	prev, registered := registerVisitorClient(client)
	if !registered {
		logger.Ctx(ctx).Warn().
			Str("session_id", sessionID).
			Uint("tenant_id", client.tenantID).
			Msg("visitor connection limit reached, rejecting")
		_ = conn.WriteControl(websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.CloseTryAgainLater, "visitor connection limit reached"),
			time.Now().Add(writeWait))
		_ = conn.Close()
		return
	}
	if prev != nil {
		// 同 session 重连：关掉旧连接，其写泵退出并关 TCP，读泵随之结束。
		prev.Close()
	}

	logger.Ctx(ctx).Info().
		Str("session_id", sessionID).
		Str("visitor_id", visitorID).
		Str("channel_id", channelID).
		Msg("visitor connected")

	// SafeGo：访客 readPump 解析用户可控 WS 消息、writePump 常驻写泵、onConnect
	// 做欢迎/续传——任一 panic 不能击穿进程（连接级 defer 清理照常执行）
	utils.SafeGo(ctx, "ws.visitor.write_pump", func(_ context.Context) {
		h.writePump(client, conn)
	})
	utils.SafeGo(ctx, "ws.visitor.read_pump", func(_ context.Context) {
		h.readPump(client, conn, ctx)
	})

	utils.SafeGo(ctx, "ws.visitor.on_connect", func(_ context.Context) {
		h.onConnect(client, sinceSeq, ctx)
	})
}

func (h *VisitorWSHandler) onConnect(client *Client, sinceSeq uint64, ctx context.Context) {
	if !client.onConnectInflight.CompareAndSwap(false, true) {
		return
	}
	defer client.onConnectInflight.Store(false)

	if h.db == nil {
		return
	}

	welcomeEnv := MustEnvelope(NextSeq(), TypeWelcome, map[string]any{
		"session_id": client.sessionID,
		"visitor_id": client.visitorID,
		"channel_id": client.channelID,
		"since_seq":  sinceSeq,
		"time":       time.Now().Unix(),
	})
	if bytes, err := welcomeEnv.MarshalBytes(); err == nil {
		sendToClient(client, bytes)
	}

	type offlineRow struct {
		ID           uint      `gorm:"primaryKey"`
		SessionID    string    `gorm:"column:session_id"`
		Content      string    `gorm:"column:content"`
		SenderType   string    `gorm:"column:sender_type"`
		SenderName   string    `gorm:"column:sender_name"`
		AISource     string    `gorm:"column:ai_source"`
		AIConfidence float64   `gorm:"column:ai_confidence"`
		CreatedAt    time.Time `gorm:"column:created_at"`
	}
	var rows []offlineRow
	// 必须 WithContext(ctx)：on 模式 tenancyidx 从 ctx 取租户注入 WHERE tenant_id=?，
	// 裸 h.db.Table(...) 不带 ctx ⇒ 隔离闸 fail-closed ⇒ 离线消息永远拉不到
	// 。
	if err := h.db.WithContext(ctx).Table("session_messages").
		Select("id, session_id, content, sender_type, sender_name, ai_source, ai_confidence, created_at").
		Where("session_id = ? AND sender_type IN ? AND delivered_at IS NULL",
			client.sessionID, []string{"ai", "agent"}).
		Order("created_at ASC").
		Scan(&rows).Error; err != nil {
		logger.Ctx(ctx).Error().Err(err).Str("session_id", client.sessionID).Msg("fetch offline messages failed")
		return
	}

	if len(rows) == 0 {
		if sinceSeq > 0 {
			pending := GlobalPendingAck().PendingSince(client.sessionID, sinceSeq)
			if len(pending) == 0 {
				return
			}
			missedEnv := MustEnvelope(NextSeq(), "missed_ack", map[string]any{
				"session_id": client.sessionID,
				"pending":    pending,
			})
			if bytes, err := missedEnv.MarshalBytes(); err == nil {
				sendToClient(client, bytes)
			}
		}
		return
	}

	// delivered_at 只标"确实进了发送队列"的行：sendToClient 在缓冲满/连接关闭时
	// 返回 false（500ms 超时），这些行必须留在 delivered_at IS NULL，下次连接重投；
	// 否则客户端永远拿不到（PendingSince 只有序号，没有内容端点）。
	ids := make([]uint, 0, len(rows))
	for _, r := range rows {
		env := MustEnvelope(NextSeq(), TypeMessage, map[string]any{
			"id":          r.ID,
			"content":     r.Content,
			"sender_type": r.SenderType,
			"sender_name": r.SenderName,
			"ai_source":   r.AISource,
			"confidence":  r.AIConfidence,
			"created_at":  r.CreatedAt,
			"offline":     true,
		})
		if bytes, err := env.MarshalBytes(); err == nil {
			if sendToClient(client, bytes) {
				ids = append(ids, r.ID)
				GlobalPendingAck().Track(client.sessionID, env.Seq)
			}
		}
	}

	if len(ids) == 0 {
		logger.Ctx(ctx).Warn().Str("session_id", client.sessionID).
			Msg("offline messages all dropped (send buffer full), left delivered_at NULL for retry")
		return
	}

	now := time.Now()
	if err := h.db.WithContext(ctx).Table("session_messages").
		Where("session_id = ? AND id IN ?", client.sessionID, ids).
		Update("delivered_at", &now).Error; err != nil {
		logger.Ctx(ctx).Error().Err(err).Str("session_id", client.sessionID).Msg("mark delivered failed")
	}
}

// sendToClient 把一帧投进客户端发送队列；返回是否入队成功。
// 调用方（离线补发）据此决定 delivered_at 是否可标——失败即留待下次重试。
func sendToClient(client *Client, payload []byte) bool {
	defer func() {
		if r := recover(); r != nil {
			logger.Errorf("[WebSocket] send panic recovered: session=%s panic=%v\n%s", client.sessionID, r, debug.Stack())
		}
	}()
	return client.sendWithTimeout(payload, 500*time.Millisecond)
}

func (h *VisitorWSHandler) writePump(client *Client, conn *websocket.Conn) {
	defer func() {
		_ = conn.Close()
	}()

	ticker := time.NewTicker(pingPeriod)
	defer ticker.Stop()

	for {
		select {
		case <-client.done:
			// 连接被 Close（同 session 重连顶替/上限清理）：发关闭帧退出。
			_ = conn.SetWriteDeadline(time.Now().Add(writeWait))
			_ = conn.WriteMessage(websocket.CloseMessage, []byte{})
			return
		case message, ok := <-client.send:
			if !ok {
				_ = conn.SetWriteDeadline(time.Now().Add(writeWait))
				_ = conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			_ = conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := conn.WriteMessage(websocket.TextMessage, message); err != nil {
				return
			}
		case <-ticker.C:
			_ = conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

func (h *VisitorWSHandler) readPump(client *Client, conn *websocket.Conn, ctx context.Context) {
	defer func() {
		unregisterVisitorClient(client)
		// 待 ACK 集合按 session 共享：只有"当前注册的那条连接"退出时才清理。
		// 旧连接被同 session 新连接顶替后（registerVisitorClient 会 Close 旧连接），
		// 它的读泵迟到退出不能清掉新连接刚 Track 的离线消息。
		if getVisitorClient(client.sessionID) == nil {
			GlobalPendingAck().Drop(client.sessionID)
		}
		_ = conn.Close()
		logger.Ctx(ctx).Info().Str("session_id", client.sessionID).Msg("visitor disconnected")
	}()

	conn.SetReadLimit(maxMessageSize)
	_ = conn.SetReadDeadline(time.Now().Add(pongWait))
	conn.SetPongHandler(func(string) error {
		_ = conn.SetReadDeadline(time.Now().Add(pongWait))
		return nil
	})

	msgLimiter := newMessageRateLimiter(10, 20)

	for {
		_, message, err := conn.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
				logger.Ctx(ctx).Error().Err(err).Str("session_id", client.sessionID).Msg("ws read error")
			}
			break
		}

		if !msgLimiter.Allow() {
			logger.Ctx(ctx).Warn().Str("session_id", client.sessionID).Msg("ws message rate limit exceeded")
			sendVisitorError(client, "消息过于频繁，请稍后再试")
			continue
		}

		var msg map[string]any
		if err := json.Unmarshal(message, &msg); err != nil {
			sendVisitorError(client, "消息格式错误")
			continue
		}

		msgType, _ := msg["type"].(string)
		switch msgType {
		case "ping":
			pongEnv := MustEnvelope(NextSeq(), TypePong, map[string]any{"time": time.Now().Unix()})
			if bytes, err := pongEnv.MarshalBytes(); err == nil {
				sendToClient(client, bytes)
			}
		case "ack":
			ackedCount := handleAckMessage(client, msg)
			logger.Ctx(ctx).Debug().Str("session_id", client.sessionID).Int("acked", ackedCount).Msg("ack received")
		case "resume":

			sinceSeq := uint64(0)
			if msgEpoch, _ := msg["epoch"].(string); msgEpoch == CurrentEpoch() {
				sinceSeq = parseSinceSeq(msg)
			} else {
				logger.Ctx(ctx).Info().Str("session_id", client.sessionID).
					Msg("[WS] epoch mismatch on resume, full resync")
			}
			logger.Ctx(ctx).Info().Str("session_id", client.sessionID).Uint64("since_seq", sinceSeq).Msg("resume requested")
			// SafeGo：resume 续传 panic 不能击穿进程
			utils.SafeGo(ctx, "ws.visitor.resume", func(_ context.Context) {
				h.onConnect(client, sinceSeq, ctx)
			})
		case "delivered":
			logger.Ctx(ctx).Debug().Str("session_id", client.sessionID).Interface("ack", msg).Msg("received delivered ack (legacy)")
		case "close":
			logger.Ctx(ctx).Info().Str("session_id", client.sessionID).Msg("visitor closed connection")
			return
		default:
			logger.Ctx(ctx).Warn().Str("session_id", client.sessionID).Str("msg_type", msgType).Msg("unhandled message type")
		}
	}
}

func handleAckMessage(client *Client, msg map[string]any) int {
	raw, ok := msg["seq"]
	if !ok {
		return 0
	}
	var seqs []uint64
	switch v := raw.(type) {
	case float64:
		seqs = []uint64{uint64(v)}
	case []any:
		for _, item := range v {
			if f, ok := item.(float64); ok {
				seqs = append(seqs, uint64(f))
			}
		}
	case []uint64:
		seqs = v
	}
	return GlobalPendingAck().Ack(client.sessionID, seqs...)
}

func parseSinceSeq(msg map[string]any) uint64 {
	if v, ok := msg["since_seq"].(float64); ok {
		return uint64(v)
	}
	return 0
}

func sendVisitorError(client *Client, msg string) {
	errBytes, _ := json.Marshal(map[string]any{
		"type": TypeError,
		"payload": map[string]any{
			"message": msg,
		},
	})
	sendToClient(client, errBytes)
}

type messageRateLimiter struct {
	rate   float64
	cap    float64
	tokens float64
	last   time.Time
	mu     sync.Mutex
}

func newMessageRateLimiter(rate, cap float64) *messageRateLimiter {
	return &messageRateLimiter{
		rate:   rate,
		cap:    cap,
		tokens: cap,
		last:   time.Now(),
	}
}

func (rl *messageRateLimiter) Allow() bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()
	elapsed := now.Sub(rl.last).Seconds()
	rl.last = now
	rl.tokens += elapsed * rl.rate
	if rl.tokens > rl.cap {
		rl.tokens = rl.cap
	}

	if rl.tokens >= 1 {
		rl.tokens--
		return true
	}
	return false
}

func getVisitorTokenSecret() (string, error) {
	if cfg := config.GetAppConfig(); cfg.Security.VisitorTokenSecret != "" {
		return cfg.Security.VisitorTokenSecret, nil
	}

	return "", errors.New("VISITOR_TOKEN_SECRET 未配置")
}
