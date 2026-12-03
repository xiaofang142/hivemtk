package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/model"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

func IsRecordNotFound(err error) bool {
	return errors.Is(err, gorm.ErrRecordNotFound)
}

func IsLeadScopeDenied(err error) bool {
	return errors.Is(err, repository.ErrLeadScopeDenied)
}

const (
	leadMiningQueueSize       = 8192
	leadMiningWorkers         = 4
	leadMiningHistorySize     = 20
	leadMiningConfigTTL       = 30 * time.Second
	leadMiningHighOpportunity = 70
)

type LeadJudgement struct {
	IsLead             bool              `json:"is_lead"`
	IntentScore        int               `json:"intent_score"`
	ClueType           string            `json:"clue_type"`
	MatchedKeywords    []string          `json:"matched_keywords"`
	MatchedTags        []string          `json:"matched_tags"`
	Summary            string            `json:"summary"`
	Confidence         float64           `json:"confidence"`
	Reason             string            `json:"reason"`
	LeadRole           string            `json:"lead_role"`
	FollowupSuggestion string            `json:"followup_suggestion"`
	Degraded           bool              `json:"degraded,omitempty"`
	ReactOutcome       *LeadReactOutcome `json:"react_outcome,omitempty"`
}

type LLMJudge interface {
	Judge(ctx context.Context, cfg *model.LeadMiningConfig, history []llm.ChatMessage) (*LeadJudgement, error)
}

type leadMiningConfigCacheEntry struct {
	config            *model.LeadMiningConfig
	loadedAt          time.Time
	serviceGeneration uint64
	tenantGeneration  uint64
}

type Service struct {
	cycleRepo          repository.LeadAnalysisCycleRepository
	messageGate        *AccountMessageGate
	queue              chan *model.MessageHub
	workers            int
	judge              LLMJudge
	custRepo           repository.CustomerRepository
	clueRepo           repository.ClueRepository
	cfgRepo            repository.LeadMiningConfigRepository
	hubRepo            *repository.MessageHubRepository
	channelResolver    *ChannelResolver
	mu                 sync.Mutex
	lastJudge          map[string]time.Time
	cfgCache           map[uint]leadMiningConfigCacheEntry
	cfgGeneration      map[uint]uint64
	cfgCacheGeneration uint64
	notifier           CustomerOwnerNotifier
	ruleService        *LeadRuleService
	ruleTargetFor      func(context.Context, *model.MessageHub) LeadRuleTarget
	hitsProvider       func(context.Context, DetectionInput) ([]model.LeadMiningHit, error)
	cancel             context.CancelFunc
	wg                 sync.WaitGroup

	configResolver        *LeadMiningConfigResolver
	contextViewProviderMu sync.RWMutex
	contextViewProvider   LeadContextViewProvider
}

var singleton *Service

var (
	leadMiningMu              sync.RWMutex
	leadMiningCapableChannels = map[string]struct{}{}
)

func SetLeadMiningChannels(names []string) {
	if len(names) == 0 {
		logger.Errorf("[lead-mining] SetLeadMiningChannels called with empty names; keep previous set")
		return
	}
	m := make(map[string]struct{}, len(names))
	for _, n := range names {
		if n != "" {
			m[n] = struct{}{}
		}
	}
	if len(m) == 0 {
		return
	}
	leadMiningMu.Lock()
	defer leadMiningMu.Unlock()
	leadMiningCapableChannels = m
}

