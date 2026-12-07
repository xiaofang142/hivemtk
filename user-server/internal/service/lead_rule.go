package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

type LeadRuleTarget struct {
	ChannelAccountID uint
	ChannelID        uint
	// AgentID 是账号绑定的线索发现智能体。规则优先取智能体自己的那份，
	// 因为「线索发现智能体」页是配置关键词/语义词/规则描述的唯一可写入口；
	// channel/account 两级只作为该智能体未配置时的回退（存量规则仍然生效）。
	AgentID uint
}

var ErrLeadRuleNotFound = errors.New("未找到适用的线索发掘规则")

type LeadRuleService struct {
	repo repository.LeadMiningRuleRepository
}

func NewLeadRuleService() *LeadRuleService {
	return &LeadRuleService{repo: repository.NewLeadMiningRuleRepository()}
}

func NewLeadRuleServiceWithRepo(repo repository.LeadMiningRuleRepository) *LeadRuleService {
	return &LeadRuleService{repo: repo}
}

func (s *LeadRuleService) Resolve(ctx context.Context, target LeadRuleTarget) (*model.LeadMiningRule, error) {
	if s == nil || s.repo == nil {
		return nil, ErrLeadRuleNotFound
	}
	return resolveRuleForTarget(ctx, s.repo, target)
}

func (s *LeadRuleService) List(ctx context.Context) ([]model.LeadMiningRule, error) {
	if s == nil || s.repo == nil {
		return nil, ErrLeadRuleNotFound
	}
	return s.repo.List(ctx)
}

func (s *LeadRuleService) Save(ctx context.Context, m *model.LeadMiningRule) error {
	if m == nil {
		return errors.New("规则为空")
	}
	m.Scope = strings.ToLower(strings.TrimSpace(m.Scope))
	switch m.Scope {
	case "agent", "channel", "account":
		if m.ScopeID == 0 {
			return errors.New("agent/channel/account 粒度必须指定 scope_id")
		}
	default:
		return errors.New("scope 仅支持 agent/channel/account；全局兜底已移除")
	}
	if s == nil || s.repo == nil {
		return ErrLeadRuleNotFound
	}
	if m.ID > 0 {
		return s.repo.Update(ctx, m.ID, map[string]any{
			"scope": m.Scope, "scope_id": m.ScopeID,
			"keywords": m.Keywords, "semantic_keywords": m.SemanticKeywords,
			"system_description": m.SystemDescription, "enabled": m.Enabled,
		})
	}
	return s.repo.Create(ctx, m)
}

func (s *LeadRuleService) SetEnabled(ctx context.Context, id int64, enabled bool) error {
	if s == nil || s.repo == nil {
		return ErrLeadRuleNotFound
	}
	return s.repo.Update(ctx, id, map[string]any{"enabled": enabled})
}

func (s *LeadRuleService) Delete(ctx context.Context, id int64) error {
	if s == nil || s.repo == nil {
		return ErrLeadRuleNotFound
	}
	return s.repo.Delete(ctx, id)
}

type LeadMiningConfigSnapshot struct {
	Version          string
	Enabled          bool
	RuleScope        string
	RuleID           int64
	RuleDescription  string
	Keywords         []string
	SemanticWords    []string
	Tags             []string
	Requirement      string
	MinIntentScore   int
	Model            string
	LeadAgentID      uint
	LeadAgentMode    string
	LeadAgentPersona string
	LeadAgentPrompt  string
}

func (s *LeadMiningConfigSnapshot) Matches(other *LeadMiningConfigSnapshot) bool {
	if s == nil || other == nil {
		return false
	}
	return s.Version == other.Version && s.Version != ""
}

func (s *LeadMiningConfigSnapshot) Consume(consumer string) string {
	if s == nil {
		return ""
	}
	switch consumer {
	case "gate", "detection", "judge", "persistence":
		return s.Version
	default:
		return ""
	}
}

type LeadMiningRuleResolver interface {
	GetByScope(ctx context.Context, scope string, scopeID uint) (*model.LeadMiningRule, error)
}

type LeadMiningAgentReader interface {
	Get(ctx context.Context, id uint) (*model.AIAgent, error)
}

var ErrLeadAgentNotConfigured = errors.New("请为渠道账号绑定已启用的线索发现智能体")

type LeadMiningConfigResolver struct {
	rules   LeadMiningRuleResolver
	agent   LeadMiningAgentReader
	configs LeadMiningConfigReader
}

type LeadMiningConfigReader interface {
	GetSingleton(ctx context.Context) (*model.LeadMiningConfig, error)
}

func (r *LeadMiningConfigResolver) SetAgentReader(agent LeadMiningAgentReader) {
	if r != nil {
		r.agent = agent
	}
}

