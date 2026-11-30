package service

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	agent_runtime "hivemtk-user/internal/aiagent/agent/runtime"
	agentcontext "hivemtk-user/internal/aiagent/context"
	"hivemtk-user/internal/aiagent/llm"
	ragcache "hivemtk-user/internal/aiagent/rag/cache"
	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/identity"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/sla"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
	confidencesvc "hivemtk-user/internal/service/confidence"
	"hivemtk-user/internal/service/reflux"
)

const faqPromptVersion = "v1"

// inboundCountedByCallerKey 标记「调用方已负责会话 message_count/最后消息」。
// 访客链路（VisitorChatService）先落 session_messages 再调编排器，两条腿各
// UpdateLastMessage 一次会让 1 条用户消息计成 2 条（2026-11-28 深审计实测）。
type inboundCountedByCallerKey struct{}

// WithInboundCountedByCaller 告知编排器：入站/出站计数由调用方维护，不要重复 +1。
func WithInboundCountedByCaller(ctx context.Context) context.Context {
	return context.WithValue(ctx, inboundCountedByCallerKey{}, true)
}

func inboundCountedByCaller(ctx context.Context) bool {
	v, _ := ctx.Value(inboundCountedByCallerKey{}).(bool)
	return v
}

// SmartCSOrchestrator 智能体编排器
type SmartCSOrchestrator struct {
	engine         *SalesEngine
	sessionSvc     *CustomerSessionService
	assignmentSvc  *SessionAssignmentService
	suggestionRepo *repository.AISuggestionRepository
	sessionRepo    *repository.CustomerSessionRepository
	messageRepo    *repository.SessionMessageRepository
	agentRepo      *repository.AgentStatusRepository
	kbRepo         *repository.KnowledgeBaseRepository

	// contextBuilder 装配后，每轮入站在编排器入口生成一次不可变上下文快照；
	// nil 时保持原有有限历史路径（单测/未启用新链路的部署）。
	contextBuilder *ConversationContextBuilder

	// contextFactProvider 装配后为统一上下文提供客户/线索/共享备注/长期摘要/群成员；
	// nil 时仍可构造只含权威历史与可见性的视图，但不注入业务事实。
	contextFactProvider ContextFactProvider

	// dispositionSvc 装配后逐条入站消息登记处置台账，供迟到消息与回复水位判定。
	dispositionSvc *ConversationDispositionService

	csAgentSvc  *CustomerServiceAgentService
	identitySvc *CustomerIdentityService

	confidenceThreshold float64
	enableAutoReply     bool
	maxAIConsecutive    int

	confidenceAgg *confidencesvc.ConfidenceAggregator

	// refluxCollector 低置信问题回流收集器（T1，可注入可 nil；nil = 关闭，零开销）。
	refluxCollector reflux.RefluxEmitter

	faqCache                 *ragcache.FAQAnswerCacheService
	faqEmbedder              llm.EmbeddingServiceInterface
	answerCacheWriteOnce     sync.Once
	answerCacheWriteSlots    chan struct{}
	answerCacheWriteCounters answerCacheWriteCounters

	dncChecker DoNotContactChecker

	// orderDraftProduce 「AI 响应 → 订单意向提取 → 建草稿」的生产者。
	// 由 internal/app 的装配层注入；nil = 本进程不产草稿（旗子关着 / 没 DB 句柄）。
	orderDraftProduce func(ctx context.Context, customerID, ownerID string, resp *SalesResponse)

	// humanTaskProduce 「转人工 → 投递一条会话待办」的生产者。
	// 同样由 internal/app 注入；nil = 本进程不产待办（没有 DB 句柄时就是这份形态），
	// 此时 transferToHuman 的行为与本处之前逐字一致。
	humanTaskProduce func(ctx context.Context, session *model.CustomerSession, reason string) error

	// badCaseMark 「这一轮回答的事实 → 一条 Bad Case 留痕」的标记器。
	// 同样由 internal/app 注入；nil = 本进程不留痕，回答路径与本处之前逐字一致。
	// 它做成**吞错误的函数注入**（返回 void）而不是 error：留痕是回答的旁路，
	// Mark 里任何失败都不该改变本轮回复发不发、发什么 —— 那件事由日志说一句承担。
	badCaseMark func(ctx context.Context, in BadCaseMarkInput)
}

// OrchestratorConfig 编排器配置
type OrchestratorConfig struct {
	ConfidenceThreshold float64
	EnableAutoReply     bool
	MaxAIConsecutive    int
}

// DefaultOrchestratorConfig 默认配置（DB 驱动读取）
// seed: smart_cs.confidence_threshold, smart_cs.max_ai_consecutive
func DefaultOrchestratorConfig() *OrchestratorConfig {
	cp := GlobalConfigParam()
	return &OrchestratorConfig{
		ConfidenceThreshold: cp.GetFloat(context.Background(), "smart_cs", "confidence_threshold", 0.7),
		EnableAutoReply:     cp.GetBool(context.Background(), "smart_cs", "enable_auto_reply", true),
		MaxAIConsecutive:    cp.GetInt(context.Background(), "smart_cs", "max_ai_consecutive", 10),
	}
}

// SetSuggestionRepo 注入 AI 建议仓储（装配层调用；nil 视为不注入）
func (o *SmartCSOrchestrator) SetSuggestionRepo(repo *repository.AISuggestionRepository) {
	if repo != nil {
		o.suggestionRepo = repo
	}
}

// SetContextBuilder 注入统一上下文构建器；未注入时回复链保持原有有限历史路径。
func (o *SmartCSOrchestrator) SetContextBuilder(builder *ConversationContextBuilder) {
	if o != nil {
		o.contextBuilder = builder
	}
}

// SetContextFactProvider 注入统一上下文事实 provider；未注入时视图不含业务事实。
func (o *SmartCSOrchestrator) SetContextFactProvider(p ContextFactProvider) {
	if o != nil {
		o.contextFactProvider = p
	}
}

// SetConversationDispositionService 注入逐消息处置台账服务；未注入时不改变存量行为。
func (o *SmartCSOrchestrator) SetConversationDispositionService(svc *ConversationDispositionService) {
	if o != nil {
		o.dispositionSvc = svc
	}
}

// SetConfidenceAggregator 注入五信号置信度聚合器（D01；factory 层从 engine 取同实例）
// SetRefluxCollector 注入低置信问题回流收集器（T1；nil 关闭）
func (o *SmartCSOrchestrator) SetRefluxCollector(c reflux.RefluxEmitter) {
	o.refluxCollector = c
}

func (o *SmartCSOrchestrator) SetConfidenceAggregator(agg *confidencesvc.ConfidenceAggregator) {
	o.confidenceAgg = agg
}

// NewSmartCSOrchestrator 创建智能体编排器
func NewSmartCSOrchestrator(engine *SalesEngine, cfg *OrchestratorConfig, kbRepo *repository.KnowledgeBaseRepository) *SmartCSOrchestrator {
	if cfg == nil {
		cfg = DefaultOrchestratorConfig()
	}
	sessionSvc := NewCustomerSessionService()
	assignmentSvc := NewSessionAssignmentService()
	assignmentSvc.SetConfidenceThreshold(context.Background(), cfg.ConfidenceThreshold)
	return &SmartCSOrchestrator{
		engine:              engine,
		sessionSvc:          sessionSvc,
		assignmentSvc:       assignmentSvc,
		suggestionRepo:      repository.NewAISuggestionRepository(),
		sessionRepo:         repository.NewCustomerSessionRepository(),
		messageRepo:         repository.NewSessionMessageRepository(),
		agentRepo:           repository.NewAgentStatusRepository(),
		kbRepo:              kbRepo,
		confidenceThreshold: cfg.ConfidenceThreshold,
		enableAutoReply:     cfg.EnableAutoReply,
		maxAIConsecutive:    cfg.MaxAIConsecutive,
	}
}

// SetFAQAnswerCache 注入语义答案缓存与它的查询向量化服务。
//
// 两个字段必须成对注入：读缓存那段分支的入参是 (缓存服务, embedder) 两样，
// 只有一个时另一个就是 nil，所以装配层要么两个都给，要么一个都不给。
// 不调本方法时（装配层没开这个能力）两个字段都是零值 nil，
// HandleIncomingWithAgent 里的读/写两段缓存分支都不进，回答路径与挂载前逐字一致。
//
// 调用方：internal/app.BuildSmartOrchestrator（唯一的编排器构造点，见 faq_cache_wiring.go）。
func (o *SmartCSOrchestrator) SetFAQAnswerCache(svc *ragcache.FAQAnswerCacheService, embedder llm.EmbeddingServiceInterface) {
	o.faqCache = svc
	o.faqEmbedder = embedder
}

// SetCustomerServiceAgentService 注入客服座席智能体挂载服务
// 注入后 HandleIncomingWithAgent 会按座席挂载的智能体覆盖渠道默认智能体
// 优先级：座席挂载 > 渠道绑定 > 默认配置
func (o *SmartCSOrchestrator) SetCustomerServiceAgentService(ctx context.Context, svc *CustomerServiceAgentService) {
	o.csAgentSvc = svc
}