func LeadMiningChannels() []string {
	leadMiningMu.RLock()
	defer leadMiningMu.RUnlock()
	names := make([]string, 0, len(leadMiningCapableChannels))
	for n := range leadMiningCapableChannels {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

func leadMiningChannelCapable(platform string) bool {
	leadMiningMu.RLock()
	defer leadMiningMu.RUnlock()
	_, ok := leadMiningCapableChannels[strings.ToLower(strings.TrimSpace(platform))]
	return ok
}

func NewLeadMiningService(clueRepo repository.ClueRepository) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	s := &Service{
		queue:          make(chan *model.MessageHub, leadMiningQueueSize),
		workers:        leadMiningWorkers,
		judge:          &leadReactDispatcherJudge{},
		custRepo:       repository.NewCustomerRepository(),
		clueRepo:       clueRepo,
		cfgRepo:        repository.NewLeadMiningConfigRepository(),
		hubRepo:        repository.NewMessageHubRepository(),
		cycleRepo:      repository.NewLeadAnalysisCycleRepository(),
		messageGate:    NewAccountMessageGate(),
		ruleService:    NewLeadRuleService(),
		lastJudge:      make(map[string]time.Time),
		cfgCache:       make(map[uint]leadMiningConfigCacheEntry),
		cfgGeneration:  make(map[uint]uint64),
		configResolver: NewLeadMiningConfigResolver(),
		cancel:         cancel,
	}
	singleton = s
	for i := 0; i < s.workers; i++ {
		s.wg.Add(1)
		utils.SafeGo(ctx, "lead-mining.worker", s.worker)
	}
	s.wg.Add(1)
	utils.SafeGo(ctx, "lead-mining.recovery", s.recoverLeadLoop)
	logger.Infof("[lead-mining] 服务已启动，worker=%d queue=%d", s.workers, leadMiningQueueSize)
	return s
}

func (s *Service) SetNotifier(n CustomerOwnerNotifier) {
	if s != nil && n != nil {
		s.notifier = n
	}
}

func ReloadConfigCache() {
	if singleton == nil {
		return
	}
	singleton.mu.Lock()
	singleton.invalidateConfigCacheLocked(nil)
	singleton.mu.Unlock()
}

func ReloadConfigCacheForTenant(tenantID uint) {
	if singleton == nil || tenantID == 0 {
		return
	}
	singleton.mu.Lock()
	singleton.invalidateConfigCacheLocked(&tenantID)
	singleton.mu.Unlock()
}

func (s *Service) invalidateConfigCacheLocked(tenantID *uint) {
	if s.cfgCache == nil {
		s.cfgCache = make(map[uint]leadMiningConfigCacheEntry)
	}
	if tenantID == nil {
		s.cfgCacheGeneration++
		s.cfgCache = make(map[uint]leadMiningConfigCacheEntry)
		return
	}
	if s.cfgGeneration == nil {
		s.cfgGeneration = make(map[uint]uint64)
	}
	delete(s.cfgCache, *tenantID)
	s.cfgGeneration[*tenantID]++
}

func GetStatus() map[string]any {
	s := singleton
	if s == nil {
		return map[string]any{"running": false, "message": "service not initialized"}
	}
	s.mu.Lock()
	recent := len(s.lastJudge)
	configLoaded := len(s.cfgCache) > 0
	s.mu.Unlock()
	return map[string]any{
		"running":          true,
		"workers":          s.workers,
		"queue_depth":      len(s.queue),
		"recent_processed": recent,
		"cfg_loaded":       configLoaded,
	}
}

func ListLeadMiningJudgements(ctx context.Context, page, limit int, platform, accountID, leadRole string, matched *bool) ([]model.LeadMiningJudgement, int64, error) {
	return repository.NewLeadMiningJudgementRepository().List(ctx, page, limit, platform, accountID, leadRole, matched)
}

func ListLeadMiningJudgementsScoped(ctx context.Context, accounts []string, page, limit int, platform, accountID, leadRole string, matched *bool) ([]model.LeadMiningJudgement, int64, error) {
	repo := repository.NewLeadMiningJudgementRepository()
	if accounts == nil {
		return repo.List(ctx, page, limit, platform, accountID, leadRole, matched)
	}
	if accountID != "" {
		allowed := false
		for _, a := range accounts {
			if strings.TrimSpace(a) == strings.TrimSpace(accountID) {
				allowed = true
				break
			}
		}
		if !allowed {
			return []model.LeadMiningJudgement{}, 0, nil
		}
		accounts = []string{accountID}
	}
	return repo.ListScoped(ctx, accounts, page, limit, platform, leadRole, matched)
}

func GetLeadMiningJudgementDetailScoped(ctx context.Context, judgementID string, accounts []string) (*model.LeadMiningJudgement, error) {
	if strings.TrimSpace(judgementID) == "" {
		return nil, fmt.Errorf("judgement_id 不能为空")
	}
	repo := repository.NewLeadMiningJudgementRepository()
	if accounts == nil {
		return repo.GetByID(ctx, judgementID)
	}
	return repo.GetByIDScoped(ctx, judgementID, accounts)
}

func (s *Service) Stop() {
	if s.cancel != nil {
		s.cancel()
	}
	s.wg.Wait()
}

func (s *Service) SetConfigResolver(r *LeadMiningConfigResolver) {
	if s != nil && r != nil {
		s.configResolver = r
	}
}

func leadMiningSkipHub(hub *model.MessageHub) bool {
	if hub == nil {
		return true
	}
	if hub.MsgType != "" && hub.MsgType != model.MsgTypeText {
		return true
	}
	content := strings.TrimSpace(hub.Content)
	return strings.HasPrefix(content, "[") && strings.HasSuffix(content, "]")
}

func (s *Service) Enqueue(hub *model.MessageHub) {
	if s == nil || hub == nil || hub.ID == 0 || hub.TenantID == 0 {
		return
	}
	if hub.Direction != "inbound" || hub.IsAIReply || leadMiningSkipHub(hub) || strings.TrimSpace(hub.Content) == "" {
		return
	}
	select {
	case s.queue <- &model.MessageHub{ID: hub.ID}:
	default:
	}
}

func (s *Service) worker(ctx context.Context) {
	defer s.wg.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case queued, open := <-s.queue:
			if !open {
				return
			}
			if queued == nil || queued.ID == 0 || s.hubRepo == nil || ctx.Err() != nil {
				continue
			}
			func() {
				defer func() {
					if r := recover(); r != nil {
						logger.Errorf("[lead-mining] worker panic recovered: %v\n%s", r, debug.Stack())
					}
				}()
				hub, err := s.hubRepo.GetByID(tenant.WithSystemScope(ctx), queued.ID)
				if err != nil {
					logger.Warnf("[lead-mining] 读取持久消息失败 hub_id=%d: %v", queued.ID, err)
					return
				}
				if hub == nil || hub.TenantID == 0 {
					return
				}
				s.process(tenant.OnlyTenant(ctx, hub.TenantID), hub)
			}()
		}
	}
}

