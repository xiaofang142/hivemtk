package channelgw

import (
	"context"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/metrics"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/tracing"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

const (
	wsRegisterTimeout     = 15 * time.Second
	wsReadIdleTimeout     = 90 * time.Second
	wsWriteTimeout        = 10 * time.Second
	wsHandshakeTimeout    = 10 * time.Second
	wsPushIntervalDefault = 2 * time.Second
	wsPushBatchDefault    = 20
	wsMaxFrameSize        = 1 << 20
	wsPipelineTimeout     = 30 * time.Second

	// wsIngestMaxMessagesDefault 与 bridge.HTTPIngestMaxMessages 同值：两条入口
	// 共读参数中心 bridge.ingest_max_messages，改一处两边同时生效。channelgw 不能
	// import bridge（bridge 已 import 本包），所以常量在这里再声明一次，改动必须同步。
	wsIngestMaxMessagesDefault = 200
)

// WS 注册/帧级拒绝的稳定原因码：客户端据此分支，不依赖中文文案或 DB 原文。
const (
	// wsReasonIdentityUnavailable 连接没有可用的账号级身份（缺识别码 / 绑定器缺省）。
	wsReasonIdentityUnavailable = "identity_unavailable"
	// wsReasonIdentityMismatch register 帧自报的渠道/账号与凭据解析结果不一致。
	wsReasonIdentityMismatch = "register_identity_mismatch"
	// wsReasonMessageMismatch 帧内单条消息的渠道/账号与连接身份不一致。
	wsReasonMessageMismatch = "message_identity_mismatch"
)

func runtimeWSRegisterTimeout(ctx context.Context) time.Duration {
	return service.GlobalConfigParam().GetDuration(ctx, "channelgw", "ws_register_timeout", wsRegisterTimeout)
}
func runtimeWSReadIdleTimeout(ctx context.Context) time.Duration {
	return service.GlobalConfigParam().GetDuration(ctx, "channelgw", "ws_read_idle_timeout", wsReadIdleTimeout)
}
func runtimeWSWriteTimeout(ctx context.Context) time.Duration {
	return service.GlobalConfigParam().GetDuration(ctx, "channelgw", "ws_write_timeout", wsWriteTimeout)
}
func runtimeWSPushIntervalDefault(ctx context.Context) time.Duration {
	// key 必须是 channelgw.ws_push_interval —— 与 config_param_seeds.go 里的登记一致。
	// 这里原本写成 "ws_push_interval_default"，种子里并没有这个 key，
	// GetDuration 每次都 miss 然后回落到兜底值，等于这个参数改了永远不生效（硬闸也管不到：
	// 它只检查「种子 key 有没有读取点」，而这里是读取点用了另一个 key）。
	return service.GlobalConfigParam().GetDuration(ctx, "channelgw", "ws_push_interval", wsPushIntervalDefault)
}
func runtimeWSPipelineTimeout(ctx context.Context) time.Duration {
	return service.GlobalConfigParam().GetDuration(ctx, "channelgw", "ws_pipeline_timeout", wsPipelineTimeout)
}

// runtimeWSIngestMaxMessages 单帧上行消息条数上限。
//
// key 与 HTTP 入口（bridge.ingest_max_messages）同源：channelgw 不能 import bridge，
// 只能共读参数中心；运维改一处，/api/channelbus/ingest 与 WS 两条入口同时生效。
func runtimeWSIngestMaxMessages(ctx context.Context) int {
	n := service.GlobalConfigParam().GetInt(ctx, "bridge", "ingest_max_messages", wsIngestMaxMessagesDefault)
	if n <= 0 {
		return wsIngestMaxMessagesDefault
	}
	return n
}

// WSIngestTruncatedMessages 因超出 bridge.ingest_max_messages 被截断的 WS 上行消息
// 累计数。与 IngestExtraDroppedKeys 同为进程级原子计数：WS 此前完全没有条数上限，
// 一帧 1 MB 可以推上千条消息逐条落库 + 触发 AI（F-S055-05）。
var WSIngestTruncatedMessages atomic.Int64

// BoundIdentity 是连接凭据（identify_code）证明的权威身份，由装配层注入的
// TenantBinder 返回。
//
// AccountID 必须是内部 channel_accounts.id 的十进制串：WS 的入站落库、出站认领
// 与 ack 回写全部只用它一个键。平台侧账号标识（如小红书用户 ID）只能在绑定器内部
// 一次性映射成行 ID，绝不允许以原文进入本结构——否则 ClaimOutbound 永远匹配不到
// 用内部 ID 写入的 message_hub.account_id，表现为「连接健康但零下发」。
type BoundIdentity struct {
	TenantID uint
	// Channel 是 NormalizeChannel 之后的规范渠道名。
	Channel string
	// AccountID 是内部账号行 ID 的十进制串（唯一认领键）。
	AccountID string
	// AccountRef 是 register 帧自报、并经绑定器验证指向同一账号行的原文。
	// 允许与 AccountID 不同（平台标识经显式映射）；channelgw 用它复核
	// 「帧里声明的账号」就是绑定器验证过的那个，防止绑定器悄悄换号。
	AccountRef string
}

// WSTransport WebSocket 传输处理器。
type WSTransport struct {
	pipeline     IngressPipeline
	registry     *Registry
	upgrader     websocket.Upgrader
	pushInterval time.Duration
	pushBatch    int
	OnRegister   func(ctx context.Context, channel, accountID string)

	// TenantBinder 在 register 帧判清连接身份（租户 + 规范渠道 + 内部账号行 ID）。
	//
	// 由装配层注入（router 把 bridge 的解析函数交进来）：本包不能直接 import
	// bridge —— bridge 已经 import channelgw，反向依赖会成环。
	//
	// 契约：
	//   - 返回 error ⇒ 拒绝该连接（回 register_reject）。
	//   - identity 非 nil ⇒ 它是权威身份。帧里自报的 (channel, account_id) 必须与
	//     之一致（渠道按别名归一后比较，账号与 AccountRef 比较），否则拒绝；
	//     连接后续所有管道调用只用 identity 的规范 (channel, accountID)。
	//   - identity 为 nil 且多租户模式 ⇒ 判不清账号归属，拒绝（fail-closed）；
	//     off 模式（无识别码的单机部署）保持旧语义，沿用帧自报值。
	TenantBinder func(r *http.Request, channel, accountID string) (context.Context, *BoundIdentity, error)
}

// NewWSTransport 构造 WS 传输。registry 为 nil 时使用 Default。
func NewWSTransport(pipeline IngressPipeline, registry *Registry) *WSTransport {
	if registry == nil {
		registry = Default
	}
	return &WSTransport{
		pipeline: pipeline,
		registry: registry,
		upgrader: websocket.Upgrader{
			ReadBufferSize:  4096,
			WriteBufferSize: 4096,
			// 升级握手本身也要有上界：没有 HandshakeTimeout 时，一个只发一半
			// 请求头就不再读写的对端同样能钉住 handler goroutine。
			HandshakeTimeout: wsHandshakeTimeout,
			// 校验 Origin 与 Host 一致（同源）或命中显式白名单；
			// 渠道客户端通常不带 Origin（非浏览器），不受影响。
			CheckOrigin: func(r *http.Request) bool {
				origin := r.Header.Get("Origin")
				if origin == "" {
					return true
				}
				scheme := "http"
				if r.TLS != nil {
					scheme = "https"
				}
				if p := r.Header.Get("X-Forwarded-Proto"); p != "" {
					scheme = p
				}
				if origin == scheme+"://"+r.Host {
					return true
				}
				for _, a := range strings.Split(os.Getenv("CHANNEL_WS_ALLOWED_ORIGINS"), ",") {
					if strings.TrimSpace(a) != "" && strings.TrimSpace(a) == origin {
						return true
					}
				}
				logger.Warnf("[ChannelGW WS] 拒绝跨源 WebSocket 握手 origin=%s host=%s", origin, r.Host)
				return false
			},
		},
		pushInterval: runtimeWSPushIntervalDefault(context.Background()),
		pushBatch:    wsPushBatchDefault,
	}
}

// HandleWS gin 处理器：GET /api/channelbus/ws。
// 握手（register）通过后进入双泵循环，连接断开才返回。
func (t *WSTransport) HandleWS(c *gin.Context) {
	reqCtx := c.Request.Context()
	conn, err := t.upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		logger.Warnf("[ChannelGW WS] 协议升级失败: %v", err)
		return
	}

	_ = conn.SetReadDeadline(time.Now().Add(runtimeWSRegisterTimeout(reqCtx)))
	var reg Frame
	if err := conn.ReadJSON(&reg); err != nil {
		logger.Warnf("[ChannelGW WS] 读取 register 帧失败: %v", err)
		_ = conn.Close()
		return
	}
	channel, accountID, reason := t.validateRegister(&reg)
	if reason != "" {
		t.reject(conn, reqCtx, channel, accountID, reason)
		return
	}

	// 身份归属必须在双泵启动前判清：on 模式下 channel/account_id 是唯一的归属线索，
	// 带着无绑定的 ctx 进泵，每一帧的读写都会被隔离 callback 判错，而泵里所有错误
	// 只落一行 Warn —— 渠道端看见连接正常、心跳照常，消息与下发却一条都没落地。
	base := context.Background()
	if t.TenantBinder == nil {
		// 没有注入绑定器就等于没有身份校验。多租户下必须 fail-closed
		// （F-S055-10）；单租户保持改造前行为，但至少留下一条可查的告警。
		if tenant.IsMultiTenant() {
			t.reject(conn, reqCtx, channel, accountID, wsReasonIdentityUnavailable)
			return
		}
		logger.Warnf("[ChannelGW WS] 未注入身份绑定器，单租户模式按旧语义放行: channel=%s account=%s",
			channel, accountID)
	} else {
		bound, identity, terr := t.TenantBinder(c.Request, channel, accountID)
		if terr != nil {
			t.reject(conn, reqCtx, channel, accountID, terr.Error())
			return
		}
		if identity == nil {
			// 绑定器没有给出账号级身份：on 模式判不清归属，拒绝；off 模式
			// （单机、无识别码部署）保持旧语义。
			if tenant.IsMultiTenant() {
				t.reject(conn, reqCtx, channel, accountID, wsReasonIdentityUnavailable)
				return
			}
		} else {
			canonicalChannel, canonicalAccount, mismatch := t.admitIdentity(identity, channel, accountID)
			if mismatch != "" {
				logger.Warnf("[ChannelGW WS] 注册拒绝（身份与帧不一致）: frame_channel=%s frame_account=%s identity_channel=%s identity_account=%s reason=%s",
					channel, accountID, identity.Channel, identity.AccountID, mismatch)
				t.reject(conn, reqCtx, channel, accountID, mismatch)
				return
			}
			// 从这里起只用凭据证明的规范身份：入站落库、出站认领、ack 回写
			// 共用同一个键，客户端自报值不再参与（F-S055-01 / F-S055-02）。
			channel, accountID = canonicalChannel, canonicalAccount
		}
		if bound != nil {
			base = bound
		}
	}
	_ = conn.SetReadDeadline(time.Now().Add(runtimeWSReadIdleTimeout(reqCtx)))

	cn := &wsConn{
		t:         t,
		conn:      conn,
		channel:   channel,
		accountID: accountID,
		base:      base,
		done:      make(chan struct{}),
	}
	logger.Infof("[ChannelGW WS] 渠道连接已注册: channel=%s account=%s", channel, accountID)

	if t.OnRegister != nil {

		utils.SafeGo(context.Background(), "channelgw.ws.on_register", func(ctx context.Context) {
			// BackgroundWithTenant：这条异步回调不随连接断开而取消，但必须带着
			// 本连接的租户归属，否则它写的账号在线位落不进任何租户。
			cbCtx, cancel := context.WithTimeout(tenant.BackgroundWithTenant(base), 3*time.Second)
			defer cancel()
			t.OnRegister(cbCtx, channel, accountID)
		})
	}

	// SafeGo：渠道桥接 read/pump 双泵常驻解析外部渠道帧，panic 不能击穿进程
	// （连接级 defer 清理在 panic 展开时照常执行，SafeGo 只兜底层）
	utils.SafeGo(context.Background(), "channelgw.ws.read_pump", func(_ context.Context) {
		cn.readPump()
	})
	utils.SafeGo(context.Background(), "channelgw.ws.push_pump", func(_ context.Context) {
		cn.pushPump()
	})
	<-cn.done
	logger.Infof("[ChannelGW WS] 渠道连接已断开: channel=%s account=%s", channel, accountID)
}