// SetIdentityService 注入 CustomerIdentityService。
// 注入后 findOrCreateSession 在创建新会话时会自动 IdentifyOrCreate
// 补建 customer 档案（按平台 open_id 查找/创建），确保 session ↔ customer
// 关联不断裂；nil 时零影响（向后兼容）。
func (o *SmartCSOrchestrator) SetIdentityService(svc *CustomerIdentityService) {
	o.identitySvc = svc
}

func (o *SmartCSOrchestrator) SetDNCChecker(checker DoNotContactChecker) {
	o.dncChecker = checker
}

// SetOrderDraftProducer 注入「AI 响应后提取订单意向并建草稿」的生产者。
//
// 传 nil 与不调这个效果相同：一条草稿都不会建。之所以做成函数注入而不是让编排器
// 自己去 new 一个 OrderDraftService，是"要不要持久化"这个决策归装配层（读旗子、拿
// DB 句柄），编排器只负责在合适的时机把响应交出去 —— 与 SetDNCChecker 同一分层口径。
func (o *SmartCSOrchestrator) SetOrderDraftProducer(produce func(ctx context.Context, customerID, ownerID string, resp *SalesResponse)) {
	o.orderDraftProduce = produce
}

// SetHumanTaskProducer 注入「转人工 → 投递一条会话待办」的生产者。
//
// 传 nil 与不调这个效果相同：一条待办都不会投（= 本处之前的行为，会话只改状态）。
// 做成函数注入而不是编排器自己去拿全局服务，理由与上面那条一致：有没有 DB 句柄、
// 要不要建底座是装配层的事；这里也顺带成为本处天然的关闸（没有旗子，不注入即零改动）。
func (o *SmartCSOrchestrator) SetHumanTaskProducer(produce func(ctx context.Context, session *model.CustomerSession, reason string) error) {
	o.humanTaskProduce = produce
}

// SetBadCaseMarker 注入「本轮回答事实 → Bad Case 留痕」的标记器（T-P8-03 / AC①）。
//
// 传 nil 与不调这个效果相同：一条坏例都不会记。做成函数注入的理由与上面两条一致
// （有没有底座是装配层的事），它同时就是本处天然的关闸。
func (o *SmartCSOrchestrator) SetBadCaseMarker(mark func(ctx context.Context, in BadCaseMarkInput)) {
	o.badCaseMark = mark
}

func (o *SmartCSOrchestrator) ensureCustomerForSession(ctx context.Context, platform model.Platform, senderID, userName string) {
	if o.identitySvc == nil || senderID == "" {
		return
	}
	var identifiers identity.Identifiers
	switch platform {
	case model.PlatformWeChat:
		identifiers.WechatOpenID = senderID
	case model.PlatformDouyin:
		identifiers.DouyinOpenID = senderID
	case model.PlatformXiaohongshu:
		identifiers.XiaohongshuID = senderID
	}
	if !HasAnyIdentifier(identifiers) {
		return
	}
	if _, err := o.identitySvc.IdentifyOrCreate(ctx, identifiers); err != nil {
		logger.Ctx(ctx).Warn().Err(err).Str("platform", string(platform)).
			Str("sender", senderID).Msg("[Orchestrator] IdentifyOrCreate best-effort 失败，不阻断 session")
	}
}

// Mode 返回本编排器作为智能体生命周期的工作模式：被动（passive）。
// SmartCSOrchestrator 即 agent/lifecycle 体系下的「被动模式」实现——
// 消息/事件进入系统后由它调用智能体完成对话并返回（对话域主路径）。
// 主动模式（active）由后续主动触达引擎落地（详见）。
func (o *SmartCSOrchestrator) Mode(ctx context.Context) string { return string(model.AgentModePassive) }

// IncomingContext 入站消息上下文
type IncomingContext struct {
	Platform   model.Platform
	AccountID  string
	SenderID   string
	SenderName string
	Content    string
	MessageID  string
	MediaURL   string
	OneID      string
	IsGroup    bool
	GroupID    string
	GroupName  string

	// 消息总线权威元数据：由 webhook/inbox 入站时写入，不能由消息正文或
	// 渠道 Extra 中的非白名单键覆盖，供回复链全场景使用。
	ConversationID  string
	BusSessionID    string
	BusLLMSessionID string
	Direction       string
	OriginalSentAt  time.Time
	PlatformMsgID   string
	CorrelationID   string

	// ContextView 是本轮入站的不可变上下文快照；构建失败时保持 nil，
	// 下游必须能安全降级到原有的有限历史路径。
	ContextView *agentcontext.AgentConversationContext

	// Visibility/Audience 来自权威 MessageHub 行（由 webhook 入站写入），
	// 供统一上下文证明群聊 audience；未知来源不得自行声明可见性。
	Visibility agentcontext.Visibility
	Audience   []string

	// NoFastpath 禁用 FAQ fastpath 直答（2026-11-14 生产实证）：同会话已投递过相同
	// 标准答案时编排器置位重跑，走完整 LLM 结合对话历史生成针对追问的新回答。
	NoFastpath bool

	// SessionID 调用方已明确的会话（如官网访客 HTTP 发消息时按 visitor_token 校验通过的那条）。
	// 非空时 findOrCreateSession 直接复用，不再按 OneID/UserID 猜，避免同一条消息被
	// 编排器二次保存进别的活跃会话（chat 双发 bug 的根因）。
	SessionID string
}

// salesRequestFromIncomingContext 把入站权威元数据原样映射到 SalesRequest；
// 情绪提示、NoFastpath、Config 等编排器产物由调用方在返回后继续填充。
func salesRequestFromIncomingContext(sessionID, customerID string, in *IncomingContext) *dto.SalesRequest {
	if in == nil {
		in = &IncomingContext{}
	}
	return &dto.SalesRequest{
		SessionID:       sessionID,
		CustomerID:      customerID,
		OneID:           in.OneID,
		UserMessage:     in.Content,
		Platform:        string(in.Platform),
		ConversationID:  in.ConversationID,
		MessageID:       in.MessageID,
		SenderID:        in.SenderID,
		SenderName:      in.SenderName,
		BusSessionID:    in.BusSessionID,
		BusLLMSessionID: in.BusLLMSessionID,
		Direction:       in.Direction,
		OriginalSentAt:  in.OriginalSentAt,
		PlatformMsgID:   in.PlatformMsgID,
		CorrelationID:   in.CorrelationID,
		IsGroup:         in.IsGroup,
		GroupID:         in.GroupID,
		GroupName:       in.GroupName,
		ContextView:     in.ContextView,
	}
}

// HandleResult 处理结果
type HandleResult struct {
	SessionID      string            `json:"session_id"`
	HandlerType    model.HandlerType `json:"handler_type"`
	AIReplied      bool              `json:"ai_replied"`
	Reply          string            `json:"reply,omitempty"`
	Confidence     float64           `json:"confidence"`
	Transferred    bool              `json:"transferred"`
	TransferReason string            `json:"transfer_reason,omitempty"`
	// TransferNotice 是转人工那轮**该发给客户**的一句公告，只在"本轮把会话从 AI 手里
	// 接走"时非空。它刻意与 Reply 分开：Reply 会被算进 AI 应答量、进坏例评测、
	// 被当成"模型答的那句"，而转接公告不是答案，转人工那轮也不该记成 AI 答过。
	// IM/桥接渠道由 WebhookService 把它投递出站；Web 访客有自己的 websocket 转接提示，
	// 所以这个字段留空即可，两处各发一遍会变成刷屏。
	TransferNotice string           `json:"transfer_notice,omitempty"`
	Cards          []model.RichCard `json:"cards,omitempty"`
	SuggestionID   uint             `json:"suggestion_id,omitempty"`
	SalesResponse  *SalesResponse   `json:"sales_response,omitempty"`
	// Citations 答案引用溯源（T2）：透传本轮回答的引用（旁路字段），
	// 转人工轮次恒为空。webhook/桥接出站侧不拼接（IM 无富文本引用 UI）。
	Citations []dto.Citation `json:"citations,omitempty"`
	// Degraded 本轮回复是引擎的降级兜底文案（模型空输出 → emptyReplyFallback），
	// 不是模型生成的答案。透传自 SalesResponse.Degraded；出站侧据此写
	// extra.degraded 并摘掉继承的意图置信度——应答质量指标把降级轮与正常
	// AI 回答分开计数（CS-02 口径修复）。
	Degraded bool `json:"degraded,omitempty"`
	// IntentType 本轮引擎意图类型（批准输出）：只在引擎真实应答路径填充；
	// 缓存命中/转人工/降级链路径恒为空。出站侧据此写 extra.intent，
	// 不必再拆 result.SalesResponse 的嵌套 nil 链（MD-05 契约收窄）。
	IntentType string `json:"intent_type,omitempty"`
	// GroupReplyBlocked 表示群回复在发送前被 audience/隐私硬门拦截：
	// 不保存 AI 出站、不发送、不记入 AI 应答量。Reasons 只含机器可读原因。
	GroupReplyBlocked bool     `json:"group_reply_blocked,omitempty"`
	GroupReplyReasons []string `json:"group_reply_reasons,omitempty"`
}

