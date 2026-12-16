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

type inboundCountedByCallerKey struct{}

func WithInboundCountedByCaller(ctx context.Context) context.Context {
	return context.WithValue(ctx, inboundCountedByCallerKey{}, true)
}

func inboundCountedByCaller(ctx context.Context) bool {
	v, _ := ctx.Value(inboundCountedByCallerKey{}).(bool)
	return v
}

type SmartCSOrchestrator struct {
	engine         *SalesEngine
	sessionSvc     *CustomerSessionService
	assignmentSvc  *SessionAssignmentService
	suggestionRepo *repository.AISuggestionRepository
	sessionRepo    *repository.CustomerSessionRepository
	messageRepo    *repository.SessionMessageRepository
	agentRepo      *repository.AgentStatusRepository
	kbRepo         *repository.KnowledgeBaseRepository

	contextBuilder      *ConversationContextBuilder
	contextFactProvider ContextFactProvider

	dispositionSvc *ConversationDispositionService

	csAgentSvc  *CustomerServiceAgentService
	identitySvc *CustomerIdentityService

	confidenceThreshold float64
	enableAutoReply     bool
	maxAIConsecutive    int

	confidenceAgg *confidencesvc.ConfidenceAggregator

	refluxCollector reflux.RefluxEmitter

	faqCache                 *ragcache.FAQAnswerCacheService
	faqEmbedder              llm.EmbeddingServiceInterface
	answerCacheWriteOnce     sync.Once
	answerCacheWriteSlots    chan struct{}
	answerCacheWriteCounters answerCacheWriteCounters

	dncChecker DoNotContactChecker

	orderDraftProduce func(ctx context.Context, customerID, ownerID string, resp *SalesResponse)

	humanTaskProduce func(ctx context.Context, session *model.CustomerSession, reason string) error

	badCaseMark func(ctx context.Context, in BadCaseMarkInput)
}

type OrchestratorConfig struct {
	ConfidenceThreshold float64
	EnableAutoReply     bool
	MaxAIConsecutive    int
}

func DefaultOrchestratorConfig() *OrchestratorConfig {
	cp := GlobalConfigParam()
	return &OrchestratorConfig{
		ConfidenceThreshold: cp.GetFloat(context.Background(), "smart_cs", "confidence_threshold", 0.7),
		EnableAutoReply:     cp.GetBool(context.Background(), "smart_cs", "enable_auto_reply", true),
		MaxAIConsecutive:    cp.GetInt(context.Background(), "smart_cs", "max_ai_consecutive", 10),
	}
}

func (o *SmartCSOrchestrator) SetSuggestionRepo(repo *repository.AISuggestionRepository) {
	if repo != nil {
		o.suggestionRepo = repo
	}
}

func (o *SmartCSOrchestrator) SetContextBuilder(builder *ConversationContextBuilder) {
	if o != nil {
		o.contextBuilder = builder
	}
}

func (o *SmartCSOrchestrator) SetContextFactProvider(p ContextFactProvider) {
	if o != nil {
		o.contextFactProvider = p
	}
}

func (o *SmartCSOrchestrator) SetConversationDispositionService(svc *ConversationDispositionService) {
	if o != nil {
		o.dispositionSvc = svc
	}
}

func (o *SmartCSOrchestrator) SetRefluxCollector(c reflux.RefluxEmitter) {
	o.refluxCollector = c
}

func (o *SmartCSOrchestrator) SetConfidenceAggregator(agg *confidencesvc.ConfidenceAggregator) {
	o.confidenceAgg = agg
}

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

func (o *SmartCSOrchestrator) SetFAQAnswerCache(svc *ragcache.FAQAnswerCacheService, embedder llm.EmbeddingServiceInterface) {
	o.faqCache = svc
	o.faqEmbedder = embedder
}

func (o *SmartCSOrchestrator) SetCustomerServiceAgentService(ctx context.Context, svc *CustomerServiceAgentService) {
	o.csAgentSvc = svc
}

func (o *SmartCSOrchestrator) SetIdentityService(svc *CustomerIdentityService) {
	o.identitySvc = svc
}

