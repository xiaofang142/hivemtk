package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/channelgw"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelbus"
	"hivemtk-user/internal/pkg/metrics"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/tracing"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// HTTP 端点参数（DB 驱动，以下为 fallback 默认值）
// 实际运行时通过 service.GlobalConfigParam() 按 group=bridge 读取 DB 参数：
//
//	bridge.ingest_max_body_bytes → HTTPIngestMaxBodySize (fallback)
//	bridge.ingest_max_messages → HTTPIngestMaxMessages (fallback)
//
// 长轮询超时两个旋钮（bridge.polling_max_timeout / polling_default_timeout）
// 已下架，对应的 HTTPPollingMaxTimeout / HTTPPollingDefaultTimeout
// 常量同时删除。删除理由不是「顺手清理」，而是那两个常量全树只有 defaults_test.go
// 引用——它们的存在本身就在证明「有个旋钮改了不生效」。留着一个改了不生效的旋钮
// 比没有旋钮更糟：运营改完排查半天，问题却在代码里。
//
// 真要长轮询时：把新的兜底常量登记回 config_params（bridge.polling_max_timeout），
// 并给等待加 ctx.Done() 退出。
const (
	HTTPIngestMaxBodySize = 4 << 20
	HTTPIngestMaxMessages = 200
)

func runtimeIngestMaxMessages(ctx context.Context) int {
	n := service.GlobalConfigParam().GetInt(ctx, "bridge", "ingest_max_messages", HTTPIngestMaxMessages)
	if n <= 0 {
		// 0/负数会让 req.Messages[:n] panic 或把整批消息静默丢光；坏配置一律回落默认上限。
		return HTTPIngestMaxMessages
	}
	return n
}
func runtimeMaxAckMsgIDs(ctx context.Context) int {
	return service.GlobalConfigParam().GetInt(ctx, "bridge", "max_ack_msg_ids", 500)
}

type HTTPIngestRequest = channelgw.IngestRequest

// HTTPIngestMessage 单条消息（别名 channelgw.IngestMessage）。
//
// SenderType 仅供前端参考；服务端在入库环节按“内容是否命中本会话平台下发(outbound)”
// 权威重判自/他（见 InboxIngressService.isPlatformOutboundEcho），不再信任此字段。
// 故：命中 outbound → 视为平台自己的回显(SELF)跳过；否则一律按用户消息(CUSTOMER)处理。
type HTTPIngestMessage = channelgw.IngestMessage

// HTTPIngestResponse 上报响应（别名 channelgw.IngestResponse）。
type HTTPIngestResponse = channelgw.IngestResponse

// HTTPIngestResult 单条消息处理结果（别名 channelgw.IngestResult）。
type HTTPIngestResult = channelgw.IngestResult

// HTTPIngestPending 等待中的长轮询请求（用于将来"扩展发来多轮等 AI 一起返回"扩展）
//
// 当前实现：单条消息的 AI 回复即时在请求内完成；本结构为预留，便于将来"批量合并推理"
// （同会话多条消息 → 合并为单次 AI 调用 → 统一返回）。当前不写、不读，保留接口稳定。
type HTTPIngestPending struct {
}

type BridgeIngestHandler struct {
	ingress     *service.InboxIngressService
	mockHandle  func(ctx context.Context, ev *model.MessageEvent) (*service.InboxIngressResult, error)
	mockPersist func(ctx context.Context, ev *model.MessageEvent, direction string) error
	leadMiner   func(ctx context.Context, ev *model.MessageEvent)
	// ackDisposition 把真实 outbox ACK 推进逐入站消息处置台账；nil 时跳过，
	// 不改变既有 ACK 行为（未装配的部署不会凭空把 processing 标成 replied）。
	ackDisposition service.OutboxAckDisposition
}

// NewBridgeIngestHandler 构造 HTTP ingest 处理器
func NewBridgeIngestHandler(ingress *service.InboxIngressService) *BridgeIngestHandler {
	return &BridgeIngestHandler{ingress: ingress}
}

// SetOutboxAckDisposition 注入「真实 ACK → 逐入站消息处置」推进器（由 router 装配一次）。
// nil 视为不注入；未注入时 ACK 端点保持原有行为，不会推进 replied。
func (h *BridgeIngestHandler) SetOutboxAckDisposition(d service.OutboxAckDisposition) {
	h.ackDisposition = d
}

// SetLeadMiner 设置线索挖掘回调（Douyin/TikTok 等群聊渠道用）
func (h *BridgeIngestHandler) SetLeadMiner(fn func(ctx context.Context, ev *model.MessageEvent)) {
	h.leadMiner = fn
}

// OutboxQuerier 由 repository.MessageHubRepository 实现的最小接口
//
// 解耦原因：bridge 包不能直接 import repository（避免与 service 形成循环依赖），
// 故在 bridge 内定义最小化接口，由 repository.MessageHubRepository 隐式实现。
type OutboxQuerier interface {
	FetchOutboundSince(ctx context.Context, channel, accountID string, sinceID uint64, limit int) ([]model.MessageHub, error)
}

// NewBridgeIngestHandlerWithMock 构造带 mock 的 HTTP ingest 处理器（仅测试用）
//
// mockHandle / mockPersist 任一为 nil 时，对应路径回退到真实 ingress（若 ingress 也 nil 则 panic）。
// 用于本地跑通 HTTP 长轮询 e2e，无需 DB/Redis/AI 引擎。
func NewBridgeIngestHandlerWithMock(
	mockHandle func(ctx context.Context, ev *model.MessageEvent) (*service.InboxIngressResult, error),
	mockPersist func(ctx context.Context, ev *model.MessageEvent, direction string) error,
) *BridgeIngestHandler {
	return &BridgeIngestHandler{mockHandle: mockHandle, mockPersist: mockPersist}
}