// HandleIncoming 处理入站消息（智能体主入口，默认配置）
// 调用方：WebhookController 收到渠道消息后调用
// 等价于 HandleIncomingWithAgent(ctx, in, nil)
func (o *SmartCSOrchestrator) HandleIncoming(ctx context.Context, in *IncomingContext) (*HandleResult, error) {
	return o.HandleIncomingWithAgent(ctx, in, nil)
}

// HandleIncomingWithAgent 处理入站消息（按指定智能体编排）
// 多 AI 智能体路由核心入口：
//   - agentCtxFromChannel：渠道账号绑定的智能体上下文（由 WebhookService.loadAgentForChannel 加载）
//   - 若会话已分配座席，按座席挂载的智能体覆盖（座席挂载 > 渠道绑定 > 默认）
//   - agentCtx == nil 时回退到默认配置（engine.HandleWithAgent 内部回退到 Handle）
func (o *SmartCSOrchestrator) HandleIncomingWithAgent(ctx context.Context, in *IncomingContext, agentCtxFromChannel *AgentContext) (*HandleResult, error) {
	if o == nil || in == nil {
		return nil, errors.New("orchestrator or incoming context is nil")
	}
	if strings.TrimSpace(in.Content) == "" {
		return nil, errors.New("content is empty")
	}

	ctx = logger.WithModule(ctx, "orchestrator")
	start := time.Now()
	result := &HandleResult{HandlerType: model.HandlerTypeAI}
	logger.Ctx(ctx).Info().
		Str("platform", string(in.Platform)).
		Str("account_id", in.AccountID).
		Str("sender_id", in.SenderID).
		Str("message_id", in.MessageID).
		Int("content_len", len(in.Content)).
		Msg("[1] orchestrator start")
	defer func() {
		logger.Ctx(ctx).Info().
			Dur("cost", time.Since(start)).
			Str("handler", string(result.HandlerType)).
			Bool("transferred", result.Transferred).
			Bool("ai_replied", result.AIReplied).
			Msg("[9] orchestrator done")
	}()

	session, err := o.findOrCreateSession(ctx, in)
	if err != nil {
		return nil, fmt.Errorf("find/create session failed: %w", err)
	}
	result.SessionID = session.SessionID

	// 统一上下文快照在编排器入口构建一次；下游意图/情感/销售/群聊硬门共享同一份
	// 不可变视图，避免各自拼装导致的范围漂移。构建失败时只记日志并保留 nil，
	// 由各消费方降级到原有有限历史路径；群聊硬门会因缺证明而 fail-closed。
	view, viewErr := buildIncomingContextView(ctx, in, session.SessionID, o.contextBuilder, time.Now(), o.contextFactProvider)
	if viewErr != nil {
		logger.Ctx(ctx).Warn().Err(viewErr).
			Str("session_id", session.SessionID).
			Msg("[Orchestrator] 统一上下文快照构建失败，降级到有限历史路径")
	} else {
		in.ContextView = view
	}

	o.ensureCustomerForSession(ctx, in.Platform, in.SenderID, in.SenderName)

	if err := o.saveInboundMessage(ctx, session, in); err != nil {
		return nil, fmt.Errorf("save inbound message failed: %w", err)
	}

	if o.dispositionSvc != nil {
		blind := incomingDispositionBlind(in, in.ContextView)
		if blind == "" {
			logger.Ctx(ctx).Warn().Str("message_id", in.MessageID).
				Msg("[Orchestrator] 无法派生逐消息处置 scope，跳过台账登记")
		} else if _, dErr := ensureIncomingDisposition(ctx, o.dispositionSvc, in, blind); dErr != nil {
			logger.Ctx(ctx).Warn().Err(dErr).Str("message_id", in.MessageID).
				Msg("[Orchestrator] 逐消息处置登记失败，不影响本轮回复")
		}
	}

	if !inboundCountedByCaller(ctx) {
		if err := o.sessionRepo.UpdateLastMessage(ctx, session.ID, in.Content, "user"); err != nil {
			logger.Ctx(ctx).Warn().Err(err).
				Str("session_id", session.SessionID).
				Msg("[Orchestrator] UpdateLastMessage(user) failed — message_count 可能不准")
		}
	}

	if session.HandlerType == model.HandlerTypeHuman && session.AgentID > 0 {
		// J-13：坐席在线 → 正常人工路由；坐席离线但**已经有人工回复** → 仍然
		// 保持人工（AI 不抢已经被人接手的会话）。presence 与「是否已接管」是
		// 两件事：auto-online 只记证据不改 status，所以这里用 human_reply_count
		// 兜住「离线坐席回复完就走」的场景，避免 AI 把会话抢回去。
		if o.isAgentOnline(ctx, session.AgentID) || session.HumanReplyCount > 0 {
			result.HandlerType = model.HandlerTypeHuman
			result.Transferred = true
			if session.HumanReplyCount > 0 {
				result.TransferReason = "会话已由人工接管（坐席离线，保持人工）"
			} else {
				result.TransferReason = "会话已分配给在线座席"
			}
			return result, nil
		}
	}

	if o.maxAIConsecutive > 0 && session.AIReplyCount >= o.maxAIConsecutive {
		result.HandlerType = model.HandlerTypeHuman
		result.Transferred = true
		result.TransferReason = fmt.Sprintf("AI 连续回复已达上限 (%d 次)，转人工跟进", o.maxAIConsecutive)
		utils.WarnErrKV("smartcs.transferToHuman.upperLimit", o.transferToHuman(ctx, session, result.TransferReason, result), "session_id", session.SessionID, "agent_id", strconv.FormatUint(uint64(session.AgentID), 10))
		return result, nil
	}

	emotionHint := ""
	if o.isUrgentOrComplaint(ctx, in.Content) {
		emoStrat := StrategyForEmotion(ClassifyEmotionWithContext(in.Content, in.ContextView))
		if emoStrat.TransferToHuman {
			result.HandlerType = model.HandlerTypeHuman
			result.Transferred = true
			result.TransferReason = emoStrat.TransferReason
			utils.WarnErrKV("smartcs.transferToHuman.emotion", o.transferToHuman(ctx, session, result.TransferReason, result), "session_id", session.SessionID, "reason", emoStrat.TransferReason)
			return result, nil
		}
		emotionHint = emoStrat.ReplyHint
	}

	if MatchTransferKeywordsWithContext(in.Content, in.ContextView) || MatchExplicitKeywords(in.Content) {
		result.HandlerType = model.HandlerTypeHuman
		result.Transferred = true
		result.TransferReason = "客户显式要求转人工"
		if err := o.transferToHuman(ctx, session, result.TransferReason, result); err != nil {
			return nil, err
		}
		return result, nil
	}

	if o.engine == nil {
		result.HandlerType = model.HandlerTypeHuman
		result.Transferred = true
		result.TransferReason = "AI 引擎未就绪，转人工"
		_ = o.transferToHuman(ctx, session, result.TransferReason, result)
		return result, nil
	}

	finalAgentCtx := agentCtxFromChannel
	if session.AgentID > 0 && o.csAgentSvc != nil {
		seatAgentCtx, err := o.csAgentSvc.LoadAgentForSeat(ctx, session.AgentID)
		if err != nil {
			logger.Ctx(ctx).Warn().
				Err(err).
				Uint("agent_id", session.AgentID).
				Msg("[6.1] load seat agent failed, fallback to channel binding")
		} else if seatAgentCtx != nil {
			finalAgentCtx = seatAgentCtx
		}
	}

	faqKBID, faqVec := "", []float32(nil)
	var faqSourceKBUpdatedAt *time.Time
	faqPromptVer, faqKBVersion := "", ""
	noFastpath := in.NoFastpath || !faqFastQuestionSafe(in.Content) || o.faqHasPriorAnswer(ctx, in, session)
	if !noFastpath && o.faqCache != nil && o.faqEmbedder != nil {
		if kb := o.resolveFAQKB(ctx, finalAgentCtx); kb != nil {
			faqKBID = strconv.FormatUint(uint64(kb.ID), 10)
			if !kb.UpdatedAt.IsZero() {
				version := kb.UpdatedAt
				faqSourceKBUpdatedAt = &version
			}
			faqKBVersion = KBAnswerVersionFor(kb, in.OneID)
			faqPromptVer = o.answerCacheNamespace(ctx, in, session, finalAgentCtx, faqKBVersion)
			if faqPromptVer != "" && faqSourceKBUpdatedAt != nil {
				faqVec = o.embedFAQQuery(ctx, in.Content)
			}
		}
	}
	if len(faqVec) > 0 {
		if res, hit := o.lookupFAQAnswerCacheAtThreshold(ctx, faqKBID, faqPromptVer, faqVec, result, o.answerCacheThreshold(finalAgentCtx)); hit {
			return res, nil
		}
	}

	salesReq := salesRequestFromIncomingContext(session.SessionID, session.UserID, in)
	salesReq.EmotionHint = emotionHint
	salesReq.NoFastpath = noFastpath
	salesResp, err := o.engine.HandleWithAgent(ctx, salesReq, finalAgentCtx)
	if err != nil || salesResp == nil {

		logger.Ctx(ctx).Warn().Err(err).Str("session_id", session.SessionID).
			Msg("[Orchestrator] HandleWithAgent 失败，进入降级链")

		if err != nil {
			logger.Ctx(ctx).Info().Str("session_id", session.SessionID).
				Msg("[Orchestrator] 降级链 Level 1: 备用 Engine.Handle() 重试")
			salesResp, err = o.engine.Handle(ctx, salesReq)
		}
		if err == nil && salesResp != nil && salesResp.Reply != "" {
			logger.Ctx(ctx).Info().Str("session_id", session.SessionID).
				Msg("[Orchestrator] 降级链 Level 1 成功: 备用 Engine.Handle() 返回有效回复")
		} else {

			logger.Ctx(ctx).Info().Str("session_id", session.SessionID).
				Msg("[Orchestrator] 降级链 Level 2: RuleEngine 规则引擎触发")
			func() {
				defer func() {
					if r := recover(); r != nil {
						logger.Ctx(ctx).Warn().Interface("panic", r).Str("stack", string(debug.Stack())).
							Msg("[Orchestrator] RuleEngine 触发 panic，已 recover 不影响主链路")
					}
				}()
				NewRuleEngineServiceFromGlobal().DispatchWithText(
					ctx, "ai_fallback", session.SessionID, in.Content, session,
				)
			}()

			logger.Ctx(ctx).Info().Str("session_id", session.SessionID).
				Msg("[Orchestrator] 降级链 Level 3: 最终兜底 → 转人工")
			result.HandlerType = model.HandlerTypeHuman
			result.Transferred = true
			result.TransferReason = "AI 引擎处理失败，降级链 Level 3 兜底转人工"
			_ = o.transferToHuman(ctx, session, result.TransferReason, result)
			return result, nil
		}
	}
	result.SalesResponse = salesResp
	if salesResp != nil && salesResp.Intent != nil {
		result.IntentType = salesResp.Intent.IntentType
	}
	conf, confDec := o.extractConfidenceWithTopK(ctx, salesResp, session.SessionID, in.Content, ragTopKOf(finalAgentCtx))
	result.Confidence = conf
	result.Cards = RichCardsFromDTO(salesResp.Cards)
	// T2 引用溯源：严格在 extractConfidenceWithTopK 之后组装（旁路，
	// 不进置信度计算——website_handoff_regression_test 红线）。
	result.Citations = salesResp.Citations

	suggestionID := o.saveAISuggestion(ctx, session.SessionID, salesResp, in.Content, conf)
	result.SuggestionID = suggestionID

	threshold := o.confidenceThreshold
	if finalAgentCtx != nil && finalAgentCtx.ConfidenceThreshold > 0 {
		threshold = finalAgentCtx.ConfidenceThreshold
	}
	effectiveConf := result.Confidence
	if len(salesResp.Cards) > 0 && effectiveConf < threshold {
		effectiveConf = threshold
	}
	result.Confidence = effectiveConf
	// Bad Case 留痕（T-P8-03 / AC①）：放在卡片抬权**之后**，判据才是这一轮真正生效的
	// 那个数 —— 抬到阈值之上就不该记成低质，那正是抬权这件事的语义。
	// 位置在 shouldTransfer 之前也是有意的：低置信被判定要转人工的那批正是最该留痕的
	// 样本（模型答了、答得不好、人接了），放到分支后面就整批漏掉。引擎自己转掉的那批
	// 由 badCaseTurnNotAnAnswer 挡，不必靠这里的行序。
	o.markBadCase(ctx, session.SessionID, salesResp, in, confDec, effectiveConf, threshold)
	knownIntent := isKnownIntent(salesResp.Intent)
	safeIntent := salesResp.Intent != nil &&
		(salesResp.Intent.IntentType == IntentGreeting || salesResp.Intent.IntentType == IntentSocial)
	band := ""
	if confDec != nil {
		band = confDec.DecisionBand
	}
	// 确定答案（FAQ 标准答案）不适用置信度判据：它就是标准答案本身，
	// 不需要再判"这个回答可不可信"。
	shouldTransfer := salesResp.TransferredToHuman ||
		(!isDefiniteAnswer(salesResp) && knownIntent && !safeIntent && shouldTransferOnLowConfidence(band, effectiveConf, threshold))
	if shouldTransfer {
		result.HandlerType = model.HandlerTypeHuman
		result.Transferred = true
		if salesResp.TransferReason != "" {
			result.TransferReason = salesResp.TransferReason
		} else {
			result.TransferReason = fmt.Sprintf("AI 置信度不足 (%.2f < %.2f)", result.Confidence, threshold)
		}
		utils.WarnErrKV("smartcs.transferToHuman.lowConfidence", o.transferToHuman(ctx, session, result.TransferReason, result), "session_id", session.SessionID, "confidence", strconv.FormatFloat(result.Confidence, 'f', 4, 64), "threshold", strconv.FormatFloat(threshold, 'f', 4, 64))
		sla.Record(sla.SLOInboundHandled, true)
		sla.Record(sla.SLOAIAutoReplyCoverage, false)
		return result, nil
	}

	// 群聊输出硬门：没有 audience 已验证快照，或回复触碰其他成员私有事实/PII
	// 时，整轮静默放弃。必须在保存 AI 出站与建议计数之前，避免留下"已回复"轨迹。
	if groupDecision := CheckGroupReplyGate(in.IsGroup, in.ContextView, in.SenderID, salesResp.Reply); !groupDecision.Allowed {
		result.HandlerType = model.HandlerTypeAI
		result.AIReplied = false
		result.Reply = ""
		result.GroupReplyBlocked = true
		result.GroupReplyReasons = groupDecision.Reasons
		result.TransferReason = "群回复未通过 audience/隐私硬门"
		sla.Record(sla.SLOInboundHandled, true)
		sla.Record(sla.SLOAIAutoReplyCoverage, false)
		logger.Ctx(ctx).Warn().
			Str("session_id", session.SessionID).
			Str("group_id", in.GroupID).
			Strs("reasons", groupDecision.Reasons).
			Msg("[Orchestrator] 群回复被输出硬门拦截，不保存不入站不外发")
		return result, nil
	}

	result.HandlerType = model.HandlerTypeAI
	result.AIReplied = true
	result.Reply = salesResp.Reply
	result.Degraded = salesResp.Degraded
	sla.Record(sla.SLOInboundHandled, true)

	if o.enableAutoReply && salesResp.Reply != "" {
		if err := o.saveOutboundMessage(ctx, session, salesResp.Reply, true); err != nil {
			sla.Record(sla.SLOInboundHandled, false)
			sla.Record(sla.SLOAIAutoReplyCoverage, false)
			return nil, fmt.Errorf("save outbound message failed: %w", err)
		}
		utils.WarnErrKV("smartcs.markSuggestionUsed", o.markSuggestionUsed(ctx, suggestionID), "session_id", session.SessionID, "suggestion_id", strconv.FormatUint(uint64(suggestionID), 10))
		utils.WarnErrKV("smartcs.incrementAIReplyCount", o.incrementAIReplyCount(ctx, session), "session_id", session.SessionID, "ai_reply_count", strconv.Itoa(session.AIReplyCount+1))

		if !inboundCountedByCaller(ctx) {
			if err := o.sessionRepo.UpdateLastMessage(ctx, session.ID, salesResp.Reply, "ai"); err != nil {
				logger.Ctx(ctx).Warn().Err(err).
					Str("session_id", session.SessionID).
					Msg("[Orchestrator] UpdateLastMessage(ai) failed — message_count 可能不准")
			}
		}
		sla.Record(sla.SLOAIAutoReplyCoverage, true)
	}

	// 账本保存成功后才提交可选缓存；缓存失败或满容量不改变回复和发送风控。
	o.queueAnswerCacheWrite(ctx, answerCacheWrite{
		Incoming: in, Session: session, Agent: finalAgentCtx, KBVersion: faqKBVersion,
		Namespace: faqPromptVer, KBID: faqKBID, Vector: faqVec,
		SourceKBUpdatedAt: faqSourceKBUpdatedAt, Response: salesResp,
	})

	// 订单意向提取 → 建草稿（T-P2-06 的生产入口）。三点口径：
	//   - 只在 AI 真的给出回复之后跑：转人工/降级链那几条出口上面已经 return 了，
	//     那里没有"谈出来的单"可提取；空回复的判据放在 runOrderDraftProduce 里，
	//     这样这条路径能被单测直接驱动而不必搭完整的引擎 + 会话链；
	//   - 异步 + recover + 独立 ctx：抽取要过正则、建草稿要写库，任何一步慢或炸都不能
	//     把会话响应拖住或带崩（与上面 faqCache.Store 那个 goroutine 同一取舍）；
	//     传进来的 ctx 此刻已随请求返回而取消，所以必须挂新 ctx 而不能沿用；
	//   - produce 为 nil（旗子关/装配未注入）时零动作，本行不改变挂载前的行为。
	if o.orderDraftProduce != nil {
		go o.runOrderDraftProduce(tenant.BackgroundWithTenant(ctx), session.UserID, salesResp)
	}

	return result, nil
}

