package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hivemtk-user/internal/channelbot/qq"
	"hivemtk-user/internal/channelbot/slack"
	"hivemtk-user/internal/channelbot/telegram"
	"hivemtk-user/internal/channelbot/whatsapp"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelbus"
	"hivemtk-user/internal/pkg/protocolhash"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// webhookIntegrations 各渠道出站/外呼 service 的构造工厂（E-4 webhook 域下沉，
// 2026-10-24）。
//
// 原形状：dispatch/outbound 里 `if s.xxxIntegration == nil { s.xxxIntegration =
// NewXxxIntegrationService(s.lazyDB()) }`——service 伸手要 DB 句柄自己造下游，
// 这正是规划 §4.4 点名的债。下沉后：构造工厂在**装配时**注入（WithRepos），
// 惰性构造保留（首用时才建），但建的时候调的是工厂函数而不是 DB 句柄——
// service 层从此不再出现 gorm 句柄字样。
//
// 工厂返回 service 而不是装配时直接建好实例：WebhookService 构造在 router
// 装配序列的最前面，那时下游 service 依赖的某些全局（agent binding 等）
// 可能还没就位；"首用时才建"的惰性语义保持原行为不变。
type webhookIntegrations struct {
	feishu func() *FeishuIntegrationService
	tg     func() *TelegramIntegrationService
	wa     func() *WhatsAppCloudIntegrationService
	qq     func() *QQIntegrationService
	wechat func() *WechatService
	// waCloud：WhatsApp Cloud 账号管理 service（channel_whatsapp 两处构造点共用）
	waCloud func() *WhatsAppCloudService
}

type WebhookService struct {
	eventRepo   *repository.WebhookEventRepository
	accountRepo *repository.IntegrationAccountRepository

	wecomRepo   *repository.WeComAccountRepository
	integration *WeComIntegrationService

	feishuIntegration *FeishuIntegrationService
	tgIntegration     *TelegramIntegrationService
	tgGate            *TelegramGateService
	waIntegration     *WhatsAppCloudIntegrationService
	qqIntegration     *QQIntegrationService

	wechatIntegration *WechatService

	telegramRepo *repository.TelegramAccountRepository
	qqRepo       *repository.QQAccountRepository

	feishuRepo *repository.FeishuAccountRepository
	waRepo     *repository.WhatsAppCloudAccountRepository

	// 025 平台批账号仓储：每个平台一张表（见 model/im_platforms.go）。
	wecomCSRepo  *repository.WeComCSAccountRepository
	onebotRepo   *repository.OneBotAccountRepository
	slackRepo    *repository.SlackAccountRepository
	wecombotRepo *repository.WeCombBotAccountRepository
	customRepo   *repository.CustomAccountRepository

	// wecomcs 客服增量拉取器（token 缓存 + 游标续拉），惰性构造。
	wecomcs *wecomCSService

	// onebotWS 反向 WS 连接表（account_id → conn）；nil = 未启用反向 WS。
	onebotWS *OneBotWSManager

	// slackAPIBase 覆盖 Slack Web API 基址。生产为空（走 api.slack.com）；
	// 仅测试用 SetSlackAPIBaseForTest 指向 httptest 假平台。
	slackAPIBase string

	messageHubRepo *repository.MessageHubRepository
	inboxConvRepo  *repository.InboxConversationRepository
	unifiedMsgRepo repository.UnifiedMessageRepository
	delayedRepo    *repository.DelayedOutboundRepository
	// bridgeAccountTenantRepo 延迟重放反查 bridge_accounts 租户归属的只读 seam。
	bridgeAccountTenantRepo repository.BridgeAccountTenantRepository

	// cardInteractionRepo 卡片交互上下文（specs/024 T211）：发送成功登记 pending 行。
	cardInteractionRepo *repository.ChannelInteractionRepository

	clueRepo repository.ClueRepository

	ingressSvc      *InboxIngressService
	ingressPipeline IngressPipeline

	// dispositionSvc 投递出口更新逐消息处置台账；未注入时保持存量行为。
	dispositionSvc *ConversationDispositionService

	// leadDiscoverySvc 线索发掘接线出口（P0-c）：渠道 handler 落 hub 成功后统一经此
	// 触发主 Service.Enqueue，取代各渠道直接调 MineUnifiedLead 的双轨发掘。
	// 由 router 装配点注入已构造的实例；单测可注入带 spy 的替身，nil 时安全跳过。
	leadDiscoverySvc *LeadDiscoveryService

	// channelResolver 统一渠道解析（T011）。惰性构造，保证所有租户解析都经 resolver；
	// resolverOnce 用 sync.Once 避免并发首次解析重复建仓储。
	resolverOnce    sync.Once
	channelResolver *ChannelResolver
	// inboundDispatcher 三路入口归一化投递收口（T015）。
	inboundDispatcher InboundDispatcher

	// integrations 渠道 service 构造工厂（E-4：见 webhookIntegrations 注释）。
	integrations webhookIntegrations

	salesEngine       *SalesEngine
	smartOrchestrator *SmartCSOrchestrator

	agentBindingSvc *ChannelAgentBindingService

	mu        sync.Mutex
	rlMu      sync.Mutex
	rlBuckets map[string]*tokenBucket

	// outbound senders（specs/024 D1）：每渠道一个 sender，惰性构造并缓存。
	// 桥接族共用 bridgeOutboxSender 实例（按渠道键各存一份，无状态）。
	sendersMu sync.Mutex
	senders   map[WebhookChannel]channelSender

	// outboundLifecycleStore 是 canonical 出站生命周期端口；nil 时由 messageHubRepo 兜底。
	// 测试可注入失败仓储，证明持久化失败时 sender 不会被调用。
	outboundLifecycleStore OutboundLifecycleStore

	// dispatchChannelFn FA-CHANNEL-03：可注入的分发函数（测试用）。nil 时用真实
	// dispatchToChannel。生产恒 nil；注入假分发可在隔离库里验证"分发失败保持可恢复、
	// 恢复后权威消息/会话/AI 派工各恰好一次"，不必连真实渠道。
	dispatchChannelFn func(ctx context.Context, channel WebhookChannel, accountID string, p *ParsedPayload, raw []byte, headers map[string]string) (*model.MessageHub, *tgDispatchExtra, error)

	workerCount int
	queue       chan *webhookJob
	wg          sync.WaitGroup
	stopCh      chan struct{}
	stopped     bool

	replySem chan struct{}
}

func (b *tokenBucket) allow(ctx context.Context) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now()
	elapsed := now.Sub(b.lastRefill).Seconds()
	b.tokens += elapsed * b.refillRate
	if b.tokens > float64(b.capacity) {
		b.tokens = float64(b.capacity)
	}
	b.lastRefill = now
	if b.tokens >= 1 {
		b.tokens--
		return true
	}
	return false
}

type WebhookChannel string