// reject 写 register_reject 帧并关闭连接。
//
// 拒绝发生在 gin 的请求 goroutine 上，而 /api/channelbus/ws 被排除在全局限流之外：
// 对端升级成功后不读（脚本一行即可），没有写超时的 WriteJSON 会一直阻塞在 socket
// 发送缓冲区，把 goroutine + TCP + FD 一起钉住（F-S055-04）。所以每条 pre-pump 写
// 都必须先设写超时，与 send() 的数据帧路径保持同一条纪律。
func (t *WSTransport) reject(conn *websocket.Conn, ctx context.Context, channel, accountID, reason string) {
	logger.Warnf("[ChannelGW WS] 注册拒绝: channel=%s account=%s reason=%s", channel, accountID, reason)
	_ = conn.SetWriteDeadline(time.Now().Add(runtimeWSWriteTimeout(ctx)))
	_ = conn.WriteJSON(&Frame{
		V: CurrentProtocolVersion, Type: FrameRegisterReject,
		Channel: channel, AccountID: accountID, Reason: reason,
	})
	_ = conn.Close()
}

// admitIdentity 复核绑定器返回的权威身份与 register 帧自报值一致，
// 返回连接后续使用的规范 (channel, accountID)；不一致时返回拒绝原因码。
//
// 分工：绑定器负责「凭据 → 账号行」的解析与映射（唯一的 DB 解析点）；
// 本方法负责「帧里说的就是绑定器验过的那个」这条断言。两者都过才放行，
// 任何一处存疑都拒绝——identify_code 是账号级凭据，不能升级成租户级万能凭据。
func (t *WSTransport) admitIdentity(identity *BoundIdentity, frameChannel, frameAccount string) (string, string, string) {
	if identity == nil || identity.TenantID == 0 {
		return "", "", wsReasonIdentityUnavailable
	}
	canonicalChannel := NormalizeChannel(identity.Channel)
	if canonicalChannel == "" {
		return "", "", wsReasonIdentityUnavailable
	}
	if canonicalChannel != frameChannel {
		return "", "", wsReasonIdentityMismatch
	}
	// 规范键必须是内部账号行 ID 的十进制串：绑定器若返回平台标识原文，
	// 连接会「健康但零下发」，宁可拒绝。
	if _, err := strconv.ParseUint(identity.AccountID, 10, 64); err != nil {
		return "", "", wsReasonIdentityUnavailable
	}
	assertedRef := identity.AccountRef
	if assertedRef == "" {
		assertedRef = identity.AccountID
	}
	if assertedRef != frameAccount {
		return "", "", wsReasonIdentityMismatch
	}
	return canonicalChannel, identity.AccountID, ""
}

