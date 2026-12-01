package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

// HandoffRule 升级规则定义
// 规则存储在 system_config_kv 中，key = "handoff_rules"，value 是 JSON 数组
type HandoffRule struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Enabled     bool   `json:"enabled"`
	Order       int    `json:"order"`
	Condition   string `json:"condition"`
	TargetRole  string `json:"target_role"`
	Action      string `json:"action"`
	Description string `json:"description,omitempty"`
}

// errHandoffRuleAlreadyApplied 规则已在本会话应用过（决策记录幂等命中）。
// 不是错误，CheckRules 直接跳过，避免每轮 cron 刷重复键告警。
var errHandoffRuleAlreadyApplied = errors.New("handoff rule already applied")

type HandoffChainService struct {
	repo *repository.HandoffChainRepository
}

// NewHandoffChainService 创建转派链服务
func NewHandoffChainService() *HandoffChainService {
	return &HandoffChainService{repo: repository.NewHandoffChainRepository()}
}

// LoadRules 从 system_config_kv 加载规则（经 repository 收口）
func (s *HandoffChainService) LoadRules(ctx context.Context) ([]HandoffRule, error) {
	if s.repo == nil {
		return defaultHandoffRules(), nil
	}

	raw, err := s.repo.GetHandoffRules(ctx)
	if err != nil {
		return nil, fmt.Errorf("load handoff_rules: %w", err)
	}
	if raw == "" {
		return defaultHandoffRules(), nil
	}
	var rules []HandoffRule
	if err := json.Unmarshal([]byte(raw), &rules); err != nil {
		logger.Warnf("[HandoffChain] 解析 handoff_rules JSON 失败，使用默认规则: %v", err)
		return defaultHandoffRules(), nil
	}

	out := make([]HandoffRule, 0, len(rules))
	for _, r := range rules {
		if r.Enabled {
			out = append(out, r)
		}
	}

	sortHandoffRules(out)
	return out, nil
}

// SaveRules 保存规则到 system_config_kv
func (s *HandoffChainService) SaveRules(ctx context.Context, rules []HandoffRule) error {
	data, err := json.Marshal(rules)
	if err != nil {
		return fmt.Errorf("marshal rules: %w", err)
	}
	if s.repo == nil {
		return fmt.Errorf("db 未初始化")
	}
	_, err = s.repo.SaveHandoffRules(ctx, string(data))
	return err
}

// CheckRules 对指定会话执行规则链检查
//
// sessionID 是业务会话号（customer_sessions.session_id），与决策记录里登记的口径一致。
//
// 返回触发的规则列表（已执行）+ 建议动作
func (s *HandoffChainService) CheckRules(ctx context.Context, sessionID string) ([]string, error) {
	rules, err := s.LoadRules(ctx)
	if err != nil {
		return nil, err
	}
	if len(rules) == 0 {
		return nil, nil
	}
	if s.repo == nil {
		return nil, nil
	}

	sessRow, err := s.repo.GetHandoffSessionSnapshot(ctx, sessionID)
	if err != nil {
		return nil, fmt.Errorf("查询会话: %w", err)
	}
	sess := struct {
		Status          string     `gorm:"column:status"`
		CreatedAt       time.Time  `gorm:"column:created_at"`
		ResolvedAt      *time.Time `gorm:"column:resolved_at"`
		CsatScore       *int       `gorm:"column:rating"`
		AssignedAgentID *uint      `gorm:"column:agent_id"`
	}{
		Status:          sessRow.Status,
		CreatedAt:       sessRow.CreatedAt,
		ResolvedAt:      sessRow.ResolvedAt,
		CsatScore:       sessRow.CsatScore,
		AssignedAgentID: sessRow.AssignedAgentID,
	}

	now := time.Now()
	var triggered []string
	for _, r := range rules {
		if !r.Enabled {
			continue
		}
		if s.matchRule(r, sess, now) {
			if err := s.applyRule(ctx, r, sessionID); err != nil {
				if errors.Is(err, errHandoffRuleAlreadyApplied) {
					continue
				}
				logger.Warnf("[HandoffChain] 规则 %s 应用失败: %v", r.ID, err)
				continue
			}
			triggered = append(triggered, r.ID)
			logger.Infof("[HandoffChain] 规则触发 rule=%s session=%s action=%s target=%s",
				r.ID, sessionID, r.Action, r.TargetRole)
		}
	}
	return triggered, nil
}

// RunCron 扫描本租户未解决会话并执行规则链
// 供 cron 定期调用（建议每 5 分钟）
func (s *HandoffChainService) RunCron(ctx context.Context, limit int) (int, error) {
	if s.repo == nil {
		return 0, nil
	}
	if limit <= 0 {
		limit = 200
	}

	rows, err := s.repo.ListUnresolvedSessionIDs(ctx, limit)
	if err != nil {
		return 0, err
	}
	triggeredTotal := 0
	for _, rowID := range rows {
		tr, err := s.CheckRules(ctx, rowID)
		if err != nil {
			logger.Warnf("[HandoffChain] CheckRules session=%s 失败: %v", rowID, err)
			continue
		}
		triggeredTotal += len(tr)
	}
	logger.Infof("[HandoffChain] cron 扫描完成 sessions=%d triggered=%d", len(rows), triggeredTotal)
	return triggeredTotal, nil
}

