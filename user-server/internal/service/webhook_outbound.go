package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"net/url"

	"regexp"
	"sort"

	"strings"

	"sync"

	"time"

	"hivemtk-user/internal/model"

	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/tracing"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"

	agent_runtime "hivemtk-user/internal/aiagent/agent/runtime"

	"hivemtk-user/internal/channelbot/telegram"
)

const (
	aiReplyQuietStartHour = 23
	aiReplyQuietEndHour   = 7

	delayedOutboundPollInterval = 30 * time.Second
	delayedOutboundBatchSize    = 20
	// delayedOutboundTTL 免打扰延迟出站的存活期：send_at 超期 24h 仍 pending 的 AI 回复
	// 判 expired 不再补投（服务长时间停摆后集中重放时，过期回复的打扰大于价值）。
	delayedOutboundTTL = 24 * time.Hour
	// delayedSendingStuckThreshold 悬挂观测阈值：正常一轮派发在秒级收敛，send_at 超期
	// 1h 仍停在 sending 说明进程在投递中途崩溃。仅打 warn 供运维核对，不回收、不改状态
	// （回收语义属产品决策）。
	delayedSendingStuckThreshold = time.Hour
)

// DelayedOutboundReply 别名（模型已收敛到 model 层，表 reach_delayed_outbound）
type DelayedOutboundReply = model.DelayedOutboundReply

// aiReplyQuietHoursStart / aiReplyQuietHoursEnd 每请求读参数中心（60s TTL 缓存），
// 越界（<0 或 >23）回落代码默认。读取点形状：GetInt( 与 group/key 字面量同一行，
// 满足 check-config-param-readpoints.py 硬闸。scope=全局（config_params 无租户维）。
// 与 reach.quiet_hours_*（触达管线）是两条不同管道，各一组键，禁止合并。
func aiReplyQuietHoursStart(ctx context.Context) int {
	v := GlobalConfigParam().GetInt(ctx, "webhook", "ai_quiet_hours_start", aiReplyQuietStartHour)
	if v < 0 || v > 23 {
		return aiReplyQuietStartHour
	}
	return v
}

func aiReplyQuietHoursEnd(ctx context.Context) int {
	v := GlobalConfigParam().GetInt(ctx, "webhook", "ai_quiet_hours_end", aiReplyQuietEndHour)
	if v < 0 || v > 23 {
		return aiReplyQuietEndHour
	}
	return v
}

// WhatsApp 回退模板（B7，2026-11-17）：WHATSAPP_FALLBACK_TEMPLATE(_LANG) 环境变量退役，
// 入参数中心 channelbot 组（24h 客服窗口外的降级模板名与语言）。
func whatsappFallbackTemplate(ctx context.Context) string {
	return GlobalConfigParam().GetString(ctx, "channelbot", "whatsapp_fallback_template", "")
}

func whatsappFallbackTemplateLang(ctx context.Context) string {
	return GlobalConfigParam().GetString(ctx, "channelbot", "whatsapp_fallback_template_lang", "")
}

// AIAQuietHoursDisabledParam 是「AI 回复勿扰总开关」的参数键（agent_llm 组）。
// SaaS 配置面改造（B8，2026-11-17）：DISABLE_AI_QUIET_HOURS 环境变量退役。
const AIAQuietHoursDisabledParam = "ai_quiet_hours_disabled"

func aiQuietHoursDisabled(ctx context.Context) bool {
	return GlobalConfigParam().GetBool(ctx, "agent_llm", AIAQuietHoursDisabledParam, false)
}

// DisableAIQuietHoursForTest 测试装配口，替代已退役的 DISABLE_AI_QUIET_HOURS 环境变量
// （仓内 9 处测试曾用它把勿扰窗顶掉）。与 SetGlobalForTest 同一先例：helper 放产码
// 文件（不 import testing），跨包测试才能装——channelgw / controller 的测试都以
// `service.DisableAIQuietHoursForTest` 调它，故不能像只被本包测试调用的那 14 扇
// setter 一样搬进 _test.go（搬进去外部包的测试编译期就看不见了）。它是**导出**符号，
// golangci `unused`（run.tests:false）只报未导出死代码，留在产码文件不会红。
//
// 实现走 aiReplyQuietHoursFn 替换缝而非全局配置桩：配置桩按「无租户前缀」塞缓存键，
// 而测试（channelgw CS-06 等）跑在 tenant.ModeOn + 租户 ctx 下，getString 查的是
// `tenant:<id>:agent_llm.…`，桩键必然 miss——勿扰窗照样激活，测试在 23:00–07:00
// 窗口内必红（2026-11-17 024 B1 收口实测）。判定缝是全租户无关的单点，替换它
// 对两种租户形态都成立。
//
// 体内一律经 storeAIReplyQuietHoursFn / loadAIReplyQuietHoursFn——本函数不得直摸
// 全局（check-seam-guard.py 判据 3：accessor 之外 0 处直引）。2026-11-19 二次审核收口：
// 此前直摸 4 处，是并行会话"把函数搬进 _test.go"未遂方案的根因（方向对、落点错——
// 正解是写侧 accessor 随调用链进产码，见 storeAIReplyQuietHoursFn 注释）。
func DisableAIQuietHoursForTest(disabled bool) func() {
	orig := loadAIReplyQuietHoursFn()
	if disabled {
		storeAIReplyQuietHoursFn(func(time.Time) bool { return false })
	} else {
		storeAIReplyQuietHoursFn(isAIReplyQuietHours)
	}
	return func() {
		storeAIReplyQuietHoursFn(orig)
	}
}

func isAIReplyQuietHours(t time.Time) bool {
	if aiQuietHoursDisabled(context.Background()) {
		return false
	}
	// 判定在异步排水/重投链上被调用，无请求 ctx 可用，走 context.Background()。
	// 参数中心 60s TTL 缓存，故不会每条消息打库。
	// AI 回复免打扰维持 cstZone（J-12 分层：客户时区只进触达管线静默窗口；
	// 本函数无客户档案上下文，属会话域节奏控制）。
	return inQuietHoursWindow(t, aiReplyQuietHoursStart(context.Background()), aiReplyQuietHoursEnd(context.Background()), cstZone)
}

// aiReplyQuietHoursFn 免打扰判定的可换点（测试装替身，生产走 isAIReplyQuietHours）。
//
// 读写只走下面那对 accessor（aiReplyQuietHoursMu 守，包内其余位置直读 0 处）：它被两条
// **异步链**读到 —— 延后出站排水循环在协程里经 nextSendRetryAt 与 sendOutbound 各读一次，
// 而入站用例排队重投时会换掉它。var 本身在协程前快照挡不住：快照冻的是本地变量，
// 函数体里那一句读的仍是同一个全局地址。
var (
	aiReplyQuietHoursMu sync.RWMutex

	aiReplyQuietHoursFn = isAIReplyQuietHours
)

func loadAIReplyQuietHoursFn() func(time.Time) bool {
	aiReplyQuietHoursMu.RLock()
	defer aiReplyQuietHoursMu.RUnlock()
	return aiReplyQuietHoursFn
}

// storeAIReplyQuietHoursFn 写侧 accessor。按本仓 seam 边界规则（见
// scripts/check-seam-guard.py 文件头口径边界）"写侧同时被产码调用才留在本家文件"——
// DisableAIQuietHoursForTest（导出测试缝，产码文件）是它的产码调用方，故它随迁至此，
// 不再住 seam_guard_setters_test.go（注册表 setter 列已同步改回本家形态）。
// 竞态不变量不变：同一全局的每一次读写都被 aiReplyQuietHoursMu synchronize。
func storeAIReplyQuietHoursFn(fn func(time.Time) bool) {
	aiReplyQuietHoursMu.Lock()
	defer aiReplyQuietHoursMu.Unlock()
	aiReplyQuietHoursFn = fn
}

type delayedReplayCtxKey struct{}

// DelayedReplayToContext 标记 ctx 为延迟队列重放路径
func DelayedReplayToContext(ctx context.Context) context.Context {
	return context.WithValue(ctx, delayedReplayCtxKey{}, true)
}

func isDelayedReplay(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, ok := ctx.Value(delayedReplayCtxKey{}).(bool)
	return ok && v
}

func init() { _db.RegisterExtraModels(&DelayedOutboundReply{}) }

// =============================================================================
// B5 单一 sender 能力位（CH-37b刀3 批准决议）：AI 出站桥接分支的渠道集合 =
// channelgw registry OutboundPath=bridge_outbox 能力位的运行时投影。
//
// sendOutbound 的桥接分支此前在 case 里硬编码九个渠道常量，与 channelgw registry
// 各维护一份清单，新增渠道要改两处。现在集合由注册表 init 装配
// （channelgw/registry.go：service.SetBridgeOutboxChannels(Default.OutboundChannels(...))），
// 分支只做能力查询（bridgeOutboxCapable）：新渠道只登记 registry 即自动获得出站路径。
// 集合恒等（双向：registry 有能力但出站不认 = 红；出站认但 registry 无能力 = 红）
// 由 channelgw/registry_parity_test.go TestBridgeOutboxParityWithWebhookOutbound 钉住。
//
// Sender 契约（B5）：桥接出站行 SenderID ≡ accountID——AI 路径（本文件桥接分支）
// 与人工/触达路径（bridge_outbound.go DeliverBridgeOutbound）一致，重试/重放不换 sender，
// 见 TestSendOutbound_Bridge_SenderIDEqualsAccountID / TestDeliverBridgeOutbound_SenderIDEqualsAccountID。
// =============================================================================

var (
	bridgeOutboxMu       sync.RWMutex
	bridgeOutboxChannels = map[string]struct{}{}
)