func (h *BridgeIngestHandler) callPersistHistory(ctx context.Context, ev *model.MessageEvent, direction string) error {
	if h.mockPersist != nil {
		return h.mockPersist(ctx, ev, direction)
	}
	return h.ingress.PersistBridgeHistory(ctx, ev, direction)
}

func (h *BridgeIngestHandler) GetBridgeOutbox(c *gin.Context) {
	channel := NormalizeBridgeChannel(c.Query("channel"))
	accountID := c.Query("account_id")
	start := time.Now()
	bm := metrics.GetBridge()
	bridgeOutboxError := func(errCode string) {
		bm.IngestErrors.WithLabel(channel, errCode).Inc()
	}
	identifyCode := bridgeIdentifyHintFromRequest(c.Request)
	if (channel == "" || accountID == "") && identifyCode == "" {
		if channel == "" {
			bridgeOutboxError("channel_required")
			c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "channel required"})
			return
		}
		bridgeOutboxError("account_id_required")
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "account_id required (or provide X-Channel-Identify-Code)"})
		return
	}
	if channel != "" && !IsBridgeChannel(channel) {
		bridgeOutboxError("unsupported_channel")
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "unsupported bridge channel"})
		return
	}
	// F-S056-02：出站认领必须用识别码证明的账号行，不能拿客户端自报的 (channel, account)
	// 直接当队列键——否则持有任一账号识别码就能读走同租户另一个账号的待发正文。
	canonicalChannel, canonicalAccount, terr := BindBridgeRequestIdentity(c, channel, accountID)
	if terr != nil {
		bridgeOutboxError("identity_mismatch")
		writeBridgeTenantError(c, terr)
		return
	}
	channel, accountID = canonicalChannel, canonicalAccount
	// off 模式身份解析不写回租户（保持入站/WS 既有语义），但出站认领必须带租户。
	ctx := bindBridgeOutboundTenant(c.Request.Context())
	c.Request = c.Request.WithContext(ctx)
	if accountID == "" {
		bridgeOutboxError("account_id_required")
		c.JSON(http.StatusBadRequest, gin.H{
			"status":  "error",
			"message": "account_id required (extension must capture account from DOM before polling outbox)",
		})
		return
	}
	if channel == "" {
		bridgeOutboxError("channel_required")
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "channel required"})
		return
	}
	// 轮询即“账号仍在同步”的证据，先刷新在线位再取消息：
	// outbox 为空与有待投在这里语义相同，都表示客户端存活。
	touchBridgeAccountOnline(ctx, channel, accountID)
	logger.Ctx(ctx).Info().
		Str("module", "bridge").
		Str("event", "http_outbox_request").
		Str("full_url", c.Request.URL.String()).
		Str("method", c.Request.Method).
		Str("path", c.Request.URL.Path).
		Str("raw_query", c.Request.URL.RawQuery).
		Str("channel", channel).
		Str("account_id", accountID).
		Str("remote_addr", c.Request.RemoteAddr).
		Interface("parsed_query", describeUpstreamQuery(c.Request.URL.Query())).
		Msg("[Bridge HTTP] 收到 outbox 请求（完整 URL + 全部参数）")

	limit := 50
	if q := c.Query("limit"); q != "" {
		if n, err := strconv.Atoi(q); err == nil && n > 0 {
			limit = n
		}
	}
	if limit > 200 {
		limit = 200
	}
	claimStarted := time.Now()
	hubs, err := h.ingress.ClaimPendingOutbound(ctx, channel, accountID, limit)
	claimCompleted := time.Now()
	if err != nil {
		var denied interface{ CapabilityReasonCode() string }
		switch {
		case len(hubs) > 0:
			logger.Ctx(ctx).Warn().Err(err).Int("claimed_count", len(hubs)).Msg("[Bridge] later outbox page failed, returning committed claims")
		case errors.As(err, &denied):
			c.JSON(http.StatusForbidden, gin.H{"status": "blocked", "reason_code": denied.CapabilityReasonCode(), "message": "outbound delivery blocked"})
			return
		default:
			logger.Ctx(ctx).Error().Err(err).Str("module", "bridge").Str("channel", channel).Msg("[Bridge] ListPendingOutbound failed")
			c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": "query outbox failed"})
			return
		}
	}
	tracing.RecordDownlinkClaimBatch(ctx, channel, accountID, hubs, &claimStarted, &claimCompleted)
	logger.Ctx(ctx).Info().
		Str("module", "bridge").
		Str("event", "http_outbox_response").
		Str("full_url", c.Request.URL.String()).
		Str("channel", channel).
		Str("account_id", accountID).
		Int("limit", limit).
		Int("messages_count", len(hubs)).
		Interface("messages", _bridgeOutboxHubsForLog(hubs)).
		Msg("[Bridge HTTP] outbox 响应（完整待发消息列表，含 content）")
	bm.OutboxFetched.WithLabel(channel, accountID).Add(uint64(len(hubs)))
	bm.OutboxDuration.WithLabel(channel).Observe(float64(time.Since(start).Milliseconds()))
	writeOutboxJSON(c, hubs)
}

type BridgeOutboxAckResponse struct {
	Status           string `json:"status"`
	AffectedCount    int    `json:"affected_count"`
	AckedItemsCount  int    `json:"acked_items_count"`
	FailedItemsCount int    `json:"failed_items_count"`
	// UnknownItemsCount CH-37b 刀4（R2/R6）：翻转为 unknown 终态（结果不明）的行数，
	// additive 字段——旧客户端忽略未知 JSON 键不受影响。
	UnknownItemsCount int                       `json:"unknown_items_count"`
	DuplicateCount    int                       `json:"duplicate_count"`
	NotFoundCount     int                       `json:"not_found_count"`
	NotInScopeCount   int                       `json:"not_in_scope_count"`
	Items             []service.AckOutboundItem `json:"items"`
}