func (t *WSTransport) validateRegister(f *Frame) (string, string, string) {
	if f == nil || f.Type != FrameRegister {
		return "", "", "first frame must be register"
	}
	channel := f.Channel
	accountID := f.AccountID
	if f.Message != nil {
		channel = firstNonEmpty(channel, f.Message.Channel)
		accountID = firstNonEmpty(accountID, f.Message.AccountID)
	}
	// 别名在准入处一次归一：注册表 / message_hub.platform 只认规范名，否则
	// xhs 这类已登记别名会在握手就被拒，而同一个名字在 HTTP 入口是放行的。
	channel = NormalizeChannel(channel)
	accountID = strings.TrimSpace(accountID)
	if channel == "" || accountID == "" {
		return channel, accountID, "channel and account_id required"
	}
	if !t.registry.Supports(channel, TransportWebSocket) {
		return channel, accountID, "channel not registered for websocket transport"
	}
	return channel, accountID, ""
}

type wsConn struct {
	t         *WSTransport
	conn      *websocket.Conn
	channel   string
	accountID string
	// base 携带本连接的租户归属（register 帧判清后由 TenantBinder 绑定）。
	// 泵里每一次超时与派生 ctx 都从它起步，而不是 context.Background()。
	base context.Context

	sendMu    sync.Mutex
	done      chan struct{}
	closeOnce sync.Once
}

