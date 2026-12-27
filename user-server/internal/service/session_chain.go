package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

// sessionCSATTrigger 是 TriggerCSATOnClose 对 CSAT 的最小依赖面。
// 抽出它只为让单测能用纯内存替身捕获异步 ctx 的租户绑定；默认实现仍是
// NewCSATService，且构造仍在 goroutine 之外（见 TriggerCSATOnClose 的注释）。
type sessionCSATTrigger interface {
	Trigger(ctx context.Context, sessionID, triggeredBy string) (*model.CSATSurvey, error)
}

// SessionChainService 会话生命周期链服务
type SessionChainService struct {
	repo *repository.SessionChainRepository
	csat sessionCSATTrigger // 测试接缝；nil → NewCSATService()
}

// NewSessionChainService 构造
func NewSessionChainService() *SessionChainService {
	return &SessionChainService{repo: repository.NewSessionChainRepository()}
}

// NewSessionChainServiceFromGlobal 便捷构造
func NewSessionChainServiceFromGlobal() *SessionChainService {
	return NewSessionChainService()
}

// TriggerCSATOnClose 会话关闭时自动下发 CSAT（csat_survey_listener 语义）。
// 由 UpdateSessionStatus 在 resolved/closed 迁移点调用；fire-and-forget 不阻塞。
func (s *SessionChainService) TriggerCSATOnClose(session *model.CustomerSession) {
	if session == nil || session.SessionID == "" {
		return
	}
	// 租户只能取自 session 行本身：这是关闭时的回调，请求 ctx 在调用点已经丢失。
	// on 模式下 TenantID 缺失必须 fail-closed（异步写库会被隔离 callback 拒掉，
	// 与其派出必然失败的任务，不如不派）；off 模式沿用默认租户。
	tenantID := session.TenantID
	if tenantID == 0 {
		if tenant.IsMultiTenant() {
			return
		}
		tenantID = tenant.DefaultTenantID
	}
	// 仓储在构造时读 pkg/db 的全局句柄（repository/csat.go:23 等三处），所以构造必须留在调用方
	// 这一侧：一旦放进下面的异步体，那次读就可能与"下一条用例改写全局句柄"的 db.SetTestDB()
	// 撞在同一地址上 —— -race 在 TestE2E_WebChat_* 之间实测到这条竞态（单跑不复现）。
	csat := s.csat
	if csat == nil {
		csat = NewCSATService()
	}
	go func() {
		defer func() {
			if r := recover(); r != nil {
				logger.Errorf("[panic-recover] %T: %v\n%s", r, r, string(debug.Stack()))
			}
		}()
		// 只携带 session 的租户，不继承请求里的 SystemScope 等 value；
		// 裸 Background 在 on 模式下会被隔离 callback fail-closed，自动 CSAT 永远落不了库。
		baseCtx := tenant.OnlyTenant(context.Background(), tenantID)
		ctx, cancel := context.WithTimeout(baseCtx, utils.RagMetricsTimeout)
		defer cancel()
		if _, err := csat.Trigger(ctx, session.SessionID, "auto"); err != nil {

			return
		}
	}()
}

// AutoResolveConfigKey KV 键
const AutoResolveConfigKey = "session.auto_resolve"

// AutoResolveConfig SLA 配置
type AutoResolveConfig struct {
	Enabled       bool   `json:"enabled"`
	Hours         int    `json:"hours"`
	OnlyClosedOff bool   `json:"only_open_like"`
	AddTag        string `json:"add_tag"`
}

// DefaultAutoResolveConfig 默认关闭
func DefaultAutoResolveConfig() AutoResolveConfig {
	return AutoResolveConfig{Enabled: false, Hours: 72, OnlyClosedOff: true, AddTag: "auto_resolved"}
}

// GetAutoResolveConfig 读配置
func (s *SessionChainService) GetAutoResolveConfig(ctx context.Context) AutoResolveConfig {
	cfg := DefaultAutoResolveConfig()
	raw, err := repository.NewSystemConfigKVRepository().Get(ctx, AutoResolveConfigKey)
	if err != nil || raw == "" {
		return cfg
	}
	var p AutoResolveConfig
	if json.Unmarshal([]byte(raw), &p) == nil {
		if p.Hours <= 0 {
			p.Hours = cfg.Hours
		}
		return p
	}
	return cfg
}