// @Summary      欠交付
// @Tags      bridge-ingest-handler
// @Router    /api/channelbus/outbox/ack [post]
func (h *BridgeIngestHandler) AckBridgeOutbox(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	// ack 入口必须与 ingest/outbox 一样归一渠道：`message_hub.platform` 只存规范名，
	// 别名会导致 ack 取不到行，消息被反复重投直至 failed。
	channel := NormalizeBridgeChannel(c.Query("channel"))
	accountID := c.Query("account_id")
	start := time.Now()
	bm := metrics.GetBridge()
	// 参数缺失先回 400：无识别码时 BindBridgeRequestIdentity 会以 404
	// tenant_unresolved 拒绝，把“漏传 channel/account_id”误报成“账号不存在”。
	if (channel == "" || accountID == "") && bridgeIdentifyHintFromRequest(c.Request) == "" {
		if channel == "" {
			bm.IngestErrors.WithLabel(channel, "channel_required").Inc()
			c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "channel required"})
			return
		}
		bm.IngestErrors.WithLabel(channel, "account_id_required").Inc()
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "account_id required (or provide X-Channel-Identify-Code)"})
		return
	}
	// F-S056-02：ack 必须落在识别码证明的账号行上。否则持有任一识别码就能把同租户
	// 另一个账号的行标成 delivered（停止重发 = 客户永远收不到那条消息）。
	canonicalChannel, canonicalAccount, terr := BindBridgeRequestIdentity(c, channel, accountID)
	if terr != nil {
		bm.IngestErrors.WithLabel(channel, "identity_mismatch").Inc()
		writeBridgeTenantError(c, terr)
		return
	}
	channel, accountID = canonicalChannel, canonicalAccount
	if accountID == "" {
		bm.IngestErrors.WithLabel(channel, "account_id_required").Inc()
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "account_id required (or provide X-Channel-Identify-Code)"})
		return
	}
	if channel == "" {
		bm.IngestErrors.WithLabel(channel, "channel_required").Inc()
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "channel required"})
		return
	}
	// 与 outbox 对齐：off 模式出站 ack 也必须带默认租户，否则旧批量路径能写、
	// 能力校验路径 403，前端看到的状态会分裂。
	c.Request = c.Request.WithContext(bindBridgeOutboundTenant(c.Request.Context()))
	var req BridgeOutboxAckRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "invalid body"})
		return
	}

	if len(req.Items) > 0 {
		for _, it := range req.Items {
			if it.MsgID == "" || it.ConversationID == "" {
				c.JSON(http.StatusBadRequest, gin.H{
					"status":  "error",
					"message": "conversation_id required (v2 items[] must carry msg_id + conversation_id)",
				})
				return
			}
			// v2 的 status 是逐项给的，下面 v1 那道校验拦不住它：未知状态会一路走到 service 报错，
			// 这里回 500。而 v2 是按 (conversation_id, status) 分组后遍历 map 逐组落库的，
			// 遍历序随机 ⇒ 同一个请求有时好项已落库、有时一格没落（实测 20 次 15 中 5 空），
			// 客户端只看到 500 无从判断该重试还是该改参数。没落库的那些行留在"欠交付"集合里，
			// 30s 认领租约到期后被重新下发，最多 20 次。所以这里在任何写之前先把整批的
			// status 验完：要么全收，要么一格不动并报出到底是哪个值不认。
			st := it.Status
			if st == "" {
				st = model.BridgeAckStatusDelivered
			}
			// CH-37b 刀4（R2/R6）：校验扩为三值（delivered/failed/unknown）。unknown=
			// 「已提交但结果不明」真终态（永不自动重发，对账走显式迁移），与其余值同样
			// 在任何写之前整批验完，维持「要么全收，要么一格不动」的批语义。
			if !model.IsBridgeAckTerminalStatus(st) {
				c.JSON(http.StatusBadRequest, gin.H{
					"status":  "error",
					"message": fmt.Sprintf("invalid status: %q (must be delivered, failed or unknown)", it.Status),
				})
				return
			}
		}
	}

	maxAckMsgIDs := runtimeMaxAckMsgIDs(c.Request.Context())
	if len(req.MsgIDs) > maxAckMsgIDs || len(req.Items) > maxAckMsgIDs {
		c.JSON(http.StatusBadRequest, gin.H{
			"status":  "error",
			"message": fmt.Sprintf("too many msg_ids (max %d per request)", maxAckMsgIDs),
		})
		return
	}
	// G-06：v3 claim 栅栏在任何写之前解析；非法 claimed_at 整批 400。
	claimFence, fenceErr := buildAckClaimFence(&req)
	if fenceErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": fenceErr.Error()})
		return
	}
	ctx := c.Request.Context()
	logger.Ctx(ctx).Info().
		Str("module", "bridge").
		Str("event", "http_outbox_ack_request").
		Str("full_url", c.Request.URL.String()).
		Str("method", c.Request.Method).
		Str("path", c.Request.URL.Path).
		Str("raw_query", c.Request.URL.RawQuery).
		Str("channel", channel).
		Str("account_id", accountID).
		Str("remote_addr", c.Request.RemoteAddr).
		Interface("parsed_query", describeUpstreamQuery(c.Request.URL.Query())).
		Str("body_status", req.Status).
		Int("body_msg_ids_count", len(req.MsgIDs)).
		Interface("body_msg_ids", req.MsgIDs).
		Msg("[Bridge HTTP] 收到 outbox ack 请求（完整 URL + 全部参数 + 完整 msg_ids 列表）")

	terminalStatus := req.Status
	if terminalStatus == "" {
		terminalStatus = model.BridgeAckStatusDelivered
	}

	// CH-37b 刀4（R2/R6）：v1 body status 同步扩为三值（delivered/failed/unknown）。
	// unknown 走下方同一 AckOutboundDeliveredDetailed 路径，行级落 unknown 终态。
	if !model.IsBridgeAckTerminalStatus(terminalStatus) {
		c.JSON(http.StatusBadRequest, gin.H{
			"status":  "error",
			"message": fmt.Sprintf("invalid status: %q (must be delivered, failed or unknown)", terminalStatus),
		})
		return
	}

	var ackResult *service.AckOutboundResult
	if len(req.Items) > 0 {
		type groupKey struct {
			conv   string
			status string
		}
		groups := make(map[groupKey][]service.BridgeOutboundAckInput)
		for _, it := range req.Items {
			st := it.Status
			if st == "" {
				st = model.BridgeAckStatusDelivered
			}
			k := groupKey{conv: it.ConversationID, status: st}
			groups[k] = append(groups[k], service.BridgeOutboundAckInput{
				MsgID: it.MsgID, ConversationID: it.ConversationID, Status: it.Status, Error: it.Error,
			})
		}
		merged := &service.AckOutboundResult{Items: make([]service.AckOutboundItem, 0)}
		for k, inputs := range groups {
			ids := make([]string, 0, len(inputs))
			perItem := make(map[string]service.BridgeOutboundAckInput, len(inputs))
			for _, in := range inputs {
				ids = append(ids, in.MsgID)
				perItem[in.MsgID] = in
			}
			var part *service.AckOutboundResult
			var err error
			if len(claimFence) > 0 {
				part, err = h.ingress.AckOutboundDeliveredDetailedFenced(ctx, channel, accountID, ids, k.conv, k.status, perItem, claimFence)
			} else {
				part, err = h.ingress.AckOutboundDeliveredDetailed(ctx, channel, accountID, ids, k.conv, k.status, perItem)
			}
			if err != nil {
				logger.Ctx(ctx).Error().Err(err).Str("module", "bridge").Str("channel", channel).Msg("[Bridge] AckOutboundDeliveredDetailed(v2) failed")
				c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": "ack failed"})
				return
			}
			merged.AffectedCount += part.AffectedCount
			merged.AckedItemsCount += part.AckedItemsCount
			merged.FailedItemsCount += part.FailedItemsCount
			merged.UnknownItemsCount += part.UnknownItemsCount
			merged.DuplicateCount += part.DuplicateCount
			merged.NotFoundCount += part.NotFoundCount
			merged.NotInScopeCount += part.NotInScopeCount
			merged.Items = append(merged.Items, part.Items...)
		}
		ackResult = merged
	} else {
		var err error
		if len(claimFence) > 0 {
			ackResult, err = h.ingress.AckOutboundDeliveredDetailedFenced(ctx, channel, accountID, req.MsgIDs, "", terminalStatus, nil, claimFence)
		} else {
			ackResult, err = h.ingress.AckOutboundDeliveredDetailed(ctx, channel, accountID, req.MsgIDs, "", terminalStatus, nil)
		}
		if err != nil {
			logger.Ctx(ctx).Error().Err(err).Str("module", "bridge").Str("channel", channel).Msg("[Bridge] AckOutboundDeliveredDetailed failed")
			c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": "ack failed"})
			return
		}
	}
	logger.Ctx(ctx).Info().
		Str("module", "bridge").
		Str("event", "http_outbox_ack_response").
		Str("full_url", c.Request.URL.String()).
		Str("channel", channel).
		Str("account_id", accountID).
		Int("affected_count", ackResult.AffectedCount).
		Int("acked_items_count", ackResult.AckedItemsCount).
		Int("duplicate_count", ackResult.DuplicateCount).
		Int("not_found_count", ackResult.NotFoundCount).
		Int("request_msg_ids_count", len(req.MsgIDs)).
		Interface("request_msg_ids", req.MsgIDs).
		Interface("ack_items", ackResult.Items).
		Msg("[Bridge HTTP] outbox ack 响应（行级 affected + msg_id 级 acked + 详细 ack 结果）")
	for _, item := range ackResult.Items {
		if item.Status == "" {
			continue
		}
		bm.OutboxAcked.WithLabel(channel, item.Status).Inc()
	}
	// 真实 delivered ACK 才推进逐入站消息处置台账；推进失败只记日志，
	// 已确认的 outbox ACK 回执不受影响（两者是不同维度的事实）。
	h.applyAckDispositions(ctx, channel, accountID, &req, ackResult)
	bm.AckDuration.WithLabel(channel).Observe(float64(time.Since(start).Milliseconds()))
	c.JSON(http.StatusOK, BridgeOutboxAckResponse{
		Status:            "ok",
		AffectedCount:     ackResult.AffectedCount,
		AckedItemsCount:   ackResult.AckedItemsCount,
		FailedItemsCount:  ackResult.FailedItemsCount,
		UnknownItemsCount: ackResult.UnknownItemsCount,
		DuplicateCount:    ackResult.DuplicateCount,
		NotFoundCount:     ackResult.NotFoundCount,
		NotInScopeCount:   ackResult.NotInScopeCount,
		Items:             ackResult.Items,
	})
}