// NewWebhookService 构造 webhook 服务。
//
// 句柄由各 repository 自取全局库（测试用 db.SetTestDB／testutil 换库），
// 构造器不经手 *gorm.DB；未装配库时仍可构造，是否连上由 connected() 判。
// AV-04c 批次7：原先「构造器取 repository.GetDB() 再逐仓 SetDB」的装配删除——
// 各仓无参构造已自取同一全局句柄（dbstate 单源），SetDB 重设是同值冗余；
// 消息四仓改 DBReady() 探针保持「无库留 nil」语义，句柄不再在 service 过手。
func NewWebhookService() *WebhookService {
	guardInsecureWebhookAtStartup()
	wecomRepo := repository.NewWeComAccountRepository()
	accountRepo := repository.NewIntegrationAccountRepository()
	eventRepo := repository.NewWebhookEventRepository()
	telegramRepo := repository.NewTelegramAccountRepository()
	qqRepo := repository.NewQQAccountRepository()
	feishuRepo := repository.NewFeishuAccountRepository()
	feishuMsgRepo := repository.NewFeishuMessageRepository()
	waRepo := repository.NewWhatsAppCloudAccountRepository()

	var messageHubRepo *repository.MessageHubRepository
	if repository.DBReady() {
		messageHubRepo = repository.NewMessageHubRepository()
	}
	var inboxConvRepo *repository.InboxConversationRepository
	if repository.DBReady() {
		inboxConvRepo = repository.NewInboxConversationRepository()
	}
	var unifiedMsgRepo repository.UnifiedMessageRepository
	if repository.DBReady() {
		unifiedMsgRepo = repository.NewUnifiedMessageRepository()
	}
	var bridgeAccountTenantRepo repository.BridgeAccountTenantRepository
	if repository.DBReady() {
		bridgeAccountTenantRepo = repository.NewBridgeAccountTenantRepository()
	}
	s := &WebhookService{
		eventRepo:               eventRepo,
		accountRepo:             accountRepo,
		wecomRepo:               wecomRepo,
		integration:             NewWeComIntegrationService(),
		feishuIntegration:       NewFeishuIntegrationService(feishuRepo, feishuMsgRepo),
		tgIntegration:           NewTelegramIntegrationService(telegramRepo),
		waIntegration:           NewWhatsAppCloudIntegrationService(waRepo),
		qqIntegration:           NewQQIntegrationService(),
		wechatIntegration:       NewWechatService(),
		telegramRepo:            telegramRepo,
		qqRepo:                  qqRepo,
		tgGate:                  NewTelegramGateService(),
		feishuRepo:              feishuRepo,
		waRepo:                  waRepo,
		wecomCSRepo:             repository.NewWeComCSAccountRepository(),
		onebotRepo:              repository.NewOneBotAccountRepository(),
		slackRepo:               repository.NewSlackAccountRepository(),
		wecombotRepo:            repository.NewWeCombBotAccountRepository(),
		customRepo:              repository.NewCustomAccountRepository(),
		messageHubRepo:          messageHubRepo,
		inboxConvRepo:           inboxConvRepo,
		unifiedMsgRepo:          unifiedMsgRepo,
		delayedRepo:             repository.NewDelayedOutboundRepositoryDefault(),
		bridgeAccountTenantRepo: bridgeAccountTenantRepo,
		cardInteractionRepo:     repository.NewChannelInteractionRepositoryDefault(),
		ingressSvc:              NewInboxIngressService(),
		integrations: webhookIntegrations{
			feishu: func() *FeishuIntegrationService { return NewFeishuIntegrationService(feishuRepo, feishuMsgRepo) },
			tg:     func() *TelegramIntegrationService { return NewTelegramIntegrationService(telegramRepo) },
			wa:     func() *WhatsAppCloudIntegrationService { return NewWhatsAppCloudIntegrationService(waRepo) },
			qq:     func() *QQIntegrationService { return NewQQIntegrationService() },
			wechat: func() *WechatService { return NewWechatService() },
			waCloud: func() *WhatsAppCloudService {
				return NewWhatsAppCloudService(waRepo)
			},
		},
		rlBuckets:   make(map[string]*tokenBucket),
		workerCount: webhookWorkerCount(context.Background()),
		queue:       make(chan *webhookJob, webhookQueueSize(context.Background())),
		stopCh:      make(chan struct{}),
		replySem:    make(chan struct{}, webhookReplyConcurrency(context.Background())),
	}
	s.startWorkers(context.Background())
	s.startRLJanitor(context.Background())
	s.startWeComCSSweeper(context.Background())

	s.startRecoveryScanner()
	// 免打扰（23:00-07:00）到期回复的投递循环必须在服务装配时就起来：原先唯一启动点
	// 藏在 enqueueDelayedOutbound 内部，即"只有再次命中免打扰才会有人消费"，
	// 进程重启后已到期的 AI 回复会永久搁置。
	s.startDelayedOutboundDispatch()

	// 审计 N-04：此处原先注册 globalReorderBuffer.FlushHandler（WhatsApp 乱序缓冲的
	// 稍后投递回调）。该回调随缓冲一起删除——缓冲的 delayed 分支不可达，回调实为
	// 死代码；留着它还等于在 handleJob 之外悄悄开了第二条 WhatsApp 派发+AI 触发路径。

	return s
}

func (s *WebhookService) SetIngressSvc(ingress *InboxIngressService) {
	if ingress != nil {
		s.ingressSvc = ingress
	}
}

// SetConversationDispositionService 注入逐消息处置台账；nil 视为不注入。
func (s *WebhookService) SetConversationDispositionService(svc *ConversationDispositionService) {
	if s != nil && svc != nil {
		s.dispositionSvc = svc
	}
}

// SetLeadDiscovery 注入线索发掘出口（P0-c 装配点用；nil 视为不注入）。
// 与 InboxIngressService.SetLeadDiscoveryGate 同一个实例：渠道 handler 落 hub 后
// 调用 notifyLeadMined，统一经由 LeadDiscoveryService.Process → Service.Enqueue。
func (s *WebhookService) SetLeadDiscovery(svc *LeadDiscoveryService) {
	if s != nil && svc != nil {
		s.leadDiscoverySvc = svc
	}
}

// notifyLeadMined 在渠道 handler 成功落 hub 后调用，触发统一发掘入口。
// 只走已注入的出口，绝不在 service 内隐式构造带 DB 的服务（五层架构）。
func (s *WebhookService) notifyLeadMined(ctx context.Context, hub *model.MessageHub) {
	if s == nil || hub == nil || hub.Direction != "inbound" || strings.TrimSpace(hub.Content) == "" {
		return
	}
	if s.leadDiscoverySvc != nil {
		s.leadDiscoverySvc.Process(ctx, hub)
	}
}

// SetChannelResolver 注入统一渠道解析器（装配点用；未注入时惰性构造，仍走 resolver）。
func (s *WebhookService) SetChannelResolver(r *ChannelResolver) {
	if s != nil && r != nil {
		s.resolverOnce.Do(func() { s.channelResolver = r })
	}
}

// channelResolverFor 保证租户解析永远经 ChannelResolver（fail-closed 单一收口）。
func (s *WebhookService) channelResolverFor() *ChannelResolver {
	if s == nil {
		return nil
	}
	s.resolverOnce.Do(func() {
		if s.channelResolver == nil {
			s.channelResolver = NewChannelResolver()
		}
	})
	return s.channelResolver
}

// ResolveByIdentifyCode 供 TG hook / 三方上报按识别码解析租户与账号（FR-028）。
// 解析失败（含歧义）一律由调用方 fail-closed，不回落默认租户。
func (s *WebhookService) ResolveByIdentifyCode(ctx context.Context, code string) (*ResolvedChannelAccount, error) {
	resolver := s.channelResolverFor()
	if resolver == nil {
		return nil, ErrChannelIdentityUnresolved
	}
	return resolver.ResolveByIdentifyCode(ctx, code)
}

// SetInboundDispatcher 注入三路消息归一化投递器（T015）。
func (s *WebhookService) SetInboundDispatcher(d InboundDispatcher) {
	if s != nil && d != nil {
		s.inboundDispatcher = d
	}
}

// connected 装配判据：eventRepo 有没有 DB。原先 lazyDB()==nil 的 9 处判装配
// 全部改走这一句——service 不再自己拿句柄比 nil。
func (s *WebhookService) connected() bool {
	return s != nil && s.eventRepo != nil && s.eventRepo.Connected()
}

// ensureReposFromDB 懒建四件下游 repo：连接与 eventRepo 同源（仓储层 Shared
// 构造内部对齐），service 不取句柄也不存字段。放到 dispatch 首用时建是既有
// 行为，这里不提前到构造器；来源仓储缺句柄时 Shared 返回 nil，懒装配语义不变。
func (s *WebhookService) ensureReposFromDB(ctx context.Context) {
	if s == nil || s.eventRepo == nil {
		return
	}
	if s.messageHubRepo == nil {
		s.messageHubRepo = repository.NewMessageHubRepositoryShared(s.eventRepo)
	}
	if s.inboxConvRepo == nil {
		s.inboxConvRepo = repository.NewInboxConversationRepositoryShared(s.eventRepo)
	}
	if s.unifiedMsgRepo == nil {
		s.unifiedMsgRepo = repository.NewUnifiedMessageRepositoryShared(s.eventRepo)
	}
	if s.clueRepo == nil {
		s.clueRepo = repository.NewClueRepositoryShared(s.eventRepo)
	}
}

func (s *WebhookService) SetAgentBindingService(ctx context.Context, svc *ChannelAgentBindingService) {
	s.agentBindingSvc = svc
}

// IngressPipeline 是 webhook/cron/bot 与统一消息总线之间的窄接口（G-03）。
// 任何实现（InboxIngressService、channelgw pipeline 适配器、测试替身）都能注入，
// 避免 webhook 直接持有具体 service 类型而形成第二条入站链。
type IngressPipeline interface {
	HandleIngressMessage(ctx context.Context, event *model.MessageEvent) error
}

type webhookIngressAdapter struct {
	svc      *InboxIngressService
	pipeline IngressPipeline
}

func (a webhookIngressAdapter) HandleIngressMessage(ctx context.Context, event *model.MessageEvent) error {
	var err error
	if a.pipeline != nil {
		err = a.pipeline.HandleIngressMessage(ctx, event)
	} else if a.svc != nil {
		_, err = a.svc.HandleIngressMessage(ctx, event)
	} else {
		return nil
	}
	if err != nil && repository.IsDuplicateKeyErr(err) {
		return nil
	}
	return err
}

// SetIngressPipeline 注入统一入站管线；nil 时保留原 concrete 句柄（存量装配零改动）。
func (s *WebhookService) SetIngressPipeline(p IngressPipeline) {
	if p == nil {
		return
	}
	s.ingressPipeline = p
}

func (s *WebhookService) ingressHandler(ctx context.Context) webhookIngressAdapter {
	return webhookIngressAdapter{svc: s.ingressSvc, pipeline: s.ingressPipeline}
}

