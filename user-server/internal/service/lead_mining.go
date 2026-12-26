package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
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
	leadMiningQueueSize = 8192
	leadMiningWorkers   = 4
)

type LeadJudgement struct {
	IsLead             bool                `json:"is_lead"`
	IntentScore        int                 `json:"intent_score"`
	ClueType           string              `json:"clue_type"`
	MatchedKeywords    []string            `json:"matched_keywords"`
	MatchedTags        []string            `json:"matched_tags"`
	Summary            string              `json:"summary"`
	Confidence         float64             `json:"confidence"`
	Reason             string              `json:"reason"`
	LeadRole           string              `json:"lead_role"`
	FollowupSuggestion string              `json:"followup_suggestion"`
	Degraded           bool                `json:"degraded,omitempty"`
	ReactOutcome       *LeadReactOutcome   `json:"react_outcome,omitempty"`
	EvidenceScores     *LeadEvidenceScores `json:"evidence_scores,omitempty"`

	IntentType             string               `json:"intent_type,omitempty"`
	Urgency                string               `json:"urgency,omitempty"`
	MissingInfo            []string             `json:"missing_info,omitempty"`
	EvidenceMsgIDs         model.JSONStrings    `json:"evidence_msg_ids,omitempty"`
	ScoreRubricVersion     string               `json:"score_rubric_version,omitempty"`
	Qualification          string               `json:"qualification,omitempty"`
	EffectStatus           string               `json:"effect_status,omitempty"`
	EffectiveMinScore      int                  `json:"effective_min_score,omitempty"`
	PolicyVersion          uint                 `json:"policy_version,omitempty"`
	EarliestEvidenceHubID  uint                 `json:"earliest_evidence_hub_id,omitempty"`
	QualificationReason    string               `json:"qualification_reason,omitempty"`
	QualificationPartition string               `json:"qualification_partition,omitempty"`
	AgentID                uint                 `json:"agent_id,omitempty"`
	ExpiresAt              *time.Time           `json:"expires_at,omitempty"`
	RecallEvidence         []LeadRecallEvidence `json:"recall_evidence,omitempty"`
}

func (j *LeadJudgement) UnmarshalJSON(data []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	if _, ok := fields["intent_score"]; !ok {
		return errors.New("lead judgement missing intent_score")
	}
	type leadJudgementFields LeadJudgement
	var decoded leadJudgementFields
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	*j = LeadJudgement(decoded)
	return nil
}

type LLMJudge interface {
	Judge(ctx context.Context, cfg *model.LeadMiningConfig, history []llm.ChatMessage) (*LeadJudgement, error)
}

type Service struct {
	cycleRepo        repository.LeadAnalysisCycleRepository
	messageGate      *AccountMessageGate
	queue            chan *model.MessageHub
	workers          int
	judge            LLMJudge
	custRepo         repository.CustomerRepository
	clueRepo         repository.ClueRepository
	cfgRepo          repository.LeadMiningConfigRepository
	hubRepo          *repository.MessageHubRepository
	channelResolver  *ChannelAccountResolver
	platformAccounts repository.PlatformChannelAccountRepository
	mu               sync.Mutex
	lastJudge        map[string]time.Time
	notifier         CustomerOwnerNotifier
	ruleService      *LeadRuleService
	ruleTargetFor    func(context.Context, *model.MessageHub) LeadRuleTarget
	hitsProvider     func(context.Context, DetectionInput) ([]model.LeadMiningHit, error)
	cancel           context.CancelFunc
	wg               sync.WaitGroup

	configResolver        *LeadMiningConfigResolver
	qualificationRepo     repository.LeadQualificationRepository
	demandEvidenceRepo    repository.LeadDemandEvidenceRepository
	noticeEventRepo       repository.LeadNoticeEventRepository
	contextViewProviderMu sync.RWMutex
	contextViewProvider   LeadContextViewProvider
	sharedContextReader   LeadSharedContextReader
	twoLayer              bool
	summaryGenerator      LeadClueSummaryGenerator
	workFailures          *agentWorkFailureService
}