func leadSideEffectsEligible(jd *LeadJudgement, evidenceComplete bool, minScore int) bool {
	if jd == nil || !jd.IsLead || jd.IntentScore < minScore {
		return false
	}
	if jd.Degraded || !evidenceComplete {
		return false
	}
	if jd.ReactOutcome != nil && jd.ReactOutcome.Degraded {
		return false
	}
	return true
}

func (s *Service) process(ctx context.Context, hub *model.MessageHub, force ...bool) {
	if err := s.processCycle(ctx, hub); err != nil {
		logger.Warnf("[lead-mining] 持久分析周期未完成: %v", err)
	}
}

func applyLeadMiningSnapshotToConfig(cfg *model.LeadMiningConfig, snap *LeadMiningConfigSnapshot) *model.LeadMiningConfig {
	out := cloneLeadMiningConfig(cfg)
	if out == nil {
		out = &model.LeadMiningConfig{}
	}
	if snap == nil {
		return out
	}
	if snap.MinIntentScore > 0 {
		out.MinIntentScore = snap.MinIntentScore
	}
	if strings.TrimSpace(snap.Model) != "" {
		out.Model = snap.Model
	}
	if strings.TrimSpace(snap.Requirement) != "" {
		out.Requirement = snap.Requirement
	}
	if len(snap.Keywords) > 0 {
		out.Keywords = append(model.JSONStrings(nil), snap.Keywords...)
	}
	return out
}

type leadMiningGate struct {
	enabled        bool
	minIntentScore int
}

func leadMiningGateFor(cfg *model.LeadMiningConfig, rule *model.LeadMiningRule, platform string) leadMiningGate {
	score := 50
	if cfg != nil && cfg.MinIntentScore > 0 {
		score = cfg.MinIntentScore
	}
	if rule == nil {
		return leadMiningGate{minIntentScore: score}
	}
	return leadMiningGate{enabled: rule.Enabled, minIntentScore: score}
}

func (s *Service) resolveProcessRule(ctx context.Context, hub *model.MessageHub) (*model.LeadMiningRule, error) {
	rs := s.ruleService
	if rs == nil {
		rs = NewLeadRuleService()
	}
	return rs.Resolve(ctx, s.processRuleTarget(ctx, hub))
}