func (s *WebhookService) Stop(ctx context.Context) {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	s.stopped = true
	close(s.stopCh)
	s.mu.Unlock()

	done := make(chan struct{})
	go func() { // gospawn-ok: 等待型 helper（wg.Wait→close done，CC-01 白名单），无业务 panic 面
		s.wg.Wait()
		close(done)
	}()
	select {
	case <-done:

	case <-time.After(2 * time.Second):

	}
}

func (s *WebhookService) startWorkers(ctx context.Context) {
	for i := 0; i < s.workerCount; i++ {
		s.wg.Add(1)

		id := i
		utils.SafeGo(ctx, "webhook.worker", func(ctx context.Context) {
			s.worker(ctx, id)
		})
	}
}

func (s *WebhookService) worker(ctx context.Context, id int) {
	defer s.wg.Done()
	for {
		select {
		case <-s.stopCh:
			return
		case job, ok := <-s.queue:
			if !ok {
				return
			}

			func() {
				defer func() {
					if r := recover(); r != nil {
						logger.Errorf("[Webhook] worker-%d panic recovered, job dropped: %v\n%s", id, r, debug.Stack())
					}
				}()
				s.handleJob(ctx, job)
			}()
		}
	}
}

type ReceiveRequest struct {
	Channel   WebhookChannel
	AccountID string
	Body      []byte
	Headers   map[string]string
	SourceIP  string
	Query     map[string]string
}

// WebhookIngestAck 是 webhook/cron/bot 入站对平台的统一回执（G-03）。
// 状态取值与 channelgw.IngestAck 对齐：accepted / duplicate / retry / rejected；
// event_id 是渠道平台原始事件 ID（ParsePayload 后由官方键或哈希兜底生成）。
// 平台渠道没有「认领下行」语义，因此这里只有入站回执，不复用 outbox ack。
type WebhookIngestAck struct {
	EventID string `json:"event_id"`
	Status  string `json:"status"`
	Reason  string `json:"reason,omitempty"`
}

const (
	WebhookIngestAckAccepted  = channelbus.StatusAccepted
	WebhookIngestAckDuplicate = channelbus.StatusDuplicate
	WebhookIngestAckRetry     = channelbus.StatusRetry
	WebhookIngestAckRejected  = channelbus.StatusRejected
)

// fillFromResult 由 Receive 的 defer 统一生成，避免每个 return 分支各写一份 ack
// 造成状态漂移（同一事件在 A 分支 accepted、B 分支 rejected 的旧风险）。
func (a *WebhookIngestAck) fillFromResult(r *ReceiveResult) {
	a.EventID = r.EventID
	a.Reason = r.Reason
	switch {
	case r.Duplicate:
		a.Status = WebhookIngestAckDuplicate
	case r.QueueFull || r.RateLimit:
		a.Status = WebhookIngestAckRetry
	case r.Accepted:
		a.Status = WebhookIngestAckAccepted
	default:
		a.Status = WebhookIngestAckRejected
	}
}

type ReceiveResult struct {
	Accepted     bool   `json:"accepted"`
	EventID      string `json:"event_id"`
	Duplicate    bool   `json:"duplicate"`
	RateLimit    bool   `json:"rate_limit"`
	VerifyFail   bool   `json:"verify_failed"`
	QueueFull    bool   `json:"queue_full,omitempty"`
	Reason       string `json:"reason,omitempty"`
	EventType    string `json:"event_type,omitempty"`
	Dispatched   bool   `json:"dispatched,omitempty"`
	HubMessageID string `json:"hub_message_id,omitempty"`
	// Ack 是统一入站回执；HTTP 响应继续沿用 Accepted/Reason 旧字段以保证平台兼容。
	Ack WebhookIngestAck `json:"ack"`
}

// ErrWebhookInboundNotWired 渠道在 dispatchToChannel 里没有入站分支。
// 走到这里说明能力表和路由分支漂移了（正常请求到不了：Receive 已按能力表提前拒绝），
// 唯一现实来源是恢复扫描器重放改造前入库的旧事件行。
var ErrWebhookInboundNotWired = errors.New("webhook inbound channel not wired")

// webhookInboundCapable 报告通用 webhook 路由能否真正服务该渠道的入站回调：
// dispatchToChannel 有分支 ⇒ 消息能落 message_hub、进收件箱、触发 AI 并出站。
//
// 不在表内的渠道一律按不支持处理（含未来新增的渠道常量）：宁可明确拒绝，
// 也不能静默收下（审计 D-03）。
func webhookInboundCapable(channel WebhookChannel) bool {
	switch channel {
	case ChannelWeCom, ChannelWhatsapp, ChannelTelegram, ChannelQQ,
		ChannelFeishu, ChannelDouyin, ChannelTiktok,
		ChannelWeComCS, ChannelOneBot, ChannelSlack, ChannelWeCombBot, ChannelCustom:
		return true
	default:
		return false
	}
}

// webhookInboundRejectHints 已声明枚举、但通用 webhook 路由不处理的渠道 → 拒绝理由（含正确入口）。
// 只是文案表，不参与能力判定；条目与实际能力漂移由
// TestWebhookInbound_RejectHintsStayConsistentWithCapability 拦下。
var webhookInboundRejectHints = map[WebhookChannel]string{
	ChannelKuaishou:    "快手无官方客服/私信服务端回调，入站只走浏览器桥 POST /api/bridge/ingest",
	ChannelXiaohongshu: "小红书无公开服务端回调，入站只走浏览器桥 POST /api/bridge/ingest",
	ChannelXianyu:      "闲鱼无任何公开 API，入站只走浏览器桥 POST /api/bridge/ingest",
	ChannelJD:          "京东无公开私信回调，入站只走浏览器桥 POST /api/bridge/ingest",
	ChannelBilibili:    "B站无公开私信回调，入站只走浏览器桥 POST /api/bridge/ingest",
	ChannelWeibo:       "微博无公开私信回调，入站只走浏览器桥 POST /api/bridge/ingest",
	ChannelPersonalWX:  "个人微信无公开服务端回调，入站走桌面伴生 POST /api/bridge/ingest（伴生为外部工程）",
	// CH-16 首切片（2026-11-09，二次审核补齐）：pdd 无公开私信回调，只走浏览器桥。
	WebhookChannel(model.ChannelPDD): "拼多多无公开私信回调，入站只走浏览器桥 POST /api/bridge/ingest",
	// 2026-11-18 电商店铺五渠道骨架（CH-15/18/19/28/35）：同 pdd 口径，入站只走浏览器桥。
	WebhookChannel(model.ChannelTaobao):       "淘宝/天猫无公开服务端回调，入站只走浏览器桥 POST /api/bridge/ingest（千牛网页接待中心）",
	WebhookChannel(model.ChannelDouyinShop):   "抖店飞鸽无公开服务端回调，入站只走浏览器桥 POST /api/bridge/ingest（im.jinritemai.com）",
	WebhookChannel(model.ChannelKuaishouShop): "快手小店无公开服务端回调，入站只走浏览器桥 POST /api/bridge/ingest（im.kwaixiaodian.com 快语）",
	WebhookChannel(model.ChannelShopee):       "Shopee Chat API 未获工单批准前，入站只走浏览器桥 POST /api/bridge/ingest（Seller Centre Webchat）",
	WebhookChannel(model.ChannelWalmartUS):    "Walmart 无公开消息回调，入站只走浏览器桥 POST /api/bridge/ingest（Seller Center Inbox）",
	ChannelWechat:                             "微信公众号入站走专用回调 POST /api/webhook/wechat/{account_id}（自行验签），通用路由不处理",
	ChannelDingTalk:                           "钉钉入站走专用回调 POST /api/webhook/dingtalk/{account_id}（机器人/事件订阅报文），通用路由不处理",
}

func webhookInboundRejectReason(channel WebhookChannel) string {
	if hint, ok := webhookInboundRejectHints[channel]; ok {
		return "渠道 " + string(channel) + " 不支持通用 webhook 入站：" + hint
	}
	return "渠道 " + string(channel) + " 无入站适配器，通用 webhook 不受理"
}

// webhookAccountTableByChannel 渠道 → 本地渠道账号表。
//
// 回调 URL 里那段 account_id 就是这张表的自增主键，不是渠道方的账号 ID：各渠道
// 取验签密钥走的是 `GetByID(uint(accountID))`（telegram/qq/feishu/wecom/wechat/
// whatsapp/dingtalk 全都如此，见 service/feishu.go:80 起三个 GetSecretsByAccountID
// 与 webhook_channel_wecom.go:600 的 ParseUint 分支）。只有 douyin/tiktok/kuaishou
// 这类没有专用表的渠道退到 integration_accounts 按平台取密钥。
//
// 这张表同时是租户反查的**权威源**：主键全库唯一，按它自证不存在歧义。
var webhookAccountTableByChannel = map[WebhookChannel]string{
	ChannelWeCom:     "wecom_accounts",
	ChannelWechat:    "wechat_accounts",
	ChannelFeishu:    "feishu_accounts",
	ChannelTelegram:  "telegram_accounts",
	ChannelWhatsapp:  "whatsapp_cloud_accounts",
	ChannelDingTalk:  "dingtalk_app_accounts",
	ChannelQQ:        "qq_accounts",
	ChannelWeComCS:   "wecom_cs_accounts",
	ChannelOneBot:    "onebot_accounts",
	ChannelSlack:     "slack_accounts",
	ChannelWeCombBot: "wecombot_accounts",
	ChannelCustom:    "custom_accounts",
}