// orderDraftProduceTimeout 给后台提取留的时间窗。
//
// 10s 是按"正则扫描一段回复 + 最多几条 INSERT"给的：远超正常耗时，又能在库卡住时
// 准时把 goroutine 收掉，不至于每次会话失败都留下一个永久挂起的写库协程。
const orderDraftProduceTimeout = 10 * time.Second

// runOrderDraftProduce 在后台跑一次"意向提取 → 建草稿"。
//
// 单独成方法有两个用处：一是 HandleIncomingWithAgent 尾部只留一行、不把 recover 与
// 超时脚手架摊进主流程；二是这条路径可被测试直接驱动（HandleIncomingWithAgent 需要
// 完整的引擎 + 会话链，为了测几个 nil 判断去搭那套不值得）。
func (o *SmartCSOrchestrator) runOrderDraftProduce(ctx context.Context, customerID string, resp *SalesResponse) {
	defer func() {
		if r := recover(); r != nil {
			logger.Warnf("[order-draft] 意向提取 panic 已 recover，不影响会话主链路: %v\n%s",
				r, debug.Stack())
		}
	}()
	produce := o.orderDraftProduce
	// 空回复没有可提取的东西：AI 没说话就建草稿，等于把"库里某产品标价 880"当成客户下了单。
	if produce == nil || resp == nil || strings.TrimSpace(resp.Reply) == "" {
		return
	}
	// ctx 由调用方以 tenant.BackgroundWithTenant 派生：无请求取消语义，但带租户归属，
	// on 模式下写 order_drafts 才不会因无租户被隔离 callback 拒绝。
	ctx, cancel := context.WithTimeout(ctx, orderDraftProduceTimeout)
	defer cancel()
	produce(ctx, customerID, "", resp)
}