func (c *wsConn) close() {
	c.closeOnce.Do(func() {
		close(c.done)
		_ = c.conn.Close()
	})
}

// baseCtx 取本连接的基准 ctx。
//
// 零值 wsConn（测试里直接构造）没有 base，泵是在 goroutine 里跑的，
// nil ctx 传进 context.WithTimeout 会 panic 并带走整个进程——兜一层 Background。
func (c *wsConn) baseCtx() context.Context {
	if c.base == nil {
		return context.Background()
	}
	return c.base
}

func (c *wsConn) send(f *Frame) bool {
	select {
	case <-c.done:
		return false
	default:
	}
	c.sendMu.Lock()
	defer c.sendMu.Unlock()
	_ = c.conn.SetWriteDeadline(time.Now().Add(runtimeWSWriteTimeout(c.baseCtx())))
	if err := c.conn.WriteJSON(f); err != nil {
		logger.Warnf("[ChannelGW WS] 写帧失败 channel=%s account=%s type=%s: %v",
			c.channel, c.accountID, f.Type, err)
		c.close()
		return false
	}
	return true
}

func (c *wsConn) readPump() {
	defer c.close()
	c.conn.SetReadLimit(wsMaxFrameSize)
	for {
		_ = c.conn.SetReadDeadline(time.Now().Add(runtimeWSReadIdleTimeout(c.baseCtx())))
		var f Frame
		if err := c.conn.ReadJSON(&f); err != nil {
			return
		}
		c.handleFrame(&f)
	}
}