func (o *SmartCSOrchestrator) SetDNCChecker(checker DoNotContactChecker) {
	o.dncChecker = checker
}

func (o *SmartCSOrchestrator) SetOrderDraftProducer(produce func(ctx context.Context, customerID, ownerID string, resp *SalesResponse)) {
	o.orderDraftProduce = produce
}

func (o *SmartCSOrchestrator) SetHumanTaskProducer(produce func(ctx context.Context, session *model.CustomerSession, reason string) error) {
	o.humanTaskProduce = produce
}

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

func (o *SmartCSOrchestrator) Mode(ctx context.Context) string { return string(model.AgentModePassive) }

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

	ConversationID  string
	BusSessionID    string
	BusLLMSessionID string
	Direction       string
	OriginalSentAt  time.Time
	PlatformMsgID   string
	CorrelationID   string

	ContextView        *agentcontext.AgentConversationContext
	Visibility         agentcontext.Visibility
	Audience           []string
	ReplyAuthorization *ReplyAuthorizationDecision

	NoFastpath bool

	SessionID string
}

func salesRequestFromIncomingContext(sessionID, customerID string, in *IncomingContext) *dto.SalesRequest {
	if in == nil {
		in = &IncomingContext{}
	}
	accountID, _ := strconv.ParseUint(strings.TrimSpace(in.AccountID), 10, 64)
	request := &dto.SalesRequest{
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
		AccountID:       uint(accountID),
	}
	if in.ReplyAuthorization != nil {
		request.PolicyVersion = uint64(in.ReplyAuthorization.PolicyVersion)
	}
	return request
}

type HandleResult struct {
	SessionID         string            `json:"session_id"`
	HandlerType       model.HandlerType `json:"handler_type"`
	AIReplied         bool              `json:"ai_replied"`
	Reply             string            `json:"reply,omitempty"`
	Confidence        float64           `json:"confidence"`
	Transferred       bool              `json:"transferred"`
	TransferReason    string            `json:"transfer_reason,omitempty"`
	TransferNotice    string            `json:"transfer_notice,omitempty"`
	Cards             []model.RichCard  `json:"cards,omitempty"`
	SuggestionID      uint              `json:"suggestion_id,omitempty"`
	SalesResponse     *SalesResponse    `json:"sales_response,omitempty"`
	Citations         []dto.Citation    `json:"citations,omitempty"`
	Degraded          bool              `json:"degraded,omitempty"`
	IntentType        string            `json:"intent_type,omitempty"`
	GroupReplyBlocked bool              `json:"group_reply_blocked,omitempty"`
	GroupReplyReasons []string          `json:"group_reply_reasons,omitempty"`

	EffectiveAgentID       uint   `json:"effective_agent_id,omitempty"`
	MaxAIConsecutive       int    `json:"max_ai_consecutive"`
	MaxAIConsecutiveSource string `json:"max_ai_consecutive_source,omitempty"`
	AIReplyCountBefore     int    `json:"ai_reply_count_before"`
	AIReplyCountAfter      int    `json:"ai_reply_count_after"`
	AIReplyCountUpdated    bool   `json:"ai_reply_count_updated"`
	CacheHit               bool   `json:"cache_hit"`
	CacheReplyUsed         bool   `json:"cache_reply_used"`
	processingErr          error
}

func (result *HandleResult) AppendConsecutiveReplyPolicy(output map[string]any) {
	if result == nil || result.MaxAIConsecutiveSource == "" || output == nil {
		return
	}
	output["effective_agent_id"] = result.EffectiveAgentID
	output["max_ai_consecutive"] = result.MaxAIConsecutive
	output["max_ai_consecutive_source"] = result.MaxAIConsecutiveSource
	output["ai_reply_count_before"] = result.AIReplyCountBefore
	output["ai_reply_count_after"] = result.AIReplyCountAfter
	output["ai_reply_count_updated"] = result.AIReplyCountUpdated
	output["cache_hit"] = result.CacheHit
	output["cache_reply_used"] = result.CacheReplyUsed
}