// SaveAutoResolveConfig 存配置
func (s *SessionChainService) SaveAutoResolveConfig(ctx context.Context, cfg *AutoResolveConfig) error {
	if cfg.Hours <= 0 || cfg.Hours > 24*90 {
		return fmt.Errorf("hours 必须在 1-2160")
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	_, err = repository.NewSystemConfigKVRepository().Upsert(ctx, AutoResolveConfigKey, string(raw))
	return err
}

// RunAutoResolve SLA 扫描（cron 入口）：无活动超时会话 → 打标 + 关闭
func (s *SessionChainService) RunAutoResolve(ctx context.Context) (int, error) {
	cfg := s.GetAutoResolveConfig(ctx)
	if !cfg.Enabled {
		return 0, nil
	}
	threshold := time.Now().Add(-time.Duration(cfg.Hours) * time.Hour)
	sessions, err := s.repo.ListStaleSessions(ctx, threshold)
	if err != nil {
		return 0, err
	}
	closed := 0
	for _, sess := range sessions {

		if cfg.AddTag != "" {
			var tags []string
			_ = json.Unmarshal([]byte(sess.Tags), &tags)
			has := false
			for _, t := range tags {
				if t == cfg.AddTag {
					has = true
					break
				}
			}
			if !has {
				tags = append(tags, cfg.AddTag)
				if merged, err := json.Marshal(tags); err == nil {
					_ = s.repo.UpdateSessionTags(ctx, sess.ID, string(merged))
				}
			}
		}
		if err := s.repo.CloseSessionByPK(ctx, sess.ID); err == nil {
			closed++
		}
	}
	return closed, nil
}

// ReopenOnInboundMessage 访客消息落库后调用：resolved/closed 会话自动回 waiting（toggle_status 语义）。
// 返回 true=发生了 reopen。
func (s *SessionChainService) ReopenOnInboundMessage(ctx context.Context, sessionID string) (bool, error) {
	return s.repo.ReopenSessionOnInbound(ctx, sessionID)
}

// GetSession 根据 session_id 获取会话（供 controller 层复用，避免直接 db.GetDB）
func (s *SessionChainService) GetSession(ctx context.Context, sessionID string) (*model.CustomerSession, error) {
	return s.repo.GetSessionBySessionID(ctx, sessionID)
}

// 支持的事件
const (
	RuleEventConversationCreated = "conversation_created"
	RuleEventMessageInbound      = "message_inbound"
	RuleEventSessionResolved     = "session_resolved"
)

// 支持的动作
const (
	RuleActAddTag      = "add_tag"
	RuleActSetPriority = "set_priority"
	RuleActAssign      = "assign"
	RuleActClose       = "close"
	RuleActSendMessage = "send_message"
	RuleActAddNote     = "add_note"
	RuleActWebhook     = "webhook"
)

// RuleCondition 条件
type RuleCondition struct {
	Field string `json:"field"`
	Op    string `json:"op"`
	Value string `json:"value"`
}

// RuleAction 动作
type RuleAction struct {
	Type  string `json:"type"`
	Value string `json:"value"`
}

// RuleEngineService 规则引擎
type RuleEngineService struct {
	repo *repository.AutomationRuleRepository
	now  func() time.Time
}

// NewRuleEngineService 构造
func NewRuleEngineService() *RuleEngineService {
	return &RuleEngineService{
		repo: repository.NewAutomationRuleRepository(),
		now:  time.Now,
	}
}

// NewRuleEngineServiceFromGlobal 便捷构造
func NewRuleEngineServiceFromGlobal() *RuleEngineService { return NewRuleEngineService() }

// List 规则列表
func (s *RuleEngineService) List(ctx context.Context, event string) ([]*model.AutomationRule, error) {
	return s.repo.ListRules(ctx, event)
}

// DispatchWithText 完整入口（带消息内容）
func (s *RuleEngineService) DispatchWithText(ctx context.Context, event, sessionID string, inboundText string, session *model.CustomerSession) {
	rules, err := s.repo.ListEnabledRulesByEvent(ctx, event)
	if err != nil {
		return
	}
	for _, rule := range rules {
		if session == nil || !s.matchConditions(rule, session, inboundText) {
			continue
		}
		if rule.DelayMinutes > 0 {
			pending := &model.RulePendingExecution{
				RuleID: rule.ID, SessionID: sessionID,
				ExecuteAt: s.now().Add(time.Duration(rule.DelayMinutes) * time.Minute),
			}
			_ = s.repo.CreatePendingRuleExecution(ctx, pending)
			continue
		}
		s.executeRule(ctx, rule, sessionID, session)
	}
}

func (s *RuleEngineService) matchConditions(rule *model.AutomationRule, sess *model.CustomerSession, inboundText string) bool {
	var conds []RuleCondition
	if json.Unmarshal([]byte(rule.Conditions), &conds) != nil {
		return true
	}
	for _, c := range conds {
		var actual string
		switch c.Field {
		case "group_code":
			actual = string(sess.GroupCode)
		case "status":
			actual = string(sess.Status)
		case "one_id":
			actual = sess.OneID
		case "account_id":
			actual = sess.AccountID
		case "priority":
			actual = fmt.Sprintf("%d", sess.Priority)
		case "tags":
			actual = sess.Tags
		case "content":
			actual = inboundText
		default:
			return false
		}
		switch c.Op {
		case "eq":
			if actual != c.Value {
				return false
			}
		case "contains":
			if !strings.Contains(actual, c.Value) {
				return false
			}
		case "gt":
			if numActual, err1 := strconv.Atoi(actual); err1 == nil {
				if numExpected, err2 := strconv.Atoi(c.Value); err2 == nil {
					if !(numActual > numExpected) {
						return false
					}
					break
				}
			}
			if !(actual > c.Value) {
				return false
			}
		case "lt":
			if numActual, err1 := strconv.Atoi(actual); err1 == nil {
				if numExpected, err2 := strconv.Atoi(c.Value); err2 == nil {
					if !(numActual < numExpected) {
						return false
					}
					break
				}
			}
			if !(actual < c.Value) {
				return false
			}
		case "ge":
			if numActual, err1 := strconv.Atoi(actual); err1 == nil {
				if numExpected, err2 := strconv.Atoi(c.Value); err2 == nil {
					if !(numActual >= numExpected) {
						return false
					}
					break
				}
			}
			if !(actual >= c.Value) {
				return false
			}
		case "le":
			if numActual, err1 := strconv.Atoi(actual); err1 == nil {
				if numExpected, err2 := strconv.Atoi(c.Value); err2 == nil {
					if !(numActual <= numExpected) {
						return false
					}
					break
				}
			}
			if !(actual <= c.Value) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func (s *RuleEngineService) executeRule(ctx context.Context, rule *model.AutomationRule, sessionID string, sess *model.CustomerSession) {
	var acts []RuleAction
	if json.Unmarshal([]byte(rule.Actions), &acts) != nil {
		return
	}
	for _, a := range acts {
		var err error
		switch a.Type {
		case RuleActAddTag:
			var tags []string
			_ = json.Unmarshal([]byte(sess.Tags), &tags)
			has := false
			for _, t := range tags {
				if t == a.Value {
					has = true
					break
				}
			}
			if !has {
				tags = append(tags, a.Value)
				if merged, jm := json.Marshal(tags); jm == nil {
					err = s.repo.UpdateSessionFieldsBySessionID(ctx, sessionID, "tags", string(merged))
				}
			}
		case RuleActSetPriority:
			lvl := 0
			_, _ = fmt.Sscanf(a.Value, "%d", &lvl)
			err = s.repo.UpdateSessionFieldsBySessionID(ctx, sessionID, "priority", lvl)
		case RuleActAssign:
			err = s.repo.UpdateSessionFieldsBySessionID(ctx, sessionID, "agent_id", a.Value)
		case RuleActClose:
			err = s.repo.UpdateSessionFieldsBySessionID(ctx, sessionID, "status", model.SessionStatusClosed)
		case RuleActSendMessage:
			now := time.Now()
			rec := &model.MessageHub{
				GroupCode:      string(sess.GroupCode),
				MsgID:          fmt.Sprintf("rule_%s_%s_%d", rule.Name, sessionID, now.UnixNano()),
				AccountID:      sess.AccountID,
				Direction:      "outbound",
				Status:         "pending",
				MsgType:        "text",
				SenderID:       "system",
				SenderName:     "自动化",
				Content:        a.Value,
				ConversationID: sessionID,
				TraceID:        "rule",
				SentAt:         now,
			}
			err = s.repo.CreateRuleOutboundMessage(ctx, rec)
		case RuleActAddNote:
			m := NewSessionMessageRepository()
			err = m.Create(ctx, &model.SessionMessage{
				SessionID: sessionID, Content: fmt.Sprintf("[自动化:%s] %s", rule.Name, a.Value),
				SenderType: "staff", SenderName: "自动化", IsInternal: true,
			})
		case RuleActWebhook:
			PublishWebhookEvent(ctx, "rule.triggered", map[string]any{
				"rule": rule.Name, "session_id": sessionID, "action": a.Type, "value": a.Value,
			})
		}
		if err != nil {
			slog.Warn("[RuleEngine] 动作执行失败", "rule", rule.Name, "action", a.Type, "err", err)
			return
		}
	}
	_ = s.repo.IncrementRuleRunCount(ctx, rule)
}

// ProcessPendingRules 延迟规则复核（cron 入口）
func (s *RuleEngineService) ProcessPendingRules(ctx context.Context) (int, error) {
	pendings, err := s.repo.ListDuePendingExecutions(ctx, time.Now())
	if err != nil {
		return 0, err
	}
	done := 0
	for _, p := range pendings {
		rule, err := s.repo.GetRuleByID(ctx, p.RuleID)
		if err != nil || !rule.Enabled {
			_ = s.repo.UpdatePendingExecutionStatus(ctx, p.ID, "failed")
			continue
		}
		sess, err := s.repo.GetSessionBySessionID(ctx, p.SessionID)
		if err != nil {
			_ = s.repo.UpdatePendingExecutionStatus(ctx, p.ID, "failed")
			continue
		}
		if !s.matchConditions(rule, sess, "") {
			_ = s.repo.UpdatePendingExecutionStatus(ctx, p.ID, "done")
			done++
			continue
		}
		s.executeRule(ctx, rule, p.SessionID, sess)
		_ = s.repo.UpdatePendingExecutionStatus(ctx, p.ID, "done")
		done++
	}
	return done, nil
}

// SessionMessageRepoAlias 别名（executeRule AddNote 用）
func NewSessionMessageRepository() *repository.SessionMessageRepository {
	return repository.NewSessionMessageRepository()
}