func (c *wsConn) handleFrame(f *Frame) {
	switch f.Type {
	case FramePing:
		c.send(&Frame{V: CurrentProtocolVersion, Type: FramePong, Channel: c.channel, AccountID: c.accountID})
	case FrameAck:
		c.handleAckFrame(f)
	case FrameInbound:
		c.handleInbound(f)
	case FrameHistory:
		c.handleHistory(f)
	default:
	}
}

// wsAckFrameStatus 归一 ack 帧 Status 字段（CH-37b 刀2 起 WS 消费；刀4 R2/R6 三值）。
// 返回 model.BridgeAckStatusDelivered（含空值：legacy 仅-delivered 帧不带 Status 或 Status 空
// =delivered，行为不变）、model.BridgeAckStatusFailed、model.BridgeAckStatusUnknown
// （「已提交但结果不明」真终态：翻转入 unknown，永不自动重发，对账走显式迁移）；
// 其余值返回空串——调用方按协议错误处理（拒翻转 + Warn + FrameAckUnknownStatusCount 打点）。
func wsAckFrameStatus(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", model.BridgeAckStatusDelivered:
		return model.BridgeAckStatusDelivered
	case model.BridgeAckStatusFailed:
		return model.BridgeAckStatusFailed
	case model.BridgeAckStatusUnknown:
		return model.BridgeAckStatusUnknown
	default:
		return ""
	}
}