func (o *SmartCSOrchestrator) resolveReplyAgent(ctx context.Context, seatUserID uint, channelAgent *AgentContext) *AgentContext {
	if seatUserID == 0 || o.csAgentSvc == nil || o.agentRepo == nil {
		return channelAgent
	}
	seat, err := o.agentRepo.GetByAgentID(ctx, seatUserID)
	if err != nil || seat == nil {
		logger.Ctx(ctx).Warn().Err(err).Uint("seat_user_id", seatUserID).Msg("[Orchestrator] 无法获取座席状态，沿用渠道智能体")
		return channelAgent
	}
	seatAgent, err := o.csAgentSvc.LoadAgentForSeat(ctx, seat.ID)
	if err != nil {
		logger.Ctx(ctx).Warn().Err(err).Uint("agent_status_id", seat.ID).Msg("[Orchestrator] 加载座席主智能体失败，沿用渠道智能体")
		return channelAgent
	}
	if seatAgent == nil {
		return channelAgent
	}
	return seatAgent
}

func (o *SmartCSOrchestrator) applyConsecutiveReplyPolicy(ctx context.Context, result *HandleResult, agent *AgentContext, count int) {
	result.AIReplyCountBefore = count
	result.AIReplyCountAfter = count
	result.AIReplyCountUpdated = false
	if agent != nil {
		result.EffectiveAgentID = agent.AgentID
		if agent.MaxAIConsecutive > 0 {
			result.MaxAIConsecutive = agent.MaxAIConsecutive
			result.MaxAIConsecutiveSource = "agent"
			return
		}
	}
	result.MaxAIConsecutive = GlobalConfigParam().GetInt(ctx, "smart_cs", "max_ai_consecutive", o.maxAIConsecutive)
	result.MaxAIConsecutiveSource = "global"
}

