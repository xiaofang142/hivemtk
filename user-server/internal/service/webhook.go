package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelbus"
	"hivemtk-user/internal/pkg/tenant"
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

	// platformMappings 渠道账号 → 平台账号表的身份换算口。
	//
	// 回调 URL 里的那段数字是**平台表主键**（取凭据用它），而识别码解析出来的是
	// channel_accounts.id，两者不是同一个标识。识别码成为唯一权威身份后，
	// 所有「按账号取凭据」的地方都必须先经这张表换算，不能拿同号账号顶替。
	platformMappings repository.PlatformChannelAccountRepository

	// 025 平台批账号仓储：每个平台一张表（见 model/im_platforms.go）。
	wecomCSRepo  *repository.WeComCSAccountRepository
	onebotRepo   oneBotAccountRepo
	slackRepo    *repository.SlackAccountRepository
	wecombotRepo *repository.WeCombBotAccountRepository
	customRepo   *repository.CustomAccountRepository

	// wecomcs 客服增量拉取器（token 缓存 + 游标续拉），惰性构造。
	wecomcs *wecomCSMessagePuller

	// onebotWS 反向 WS 连接表（account_id → conn）；nil = 未启用反向 WS。
	onebotWS *OneBotWSManager

	// slackAPIBase 覆盖 Slack Web API 基址。生产为空（走 api.slack.com）；
	// 仅测试用 SetSlackAPIBaseForTest 指向 httptest 假平台。
	slackAPIBase string

	messageHubRepo *repository.MessageHubRepository
	inboxConvRepo  *repository.InboxConversationRepository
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

	// integrations 渠道 service 构造工厂（E-4：见 webhookIntegrations 注释）。
	integrations webhookIntegrations

	salesEngine       *SalesEngine
	smartOrchestrator *SmartCSOrchestrator

	agentBindingSvc    *ChannelAgentBindingService
	messageGate        *AccountMessageGate
	replyAuthorization ReplyAuthorizationService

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
		platformMappings:        repository.NewPlatformChannelAccountRepository(),
		wecomCSRepo:             repository.NewWeComCSAccountRepository(),
		onebotRepo:              repository.NewOneBotAccountRepository(),
		slackRepo:               repository.NewSlackAccountRepository(),
		wecombotRepo:            repository.NewWeCombBotAccountRepository(),
		customRepo:              repository.NewCustomAccountRepository(),
		messageHubRepo:          messageHubRepo,
		replyAuthorization:      NewReplyAuthorizationServiceDefault(),
		inboxConvRepo:           inboxConvRepo,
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

	// 稍后投递回调）。该回调随缓冲一起删除——缓冲的 delayed 分支不可达，回调实为
	// 死代码；留着它还等于在 handleJob 之外悄悄开了第二条 WhatsApp 派发+AI 触发路径。

	return s
}

func (s *WebhookService) SetIngressSvc(ingress *InboxIngressService) {
	if ingress != nil {
		s.ingressSvc = ingress
		ingress.replyAuthorization = s.replyAuthorization
		if s.leadDiscoverySvc != nil {
			ingress.SetLeadDiscoveryGate(s.leadDiscoverySvc)
		}
	}
}

func (s *WebhookService) SetReplyAuthorizationService(service ReplyAuthorizationService) {
	if s != nil && service != nil {
		s.replyAuthorization = service
		if s.ingressSvc != nil {
			s.ingressSvc.replyAuthorization = service
		}
	}
}

// SetConversationDispositionService 注入逐消息处置台账；nil 视为不注入。
func (s *WebhookService) SetConversationDispositionService(svc *ConversationDispositionService) {
	if s != nil && svc != nil {
		s.dispositionSvc = svc
	}
}