func (c *wsConn) handleAckFrame(f *Frame) {
	if len(f.MsgIDs) == 0 {
		return
	}
	status := wsAckFrameStatus(f.Status)
	if status == "" {
		// 协议错误：未知 Status 一律不翻转任何行（宁可不 ack 重发，不可错标终态）。
		FrameAckUnknownStatusCount.Add(1)
		// 刀5：同步暴露到 bridge metrics（双写同源，见 FrameAckUnknownStatusCount 注释）。
		metrics.GetBridge().FrameAckUnknownStatus.WithLabel(c.channel).Inc()
		logger.Warnf("[ChannelGW WS] ack 帧 Status 非法（协议错误，已拒翻转）: channel=%s account=%s status=%q msg_ids=%d",
			c.channel, c.accountID, f.Status, len(f.MsgIDs))
		return
	}
	ctx, cancel := context.WithTimeout(c.baseCtx(), runtimeWSPipelineTimeout(c.baseCtx()))
	defer cancel()
	// CH-37b 刀4（R2/R6）：failed 与 unknown 共用详细 ack 路径，但语义分叉——
	// failed=平台明确拒绝（可安全重试语义由既有 failed 链路处理）；unknown=「已提交但
	// 结果不明」**真终态**（刀2 时是拒翻转+打点，本刀起真翻转入 unknown 态），
	// 行级落 status='unknown'+push_error='ack_unknown'，此后不进任何认领/回收/重推路径，
	// 出路只有显式对账（service.ReconcileUnknownOutbound）。
	if status == model.BridgeAckStatusFailed || status == model.BridgeAckStatusUnknown {
		res, err := c.t.pipeline.AckOutboundDetailed(ctx, c.channel, c.accountID, f.MsgIDs, "", status, nil, nil)
		if err != nil {
			logger.Warnf("[ChannelGW WS] ack %s 回写失败 channel=%s account=%s: %v", status, c.channel, c.accountID, err)
			return
		}
		if res != nil {
			logger.Infof("[ChannelGW WS] 出站已确认 %s: channel=%s account=%s failed=%d unknown=%d duplicate=%d not_found=%d",
				status, c.channel, c.accountID, res.FailedItemsCount, res.UnknownItemsCount, res.DuplicateCount, res.NotFoundCount)
		}
		return
	}
	// legacy 仅-delivered 路径：原样保留（Status 空/显式 delivered 共用）。
	acked, err := c.t.pipeline.AckOutbound(ctx, c.channel, c.accountID, f.MsgIDs)
	if err != nil {
		logger.Warnf("[ChannelGW WS] ack 回写失败 channel=%s account=%s: %v", c.channel, c.accountID, err)
		return
	}
	logger.Infof("[ChannelGW WS] 出站已确认 delivered: channel=%s account=%s acked=%d", c.channel, c.accountID, acked)
}