// ResolveTenantByChannelAccount 渠道回调的租户解析链（specs/001-saas-multi-tenant T022）。
//
// 解析顺序与"处理器随后真正读的那张表"对齐，否则绑定的租户与取到密钥的租户不是
// 同一个，on 模式下要么 fail-closed 丢消息，要么把回调落进别人的租户：
//
//	⓪ T011：account_id 先按全局唯一识别码解析（ChannelResolver），歧义直接拒绝。
//	① account_id 是数值 ⇒ 按 (渠道账号表, id) 自证。主键全库唯一 ⇒ 命中即权威。
//	② 退到 integration_accounts 按平台名自证（douyin/tiktok 等无专用表的渠道，
//	   以及 account_id 传了渠道侧 ID 的历史配置）。多租户共用同一平台名 ⇒ 歧义，拒。
//	③ URL 不带 account_id（POST /api/webhook/:channel）时，只有"该渠道账号表全部行
//	   同属一个租户"才敢定归属。
//
// 解析不出（或歧义）返回错误，控制器按 404 + 安全告警拒绝，绝不回落默认租户。
// 整条链已下沉到 ChannelResolver.ResolveTenant，本方法只做委托。
func (s *WebhookService) ResolveTenantByChannelAccount(ctx context.Context, channel WebhookChannel, accountID string) (uint, error) {
	if s == nil {
		return 0, fmt.Errorf("webhook service 未初始化")
	}
	// T011：解析链整体下沉到 ChannelResolver，webhook 只保留委托。
	// 原有自证链（账号表主键 / integration_accounts / 全表单租户）连同
	// 「歧义拒绝、失败 404、不回落默认租户」语义一并搬到 resolver，
	// 并在此之上优先用唯一识别码解析。
	resolver := s.channelResolverFor()
	if resolver == nil {
		return 0, ErrChannelTenantUnresolved
	}
	return resolver.ResolveTenant(ctx, channel, accountID)
}

// ResolveWebhookAccountTenant 中间件用的字符串签名入口（WebhookChannel 是具名
// string 类型，路由里的渠道段是裸字符串）。渠道段大小写不敏感，与 Receive 同口径归一。
func (s *WebhookService) ResolveWebhookAccountTenant(ctx context.Context, channel, accountID string) (uint, error) {
	return s.ResolveTenantByChannelAccount(ctx, WebhookChannel(strings.ToLower(strings.TrimSpace(channel))), accountID)
}

func (s *WebhookService) Receive(ctx context.Context, req *ReceiveRequest) (result *ReceiveResult, err error) {
	// 所有 return 分支都经此收口生成统一 ack（G-03）。
	defer func() {
		if result != nil {
			result.Ack.fillFromResult(result)
		}
	}()
	if req == nil || len(req.Body) == 0 {
		return &ReceiveResult{Accepted: false, Reason: "empty body"}, nil
	}
	if req.AccountID == "" {
		return &ReceiveResult{Accepted: false, Reason: "missing account_id"}, nil
	}
	if req.Channel == "" {
		return &ReceiveResult{Accepted: false, Reason: "missing channel"}, nil
	}
	if !webhookInboundCapable(req.Channel) {
		// 必须在这里拒绝，不能验签后收下回 200：渠道方收到 200 就不重投了，
		// 而这条客户消息既没进收件箱也不会被回复，等于凭空消失（审计 D-03）。
		return &ReceiveResult{Accepted: false, Reason: webhookInboundRejectReason(req.Channel)}, nil
	}

	verified, err := s.Verify(ctx, req.Channel, req.AccountID, req.Body, req.Headers, req.Query)
	if err != nil {
		logger.Errorf("[Webhook] 验签异常 channel=%s account=%s: %v", req.Channel, req.AccountID, err)
		return &ReceiveResult{Accepted: false, VerifyFail: true, Reason: "verify error: " + err.Error()}, nil
	}
	if !verified {
		return &ReceiveResult{Accepted: false, VerifyFail: true, Reason: "signature mismatch"}, nil
	}

	payload, err := s.ParsePayload(ctx, req.Channel, req.Body)
	if err != nil {
		return &ReceiveResult{Accepted: false, Reason: "parse error: " + err.Error()}, nil
	}
	if payload.EventID == "" {
		// 优先官方文档明示的重复投递判定键（update_id / event_id / MsgId / wamid 集合），
		// 整包字节哈希只在该键缺失时兜底：渠道重试时重排字段或补写字段都会让哈希变化，
		// 同一条客户消息被判成新事件而二次驱动 AI。
		payload.EventID = officialEventID(req.Channel, req.AccountID, req.Body)
	}
	if payload.EventID == "" {
		payload.EventID = s.generateEventID(ctx, req.Channel, req.AccountID, req.Body)
	}
	if payload.EventType == "" {
		payload.EventType = "unknown"
	}

	// T015：三路入口之一——webhook 验签/解析后做归一化投递收口（骨架）。
	s.deliverInbound(ctx, req, payload)

	key := string(req.Channel) + ":" + req.AccountID
	if !s.allowRate(ctx, key) {
		return &ReceiveResult{Accepted: false, RateLimit: true, Reason: "rate limited"}, nil
	}

	evt := &model.WebhookEvent{
		Platform:  string(req.Channel),
		EventID:   payload.EventID,
		EventType: payload.EventType,
		AccountID: req.AccountID,
		RawData:   s.TruncateForStore(ctx, req.Body),
		Processed: false,
	}
	// 只有事件已经进入 durable store，才能确认接受或判定为重复。
	// Redis 去重键不能先于落库成为 admission 结论：限流、数据库故障或进程退出
	// 都可能让 reservation 没有对应的 webhook_events 行，重投也就无法被恢复扫描器找回。
	if !s.connected() {
		return &ReceiveResult{Accepted: false, Reason: "persist unavailable"}, nil
	}
	if err := s.eventRepo.Create(ctx, evt); err != nil {
		// uni_webhook_events_event_id 唯一约束冲突 = 该事件已落库处理过。
		// 场景：Redis 去重仅 5 分钟 TTL，而 Telegram 对非 2xx 的重试窗口远超 5 分钟，
		// 长窗口重发会撞这里。必须按"重复事件"幂等放行（accepted=true），
		// 否则 accepted=false 会让 TG 无限重试同一 update。
		if repository.IsDuplicateKeyErr(err) {
			return &ReceiveResult{Accepted: true, Duplicate: true, EventID: payload.EventID}, nil
		}
		return &ReceiveResult{Accepted: false, Reason: "persist error: " + err.Error()}, nil
	}

	job := &webhookJob{
		event:   evt,
		raw:     req.Body,
		header:  req.Headers,
		source:  req.SourceIP,
		channel: req.Channel,
		account: req.AccountID,
		payload: payload,
	}

	if s.queue == nil {
		return &ReceiveResult{
			Accepted:  true,
			EventID:   payload.EventID,
			EventType: payload.EventType,
		}, nil
	}
	select {
	case s.queue <- job:
	default:
		return &ReceiveResult{
			Accepted:  false,
			QueueFull: true,
			Reason:    "queue full, please retry after a short delay",
			EventID:   payload.EventID,
			EventType: payload.EventType,
		}, nil
	}

	return &ReceiveResult{
		Accepted:  true,
		EventID:   payload.EventID,
		EventType: payload.EventType,
	}, nil
}

func insecureWebhookStartupError(appEnv, mode, ginMode, allowInsecure, allowInsecureTelegram string) error {
	if err := insecureEnvStartupError(
		"ALLOW_INSECURE_WEBHOOK", allowInsecure, appEnv, mode, ginMode,
		"该开关会跳过渠道 webhook 验签。请移除该环境变量，并为企业微信/飞书/Telegram 等"+
			"各渠道账号配置正确的 CallbackToken/AppSecret 后重启",
	); err != nil {
		return err
	}
	// Telegram 专用旁路与主开关同一口径收口：主开关在 WebhookService.Verify 入口兜底，
	// 这个键在 channelbot/telegram.VerifyWebhook 内层兜底，两层都必须过环境护栏，
	// 否则任何一侧漏检都能让"跳过验签"在生产姿态存活。
	return insecureEnvStartupError(
		"ALLOW_INSECURE_TELEGRAM_WEBHOOK", allowInsecureTelegram, appEnv, mode, ginMode,
		"该开关会跳过 Telegram 回调的 secret 校验。请移除该环境变量并为 telegram_accounts.webhook_secret 配置密钥后重启",
	)
}