// applyAckDispositions 把请求里的真实 delivered ACK 交给处置推进器。
// 只转交 (msg_id, conversation_id, status) 这类定位元数据，不转交正文；
// 日志只记 ID/计数与 scope，不落消息内容（无原始 PII）。
func (h *BridgeIngestHandler) applyAckDispositions(
	ctx context.Context,
	channel, accountID string,
	req *BridgeOutboxAckRequest,
	ack *service.AckOutboundResult,
) {
	if h == nil || h.ackDisposition == nil || req == nil || ack == nil {
		return
	}
	inputs := make([]service.OutboxAckDispositionInput, 0, len(req.Items)+len(req.MsgIDs))
	// 只推进真正翻转为 acked 的行：fenced ack 的 duplicate（行已被回收/重领）不得把
	// 处置台账推到 replied，否则出现「台账已回复、hub 仍 pending」并被再次下发。
	// ack.Items 为空表示调用方未提供逐项结果（旧/测试路径），沿用原语义不筛选。
	acked := make(map[string]bool, len(ack.Items))
	for _, it := range ack.Items {
		if it.Status == model.BridgeAckStatusAcked {
			acked[it.MsgID] = true
		}
	}
	// 注意：不能用 len(acked)==0 判断「无逐项结果」——全部 item 都是 duplicate 时
	// 该 map 同样为空，会把整批放行。是否有逐项结果只看 ack.Items 本身。
	filterByAck := len(ack.Items) > 0
	ackedOnly := func(id string) bool { return !filterByAck || acked[id] }
	if len(req.Items) > 0 {
		for _, it := range req.Items {
			st := it.Status
			if st == "" {
				st = model.BridgeAckStatusDelivered
			}
			if st != model.BridgeAckStatusDelivered || !ackedOnly(it.MsgID) {
				continue
			}
			inputs = append(inputs, service.OutboxAckDispositionInput{
				MsgID: it.MsgID, ConversationID: it.ConversationID, Status: st,
			})
		}
	} else {
		st := req.Status
		if st == "" {
			st = model.BridgeAckStatusDelivered
		}
		if st == model.BridgeAckStatusDelivered {
			for _, id := range req.MsgIDs {
				if !ackedOnly(id) {
					continue
				}
				inputs = append(inputs, service.OutboxAckDispositionInput{MsgID: id, Status: st})
			}
		}
	}
	if len(inputs) == 0 {
		return
	}
	applied, err := h.ackDisposition.Apply(ctx, channel, accountID, inputs)
	if err != nil {
		logger.Ctx(ctx).Warn().Err(err).Str("module", "bridge").
			Str("channel", channel).Str("account_id", accountID).
			Int("applied", applied).Int("acked_inputs", len(inputs)).
			Msg("[Bridge] ACK 推进逐消息处置失败；不影响已确认的 outbox ACK 结果")
		return
	}
	if applied > 0 {
		logger.Ctx(ctx).Info().Str("module", "bridge").
			Str("channel", channel).Str("account_id", accountID).
			Int("applied", applied).Int("acked_inputs", len(inputs)).
			Msg("[Bridge] 真实 ACK 已推进逐入站消息处置到 replied")
	}
}