// SetLeadDiscovery 注入线索发掘出口（P0-c 装配点用；nil 视为不注入）。
// 与 InboxIngressService.SetLeadDiscoveryGate 同一个实例：渠道经 ingress 落 hub 后
// 由持久化出口统一触发 Process，不再从渠道内存 hub 重复 Enqueue。
func (s *WebhookService) SetLeadDiscovery(svc *LeadDiscoveryService) {
	if s != nil && svc != nil {
		s.leadDiscoverySvc = svc
		if s.ingressSvc != nil {
			s.ingressSvc.SetLeadDiscoveryGate(svc)
		}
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

// PlatformAccountIDFor 把识别码解析出的 channel_accounts.id 换算成平台表主键。
//
// 只对「账号 ID 指向平台表」的渠道有意义（见 service.platformAccountChannels）。
// 桥接族（抖音/小红书…）没有平台表，调用方不应走到这里 —— 传进来会因无映射行
// 返回 ErrPlatformAccountUnmapped，这是期望的显式失败。
//
// 这里刻意不做「同号兜底」：channel_accounts.id 与平台表 id 没有任何必然关系，
// 历史上直接互用只在两者恰好相等时成立，错位就会用 A 的密钥验 B 的回调。
func (s *WebhookService) PlatformAccountIDFor(ctx context.Context, channel WebhookChannel, channelAccountID uint) (uint, error) {
	if s == nil || s.platformMappings == nil {
		return 0, repository.ErrChannelStoreUnavailable
	}
	if channelAccountID == 0 {
		return 0, repository.ErrPlatformAccountUnmapped
	}
	return s.platformMappings.PlatformAccountIDFor(ctx, string(channel), channelAccountID)
}

// CallbackAccountID 把「识别码解析出的渠道账号 ID」换算成下游 dispatch* 要用的账号 ID。
//
// 两条分支，按渠道性质决定，不做同号猜测：
//   - 官方 API 族（飞书/企微/TG/WA/QQ/钉钉/公众号…，见 platformAccountChannels）：
//     下游按平台表主键取凭据，必须经映射表换算；没有映射行就 fail-closed。
//   - 桥接族与自建 webhook（抖音/小红书/onebot 之外的 bridge 渠道、custom）：
//     下游本来就用 channel_accounts.id，原样返回。
func (s *WebhookService) CallbackAccountID(ctx context.Context, channel WebhookChannel, channelAccountID uint) (uint, error) {
	if channelAccountID == 0 {
		return 0, ErrChannelIdentityUnresolved
	}
	if !IsPlatformAccountChannel(string(channel)) {
		return channelAccountID, nil
	}
	return s.PlatformAccountIDFor(ctx, channel, channelAccountID)
}

// SetPlatformMappingsForTest 注入映射仓储（仅测试用）。
//
// 生产装配在 NewWebhookService 里完成；零值构造的 WebhookService 拿不到它，
// 需要伪造换算链路的用例用它补上，而不是绕过换算直接同号兜底。
func (s *WebhookService) SetPlatformMappingsForTest(repo repository.PlatformChannelAccountRepository) {
	s.platformMappings = repo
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
	_, err := a.handleIngressMessageWithResult(ctx, event)
	return err
}

// 保留 concrete ingress 的幂等/拒绝结果，供渠道决定是否应继续产生副作用。
func (a webhookIngressAdapter) handleIngressMessageWithResult(ctx context.Context, event *model.MessageEvent) (*InboxIngressResult, error) {
	var result *InboxIngressResult
	var err error
	if a.pipeline != nil {
		err = a.pipeline.HandleIngressMessage(ctx, event)
	} else if a.svc != nil {
		result, err = a.svc.HandleIngressMessage(ctx, event)
	} else {
		return nil, nil
	}
	if err != nil && (errors.Is(err, ErrMessageHubIdempotent) || repository.IsDuplicateKeyErr(err)) {
		return &InboxIngressResult{Accepted: true, Duplicate: true}, nil
	}
	return result, err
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
	SchemaVersion string `json:"schema_version"`
	EventID       string `json:"event_id"`
	Status        string `json:"status"`
	Reason        string `json:"reason,omitempty"`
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
	a.SchemaVersion = channelbus.SchemaVersion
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
	ChannelKuaishou:                           "快手无官方客服/私信服务端回调，入站只走浏览器桥 POST /api/channelbus/gateway",
	ChannelXiaohongshu:                        "小红书无公开服务端回调，入站只走浏览器桥 POST /api/channelbus/gateway",
	ChannelXianyu:                             "闲鱼无任何公开 API，入站只走浏览器桥 POST /api/channelbus/gateway",
	ChannelJD:                                 "京东无公开私信回调，入站只走浏览器桥 POST /api/channelbus/gateway",
	ChannelBilibili:                           "B站无公开私信回调，入站只走浏览器桥 POST /api/channelbus/gateway",
	ChannelWeibo:                              "微博无公开私信回调，入站只走浏览器桥 POST /api/channelbus/gateway",
	ChannelPersonalWX:                         "个人微信无公开服务端回调，入站走桌面伴生 POST /api/channelbus/gateway（伴生为外部工程）",
	WebhookChannel(model.ChannelPDD):          "拼多多无公开私信回调，入站只走浏览器桥 POST /api/channelbus/gateway",
	WebhookChannel(model.ChannelTaobao):       "淘宝/天猫无公开服务端回调，入站只走浏览器桥 POST /api/channelbus/gateway（千牛网页接待中心）",
	WebhookChannel(model.ChannelDouyinShop):   "抖店飞鸽无公开服务端回调，入站只走浏览器桥 POST /api/channelbus/gateway（im.jinritemai.com）",
	WebhookChannel(model.ChannelKuaishouShop): "快手小店无公开服务端回调，入站只走浏览器桥 POST /api/channelbus/gateway（im.kwaixiaodian.com 快语）",
	WebhookChannel(model.ChannelShopee):       "Shopee Chat API 未获工单批准前，入站只走浏览器桥 POST /api/channelbus/gateway（Seller Centre Webchat）",
	WebhookChannel(model.ChannelWalmartUS):    "Walmart 无公开消息回调，入站只走浏览器桥 POST /api/channelbus/gateway（Seller Center Inbox）",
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
		return &ReceiveResult{Accepted: false, Reason: webhookInboundRejectReason(req.Channel)}, nil
	}
	if err := s.validateInboundAccountBinding(ctx, req.Channel, req.AccountID, req.Body); err != nil {
		return &ReceiveResult{Accepted: false, Reason: "account binding: " + err.Error()}, nil
	}

	payload, err := s.ParsePayload(ctx, req.Channel, req.Body)
	if err != nil {
		return &ReceiveResult{Accepted: false, Reason: "parse error: " + err.Error()}, nil
	}
	if req.Channel == ChannelWeCom {
		payload, err = s.verifiedWeComPayload(ctx, req)
		if err != nil {
			return &ReceiveResult{VerifyFail: true, Reason: "invalid wecom callback"}, nil
		}
	}
	if req.Channel == ChannelWeComCS {
		account := s.wecomCSAccount(ctx, req.AccountID)
		if account == nil || !VerifyWeComCS(account.Token, req.Body, req.Query) {
			return &ReceiveResult{VerifyFail: true, Reason: "invalid wecomcs callback"}, nil
		}
		ciphertext := ParseWeComCSEnvelope(req.Body).Encrypt
		notice, err := decryptWeComCSNotice(account, ciphertext)
		if err != nil {
			return &ReceiveResult{VerifyFail: true, Reason: "invalid wecomcs callback"}, nil
		}
		payload = &ParsedPayload{EventID: s.generateEventID(ctx, req.Channel, req.AccountID, []byte(ciphertext)), EventType: notice.Event}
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

	key := string(req.Channel) + ":" + req.AccountID
	if !s.allowRate(ctx, key) {
		return &ReceiveResult{Accepted: false, RateLimit: true, Reason: "rate limited"}, nil
	}

	requestTenantID := tenant.WriteTenantID(ctx)
	if requestTenantID == 0 {
		return &ReceiveResult{Accepted: false, Reason: "missing webhook tenant"}, nil
	}
	evt := &model.WebhookEvent{
		TenantID:  requestTenantID,
		Platform:  string(req.Channel),
		EventID:   payload.EventID,
		EventType: payload.EventType,
		AccountID: req.AccountID,
		RawData:   string(req.Body),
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
		event:    evt,
		raw:      req.Body,
		header:   req.Headers,
		source:   req.SourceIP,
		channel:  req.Channel,
		account:  req.AccountID,
		payload:  payload,
		tenantID: requestTenantID,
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
func insecureWebhookAllowed() bool {
	return os.Getenv("ALLOW_INSECURE_WEBHOOK") == "true"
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

// Verify 保留签名但**已停用验签**。
//
// 口径变更：四条入站链路统一只用渠道识别码识别账号，账号归属由识别码证明，
// 不再叠加平台验签（新项目自用部署，无历史对接方）。
//
// 兼容保留 Verify 接缝，不再消费 provider 签名头；载荷声明的目标账号仍须匹配。
// controller 负责识别码身份闸，此处的 phone/team 绑定防止合法入口被投递其他账号的载荷。
// 各渠道独立 verifyXxx helper 仍供专用握手和算法测试使用。
func (s *WebhookService) Verify(ctx context.Context, channel WebhookChannel, accountID string, body []byte, _ map[string]string, _ map[string]string) (bool, error) {
	if err := s.validateInboundAccountBinding(ctx, channel, accountID, body); err != nil {
		return false, err
	}
	return true, nil
}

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

func (s *WebhookService) handleJob(ctx context.Context, job *webhookJob) {
	ctx = job.tenantContext(ctx)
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
		// 能力表未登记的渠道没有可处理路径；就地标记完成，避免恢复扫描反复重投。
		s.markProcessed(ctx, job.event)
		return
	}
	if dispatchErr != nil {
		// 权威入站失败 = 可恢复状态：保持未处理，由恢复扫描重投。
		logger.Errorf("[Webhook] dispatch %s failed event=%s, 保持未处理待恢复重投: %v", channel, job.event.EventID, dispatchErr)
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

	identityVerified := establishWebhookAccountNamespace(channel, payload, hubMsg)
	triggerAI := identityVerified && s.shouldTriggerAI(ctx, channel, job.account)
	switch channel {
	case ChannelFeishu, ChannelDouyin, ChannelTiktok:
		if triggerAI {
			s.publishAuthorizedCustomerMessage(ctx, channel, job.account, payload, hubMsg)
		}
		s.markProcessed(ctx, job.event)
		return
	}
	if channel == ChannelTelegram && tgExtra != nil && tgExtra.GateHandled {
		if tgExtra.GateMuted {
			logger.Infof("[Webhook] TG 群门控互锁：发言人未通过验证，不触发 AI event=%s chat=%s sender=%s",
				job.event.EventID, payload.ChatID, payload.Sender)
		}
		triggerAI = false // /start 网关验证已消费 / 门控群未验证成员发言
	}
	if triggerAI && channel != ChannelQQ && channel != ChannelWeCom {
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

func (s *WebhookService) inboundGroupAdapter(ctx context.Context, channel WebhookChannel, accountID string) (webhookInboundAdapter, bool) {
	if s == nil || len(webhookInboundGroupAdapters) == 0 {
		return nil, false
	}
	channelAccountID := uint(0)
	if s.platformMappings != nil {
		if id, err := s.platformMappings.ChannelAccountIDFor(ctx, string(channel), parseUintAccountRef(accountID)); err == nil && id != 0 {
			channelAccountID = id
		}
	}
	if channelAccountID == 0 {
		channelAccountID = parseUintAccountRef(accountID)
	}
	if channelAccountID == 0 {
		return nil, false
	}
	groupCode, err := s.channelResolverFor().GroupCodeByAccountID(ctx, channelAccountID)
	if err != nil || groupCode == "" {
		return nil, false
	}
	adapter, ok := webhookInboundGroupAdapters[groupCode]
	return adapter, ok
}

func parseUintAccountRef(value string) uint {
	n, err := strconv.ParseUint(strings.TrimSpace(value), 10, 64)
	if err != nil || n == 0 || uint64(uint(n)) != n {
		return 0
	}
	return uint(n)
}

func (s *WebhookService) dispatchToChannel(ctx context.Context, channel WebhookChannel, accountID string, p *ParsedPayload, raw []byte, headers map[string]string) (*model.MessageHub, *tgDispatchExtra, error) {
	if adapter, ok := s.inboundGroupAdapter(ctx, channel, accountID); ok {
		return adapter(s, ctx, channel, accountID, p, raw, headers)
	}
	adapter, ok := webhookInboundAdapters[channel]
	if !ok {
		// 未注册渠道必须显式报错：事件已被 Receive 收下，静默返回会让消息无声消失。
		logger.Errorf("[Webhook] 渠道 %s 无入站适配器，事件未处理 account=%s：能力表 webhookInboundCapable 与注册表已漂移",
			channel, accountID)
		return nil, nil, fmt.Errorf("%w: %s", ErrWebhookInboundNotWired, channel)
	}
	return adapter(s, ctx, channel, accountID, p, raw, headers)
}