// insecureEnvStartupError 单键的启动护栏判定：置 true 但环境未显式声明为开发 ⇒ 拒绝启动。
//
// 抽成单键函数是因为这类"跳过安全校验"的键会不断新增（ALLOW_INSECURE_WEBHOOK、
// ALLOW_INSECURE_TELEGRAM_WEBHOOK、MARKETING_WEBHOOK_ALLOW_INSECURE…），
// 每加一个键都要能独立护栏，同时不允许任何一键绕过整体判定。
func insecureEnvStartupError(key, value, appEnv, mode, ginMode, remedy string) error {
	if value != "true" {
		return nil
	}
	env := strings.ToLower(strings.TrimSpace(appEnv))
	if env == "" {
		env = strings.ToLower(strings.TrimSpace(mode))
	}
	if env == "" {
		// 未声明 APP_ENV/MODE 时按 GIN_MODE 判定，仍不明确则取生产姿态（与
		// config.IsDevelopmentEnv 同口径）：跳过验签的开关必须来自显式的开发意图。
		if strings.EqualFold(strings.TrimSpace(ginMode), "debug") {
			return nil
		}
		return errors.New(key + "=true 但环境未显式声明为开发：" +
			"请设置 APP_ENV=development（或 GIN_MODE=debug），或在生产环境移除该变量。" + remedy)
	}
	switch env {
	case "dev", "development", "debug", "test", "testing", "local":
		return nil
	default:
		return errors.New(key + "=true 禁止在非开发环境(APP_ENV/MODE=" + env + ")使用：" + remedy)
	}
}

var insecureWebhookGuardOnce sync.Once

// insecureWebhookAllowed 开发联调开关：显式置 true 才跳过渠道验签（受启动环境护栏约束）。
//
// 豁免范围严格限定为「该渠道账号压根没配密钥」；已配置密钥的账号无论开关如何
// 都走真实验签，否则这个开关就成了伪造签名的通用后门（审计 S-02）。
func insecureWebhookAllowed() bool {
	return os.Getenv("ALLOW_INSECURE_WEBHOOK") == "true"
}

// logInsecureWebhookBypass 给每一次豁免留痕，避免开发开关长期静默生效。
func logInsecureWebhookBypass(channel, accountID string, cause error) {
	logger.Warnf("[Webhook] %s 渠道密钥未配置(account=%s)，ALLOW_INSECURE_WEBHOOK=true 已启用，跳过本次验签 cause=%v",
		channel, accountID, cause)
}

func guardInsecureWebhookAtStartup() {
	insecureWebhookGuardOnce.Do(func() {
		// 护栏要拦的是常驻服务进程，不是 go test：判定只看 APP_ENV/MODE/GIN_MODE，
		// 而仓库 .env 里 GIN_MODE=release，用例又各自 t.Setenv(ALLOW_INSECURE_WEBHOOK)，
		// 于是"本进程第一个 NewWebhookService 来自哪个用例"决定整个测试二进制会不会
		// 被 logger.Fatalf 打死（结构化管道同语义 fail-fast）—— 全量跑绿、按 -run 过滤跑就只剩一行无声 FAIL。
		if runningUnderGoTest() {
			return
		}
		if err := insecureWebhookStartupError(
			os.Getenv("APP_ENV"), os.Getenv("MODE"), os.Getenv("GIN_MODE"),
			os.Getenv("ALLOW_INSECURE_WEBHOOK"), os.Getenv("ALLOW_INSECURE_TELEGRAM_WEBHOOK"),
		); err != nil {
			logger.Fatalf("[SECURITY] %v", err)
		}
	})
}

// runningUnderGoTest 只在 go test 的测试二进制里为真。
// 不能按可执行名后缀判断：生产进程被改名为 api.test 就会跳过启动期的
// 不安全 webhook 配置拦截（fail-fast 失效）。
func runningUnderGoTest() bool {
	return testing.Testing()
}