// fillMissingIngestEventIDs 给缺 event_id 的上行消息补一个稳定幂等键。
//
// 旧链路对空 event_id 在 service 层生成随机 UUID ⇒ 客户端重发同一批消息永远被当成
// 新消息（AI 重复回复、message_hub 重复行）。这里按内容哈希生成稳定 ID：
//   - 同一批内相同内容按出现次数加 #n 后缀（与 service 的 mh:<hash>#<n> 约定一致），
//     不会把"客户连发两条 OK"折叠成一条；
//   - 客户端重发整批时编号顺序不变，ID 不变 ⇒ 服务端 msg_id 幂等命中。
//
// 已有 event_id 的消息一律不动（客户端显式身份优先）。
func fillMissingIngestEventIDs(messages []*HTTPIngestMessage, channel, conversationID string) {
	occurrences := make(map[string]int, len(messages))
	for _, m := range messages {
		if m == nil || strings.TrimSpace(m.EventID) != "" {
			continue
		}
		conv := m.ConversationID
		if conv == "" {
			conv = conversationID
		}
		base := service.ContentHashMsgIDTyped(channel, conv, m.MsgType, m.MediaURL, m.Content)
		n := occurrences[base]
		occurrences[base] = n + 1
		if n == 0 {
			m.EventID = base
		} else {
			m.EventID = base + "#" + strconv.Itoa(n)
		}
	}
}

// applyGatewayEntryMarkers 写入统一入站口的**服务端权威标记**。
//
// 三条路径（gateway 的 report、内部的 ingest 信封、history 落库）共用这一份：
//   - ingress_entry=gateway：未声明 @ 的群消息不得触发 AI（A1 闸门读这个键）；
//   - account_namespace=channel：account_id 是 channel_accounts.id，下游不必再猜；
//   - tenant_id：识别码已证明的租户。
//
// 必须写在 ToEvent/ToEventFull **之后**：那些函数里的 applyIngestExtra 只放行
// ctx.* 与显式白名单，且绝不覆盖已存在的键——把标记塞在转换前的 Extra 里会被丢掉。
// 反过来说，线路侧伪造同名的键也进不来（它是服务端固定键）。
func applyGatewayEntryMarkers(ev *model.MessageEvent) {
	if ev == nil {
		return
	}
	if ev.Extra == nil {
		ev.Extra = map[string]any{}
	}
	ev.Extra["ingress_entry"] = "gateway"
	ev.Extra["account_namespace"] = service.AccountNamespaceChannel
}

var _ = url.Values{}
var _ = bytes.NewBuffer

// =================== 统一渠道网关（路由1：identify_code 唯一凭证） ===================

type UnifiedChannelGatewayRequest struct {
	Action         string `json:"action"` // report|ack|heartbeat
	SchemaVersion  string `json:"schema_version"`
	Channel        string `json:"channel"`
	AccountID      string `json:"account_id"`
	ConversationID string `json:"conversation_id"`
	// Messages 用总线权威结构 channelgw.IngestMessage：它与旧 UnifiedGatewayMessage
	// 字段完全兼容（并多出 history/content_hash/direction/llm_session_id/agent_id/
	// account_name），因此合并后 ingest 的 history 落库、回环去重、会话续接全部可用。
	Messages []*channelgw.IngestMessage `json:"messages"`
	Items    []map[string]any           `json:"items"`
	// InternalOnly 只落库、不进总线（伴生工具回填本地历史用，不产生 AI 回复）。
	InternalOnly bool `json:"internal_only,omitempty"`
}

// UnifiedChannelGatewayResponse 统一入站回执。
//
// 形状与 IngestResponse 对齐（schema_version + acks + 截断信号），
// 因为合并后 gateway 就是唯一入站口，客户端只有这一份回执可读。
type UnifiedChannelGatewayResponse struct {
	SchemaVersion string `json:"schema_version"`
	Status        string `json:"status"`
	// Acks 逐条回执：accepted / duplicate / retry / rejected
	Acks []*channelgw.IngestAck `json:"acks"`
	// 截断信号（additive）：超上限被丢弃的条数与 event_id 列表，供客户端下轮补齐。
	Truncated       int      `json:"truncated,omitempty"`
	DroppedEventIDs []string `json:"dropped_event_ids,omitempty"`
	ServerTime      int64    `json:"server_time"`
}