// resolveFAQKB 取本次会话用于答案缓存的知识库行。
//
// 由 resolveFAQKBID 改来：只回 ID 字符串的话，版本/灰度决策就没有输入（要读该行上的
// Version/Canary* 三列），改回整行是这一步的最小形状。选行规则一字未动
// （FAQ 优先、RAG 兜底、按 ListByAgent 原序），T-P2-05 AC③ 的差分对照跑的就是这里。
func (o *SmartCSOrchestrator) resolveFAQKB(ctx context.Context, agentCtx *AgentContext) *model.KnowledgeBase {
	if agentCtx == nil || agentCtx.AgentID == 0 {
		return nil
	}
	defer func() {
		if r := recover(); r != nil {
			logger.Errorf("[panic-recover] %T: %v\n%s", r, r, string(debug.Stack()))
		}
	}()
	if o.kbRepo == nil {
		return nil
	}
	kbs, err := o.kbRepo.ListByAgent(ctx, agentCtx.AgentID)
	if err != nil {
		return nil
	}
	fallbackIdx := -1
	for i := range kbs {
		switch kbs[i].Type {
		case model.KnowledgeBaseTypeFAQ:
			return &kbs[i]
		case model.KnowledgeBaseTypeRAG:
			if fallbackIdx < 0 {
				fallbackIdx = i
			}
		}
	}
	if fallbackIdx < 0 {
		return nil
	}
	return &kbs[fallbackIdx]
}

func (o *SmartCSOrchestrator) embedFAQQuery(ctx context.Context, text string) []float32 {
	defer func() {
		if r := recover(); r != nil {
			logger.Errorf("[panic-recover] %T: %v\n%s", r, r, string(debug.Stack()))
		}
	}()
	vec, err := o.faqEmbedder.EmbedOne(ctx, o.faqEmbedder.DefaultConfig(), text)
	if err != nil || len(vec) == 0 {
		return nil
	}
	return vec
}

func (o *SmartCSOrchestrator) lookupFAQAnswerCacheAtThreshold(ctx context.Context, kbID, promptVersion string, vec []float32, result *HandleResult, threshold float64) (*HandleResult, bool) {
	defer func() {
		if r := recover(); r != nil {
			logger.Warnf("[ragcache] lookup panic (kb_id=%s): %v\n%s", kbID, r, debug.Stack())
		}
	}()
	lr, err := o.faqCache.Lookup(ctx, ragcache.LookupRequest{
		KBID:          kbID,
		PromptVersion: promptVersion,
		QueryVector:   vec,
	})
	if err != nil || lr == nil || lr.Tier == ragcache.TierMiss || strings.TrimSpace(lr.Answer) == "" {
		return nil, false
	}
	// 置信度取召回相似度：语义层是实际余弦值，精确层按定义就是 1（见 rag/cache/service.go）。
	// 恒 1.0 会绕过置信度阈值→转人工的下游判断，缓存命中变成"免检通道"；
	// 相似度低于阈值时仍走正常降级链。
	//
	// 判据必须在改动 result 之前：调用方把同一个 result 交给后面的生成路径，
	// 这里先写 Reply/AIReplied 再返回 false，等于"缓存没命中"的那次回答带着一份缓存答案的形状走出去。
	if lr.Similarity < threshold {
		logger.Ctx(ctx).Info().
			Str("kb_id", kbID).
			Float64("similarity", lr.Similarity).
			Float64("threshold", threshold).
			Msg("[ragcache] similarity below confidence threshold, skip cache hit")
		return nil, false
	}
	if o.enableAutoReply {
		if _, err := o.sessionRepo.AcceptCachedAIReply(ctx, result.SessionID, lr.Answer, o.maxAIConsecutive); err != nil {
			logger.Ctx(ctx).Warn().Str("session_id", result.SessionID).
				Msg("[ragcache] session accounting unconfirmed; continue normal generation")
			return nil, false
		}
	}
	logger.Ctx(ctx).Info().
		Str("kb_id", kbID).
		Str("prompt_version", promptVersion).
		Str("tier", string(lr.Tier)).
		Float64("similarity", lr.Similarity).
		Msg("[ragcache] FAQ answer cache HIT, skip LLM generation")
	result.HandlerType = model.HandlerTypeAI
	result.AIReplied = true
	result.Reply = lr.Answer
	result.Confidence = lr.Similarity
	return result, true
}

func (o *SmartCSOrchestrator) findOrCreateSession(ctx context.Context, in *IncomingContext) (*model.CustomerSession, error) {
	if in.IsGroup {
		groupKey := in.GroupID
		if groupKey == "" {
			groupKey = in.SenderID
		}
		derivedOneID := "group:" + groupKey
		now := time.Now()
		dncBlocked := o.checkDNCBlocked(ctx, derivedOneID)
		stableSessionID := fmt.Sprintf("sess_%s_%s_%s", string(in.Platform), in.AccountID, derivedOneID)
		if id, err := o.sessionRepo.UpsertByOneID(ctx, string(in.Platform), in.AccountID, derivedOneID, derivedOneID, in.GroupName, in.Content, &now, dncBlocked); err != nil {
			staleID := fmt.Sprintf("sess_%d_%s", time.Now().UnixNano(), safeMessageID(in.MessageID))
			logger.Ctx(ctx).Warn().Err(err).Str("stable_id", stableSessionID).Str("stale_id", staleID).
				Msg("[Orchestrator] 群聊 UpsertByOneID 失败，降级用 stale session_id")
			session := &model.CustomerSession{
				SessionID:     staleID,
				Platform:      in.Platform,
				AccountID:     in.AccountID,
				UserID:        derivedOneID,
				OneID:         derivedOneID,
				UserName:      in.GroupName,
				Status:        model.SessionStatusPending,
				Priority:      0,
				LastMessage:   in.Content,
				LastMessageAt: &now,
				LastMessageBy: "user",
				HandlerType:   model.HandlerTypeAI,
				DNCBlocked:    dncBlocked,
			}
			if err := o.sessionRepo.Create(ctx, session); err != nil {
				return nil, err
			}
			return session, nil
		} else if id != "" {
			return o.sessionRepo.GetByIDString(ctx, id)
		}
		staleID := fmt.Sprintf("sess_%d_%s", time.Now().UnixNano(), safeMessageID(in.MessageID))
		session := &model.CustomerSession{
			SessionID:     staleID,
			Platform:      in.Platform,
			AccountID:     in.AccountID,
			UserID:        derivedOneID,
			OneID:         derivedOneID,
			UserName:      in.GroupName,
			Status:        model.SessionStatusPending,
			Priority:      0,
			LastMessage:   in.Content,
			LastMessageAt: &now,
			LastMessageBy: "user",
			HandlerType:   model.HandlerTypeAI,
			DNCBlocked:    dncBlocked,
		}
		if err := o.sessionRepo.Create(ctx, session); err != nil {
			return nil, err
		}
		return session, nil
	}

	if in.SessionID != "" {
		if existing, err := o.sessionRepo.GetByIDString(ctx, in.SessionID); err == nil && existing != nil {
			return existing, nil
		}
	}

	if in.OneID != "" {
		if existing, err := o.sessionRepo.GetActiveByOneID(ctx, in.OneID); err == nil && existing != nil {
			return existing, nil
		}
	}

	if existing, err := o.sessionRepo.GetActiveByUserID(ctx, in.SenderID); err == nil && existing != nil {
		return existing, nil
	}

	derivedOneID := in.OneID
	if derivedOneID == "" {
		derivedOneID = fmt.Sprintf("%s:%s", in.Platform, in.SenderID)
	}
	dncBlocked := o.checkDNCBlocked(ctx, derivedOneID)
	now := time.Now()
	stableSessionID := fmt.Sprintf("sess_%s_%s_%s", string(in.Platform), in.AccountID, derivedOneID)
	if id, err := o.sessionRepo.UpsertByOneID(ctx, string(in.Platform), in.AccountID, derivedOneID, in.SenderID, in.SenderName, in.Content, &now, dncBlocked); err != nil {
		staleID := fmt.Sprintf("sess_%d_%s", time.Now().UnixNano(), safeMessageID(in.MessageID))
		logger.Ctx(ctx).Warn().Err(err).Str("stable_id", stableSessionID).Str("stale_id", staleID).Msg("[Orchestrator] UpsertByOneID 失败，降级用 stale session_id")
		session := &model.CustomerSession{
			SessionID:     staleID,
			Platform:      in.Platform,
			AccountID:     in.AccountID,
			UserID:        in.SenderID,
			OneID:         derivedOneID,
			UserName:      in.SenderName,
			Status:        model.SessionStatusPending,
			Priority:      0,
			LastMessage:   in.Content,
			LastMessageAt: &now,
			LastMessageBy: "user",
			HandlerType:   model.HandlerTypeAI,
			DNCBlocked:    dncBlocked,
		}
		if err := o.sessionRepo.Create(ctx, session); err != nil {
			return nil, err
		}
		return session, nil
	} else if id != "" {
		return o.sessionRepo.GetByIDString(ctx, id)
	}
	staleID := fmt.Sprintf("sess_%d_%s", time.Now().UnixNano(), safeMessageID(in.MessageID))
	session := &model.CustomerSession{
		SessionID:     staleID,
		Platform:      in.Platform,
		AccountID:     in.AccountID,
		UserID:        in.SenderID,
		OneID:         derivedOneID,
		UserName:      in.SenderName,
		Status:        model.SessionStatusPending,
		Priority:      0,
		LastMessage:   in.Content,
		LastMessageAt: &now,
		LastMessageBy: "user",
		HandlerType:   model.HandlerTypeAI,
		DNCBlocked:    dncBlocked,
	}
	if err := o.sessionRepo.Create(ctx, session); err != nil {
		return nil, err
	}
	return session, nil
}