func (s *WebhookService) Verify(ctx context.Context, channel WebhookChannel, accountID string, body []byte, headers map[string]string, query map[string]string) (bool, error) {
	switch channel {
	case ChannelWeCom:
		token, aesKey, err := s.getWeComSecrets(ctx, accountID)
		if err != nil || token == "" {
			if insecureWebhookAllowed() {
				logInsecureWebhookBypass("wecom", accountID, err)
				return true, nil
			}
			return false, fmt.Errorf("wecom token missing: %w", err)
		}
		return verifyWeCom(token, aesKey, body, query)
	case ChannelWechat:

		token, _ := s.getWechatSecrets(ctx, accountID)
		if token == "" {
			// fail-closed：secret 未配置时拒绝验签（与其他渠道一致）。
			// 仅当显式 ALLOW_INSECURE_WEBHOOK=true（受启动环境护栏限制）才放行。
			if insecureWebhookAllowed() {
				logInsecureWebhookBypass("wechat", accountID, errors.New("callback token 未配置"))
				return true, nil
			}
			return false, fmt.Errorf("wechat 验签 secret 未配置 account=%s，已拒绝请求；请为该账号配置 CallbackToken", accountID)
		}
		return verifyWechat(token, body, headers), nil
	case ChannelDouyin:
		secret, serr := s.getAccountSecret(ctx, string(channel), accountID)
		if secret == "" {
			if insecureWebhookAllowed() {
				logInsecureWebhookBypass(string(channel), accountID, serr)
				return true, nil
			}
			return false, fmt.Errorf("%s webhook secret 未配置(account=%s)，已拒绝请求；开发放行需显式 ALLOW_INSECURE_WEBHOOK=true", channel, accountID)
		}
		// 官方口径（审计 §16.1 A 档原文）：sha1(client_secret ‖ 原始 body) 的 hex，
		// 放在 X-Douyin-Signature。此前这里用 HMAC-SHA256(secret, body)，与官方永不相等
		// ⇒ 真实回调 100% 被拒；而 verifyHMAC 的第二个参数 "Signature" 更不是抖音契约里的头。
		return verifyDouyinWebhook(secret, body, headers)
	case ChannelTiktok:
		secret, serr := s.getAccountSecret(ctx, string(channel), accountID)
		if secret == "" {
			if insecureWebhookAllowed() {
				logInsecureWebhookBypass(string(channel), accountID, serr)
				return true, nil
			}
			return false, fmt.Errorf("%s webhook secret 未配置(account=%s)，已拒绝请求；开发放行需显式 ALLOW_INSECURE_WEBHOOK=true", channel, accountID)
		}
		return verifyTiktokWebhook(secret, body, headers)
	case ChannelTelegram:

		secret := s.getTelegramWebhookSecret(ctx, accountID)
		if secret == "" {
			if insecureWebhookAllowed() {
				logInsecureWebhookBypass("telegram", accountID, errors.New("webhook_secret 未配置"))
				return true, nil
			}
			return false, errors.New("telegram webhook secret 未配置；开发放行需显式 ALLOW_INSECURE_WEBHOOK=true")
		}
		headerSecret := headers["X-Telegram-Bot-Api-Secret-Token"]
		if headerSecret == "" {
			headerSecret = headers["x-telegram-bot-api-secret-token"]
		}
		if headerSecret == "" {
			return false, errors.New("missing X-Telegram-Bot-Api-Secret-Token header")
		}
		return telegram.VerifyWebhook(secret, headerSecret), nil
	case ChannelQQ:
		secret := s.getQQWebhookSecret(ctx, accountID)
		if secret == "" {
			if insecureWebhookAllowed() {
				logInsecureWebhookBypass("qq", accountID, errors.New("BotSecret 未配置"))
				return true, nil
			}
			return false, errors.New("qq webhook secret 未配置（q.qq.com 管理端 BotSecret）")
		}
		sig := headers["X-Signature-Ed25519"]
		if sig == "" {
			sig = headers["X-Signature-ed25519"]
		}
		ts := headers["X-Signature-Timestamp"]
		if sig == "" || ts == "" {
			return false, errors.New("missing X-Signature-Ed25519/X-Signature-Timestamp header")
		}
		return qq.VerifySignature(secret, sig, ts, body), nil
	case ChannelSlack:
		acc := s.slackAccount(ctx, accountID)
		secret := ""
		if acc != nil {
			secret = acc.SigningSecret
		}
		if secret == "" {
			if insecureWebhookAllowed() {
				logInsecureWebhookBypass("slack", accountID, errors.New("SigningSecret 未配置"))
				return true, nil
			}
			return false, errors.New("slack signing_secret 未配置；开发放行需显式 ALLOW_INSECURE_WEBHOOK=true")
		}
		// 租户绑定：v0 签名只认证 Slack app，team_id 才指向具体 workspace。
		// 多工作区安装共用 signing secret 时，不比对 team_id 就等于任何持有一条
		// 账号回调 URL 的人都能把载荷投进别人的租户。空 team_id 无法自证归属，拒。
		env, perr := slack.ParseEnvelope(body)
		if perr != nil {
			return false, fmt.Errorf("slack payload: %w", perr)
		}
		if acc == nil || acc.TeamID == "" {
			logger.Errorf("[Webhook] slack 账号 %s 未配置 team_id，拒绝回调（无法绑定 workspace）", accountID)
			return false, errors.New("slack team_id 未配置，无法校验回调归属")
		}
		if !env.MatchesTeam(acc.TeamID) {
			logger.Errorf("[Webhook] slack team_id 不匹配 account=%s payload_team=%q want=%q",
				accountID, env.TeamID, acc.TeamID)
			return false, errors.New("slack team_id 与回调账号不一致")
		}
		return VerifySlack(secret, body, headers), nil
	case ChannelOneBot:
		acc := s.oneBotAccount(ctx, accountID)
		token := ""
		if acc != nil {
			token = acc.AccessToken
		}
		if token == "" {
			if insecureWebhookAllowed() {
				logInsecureWebhookBypass("onebot", accountID, errors.New("AccessToken 未配置"))
				return true, nil
			}
			return false, errors.New("onebot access_token 未配置；开发放行需显式 ALLOW_INSECURE_WEBHOOK=true")
		}
		return VerifyOneBot(token, headers, query), nil
	case ChannelWeComCS:
		acc := s.wecomCSAccount(ctx, accountID)
		token := ""
		if acc != nil {
			token = acc.Token
		}
		if token == "" {
			if insecureWebhookAllowed() {
				logInsecureWebhookBypass("wecomcs", accountID, errors.New("token 未配置"))
				return true, nil
			}
			return false, errors.New("wecomcs token 未配置；开发放行需显式 ALLOW_INSECURE_WEBHOOK=true")
		}
		return VerifyWeComCS(token, body, query), nil
	case ChannelWeCombBot:
		acc := s.wecombotAccount(ctx, accountID)
		token := ""
		if acc != nil {
			token = acc.Token
		}
		if token == "" {
			if insecureWebhookAllowed() {
				logInsecureWebhookBypass("wecombot", accountID, errors.New("token 未配置"))
				return true, nil
			}
			return false, errors.New("wecombot token 未配置；开发放行需显式 ALLOW_INSECURE_WEBHOOK=true")
		}
		return VerifyWeCombBot(token, body, query), nil
	case ChannelCustom:
		acc := s.customAccount(ctx, accountID)
		secret := ""
		if acc != nil {
			secret = acc.Secret
		}
		if secret == "" {
			if insecureWebhookAllowed() {
				logInsecureWebhookBypass("custom", accountID, errors.New("secret 未配置"))
				return true, nil
			}
			return false, errors.New("custom secret 未配置；开发放行需显式 ALLOW_INSECURE_WEBHOOK=true")
		}
		return VerifyCustom(secret, body, headers, time.Now()), nil
	case ChannelFeishu:

		secret, _ := s.getAccountSecret(ctx, string(channel), accountID)
		if secret == "" {

			secret = s.getFeishuEncryptKey(ctx, accountID)
		}
		if secret == "" {
			// 未配 Encrypt Key ⇒ 飞书以明文推送且不发 X-Lark-Signature。
			// 此时唯一的来源凭证是事件体自带的 Verification Token
			// （v2.0 在 header.token、v1.0 在顶层 token），必须逐位比对，
			// 不得整段放行（审计 S-01：原实现在此 return true 是 fail-open）。
			vtoken := s.getFeishuVerificationToken(ctx, accountID)
			if vtoken == "" {
				if insecureWebhookAllowed() {
					logInsecureWebhookBypass("feishu", accountID, errors.New("encrypt_key 与 verification_token 均未配置"))
					return true, nil
				}
				return false, errors.New("feishu encrypt_key 与 verification_token 均未配置，无法验签；请为该账号配置 Verification Token")
			}
			return feishuPlaintextTokenMatches(vtoken, body), nil
		}
		return verifyFeishu(secret, body, headers), nil
	case ChannelKuaishou, ChannelXiaohongshu, ChannelXianyu,
		ChannelJD, ChannelBilibili, ChannelWeibo, ChannelPersonalWX:
		secret, serr := s.getAccountSecret(ctx, string(channel), accountID)
		if secret == "" {
			if insecureWebhookAllowed() {
				logInsecureWebhookBypass(string(channel), accountID, serr)
				return true, nil
			}
			return false, fmt.Errorf("%s webhook secret 未配置(account=%s)，已拒绝请求；开发放行需显式 ALLOW_INSECURE_WEBHOOK=true", channel, accountID)
		}
		return verifyHMAC(secret, body, headers, "X-Signature", "Signature", "X-Hub-Signature-256"), nil
	case ChannelWhatsapp:
		// 租户绑定（审计 S054-01）：X-Hub-Signature-256 认证的是 Meta App，不是
		// 目标号码。同一个 App 下多个商户号码共用 App Secret 时，仅凭签名无法
		// 判断回调属于哪个租户。这里先按载荷 metadata.phone_number_id 反查账号，
		// 要求它与回调 URL 的 account_id 是同一行，再优先用该账号自己的 AppSecret。
		//
		// 解析发生在验签之前是刻意为之：不知道目标账号就选不出该用哪把密钥。
		// 解析结果在签名通过前不被信任、也不产生任何副作用；body 已由 service.ReadAll
		// 限制在 2MB 内。错误对调用方保持笼统，细节只落日志，避免匿名探测号码归属。
		ev, perr := whatsapp.ParseWebhook(body)
		if perr != nil {
			return false, errors.New("whatsapp payload 无法解析")
		}
		phoneID, ok := ev.PrimaryPhoneNumberID()
		if !ok {
			logger.Warnf("[Webhook] whatsapp account=%s 载荷缺少 metadata.phone_number_id，拒绝", accountID)
			return false, errors.New("whatsapp webhook 缺少目标号码，无法绑定账号")
		}
		if !ev.MatchesPhoneNumber(phoneID) {
			logger.Errorf("[Webhook] whatsapp account=%s 载荷携带多个目标号码，拒绝（首个=%s）", accountID, phoneID)
			return false, errors.New("whatsapp webhook 目标号码不一致")
		}
		waAcc := s.waAccountByPhoneNumber(ctx, phoneID)
		if waAcc == nil {
			logger.Errorf("[Webhook] whatsapp 目标号码 %s 无对应账号（回调 account=%s），拒绝", phoneID, accountID)
			return false, errors.New("whatsapp webhook 目标号码未知")
		}
		boundID := strconv.FormatUint(uint64(waAcc.ID), 10)
		if boundID != accountID {
			logger.Errorf("[Webhook] whatsapp 目标号码 %s 属于 account=%s，与回调 URL account=%s 不一致，拒绝",
				phoneID, boundID, accountID)
			return false, errors.New("whatsapp webhook 目标号码与回调账号不一致")
		}
		secret := waAcc.AppSecret
		if secret == "" {
			// 兼容历史配置：per-account AppSecret 未填时退回 integration_accounts 的平台密钥。
			// 归属绑定已由上面的 account 行比对完成，共享密钥不再独自决定租户。
			secret, _ = s.getAccountSecret(ctx, string(channel), accountID)
		}
		if secret == "" {
			if insecureWebhookAllowed() {
				logInsecureWebhookBypass("whatsapp", accountID, errors.New("app secret 未配置"))
				return true, nil
			}
			return false, errors.New("whatsapp app secret 未配置；开发放行需显式 ALLOW_INSECURE_WEBHOOK=true")
		}
		return whatsapp.VerifyWebhook(secret, body, headers["X-Hub-Signature-256"]), nil
	default:
		secret, serr := s.getAccountSecret(ctx, string(channel), accountID)
		if secret == "" {
			if insecureWebhookAllowed() {
				logInsecureWebhookBypass(string(channel), accountID, serr)
				return true, nil
			}
			return false, errors.New("webhook secret 未配置(channel=" + string(channel) + ")；开发环境请显式设置 ALLOW_INSECURE_WEBHOOK=true")
		}
		return verifyHMAC(secret, body, headers, "X-Signature", "Signature", "X-Hub-Signature-256"), nil
	}
}

// feishuPlaintextTokenMatches 校验飞书明文事件的 Verification Token。
// 官方布局：v2.0 schema 的 token 在 header.token，v1.0 在顶层 token；
// 常量时间比对，缺 token / 不匹配 / 非 JSON 一律不通过。
func feishuPlaintextTokenMatches(verificationToken string, body []byte) bool {
	if verificationToken == "" {
		return false
	}
	var probe struct {
		Token  string `json:"token"`
		Header struct {
			Token string `json:"token"`
		} `json:"header"`
	}
	if err := json.Unmarshal(body, &probe); err != nil {
		return false
	}
	got := probe.Header.Token
	if got == "" {
		got = probe.Token
	}
	if got == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(verificationToken)) == 1
}

func verifyFeishu(encryptKey string, body []byte, headers map[string]string) bool {
	if encryptKey == "" {
		return false
	}
	sig := headers["X-Lark-Signature"]
	if sig == "" {
		sig = headers["x-lark-signature"]
	}
	ts := headers["X-Lark-Timestamp"]
	if ts == "" {
		ts = headers["x-lark-timestamp"]
	}
	nonce := headers["X-Lark-Nonce"]
	if nonce == "" {
		nonce = headers["x-lark-nonce"]
	}
	if sig == "" || ts == "" || nonce == "" {
		return false
	}
	h := sha256.New()
	h.Write([]byte(encryptKey + ts + nonce))
	h.Write(body)
	expected := base64.StdEncoding.EncodeToString(h.Sum(nil))
	return subtle.ConstantTimeCompare([]byte(sig), []byte(expected)) == 1
}