// SetBridgeOutboxChannels 用 registry OutboundPath=bridge_outbox 的渠道名集合重建
// AI 出站桥接分支的判定集（由 channelgw/registry.go init 装配，运行时单一来源）。
// 与 bridge/channel.go 对人工/触达白名单的 SetBridgeChannels 同一装配模式。
// 空注入忽略（防误清空：装配时序异常时宁可维持上一份集合，也不悄悄断掉 AI 出站）。
func SetBridgeOutboxChannels(names []string) {
	if len(names) == 0 {
		logger.Errorf("[B-5] SetBridgeOutboxChannels called with empty names; keep previous set")
		return
	}
	m := make(map[string]struct{}, len(names))
	for _, n := range names {
		if n == "" {
			continue
		}
		m[n] = struct{}{}
	}
	if len(m) == 0 {
		return
	}
	bridgeOutboxMu.Lock()
	defer bridgeOutboxMu.Unlock()
	bridgeOutboxChannels = m
}

// BridgeOutboxChannels 返回 AI 出站桥接分支当前认定的渠道集合（排序副本）。
// parity 断言/诊断读取口；判定本体走 bridgeOutboxCapable。
func BridgeOutboxChannels() []string {
	bridgeOutboxMu.RLock()
	defer bridgeOutboxMu.RUnlock()
	names := make([]string, 0, len(bridgeOutboxChannels))
	for n := range bridgeOutboxChannels {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// bridgeOutboxCapable 该渠道的 AI 出站是否走桥接出库队列（registry 能力查询）。
// webhook 直发渠道与未注册渠道一律 false（走 default 的不支持分支，路径不变）。
func bridgeOutboxCapable(channel WebhookChannel) bool {
	bridgeOutboxMu.RLock()
	defer bridgeOutboxMu.RUnlock()
	_, ok := bridgeOutboxChannels[string(channel)]
	return ok
}

func (s *WebhookService) enqueueDelayedOutbound(ctx context.Context, channel WebhookChannel, accountID string, p *ParsedPayload, _ string, hubMsg *model.MessageHub, _ []model.RichCard) bool {
	releaseAt := nextQuietHoursRelease(time.Now(), aiReplyQuietHoursEnd(ctx), cstZone)
	if err := stageQuietHoursReply(ctx, s.delayedRepo, channel, accountID, p, hubMsg, releaseAt); err != nil {
		logger.Ctx(ctx).Error().Err(err).Str("channel", string(channel)).Msg("[H-3] 延迟入队失败，已阻止直接发送")
		return false
	}
	return true
}

func stageQuietHoursReply(ctx context.Context, delayed *repository.DelayedOutboundRepository, channel WebhookChannel, accountID string, payload *ParsedPayload, row *model.MessageHub, releaseAt time.Time) error {
	if delayed == nil || row == nil || row.Direction != "outbound" || row.Extra["quiet_hours_hold"] != true {
		return errors.New("静默正式出站未隔离或延迟仓储不可用")
	}
	correlationID := hubCorrelationID(row.Extra)
	if correlationID == "" || correlationID != OutboundCorrelationFromContext(ctx) || row.Extra["origin"] != string(OutboundOriginFromContext(ctx)) {
		return errors.New("静默出站身份未确认")
	}
	task := newDelayedOutboundRecord(ctx, channel, accountID, payload, row.Content, row, nil, model.DelayedKindQuietHours)
	if cards, ok := row.Extra["cards"]; ok {
		task.Cards = model.JSONMap{"cards": cards}
	}
	task.SessionID, _ = row.Extra["session_id"].(string)
	task.SendAt = releaseAt
	return delayed.StageQuietHoursReply(ctx, row.ID, task)
}

func quietHoursSourceTurn(source *model.MessageHub) string {
	if source == nil || source.Direction != "inbound" || source.IsAIReply || strings.TrimSpace(source.MsgID) == "" {
		return ""
	}
	turnID := tracing.BusinessTurnID(source.TenantID, source.Platform, source.AccountID, source.ConversationID, source.MsgID)
	if supplied, exists := source.Extra["turn_id"]; exists && supplied != turnID {
		return ""
	}
	return turnID
}

func quietHoursSourceMatches(row, source *model.MessageHub) bool {
	turnID := quietHoursSourceTurn(source)
	if row == nil || turnID == "" || row.TenantID != source.TenantID || row.Platform != source.Platform || row.AccountID != source.AccountID ||
		row.ConversationID != source.ConversationID || row.IsGroup != source.IsGroup || row.IsGroup && row.GroupID != source.GroupID ||
		row.ReceiverID != source.SenderID || row.Extra["source_message_id"] != source.MsgID || row.Extra["turn_id"] != turnID {
		return false
	}
	for _, key := range []string{"reply_message_batch_id", "account_namespace"} {
		if row.Extra[key] == nil && source.Extra[key] == nil {
			continue
		}
		value, ok := row.Extra[key].(string)
		if !ok || value != source.Extra[key] {
			return false
		}
	}
	return true
}

func (s *WebhookService) prepareOutboundWithQuietHours(ctx context.Context, store *repository.MessageHubRepository, request outboundLifecycleRequest, claim *replyMessageBatchClaim) (outboundPreparation, error) {
	var prepared outboundPreparation
	var consumed bool
	var stagingErr error
	err := store.WithQuietHoursTransaction(ctx, s.delayedRepo, func(messages *repository.MessageHubRepository, delayed *repository.DelayedOutboundRepository, batches repository.ReplyMessageBatchRepository) error {
		var err error
		prepared, err = newOutboundLifecycle(messages).prepare(ctx, request)
		if err != nil || !prepared.deferred {
			return err
		}
		row := prepared.row
		if !quietHoursSourceMatches(row, request.Source) || row.Extra["origin"] != string(request.Origin) {
			return errors.New("静默出站与本次回复身份不一致")
		}
		if row.Status == OutboundStatusSent || row.Status == "delivered" {
			return nil
		}
		if row.Status != OutboundStatusPending {
			return errors.New("静默出站不在待发状态")
		}
		releaseAt := nextQuietHoursRelease(time.Now(), aiReplyQuietHoursEnd(ctx), cstZone)
		stage := func(messages *repository.MessageHubRepository, tasks *repository.DelayedOutboundRepository, claims repository.ReplyMessageBatchRepository) error {
			if err := stageQuietHoursReply(ctx, tasks, request.Channel, request.AccountID, request.Payload, row, releaseAt); err != nil {
				return err
			}
			if claim == nil || claim.consumed.Load() {
				return nil
			}
			conversationID := row.ConversationID
			if row.IsGroup {
				conversationID = row.GroupID
			}
			if claim.batch == nil || claim.batch.TenantID != row.TenantID || claim.identity.Platform != row.Platform ||
				claim.identity.AccountID != row.AccountID || claim.identity.Namespace != row.Extra["account_namespace"] ||
				claim.identity.IsGroup != row.IsGroup || claim.identity.ConversationID != conversationID || claim.batch.BatchID != row.Extra["reply_message_batch_id"] {
				return repository.ErrReplyMessageBatchIdentity
			}
			if err := claims.Consume(ctx, claim.identity, claim.batch.BatchID, claim.batch.LeaseToken); err != nil {
				return err
			}
			if s.replyAuthorization != nil {
				if err := messages.RecordReplyDispatch(ctx, row); err != nil {
					return err
				}
			}
			consumed = true
			return nil
		}
		if quietHoursHeld(row) {
			return stage(messages, delayed, batches)
		}
		if err := messages.HoldOutboundForQuietHours(ctx, row); err != nil {
			return err
		}
		if prepared.created {
			return stage(messages, delayed, batches)
		}
		stagingErr = messages.WithQuietHoursTransaction(ctx, delayed, stage)
		return nil
	})
	if err != nil || stagingErr != nil {
		prepared.deferred = prepared.deferred || request.QuietHoursDeferred || loadAIReplyQuietHoursFn()(time.Now())
		return prepared, errors.Join(err, stagingErr)
	}
	if consumed {
		claim.consumed.Store(true)
	}
	return prepared, nil
}

// newDelayedOutboundRecord 从 canonical 行派生延迟/重试记录，保留同一逻辑身份、
// origin、群聊 scope、visibility 与原 Extra；legacy 入站夹具也能安全补齐。
func newDelayedOutboundRecord(ctx context.Context, channel WebhookChannel, accountID string, p *ParsedPayload, content string, hubMsg *model.MessageHub, cards []model.RichCard, kind string) *DelayedOutboundReply {
	correlationID := OutboundCorrelationFromContext(ctx)
	origin := OutboundOriginFromContext(ctx)
	senderID := ""
	conversationID := ""
	sessionID := outboundSessionIDFromContext(ctx)
	extra := model.JSONMap{}
	isGroup := false
	groupID := ""
	visibility := model.VisibilityUnknown
	audience := model.JSONStrings{}
	visibilityEvidence := model.JSONMap{}
	if hubMsg != nil {
		conversationID = hubMsg.ConversationID
		senderID = hubMsg.SenderID
		if hubMsg.Direction == "outbound" {
			senderID = hubMsg.ReceiverID
		}
		isGroup, groupID = hubMsg.IsGroup, hubMsg.GroupID
		if hubMsg.Visibility != "" {
			visibility = hubMsg.Visibility
		}
		audience = append(audience, hubMsg.AudienceJSON...)
		visibilityEvidence = cloneJSONMap(hubMsg.VisibilityEvidence)
		extra = cloneJSONMap(hubMsg.Extra)
		if correlationID == "" {
			correlationID = hubCorrelationID(extra)
		}
		if value, ok := extra["origin"].(string); ok && OutboundCorrelationFromContext(ctx) != "" {
			origin = OutboundOrigin(value)
		}
		if sessionID == "" {
			sessionID, _ = extra["session_id"].(string)
		}
	}
	if senderID == "" && p != nil {
		senderID = p.Sender
	}
	if correlationID == "" {
		correlationID = newOutboundCorrelation(channel, accountID, conversationID, payloadEventID(p))
	}
	if origin != OutboundOriginHuman {
		origin = OutboundOriginAI
	}
	return &DelayedOutboundReply{
		TenantID:           outboundTenantID(ctx, hubMsg),
		Platform:           string(channel),
		AccountID:          accountID,
		SenderID:           senderID,
		Content:            content,
		Cards:              delayedCardsPayload(cards),
		ConversationID:     conversationID,
		CorrelationID:      correlationID,
		Origin:             string(origin),
		SessionID:          sessionID,
		IsGroup:            isGroup,
		GroupID:            groupID,
		Visibility:         visibility,
		AudienceJSON:       audience,
		VisibilityEvidence: visibilityEvidence,
		HubExtra:           extra,
		Status:             model.DelayedStatusPending,
		Kind:               kind,
	}
}

// delayedCardsPayload 富卡片随延迟记录一起落库，重放时原样下发。
func delayedCardsPayload(cards []model.RichCard) model.JSONMap {
	if len(cards) == 0 {
		return nil
	}
	raw, err := json.Marshal(cards)
	if err != nil {
		return nil
	}
	return model.JSONMap{"cards": json.RawMessage(raw)}
}

const (
	// sendRetryMaxAttempts 一条回复进入持久化重试队列后的最大重投次数。
	// 与渠道客户端内部的 3 次退避不叠加计算：那一层只覆盖分钟级抖动，
	// 这一层覆盖"进程还在、通道长时间不通"，次数再多也只是把过期内容投给客户。
	sendRetryMaxAttempts = 3
)

// sendRetryBackoffs 第 n 次失败后的等待时长，超出表长按最后一档封顶。
var sendRetryBackoffs = []time.Duration{
	60 * time.Second,
	2 * time.Minute,
	4 * time.Minute,
}

// nextSendRetryAt 计算第 attempts 次失败后的重投时刻：渠道等待值与退避表取大（只顺延不提前），
// 再避开免打扰时段。
//
// 渠道开了口让等 5 分钟时按表 60s 重投，等于在冷却期里再撞一次封禁（N-11④）；
// 反过来渠道只说等 30s 时也不能比表更早，否则等于把这条回复的投递时序交给一句空话。
func nextSendRetryAt(now time.Time, attempts int, ce *ChannelError) time.Time {
	idx := attempts
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sendRetryBackoffs) {
		idx = len(sendRetryBackoffs) - 1
	}
	delay := sendRetryBackoffs[idx]
	if ce != nil && ce.RetryAfter > delay {
		delay = ce.RetryAfter
	}
	at := now.Add(delay)
	// 免打扰时段内重投等于在深夜打扰客户，和首发同规则顺延到窗口开放。
	// 取一次再调用：不在持锁期间跑可换出去的策略（见 loadAIReplyQuietHoursFn）。
	if loadAIReplyQuietHoursFn()(at) {
		at = nextQuietHoursRelease(at, aiReplyQuietHoursEnd(context.Background()), cstZone)
	}
	return at
}

// enqueueSendRetry 实时投递失败后把这条已生成的回复转入持久化重试队列。
//
// 为什么当场重试不够：断网/通道故障常持续数分钟到更久，进程内重试（渠道客户端的 3 次
// 退避）用完就彻底放弃，而客户侧最后一条仍是入站行 —— 只能等客户自己再问一次。
// 落库后即使服务重启，30s 轮询也会把到期记录投出去。
func (s *WebhookService) enqueueSendRetry(ctx context.Context, channel WebhookChannel, accountID string, p *ParsedPayload, content string, hubMsg *model.MessageHub, cards []model.RichCard, sendErr error) {
	if s.delayedRepo == nil {
		return
	}
	ce := AsChannelError(sendErr)
	if ce == nil || !ce.Retryable {
		return
	}
	now := time.Now()
	rec := newDelayedOutboundRecord(ctx, channel, accountID, p, content, hubMsg, cards, model.DelayedKindSendRetry)
	rec.SendAt = nextSendRetryAt(now, 0, ce)
	rec.LastError = ce.Raw
	if err := s.delayedRepo.CreatePending(ctx, rec); err != nil {
		logger.Ctx(ctx).Error().Err(err).Str("channel", string(channel)).
			Msg("[H-3] 投递失败重试入队失败，本条回复仅保留失败轨迹")
		return
	}
	logger.Ctx(ctx).Warn().
		Str("channel", string(channel)).
		Str("correlation_id", rec.CorrelationID).
		Str("conv_id", rec.ConversationID).
		Uint("id", rec.ID).
		Time("send_at", rec.SendAt).
		Msg("[H-3] AI 回复投递失败（可重试），已进入持久化重试队列")
	s.startDelayedOutboundDispatch()
}

var delayedDispatchStop chan struct{}

func (s *WebhookService) startDelayedOutboundDispatch() {
	// 先把库里已到期的回复立刻投一轮，再挂 ticker。否则服务重启后到期项要等到
	// "下一次有人入队"才被顺带启动的消费者取走。抢占式 pending→sending
	// 保证这一轮与 ticker、与其他实例之间不会重复投递。
	s.dispatchDueDelayedOutbound(context.Background())

	dispatchOnce.Do(func() {
		delayedDispatchStop = make(chan struct{})

		utils.SafeGo(context.Background(), "webhook_outbound.delayed_dispatch", func(ctx context.Context) {
			ticker := time.NewTicker(delayedOutboundPollInterval)
			defer ticker.Stop()
			for {
				select {
				case <-delayedDispatchStop:
					return
				case <-ticker.C:
					s.dispatchDueDelayedOutbound(ctx)
				}
			}
		})
	})
}

var dispatchOnce sync.Once

func (s *WebhookService) dispatchDueDelayedOutbound(ctx context.Context) {
	if s.delayedRepo == nil {
		return
	}
	ctx = tenant.WithSystemScope(ctx)
	now := time.Now()
	defer s.recoverStuckDelayedOutbound(ctx, now)
	if n, err := s.delayedRepo.ExpireStale(ctx, now.Add(-delayedOutboundTTL)); err != nil {
		logger.Ctx(ctx).Warn().Err(err).Msg("[H-3] 延迟出站 TTL 判过期失败，本轮跳过判期但不阻断重放")
	} else if n > 0 {
		logger.Ctx(ctx).Info().Int64("expired", n).Msg("[H-3] 超 TTL 仍 pending 的延迟出站已判 expired，跳过补投")
	}
	if n, err := s.delayedRepo.CountStuckSending(ctx, now.Add(-delayedSendingStuckThreshold)); err != nil {
		logger.Ctx(ctx).Warn().Err(err).Msg("[H-3] sending 悬挂行观测查询失败，忽略（不影响派发）")
	} else if n > 0 {
		logger.Ctx(ctx).Warn().Int64("stuck_sending", n).
			Msg("[H-3] 存在超阈值仍为 sending 的延迟出站行：疑似投递中进程崩溃，需人工核对该会话是否已送达（本日志只观测，未回收）")
	}
	if loadAIReplyQuietHoursFn()(now) {
		return
	}
	picked, err := s.delayedRepo.PickDueForUpdate(ctx, now, delayedOutboundBatchSize)
	if err != nil {
		logger.Ctx(ctx).Warn().Err(err).Msg("[H-3] 延迟出站批量认领失败，改为按行认领")
		ids, listErr := s.delayedRepo.PluckDueIDs(ctx, now, delayedOutboundBatchSize)
		if listErr != nil {
			logger.Ctx(ctx).Warn().Err(listErr).Msg("[H-3] 延迟出站到期列表查询失败")
			return
		}
		picked, err = s.delayedRepo.ClaimDueByIDs(ctx, ids, now)
		if err != nil {
			logger.Ctx(ctx).Warn().Err(err).Msg("[H-3] 延迟出站按行认领中断")
		}
	}
	for i := range picked {
		s.replayDelayedOutbound(ctx, &picked[i])
	}
}

// recoverStuckDelayedOutbound 回收两类 sending 悬挂行（D03）：
//   - legacy：无租约字段的历史行（send_at 超阈值）——无法判断是否已投出，直接 unknown；
//   - 租约过期行：先查会话是否已被回复（superseded 可安全判定"不需要再投"），
//     否则 unknown。所有转移都带原因入 last_error，人工可经 ResolveUnknown 收敛。
func (s *WebhookService) recoverStuckDelayedOutbound(ctx context.Context, now time.Time) {
	legacy, err := s.delayedRepo.ListLegacyStuckSending(ctx, now.Add(-delayedSendingStuckThreshold), delayedOutboundBatchSize)
	if err != nil {
		logger.Ctx(ctx).Warn().Err(err).Msg("[H-3] legacy sending 悬挂行查询失败，忽略本轮回收")
		legacy = nil
	}
	for i := range legacy {
		if legacy[i].TenantID == 0 {
			logger.Ctx(ctx).Warn().Uint("id", legacy[i].ID).Msg("[H-3] legacy sending 行缺租户，保留原状态并阻止重发")
			continue
		}
		legacyCtx := tenant.OnlyTenant(ctx, legacy[i].TenantID)
		if err := s.delayedRepo.MarkSendingUnknown(legacyCtx, legacy[i].ID, "", "历史 sending 悬挂（无租约字段），核对前不重发"); err != nil {
			logger.Ctx(ctx).Warn().Err(err).Uint("id", legacy[i].ID).Msg("[H-3] legacy 悬挂行转 unknown 失败")
			continue
		}
		logger.Ctx(ctx).Warn().Uint("id", legacy[i].ID).Str("conv_id", legacy[i].ConversationID).
			Msg("[H-3] 历史 sending 悬挂行已转 unknown 待人工核对（legacy_unknown，不自动重发）")
	}

	expired, err := s.delayedRepo.ListExpiredLeaseSending(ctx, now, delayedOutboundBatchSize)
	if err != nil {
		logger.Ctx(ctx).Warn().Err(err).Msg("[H-3] 租约过期 sending 行查询失败，忽略本轮回收")
		return
	}
	for i := range expired {
		rec := &expired[i]
		if rec.TenantID == 0 {
			logger.Ctx(ctx).Warn().Uint("id", rec.ID).Msg("[H-3] 过期租约行缺租户，保留原状态并阻止重发")
			continue
		}
		recoveryCtx := tenant.OnlyTenant(ctx, rec.TenantID)
		status, err := s.delayedRepo.ResolveExpiredQuietHoursLease(recoveryCtx, rec, now)
		if err != nil {
			logger.Ctx(ctx).Warn().Err(err).Uint("id", rec.ID).Msg("[H-3] 租约过期行未能按实际送达证据收口")
			continue
		}
		if status == model.DelayedStatusSuperseded {
			logger.Ctx(ctx).Info().Uint("id", rec.ID).Str("conv_id", rec.ConversationID).
				Msg("[H-3] 同账号会话存在新的已送达回复，过期延迟出站已隔离")
			continue
		}
		logger.Ctx(ctx).Warn().Uint("id", rec.ID).Str("conv_id", rec.ConversationID).
			Msg("[H-3] 投递租约过期的延迟出站已转 unknown 待人工核对（不自动重发，防双发）")
	}
}

// resolveDelayedReplayTenant 统一延迟重放租户仲裁：反查错误/歧义立即返回，绝不回退行值；
// 只有反查未命中 (0, nil) 才允许使用 rec.TenantID。
func (s *WebhookService) resolveDelayedReplayTenant(ctx context.Context, rec *DelayedOutboundReply) (context.Context, error) {
	if tid, ok := tenant.FromContext(ctx); ok && tid != 0 && !tenant.IsSystemScope(ctx) {
		return ctx, nil
	}
	if s == nil || s.bridgeAccountTenantRepo == nil {
		return ctx, fmt.Errorf("bridge account tenant repository unavailable")
	}
	resolved, err := s.bridgeAccountTenantRepo.ResolveTenantID(ctx, string(rec.Platform), rec.AccountID)
	if err != nil {
		return ctx, fmt.Errorf("resolve replay tenant: %w", err)
	}
	if resolved != 0 {
		return tenant.OnlyTenant(ctx, resolved), nil
	}
	if rec.TenantID != 0 {
		return tenant.OnlyTenant(ctx, rec.TenantID), nil
	}
	return ctx, fmt.Errorf("replay tenant unresolved")
}

func (s *WebhookService) replayDelayedOutbound(ctx context.Context, rec *DelayedOutboundReply) {
	if s == nil || s.delayedRepo == nil || ctx == nil || ctx.Err() != nil || rec == nil {
		return
	}
	// 租户反查是权威；运行错误/歧义立即 abandon，不能借 rec.TenantID 掩盖反查故障。
	ctx, err := s.resolveDelayedReplayTenant(ctx, rec)
	if err != nil {
		s.abandonReplay(ctx, rec, err.Error())
		return
	}
	current, err := s.delayedRepo.ConfirmReplayLease(ctx, rec, time.Now())
	if err != nil || current == nil {
		logger.Ctx(ctx).Warn().Uint("id", rec.ID).Msg("[H-3] 延迟重放租约或身份未确认，未发起投递")
		return
	}
	rec = current
	now := time.Now()
	isRetry := rec.Kind == model.DelayedKindSendRetry

	if isRetry && rec.Attempts >= sendRetryMaxAttempts {
		s.abandonReplay(ctx, rec, fmt.Sprintf("重投次数用尽（%d 次）", rec.Attempts))
		return
	}
	session, answered, permissionErr := newDelayedReplayPermission(s.delayedRepo, s.ingressSvc).confirm(ctx, rec)
	if permissionErr != nil || session == nil || rec.SessionID != "" && session.SessionID != rec.SessionID {
		logger.Ctx(ctx).Warn().Uint("id", rec.ID).Msg("[H-3] 延迟回复会话或人工权限未确认，未发起投递")
		return
	}
	if answered {
		if replaced, err := s.delayedRepo.SupersedeIfDelivered(ctx, rec); err != nil {
			logger.Ctx(ctx).Warn().Err(err).Uint("id", rec.ID).Msg("[H-3] 无法确认替代回复，未发起投递")
			return
		} else if replaced {
			return
		}
	}

	var cards []model.RichCard
	if rec.Cards != nil {
		if raw, ok := rec.Cards["cards"]; ok {
			encodedCards, err := json.Marshal(raw)
			if err != nil || json.Unmarshal(encodedCards, &cards) != nil {
				logger.Ctx(ctx).Warn().Uint("id", rec.ID).Msg("[H-3] 延迟回复卡片无法还原，未发起投递")
				return
			}
		}
	}

	sent, sendErr := s.sendClaimedDelayedReply(ctx, rec, cards)

	switch {
	case sent || errors.Is(sendErr, errDelayedReplySuperseded):
		return
	case errors.Is(sendErr, errDelayedReplyUnconfirmed) || !sent && sendErr == nil:
		if err := s.delayedRepo.FinishReplay(ctx, rec.ID, rec.ClaimToken, model.DelayedStatusUnknown, time.Now(), "未取得明确的投递结果，禁止自动重发"); err != nil {
			logger.Ctx(ctx).Warn().Err(err).Uint("id", rec.ID).Msg("[H-3] 未知结果回写失败")
		}
	case !isRetry:
		if err := s.delayedRepo.FinishReplay(ctx, rec.ID, rec.ClaimToken, model.DelayedStatusFailed, now, sendErr.Error()); err != nil {
			logger.Ctx(ctx).Warn().Err(err).Uint("id", rec.ID).Msg("[H-3] 首发失败结果回写失败")
		}
	default:
		ce := AsChannelError(sendErr)
		if ce != nil && ce.Retryable {
			attempts := rec.Attempts + 1
			if err := s.delayedRepo.ScheduleRetry(ctx, rec.ID, rec.ClaimToken, nextSendRetryAt(now, attempts, ce), ce.Raw); err != nil {
				logger.Ctx(ctx).Warn().Err(err).Uint("id", rec.ID).Msg("[H-3] 重投失败改排下一次异常")
			}
			logger.Ctx(ctx).Warn().Uint("id", rec.ID).Int("attempts", attempts).
				Msg("[H-3] 延迟出站重投仍失败，已按退避改排")
			return
		}
		reason := "投递未成功且无渠道错误"
		if ce != nil {
			reason = ce.Raw
		}
		s.abandonReplay(ctx, rec, reason)
	}
}

func (s *WebhookService) sendClaimedDelayedReply(ctx context.Context, rec *DelayedOutboundReply, cards []model.RichCard) (bool, error) {
	ctx = OutboundCorrelationToContext(ctx, rec.CorrelationID)
	ctx = OutboundOriginToContext(ctx, OutboundOrigin(rec.Origin))
	ctx = OutboundSessionIDToContext(ctx, rec.SessionID)
	sourceID, _ := rec.HubExtra["source_message_id"].(string)
	source := &model.MessageHub{
		TenantID:           rec.TenantID,
		MsgID:              sourceID,
		Platform:           rec.Platform,
		AccountID:          rec.AccountID,
		ConversationID:     rec.ConversationID,
		SenderID:           rec.SenderID,
		Direction:          "inbound",
		MsgType:            model.MsgTypeText,
		IsGroup:            rec.IsGroup,
		GroupID:            rec.GroupID,
		Visibility:         rec.Visibility,
		AudienceJSON:       append(model.JSONStrings{}, rec.AudienceJSON...),
		VisibilityEvidence: cloneJSONMap(rec.VisibilityEvidence),
		Extra:              cloneJSONMap(rec.HubExtra),
		SentAt:             rec.CreatedAt,
	}
	payload := &ParsedPayload{EventID: fmt.Sprintf("delayed-%d-%s", rec.ID, rec.ClaimToken), Sender: rec.SenderID}
	return s.sendOutboundWithLease(DelayedReplayToContext(ctx), WebhookChannel(rec.Platform), rec.AccountID, payload, rec.Content, source, cards, rec)
}

// abandonReplay 把重放行收口为终态 failed，并给这条客户消息留最后一次补触发机会：
// 重试通道放弃后，会话里仍是未回复的入站行，不能就此没人应答。
func (s *WebhookService) abandonReplay(ctx context.Context, rec *DelayedOutboundReply, reason string) {
	if err := s.delayedRepo.FinishReplay(ctx, rec.ID, rec.ClaimToken, model.DelayedStatusFailed, time.Now(), reason); err != nil {
		logger.Ctx(ctx).Warn().Err(err).Uint("id", rec.ID).Msg("[H-3] 重放终态回写失败")
		return
	}
	logger.Ctx(ctx).Error().Uint("id", rec.ID).Str("conv_id", rec.ConversationID).
		Str("reason", reason).Msg("[H-3] 延迟出站放弃重投，改判 failed")
	if s.ingressSvc == nil || rec.ConversationID == "" || rec.Kind != model.DelayedKindSendRetry {
		return
	}
	s.ingressSvc.RecheckUnrepliedAndTrigger(context.WithoutCancel(ctx), rec.ConversationID, "")
}

func (s *WebhookService) rejectDuplicateDeliveredReply(ctx context.Context, channel WebhookChannel, accountID string, tenantID uint, content string, hubMsg *model.MessageHub) error {
	if s.delayedRepo == nil || hubMsg == nil || strings.TrimSpace(hubMsg.ConversationID) == "" {
		return nil
	}
	legacyMsgID := ContentHashMsgID(string(channel), hubMsg.ConversationID, content)
	existing, err := s.delayedRepo.FindDeliveredReply(ctx, tenantID, string(channel), accountID, legacyMsgID, hubMsg.ConversationID)
	if err != nil || existing == nil {
		return nil
	}
	auditRow := &model.MessageHub{
		TenantID:       tenantID,
		MsgID:          legacyMsgID + ":dup",
		Platform:       string(channel),
		AccountID:      accountID,
		Direction:      "outbound",
		MsgType:        "text",
		SenderID:       accountID,
		ReceiverID:     hubMsg.ReceiverID,
		Content:        content,
		ConversationID: hubMsg.ConversationID,
		IsAIReply:      true,
		AIAgent:        "sales_engine",
		SentAt:         time.Now(),
		TraceID:        hubMsg.TraceID,
		Extra:          model.JSONMap{"duplicate_of": legacyMsgID, "duplicate_reason": "same reply already delivered/pending"},
	}
	if _, auditErr := s.delayedRepo.CreateMessageHubAudit(ctx, auditRow); auditErr != nil {
		logger.Ctx(ctx).Warn().Err(auditErr).Str("conv_id", hubMsg.ConversationID).Msg("duplicate reply audit row persistence failed")
	}
	return &ChannelError{
		Channel:   string(channel),
		Category:  CategoryBadRequest,
		Retryable: false,
		Raw:       "duplicate reply already delivered/pending (same conv+content); needs human follow-up",
	}
}

var (
	errDelayedReplyUnconfirmed = errors.New("延迟回复投递结果未确认")
	errDelayedReplySuperseded  = errors.New("同一会话已有更新的已送达回复")
)

func (s *WebhookService) sendOutbound(ctx context.Context, channel WebhookChannel, accountID string, p *ParsedPayload, content string, hubMsg *model.MessageHub, cards []model.RichCard) (sent bool, sendErr error) {
	return s.sendOutboundWithLease(ctx, channel, accountID, p, content, hubMsg, cards, nil)
}

func (s *WebhookService) sendOutboundWithLease(ctx context.Context, channel WebhookChannel, accountID string, p *ParsedPayload, content string, hubMsg *model.MessageHub, cards []model.RichCard, replay *DelayedOutboundReply) (sent bool, sendErr error) {
	return s.sendOutboundWithEvidence(ctx, channel, accountID, p, content, hubMsg, cards, replay, &outboundEvidence{})
}

type outboundEvidence struct {
	enqueued           bool
	quietHoursDeferred bool
}

func (s *WebhookService) sendOutboundWithEvidence(ctx context.Context, channel WebhookChannel, accountID string, p *ParsedPayload, content string, hubMsg *model.MessageHub, cards []model.RichCard, replay *DelayedOutboundReply, evidence *outboundEvidence) (sent bool, sendErr error) {
	conversationScope := inboxScopeForChannelAccount(string(channel), accountID)
	sourceHubProvided := hubMsg != nil
	ctxTenantID, _ := tenant.FromContext(ctx)
	if hubMsg == nil && p != nil {
		conversationID := strings.TrimSpace(p.ChatID)
		if conversationID == "" {
			conversationID = strings.TrimSpace(p.Sender)
		}
		if conversationID != "" {
			hubMsg = &model.MessageHub{
				TenantID:       ctxTenantID,
				Platform:       string(channel),
				AccountID:      accountID,
				MsgID:          p.EventID,
				Direction:      "inbound",
				MsgType:        "text",
				SenderID:       p.Sender,
				Content:        p.Content,
				ConversationID: conversationID,
				SentAt:         time.Now(),
			}
		}
	}
	tenantID := ctxTenantID
	if hubMsg != nil && hubMsg.TenantID != 0 {
		if ctxTenantID != 0 && hubMsg.TenantID != ctxTenantID {
			sendErr = outboundTenantBindingFailure(channel)
			recordOutboundSendFailed(channel, sendErr)
			return false, sendErr
		}
		tenantID = hubMsg.TenantID
	}
	if tenantID == 0 {
		sendErr = preSendFailure(channel, CategoryBadRequest, "出站消息缺少租户上下文")
		recordOutboundSendFailed(channel, sendErr)
		return false, sendErr
	}
	ctx = tenant.WithTenantID(ctx, tenantID)
	if hubMsg != nil && hubMsg.TenantID == 0 {
		source := *hubMsg
		source.TenantID = tenantID
		hubMsg = &source
	}
	if err := s.rejectDuplicateDeliveredReply(ctx, channel, accountID, tenantID, content, hubMsg); err != nil {
		sendErr = err
		recordOutboundSendFailed(channel, sendErr)
		return false, sendErr
	}
	resolvedAccountID, resolveErr := resolveOutboundAccount(ctx, tenantID, channel, accountID)
	if resolveErr != nil {
		sendErr = preSendFailure(channel, CategoryBadRequest, resolveErr.Error())
		recordOutboundSendFailed(channel, sendErr)
		return false, sendErr
	}
	accountID = resolvedAccountID
	replyBatch := replyMessageBatchClaimFromContext(ctx)
	if replyBatch != nil && replyBatch.batch != nil && hubMsg != nil {
		source := *hubMsg
		source.Extra = model.JSONMap{}
		for key, value := range hubMsg.Extra {
			source.Extra[key] = value
		}
		source.Extra["reply_message_batch_id"] = replyBatch.batch.BatchID
		hubMsg = &source
	}
	correlationID := OutboundCorrelationFromContext(ctx)
	if correlationID == "" {
		correlationID = newOutboundCorrelation(channel, accountID, convIDOrEmpty(hubMsg), payloadEventID(p))
	}
	ctx = OutboundCorrelationToContext(ctx, correlationID)
	if result := HandleResultFromContext(ctx); result != nil && result.SessionID != "" {
		ctx = OutboundSessionIDToContext(ctx, result.SessionID)
	}
	if err := authorizeOutboundSubmission(ctx, channel, accountID, hubMsg); err != nil {
		recordOutboundSendFailed(channel, err)
		return false, err
	}
	if s.replyAuthorization != nil && hubMsg != nil && OutboundOriginFromContext(ctx) == OutboundOriginAI {
		if err := s.replyAuthorization.RecheckOutbound(ctx, hubMsg); err != nil {
			recordOutboundSendFailed(channel, err)
			return false, err
		}
	}

	// 出站渲染只做一次：quiet-hours 与重试队列保存的也是最终 canonical 正文。
	originalCardCount := len(cards)
	rendered, renderErr := RenderForChannel(string(channel), model.MsgTypeText, content, cards)
	if renderErr != nil {
		sendErr = preSendFailure(channel, CategoryBadRequest, renderErr.Error())
		recordOutboundSendFailed(channel, sendErr)
		return false, sendErr
	}
	content = rendered.Text
	cards = rendered.Cards
	if s.replyAuthorization != nil && hubMsg != nil && OutboundOriginFromContext(ctx) == OutboundOriginAI {
		if err := s.replyAuthorization.ValidateReplyOutput(ctx, hubMsg, content); err != nil {
			recordOutboundSendFailed(channel, err)
			return false, err
		}
	}
	cardsFallbackCount := 0
	if originalCardCount > 0 && len(cards) == 0 {
		cardsFallbackCount = originalCardCount
		fallback := logger.Ctx(ctx).Info().
			Str("module", "outbound").
			Str("channel", string(channel)).
			Str("account_id", accountID).
			Int("cards_fallback_count", cardsFallbackCount)
		if sourceHubProvided {
			fallback = fallback.Str("conversation_id", hubMsg.ConversationID)
		}
		fallback.Msg("outbound rich cards rendered as complete text")
	}
	if rendered.Overflow > 0 {
		outboundTextOverflowTotal.WithLabel(string(channel)).Inc()
		logger.Ctx(ctx).Warn().
			Str("module", "outbound").
			Str("channel", string(channel)).
			Str("account_id", accountID).
			Int("overflow_chars", rendered.Overflow).
			Msg("outbound_text_overflow")
	}

	eventID := payloadEventID(p)
	claimID := eventID
	if channel == ChannelWeComCS || channel == ChannelWeCom {
		claimID = tracing.BusinessTurnID(tenantID, string(channel), accountID, convIDOrEmpty(hubMsg), eventID)
	}
	if !agent_runtime.ClaimReply(claimID) {
		logger.Ctx(ctx).Info().Str("event_id", eventID).Msg("skip duplicate outbound (event already replied)")
		if replay == nil && !isDelayedReplay(ctx) && s.delayedRepo != nil && hubMsg != nil && OutboundOriginFromContext(ctx) == OutboundOriginAI {
			turnID := quietHoursSourceTurn(hubMsg)
			if turnID == "" || hubMsg.Platform != string(channel) || hubMsg.AccountID != accountID {
				return false, nil
			}
			probe := newDelayedOutboundRecord(ctx, channel, accountID, p, content, hubMsg, cards, model.DelayedKindQuietHours)
			probe.Origin = string(OutboundOriginAI)
			if probe.HubExtra == nil {
				probe.HubExtra = model.JSONMap{}
			}
			probe.HubExtra["source_message_id"] = hubMsg.MsgID
			probe.HubExtra["turn_id"] = turnID
			staged, err := s.delayedRepo.IsQuietHoursReplyStaged(ctx, probe)
			evidence.quietHoursDeferred = staged && err == nil
			return staged, err
		}
		return false, nil
	}

	ctx, cancel := context.WithTimeout(ctx, utils.MediumTimeout)
	defer func() {
		if !sent {
			agent_runtime.ReleaseReply(claimID)
		}
		cancel()
	}()

	var canonical *model.MessageHub
	retrySourceHub := hubMsg
	canRetryPersist := false
	quietHours := loadAIReplyQuietHoursFn()(time.Now())
	quietHoursHandled := quietHours
	// markSendFailed 统一记录真实错误；canonical 行的终态由 lifecycle 在 sender 返回后
	// 结算一次，避免旧 outboundSendFailed 再另造一条 fail trace。
	markSendFailed := func(err error) {
		sendErr = err
		recordOutboundSendFailed(channel, err)
		if canonical == nil {
			s.outboundSendFailed(ctx, channel, accountID, hubMsg, content, err)
		}
	}

	// markSendFailedLogged 用于"这一支没有可归属的轨迹行"（渠道不在出站分支表里 ⇒
	// 平台词表必然校验不过）：只把事实说清楚并留结构化日志，不尝试写库。
	markSendFailedLogged := func(err error) {
		sendErr = err
		recordOutboundSendFailed(channel, err) // specs/024 T1205：失败打点旁路，不改口径
		s.outboundSendFailed(ctx, channel, accountID, nil, content, err)
	}

	// 收尾（defer 保证各渠道的提前 return 分支同样覆盖）：
	//  1. 可重试的投递失败 → 同步落一条 send_retry 到延迟出站队列，到期重投同一份内容；
	//     必须先入队再放行 recheck，否则补触发看不到这条待投记录，会另生成一份回复。
	//  2. 释放 AI 处理中标记；实时路径补一次「未回复」检查。
	//     重放路径不做补触发：这条记录本身就是待投回复，重投结果由 replayDelayedOutbound 收口。
	defer func() {
		if canRetryPersist && sendErr != nil && !sent && !isDelayedReplay(ctx) && !quietHoursHandled {
			s.enqueueSendRetry(ctx, channel, accountID, p, content, retrySourceHub, cards, sendErr)
		}
		if s.ingressSvc == nil || hubMsg == nil || hubMsg.ConversationID == "" {
			return
		}
		cleanupCtx := context.WithoutCancel(ctx)
		s.ingressSvc.ReleaseAIProcessingFlag(cleanupCtx, hubMsg.ConversationID, conversationScope)
		if isDelayedReplay(ctx) || quietHoursHandled {
			return
		}
		s.mu.Lock()
		if s.stopped {
			s.mu.Unlock()
			return
		}
		s.wg.Add(1)
		s.mu.Unlock()
		utils.SafeGo(ctx, "outbound.recheck_unreplied", func(_ context.Context) {
			defer s.wg.Done()
			s.ingressSvc.RecheckUnrepliedAndTrigger(cleanupCtx, hubMsg.ConversationID, "", conversationScope)
		})
	}()
	if quietHours && isDelayedReplay(ctx) {
		return false, errDelayedReplyUnconfirmed
	}
	if replay == nil && s.delayedRepo != nil {
		existing, err := s.delayedRepo.FindByCorrelationID(ctx, tenantID, correlationID)
		if err != nil {
			quietHoursHandled = true
			return false, preSendFailure(channel, CategoryBadRequest, "延迟出站状态未确认，已阻止重复投递")
		}
		if existing != nil {
			quietHoursHandled = true
			if isDelayedReplay(ctx) || existing.Kind != model.DelayedKindQuietHours || existing.HubExtra["quiet_hours_hold"] != true ||
				existing.Status != model.DelayedStatusPending && existing.Status != model.DelayedStatusSending ||
				hubMsg == nil || existing.Platform != string(channel) || existing.AccountID != accountID || existing.ConversationID != hubMsg.ConversationID ||
				existing.SenderID != hubMsg.SenderID || existing.IsGroup != hubMsg.IsGroup || existing.IsGroup && existing.GroupID != hubMsg.GroupID ||
				existing.Origin != string(OutboundOriginFromContext(ctx)) {
				return false, preSendFailure(channel, CategoryBadRequest, "同一逻辑回复已有延迟任务，禁止重复投递")
			}
			quietHours = true
		}
	}
	// sender 只负责 transport；先确认渠道实现，再建立 canonical pending 行。
	sender, ok := s.outboundSenderFor(channel)
	if !ok {
		logger.Ctx(ctx).Warn().Str("channel", string(channel)).Str("account_id", accountID).Msg("unsupported outbound channel, skipped")
		markSendFailedLogged(preSendFailure(channel, CategoryBadRequest,
			fmt.Sprintf("出站不支持该渠道(%s)：webhookInboundCapable 与 sendOutbound 分支表已漂移", channel)))
		return
	}
	if isBridgeOutboundChannel(channel) {
		conversationID := convIDOrEmpty(hubMsg)
		if undeliverable, reason := isBridgeChannelUndeliverableLocal(accountID, conversationID); undeliverable {
			sendErr = preSendFailure(channel, CategoryBadRequest, "桥接目标不可达: "+reason)
			recordOutboundSendFailed(channel, sendErr)
			return false, sendErr
		}
		store := s.ensureOutboundLifecycleStore()
		if finder, ok := store.(interface {
			FindConflictingOutboundReply(context.Context, *model.MessageHub) (*model.MessageHub, error)
		}); ok {
			duplicate, findErr := finder.FindConflictingOutboundReply(ctx, &model.MessageHub{
				TenantID:       tenantID,
				Platform:       string(channel),
				AccountID:      accountID,
				ConversationID: conversationID,
				Direction:      "outbound",
				Content:        content,
			})
			if findErr == nil && duplicate != nil && duplicate.Status == OutboundStatusPending && (quietHours || quietHoursHeld(duplicate) || replay != nil) &&
				duplicate.MsgID == outboundHubMsgID(channel, correlationID) && hubCorrelationID(duplicate.Extra) == correlationID {
				quietHoursHandled = true
				if otherFinder, ok := store.(interface {
					FindOtherQuietHoursConflict(context.Context, *model.MessageHub) (*model.MessageHub, error)
				}); ok {
					duplicate, findErr = otherFinder.FindOtherQuietHoursConflict(ctx, duplicate)
				}
			}
			if findErr != nil {
				if quietHoursHandled || replay != nil && replay.Kind == model.DelayedKindQuietHours {
					return false, preSendFailure(channel, CategoryBadRequest, "静默出站查重失败，已阻止投递")
				}
				retryErr := &ChannelError{
					Channel:   string(channel),
					Category:  CategoryUnknown,
					Retryable: true,
					Raw:       "查询重复出站失败: " + findErr.Error(),
				}
				sendErr = retryErr
				recordOutboundSendFailed(channel, sendErr)
				if !isDelayedReplay(ctx) {
					s.enqueueSendRetry(ctx, channel, accountID, p, content, hubMsg, cards, retryErr)
				}
				return false, sendErr
			}
			if duplicate != nil {
				dupMsgID := ContentHashMsgID(string(channel), conversationID, content) + ":dup"
				if s.delayedRepo != nil {
					receiverID := ""
					if hubMsg != nil {
						receiverID = hubMsg.SenderID
					} else if p != nil {
						receiverID = p.Sender
					}
					dupRow := &model.MessageHub{
						TenantID:       tenantID,
						Platform:       string(channel),
						AccountID:      accountID,
						MsgID:          dupMsgID,
						Direction:      "outbound",
						Status:         "duplicate",
						MsgType:        model.MsgTypeText,
						SenderID:       accountID,
						ReceiverID:     receiverID,
						Content:        content,
						ConversationID: conversationID,
						IsAIReply:      true,
						IsRead:         true,
						SentAt:         time.Now(),
						TraceID:        duplicate.TraceID,
						Extra: model.JSONMap{
							"duplicate_of":     duplicate.MsgID,
							"duplicate_reason": "same reply already delivered/pending",
						},
					}
					if _, derr := s.delayedRepo.CreateMessageHubAudit(ctx, dupRow); derr != nil {
						logger.Ctx(ctx).Warn().Err(derr).Str("module", "bridge").Str("channel", string(channel)).
							Str("conv_id", conversationID).Msg("[Bridge] 重复话术占位行落库失败（坐席可见性降级）")
					}
				}
				dupErr := errors.New("同一会话同文案已投递或待投，拒绝重复入队")
				tracing.Start(ctx, tracing.NodeOutboundEnqueue).
					Input(map[string]any{"channel": string(channel), "account_id": accountID, "conv_id": conversationID,
						"content_len": len(content), "is_ai_reply": true}).
					Expected("回复实际落库并进入可认领队列；不是平台送达").
					MsgID(dupMsgID).
					Direction("outbound").
					End(map[string]any{"msg_id": dupMsgID, "status": "duplicate", "enqueued": false}, dupErr)
				sendErr = &ChannelError{
					Channel:   string(channel),
					Category:  CategoryBadRequest,
					Retryable: false,
					Raw:       "duplicate reply already delivered/pending (same conv+content); needs human follow-up",
				}
				return false, sendErr
			}
		}
	}
	hubMsg = s.hydrateQQPassiveReplyAnchor(ctx, channel, accountID, hubMsg)
	store := s.ensureOutboundLifecycleStore()
	if !isDelayedReplay(ctx) && loadAIReplyQuietHoursFn()(time.Now()) {
		quietHours, quietHoursHandled = true, true
	}
	request := outboundLifecycleRequest{
		Channel:            channel,
		AccountID:          accountID,
		Payload:            p,
		Content:            content,
		Cards:              cards,
		Source:             hubMsg,
		Origin:             OutboundOriginFromContext(ctx),
		SessionID:          outboundSessionIDFromContext(ctx),
		CardsFallbackCount: cardsFallbackCount,
		QuietHoursDeferred: quietHours,
	}
	lifecycle := newOutboundLifecycle(store)
	var err error
	messages, databaseStore := store.(*repository.MessageHubRepository)
	if replay == nil && !isDelayedReplay(ctx) && databaseStore && s.delayedRepo != nil {
		prepared, prepareErr := s.prepareOutboundWithQuietHours(ctx, messages, request, replyBatch)
		if prepared.deferred {
			quietHoursHandled = true
			if prepareErr != nil {
				logger.Ctx(ctx).Error().Err(prepareErr).Str("channel", string(channel)).Msg("静默回复暂存事务失败，已阻止投递")
				return false, preSendFailure(channel, CategoryBadRequest, "静默回复暂存失败，已阻止网络投递")
			}
			evidence.quietHoursDeferred = prepared.row.Status == OutboundStatusPending
			return request.Origin == OutboundOriginAI || prepared.row.Status == OutboundStatusSent || prepared.row.Status == "delivered", nil
		}
		canonical, err = prepared.row, prepareErr
	} else if replay == nil {
		canonical, err = lifecycle.Begin(ctx, request)
	} else {
		if !databaseStore || replay.TenantID != tenantID || replay.Platform != string(channel) || replay.AccountID != accountID ||
			replay.ConversationID != convIDOrEmpty(hubMsg) || replay.CorrelationID != correlationID || replay.SessionID != request.SessionID {
			return false, errDelayedReplyUnconfirmed
		}
		rows, lookupErr := messages.GetByMsgIDsInScopeWithConv(ctx, replay.Platform, accountID, replay.ConversationID, []string{outboundHubMsgID(channel, correlationID)})
		if lookupErr != nil || len(rows) != 1 || rows[0].Status != OutboundStatusPending || hubCorrelationID(rows[0].Extra) != correlationID || !quietHoursSourceMatches(&rows[0], hubMsg) {
			return false, errors.Join(errDelayedReplyUnconfirmed, lookupErr)
		}
		canonical = &rows[0]
	}
	if err != nil {
		if quietHoursHandled || errors.Is(err, errOutboundLifecycleStoreUnavailable) || errors.Is(err, errOutboundLifecycleSourceUnavailable) || errors.Is(err, errOutboundLifecycleTargetUnavailable) {
			sendErr = preSendFailure(channel, CategoryBadRequest, "出站持久化失败，未发起网络投递: "+err.Error())
			recordOutboundSendFailed(channel, sendErr)
			return false, sendErr
		}
		if isBridgeOutboundChannel(channel) {
			retryErr := &ChannelError{
				Channel:   string(channel),
				Category:  CategoryUnknown,
				Retryable: true,
				Raw:       "出站持久化失败，未发起网络投递: " + err.Error(),
			}
			sendErr = retryErr
			recordOutboundSendFailed(channel, sendErr)
			if !isDelayedReplay(ctx) {
				s.enqueueSendRetry(ctx, channel, accountID, p, content, hubMsg, cards, retryErr)
			}
			return false, sendErr
		}
		markSendFailedLogged(fmt.Errorf("出站持久化失败，未发起网络投递: %w", err))
		canRetryPersist = true
		return
	}
	ctx = outboundCanonicalToContext(ctx, canonical)
	retrySourceHub = canonical
	canRetryPersist = canonical.Status == OutboundStatusPending
	if canonical.Status == OutboundStatusSent || canonical.Status == "delivered" {
		return true, nil
	}
	if canonical.Status == OutboundStatusUnknown || canonical.Status == OutboundStatusPending && !pendingOutboundCanSend(canonical) {
		canRetryPersist = false
		quietHoursHandled = true
		if replay != nil {
			return false, errDelayedReplyUnconfirmed
		}
		if canonical.Status == OutboundStatusUnknown {
			return false, preSendFailure(channel, CategoryBadRequest, "同一逻辑回复投递结果不明 (unknown)，禁止自动重发")
		}
		return false, preSendFailure(channel, CategoryBadRequest, "同一逻辑回复已有投递记录，禁止自动重发")
	}
	if canonical.Status != OutboundStatusPending {
		return false, preSendFailure(channel, CategoryBadRequest, "出站非待发状态，禁止重复投递")
	}
	if !isDelayedReplay(ctx) && (quietHours || quietHoursHeld(canonical) || loadAIReplyQuietHoursFn()(time.Now())) {
		quietHoursHandled = true
		canRetryPersist = false
		if !quietHoursSourceMatches(canonical, hubMsg) {
			return false, preSendFailure(channel, CategoryBadRequest, "静默出站与本次回复身份不一致")
		}
		if databaseStore && s.delayedRepo != nil {
			request.QuietHoursDeferred = true
			prepared, prepareErr := s.prepareOutboundWithQuietHours(ctx, messages, request, replyBatch)
			if prepareErr != nil {
				return false, preSendFailure(channel, CategoryBadRequest, "静默回复暂存失败，已阻止网络投递")
			}
			evidence.quietHoursDeferred = prepared.row.Status == OutboundStatusPending
			return request.Origin == OutboundOriginAI || prepared.row.Status == OutboundStatusSent || prepared.row.Status == "delivered", nil
		}
		if !quietHoursHeld(canonical) {
			holdStore, ok := s.ensureOutboundLifecycleStore().(interface {
				HoldOutboundForQuietHours(context.Context, *model.MessageHub) error
			})
			if !ok || holdStore.HoldOutboundForQuietHours(ctx, canonical) != nil {
				return false, preSendFailure(channel, CategoryBadRequest, "静默出站隔离失败，已阻止网络投递")
			}
		}
		if !s.enqueueDelayedOutbound(ctx, channel, accountID, p, content, canonical, cards) {
			return false, preSendFailure(channel, CategoryBadRequest, "静默回复任务未确认，已阻止网络投递")
		}
		if err := replyBatch.consume(ctx); err != nil {
			return false, preSendFailure(channel, CategoryBadRequest, "静默回复批次未确认，已阻止网络投递")
		}
		evidence.quietHoursDeferred = true
		return OutboundOriginFromContext(ctx) == OutboundOriginAI, nil
	}
	if quietHoursHeld(canonical) && (replay == nil || replay.Kind != model.DelayedKindQuietHours) {
		return false, errDelayedReplyUnconfirmed
	}
	if replyBatch != nil && replay == nil {
		if err := replyBatch.consume(ctx); err != nil {
			canRetryPersist = false
			sendErr = fmt.Errorf("reply batch consumption failed after outbound persistence: %w", err)
			recordOutboundSendFailed(channel, sendErr)
			return false, sendErr
		}
	}
	if replay != nil {
		if replay.Origin == string(OutboundOriginAI) {
			scope := messagePolicyScope(replay.Platform, replay.AccountID, replay.IsGroup, replay.HubExtra)
			policyCtx, policyErr := s.accountReplyContext(ctx, scope)
			if policyErr != nil {
				return false, errors.Join(errDelayedReplyUnconfirmed, policyErr)
			}
			ctx = policyCtx
		}
		if replaced, err := s.delayedRepo.SupersedeIfDelivered(ctx, replay); err != nil {
			return false, errors.Join(errDelayedReplyUnconfirmed, err)
		} else if replaced {
			return false, errDelayedReplySuperseded
		}
		current, err := s.delayedRepo.ConfirmReplayLease(ctx, replay, time.Now())
		if err != nil || current == nil || current.Content != content || current.Content != canonical.Content || current.SenderID != canonical.ReceiverID ||
			current.AccountID != accountID || current.CorrelationID != correlationID || (current.Kind == model.DelayedKindQuietHours) != quietHoursHeld(canonical) ||
			loadAIReplyQuietHoursFn()(time.Now()) {
			return false, errors.Join(errDelayedReplyUnconfirmed, err)
		}
	}
	if s.replyAuthorization != nil && canonical.IsAIReply {
		if err := s.replyAuthorization.RecordOutboundDispatch(ctx, hubMsg, canonical); err != nil {
			return false, preSendFailure(channel, CategoryBadRequest, "客服回复交接记录失败，已阻止网络投递")
		}
		if !isBridgeOutboundChannel(channel) {
			if err := s.replyAuthorization.AuthorizeDispatchHandoff(ctx, canonical); err != nil {
				return false, preSendFailure(channel, CategoryBadRequest, "客服授权或版本已变化，已阻止网络投递")
			}
		}
	}
	res := sender.Send(ctx, &OutboundRequest{
		Channel:            channel,
		AccountID:          accountID,
		Payload:            p,
		Content:            content,
		Cards:              cards,
		Hub:                canonical,
		CardsFallbackCount: cardsFallbackCount,
		Fail:               markSendFailed,
		FailUntracked:      markSendFailedLogged,
	})
	if replay != nil && res != nil && (res.Unknown || res.Partial || sendErr != nil && (res.Sent || res.Queued)) {
		unconfirmed := *res
		unconfirmed.Sent, unconfirmed.Queued, unconfirmed.Unknown = false, false, true
		res = &unconfirmed
	}
	if res != nil {
		sent = res.Sent || res.Queued
		evidence.enqueued = res.Queued
	}
	if !sent && sendErr == nil {
		if res != nil && res.Unknown {
			sendErr = unknownDeliveryFailure(channel, "sender reported unknown delivery result")
		} else {
			sendErr = unknownDeliveryFailure(channel, "sender reported neither success nor failure")
			if res == nil {
				res = &OutboundResult{Unknown: true}
			} else {
				unconfirmed := *res
				unconfirmed.Unknown = true
				res = &unconfirmed
			}
		}
	}
	if channel == ChannelWeCom {
		var finishSettlement context.CancelFunc
		ctx, finishSettlement = weComSettlementContext(ctx)
		defer finishSettlement()
	}
	var settled *model.MessageHub
	var settleErr error
	if replay == nil {
		settled, settleErr = lifecycle.Settle(ctx, canonical, res, sendErr)
	} else {
		var superseded bool
		settleErr = s.delayedRepo.WithReplaySettlement(ctx, replay, canonical.ID, func(messages *repository.MessageHubRepository, tasks *repository.DelayedOutboundRepository) error {
			var err error
			settled, err = newOutboundLifecycle(messages).Settle(ctx, canonical, res, sendErr)
			if err != nil || !sent {
				return err
			}
			if replay.Kind == model.DelayedKindQuietHours {
				status, err := tasks.CompleteQuietHoursReplay(ctx, replay, time.Now())
				superseded = status == model.DelayedStatusSuperseded
				return err
			}
			return tasks.MarkSent(ctx, replay.ID, replay.ClaimToken, time.Now())
		})
		if settleErr == nil && superseded {
			return false, errDelayedReplySuperseded
		}
	}
	if settleErr != nil {
		canRetryPersist = false
		sendErr = errors.Join(sendErr, settleErr)
		if replay != nil {
			return false, errors.Join(errDelayedReplyUnconfirmed, sendErr)
		}
		return sent, sendErr
	}
	canonical = settled
	if s.replyAuthorization != nil && canonical != nil && canonical.IsAIReply && (replyMetadataBool(canonical.Extra, "reply_authorization_checked")) {
		dispatchStatus := "failed"
		if res != nil {
			switch {
			case res.Unknown || res.Partial:
				dispatchStatus = "unknown"
			case res.Queued:
				dispatchStatus = "accepted"
			case res.Sent:
				dispatchStatus = "sent"
			}
		}
		if err := s.replyAuthorization.SettleOutboundDispatch(ctx, canonical.ID, dispatchStatus); err != nil {
			logger.Ctx(ctx).Error().Err(err).Uint("outbound_hub_id", canonical.ID).Msg("客服出站结果登记失败")
		}
	}
	canRetryPersist = canonical != nil && canonical.Status == OutboundStatusPending
	if replay != nil && (canonical == nil || canonical.Status == OutboundStatusUnknown || res != nil && res.Unknown) {
		return false, errors.Join(errDelayedReplyUnconfirmed, sendErr)
	}
	return
}

func isBridgeChannelUndeliverableLocal(accountID, conversationID string) (bool, string) {
	return bridgeOutboundUndeliverable(accountID, conversationID)
}

type handleResultCtxKey struct{}

func convIDOrEmpty(h *model.MessageHub) string {
	if h == nil {
		return ""
	}
	return h.ConversationID
}

// preSendFailure 构造"请求根本没发出去"这一类的渠道错误：这类失败由中台侧的前置条件决定，
// 重投同一份内容必然同样失败，所以一律不可重试。
//
// Category 必须显式给且不能是 CategoryUnknown：AsChannelError 对已判定类别的错误原样放行，
// 对未判定类别的会拿 Raw 文案重新判档并连带改写 Retryable —— 手工设定的"不可重试"
// 就会在这一点上被文案左右（文案换个说法，重试行为就变了）。
func preSendFailure(channel WebhookChannel, category ChannelErrorCategory, reason string) *ChannelError {
	return &ChannelError{Channel: string(channel), Category: category, Retryable: false, Raw: reason}
}

func quietHoursHeld(row *model.MessageHub) bool {
	if row == nil {
		return false
	}
	value, present := row.Extra["quiet_hours_hold"]
	return present && value != false
}

func pendingOutboundCanSend(row *model.MessageHub) bool {
	if row.Platform == string(ChannelWeComCS) && row.Extra[repository.WeComCSReplyReservation] != nil {
		return false
	}
	if row.ClaimedAt != nil || row.PushAttempts != 0 || row.PlatformMsgID != "" || row.RecalledAt != nil || row.Extra["delivery_kind"] == "audit" || strings.HasPrefix(row.PushError, "reconciled_unknown:") {
		return false
	}
	switch row.PushError {
	case "ack_unknown", "outbound_commit_expired", "outbound_push_exhausted", "outbound_stale_expired", "outbound_orphan_expired":
		return false
	}
	for _, key := range []string{"duplicate_of", "outbound_protocol", "original_occurred_at"} {
		if _, present := row.Extra[key]; present {
			return false
		}
	}
	for _, key := range []string{"unknown", "partial"} {
		if value, present := row.Extra[key]; present && value != false {
			return false
		}
	}
	for _, key := range []string{"history_only", "is_backfill", "backfill", "time_untrusted", "sagex", "ctx.sagex", "event_id_untrusted"} {
		if value, present := row.Extra[key]; present && value != false && value != "false" {
			return false
		}
	}
	if direction, ok := row.Extra["direction_observed"].(string); ok && strings.EqualFold(strings.TrimSpace(direction), "unknown") {
		return false
	}
	switch row.Extra["delivery_state"] {
	case nil, "", OutboundStatusPending, OutboundStatusSendFailed:
		return true
	default:
		return false
	}
}

func unknownDeliveryFailure(channel WebhookChannel, reason string) *ChannelError {
	return &ChannelError{Channel: string(channel), Category: CategoryUnknown, Retryable: true, Raw: reason}
}

// dingtalkWebhookHostAllowed sessionWebhook 域名白名单。读写只走下面那对 accessor
// （dingtalkHostMu 守，包内其余位置直读 0 处）：sendOutbound 在延后出站的协程里读它，
// 而它同时是入站用例换主机名时的靶子 —— 同 aiReplyQuietHoursFn 那一类第二跳竞态。
var (
	dingtalkHostMu sync.RWMutex

	dingtalkWebhookHostAllowed = func(u *url.URL) bool {
		return u != nil && (u.Host == "oapi.dingtalk.com" || strings.HasSuffix(u.Host, ".dingtalk.com"))
	}
)

func loadDingtalkWebhookHostAllowed() func(*url.URL) bool {
	dingtalkHostMu.RLock()
	defer dingtalkHostMu.RUnlock()
	return dingtalkWebhookHostAllowed
}

// HandleResultToContext 把 HandleResult 注入 ctx，供 sendOutbound 取出补字段。
func HandleResultToContext(ctx context.Context, r *HandleResult) context.Context {
	if ctx == nil || r == nil {
		return ctx
	}
	return context.WithValue(ctx, handleResultCtxKey{}, r)
}

// HandleResultFromContext 从 ctx 取出 HandleResult（注入方未设时返回 nil）。
func HandleResultFromContext(ctx context.Context) *HandleResult {
	if ctx == nil {
		return nil
	}
	if r, ok := ctx.Value(handleResultCtxKey{}).(*HandleResult); ok {
		return r
	}
	return nil
}

type agentIDCtxKey struct{}

// AgentIDToContext 把 agentID 注入 ctx（多 AI 智能体路由时填充）。
func AgentIDToContext(ctx context.Context, agentID string) context.Context {
	if ctx == nil || agentID == "" {
		return ctx
	}
	return context.WithValue(ctx, agentIDCtxKey{}, agentID)
}

func extractAgentIDFromCtx(ctx context.Context) string {
	if ctx == nil {
		return "unknown"
	}
	if v, ok := ctx.Value(agentIDCtxKey{}).(string); ok && v != "" {
		return v
	}
	return "unknown"
}

// ─── Telegram 群回复 @mention 上下文工具 ────────────────────────────

type telegramReplyMetaCtxKey struct{}

// TelegramReplyMeta 群回复 @mention 原发言人 + 触发原因
type TelegramReplyMeta struct {
	FromUsername  string // Telegram @username（可能为空 → fallback 用 fromName）
	FromName      string // 真实姓名（HTML 转义后的展示名）
	FromUserID    int64  // tg://user?id= 链接用
	ReplyToMsgID  int64  // ReplyToMessageID（Telegram int64，0 表示不引用）
	TriggerReason string // "mention" | "opportunity" | "private" | "start"
}

// TelegramReplyMetaToContext 把群回复元信息注入 ctx
func TelegramReplyMetaToContext(ctx context.Context, meta *TelegramReplyMeta) context.Context {
	if ctx == nil || meta == nil {
		return ctx
	}
	return context.WithValue(ctx, telegramReplyMetaCtxKey{}, meta)
}

func extractTelegramReplyMetaFromCtx(ctx context.Context) *TelegramReplyMeta {
	if ctx == nil {
		return nil
	}
	if v, ok := ctx.Value(telegramReplyMetaCtxKey{}).(*TelegramReplyMeta); ok {
		return v
	}
	return nil
}

// buildTelegramGroupReply 把 AI 回复内容包装成 Telegram 群聊友好格式：
//  1. 顶部 @mention 原发言人（<a href="tg://user?id=X">@username</a>）
//  2. ReplyToMessageID 引用原消息（群内对话更直观）
//  3. ParseModeHTML 确保 @mention 渲染成可点击链接
func buildTelegramGroupReply(content string, meta *TelegramReplyMeta) (string, telegram.SendMessageOptions) {
	opts := telegram.SendMessageOptions{
		ParseMode:                 "HTML",
		DisableMarkdownConversion: true, // 我们自己写 HTML（@mention + escape AI 回复）
		DisableWebPreview:         true,
	}
	if meta == nil {
		// 无 meta 也走 HTML escape（防御 LLM XSS）
		return htmlEscapeAndPreserveMarkdown(content), opts
	}
	if meta.ReplyToMsgID > 0 {
		opts.ReplyToMessageID = meta.ReplyToMsgID
	}

	// 1. 构造 @mention 头部（我们自己写的 HTML，可控安全）
	var mentionPrefix string
	displayName := meta.FromName
	if displayName == "" {
		displayName = meta.FromUsername
	}
	escapedDisplayName := htmlEscapeText(displayName)
	if escapedDisplayName == "" {
		escapedDisplayName = "朋友"
	}
	if meta.FromUserID > 0 {
		// 可点击链接 @mention
		mentionPrefix = fmt.Sprintf(`<a href="tg://user?id=%d">@%s</a> `, meta.FromUserID, escapedDisplayName)
	} else if meta.FromUsername != "" {
		mentionPrefix = "@" + htmlEscapeText(meta.FromUsername) + " "
	} else {
		mentionPrefix = escapedDisplayName + " "
	}

	// 2. AI 回复做 escape + 保留 **bold** 等 Markdown → HTML
	escapedContent := htmlEscapeAndPreserveMarkdown(content)

	// 3. 给商机触发加轻量引导提示
	var leadHint string
	if meta.TriggerReason == "opportunity" {
		leadHint = "\n💡 看到你对这个话题感兴趣，我是 HiveMtk 的 AI 助手，想帮你进一步了解~"
	}

	full := mentionPrefix + escapedContent + leadHint
	return full, opts
}

// htmlEscapeAndPreserveMarkdown 先 escape <>&" 防 XSS，再把 **bold** → <b>、`code` → <code>
// 对应 Telegram HTML parse_mode 支持的标签
func htmlEscapeAndPreserveMarkdown(s string) string {
	if s == "" {
		return ""
	}
	// Step 1: 完整 escape
	s = htmlEscapeText(s)
	// Step 2: 恢复 Markdown → HTML（和底层 markdownToTelegramHTML 一致）
	s = regexp.MustCompile(`\*\*(.+?)\*\*`).ReplaceAllString(s, "<b>$1</b>")
	s = regexp.MustCompile(``+"`"+`(.+?)`+"`").ReplaceAllString(s, "<code>$1</code>")
	s = regexp.MustCompile(`\*(.+?)\*`).ReplaceAllString(s, "<i>$1</i>")
	return s
}

// htmlEscapeText Telegram HTML parse_mode 需要的最小转义
func htmlEscapeText(s string) string {
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch r {
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '&':
			b.WriteString("&amp;")
		case '"':
			b.WriteString("&quot;")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