func (s *Service) processRuleTarget(ctx context.Context, hub *model.MessageHub) LeadRuleTarget {
	if s.ruleTargetFor != nil {
		return s.ruleTargetFor(ctx, hub)
	}
	var target LeadRuleTarget
	if hub == nil {
		return target
	}
	if scope, err := s.historyScope(ctx, hub); err == nil {
		target.ChannelAccountID = scope.accountID
		target.ChannelID = scope.channelID
	}
	return target
}

func (s *Service) processLeadAgentID(ctx context.Context, hub *model.MessageHub) uint {
	if s == nil || hub == nil {
		return 0
	}
	scope, err := s.historyScope(ctx, hub)
	if err != nil || scope == nil {
		return 0
	}
	return scope.leadMiningAgentID
}

func buildDegradedJudgement(jctx *LeadJudgeContext, cfg *model.LeadMiningConfig, judgeErr error) *LeadJudgement {
	if jctx == nil || cfg == nil {
		return nil
	}
	signals := 0
	keywords := make([]string, 0)
	for _, h := range jctx.Hits {
		if h.Type != "keyword" && h.Type != "semantic" {
			continue
		}
		if !h.Complete || h.Degraded {
			continue
		}
		if n, _ := h.Payload["match_count"].(int); n > 0 {
			signals += n
			if matched, ok := h.Payload["matched"].([]map[string]any); ok {
				for _, m := range matched {
					if kw, _ := m["keyword"].(string); kw != "" {
						keywords = append(keywords, kw)
					}
				}
			}
		}
	}
	if signals == 0 {
		return nil
	}
	var reactOutcome *LeadReactOutcome
	var reactErr *leadReactJudgeError
	if errors.As(judgeErr, &reactErr) && reactErr.react != nil {
		reactOutcome = reactErr.react
	}
	score := 60
	if cfg.MinIntentScore > score {
		score = cfg.MinIntentScore
	}
	if score > leadMiningHighOpportunity-1 {
		score = leadMiningHighOpportunity - 1
	}
	reason := "二次 LLM 不可用，基于关键词/语义命中降级判定；证据不完整，需人工复核"
	if judgeErr != nil {
		reason += fmt.Sprintf("（%v）", judgeErr)
	}
	return &LeadJudgement{
		IsLead:          true,
		IntentScore:     score,
		ClueType:        "待分类",
		MatchedKeywords: dedupeLeadStrings(keywords),
		MatchedTags:     []string{"LLM降级判定"},
		Summary:         "LLM 不可用时由本地命中生成的降级线索",
		Confidence:      0.4,
		Reason:          reason,
		LeadRole:        "unknown",
		Degraded:        true,
		ReactOutcome:    reactOutcome,
	}
}