func verifyHMAC(secret string, body []byte, headers map[string]string, headerNames ...string) bool {
	if secret == "" {
		return false
	}
	var sig string
	for _, h := range headerNames {
		if v := headers[h]; v != "" {
			sig = v
			break
		}
	}
	if sig == "" {
		return false
	}
	sig = strings.TrimPrefix(sig, "sha256=")
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	expected := hex.EncodeToString(mac.Sum(nil))
	return subtle.ConstantTimeCompare([]byte(sig), []byte(expected)) == 1
}

// tiktokSignatureHeader 是 TikTok 官方回调携带签名的请求头名。
// 注意 Go 的 textproto 规范化会把它写成 Tiktok-Signature，所以查头一律走
// headerFold，不能按字面量直取。
const tiktokSignatureHeader = "TikTok-Signature"

// verifyTiktokWebhook 按官方契约校 TikTok 事件回调。
//
// 官方原文（https://developers.tiktok.com/doc/webhooks-verification）：签名放在
// `TikTok-Signature` 头里，值是逗号分隔的 `t=<timestamp>,s=<signature>`；
// `signed_payload` = 时间戳字符串 + `.` + 请求体原始 JSON；
// 摘要 = HMAC-SHA256(client_secret, signed_payload) 的 hex。
//
// 审计 D-04 修的是「形似可用实则整条死路」：此前 tiktok 与抖音共用 verifyHMAC，
// 只签 body、不带 timestamp、也不查这个头 —— 真实回调 100% 验不过，
// 而 HTTP 层回的是普通 400，看不出是契约不符。这里把结构缺失与摘要不符分开报错，
// 缺头/缺段这类配置问题能直接在响应 reason 里暴露出来（同批A 的白名单教训：
// 控制器不转发该头时，service 层单测再绿也测不到）。
//
// 刻意不加时间戳新鲜度窗：官方只说「自行判断差值是否可接受」，未给数值（§6），
// 无依据的窗口会误杀渠道方对同一条事件的合法重投；重投由 S-04 的官方事件键兜底。
func verifyTiktokWebhook(secret string, body []byte, headers map[string]string) (bool, error) {
	sig, ts, err := parseTiktokSignature(headerFold(headers, tiktokSignatureHeader))
	if err != nil {
		return false, err
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts))
	mac.Write([]byte("."))
	mac.Write(body)
	expected := hex.EncodeToString(mac.Sum(nil))
	return subtle.ConstantTimeCompare([]byte(sig), []byte(expected)) == 1, nil
}

// parseTiktokSignature 拆 `t=<ts>,s=<sig>`。两段都必须存在且时间戳为纯数字，
// 否则无法复原被签字符串 —— 结构问题必须报错，不能静默判「签名不对」。
func parseTiktokSignature(header string) (sig, ts string, err error) {
	if header == "" {
		return "", "", fmt.Errorf("missing %s header", tiktokSignatureHeader)
	}
	for _, part := range strings.Split(header, ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		switch strings.TrimSpace(k) {
		case "t":
			ts = strings.TrimSpace(v)
		case "s":
			sig = strings.TrimSpace(v)
		}
	}
	if ts == "" || sig == "" {
		return "", "", fmt.Errorf("%s 必须同时带 t=<timestamp> 与 s=<signature>，got %q", tiktokSignatureHeader, header)
	}
	if _, convErr := strconv.ParseInt(ts, 10, 64); convErr != nil {
		return "", "", fmt.Errorf("%s 的 t= 段不是数字时间戳: %q", tiktokSignatureHeader, ts)
	}
	return sig, ts, nil
}

// douyinSignatureHeader 是抖音开放平台回调携带签名的请求头名。
// 同 tiktok：HTTP 层会把头名规范化成 X-douyin-signature，取值必须走 headerFold。
const douyinSignatureHeader = "X-Douyin-Signature"

// verifyDouyinWebhook 按官方契约校抖音 dop 事件回调。
//
// 官方原文（developer.open-douyin.com/docs/resource/zh-CN/dop/develop/webhooks/summarize）：
// 「抖音服务端会将应用的(client secret + 消息体)使用 sha1 哈希作为 X-Douyin-Signature
// header 的 value」，并给出 go 实现 h.Write(clientSecret); h.Write(body);
// fmt.Sprintf("%x", h.Sum(nil)) —— 即 hex(sha1(client_secret ‖ 原始 body))。
//
// 这里的 sha1 不是「我们挑选的哈希」，而是渠道方规定的被签摘要；换成更"强"的算法
// 不会更安全，只会让 100% 的真实回调验不过（审计 D-04 的同一失效模式：形似可用、
// 实则整条死路）。缺头单独报错而非返回 false，配置问题才能直接出现在响应 reason 里。
func verifyDouyinWebhook(secret string, body []byte, headers map[string]string) (bool, error) {
	sig := headerFold(headers, douyinSignatureHeader)
	if sig == "" {
		return false, fmt.Errorf("missing %s header", douyinSignatureHeader)
	}
	return subtle.ConstantTimeCompare([]byte(sig), []byte(douyinSignature(secret, body))) == 1, nil
}

// douyinSignature 官方被签字符串：client_secret 直接前置拼接原始 body，无分隔符、无时间戳。
// SHA-1 由抖音开放平台回调协议强制规定，非本项目自选；换 SHA-256 会 100% 验签失败。
func douyinSignature(secret string, body []byte) string {
	signed := make([]byte, 0, len(secret)+len(body))
	signed = append(signed, secret...)
	signed = append(signed, body...)
	sum := protocolhash.LegacyProtocolSHA1(signed)
	return hex.EncodeToString(sum[:])
}