func (o *SmartCSOrchestrator) checkDNCBlocked(ctx context.Context, oneID string) bool {
	if o.dncChecker == nil || oneID == "" {
		return false
	}
	if o.dncChecker.IsBlocked(ctx, oneID, "") {
		logger.Ctx(ctx).Warn().
			Str("one_id", oneID).
			Msg("[CS-P0-1] Orchestrator 创建会话时命中全局退订，标记 DNCBlocked=true 但允许创建")
		return true
	}
	return false
}

func (o *SmartCSOrchestrator) saveInboundMessage(ctx context.Context, session *model.CustomerSession, in *IncomingContext) error {
	if existing, _ := o.messageRepo.FindRecentDuplicate(ctx, session.SessionID, "user", in.SenderID, in.Content, 5*time.Second); existing != nil {
		return nil
	}
	msg := &model.SessionMessage{
		SessionID:   session.SessionID,
		Content:     in.Content,
		ContentType: model.MessageTypeText,
		MediaURL:    model.TruncateMediaURL(in.MediaURL),
		SenderType:  "user",
		SenderID:    in.SenderID,
		SenderName:  in.SenderName,
	}
	return o.messageRepo.Create(ctx, msg)
}

func (o *SmartCSOrchestrator) saveOutboundMessage(ctx context.Context, session *model.CustomerSession, content string, aiGenerated bool) error {
	senderType := "agent"
	if aiGenerated {
		senderType = "ai"
	}
	if existing, _ := o.messageRepo.FindRecentDuplicate(ctx, session.SessionID, senderType, "ai_assistant", content, 5*time.Second); existing != nil {
		return nil
	}
	msg := &model.SessionMessage{
		SessionID:     session.SessionID,
		CorrelationID: OutboundCorrelationFromContext(ctx),
		Content:       content,
		ContentType:   model.MessageTypeText,
		SenderType:    senderType,
		SenderID:      "ai_assistant",
		SenderName:    "AI 助手",
	}
	return o.messageRepo.Create(ctx, msg)
}

// badCaseMarkTimeout 给后台留痕留的时间窗，口径与 orderDraftProduceTimeout 同一条。
const badCaseMarkTimeout = 10 * time.Second

// badCaseTurnNotAnAnswer 判"这一轮压根没产出可评的答案"。
//
// 三类轮次必须挡在留痕之外，否则零命中判据会把它们记成"知识库缺料"（AC③ 的
// D→A 就是照这份清单去补文档的，混进去一条就是让知识库去补一个不存在的缺口）：
//   - 转人工：回复是 `[系统自动转人工] …` 这句系统公告，不是模型答的；而"这轮要人接"
//     这件事在人工任务队列里已经有一行，记进坏例等于同一事实两个去处；
//   - 追问澄清：问句本身含糊到被判成需要澄清，此时"没检回内容"分不清是缺料还是问法不清；
//   - 生成失败：回复是兜底文案（脚本 / "抱歉, 服务暂时不可用"），把容量故障记成知识缺口。
//
// 三个信号都取自 resp 的结构化字段，**不看 Steps 里有没有 5_recall_rag**：并行引擎
// （HandleParallel）把检索放进 phase0、根本不写那个步骤名，按步骤名设闸会把并行流量
// 整条静默掉。生成那一步反过来用"显式 fail"而不是"没有 ok"：layer1 fastpath 命中时
// 也是没有该步骤，那是真答案，该留痕。
func badCaseTurnNotAnAnswer(resp *SalesResponse) bool {
	if resp.TransferredToHuman {
		return true
	}
	if resp.Intent != nil && resp.Intent.IntentType == IntentClarify {
		return true
	}
	for _, step := range resp.Steps {
		if step.Step == "6_generate_candidate" && step.Status == "fail" {
			return true
		}
	}
	return false
}

// markBadCase 把"这一轮回答的事实"交给 Bad Case 底座（T-P8-03 / AC① 的唯一生产入口）。
//
// 四点口径，前三点与上面 runOrderDraftProduce 同一套取舍：
//   - **先过门槛再起协程**：ShouldMark 是纯函数（不碰库），绝大多数回答过不了这道门，
//     在这里判掉就省掉每轮一条永远不用的 goroutine；判据本身仍只在 service 层一份；
//   - 异步 + recover + 独立 ctx：留痕要写库，库慢或炸都不能把会话响应拖住、带崩；
//     传进来的 ctx 此刻已随请求返回而取消，所以必须挂新 ctx 而不能沿用；
//     新 ctx 要带上原 ctx 的租户归属（BackgroundWithTenant），否则多租户下
//     bad_cases 写入会被隔离 callback fail-closed 拒绝（"ctx 未绑定"）；
//   - marker 为 nil（底座未装配）时零动作，本行不改变挂载前的行为；
//   - **在门槛之前先过 badCaseTurnNotAnAnswer**：门槛只看数（置信度、检回数），
//     看不见"这句根本不是回答"，而它排在第一道的后果正是转人工那轮被记成知识缺口。
func (o *SmartCSOrchestrator) markBadCase(
	ctx context.Context,
	sessionID string,
	resp *SalesResponse,
	in *IncomingContext,
	dec *dto.ConfidenceDecision,
	confidence, threshold float64,
) {
	mark := o.badCaseMark
	if mark == nil || resp == nil || in == nil {
		return
	}
	if badCaseTurnNotAnAnswer(resp) {
		return
	}
	input := BadCaseMarkInput{
		SessionID:      sessionID,
		MessageID:      in.MessageID,
		IntentType:     badCaseIntentOf(resp),
		QueryText:      in.Content,
		AnswerText:     resp.Reply,
		Confidence:     confidence,
		Threshold:      threshold,
		RetrievedCount: len(resp.RAGChunks),
	}
	if _, _, ok := ShouldMark(input); !ok {
		return
	}
	if dec != nil {
		input.SignalID = dec.SignalID
		// 决策档与否决规则一起写进理由：坏例队列里"低于阈值"和"被否决规则打成 0"
		// 是两件完全不同的事，只看 confidence 这一列的人分不开它们。
		input.MarkReason = fmt.Sprintf("；决策档 %s", dec.DecisionBand)
		if dec.VetoTriggered != "" {
			input.MarkReason += fmt.Sprintf("、否决规则 %s", dec.VetoTriggered)
		}
	}
	reply := input.AnswerText
	if strings.TrimSpace(reply) == "" {
		// 空回复不该留痕：本处的样本是给评测集用的"这句答错了"，
		// 空串进去只会变成下游一条无法判定的样本（降级链的出口在上面已经 return 了）。
		return
	}
	go func(in BadCaseMarkInput) {
		defer func() {
			if r := recover(); r != nil {
				logger.Warnf("[bad-case] 留痕 panic 已 recover，不影响会话主链路: %v\n%s", r, debug.Stack())
			}
		}()
		ctx, cancel := context.WithTimeout(tenant.BackgroundWithTenant(ctx), badCaseMarkTimeout)
		defer cancel()
		mark(ctx, in)
	}(input)
}