// collectFrameMessages 合并帧内单条与批量消息，并做连接身份一致性校验与批次上限。
//
// 返回值：
//   - kept：归属与连接身份一致（或为空、由连接身份回填）的消息；nil 条目原样保留，
//     由调用方跳过（与改造前一致）；
//   - rejected：归属与连接身份冲突的消息对应的逐条拒绝结果（不落库、不触发 AI）；
//   - truncated：超出 limit 被截断的消息条数，0 表示未截断。
//
// limit<=0 表示不限制（仅供直接调用的单测使用）。
func collectFrameMessages(f *Frame, channel, accountID string, limit int) (kept []*IngestMessage, rejected []*IngestResult, truncated int) {
	if f == nil {
		return nil, nil, 0
	}
	msgs := make([]*IngestMessage, 0, len(f.Messages)+1)
	if f.Message != nil {
		msgs = append(msgs, f.Message)
	}
	msgs = append(msgs, f.Messages...)
	if limit > 0 && len(msgs) > limit {
		truncated = len(msgs) - limit
		msgs = msgs[:limit]
	}
	kept = make([]*IngestMessage, 0, len(msgs))
	for _, m := range msgs {
		if m == nil {
			kept = append(kept, nil)
			continue
		}
		// 帧级字段不得覆盖连接身份：以前这里是「为空才回填」，非空值直接生效——
		// 任何持有本账号识别码的连接都能以同租户另一个账号落库并触发 AI。
		if m.Channel != "" && NormalizeChannel(m.Channel) != channel {
			rejected = append(rejected, &IngestResult{EventID: m.EventID, Accepted: false, Reason: wsReasonMessageMismatch})
			continue
		}
		if m.AccountID != "" && strings.TrimSpace(m.AccountID) != accountID {
			rejected = append(rejected, &IngestResult{EventID: m.EventID, Accepted: false, Reason: wsReasonMessageMismatch})
			continue
		}
		m.Channel = channel
		m.AccountID = accountID
		kept = append(kept, m)
	}
	return kept, rejected, truncated
}

func (c *wsConn) handleInbound(f *Frame) {
	ctx, cancel := context.WithTimeout(c.baseCtx(), runtimeWSPipelineTimeout(c.baseCtx()))
	defer cancel()

	maxMessages := runtimeWSIngestMaxMessages(ctx)
	msgs, results, truncated := collectFrameMessages(f, c.channel, c.accountID, maxMessages)
	if truncated > 0 {
		WSIngestTruncatedMessages.Add(int64(truncated))
		logger.Warnf("[ChannelGW WS] 上行批次超过上限，已截断: channel=%s account=%s truncated=%d limit=%d",
			c.channel, c.accountID, truncated, maxMessages)
		// 截断必须让客户端看见：多出来的消息不会落库，客户端需要靠巡检补齐。
		results = append(results, &IngestResult{
			Accepted: false,
			Reason:   "batch truncated: " + strconv.Itoa(truncated) + " messages over limit " + strconv.Itoa(maxMessages),
		})
	}
	if len(msgs) == 0 && len(results) == 0 {
		return
	}

	events := make([]*model.MessageEvent, 0, len(msgs))
	for _, m := range msgs {
		if m == nil {
			continue
		}
		for _, it := range m.History {
			if it == nil {
				continue
			}
			if m.EventID != "" && it.EventID == m.EventID {
				continue
			}
			dir := it.Direction
			if dir == "" {
				dir = "inbound"
			}
			if (m.SenderType == "self" || m.SenderType == "agent") && dir != "outbound" {
				dir = "outbound"
			}
			if err := c.t.pipeline.PersistHistory(ctx, HistoryToEvent(m, it), dir); err != nil {
				logger.Warnf("[ChannelGW WS] history 落库失败 event_id=%s conv=%s: %v",
					it.EventID, m.ConversationID, err)
			}
		}
		events = append(events, m.ToEvent(string(TransportWebSocket)))
	}

	if len(events) > 0 {
		batchResult, err := c.t.pipeline.IngestBatch(ctx, events)
		if err != nil {
			logger.Warnf("[ChannelGW WS] IngestBatch 失败 channel=%s account=%s: %v", c.channel, c.accountID, err)
			for _, ev := range events {
				results = append(results, &IngestResult{EventID: ev.EventID, Accepted: false, Reason: err.Error()})
			}
		} else if batchResult != nil {
			for i, ev := range events {
				r := &IngestResult{EventID: ev.EventID}
				if i < len(batchResult.PerEvent) && batchResult.PerEvent[i] != nil {
					pr := batchResult.PerEvent[i]
					r.Accepted = pr.Accepted
					r.AIHandled = pr.QueuedForAI
					r.Reason = pr.Reason
					r.Duplicate = IsDuplicateReason(pr.Reason)
				}
				results = append(results, r)
			}
		}
	}
	c.send(&Frame{
		V: CurrentProtocolVersion, Type: FrameAck,
		Channel: c.channel, AccountID: c.accountID,
		TraceID: f.TraceID, Results: results,
	})
}