// HandleGateway 统一渠道入口：identify_code 鉴权（BridgeIngressGuard）+ 租户自证。
// action=report 上报入收件箱；action=ack 确认下发；action=heartbeat 在线心跳。
func (h *BridgeIngestHandler) HandleGateway(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4<<20)
	// F-S056-01：action=ack 会复用 AckBridgeOutbox，而 ShouldBindJSON 是一次性消费
	// body 的。先把 body 读成字节并重新挂回，ack 分支才能再解析一次——否则它读到
	// EOF，msg_ids/items 全丢，所有 gateway ack 恒 400 invalid body。
	rawBody, readErr := io.ReadAll(c.Request.Body)
	if readErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "invalid json body"})
		return
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(rawBody))
	var req UnifiedChannelGatewayRequest
	if err := json.Unmarshal(rawBody, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "invalid json body"})
		return
	}
	// 线路协议身份校验：必须显式携带 canonical 值，不保留 1.0 / 缺省别名。
	// gateway 与 sagex/upload 对同一协议标识执行同一强校验。
	if version := strings.TrimSpace(req.SchemaVersion); version != channelbus.SchemaVersion {
		c.JSON(http.StatusBadRequest, gin.H{
			"schema_version": channelbus.SchemaVersion,
			"status":         "error",
			"message":        "unsupported schema_version",
		})
		return
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action == "" {
		if len(req.Items) > 0 {
			action = "ack"
		} else {
			action = "report"
		}
	}
	switch action {
	case "ack":
		// 复用 bridge outbox ack 语义。body 已在入口读过一次（ShouldBindJSON 不会
		// 回绕），这里必须重新挂回，否则 ack 恒失败（F-S056-01）。
		c.Request.Body = io.NopCloser(bytes.NewReader(rawBody))
		h.AckBridgeOutbox(c)
		return
	case "heartbeat":
		ident, _ := BridgeIdentityFromContext(c)
		channel := NormalizeBridgeChannel(req.Channel)
		accountID := strings.TrimSpace(req.AccountID)
		if ident != nil {
			if channel == "" {
				channel = ident.Channel
			}
			if accountID == "" {
				accountID = ident.AccountID
			}
		}
		if channel != "" && accountID != "" {
			if _, err := bindBridgeTenant(c, channel, accountID); err == nil {
				touchBridgeAccountOnline(c.Request.Context(), channel, accountID)
			}
		}
		c.JSON(http.StatusOK, gin.H{"schema_version": channelbus.SchemaVersion, "status": "ok", "action": "heartbeat"})
		return
	case "report":
		h.handleGatewayReport(c, &req)
		return
	default:
		c.JSON(http.StatusBadRequest, gin.H{"schema_version": channelbus.SchemaVersion, "status": "error", "message": "unsupported action"})
	}
}

// handleGatewayReport 处理 action=report：统一入站口的上报分支。
//
// 这是唯一的上报实现。它覆盖全部入口级能力：
//   - 批次截断 + 截断信号回传（客户端据此下一轮补齐，而不是静默丢消息）
//   - history 逐条落库（历史上下文不是新消息，不能触发 AI）
//   - internal_only 只落库不进总线
//   - 逐条 ack 四态（accepted/duplicate/retry/rejected）
func (h *BridgeIngestHandler) handleGatewayReport(c *gin.Context, req *UnifiedChannelGatewayRequest) {
	channel, accountID, err := gatewayReportIdentity(c, req.Channel, req.AccountID)
	if err != nil {
		writeBridgeTenantError(c, err)
		return
	}
	if _, err := bindBridgeTenant(c, channel, accountID); err != nil {
		writeBridgeTenantError(c, err)
		return
	}
	channel, accountID, err = gatewayReportIdentity(c, channel, accountID)
	if err != nil {
		writeBridgeTenantError(c, err)
		return
	}
	if channel == "" || accountID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"schema_version": channelbus.SchemaVersion, "status": "error", "message": "channel/account_id required (or identify_code)"})
		return
	}
	if h.ingress == nil && h.mockHandle == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"schema_version": channelbus.SchemaVersion, "status": "error", "message": "ingress unavailable"})
		return
	}

	ctx := c.Request.Context()
	tenantID, _ := tenant.FromContext(ctx)
	identityTenantID := tenantID
	identity, _ := BridgeIdentityFromContext(c)

	// 身份已由识别码证明：线路自报的 channel/account_id 只是提示，统一收敛为规范值，
	// 否则落库与出站认领会各用一套键（F-S055-02 的老问题）。
	for _, m := range req.Messages {
		if m == nil {
			continue
		}
		m.Channel = channel
		m.AccountID = accountID
		if m.ConversationID == "" && req.ConversationID != "" {
			m.ConversationID = req.ConversationID
		}
	}

	// 幂等键兜底：客户端没给 event_id 时按内容哈希生成稳定 ID（重试/重连天然幂等）。
	fillMissingIngestEventIDs(req.Messages, channel, req.ConversationID)

	resp := &UnifiedChannelGatewayResponse{
		SchemaVersion: channelbus.SchemaVersion,
		Status:        "ok",
		Acks:          make([]*channelgw.IngestAck, 0, len(req.Messages)),
		ServerTime:    time.Now().UnixMilli(),
	}

	// 批次截断：超上限的消息不落库，但必须回传"哪些没进去"，否则客户消息静默消失。
	maxMessages := runtimeIngestMaxMessages(ctx)
	if len(req.Messages) > maxMessages {
		dropped := req.Messages[maxMessages:]
		resp.Truncated = len(dropped)
		for _, m := range dropped {
			if m != nil && m.EventID != "" {
				resp.DroppedEventIDs = append(resp.DroppedEventIDs, m.EventID)
			}
		}
		if len(resp.DroppedEventIDs) > 200 {
			resp.DroppedEventIDs = resp.DroppedEventIDs[:200]
		}
		logger.Ctx(ctx).Warn().
			Str("module", "bridge").
			Str("event", "gateway_report_truncated").
			Str("channel", channel).
			Str("account_id", accountID).
			Int("messages", len(req.Messages)).
			Int("truncated_to", maxMessages).
			Msg("[Gateway] 消息数超过上限，截断处理（剩余由下轮巡检补齐）")
		req.Messages = req.Messages[:maxMessages]
	}

	for _, m := range req.Messages {
		if m == nil {
			continue
		}
		// history 只落库、不触发 AI：历史上下文不是新消息。
		if len(m.History) > 0 {
			liveEventID := m.EventID
			for _, it := range m.History {
				if it == nil {
					continue
				}
				if liveEventID != "" && it.EventID == liveEventID {
					continue
				}
				histEvent := channelgw.HistoryToEvent(m, it)
				if histEvent == nil {
					continue
				}
				if identityTenantID != 0 {
					histEvent.Extra["tenant_id"] = strconv.FormatUint(uint64(identityTenantID), 10)
				}
				histDir := it.Direction
				if histDir == "" {
					histDir = "inbound"
				}
				if perr := h.callPersistHistory(ctx, histEvent, histDir); perr != nil {
					logger.Ctx(ctx).Warn().Err(perr).Str("module", "bridge").
						Str("event_id", it.EventID).Str("conv_id", m.ConversationID).
						Msg("[Gateway] history 上下文落库失败")
				}
			}
		}

		ev := channelgwMessageToEvent(channel, accountID, tenantID, m)
		if ev == nil {
			continue
		}
		if tenantID != 0 {
			ev.Extra["tenant_id"] = strconv.FormatUint(uint64(tenantID), 10)
		}
		applyGatewaySageXSource(ev, m, identity)

		// internal_only：只落库、不进总线（伴生工具回填本地历史，不产生 AI 回复）。
		if req.InternalOnly {
			if perr := h.callPersistHistory(ctx, ev, "inbound"); perr != nil {
				resp.Acks = append(resp.Acks, &channelgw.IngestAck{EventID: ev.EventID, Status: channelbus.StatusRetry})
			} else {
				resp.Acks = append(resp.Acks, &channelgw.IngestAck{EventID: ev.EventID, Status: channelbus.StatusAccepted})
			}
			continue
		}

		var result *service.InboxIngressResult
		var ierr error
		if h.mockHandle != nil {
			result, ierr = h.mockHandle(ctx, ev)
		} else {
			result, ierr = h.ingress.HandleIngressMessage(ctx, ev)
		}
		resp.Acks = append(resp.Acks, gatewayAckFor(ev.EventID, result, ierr))
	}
	c.JSON(http.StatusOK, resp)
}