func badCaseIntentOf(resp *SalesResponse) string {
	if resp == nil || resp.Intent == nil {
		return ""
	}
	return resp.Intent.IntentType
}

// saveAISuggestion 落一条 AI 建议。
//
// confidence 由调用方给，不再在这里重算一次：此前它调 extractConfidence，于是**一轮
// 回答会跑两次聚合**，而每次 Aggregate 都异步写一行 confidence_signals（见
// confidence/aggregator.go 的 saveSignalAsync）—— 两个 signal_id、两条快照，
// 下游按信号数算的任何指标都翻倍，而 T-P8-03 的坏例到底该挂哪个 signal_id 也无从判。
func (o *SmartCSOrchestrator) saveAISuggestion(ctx context.Context, sessionID string, resp *SalesResponse, userText string, confidence float64) uint {
	if o.suggestionRepo == nil || resp == nil || resp.Reply == "" {
		return 0
	}
	suggestion := &model.AISuggestion{
		SessionID:  sessionID,
		Suggestion: resp.Reply,
		Confidence: confidence,
		Source:     "sales_engine",
	}
	if err := o.suggestionRepo.Create(ctx, suggestion); err != nil {
		return 0
	}
	return suggestion.ID
}

func (o *SmartCSOrchestrator) markSuggestionUsed(ctx context.Context, id uint) error {
	if id == 0 || o.suggestionRepo == nil {
		return nil
	}
	return o.suggestionRepo.MarkAsUsed(ctx, id, 0)
}

// handoffNoticeFor 按"有没有真把某个坐席叫上来"挑一句客户可见的转接公告。
func handoffNoticeFor(assigned bool) string {
	if assigned {
		return agent_runtime.HandoffCustomerNotice
	}
	return agent_runtime.HandoffQueueNotice
}

// transferToHuman 把会话交给人工；本轮真的从 AI 手里接走时，给 result 挂上一句客户
// 可见的公告（result 传 nil 的调用方——后台补投待办那一类——不需要公告）。
//
// 公告在函数内决定、且必须在改写 session.HandlerType 之前取"接走前是谁"，两点都是硬约束：
//   - 调用方拿到 session 时 handler 已经是人，事后再问就永远得到"本来就在人工手里"，
//     一句公告也发不出去；
//   - 已经在人工手里的会话不重复播报，否则客户等待期连发三条消息就是三条公告，
//     人工等待变成刷屏。
//
// 措辞分档靠 autoAssignToAgent 的返回值：它只在真选中在线坐席时返回 nil
// （查不到在线坐席返回「无在线客服」），所以那个 err 就是"人到底来没来"的凭据。
// 承诺落在会话状态本身（waiting + human + 队列里这一条），不落在待办行 ——
// 待办投递失败只记 Error 由人工补投，会话此刻确实已经算转过去了。
func (o *SmartCSOrchestrator) transferToHuman(
	ctx context.Context,
	session *model.CustomerSession,
	reason string,
	result *HandleResult,
) error {
	newlyHandoff := session.HandlerType != model.HandlerTypeHuman
	session.Status = model.SessionStatusWaiting
	session.HandlerType = model.HandlerTypeHuman
	session.LastMessage = reason

	if session.HandoffAt == nil {
		now := time.Now()
		session.HandoffAt = &now
		session.HandoffReason = reason
	}
	now := time.Now()
	session.LastMessageAt = &now
	session.AIReplyCount = 0
	if err := o.sessionRepo.Update(ctx, session); err != nil {
		logger.Ctx(ctx).Error().Err(err).Msg("[transferToHuman] update session status failed")
		return err
	}

	sysMsg := &model.SessionMessage{
		SessionID:   session.SessionID,
		Content:     "【系统】" + reason,
		ContentType: model.MessageTypeText,
		SenderType:  "system",
		SenderID:    "system",
		SenderName:  "系统",
	}
	if err := o.messageRepo.Create(ctx, sysMsg); err != nil {
		logger.Ctx(ctx).Error().Err(err).Msg("[transferToHuman] create system message failed")
	}

	assigned := false
	if o.assignmentSvc != nil {
		if err := o.assignmentSvc.autoAssignToAgent(ctx, session, reason); err != nil {
			logger.Ctx(ctx).Error().Err(err).Msg("[transferToHuman] autoAssignToAgent failed")
		} else {
			assigned = true
		}
	}
	if newlyHandoff && result != nil {
		result.TransferNotice = handoffNoticeFor(assigned)
	}

	// 统一待办投递（T-P3-03 AC②）。三点口径：
	//   - 放在会话状态落库**之后**：待办的意义是"池子里有一行等着人去处理这条会话"，
	//     会话还没转过去就先投，坐席会领到一条 status 仍是 ai_handling 的会话；
	//   - 失败只告警不上抛：会话此刻已经是 waiting 了，回滚不了，而上抛会让调用方把
	//     整条消息处理判失败（客户那边其实已经转过去了）。漏投由这条 Error 日志兜底，
	//     它是本处唯一一处"待办可能缺"的已知缺口；
	//   - 幂等交给服务：同一次转人工被低置信度与情绪策略两个出口各叫一次、以及上一轮
	//     还没处理完就再转，都只会拿到同一条开放待办（用例逐条验过）。
	if err := o.produceHandoffTask(ctx, session, reason); err != nil {
		logger.Ctx(ctx).Error().Err(err).
			Str("session_id", session.SessionID).
			Msg("[transferToHuman] 投递人工待办失败（会话已转人工，但池子里没有这一行，需人工补投）")
	}
	return nil
}

// humanTaskProduceTimeout 给"转人工 → 写一条待办"留的时间窗。
//
// 一次读（查同 subject 的开放待办）+ 最多两次写（INSERT，或撞索引后回读），
// 5s 远超正常耗时；给上界是因为这段跑在请求 ctx 的续命上，库卡住时不能把请求吊死。
const humanTaskProduceTimeout = 5 * time.Second

// produceHandoffTask 投递一次会话待办；未注入生产者时零动作。
//
// ctx 用 WithoutCancel + 新上界，而不是直接沿用请求 ctx（与订单草稿那条**刻意不同**）：
// 草稿丢了可以重建、而且是后台附带产物，所以它异步跑；待办不行 —— 会话此刻已经被判成
// "等人工"，客户端断开、响应已返回都不改变"有人在等"这件事。若沿用请求 ctx，
// 客户端一断就把这条 INSERT 取消掉，结果正是本处要消灭的那个形态：
// 会话 waiting、池子里空无一物、谁也不知道。
func (o *SmartCSOrchestrator) produceHandoffTask(ctx context.Context, session *model.CustomerSession, reason string) error {
	if o.humanTaskProduce == nil {
		return nil
	}
	if session == nil {
		// 在这里先拒而不是让服务报"subject_id 为空"：那句错误在日志里指不回
		// "哪一次转人工"，而调用链上只有这一处会传 nil 会话。
		return fmt.Errorf("%w: transferToHuman 拿到了空会话，无法定位待办主体", ErrHumanTaskInputInvalid)
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), humanTaskProduceTimeout)
	defer cancel()
	return o.humanTaskProduce(ctx, session, reason)
}

func (o *SmartCSOrchestrator) incrementAIReplyCount(ctx context.Context, session *model.CustomerSession) error {
	now := time.Now()
	if err := o.sessionRepo.IncrementAIReplyCount(ctx, session.ID); err != nil {
		return fmt.Errorf("increment ai_reply_count: %w", err)
	}
	if err := o.sessionRepo.UpdateFields(ctx, session.ID, map[string]any{
		"status":          model.SessionStatusAIHandling,
		"last_message_at": &now,
	}); err != nil {
		logger.Ctx(ctx).Warn().Err(err).Uint("id", session.ID).Msg("[Orchestrator] UpdateFields after AI increment failed (non-fatal)")
	}

	session.AIReplyCount++
	session.Status = model.SessionStatusAIHandling
	session.LastMessageAt = &now
	return nil
}

func (o *SmartCSOrchestrator) isAgentOnline(ctx context.Context, agentID uint) (online bool) {
	defer func() {
		if r := recover(); r != nil {
			logger.Warnf("[Orchestrator] isAgentOnline panic: %v\n%s", r, debug.Stack())
			online = false
		}
	}()
	if o.agentRepo == nil {
		return false
	}
	agent, err := o.agentRepo.GetByAgentID(ctx, agentID)
	if err != nil || agent == nil {
		return false
	}
	return agent.Status == "online" || agent.Status == "busy"
}

