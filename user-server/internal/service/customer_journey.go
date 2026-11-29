package service

import (
	"context"
	"fmt"
	"hivemtk-user/internal/pkg/tenant"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"time"

	"hivemtk-user/internal/cache"
	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

const (
	journeyStateKeyPrefix = "journey:state:"

	// 阶段成员索引：journey:stage_index:<stage> 是客户号列表，
	// journey:stage_seen:<stage>:<customerID> 是"这个客户号已经进过这里"的哨兵。
	// 没有哨兵键的话每一次互动（Touch 也走 persistState）都会往列表里再推一次同一个客户号。
	journeyStageIndexPrefix = "journey:stage_index:"
	journeyStageSeenPrefix  = "journey:stage_seen:"

	journeyL1TTL = 60 * time.Second

	// journeyOverviewScanCap 总览/漏斗一次最多回读多少个权威态。
	// 每个成员一次 GetJSON：索引没有上限（追加写、按 TTL 过期），
	// 不设上限时客户量大的一次总览会把请求拖成秒级；截断会 Warn 留痕。
	journeyOverviewScanCap = 20000

	journeyTTLAcquisition   = 30 * 24 * time.Hour
	journeyTTLTransactional = 90 * 24 * time.Hour
	journeyTTLSleeping      = 180 * 24 * time.Hour
	journeyTTLLost          = 365 * 24 * time.Hour
	journeyTTLDefault       = 30 * 24 * time.Hour
)

// journeyScope 返回当前请求的租户作用域前缀，**只用于进程内 L1 视图**。
//
// 为什么 Redis 键不拼它：cache.RedisCache 的每个读写都会先过 scopeKey →
// tenant.RedisKey(ctx, key)，SaaS 下自动写成 "t<id>:<key>"。旅程键若再拼一次
// 租户前缀，实际落库键就是 t16:t16:journey:state:<cid>（重复前缀，实测确认），
// 于是"写入成功但按正常键读不到"。租户隔离由缓存层负责；这里的作用域只解决
// 另一件事——L1 是跨租户共享的进程内 map，客户号只在租户内唯一。
func journeyScope(ctx context.Context) string {
	// 私域独立部署是单租户：保持历史键（无作用域），不做任何迁移。
	if !tenant.IsMultiTenant() {
		return ""
	}
	if id, ok := tenant.FromContext(ctx); ok && id > 0 {
		return fmt.Sprintf("t%d:", id)
	}
	return ""
}

// journeyLoadState 读取旅程状态（权威层）。
//
// 键不带租户前缀：租户隔离由 cache.RedisCache 的 scopeKey 统一负责（见 journeyScope 注释），
// 因此在 SaaS 与私域两种形态下这里读的都是同一个逻辑键，不需要回退读"另一份键"。
func (s *CustomerJourneyService) journeyLoadState(ctx context.Context, _ string, customerID string) (JourneyState, bool) {
	var loaded JourneyState
	if s.cache == nil {
		return loaded, false
	}
	if err := s.cache.GetJSON(ctx, journeyStateKey(customerID), &loaded); err != nil || loaded.CustomerID == "" {
		return JourneyState{}, false
	}
	return loaded, true
}

// journeyStateKey 等三个键构造器**不含租户前缀**：Redis 后端的 scopeKey 会统一加
// "t<id>:"（参见 journeyScope 注释），重复拼接会得到 t16:t16:journey:state:<cid>。
func journeyStateKey(customerID string) string {
	return journeyStateKeyPrefix + customerID
}

func journeyStageIndexKey(stage JourneyStage) string {
	return journeyStageIndexPrefix + string(stage)
}

func journeyStageSeenKey(stage JourneyStage, customerID string) string {
	return journeyStageSeenPrefix + string(stage) + ":" + customerID
}

// journeyL1Key L1 内存缓存的键：作用域 + 客户号（L1 同样是跨租户共享的进程内 map）。
func journeyL1Key(scope, customerID string) string {
	return scope + customerID
}

// trimJourneyScope 从 L1 键里剥出客户号；前缀不匹配说明是别的租户的条目。
func trimJourneyScope(scope, key string) (string, bool) {
	if !strings.HasPrefix(key, scope) {
		return "", false
	}
	cid := strings.TrimPrefix(key, scope)
	return cid, cid != ""
}

func journeyStateTTL(stage JourneyStage) time.Duration {
	switch stage {
	case StageStranger, StageLead, StageContact, StageInterested:
		return journeyTTLAcquisition
	case StageQuoted, StageWon, StageAfterSale, StageRepurchase:
		return journeyTTLTransactional
	case StageSleeping:
		return journeyTTLSleeping
	case StageLost:
		return journeyTTLLost
	default:
		return journeyTTLDefault
	}
}

func cloneJourneyState(src *JourneyState) JourneyState {
	if src == nil {
		return JourneyState{}
	}
	dst := *src
	if src.StageHistory != nil {
		dst.StageHistory = append([]JourneyEvent(nil), src.StageHistory...)
	}
	if src.AutoTags != nil {
		dst.AutoTags = append([]string(nil), src.AutoTags...)
	}
	if src.Metadata != nil {
		dst.Metadata = make(map[string]string, len(src.Metadata))
		for k, v := range src.Metadata {
			dst.Metadata[k] = v
		}
	}
	return dst
}

// JourneyStage 客户旅程阶段
// 已迁移至 dto 包，此处保留类型别名以维持向后兼容
type JourneyStage = dto.JourneyStage

// StageXxx 常量别名（与 dto.StageXxx 一致）
const (
	StageStranger   = dto.StageStranger
	StageLead       = dto.StageLead
	StageContact    = dto.StageContact
	StageInterested = dto.StageInterested
	StageQuoted     = dto.StageQuoted
	StageWon        = dto.StageWon
	StageAfterSale  = dto.StageAfterSale
	StageRepurchase = dto.StageRepurchase
	StageSleeping   = dto.StageSleeping
	StageLost       = dto.StageLost
)

// AllStages 所有阶段
// 已迁移至 dto 包，此处保留变量别名以维持向后兼容
var AllStages = dto.AllStages

// StageMeta 阶段元信息
type StageMeta struct {
	Stage           JourneyStage  `json:"stage"`
	Label           string        `json:"label"`
	Description     string        `json:"description"`
	DefaultFollowup time.Duration `json:"default_followup"`
	RecommendedSOP  string        `json:"recommended_sop"`
	OwnerRole       string        `json:"owner_role"`
	AllowAIHandle   bool          `json:"allow_ai_handle"`
	AutoNextStage   JourneyStage  `json:"auto_next_stage,omitempty"`
}

// StageMetas 阶段配置
var StageMetas = map[JourneyStage]*StageMeta{
	StageStranger: {
		Stage: StageStranger, Label: "陌生客户", Description: "首次接触，未留资",
		DefaultFollowup: 0, RecommendedSOP: "welcome_greeting", OwnerRole: "ai",
		AllowAIHandle: true,
	},
	StageLead: {
		Stage: StageLead, Label: "已留资", Description: "留下联系方式，待分配",
		DefaultFollowup: 30 * time.Minute, RecommendedSOP: "first_contact", OwnerRole: "ai",
		AllowAIHandle: true,
	},
	StageContact: {
		Stage: StageContact, Label: "已加微", Description: "添加企微/微信成功",
		DefaultFollowup: 24 * time.Hour, RecommendedSOP: "value_proposition", OwnerRole: "ai",
		AllowAIHandle: true,
	},
	StageInterested: {
		Stage: StageInterested, Label: "有意向", Description: "主动咨询产品/价格",
		DefaultFollowup: 4 * time.Hour, RecommendedSOP: "product_intro", OwnerRole: "ai+sales",
		AllowAIHandle: true,
	},
	StageQuoted: {
		Stage: StageQuoted, Label: "已报价", Description: "已发送价格/方案，等待决策",
		DefaultFollowup: 24 * time.Hour, RecommendedSOP: "objection_handling", OwnerRole: "sales",
		AllowAIHandle: true, AutoNextStage: StageInterested,
	},
	StageWon: {
		Stage: StageWon, Label: "已成交", Description: "已下单/已付款",
		DefaultFollowup: 0, RecommendedSOP: "thank_you", OwnerRole: "sales",
		AllowAIHandle: true, AutoNextStage: StageAfterSale,
	},
	StageAfterSale: {
		Stage: StageAfterSale, Label: "售后中", Description: "服务履约/已交付",
		DefaultFollowup: 7 * 24 * time.Hour, RecommendedSOP: "after_sale_care", OwnerRole: "cs",
		AllowAIHandle: true, AutoNextStage: StageRepurchase,
	},
	StageRepurchase: {
		Stage: StageRepurchase, Label: "复购期", Description: "服务完成后 30 天内",
		DefaultFollowup: 15 * 24 * time.Hour, RecommendedSOP: "repurchase_reminder", OwnerRole: "ai",
		AllowAIHandle: true, AutoNextStage: StageSleeping,
	},
	StageSleeping: {
		Stage: StageSleeping, Label: "沉睡", Description: "30-90 天无互动",
		DefaultFollowup: 7 * 24 * time.Hour, RecommendedSOP: "reactivation", OwnerRole: "ai",
		AllowAIHandle: true, AutoNextStage: StageLost,
	},
	StageLost: {
		Stage: StageLost, Label: "已流失", Description: "明确拒绝/拉黑/90天以上未互动",
		DefaultFollowup: 0, RecommendedSOP: "win_back", OwnerRole: "sales",
		AllowAIHandle: false,
	},
}

// JourneyEvent 旅程事件
type JourneyEvent struct {
	Type       string         `json:"type"`
	FromStage  JourneyStage   `json:"from_stage"`
	ToStage    JourneyStage   `json:"to_stage"`
	Reason     string         `json:"reason"`
	Source     string         `json:"source"`
	OperatorID string         `json:"operator_id"`
	Metadata   map[string]any `json:"metadata,omitempty"`
	Timestamp  time.Time      `json:"timestamp"`
}

// journeyStageRanks 阶段的规范先后次序（F-S082-04）。
//
// 客户旅程是单向推进的生命周期：stranger → lead → contact → interested → quoted →
// won → after_sale → repurchase → sleeping → lost。自动事件（登录/浏览/点击等）
// 只能把客户往前推；已经成交的客户再点一次页面不应该被改回 contact。
// 未知阶段不在此表：老数据里出现词表外阶段时按“无法比较”处理（放行），
// 避免一次数据修复把正常迁移全部挡掉。
var journeyStageRanks = map[JourneyStage]int{
	StageStranger:   0,
	StageLead:       1,
	StageContact:    2,
	StageInterested: 3,
	StageQuoted:     4,
	StageWon:        5,
	StageAfterSale:  6,
	StageRepurchase: 7,
	StageSleeping:   8,
	StageLost:       9,
}

// journeyStageRank 返回阶段的规范序号；未知阶段返回 ok=false。
func journeyStageRank(stage JourneyStage) (int, bool) {
	rank, ok := journeyStageRanks[stage]
	return rank, ok
}

// journeyStageIsRegression 判断 to 是否早于 from（两者都必须在词表内）。
func journeyStageIsRegression(from, to JourneyStage) bool {
	// sleeping / lost 是「冷状态」，不是漏斗里的高阶段：客户被重新激活并成交
	// 必须允许 sleeping→won（2026-11-29 E2E：沉睡客户成交后仍停在 sleeping）。
	// 若不特判，rank(sleeping)=8 > rank(won)=5，系统事件会被单调守卫静默丢弃。
	if from == StageSleeping || from == StageLost {
		return false
	}
	fromRank, okFrom := journeyStageRank(from)
	toRank, okTo := journeyStageRank(to)
	return okFrom && okTo && toRank < fromRank
}

// journeyStageRegressionAllowed 显式回退的放行口径：只有人工/运维操作
// （manual/operator/admin）或调用方显式带 metadata.allow_regress=true 才能把
// 阶段往回改。系统事件（system/ai_chat/rfm_engine/followup…）一律不回退。
func journeyStageRegressionAllowed(source string, metadata map[string]any) bool {
	switch strings.ToLower(strings.TrimSpace(source)) {
	case "manual", "operator", "admin":
		return true
	}
	if metadata != nil {
		if allow, ok := metadata["allow_regress"].(bool); ok && allow {
			return true
		}
	}
	return false
}

// JourneyState 旅程状态
type JourneyState struct {
	CustomerID   string            `json:"customer_id"`
	OneID        string            `json:"one_id"`
	CurrentStage JourneyStage      `json:"current_stage"`
	StageSince   time.Time         `json:"stage_since"`
	StageHistory []JourneyEvent    `json:"stage_history"`
	LastTouchAt  time.Time         `json:"last_touch_at"`
	TotalTouches int               `json:"total_touches"`
	AutoTags     []string          `json:"auto_tags"`
	Metadata     map[string]string `json:"metadata"`
	// Version 乐观锁版本号（FA-JOURNEY-01）：每次持久写 +1，跨实例 CAS 比对，防阶段历史/触达计数被覆盖。
	Version int `json:"version"`
}

// ErrJourneyCacheReadFault 缓存读故障哨兵（FA-JOURNEY-01）：注入假缓存返回此错误时，
// 读路径必须当作故障返回而非「无历史」，避免覆盖已有阶段历史。
var ErrJourneyCacheReadFault = fmt.Errorf("journey cache read fault")

// ErrJourneyVersionConflict 版本冲突哨兵（FA-JOURNEY-01）：跨实例并发更新同一客户时，
// 期望版本与权威缓存版本不一致，拒绝覆盖以保全已确认状态与历史。
var ErrJourneyVersionConflict = fmt.Errorf("journey version conflict")

// CustomerJourneyService 客户旅程服务
//
// P-5 多实例权威化：读路径以 Redis（L2）为权威源，内存（L1）仅作 60s 读缓存；
// 写路径双写（L1 + L2）保持兼容。
// customerCounter 是总览补全用的最小客户计数口。做成窄接口而不是直接依赖
// repository.CustomerRepository，测试可注入只实现 CountAll 的替身。
type customerCounter interface {
	CountAll(ctx context.Context) (int64, error)
}

// newCustomerCounter 从客户仓储接口取出 CountAll 能力；仓储未实现时返回 nil，
// 总览退回旧口径而不是整页报错。
func newCustomerCounter() customerCounter {
	if c, ok := repository.NewCustomerRepository().(customerCounter); ok {
		return c
	}
	return nil
}

type CustomerJourneyService struct {
	mu          sync.RWMutex
	states      map[string]*JourneyState
	l1ExpiresAt map[string]time.Time
	cache       cache.Cache
	subscribers []JourneySubscriber
	// customers 用于把“尚未进入旅程索引”的客户按陌生客户计入总览。
	// 没有它时行为保持旧口径（只统计已索引客户）。
	customers customerCounter
}

// JourneySubscriber 旅程订阅者
type JourneySubscriber interface {
	OnJourneyEvent(ctx context.Context, customerID string, event *JourneyEvent)
}

// NewCustomerJourneyService 创建客户旅程服务（默认注入全局缓存后端）
func NewCustomerJourneyService() *CustomerJourneyService {
	return &CustomerJourneyService{
		states: make(map[string]*JourneyState), l1ExpiresAt: make(map[string]time.Time),
		cache:     cache.GetGlobalCache(),
		customers: newCustomerCounter(),
	}
}

// NewCustomerJourneyServiceWithCache 使用指定缓存后端创建服务（依赖注入用）
func NewCustomerJourneyServiceWithCache(c cache.Cache) *CustomerJourneyService {
	if c == nil {
		c = cache.GetGlobalCache()
	}
	return &CustomerJourneyService{
		states: make(map[string]*JourneyState), l1ExpiresAt: make(map[string]time.Time),
		cache:     c,
		customers: newCustomerCounter(),
	}
}

// SetCache 注入/替换缓存后端（main 装配或测试场景）
func (s *CustomerJourneyService) SetCache(c cache.Cache) {
	if c == nil {
		c = cache.GetGlobalCache()
	}
	s.mu.Lock()
	s.cache = c
	s.mu.Unlock()
}

// persistState 持久写权威状态（FA-JOURNEY-01）：SetJSON 失败必须返回 error，
// 调用方据此中止 L1 更新与下游事件发布，避免"写失败却报迁移成功"。
// indexStageMember 为派生阶段索引，失败仅告警（判据不要求等同业务状态失败）。
func (s *CustomerJourneyService) persistState(ctx context.Context, state *JourneyState) error {
	if state == nil || state.CustomerID == "" || s.cache == nil {
		return nil
	}
	ttl := journeyStateTTL(state.CurrentStage)
	if err := s.cache.SetJSON(ctx, journeyStateKey(state.CustomerID), state, ttl); err != nil {
		logger.Warnf("journey.persistState(%s) stage=%s error: %v",
			state.CustomerID, state.CurrentStage, err)
		return err
	}
	s.indexStageMember(ctx, state.CurrentStage, state.CustomerID, ttl)
	return nil
}

// indexStageMember 把「这个客户在这个阶段」登记进阶段索引（判据见 ListByStage 函数头）。
//
// 失败只 Warn：索引坏了不是"这个客户不存在"，读侧回退本地视图仍能给出可用名单；
// 让一次索引写失败冒到业务写之上，等于把旅程推进这一事实本身回滚掉。
func (s *CustomerJourneyService) indexStageMember(ctx context.Context, stage JourneyStage,
	customerID string, ttl time.Duration) {
	if customerID == "" {
		return
	}
	seenKey := journeyStageSeenKey(stage, customerID)
	seen, err := s.cache.Exists(ctx, seenKey)
	if err != nil {
		logger.Warnf("journey.indexStageMember(%s@%s) 哨兵读失败: %v", customerID, stage, err)
		return
	}
	if seen {
		return
	}
	if err := s.cache.RPush(ctx, journeyStageIndexKey(stage), customerID, ttl); err != nil {
		logger.Warnf("journey.indexStageMember(%s@%s) 索引写失败: %v", customerID, stage, err)
		return
	}
	if err := s.cache.Set(ctx, seenKey, "1", ttl); err != nil {
		logger.Warnf("journey.indexStageMember(%s@%s) 哨兵写失败: %v", customerID, stage, err)
	}
}

// authoritativeStage 读一个客户当前所处的旅程阶段：只读 L2，不看本实例的 L1，也不回填。
//
// 不看 L1 是因为这份缓存只属于这一个实例：本实例把客户写进 lead 之后的 60s 里，
// 别的实例早已把他推进 interested，本实例按阶段列名单却仍然把他算进 lead 那一格 ——
// 而这份名单的用途是"照着去联系"，多一个已经离开这个阶段的人就是打错一次电话。
// 不回填同理：一次扫描要看几十个键，回填会把 60s 读缓存挤满只为这次读取而存在的状态。
// 读不到（无记录或缓存故障）返回空阶段，成员在名单里落选：这一个人 unverifiable，
// 而整张索引读不动是另一回事，那条退路在 ListByStage 里。
func (s *CustomerJourneyService) authoritativeStage(ctx context.Context, customerID string) JourneyStage {
	if s.cache == nil || customerID == "" {
		return ""
	}
	loaded, ok := s.journeyLoadState(ctx, journeyScope(ctx), customerID)
	if !ok {
		return ""
	}
	return loaded.CurrentStage
}

func (s *CustomerJourneyService) getLiveL1(scope, customerID string) (*JourneyState, bool) {
	key := journeyL1Key(scope, customerID)
	s.mu.Lock()
	defer s.mu.Unlock()
	state, ok := s.states[key]
	if !ok {
		return nil, false
	}
	if exp, ok := s.l1ExpiresAt[key]; ok && time.Now().After(exp) {
		delete(s.states, key)
		delete(s.l1ExpiresAt, key)
		return nil, false
	}
	c := cloneJourneyState(state)
	return &c, true
}

func (s *CustomerJourneyService) putL1(scope, customerID string, state *JourneyState) {
	key := journeyL1Key(scope, customerID)
	s.mu.Lock()
	stored := cloneJourneyState(state)
	s.states[key] = &stored
	s.l1ExpiresAt[key] = time.Now().Add(journeyL1TTL)
	s.mu.Unlock()
}

func (s *CustomerJourneyService) loadAuthoritative(ctx context.Context, customerID string) (*JourneyState, bool) {
	state, found, _ := s.loadAuthoritativeE(ctx, customerID)
	return state, found
}

// loadAuthoritativeE FA-JOURNEY-01：区分「读故障」与「真未找到」。
// getLiveL1 命中直接返回；否则直接读权威缓存，ErrJourneyCacheReadFault 视为故障上抛，
// 其它错误（含未命中）视为未找到。返回 (state, found, err)。
func (s *CustomerJourneyService) loadAuthoritativeE(ctx context.Context, customerID string) (*JourneyState, bool, error) {
	scope := journeyScope(ctx)
	if st, ok := s.getLiveL1(scope, customerID); ok {
		return st, true, nil
	}
	if s.cache != nil {
		var loaded JourneyState
		if err := s.cache.GetJSON(ctx, journeyStateKey(customerID), &loaded); err != nil {
			if err == ErrJourneyCacheReadFault {
				return nil, false, err
			}
			return nil, false, nil
		}
		stored := loaded
		s.putL1(scope, customerID, &stored)
		out := loaded
		return &out, true, nil
	}
	return nil, false, nil
}

// persistStateCAS FA-JOURNEY-01：按版本乐观锁持久化——写入前重读权威版本，
// 与期望版本不等则拒绝覆盖（跨实例并发保护）。成功返回 nil，冲突返回 ErrJourneyVersionConflict。
func (s *CustomerJourneyService) persistStateCAS(ctx context.Context, state *JourneyState, expectedVersion int) error {
	if state == nil || state.CustomerID == "" || s.cache == nil {
		return s.persistState(ctx, state)
	}
	var current JourneyState
	if err := s.cache.GetJSON(ctx, journeyStateKey(state.CustomerID), &current); err == nil {
		if current.Version != expectedVersion {
			return ErrJourneyVersionConflict
		}
	} else if err == ErrJourneyCacheReadFault {
		return err
	}
	// 未命中（新客户）允许首次写入。
	return s.persistState(ctx, state)
}

// GetState 获取客户旅程状态（L1 读缓存 → L2 Redis 权威 → 默认陌生客户）
func (s *CustomerJourneyService) GetState(ctx context.Context, customerID string) *JourneyState {
	if state, ok := s.loadAuthoritative(ctx, customerID); ok {
		return state
	}

	return &JourneyState{
		CustomerID:   customerID,
		CurrentStage: StageStranger,
		StageSince:   time.Now(),
		StageHistory: []JourneyEvent{},
		TotalTouches: 0,
		AutoTags:     []string{},
		Metadata:     make(map[string]string),
	}
}

// Touch 记录互动（不改变阶段）
func (s *CustomerJourneyService) Touch(ctx context.Context, customerID, source string) {

	base, found, err := s.loadAuthoritativeE(ctx, customerID)
	if err != nil {
		// FA-JOURNEY-01：读故障不当空历史初始化，放弃本次 Touch。
		logger.Warnf("journey.Touch(%s) 读故障，放弃: %v", customerID, err)
		return
	}
	if !found {
		now := time.Now()
		base = &JourneyState{
			CustomerID:   customerID,
			CurrentStage: StageContact,
			StageSince:   now,
			StageHistory: []JourneyEvent{},
			AutoTags:     []string{},
			Metadata:     make(map[string]string),
		}
	}
	state := cloneJourneyState(base)
	state.CustomerID = customerID
	state.LastTouchAt = time.Now()
	state.TotalTouches++
	expectedVersion := state.Version
	state.Version++
	// FA-JOURNEY-01：先持久成功再提交 L1，失败不提交（不留未落库的 L1 假状态）。
	if e := s.persistStateCAS(ctx, &state, expectedVersion); e != nil {
		logger.Warnf("journey.Touch(%s) 持久化失败，放弃 L1 提交: %v", customerID, e)
		return
	}
	s.putL1(journeyScope(ctx), customerID, &state)
}

// Transition 迁移阶段
func (s *CustomerJourneyService) Transition(ctx context.Context, customerID string, toStage JourneyStage, source, operatorID, reason string, metadata map[string]any) (*JourneyEvent, error) {
	if !s.isValidStage(ctx, toStage) {
		return nil, fmt.Errorf("无效的阶段: %s", toStage)
	}

	base, found, err := s.loadAuthoritativeE(ctx, customerID)
	if err != nil {
		// FA-JOURNEY-01：读故障不初始化为默认态（否则丢历史），直接返回错误。
		return nil, err
	}
	if !found {
		now := time.Now()
		base = &JourneyState{
			CustomerID:   customerID,
			CurrentStage: StageStranger,
			StageSince:   now,
			StageHistory: []JourneyEvent{},
			AutoTags:     []string{},
			Metadata:     make(map[string]string),
		}
	}
	state := cloneJourneyState(base)
	state.CustomerID = customerID
	fromStage := state.CurrentStage
	// F-S082-04 单调守卫：系统事件只能把阶段往前推（成交后再浏览页面不得退回 contact）。
	// 回退只允许人工/运维显式操作或调用方带 metadata.allow_regress=true。
	// 忽略时返回 (nil, nil)，与“已在目标阶段”同一幂等语义（调用方无需区分）。
	if fromStage != toStage && journeyStageIsRegression(fromStage, toStage) &&
		!journeyStageRegressionAllowed(source, metadata) {
		logger.Ctx(ctx).Debug().Msgf("journey.Transition(%s) 忽略阶段回退 %s → %s（source=%s）",
			customerID, fromStage, toStage, source)
		return nil, nil
	}
	if fromStage == toStage {
		// FA-JOURNEY-01：同阶段也要先持久化再提交 L1（虽不发事件）。
		expectedVersion := state.Version
		state.Version++
		if e := s.persistStateCAS(ctx, &state, expectedVersion); e != nil {
			return nil, e
		}
		s.putL1(journeyScope(ctx), customerID, &state)
		return nil, nil
	}
	event := &JourneyEvent{
		Type:       "stage_transition",
		FromStage:  fromStage,
		ToStage:    toStage,
		Reason:     reason,
		Source:     source,
		OperatorID: operatorID,
		Metadata:   metadata,
		Timestamp:  time.Now(),
	}
	state.CurrentStage = toStage
	state.StageSince = time.Now()
	state.StageHistory = append(state.StageHistory, *event)
	s.applyStageSideEffects(ctx, &state, toStage)
	// FA-JOURNEY-01：先持久化成功（带版本 CAS），再提交 L1、再发布下游事件。
	// 失败时不 putL1、不发布——不产生可被运行时命中的虚假阶段事件。
	expectedVersion := state.Version
	state.Version++
	if e := s.persistStateCAS(ctx, &state, expectedVersion); e != nil {
		return nil, e
	}
	s.putL1(journeyScope(ctx), customerID, &state)
	for _, sub := range s.subscribers {
		// sub 为 go 1.22+ 逐轮 range 变量，直接捕获与原传参等价；
		// SafeGo：订阅者回调 panic 不能击穿进程（journey 事件在消息链上触发）。
		utils.SafeGo(ctx, "journey.subscriber_event", func(_ context.Context) {
			sub.OnJourneyEvent(ctx, customerID, event)
		})
	}
	return event, nil
}

func (s *CustomerJourneyService) applyStageSideEffects(ctx context.Context, state *JourneyState, stage JourneyStage) {
	meta := StageMetas[stage]
	if meta == nil {
		return
	}
	tag := "stage:" + string(stage)
	hasTag := false
	for _, t := range state.AutoTags {
		if t == tag {
			hasTag = true
			break
		}
	}
	if !hasTag {
		state.AutoTags = append(state.AutoTags, tag)
	}
}

func (s *CustomerJourneyService) isValidStage(ctx context.Context, stage JourneyStage) bool {
	for _, s := range AllStages {
		if s == stage {
			return true
		}
	}
	return false
}

// AddSubscriber 添加订阅者
func (s *CustomerJourneyService) AddSubscriber(ctx context.Context, sub JourneySubscriber) {
	s.subscribers = append(s.subscribers, sub)
}

// ListByStage 按阶段列出客户。
//
// 名单来自 L2 的阶段索引，不是本实例的 L1 —— 这条服务在本仓是多实例的（HTTP 控制器、
// 回款钩子、跟进与草稿装配各自 New 一份），而 L1 只是**实例内** 60s 的读缓存：
// 扫本地 map 的列表只能看见"这个实例自己写过的客户"，于是回款钩子把客户切进复购期之后，
// HTTP 那一侧按阶段查仍然是空表（判据见 customer_journey_stage_index_test.go 的跨实例那一格）。
// 这与本文件头写的权威化口径是同一条：单客户读路径早已落 L2，按阶段列表是漏掉的那一条。
//
// 索引是**提示**不是权威：每个成员都回读权威态确认它还在这个阶段才收进名单，
// 所以成员换阶段（哪怕换在另一份实例上）既不用删索引条目，也不会被误报进来。
// 名单按客户号排序返回：索引是追加写的列表，到达顺序随写序变，
// 不排序的话同一份状态两次请求能给出两份顺序不同的名单。
func (s *CustomerJourneyService) ListByStage(ctx context.Context, stage JourneyStage) []string {
	if s.cache == nil {
		return s.listByStageLocal(ctx, stage)
	}
	members, err := s.cache.LRange(ctx, journeyStageIndexKey(stage), 0, -1)
	if err != nil {
		// 索引读不动时退回本实例视图，而不是回一张空表：空表与"这个阶段没有客户"
		// 在调用方看来一模一样，而前者是故障、后者是事实。
		logger.Warnf("journey.ListByStage(%s) 阶段索引读失败，退回本实例视图: %v", stage, err)
		return s.listByStageLocal(ctx, stage)
	}
	ids := []string{}
	checked := make(map[string]bool, len(members))
	for _, cid := range members {
		if cid == "" || checked[cid] {
			continue
		}
		checked[cid] = true
		if s.authoritativeStage(ctx, cid) == stage {
			ids = append(ids, cid)
		}
	}
	sort.Strings(ids)
	return ids
}

// listByStageLocal 本实例 L1 视图：缓存缺席或故障时的退路，覆盖面只有这一份实例写过的客户。
func (s *CustomerJourneyService) listByStageLocal(ctx context.Context, stage JourneyStage) []string {
	scope := journeyScope(ctx)
	s.mu.RLock()
	defer s.mu.RUnlock()
	customerIDs := []string{}
	now := time.Now()
	for key, state := range s.states {
		cid, ok := trimJourneyScope(scope, key)
		if !ok {
			continue
		}
		if exp, ok := s.l1ExpiresAt[key]; ok && now.After(exp) {
			continue
		}
		if state.CurrentStage == stage {
			customerIDs = append(customerIDs, cid)
		}
	}
	sort.Strings(customerIDs)
	return customerIDs
}

// AutoDetectSleeping 自动检测沉睡客户
// 商业逻辑：成交后 30 天未互动 → 复购期；复购期 60 天未互动 → 沉睡
// DefaultFollowup=0 的阶段（如 won）也需处理，否则成交客户无法沉淀
// 商业产品级要求：所有"持续型"阶段（contact → repurchase）必须可检测沉睡
//
// F-S082-01：候选来自**权威层**（阶段索引 + 逐成员回读 L2），不再扫本实例 L1。
// 原实现只遍历 s.states，而 cron 用的 service 实例没有任何请求写过它的 L1；
// 即使共享实例，L1 也只有 60s TTL，03:30 的定时任务永远看不到“活着的”客户。
// 现在与 ListByStage/GetOverview 同一条口径：索引只是提示，是否到期按回读到的
// 权威态判定；迁移结果按版本 CAS 写回，写失败不放进 detected。
func (s *CustomerJourneyService) AutoDetectSleeping(ctx context.Context) []string {
	now := time.Now()
	snapshots := make([]JourneyState, 0)
	s.forEachLiveState(ctx, func(state *JourneyState) {
		meta := StageMetas[state.CurrentStage]
		if meta == nil {
			return
		}
		threshold := meta.DefaultFollowup * 3
		if threshold == 0 {
			threshold = stageDefaultSleepThreshold(state.CurrentStage)
		}
		if threshold == 0 {
			return
		}
		ref := state.StageSince
		if !state.LastTouchAt.IsZero() && state.LastTouchAt.Before(ref) {
			ref = state.LastTouchAt
		}
		if state.LastTouchAt.IsZero() {
			ref = state.StageSince
		}
		// 零值时间不是“从纪元开始就没互动”：账龄未知时不做自动降级。
		if ref.IsZero() || now.Sub(ref) <= threshold {
			return
		}
		event := &JourneyEvent{
			Type:       "auto_sleep",
			FromStage:  state.CurrentStage,
			ToStage:    StageSleeping,
			Reason:     fmt.Sprintf("超 %v 未互动（阶段=%s）", threshold, state.CurrentStage),
			Source:     "system",
			OperatorID: "system",
			Timestamp:  now,
		}
		state.CurrentStage = StageSleeping
		state.StageSince = now
		state.StageHistory = append(state.StageHistory, *event)
		s.applyStageSideEffects(ctx, state, StageSleeping)
		snapshots = append(snapshots, cloneJourneyState(state))
	})
	detected := make([]string, 0, len(snapshots))
	for i := range snapshots {
		state := &snapshots[i]
		// F-S082-19：与 Transition/Touch 同一版本 CAS 口径，命中冲突说明期间
		// 有其他实例写过（例如刚发生一次 Touch），本次放弃而不是覆盖。
		expectedVersion := state.Version
		state.Version++
		if err := s.persistStateCAS(ctx, state, expectedVersion); err != nil {
			logger.Warnf("journey.autoDetectSleeping(%s) 状态持久化失败: %v", state.CustomerID, err)
			continue
		}
		s.putL1(journeyScope(ctx), state.CustomerID, state)
		detected = append(detected, state.CustomerID)
	}
	return detected
}

// JourneySleepCron 客户旅程沉睡检测定时任务。
//
// H4 债务修复：AutoDetectSleeping 此前零调用（无任何 cron 注册），沉睡检测实际永不运行。
// 现每日 03:30（CST，早于 CustomerRFMCron 的 04:00 重算）执行一次，
// 将超过阶段阈值未互动的客户自动迁移至 sleeping 阶段。
type JourneySleepCron struct {
	svc       *CustomerJourneyService
	stop      chan struct{}
	wg        sync.WaitGroup
	startOnce sync.Once
}

// NewJourneySleepCron 构造（svc 为 nil 时使用默认构造）
func NewJourneySleepCron(svc *CustomerJourneyService) *JourneySleepCron {
	if svc == nil {
		svc = NewCustomerJourneyService()
	}
	return &JourneySleepCron{svc: svc, stop: make(chan struct{})}
}

// Start 启动每日调度（幂等：重复调用仅启动一次）
func (c *JourneySleepCron) Start(ctx context.Context) {
	c.startOnce.Do(func() {
		c.wg.Add(1)
		go c.loop(ctx)
		logger.Info("[JourneySleepCron] 已启动（每日 03:30 CST 沉睡客户自动检测）")
	})
}

// Stop 停止（幂等：重复调用安全返回）
func (c *JourneySleepCron) Stop(_ context.Context) {
	select {
	case <-c.stop:
		return
	default:
		close(c.stop)
	}
	c.wg.Wait()
	logger.Info("[JourneySleepCron] 已停止")
}

func (c *JourneySleepCron) loop(ctx context.Context) {
	defer c.wg.Done()
	cst := time.FixedZone("CST", 8*3600)
	for {
		next := time.Now().In(cst).Add(24 * time.Hour)
		next = time.Date(next.Year(), next.Month(), next.Day(), 3, 30, 0, 0, cst)
		timer := time.NewTimer(time.Until(next))
		select {
		case <-c.stop:
			timer.Stop()
			return
		case <-timer.C:
			detected := c.runOnce(ctx)
			logger.Ctx(ctx).Info().Int("detected", len(detected)).
				Msg("[JourneySleepCron] 沉睡客户自动检测完成")
		}
	}
}

func (c *JourneySleepCron) runOnce(ctx context.Context) (detected []string) {
	defer func() {
		if r := recover(); r != nil {
			logger.Ctx(ctx).Error().Msgf("[JourneySleepCron] 沉睡检测 panic: %v\nstack: %s", r, debug.Stack())
			detected = nil
		}
	}()
	if c.svc == nil {
		logger.Ctx(ctx).Error().Msg("[JourneySleepCron] svc 为 nil，跳过沉睡检测")
		return nil
	}
	// 租户扇出（specs/001-saas-multi-tenant T020）：沉睡检测按租户隔离执行。
	// F-S082-07：每个租户只跑一遍，detected 明细在回调内聚合；不再在扇出后
	// 用无租户 ctx 再跑一次（那一次会把状态写进 hmcache:sys:* 全局命名空间）。
	var mu sync.Mutex
	_, err := tenant.Fanout(ctx, nil, func(ctx context.Context, _ uint) (int64, error) {
		ids := c.svc.AutoDetectSleeping(ctx)
		if len(ids) > 0 {
			mu.Lock()
			detected = append(detected, ids...)
			mu.Unlock()
		}
		return int64(len(ids)), nil
	})
	if err != nil {
		logger.Ctx(ctx).Warn().Msgf("[JourneySleepCron] 租户扇出失败（部分租户未检测）: %v", err)
	}
	return detected
}

func stageDefaultSleepThreshold(stage JourneyStage) time.Duration {
	switch stage {
	case StageWon, StageAfterSale:
		return 90 * 24 * time.Hour
	case StageRepurchase:
		return 60 * 24 * time.Hour
	case StageQuoted:
		return 7 * 24 * time.Hour
	default:
		return 0
	}
}

// JourneyStageOverview 阶段总览
type JourneyStageOverview struct {
	Stage        JourneyStage `json:"stage"`
	Label        string       `json:"label"`
	Count        int          `json:"count"`
	Rate         float64      `json:"rate"`
	AvgStayHours float64      `json:"avg_stay_hours"`
}

// JourneyOverview 客户旅程总览
type JourneyOverview struct {
	TotalCustomers int                    `json:"total_customers"`
	Stages         []JourneyStageOverview `json:"stages"`
	TotalEvents    int                    `json:"total_events"`
	GeneratedAt    time.Time              `json:"generated_at"`
}

// forEachLiveState 遍历「当前还活着」的旅程状态，同一客户只回调一次。
//
// 有缓存时以 Redis 阶段索引为入口，而不是扫本实例的 L1（s.states）。
// L1 只是本实例 60s 的读缓存：重启、换实例、或者这份实例只是没被写过的读侧，
// 它都是空的 —— 旧实现直接扫 L1，于是「库里有 169 个客户」在总览/漏斗上读成 0
// （UI 验证 F14：`/customerJourney/dashboard` 客户总数 0）。
//
// 索引只是提示：成员逐个回读权威态并按**权威态的阶段**计数（不是索引所在的阶段），
// 所以成员换了阶段、旧阶段索引条目还在时也不会重复计数、不会算错格子。
// 索引读不动时与其他读路径同口径：Warn 后退回本实例视图，而不是回一张空表。
func (s *CustomerJourneyService) forEachLiveState(ctx context.Context, fn func(state *JourneyState)) {
	if fn == nil {
		return
	}
	if s.cache == nil {
		// 无缓存后端（单机降级）：只能看本实例 L1，过期条目按 TTL 丢掉。
		s.mu.RLock()
		now := time.Now()
		scope := journeyScope(ctx)
		snapshot := make([]*JourneyState, 0, len(s.states))
		for key, state := range s.states {
			if _, ok := trimJourneyScope(scope, key); !ok {
				continue
			}
			if exp, ok := s.l1ExpiresAt[key]; ok && now.After(exp) {
				continue
			}
			cloned := cloneJourneyState(state)
			snapshot = append(snapshot, &cloned)
		}
		s.mu.RUnlock()
		for _, state := range snapshot {
			fn(state)
		}
		return
	}

	seen := make(map[string]bool)
	scanned := 0
	scope := journeyScope(ctx)
	for _, stage := range AllStages {
		members, err := s.cache.LRange(ctx, journeyStageIndexKey(stage), 0, -1)
		if err != nil {
			logger.Warnf("journey.forEachLiveState(%s) 阶段索引读失败，跳过该阶段: %v", stage, err)
			continue
		}
		for _, customerID := range members {
			if customerID == "" || seen[customerID] {
				continue
			}
			seen[customerID] = true
			if scanned >= journeyOverviewScanCap {
				// 兜底：每个成员一次 GetJSON，索引无上限时这份扫描会把总览拖成秒级。
				// 截断要留痕——"读数偏小"和"没有客户"在页面上长得一样。
				logger.Warnf("journey.forEachLiveState 扫描超过 %d 人，本次总览读数被截断", journeyOverviewScanCap)
				return
			}
			scanned++
			loaded, ok := s.journeyLoadState(ctx, scope, customerID)
			if !ok {
				// 索引是追加写的：状态过期被 TTL 清掉后索引条目还在，
				// 这种成员已不是"活着的客户"，跳过（回读权威态就是这层过滤）。
				continue
			}
			fn(&loaded)
		}
	}
}

// GetOverview 获取全旅程总览（各阶段客户数 + 转化率）
func (s *CustomerJourneyService) GetOverview(ctx context.Context) *JourneyOverview {
	overview := &JourneyOverview{
		Stages:      make([]JourneyStageOverview, 0, len(AllStages)),
		GeneratedAt: time.Now(),
	}

	stageCounts := make(map[JourneyStage]int, len(AllStages))
	stageStaySum := make(map[JourneyStage]float64, len(AllStages))
	now := time.Now()
	s.forEachLiveState(ctx, func(state *JourneyState) {
		overview.TotalCustomers++
		stageCounts[state.CurrentStage]++
		// 零值 StageSince 不是"从公元元年开始停留"：算进去会把平均停留拉到 1.7e7 小时。
		if !state.StageSince.IsZero() {
			stageStaySum[state.CurrentStage] += now.Sub(state.StageSince).Hours()
		}
		overview.TotalEvents += len(state.StageHistory)
	})

	// 客户 360 里有档案、但从未触发旅程的客户不是“不存在”。旧口径只统计
	// 旅程索引成员，导致“客户总数=1、客户 360=37”的误导读数。这里把差额
	// 计入陌生客户；已索引客户仍按权威阶段计数，不会重复。
	if s.customers != nil {
		if total, err := s.customers.CountAll(ctx); err == nil && total > int64(overview.TotalCustomers) {
			missing := int(total) - overview.TotalCustomers
			stageCounts[StageStranger] += missing
			overview.TotalCustomers = int(total)
		}
	}

	for _, st := range AllStages {
		count := stageCounts[st]
		var rate float64
		if overview.TotalCustomers > 0 {
			rate = float64(count) / float64(overview.TotalCustomers) * 100
		}
		var avgStay float64
		if count > 0 {
			avgStay = stageStaySum[st] / float64(count)
		}
		meta := StageMetas[st]
		label := string(st)
		if meta != nil {
			label = meta.Label
		}
		overview.Stages = append(overview.Stages, JourneyStageOverview{
			Stage:        st,
			Label:        label,
			Count:        count,
			Rate:         rate,
			AvgStayHours: avgStay,
		})
	}
	return overview
}

// Funnel 构建基于客户旅程的转化漏斗（H2：自 sales_dashboard.FunnelByJourney 迁移）
// 商业逻辑：每阶段的客户数 + 阶段间转化率 + 端到端转化率
func (s *CustomerJourneyService) Funnel(ctx context.Context) *JourneyFunnel {
	funnel := &JourneyFunnel{
		Stages:      make([]JourneyFunnelStage, 0, len(AllStages)),
		GeneratedAt: time.Now(),
	}

	stageCounts := make(map[JourneyStage]int)
	stageDwell := make(map[JourneyStage][]float64)
	ownerLoad := make(map[JourneyStage]map[string]int)

	dwellNow := time.Now()
	s.forEachLiveState(ctx, func(state *JourneyState) {
		stageCounts[state.CurrentStage]++
		dwell := 0.0
		if !state.StageSince.IsZero() {
			dwell = dwellNow.Sub(state.StageSince).Hours() / 24
		}
		stageDwell[state.CurrentStage] = append(stageDwell[state.CurrentStage], dwell)
		if ownerLoad[state.CurrentStage] == nil {
			ownerLoad[state.CurrentStage] = make(map[string]int)
		}
		owner := state.Metadata["owner_id"]
		if owner == "" {
			owner = "unassigned"
		}
		ownerLoad[state.CurrentStage][owner]++
	})

	funnel.TotalEntered = stageCounts[StageStranger] + stageCounts[StageLead] + stageCounts[StageContact]
	funnel.TotalWon = stageCounts[StageWon]
	if funnel.TotalEntered > 0 {
		funnel.EndToEndRate = float64(funnel.TotalWon) / float64(funnel.TotalEntered)
		// F-S082-05：TotalEntered 只是“当前仍停留在早期阶段”的人数，不是同批进入
		// 漏斗的 cohort；已推进到 won 的客户不在分母里，比值因此可能 >1。
		// 契约上转化率不能超过 100%，先夹到 1，避免仪表盘展示 250% 这种读数。
		if funnel.EndToEndRate > 1 {
			funnel.EndToEndRate = 1
		}
	}

	orderedStages := []JourneyStage{
		StageStranger, StageLead, StageContact, StageInterested,
		StageQuoted, StageWon,
	}
	for _, st := range orderedStages {
		count := stageCounts[st]
		dwells := stageDwell[st]
		avgDwell := 0.0
		if len(dwells) > 0 {
			sum := 0.0
			for _, d := range dwells {
				sum += d
			}
			avgDwell = sum / float64(len(dwells))
		}
		meta := StageMetas[st]
		label := string(st)
		if meta != nil && meta.Label != "" {
			label = meta.Label
		}
		funnel.Stages = append(funnel.Stages, JourneyFunnelStage{
			Stage:        st,
			Label:        label,
			Customers:    count,
			AvgDwellDays: avgDwell,
			OwnerLoad:    ownerLoad[st],
		})
	}
	for i := range funnel.Stages {
		// StageRate 必须与同函数里 EndToEndRate/AvgDwellDays/StepRate 同口径守卫：
		// TotalEntered=0（窗口内零进入，新建租户的常态）时 0/0 会算出 NaN，
		// json.Marshal 对 NaN 直接报 "unsupported value"；而 gin 的 c.JSON 先写
		// 200 再序列化，于是端点只剩一个空 body —— 客户端读到的是一次"成功"的空响应。
		if funnel.TotalEntered > 0 {
			funnel.Stages[i].StageRate = float64(funnel.Stages[i].Customers) / float64(funnel.TotalEntered) * 100
			// 同 EndToEndRate：非 cohort 口径下可能超过 100%，按契约夹住。
			if funnel.Stages[i].StageRate > 100 {
				funnel.Stages[i].StageRate = 100
			}
		}
		if i == 0 {
			funnel.Stages[i].StepRate = 100
		} else if funnel.Stages[i-1].Customers > 0 {
			funnel.Stages[i].StepRate = float64(funnel.Stages[i].Customers) / float64(funnel.Stages[i-1].Customers) * 100
		}
	}
	return funnel
}