// applyGatewaySageXSource 仅在统一入口完成身份绑定后收紧通知消息的 AI 行为。
// 账号所属服务渠道可以证明 SageX 绑定；普通 QQ/个人微信账号的客户端声明
// 只能禁用本条通知的自动回复，不能证明安装、改变身份或授予权限。
func applyGatewaySageXSource(ev *model.MessageEvent, m *channelgw.IngestMessage, identity *BridgeResolvedIdentity) {
	if ev == nil || m == nil || identity == nil || identity.TenantID == 0 || identity.AccountID == "" {
		return
	}
	if ev.Channel != model.ChannelQQ && ev.Channel != model.ChannelPersonalWX {
		return
	}
	if identity.ClientSource != "sagex" && !strings.EqualFold(strings.TrimSpace(m.ClientSource), "sagex") {
		return
	}
	ev.Extra["sagex"] = true
	ev.Extra["ctx.sagex"] = true
	if sourcePackage := strings.TrimSpace(m.SourcePackage); sourcePackage != "" {
		ev.Extra["ctx.source_package"] = sourcePackage
	}
}

// gatewayAckFor 把 ingress 结果映射为逐条 ack。
//
// code 是稳定机器码，客户端按 code 分支而不解析文案（旧 gateway 契约）：
//
//	INGRESS_FAILED         消费方报错，可重试
//	INGRESS_RESULT_MISSING 消费方没给结论
//	INGRESS_NOT_ACCEPTED   消费方明确拒绝（route discard 等）
//
// 重复（IsDuplicateReason）映射 duplicate、其余成功映射 accepted，都不带 code。
func gatewayAckFor(eventID string, result *service.InboxIngressResult, err error) *channelgw.IngestAck {
	switch {
	case err != nil:
		return &channelgw.IngestAck{EventID: eventID, Status: channelbus.StatusRetry, Code: "INGRESS_FAILED"}
	case result == nil:
		return &channelgw.IngestAck{EventID: eventID, Status: channelbus.StatusRetry, Code: "INGRESS_RESULT_MISSING"}
	case channelgw.IsDuplicateReason(result.Reason):
		return &channelgw.IngestAck{EventID: eventID, Status: channelbus.StatusDuplicate}
	case !result.Accepted:
		return &channelgw.IngestAck{EventID: eventID, Status: channelbus.StatusRejected, Code: "INGRESS_NOT_ACCEPTED"}
	default:
		return &channelgw.IngestAck{EventID: eventID, Status: channelbus.StatusAccepted}
	}
}

// gatewayReportIdentity 固定使用已解析身份；渠道提示不决定消费分支。
func gatewayReportIdentity(c *gin.Context, channel, accountID string) (string, string, error) {
	channel = NormalizeBridgeChannel(channel)
	accountID = strings.TrimSpace(accountID)
	ident, ok := BridgeIdentityFromContext(c)
	if !ok {
		return channel, accountID, nil
	}
	resolvedChannel := NormalizeBridgeChannel(ident.Channel)
	resolvedAccount := strings.TrimSpace(ident.AccountID)
	if ident.TenantID == 0 || resolvedChannel == "" || resolvedAccount == "" {
		return "", "", ErrBridgeTenantUnresolved
	}
	if tid, bound := tenant.FromContext(c.Request.Context()); bound && tid != ident.TenantID {
		return "", "", ErrBridgeTenantAmbiguous
	}
	if accountID != "" && accountID != resolvedAccount {
		return "", "", ErrBridgeAccountMismatch
	}
	return resolvedChannel, resolvedAccount, nil
}