type LeadSharedContextReader interface {
	Get(ctx context.Context, channelAccountID uint, externalConversationID string) (*model.ConversationContext, error)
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

func leadMiningGroupCapable(groupCode string) bool {
	normalized := normalizeServiceGroupCode(groupCode)
	if normalized == "" {
		return false
	}
	for _, channel := range LeadMiningChannels() {
		if normalizeServiceGroupCode(channel) == normalized {
			return true
		}
	}
	return false
}

func NewLeadMiningService(clueRepo repository.ClueRepository) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	s := &Service{
		queue:   make(chan *model.MessageHub, leadMiningQueueSize),
		workers: leadMiningWorkers,
		judge: &leadReactDispatcherJudge{
			outcomeService: NewModelDispatchOutcomeService(repository.NewModelDispatchOutcomeRepository()),
		},
		custRepo:           repository.NewCustomerRepository(),
		clueRepo:           clueRepo,
		cfgRepo:            repository.NewLeadMiningConfigRepository(),
		hubRepo:            repository.NewMessageHubRepository(),
		platformAccounts:   repository.NewPlatformChannelAccountRepository(),
		cycleRepo:          repository.NewLeadAnalysisCycleRepository(),
		messageGate:        NewAccountMessageGate(),
		ruleService:        NewLeadRuleService(),
		lastJudge:          make(map[string]time.Time),
		configResolver:     NewLeadMiningConfigResolver(),
		qualificationRepo:  repository.NewLeadQualificationRepository(),
		demandEvidenceRepo: repository.NewLeadDemandEvidenceRepository(),
		noticeEventRepo:    repository.NewLeadNoticeEventRepository(),
		twoLayer:           leadTwoLayerPipelineEnabled(),
		summaryGenerator:   &dispatcherLeadSummaryGenerator{},
		workFailures:       newAgentWorkFailureService(),
		cancel:             cancel,
	}
	s.sharedContextReader = repository.NewConversationContextRepository()
	singleton = s
	if leadMiningDisabled() {
		logger.Warnf("[lead-mining] LEAD_MINING_DISABLED 已设置，线索发掘 worker 与 recovery 扫描均不启动")
		return s
	}
	for i := 0; i < s.workers; i++ {
		s.wg.Add(1)
		utils.SafeGo(ctx, "lead-mining.worker", s.worker)
	}
	s.wg.Add(1)
	utils.SafeGo(ctx, "lead-mining.recovery", s.recoverLeadLoop)
	s.wg.Add(1)
	utils.SafeGo(ctx, "lead-mining.failure-scan", s.scanLeadWorkFailuresLoop)
	logger.Infof("[lead-mining] 服务已启动，worker=%d queue=%d", s.workers, leadMiningQueueSize)
	return s
}

func (s *Service) SetNotifier(n CustomerOwnerNotifier) {
	if s != nil && n != nil {
		s.notifier = n
	}
}

func GetStatus() map[string]any {
	s := singleton
	if s == nil {
		return map[string]any{"running": false, "message": "service not initialized"}
	}
	s.mu.Lock()
	recent := len(s.lastJudge)
	s.mu.Unlock()
	return map[string]any{
		"running":          true,
		"workers":          s.workers,
		"queue_depth":      len(s.queue),
		"recent_processed": recent,
		"cfg_loaded":       false,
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
	_, placeholder := placeholderOnlyContents[content]
	return placeholder || PlaceholderMsgType(content) != "" || content == "[微信红包]"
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
		logger.Warnf("[lead-mining] 队列已满，本次入队被丢弃 hub_id=%d tenant=%d（等持久恢复扫描兜底）", hub.ID, hub.TenantID)
	}
}