func (c *wsConn) handleHistory(f *Frame) {
	ctx, cancel := context.WithTimeout(c.baseCtx(), runtimeWSPipelineTimeout(c.baseCtx()))
	defer cancel()
	maxMessages := runtimeWSIngestMaxMessages(ctx)
	msgs, rejected, truncated := collectFrameMessages(f, c.channel, c.accountID, maxMessages)
	if truncated > 0 {
		WSIngestTruncatedMessages.Add(int64(truncated))
		logger.Warnf("[ChannelGW WS] history 帧超过上限，已截断: channel=%s account=%s truncated=%d limit=%d",
			c.channel, c.accountID, truncated, maxMessages)
	}
	for _, r := range rejected {
		logger.Warnf("[ChannelGW WS] history 帧身份不一致，已丢弃: channel=%s account=%s event_id=%s",
			c.channel, c.accountID, r.EventID)
	}
	if len(msgs) == 0 {
		return
	}
	for _, m := range msgs {
		if m == nil {
			continue
		}
		dir := m.Direction
		if dir == "" {
			dir = "inbound"
		}
		if err := c.t.pipeline.PersistHistory(ctx, m.ToEvent(string(TransportWebSocket)), dir); err != nil {
			logger.Warnf("[ChannelGW WS] history 帧落库失败 event_id=%s conv=%s: %v",
				m.EventID, m.ConversationID, err)
		}
	}
}

func (c *wsConn) pushPump() {
	ticker := time.NewTicker(c.t.pushInterval)
	defer ticker.Stop()
	for {
		select {
		case <-c.done:
			return
		case <-ticker.C:
			c.pushOnce()
		}
	}
}

// int64Value 把可空序号列摊平成协议字段；0 表示旧行没有序号。
func int64Value(v *int64) int64 {
	if v == nil {
		return 0
	}
	return *v
}

func (c *wsConn) pushOnce() {
	ctx, cancel := context.WithTimeout(c.baseCtx(), runtimeWSPipelineTimeout(c.baseCtx()))
	hubs, err := c.t.pipeline.ClaimOutbound(ctx, c.channel, c.accountID, c.t.pushBatch)
	cancel()
	if err != nil {
		logger.Warnf("[ChannelGW WS] 认领下发队列失败 channel=%s account=%s: %v", c.channel, c.accountID, err)
		return
	}
	if len(hubs) == 0 {
		return
	}
	tracing.RecordDownlinkFetchBatch(c.baseCtx(), c.channel, c.accountID, hubs)
	for _, hub := range hubs {
		f := &Frame{
			V: CurrentProtocolVersion, Type: FrameOutboundReply,
			Channel: c.channel, AccountID: c.accountID,
			MsgID: hub.MsgID,
			Reply: &OutboundReply{
				Channel:        c.channel,
				AccountID:      c.accountID,
				ConversationID: hub.ConversationID,
				Content:        hub.Content,
				MsgType:        hub.MsgType,
				MediaURL:       hub.MediaURL,
				// 自然顺序锚点：客户端据此把回复挂回触发它的入站消息，并按序号核对回复顺序。
				ReplyToEventID: hub.ReplyToEventID,
				ReplyToSeq:     int64Value(hub.ReplyToSeq),
				// CH-37b 刀2：认领租约透出（既有列），供客户端回 ack 时原样带回做栅栏断言。
				ClaimedAt:    hub.ClaimedAt,
				PushAttempts: hub.PushAttempts,
			},
		}
		if !c.send(f) {
			return
		}
	}
}