func (o *SmartCSOrchestrator) HandleIncoming(ctx context.Context, in *IncomingContext) (*HandleResult, error) {
	return o.HandleIncomingWithAgent(ctx, in, nil)
}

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
		policy := make(map[string]any, 7)
		result.AppendConsecutiveReplyPolicy(policy)
		logger.Ctx(ctx).Info().
			Str("session_id", result.SessionID).
			Str("message_id", in.MessageID).
			Fields(policy).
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

	if !o.enableAutoReply || !GlobalConfigParam().GetBool(ctx, "smart_cs", "enable_auto_reply", true) {
		result.HandlerType = model.HandlerTypeHuman
		result.Transferred = true
		result.TransferReason = "自动回复已关闭，转人工跟进"
		logger.Ctx(ctx).Info().Str("reason", "smart_cs_auto_reply_disabled").Msg("[Orchestrator] 自动回复已关闭，保留客户入站并静默转人工")
		if session.HandlerType != model.HandlerTypeHuman {
			if err := o.transferToHuman(ctx, session, result.TransferReason, nil); err != nil {
				return nil, err
			}
		}
		return result, nil
	}
	finalAgentCtx := o.resolveReplyAgent(ctx, session.AgentID, agentCtxFromChannel)
	o.applyConsecutiveReplyPolicy(ctx, result, finalAgentCtx, session.AIReplyCount)
	if result.MaxAIConsecutive > 0 && session.AIReplyCount >= result.MaxAIConsecutive {
		result.HandlerType = model.HandlerTypeHuman
		result.Transferred = true
		result.TransferReason = fmt.Sprintf("AI 连续回复已达上限 (%d 次)，转人工跟进", result.MaxAIConsecutive)
		if err := o.transferToHuman(ctx, session, result.TransferReason, result); err != nil {
			return nil, err
		}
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

	if in.ReplyAuthorization != nil && in.ReplyAuthorization.NeedsClarification {
		result.AIReplied = true
		result.Reply = replyAuthorizationClarificationText
		return result, nil
	}

	if o.engine == nil {
		result.HandlerType = model.HandlerTypeHuman
		result.Transferred = true
		result.TransferReason = "AI 引擎未就绪，转人工"
		_ = o.transferToHuman(ctx, session, result.TransferReason, result)
		return result, nil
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
			if res != nil && res.processingErr != nil {
				return nil, res.processingErr
			}
			if res != nil && res.CacheReplyUsed && in.IsGroup {
				if gd := CheckGroupReplyGateTexts(in.IsGroup, in.ContextView, in.SenderID, res.Reply); !gd.Allowed {
					res.AIReplied = false
					res.Reply = ""
					res.GroupReplyBlocked = true
					res.GroupReplyReasons = gd.Reasons
				}
			}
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
	conf, confDec := o.extractConfidenceWithIncoming(ctx, salesResp, session.SessionID, in.Content, in, ragTopKOf(finalAgentCtx))
	result.Confidence = conf
	result.Cards = RichCardsFromDTO(salesResp.Cards)
	result.Citations = salesResp.Citations

	suggestionID := o.saveAISuggestion(ctx, session.SessionID, salesResp, in.Content, conf)
	result.SuggestionID = suggestionID

	threshold := o.confidenceThreshold
	if finalAgentCtx != nil && finalAgentCtx.ConfidenceThreshold > 0 {
		threshold = finalAgentCtx.ConfidenceThreshold
	}
	effectiveConf := result.Confidence
	result.Confidence = effectiveConf
	o.markBadCase(ctx, session.SessionID, salesResp, in, confDec, effectiveConf, threshold)
	safeIntent := salesResp.Intent != nil &&
		(salesResp.Intent.IntentType == IntentGreeting || salesResp.Intent.IntentType == IntentSocial)
	band := ""
	if confDec != nil {
		band = confDec.DecisionBand
	}
	shouldTransfer := salesResp.TransferredToHuman ||
		(!isDefiniteAnswer(salesResp) && !safeIntent && shouldTransferOnLowConfidence(band, effectiveConf, threshold))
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

	privacyTexts := make([]string, 0, len(salesResp.Cards)*3)
	for _, card := range salesResp.Cards {
		privacyTexts = append(privacyTexts, card.Title, card.Subtitle, card.Description, card.ImageURL, card.ThumbURL)
		for _, value := range card.Fields {
			privacyTexts = append(privacyTexts, value)
		}
		for _, button := range card.Buttons {
			privacyTexts = append(privacyTexts, button.Text, button.URL)
		}
	}
	if groupDecision := CheckGroupReplyGateTexts(in.IsGroup, in.ContextView, in.SenderID, salesResp.Reply, privacyTexts...); !groupDecision.Allowed {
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

	if o.engine != nil && salesResp.Intent != nil && salesResp.Intent.IntentType != "" {
		if recognizer, ok := o.engine.intent.(*IntentRecognizer); ok {
			customerID := strings.TrimSpace(in.OneID)
			if customerID == "" {
				customerID = strings.TrimSpace(session.UserID)
			}
			if customerID == "" {
				customerID = strings.TrimSpace(in.SenderID)
			}
			if customerID != "" {
				recognizer.triggerSOPByIntent(ctx, customerID, session.SessionID, salesResp.Intent.IntentType, result.Confidence)
			}
		}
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
		countErr := o.incrementAIReplyCount(ctx, session)
		utils.WarnErrKV("smartcs.incrementAIReplyCount", countErr, "session_id", session.SessionID, "ai_reply_count", strconv.Itoa(session.AIReplyCount+1))
		if countErr == nil {
			result.AIReplyCountAfter = session.AIReplyCount
			result.AIReplyCountUpdated = true
		}

		if !inboundCountedByCaller(ctx) {
			if err := o.sessionRepo.UpdateLastMessage(ctx, session.ID, salesResp.Reply, "ai"); err != nil {
				logger.Ctx(ctx).Warn().Err(err).
					Str("session_id", session.SessionID).
					Msg("[Orchestrator] UpdateLastMessage(ai) failed — message_count 可能不准")
			}
		}
		sla.Record(sla.SLOAIAutoReplyCoverage, true)
	}

	o.queueAnswerCacheWrite(ctx, answerCacheWrite{
		Incoming: in, Session: session, Agent: finalAgentCtx, KBVersion: faqKBVersion,
		Namespace: faqPromptVer, KBID: faqKBID, Vector: faqVec,
		SourceKBUpdatedAt: faqSourceKBUpdatedAt, Response: salesResp,
	})

	if o.orderDraftProduce != nil {
		go o.runOrderDraftProduce(tenant.BackgroundWithTenant(ctx), session.UserID, salesResp)
	}

	return result, nil
}

const orderDraftProduceTimeout = 10 * time.Second

func (o *SmartCSOrchestrator) runOrderDraftProduce(ctx context.Context, customerID string, resp *SalesResponse) {
	defer func() {
		if r := recover(); r != nil {
			logger.Warnf("[order-draft] 意向提取 panic 已 recover，不影响会话主链路: %v\n%s",
				r, debug.Stack())
		}
	}()
	produce := o.orderDraftProduce
	if produce == nil || resp == nil || strings.TrimSpace(resp.Reply) == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, orderDraftProduceTimeout)
	defer cancel()
	produce(ctx, customerID, "", resp)
}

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
	if lr.Similarity < threshold {
		logger.Ctx(ctx).Info().
			Str("kb_id", kbID).
			Float64("similarity", lr.Similarity).
			Float64("threshold", threshold).
			Msg("[ragcache] similarity below confidence threshold, skip cache hit")
		return nil, false
	}
	result.CacheHit = true
	if o.enableAutoReply {
		if result.MaxAIConsecutiveSource == "" {
			o.applyConsecutiveReplyPolicy(ctx, result, nil, 0)
		}
		accepted, err := o.sessionRepo.AcceptCachedAIReply(ctx, result.SessionID, lr.Answer, result.MaxAIConsecutive)
		if err != nil {
			if current, readErr := o.sessionRepo.GetByIDString(ctx, result.SessionID); readErr == nil && current != nil &&
				result.MaxAIConsecutive > 0 && current.AIReplyCount >= result.MaxAIConsecutive {
				result.AIReplyCountBefore = current.AIReplyCount
				result.AIReplyCountAfter = current.AIReplyCount
				result.HandlerType = model.HandlerTypeHuman
				result.Transferred = true
				result.TransferReason = fmt.Sprintf("AI 连续回复已达上限 (%d 次)，转人工跟进", result.MaxAIConsecutive)
				if transferErr := o.transferToHuman(ctx, current, result.TransferReason, result); transferErr != nil {
					logger.Ctx(ctx).Error().Err(transferErr).Str("session_id", result.SessionID).
						Msg("[ragcache] 缓存并发记账发现额度耗尽，但转人工状态未能保存")
					result.processingErr = transferErr
				}
				return result, true
			}
			logger.Ctx(ctx).Warn().Str("session_id", result.SessionID).
				Msg("[ragcache] session accounting unconfirmed; continue normal generation")
			result.CacheHit = false
			return nil, false
		}
		result.AIReplyCountBefore = accepted.AIReplyCount - 1
		result.AIReplyCountAfter = accepted.AIReplyCount
		result.AIReplyCountUpdated = true
	}
	logger.Ctx(ctx).Info().
		Str("kb_id", kbID).
		Str("prompt_version", promptVersion).
		Str("tier", string(lr.Tier)).
		Float64("similarity", lr.Similarity).
		Msg("[ragcache] FAQ answer cache HIT, skip LLM generation")
	result.HandlerType = model.HandlerTypeAI
	result.CacheReplyUsed = true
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

	if in.Platform == model.ChannelWeCom {
		if in.AccountID == "" || !validWeComMember(in.SenderID) {
			return nil, ErrWeComConfiguration
		}
		id, err := o.sessionRepo.UpsertByOneID(ctx, string(in.Platform), in.AccountID, in.SenderID, in.SenderID, in.SenderName, in.Content, nil, o.checkDNCBlocked(ctx, in.SenderID))
		if err != nil {
			return nil, err
		}
		return o.sessionRepo.GetBySessionIDPlatformAccountUser(ctx, id, in.Platform, in.AccountID, in.SenderID)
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

const badCaseMarkTimeout = 10 * time.Second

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
		input.MarkReason = fmt.Sprintf("；决策档 %s", dec.DecisionBand)
		if dec.VetoTriggered != "" {
			input.MarkReason += fmt.Sprintf("、否决规则 %s", dec.VetoTriggered)
		}
	}
	reply := input.AnswerText
	if strings.TrimSpace(reply) == "" {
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

func handoffNoticeFor(assigned bool) string {
	if assigned {
		return agent_runtime.HandoffCustomerNotice
	}
	return agent_runtime.HandoffQueueNotice
}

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
	if result != nil {
		result.AIReplyCountAfter = session.AIReplyCount
		result.AIReplyCountUpdated = true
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

	if err := o.produceHandoffTask(ctx, session, reason); err != nil {
		logger.Ctx(ctx).Error().Err(err).
			Str("session_id", session.SessionID).
			Msg("[transferToHuman] 投递人工待办失败（会话已转人工，但池子里没有这一行，需人工补投）")
	}
	return nil
}

const humanTaskProduceTimeout = 5 * time.Second

func (o *SmartCSOrchestrator) produceHandoffTask(ctx context.Context, session *model.CustomerSession, reason string) error {
	if o.humanTaskProduce == nil {
		return nil
	}
	if session == nil {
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

func ragTopKOf(agentCtx *AgentContext) int {
	if agentCtx == nil {
		return 0
	}
	return agentCtx.RAGTopK
}

func isKnownIntent(intent *dto.RecognizeResult) bool {
	if intent == nil {
		return false
	}
	t := strings.TrimSpace(intent.IntentType)
	return t != "" && t != IntentUnknown
}

func isDefiniteAnswer(resp *SalesResponse) bool {
	return resp != nil && resp.DefiniteAnswer
}

func shouldTransferOnLowConfidence(band string, conf, threshold float64) bool {
	if conf >= threshold {
		return false
	}
	return band == "" || band == dto.BandHandoff || band == dto.BandReview || band == dto.BandLLMFallback || band == dto.BandAuto
}

func (o *SmartCSOrchestrator) extractConfidence(ctx context.Context, resp *SalesResponse, sessionID, userText string) (float64, *dto.ConfidenceDecision) { //nolint:unused
	return o.extractConfidenceWithTopK(ctx, resp, sessionID, userText, 0)
}

func (o *SmartCSOrchestrator) extractConfidenceWithTopK(ctx context.Context, resp *SalesResponse, sessionID, userText string, ragTopK int) (float64, *dto.ConfidenceDecision) {
	return o.extractConfidenceWithIncoming(ctx, resp, sessionID, userText, nil, ragTopK)
}

func (o *SmartCSOrchestrator) extractConfidenceWithIncoming(ctx context.Context, resp *SalesResponse, sessionID, userText string, incoming *IncomingContext, ragTopK int) (float64, *dto.ConfidenceDecision) {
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
		if incoming != nil {
			in.CustomerID = incoming.OneID
			in.MessageID = incoming.MessageID
			if incoming.ContextView != nil {
				for _, recent := range incoming.ContextView.Recent {
					if strings.TrimSpace(recent.Content) != "" {
						in.LastTurns = append(in.LastTurns, strings.TrimSpace(recent.Content))
					}
				}
				if len(in.LastTurns) > 6 {
					in.LastTurns = in.LastTurns[len(in.LastTurns)-6:]
				}
			}
		}
		if resp.Memory != nil && len(in.LastTurns) == 0 {
			if strings.TrimSpace(resp.Memory.Summary) != "" {
				in.LastTurns = []string{strings.TrimSpace(resp.Memory.Summary)}
			}
		}
		if resp.Intent != nil {
			in.IntentType = resp.Intent.IntentType
			in.RawIntentConf = resp.Intent.Confidence
		}
		if dec, err := o.confidenceAgg.Aggregate(ctx, in); err == nil && dec != nil {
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