func dedupeLeadStrings(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func (s *Service) loadConfig(ctx context.Context) *model.LeadMiningConfig {
	tenantID, ok := tenant.FromContext(ctx)
	if !ok {
		if tenant.IsMultiTenant() || tenant.IsSystemScope(ctx) {
			return nil
		}
		tenantID = tenant.DefaultTenantID
		ctx = tenant.OnlyTenant(ctx, tenantID)
	}

	now := time.Now()
	s.mu.Lock()
	if s.cfgCache == nil {
		s.cfgCache = make(map[uint]leadMiningConfigCacheEntry)
	}
	if s.cfgGeneration == nil {
		s.cfgGeneration = make(map[uint]uint64)
	}
	if cached, found := s.cfgCache[tenantID]; found && cached.serviceGeneration == s.cfgCacheGeneration && cached.tenantGeneration == s.cfgGeneration[tenantID] && now.Sub(cached.loadedAt) < leadMiningConfigTTL {
		cfg := cloneLeadMiningConfig(cached.config)
		s.mu.Unlock()
		return cfg
	}
	generation := s.cfgCacheGeneration
	tenantGeneration := s.cfgGeneration[tenantID]
	s.mu.Unlock()

	cfg, err := s.cfgRepo.GetSingleton(ctx)
	if err != nil {
		logger.Warnf("[lead-mining] 读取配置失败: %v", err)
		return nil
	}
	if cfg == nil {
		return nil
	}

	cachedConfig := cloneLeadMiningConfig(cfg)
	s.mu.Lock()
	if generation == s.cfgCacheGeneration && tenantGeneration == s.cfgGeneration[tenantID] {
		s.cfgCache[tenantID] = leadMiningConfigCacheEntry{
			config:            cachedConfig,
			loadedAt:          time.Now(),
			serviceGeneration: generation,
			tenantGeneration:  tenantGeneration,
		}
	}
	s.mu.Unlock()
	return cloneLeadMiningConfig(cachedConfig)
}

func cloneLeadMiningConfig(cfg *model.LeadMiningConfig) *model.LeadMiningConfig {
	if cfg == nil {
		return nil
	}
	cloned := *cfg
	cloned.Keywords = append(model.JSONStrings(nil), cfg.Keywords...)
	cloned.Tags = append(model.JSONStrings(nil), cfg.Tags...)
	cloned.Channels = append(model.JSONStrings(nil), cfg.Channels...)
	return &cloned
}

func (s *Service) loadHistoryHubs(ctx context.Context, hub *model.MessageHub) []model.MessageHub {
	if s == nil || s.hubRepo == nil || hub == nil {
		return nil
	}
	scope, scopeErr := s.historyScope(ctx, hub)
	if scopeErr != nil {
		logger.Warnf("[lead-mining] 拒绝不明确的历史作用域: %v", scopeErr)
		return nil
	}
	var (
		hubs []model.MessageHub
		err  error
	)
	if hub.IsGroup && hub.GroupID != "" {
		hubs, err = s.hubRepo.ListRecentByGroup(ctx, scope.MessageHubHistoryScope, hub.GroupID, leadMiningHistorySize)
	} else if hub.ConversationID != "" {
		hubs, err = s.hubRepo.ListRecentByConversation(ctx, scope.MessageHubHistoryScope, hub.ConversationID, leadMiningHistorySize)
	} else {
		hubs, err = s.hubRepo.ListRecentBySender(ctx, scope.MessageHubHistoryScope, hub.SenderID, leadMiningHistorySize)
	}
	if err != nil {
		logger.Warnf("[lead-mining] 读取会话历史失败: %v", err)
		return nil
	}
	for i, j := 0, len(hubs)-1; i < j; i, j = i+1, j-1 {
		hubs[i], hubs[j] = hubs[j], hubs[i]
	}
	return hubs
}

func (s *Service) fetchHistoryEvidence(ctx context.Context, hub *model.MessageHub) []model.MessageHub {
	hubs := s.loadHistoryHubs(ctx, hub)
	return append(hubs, *hub)
}

func (s *Service) fetchHistoryDB(ctx context.Context, hub *model.MessageHub) []llm.ChatMessage {
	hubs := s.loadHistoryHubs(ctx, hub)
	msgs := make([]llm.ChatMessage, 0, len(hubs))
	for _, h := range hubs {
		c := strings.TrimSpace(h.Content)
		if c == "" {
			continue
		}
		role := "user"
		speaker := strings.TrimSpace(h.SenderName)
		if speaker == "" {
			speaker = strings.TrimSpace(h.SenderID)
		}
		if h.Direction == "outbound" {
			role = "assistant"
		}
		if hub.IsGroup {
			if speaker != "" {
				c = fmt.Sprintf("[%s] %s", speaker, c)
			}
			role = "user"
		}
		msgs = append(msgs, llm.ChatMessage{Role: role, Content: c})
	}
	return msgs
}

func leadMiningEvidenceJSON(hub *model.MessageHub, jd *LeadJudgement, jctx *LeadJudgeContext) string {
	rows := make([]map[string]any, 0, 4)
	if jctx != nil && jctx.Evidence != nil {
		for _, id := range jctx.Evidence.RealMessageIDs() {
			rows = append(rows, map[string]any{
				"message_id": id, "conversation_id": hub.ConversationID,
				"platform": hub.Platform, "reason": jd.Reason, "coverage": "snapshot",
			})
		}
	}
	rows = append(rows, map[string]any{
		"message_id": hub.MsgID, "conversation_id": hub.ConversationID,
		"sender_id": hub.SenderID, "platform": hub.Platform, "reason": jd.Reason, "coverage": "current",
	})
	b, _ := json.Marshal(rows)
	return string(b)
}

func leadMiningSourceHitIDs(jctx *LeadJudgeContext) model.JSONStrings {
	if jctx == nil {
		return model.JSONStrings{}
	}
	out := make(model.JSONStrings, 0, len(jctx.Hits))
	for _, h := range jctx.Hits {
		out = append(out, strconv.FormatInt(h.ID, 10))
	}
	return out
}

func leadMiningUserInfo(c *model.Customer, hub *model.MessageHub) string {
	if c == nil {
		return "{}"
	}
	b, _ := json.Marshal(map[string]any{
		"customer_id": c.ID, "unified_id": c.UnifiedID, "name": c.Name,
		"platform": hub.Platform, "sender_id": hub.SenderID, "sender_name": hub.SenderName,
		"conversation_id": hub.ConversationID, "is_group": hub.IsGroup, "group_id": hub.GroupID,
	})
	return string(b)
}

func (s *Service) tryConvertToOpportunity(ctx context.Context, clueID string, customer *model.Customer, jd *LeadJudgement) {
	conv := GlobalOpportunityConverter()
	if !conv.Available() {
		logger.Debugf("[lead-mining] 商机竖未装配，线索 %s 不转商机（检查 app.InitOpportunityRuntime）", clueID)
		return
	}
	res, err := conv.ConvertFromClue(ctx, OpportunityConversion{
		ClueID:     clueID,
		CustomerID: customer.ID,
		OneID:      customer.UnifiedID,
		LeadScore:  jd.IntentScore,
		Confidence: jd.Confidence,
	})
	if err != nil {
		logger.Warnf("[lead-mining] 线索 %s 转商机未完成: %v", clueID, err)
		return
	}
	if res.Created && res.AuditError != "" {
		logger.Warnf("[lead-mining] 商机 %s 已建但审计缺失: %s", res.Opportunity.ID, res.AuditError)
	}
}

func (s *Service) notifyLeadDiscovery(ctx context.Context, clue *model.Clue, jd *LeadJudgement) {
	if clue == nil || jd == nil {
		return
	}
	if clue.Status == "candidate" {
		logger.Debugf("[lead-mining] 待审线索 %s 跳过负责人通知", clue.ID)
		return
	}
	if s.notifier == nil {
		logger.Debugf("[lead-mining] 通知出口未装配，线索 %s 跳过负责人推送", clue.ID)
	} else if err := s.notifier.NotifyOwner(ctx, ArchiveClueInput{
		ClueID:          clue.ID,
		CustomerID:      clue.CustomerID,
		SourceChannel:   clue.SourceChannel,
		SourceAccountID: clue.SourceAccountID,
		Summary:         clue.Summary,
	}, clue.CustomerID); err != nil {
		logger.Warnf("[lead-mining] 配置路由推送负责人失败 clue=%s: %v", clue.ID, err)
	}
}

func leadMiningUnifiedIDFor(platform, sourceAccountID, senderID string) string {
	p := strings.ToLower(strings.TrimSpace(platform))
	id := strings.TrimSpace(senderID)
	if p == "" || id == "" {
		return ""
	}
	candidate := &model.Customer{Name: id}
	applyLeadMiningIdentity(candidate, p, id)
	hasDedicated := candidate.WechatOpenID != "" || candidate.PersonalWXOpenID != "" || candidate.QQOpenID != "" ||
		candidate.WeComExternalID != "" || candidate.FeishuOpenID != "" || candidate.DouyinOpenID != "" ||
		candidate.TikTokOpenID != "" || candidate.KuaishouOpenID != "" || candidate.XiaohongshuID != "" ||
		candidate.XianyuID != "" || candidate.TelegramChatID != 0 || candidate.WhatsAppPhone != "" ||
		candidate.Email != "" || candidate.Phone != ""
	if hasDedicated {
		if unified := model.GenerateCustomerUnifiedID(candidate); unified != "" {
			return unified
		}
	}
	scope := strings.TrimSpace(sourceAccountID)
	if scope == "" {
		scope = "unknown"
	}
	return fmt.Sprintf("lm:%s:%s:%s", p, scope, id)
}

func (s *Service) resolveCustomer(ctx context.Context, platform, sourceAccountID, senderID, name string) (*model.Customer, error) {
	if platform == "" || senderID == "" {
		return nil, fmt.Errorf("无客户身份标识")
	}
	legacyKey := "lm:" + platform + ":" + senderID
	scoped := strings.TrimSpace(sourceAccountID) != ""
	unifiedID := leadMiningUnifiedIDFor(platform, sourceAccountID, senderID)
	if unifiedID == "" {
		unifiedID = legacyKey
	}
	if c, gerr := s.custRepo.GetByUnifiedID(ctx, unifiedID); gerr == nil && c != nil {
		if name != "" && c.Name == "" {
			c.Name = name
			_ = s.custRepo.Update(ctx, c)
		}
		return c, nil
	}
	if !scoped {
		if c, gerr := s.custRepo.GetByUnifiedID(ctx, legacyKey); gerr == nil && c != nil {
			if name != "" && (c.Name == "" || c.Name == legacyKey) {
				c.Name = name
				_ = s.custRepo.Update(ctx, c)
			}
			return c, nil
		}
	}
	candidate := &model.Customer{Name: name}
	applyLeadMiningIdentity(candidate, platform, senderID)
	candidate.UnifiedID = unifiedID
	candidate.SourceChannel = platform
	candidate.SourceAccountID = sourceAccountID
	if cerr := s.custRepo.Create(ctx, candidate); cerr != nil {
		if c2, g2 := s.custRepo.GetByUnifiedID(ctx, unifiedID); g2 == nil && c2 != nil {
			return c2, nil
		}
		if !scoped && unifiedID != legacyKey {
			if c2, g2 := s.custRepo.GetByUnifiedID(ctx, legacyKey); g2 == nil && c2 != nil {
				return c2, nil
			}
		}
		return nil, cerr
	}
	return candidate, nil
}

func applyLeadMiningIdentity(c *model.Customer, platform, senderID string) {
	p := strings.ToLower(strings.TrimSpace(platform))
	id := strings.TrimSpace(senderID)
	if c == nil || id == "" {
		return
	}
	switch p {
	case "wechat", "weixin", "individual_wechat":
		c.WechatOpenID = id
	case "personal_wx", "wx_personal", "wechat_personal":
		c.PersonalWXOpenID = id
	case "qq":
		c.QQOpenID = id
	case "wecom", "qywx", "wework":
		c.WeComExternalID = id
	case "feishu", "lark":
		c.FeishuOpenID = id
	case "douyin":
		c.DouyinOpenID = id
	case "tiktok":
		c.TikTokOpenID = id
	case "kuaishou":
		c.KuaishouOpenID = id
	case "xiaohongshu", "xhs":
		c.XiaohongshuID = id
	case "xianyu":
		c.XianyuID = id
	case "telegram":
		if n, err := strconv.ParseInt(id, 10, 64); err == nil {
			c.TelegramChatID = n
		}
	case "whatsapp":
		c.WhatsAppPhone = id
	case "email":
		c.Email = id
	default:
	}
}

func (s *Service) tagCustomer(ctx context.Context, customer *model.Customer, newTags []string) error {
	var cur []string
	_ = json.Unmarshal([]byte(customer.Tags), &cur)
	merged := mergeTags(cur, newTags)
	b, err := json.Marshal(merged)
	if err != nil {
		return err
	}
	customer.Tags = string(b)
	return s.custRepo.Update(ctx, customer)
}

func mergeTags(a, b []string) []string {
	set := map[string]string{}
	add := func(t string) {
		if v := strings.TrimSpace(t); v != "" {
			k := strings.ToLower(v)
			if _, ok := set[k]; !ok {
				set[k] = v
			}
		}
	}
	for _, t := range a {
		add(t)
	}
	for _, t := range b {
		add(t)
	}
	out := make([]string, 0, len(set))
	for _, v := range set {
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}

func boolToInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func displayName(c *model.Customer, hub *model.MessageHub) string {
	if hub != nil && hub.SenderName != "" {
		return hub.SenderName
	}
	if c != nil && c.ID != "" {
		return c.ID
	}
	if hub != nil {
		return hub.SenderID
	}
	return "未知"
}

type dispatcherJudge struct{}

func (j *dispatcherJudge) Judge(ctx context.Context, cfg *model.LeadMiningConfig, history []llm.ChatMessage) (*LeadJudgement, error) {
	d := llm.GetGlobalDispatcher()
	if d == nil {
		return nil, fmt.Errorf("llm dispatcher 未初始化")
	}
	req := llm.DispatchRequest{
		Scenario:     llm.ScenarioLowCost,
		SystemPrompt: buildSystemPrompt(cfg),
		Messages:     history,
		MaxTokens:    1024,
		Temperature:  0.2,
	}
	var jd LeadJudgement
	if _, err := d.DispatchStructured(ctx, req, &jd); err != nil {
		return nil, err
	}
	return &jd, nil
}

func buildSystemPrompt(cfg *model.LeadMiningConfig) string {
	var b strings.Builder
	b.WriteString("你是企业私域的「线索发掘」助手。下面是运营设置的发掘规则，请你基于提供的多轮客户对话，判断是否构成值得跟进的销售线索。\n\n")
	if len(cfg.Keywords) > 0 {
		b.WriteString("【关键词】命中以下任一关键词应加分（仅参考，不是唯一标准）：" + strings.Join(cfg.Keywords, "、") + "\n")
	}
	if len(cfg.Tags) > 0 {
		b.WriteString("【期望标签】命中线索后应给客户打的标签：" + strings.Join(cfg.Tags, "、") + "\n")
	}
	if strings.TrimSpace(cfg.Requirement) != "" {
		b.WriteString("【线索要求】运营对「什么是线索」的明确要求：\n" + cfg.Requirement + "\n")
	}
	b.WriteString("\n请综合全部对话，输出严格 JSON：\n")
	b.WriteString("{\n  \"is_lead\": bool,\n  \"intent_score\": 0-100 的整数（>=70 强意向，40-69 中等，<40 弱）,\n")
	b.WriteString("  \"matched_keywords\": [命中的关键词],\n  \"matched_tags\": [建议追加的标签],\n")
	b.WriteString("  \"lead_role\": \"demand|supply|resource|broker|unknown\",\n")
	b.WriteString("  \"summary\": \"一句话线索摘要（含客户诉求/场景/预算等要点）\",\n  \"followup_suggestion\": \"给维护人的下一步跟进建议\",\n")
	b.WriteString("  \"confidence\": 0-1 的置信度,\n  \"reason\": \"判定理由\"\n}\n")
	b.WriteString("只输出 JSON，不要额外解释。")
	return b.String()
}

func normalizeLeadRole(role string) string {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "demand", "buyer", "需求方":
		return "demand"
	case "supply", "supplier", "seller", "供货方":
		return "supply"
	case "resource", "partner", "上下游", "资源方":
		return "resource"
	case "broker", "middleman", "中介":
		return "broker"
	default:
		return "unknown"
	}
}

func GetLeadMiningJudgementDetail(ctx context.Context, judgementID string) (*model.LeadMiningJudgement, error) {
	if strings.TrimSpace(judgementID) == "" {
		return nil, fmt.Errorf("judgement_id 不能为空")
	}
	return repository.NewLeadMiningJudgementRepository().GetByID(ctx, judgementID)
}

func SubmitLeadMiningJudgementFeedback(ctx context.Context, judgementID, status, reason, by string) error {
	if strings.TrimSpace(judgementID) == "" {
		return fmt.Errorf("judgement_id 不能为空")
	}
	status = strings.TrimSpace(strings.ToLower(status))
	if status != "false_positive" && status != "valid" && status != "none" {
		return fmt.Errorf("feedback_status 仅支持 none/false_positive/valid")
	}
	return repository.NewLeadMiningJudgementRepository().UpdateFeedback(ctx, judgementID, status, strings.TrimSpace(reason), strings.TrimSpace(by))
}

func GetLeadMiningQualityStats(ctx context.Context, days int) (map[string]any, error) {
	return repository.NewLeadMiningJudgementRepository().GetQualityStats(ctx, days)
}

func GetLeadMiningQualityStatsScoped(ctx context.Context, accounts []string, days int) (map[string]any, error) {
	return repository.NewLeadMiningJudgementRepository().GetQualityStatsScoped(ctx, accounts, days)
}