// channelgwMessageToEvent 把上行消息转为 model.MessageEvent。
//
// 直接复用 channelgw.IngestMessage.ToEventFull 是刻意的：四链路必须产出同一套字段契约，
// 转换逻辑一旦复制就会漂移（extra 白名单、content_hash 回环去重、history 拷贝、
// occurred_at/timestamp 语义都在那一份实现里）。本函数只补 gateway 入口特有的标记。
func channelgwMessageToEvent(channel, accountID string, tenantID uint, m *channelgw.IngestMessage) *model.MessageEvent {
	ev := m.ToEventFull("http")
	if ev == nil {
		return nil
	}
	if ev.EventID == "" {
		ev.EventID = uuid.NewString()
	}
	if ev.Channel == "" {
		ev.Channel = channel
	}
	if ev.MsgType == "" {
		ev.MsgType = model.MsgTypeText
	}
	if ev.SenderType == "" {
		ev.SenderType = "customer"
	}
	if ev.ReceiverID == "" {
		ev.ReceiverID = accountID
	}
	if ev.Extra == nil {
		ev.Extra = map[string]any{}
	}
	// 身份来自已绑定的渠道/租户，客户端诊断字段不得覆盖。
	ev.Extra["account_id"] = accountID
	ev.Extra["tenant_id"] = strconv.FormatUint(uint64(tenantID), 10)
	applyGatewayEntryMarkers(ev)
	return ev
}

type BridgeOutboxAckRequest struct {
	V      int                   `json:"v,omitempty"`
	MsgIDs []string              `json:"msg_ids"`
	Status string                `json:"status"`
	Items  []BridgeOutboxAckItem `json:"items"`
	Fence  map[string]string     `json:"fence,omitempty"`
}

func buildAckClaimFence(req *BridgeOutboxAckRequest) (service.AckOutboundClaimFence, error) {
	if req == nil {
		return nil, nil
	}
	fence := make(service.AckOutboundClaimFence, len(req.Items)+len(req.Fence))
	for _, it := range req.Items {
		if it.ClaimedAt == "" {
			continue
		}
		t, err := time.Parse(time.RFC3339Nano, it.ClaimedAt)
		if err != nil {
			return nil, fmt.Errorf("invalid claimed_at for %s: %w", it.MsgID, err)
		}
		fence[it.MsgID] = t.UTC()
	}
	for id, raw := range req.Fence {
		if raw == "" {
			continue
		}
		t, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			return nil, fmt.Errorf("invalid fence claimed_at for %s: %w", id, err)
		}
		fence[id] = t.UTC()
	}
	if len(fence) == 0 {
		return nil, nil
	}
	return fence, nil
}

func writeOutboxJSON(c *gin.Context, hubs []*model.MessageHub) {
	msgs := make([]BridgeOutboxMessage, 0, len(hubs))
	for _, hub := range hubs {
		msgs = append(msgs, BridgeOutboxMessage{
			MsgID:          hub.MsgID,
			ConversationID: hub.ConversationID,
			MsgType:        hub.MsgType,
			Content:        hub.Content,
			MediaURL:       hub.MediaURL,
			SenderID:       hub.SenderID,
			ReceiverID:     hub.ReceiverID,
			IsAIReply:      hub.IsAIReply,
			CreatedAt:      hub.CreatedAt,
			Extra:          hub.Extra,
			ClaimedAt:      hub.ClaimedAt,
			PushAttempts:   hub.PushAttempts,
		})
	}
	c.JSON(http.StatusOK, gin.H{"status": "ok", "messages": msgs})
}

func _bridgeOutboxHubsForLog(hubs []*model.MessageHub) []map[string]any {
	out := make([]map[string]any, 0, len(hubs))
	for _, h := range hubs {
		if h == nil {
			continue
		}
		out = append(out, map[string]any{
			"msg_id":          h.MsgID,
			"conversation_id": h.ConversationID,
			"platform":        h.Platform,
			"account_id":      h.AccountID,
			"sender_id":       h.SenderID,
			"receiver_id":     h.ReceiverID,
			"msg_type":        h.MsgType,
			"content":         h.Content,
			"media_url":       h.MediaURL,
			"is_ai_reply":     h.IsAIReply,
			"status":          h.Status,
			"sent_at":         h.SentAt,
			"created_at":      h.CreatedAt,
			"extra":           h.Extra,
		})
	}
	return out
}

type BridgeOutboxMessage struct {
	MsgID          string        `json:"msg_id"`
	ConversationID string        `json:"conversation_id"`
	MsgType        string        `json:"msg_type"`
	Content        string        `json:"content"`
	MediaURL       string        `json:"media_url,omitempty"`
	SenderID       string        `json:"sender_id,omitempty"`
	ReceiverID     string        `json:"receiver_id,omitempty"`
	IsAIReply      bool          `json:"is_ai_reply"`
	CreatedAt      time.Time     `json:"created_at"`
	Extra          model.JSONMap `json:"extra,omitempty"`
	ClaimedAt      *time.Time    `json:"claimed_at,omitempty"`
	PushAttempts   int           `json:"push_attempts,omitempty"`
}

type BridgeOutboxAckItem struct {
	MsgID          string `json:"msg_id"`
	ConversationID string `json:"conversation_id"`
	Status         string `json:"status,omitempty"`
	Error          string `json:"error,omitempty"`
	ClaimedAt      string `json:"claimed_at,omitempty"`
	PushAttempts   int    `json:"push_attempts,omitempty"`
}