func (s *Service) enqueueFresh(hub *model.MessageHub) {
	if s == nil || hub == nil || hub.ID == 0 || hub.TenantID == 0 {
		return
	}
	select {
	case s.queue <- &model.MessageHub{ID: hub.ID}:
		return
	default:
	}
	select {
	case evicted := <-s.queue:
		if evicted != nil {
			logger.Warnf("[lead-mining] 队列已满，挤掉最老一条 hub_id=%d 以入队新消息 hub_id=%d", evicted.ID, hub.ID)
		}
	default:
	}
	select {
	case s.queue <- &model.MessageHub{ID: hub.ID}:
	default:
		logger.Warnf("[lead-mining] 队列已满且无法挤出空位，丢弃 hub_id=%d", hub.ID)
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
				if hub == nil || hub.TenantID == 0 || !leadAnalysisDiscoveryEligible(hub) {
					return
				}
				s.process(tenant.OnlyTenant(ctx, hub.TenantID), hub)
			}()
		}
	}
}

func leadSideEffectsEligible(jd *LeadJudgement) bool {
	if jd == nil || !jd.IsLead || jd.Degraded {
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
		target.AgentID = scope.leadMiningAgentID
	}
	return target
}

func leadMiningEvidenceJSON(hub *model.MessageHub, jd *LeadJudgement, jctx *LeadJudgeContext) string {
	rows := make([]map[string]any, 0, 4)
	if jctx != nil && jctx.Evidence != nil {
		for _, id := range jctx.Evidence.RealMessageIDs() {
			rows = append(rows, map[string]any{
				"message_id": id, "conversation_id": hub.ConversationID,
				"platform": hub.GroupCode, "reason": jd.Reason, "coverage": "snapshot",
			})
		}
	}
	rows = append(rows, map[string]any{
		"message_id": hub.MsgID, "conversation_id": hub.ConversationID,
		"sender_id": hub.SenderID, "platform": hub.GroupCode, "reason": jd.Reason, "coverage": "current",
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
		if h.ID <= 0 {
			continue
		}
		out = append(out, strconv.FormatInt(h.ID, 10))
	}
	return out
}

func leadMiningUserInfoWithKeywords(c *model.Customer, hub *model.MessageHub, keywords []string) string {
	if c == nil {
		return "{}"
	}
	payload := map[string]any{
		"customer_id": c.ID, "unified_id": c.UnifiedID, "name": c.Name,
		"platform": hub.GroupCode, "sender_id": hub.SenderID, "sender_name": hub.SenderName,
		"conversation_id": hub.ConversationID, "is_group": hub.IsGroup, "group_id": hub.GroupID,
	}
	if len(keywords) > 0 {
		payload["matched_keywords"] = dedupeLeadNotifyWords(keywords)
	}
	b, _ := json.Marshal(payload)
	return string(b)
}

func leadMiningUnifiedIDFor(platform, sourceAccountID, senderID string) string {
	p := normalizeCustomerOriginChannel(platform)
	id := strings.TrimSpace(senderID)
	if p == "" || id == "" || isPersonalWechatPlatform(p) {
		return ""
	}
	if isWebVisitorPlatform(p) {
		return webVisitorUnifiedID(sourceAccountID, id)
	}
	candidate := &model.Customer{Name: id}
	applyLeadMiningIdentity(candidate, p, id)
	hasDedicated := candidate.WechatOpenID != "" || candidate.QQOpenID != "" ||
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

func applyLeadMiningIdentity(c *model.Customer, platform, senderID string) {
	p := normalizeCustomerOriginChannel(platform)
	id := strings.TrimSpace(senderID)
	if c == nil || id == "" {
		return
	}
	switch p {
	case "wechat", "weixin", "individual_wechat":
		c.WechatOpenID = id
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

type dispatcherJudge struct {
	outcomeService *ModelDispatchOutcomeService
}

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

func leadMiningDisabled() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("LEAD_MINING_DISABLED")))
	return v == "1" || v == "true"
}