// headerFold 在头 map 里按大小写不敏感取值：调用方可能是 HTTP 层（键为 Go 规范形
// 式 Tiktok-Signature），也可能是直接构造 map 的内部调用方（键为官方拼写）。
func headerFold(headers map[string]string, name string) string {
	if v := headers[name]; v != "" {
		return v
	}
	for k, v := range headers {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

// 审计 D-04 对快手/小红书/闲鱼/custom 的处置：这几家**没有可引用的服务端回调
// 验签契约**（§3.8：快手无客服私信 API、小红书无公开私信 API、闲鱼无任何公开 API），
// 且自 D-03 起通用 webhook 路由已在 Receive 入口按能力表把它们拒掉，下面的
// verifyHMAC 分支从 HTTP 侧不可达（Verify 的唯一生产调用点是 Receive）。
// 因此这里保留通用 HMAC 作为「将来真的接入时的占位口径」，但不得据其声称已按
// 官方验签收口 —— 网上流传的 kwaisign=MD5(body+secret) 只找到支付/非回调出处，
// 未取到可引用原文，按 §6 记为缺口，不照抄进代码。

type ParsedPayload struct {
	EventID   string         `json:"event_id"`
	EventType string         `json:"event_type"`
	Sender    string         `json:"sender,omitempty"`
	Content   string         `json:"content,omitempty"`
	ChatID    string         `json:"chat_id,omitempty"`
	Extra     map[string]any `json:"extra,omitempty"`
}

func (s *WebhookService) ParsePayload(ctx context.Context, channel WebhookChannel, body []byte) (*ParsedPayload, error) {
	switch channel {
	case ChannelSlack:
		return parseSlackPayload(body)
	case ChannelOneBot:
		return parseOneBotPayload(body)
	case ChannelCustom:
		// 固定契约优先；旧的自有系统报文（event_id/content/sender 顶层键）
		// 仍走通用别名解析，避免升级后存量对接方全部解析失败。
		if p, err := parseCustomPayload(body); err == nil {
			return p, nil
		}
	case ChannelWeCombBot:
		// 回调体是密文，通用字段只能从外层信封取；真正解析在 dispatch 解密后。
		return &ParsedPayload{Extra: map[string]any{}}, nil
	}
	raw, err := webhookEnvelopeMap(channel, body)
	if err != nil {
		return nil, err
	}
	p := &ParsedPayload{Extra: raw}
	p.EventID = getString(raw, "event_id", "EventID", "msg_id", "MsgId")
	p.EventType = getString(raw, "event_type", "EventType", "event", "Event", "type", "Type", "msg_type", "MsgType")
	p.Sender = getString(raw, "from_user", "FromUserName", "sender", "sender_id", "from")
	p.Content = getString(raw, "content", "text", "Text", "Content", "message")
	p.ChatID = getString(raw, "chat_id", "ChatID", "conversation_id", "to_user", "ToUserName")
	return p, nil
}

// webhookEnvelopeMap 按渠道把回调外壳解成 map。除企微外一律 JSON（现状不变）；
// 企微额外认官方 <xml> 外壳（审计 N-08）：此前这里 json.Unmarshal 失败会让 Receive
// 直接返回 "parse error"，加密回调在**验签之前**就 400，整个渠道的 XML 形态进不来。
func webhookEnvelopeMap(channel WebhookChannel, body []byte) (map[string]any, error) {
	if channel == ChannelWeCom || channel == ChannelWeComCS {
		if m := wecomEnvelopeMap(body); m != nil {
			return m, nil
		}
		return nil, fmt.Errorf("%s body is neither JSON nor <xml> envelope", channel)
	}
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

// ToUnifiedMessage 转成统一消息
func (s *WebhookService) ToUnifiedMessage(ctx context.Context, channel WebhookChannel, accountID string, p *ParsedPayload) *model.UnifiedMessage {
	return &model.UnifiedMessage{
		MessageID:   s.genMessageID(ctx, channel, accountID, p),
		Platform:    model.Platform(channel),
		AccountID:   accountID,
		ChatID:      p.ChatID,
		SenderID:    p.Sender,
		Content:     p.Content,
		ContentType: model.MessageTypeText,
		RawData:     "",
		Status:      model.MessageStatusPending,
	}
}

func (s *WebhookService) handleJob(ctx context.Context, job *webhookJob) {
	channel := job.channel
	if channel == "" {
		channel = WebhookChannel(job.event.Platform)
	}
	payload := job.payload
	if payload == nil {
		var err error
		payload, err = s.ParsePayload(ctx, channel, job.raw)
		if err != nil {
			logger.Errorf("[Webhook] 处理失败 event=%s: %v", job.event.EventID, err)
			return
		}
	}

	dispatchFn := s.dispatchToChannel
	if s.dispatchChannelFn != nil {
		dispatchFn = s.dispatchChannelFn
	}
	hubMsg, tgExtra, dispatchErr := dispatchFn(ctx, channel, job.account, payload, job.raw, job.header)
	if errors.Is(dispatchErr, ErrWebhookInboundNotWired) {
		// 只有改造前入库的旧事件行会走到这里（Receive 已按能力表拒绝新请求）。
		// 不能再往下写 unified_messages：那等于把一条没人能处理的消息记成"已收到"，
		// 收件箱看得到、永远没人回复；就地标记处理完，让恢复扫描器不再重投。
		s.markProcessed(ctx, job.event)
		return
	}
	if dispatchErr != nil {
		// FA-CHANNEL-03：权威入站（适配器/入站仓储）失败 = 可恢复状态。
		// 绝不能走到末尾 markProcessed：那样事件进入"已处理"，message_hub/AI 链却没完成，
		// 恢复扫描器不再重投，客户消息永久丢失。
		//
		// legacy unified_messages 只作"适配器报错、消息仍要留痕"的旁路（写失败仍重试），
		// 它不能冒充"权威入站已确认"：留痕成功也保持 processed=false，交由恢复扫描重投。
		// 重投时入站幂等（hub 按官方 msg_id 收敛、legacy 按唯一键去重），恢复后
		// 权威 message_hub / 会话 / AI 派工各恰好一次，legacy 行不单作完成凭据。
		logger.Errorf("[Webhook] dispatch %s failed event=%s, 保持未处理待恢复重投: %v", channel, job.event.EventID, dispatchErr)
		um := s.ToUnifiedMessage(ctx, channel, job.account, payload)
		if um.AccountID == "" {
			um.AccountID = job.event.EventID
		}
		if err := s.dispatchToUnified(ctx, um); err != nil {
			// 留痕本身失败不改变"可恢复"结论：事件仍未处理，恢复重投会再次尝试。
			logger.Errorf("[Webhook] dispatch 失败后的 legacy 留痕也失败 event=%s: %v", job.event.EventID, err)
		}
		return
	}

	if hubMsg == nil {
		// 有适配器的渠道、且分发无错，这次仍没产出 hub 行 = 非消息类事件
		// （授权/关注/撤回…），这是明确的"确认跳过"结果类型，与分发失败严格区分：
		// 前者 markProcessed（无需重投），后者保持未处理（待恢复重投）。
		logger.Infof("[Webhook] skip non-message event channel=%s event=%s", channel, job.event.EventID)
		s.markProcessed(ctx, job.event)
		return
	}

	um := s.ToUnifiedMessage(ctx, channel, job.account, payload)
	if um.AccountID == "" {
		um.AccountID = job.event.EventID
	}
	if err := s.dispatchToUnified(ctx, um); err != nil {
		s.retryWithBackoff(ctx, job, payload, err)
		return
	}

	triggerAI := hubMsg != nil && s.shouldTriggerAI(ctx, channel, job.account)
	// QQ 渠道 AI 触发已由 dispatchQQ → Ingress（aiTrigger=webhookSvc.TriggerInboundAI）
	// 完成，这里不再走 triggerSalesEngine，避免同一事件双触发 AI（双重回复）。
	if channel == ChannelTelegram && tgExtra != nil && tgExtra.GateHandled {
		if tgExtra.GateMuted {
			logger.Infof("[Webhook] TG 群门控互锁：发言人未通过验证，不触发 AI event=%s chat=%s sender=%s",
				job.event.EventID, payload.ChatID, payload.Sender)
		}
		triggerAI = false // /start 网关验证已消费 / 门控群未验证成员发言
	}
	if triggerAI && channel != ChannelQQ {
		// Telegram 群消息：先把 @mention/商机 元信息塞进 ctx → 让 sendOutbound 能 @mention 原发言人
		aiCtx := ctx
		if channel == ChannelTelegram && hubMsg.IsGroup && tgExtra != nil {
			aiCtx = TelegramReplyMetaToContext(ctx, &TelegramReplyMeta{
				FromUsername:  tgExtra.FromUsername,
				FromName:      tgExtra.FromName,
				FromUserID:    tgExtra.FromUserID,
				ReplyToMsgID:  tgExtra.ReplyToMsgID,
				TriggerReason: tgExtra.TriggerReason,
			})
		}

		if channel != ChannelTelegram || !hubMsg.IsGroup {
			s.triggerSalesEngine(aiCtx, channel, job.account, payload, hubMsg)
		} else {
			mentioned := tgExtra != nil && tgExtra.Mentioned
			newOpp := tgExtra != nil && tgExtra.NewOpportunity
			verifiedSpeaker := tgExtra != nil && tgExtra.SpeakerVerified
			if tgGroupShouldTriggerAI(mentioned, newOpp, verifiedSpeaker,
				func() bool { return s.tgLeadOutreachAllowed(ctx, job.account, payload.ChatID, payload.Sender) },
				job.event.EventID, payload.ChatID, payload.Sender, hubMsg.MsgType, hubMsg.Content) {
				s.triggerSalesEngine(aiCtx, channel, job.account, payload, hubMsg)
			}
		}
	}

	s.markProcessed(ctx, job.event)
}

func (s *WebhookService) dispatchToChannel(ctx context.Context, channel WebhookChannel, accountID string, p *ParsedPayload, raw []byte, headers map[string]string) (*model.MessageHub, *tgDispatchExtra, error) {
	switch channel {
	case ChannelWeCom:
		hub, err := s.dispatchWeCom(ctx, accountID, p, raw, headers)
		return hub, nil, err
	case ChannelWhatsapp:
		hub, err := s.dispatchWhatsApp(ctx, accountID, p, raw)
		return hub, nil, err
	case ChannelTelegram:
		return s.dispatchTelegram(ctx, accountID, p, raw)
	case ChannelQQ:
		hub, err := s.dispatchQQ(ctx, accountID, p, raw)
		return hub, nil, err
	case ChannelFeishu:
		hub, err := s.dispatchFeishu(ctx, accountID, p, raw)
		return hub, nil, err
	case ChannelDouyin, ChannelTiktok:
		return s.dispatchDouyin(ctx, channel, accountID, p, raw)
	case ChannelSlack:
		hub, err := s.dispatchSlack(ctx, accountID, p, raw)
		return hub, nil, err
	case ChannelOneBot:
		hub, err := s.dispatchOneBot(ctx, accountID, p, raw)
		return hub, nil, err
	case ChannelWeCombBot:
		hub, err := s.dispatchWeCombBot(ctx, accountID, p, raw)
		return hub, nil, err
	case ChannelCustom:
		hub, err := s.dispatchCustom(ctx, accountID, p, raw)
		return hub, nil, err
	case ChannelWeComCS:
		hub, err := s.dispatchWeComCS(ctx, accountID, p, raw)
		return hub, nil, err
	default:
		// 原先这里是静默 return nil, nil, nil：事件已被 Receive 收下并回 200，
		// 却没有任何适配器处理它（审计 D-03）。能力表漏配必须报出来，不能靠人翻日志。
		logger.Errorf("[Webhook] 渠道 %s 无入站适配器，事件未处理 account=%s：能力表 webhookInboundCapable 与 dispatchToChannel 分支已漂移",
			channel, accountID)
		return nil, nil, fmt.Errorf("%w: %s", ErrWebhookInboundNotWired, channel)
	}
}