func NewLeadMiningConfigResolver() *LeadMiningConfigResolver {
	return &LeadMiningConfigResolver{
		rules:   repository.NewLeadMiningRuleRepository(),
		agent:   NewLeadMiningAgentServiceWithRepo(repository.NewAIAgentRepository()),
		configs: repository.NewLeadMiningConfigRepository(),
	}
}

func NewLeadMiningConfigResolverWithDeps(rules LeadMiningRuleResolver, agent LeadMiningAgentReader, configs ...LeadMiningConfigReader) *LeadMiningConfigResolver {
	resolver := &LeadMiningConfigResolver{rules: rules, agent: agent}
	if len(configs) == 1 {
		resolver.configs = configs[0]
	}
	return resolver
}

func (r *LeadMiningConfigResolver) Resolve(ctx context.Context, target LeadRuleTarget, agentID ...uint) (*LeadMiningConfigSnapshot, error) {
	if r == nil {
		return nil, ErrLeadRuleNotFound
	}
	rule, err := resolveRuleForTarget(ctx, r.rules, target)
	if err != nil {
		return nil, err
	}
	if len(agentID) != 1 || agentID[0] == 0 || r.agent == nil {
		return nil, ErrLeadAgentNotConfigured
	}
	agent, err := r.agent.Get(ctx, agentID[0])
	if err != nil {
		return nil, err
	}
	if agent == nil || agent.ID != agentID[0] || agent.Status != 1 || !strings.EqualFold(agent.AgentType, string(model.AgentTypeLeadMining)) {
		return nil, ErrLeadAgentNotConfigured
	}
	snap := &LeadMiningConfigSnapshot{
		Enabled: rule.Enabled, RuleScope: rule.Scope, RuleID: rule.ID,
		RuleDescription: rule.SystemDescription,
		Keywords:        append([]string(nil), rule.Keywords...), SemanticWords: append([]string(nil), rule.SemanticKeywords...),
		MinIntentScore: leadMiningMinimumIntentScore, Model: strings.TrimSpace(agent.LLMModel),
		LeadAgentID: agent.ID, LeadAgentMode: agent.AgentMode, LeadAgentPersona: agent.Persona, LeadAgentPrompt: agent.SystemPrompt,
	}
	if r.configs != nil {
		cfg, cfgErr := r.configs.GetSingleton(ctx)
		if cfgErr != nil {
			return nil, cfgErr
		}
		if cfg != nil {
			snap.Tags = append([]string(nil), cfg.Tags...)
			snap.Requirement = strings.TrimSpace(cfg.Requirement)
		}
	}
	snap.Version = fingerprintLeadMiningSnapshot(snap)
	return snap, nil
}

func resolveRuleForTarget(ctx context.Context, repo LeadMiningRuleResolver, target LeadRuleTarget) (*model.LeadMiningRule, error) {
	if repo == nil {
		return nil, ErrLeadRuleNotFound
	}
	candidates := make([]struct {
		scope   string
		scopeID uint
	}, 0, 3)
	// agent 最优先：账号绑定哪个线索发现智能体，就取该智能体自己的规则。
	// 这是唯一由「线索发现智能体」页维护的一份配置，避免与账号级再各存一份。
	if target.AgentID > 0 {
		candidates = append(candidates, struct {
			scope   string
			scopeID uint
		}{"agent", target.AgentID})
	}
	if target.ChannelAccountID > 0 {
		candidates = append(candidates, struct {
			scope   string
			scopeID uint
		}{"account", target.ChannelAccountID})
	}
	if target.ChannelID > 0 {
		candidates = append(candidates, struct {
			scope   string
			scopeID uint
		}{"channel", target.ChannelID})
	}
	for _, c := range candidates {
		rule, err := repo.GetByScope(ctx, c.scope, c.scopeID)
		if err != nil {
			return nil, err
		}
		if rule != nil && rule.Enabled {
			return rule, nil
		}
	}
	return nil, ErrLeadRuleNotFound
}

func fingerprintLeadMiningSnapshot(s *LeadMiningConfigSnapshot) string {
	parts := []string{
		strconv.FormatBool(s.Enabled), s.RuleScope, strconv.FormatInt(s.RuleID, 10), s.RuleDescription,
		strings.Join(s.Keywords, ","), strings.Join(s.SemanticWords, ","), s.Requirement,
		strconv.Itoa(s.MinIntentScore), s.Model, strconv.FormatUint(uint64(s.LeadAgentID), 10),
		s.LeadAgentMode, s.LeadAgentPersona, s.LeadAgentPrompt,
	}
	sort.Strings(parts)
	h := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return fmt.Sprintf("lm-%s", hex.EncodeToString(h[:8]))
}