func (s *HandoffChainService) matchRule(rule HandoffRule, sess struct {
	Status          string     `gorm:"column:status"`
	CreatedAt       time.Time  `gorm:"column:created_at"`
	ResolvedAt      *time.Time `gorm:"column:resolved_at"`
	CsatScore       *int       `gorm:"column:rating"`
	AssignedAgentID *uint      `gorm:"column:agent_id"`
}, now time.Time) bool {

	if sess.Status == "resolved" || sess.Status == "closed" {
		return false
	}
	switch rule.ID {
	case "escalate_24h":

		if sess.ResolvedAt != nil {
			return false
		}
		return now.Sub(sess.CreatedAt) > 24*time.Hour
	case "transfer_low_csat":

		if sess.CsatScore == nil || *sess.CsatScore > 2 {
			return false
		}
		return sess.ResolvedAt == nil
	default:

		return evalSimpleCondition(rule.Condition, sess, now)
	}
}

func (s *HandoffChainService) applyRule(ctx context.Context, rule HandoffRule, sessionID string) error {

	record := model.HandoffDecisionRecord{
		DecisionID:   handoffDecisionID(rule.ID, sessionID),
		SessionID:    sessionID,
		Reason:       truncateHandoffRunes(rule.Action+"_by_rule:"+rule.ID, 64),
		ReasonDetail: rule.Description,
		IntentType:   truncateHandoffRunes(rule.TargetRole, 64),
	}

	// 顺序：先落副作用（升级），再写决策记录。
	//
	// 反过来写（旧实现）时决策行是最先提交的"已应用"标记：EscalateSession 一旦失败
	// （瞬时 DB 错、终态竞争、租户守卫），下一轮 cron 命中 ErrHandoffDecisionExists
	// 就当成"已应用"永久跳过——审计表说升级了，会话其实没升级（F-S017-04）。
	// EscalateSession 现在是带终态谓词的幂等 CAS，重试只会把 waiting 再写一次；
	// 而决策记录写失败时重跑仍会重新升级，不会留下"有标记、无效果"的状态。
	if rule.Action == "escalate" {
		if err := s.repo.EscalateSession(ctx, sessionID); err != nil {
			return fmt.Errorf("升级会话 %s: %w", sessionID, err)
		}
	}

	if err := s.repo.CreateHandoffDecisionRecord(ctx, &record); err != nil {
		if errors.Is(err, repository.ErrHandoffDecisionExists) {
			return errHandoffRuleAlreadyApplied
		}
		return fmt.Errorf("写转派决策记录: %w", err)
	}
	return nil
}

func evalSimpleCondition(cond string, sess interface{}, now time.Time) bool {

	switch {
	case handoffContains(cond, "24h"):

		return false
	}
	return false
}

func handoffContains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(s) > 0 && (len(sub) == 0 || handoffSearchSubstring(s, sub)))
}

func handoffSearchSubstring(s, sub string) bool {
	for i := 0; i <= len(s)-len(sub); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func defaultHandoffRules() []HandoffRule {
	return []HandoffRule{
		{
			ID:          "escalate_24h",
			Name:        "24 小时未解决升级到主管",
			Enabled:     true,
			Order:       1,
			Condition:   "unresolved > 24h",
			TargetRole:  "supervisor",
			Action:      "escalate",
			Description: "会话创建超过 24 小时仍未解决，自动升级到 supervisor 处理",
		},
		{
			ID:          "transfer_low_csat",
			Name:        "低分+未解决转派专家",
			Enabled:     true,
			Order:       2,
			Condition:   "csat <= 2 && unresolved",
			TargetRole:  "specialist",
			Action:      "transfer",
			Description: "客户 CSAT 评分 ≤ 2 但会话仍未解决，自动转派到 specialist 跟进",
		},
	}
}

func sortHandoffRules(rules []HandoffRule) {
	for i := 1; i < len(rules); i++ {
		for j := i; j > 0 && rules[j-1].Order > rules[j].Order; j-- {
			rules[j-1], rules[j] = rules[j], rules[j-1]
		}
	}
}

// handoffDecisionID 生成固定 64 字符以内的幂等键；sessionID 可能长达 128，
// 直接拼接会触发 handoff_decisions.decision_id varchar(64) 写入失败。
func handoffDecisionID(ruleID, sessionID string) string {
	sum := sha256.Sum256([]byte(ruleID + "|" + sessionID))
	return "hd_" + hex.EncodeToString(sum[:20])
}

func truncateHandoffRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}