func (o *SmartCSOrchestrator) isUrgentOrComplaint(ctx context.Context, content string) bool {
	return MatchUrgentKeywords(content)
}

// extractConfidence 算出本轮回答的置信度，并把**整份决策**一起交回去。
//
// 第二个返回值是 T-P8-03 加的：决策里带着 signal_id、否决规则名与当时的动态阈值，
// 而 Bad Case 要落的正是"凭什么判它低质"。此前这里把 dec 折成一个 float 就丢掉，
// 于是坏例只能自己再算一遍 —— 两处各算一次正是官方 G4 说的那种割裂。
// 拿不到决策（聚合器报错走启发式）时回 nil，调用方必须判空。
// ragTopKOf 取智能体配置的期望召回条数（rag_top_k）。
//
// 它是 RAG 覆盖率的**分母**：覆盖率 = 实际召回条数 / 期望条数。取不到（没有挂载
// 智能体 / 未配置）时回 0，采集器会退回"以实际召回条数为分母"。
func ragTopKOf(agentCtx *AgentContext) int {
	if agentCtx == nil {
		return 0
	}
	return agentCtx.RAGTopK
}

// isKnownIntent 判断本轮是否识别出了一个**具体**意图。
//
// 旧判据是 `IntentType != IntentUnknown`，把空串也算成"已知意图" —— 而线上 FAQ
// 的 intent 字段大多为空（FAQ 直答会把 entry.Intent 原样带进来），于是
// FAQ 已经用标准答案答出来了，仍被"低置信 + 已知意图"判据推翻去转人工。
// 空意图的正确含义是"没识别出具体意图"，不该参与置信度转人工判据。
func isKnownIntent(intent *dto.RecognizeResult) bool {
	if intent == nil {
		return false
	}
	t := strings.TrimSpace(intent.IntentType)
	return t != "" && t != IntentUnknown
}

// isDefiniteAnswer 判断本条回复是否来自确定答案（FAQ 标准答案等）。
func isDefiniteAnswer(resp *SalesResponse) bool {
	return resp != nil && resp.DefiniteAnswer
}

// shouldTransferOnLowConfidence 判"置信度低于阈值"要不要直接转人工。
//
// 口径：**只有决策区间明确落在 handoff 时才转**。
//
// 置信度聚合器已经把同一轮判成了四档区间，而这一层此前根本不看它 ——
// "低置信"一律等于"转人工"。于是 review（人工审核）与 llm_fallback（LLM 兜底）
// 两档被当成了 handoff：线上「介绍下项目」信号落在 review 档、置信度 0.62，
// 仍被判「AI 置信度不足 (0.62 < 0.70)」转人工 → 前端再提示「暂无坐席在线」。
// 这两档的语义本就是"先别急着转"，把它们等同于 handoff 是把决策区间白算了。
//
// band 为空（聚合器没给出区间，或走的是启发式回退路径）⇒ 退回旧口径：
// 只看置信度与阈值。保证老路径行为逐字不变。
func shouldTransferOnLowConfidence(band string, conf, threshold float64) bool {
	if conf >= threshold {
		return false
	}
	if band == "" {
		return true
	}
	return band == dto.BandHandoff
}

// extractConfidence 算出本轮回答的置信度（不指定检索期望条数）。
//
// 生产路径走 extractConfidenceWithTopK（要带上 rag_top_k 才算得准 RAG 覆盖率）；
// 这个薄包装保留给既有单测的调用契约。
func (o *SmartCSOrchestrator) extractConfidence(ctx context.Context, resp *SalesResponse, sessionID, userText string) (float64, *dto.ConfidenceDecision) { //nolint:unused //// 仅被 *_test.go 引用，生产路径未用
	return o.extractConfidenceWithTopK(ctx, resp, sessionID, userText, 0)
}

// extractConfidenceWithTopK 算出本轮回答的置信度，并把**整份决策**一起交回去。
//
// 第二个返回值是 T-P8-03 加的：决策里带着 signal_id、否决规则名与当时的动态阈值，
// 而 Bad Case 要落的正是"凭什么判它低质"。此前这里把 dec 折成一个 float 就丢掉，
// 于是坏例只能自己再算一遍 —— 两处各算一次正是官方 G4 说的那种割裂。
// 拿不到决策（聚合器报错走启发式）时回 nil，调用方必须判空。
//
// ragTopK 是本次检索的期望召回条数（智能体的 rag_top_k）：它决定 RAG 覆盖率的
// 分母。传 0 表示调用方拿不到该口径，采集器会退回"以实际召回条数为分母"。
func (o *SmartCSOrchestrator) extractConfidenceWithTopK(ctx context.Context, resp *SalesResponse, sessionID, userText string, ragTopK int) (float64, *dto.ConfidenceDecision) {
	if resp == nil {
		return 0, nil
	}
	if o.confidenceAgg != nil {
		in := &dto.SignalCollectionInput{
			SessionID:   sessionID,
			Text:        userText,
			RAGExecuted: len(resp.RAGChunks) > 0,
			RAGChunks:   resp.RAGChunks,
			RAGTopK:     ragTopK,
		}
		if resp.Intent != nil {
			in.IntentType = resp.Intent.IntentType
			in.RawIntentConf = resp.Intent.Confidence
		}
		if dec, err := o.confidenceAgg.Aggregate(ctx, in); err == nil && dec != nil {
			// T1 低置信回流：handoff/fallback 带沉淀为 unknown_question（异步非阻塞，nil 关闭）
			if o.refluxCollector != nil && (dec.DecisionBand == "handoff" || dec.DecisionBand == "fallback") {
				o.refluxCollector.Emit(reflux.Event{
					TenantID:     tenant.WriteTenantID(ctx),
					Question:     in.Text,
					Source:       model.UQSourceLowConfidence,
					SessionID:    in.SessionID,
					CustomerID:   in.CustomerID,
					IntentType:   in.IntentType,
					LowConfScore: dec.AggregatedConf,
				})
			}
			return dec.AggregatedConf, dec
		} else if err != nil {
			logger.Ctx(ctx).Warn().Err(err).Msg("[Orchestrator] confidence aggregate failed, fallback to heuristic")
		}
	}
	return o.fallbackConfidence(resp), nil
}

func (o *SmartCSOrchestrator) fallbackConfidence(resp *SalesResponse) float64 {
	if resp.Intent != nil && resp.Intent.Confidence > 0 {
		return resp.Intent.Confidence
	}
	score := 0.5
	if resp.Reply != "" {
		score += 0.1
	}
	if resp.Polished {
		score += 0.05
	}
	if resp.Audited && len(resp.AuditIssues) == 0 {
		score += 0.1
	}
	if len(resp.RAGChunks) > 0 {
		score += 0.05
	}
	if score > 1.0 {
		score = 1.0
	}
	return score
}

func safeMessageID(id string) string {
	if len(id) >= 8 {
		return id[:8]
	}
	if id == "" {
		return "nomsgid"
	}
	return id
}

// AgentTakeover 座席接管 AI 会话
// 当座席认为 AI 回复不合适时，可主动接管会话
func (o *SmartCSOrchestrator) AgentTakeover(ctx context.Context, sessionID string, agentID uint) (err error) {
	defer func() {
		if r := recover(); r != nil {
			logger.Warnf("[Orchestrator] repo panic: %v\n%s", r, debug.Stack())
			err = fmt.Errorf("session not found (repo panic): %s, %v", sessionID, r)
		}
	}()
	session, err := o.sessionRepo.GetBySessionID(ctx, sessionID)
	if err != nil || session == nil {
		return fmt.Errorf("session not found: %s", sessionID)
	}
	session.HandlerType = model.HandlerTypeHuman
	session.AgentID = agentID
	session.Status = model.SessionStatusHumanHandling
	now := time.Now()
	session.LastMessageAt = &now
	return o.sessionRepo.Update(ctx, session)
}

// AgentReply 座席手动回复（覆盖 AI 建议）
func (o *SmartCSOrchestrator) AgentReply(ctx context.Context, sessionID string, agentID uint, content string) (err error) {
	defer func() {
		if r := recover(); r != nil {
			logger.Warnf("[Orchestrator] repo panic: %v\n%s", r, debug.Stack())
			err = fmt.Errorf("session not found (repo panic): %s, %v", sessionID, r)
		}
	}()
	session, err := o.sessionRepo.GetBySessionID(ctx, sessionID)
	if err != nil || session == nil {
		return fmt.Errorf("session not found: %s", sessionID)
	}
	msg := &model.SessionMessage{
		SessionID:   sessionID,
		Content:     content,
		ContentType: model.MessageTypeText,
		SenderType:  "agent",
		SenderID:    fmt.Sprintf("%d", agentID),
	}
	if err := o.messageRepo.Create(ctx, msg); err != nil {
		return err
	}
	session.HumanReplyCount++
	session.LastMessage = content
	now := time.Now()
	session.LastMessageAt = &now
	session.LastMessageBy = "agent"

	if session.HandoffAt != nil && session.FirstHumanReplyAt == nil {
		session.FirstHumanReplyAt = &now
	}
	return o.sessionRepo.Update(ctx, session)
}
