package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

type LeadMiningAgentService struct {
	repo  *repository.AIAgentRepository
	rules repository.LeadMiningRuleRepository
}

func NewLeadMiningAgentServiceWithRepo(repo *repository.AIAgentRepository) *LeadMiningAgentService {
	return &LeadMiningAgentService{repo: repo, rules: repository.NewLeadMiningRuleRepository()}
}

func NewLeadMiningAgentServiceWithRepos(repo *repository.AIAgentRepository, rules repository.LeadMiningRuleRepository) *LeadMiningAgentService {
	return &LeadMiningAgentService{repo: repo, rules: rules}
}

var errLeadMiningAgentStoreUnavailable = errors.New("线索发现智能体存储不可用")

type LeadMiningAgentInput struct {
	Agent             *model.AIAgent
	Status            *int
	Keywords          []string
	SemanticKeywords  []string
	SystemDescription string
	RuleEnabled       *bool
}

type LeadMiningAgentView struct {
	*model.AIAgent
	Keywords          []string `json:"keywords"`
	SemanticKeywords  []string `json:"semantic_keywords"`
	SystemDescription string   `json:"system_description"`
	RuleEnabled       bool     `json:"rule_enabled"`
	RuleID            int64    `json:"rule_id"`
}

func (s *LeadMiningAgentService) List(ctx context.Context, keyword string) ([]*LeadMiningAgentView, error) {
	if s == nil || s.repo == nil {
		return nil, errLeadMiningAgentStoreUnavailable
	}
	agents, err := s.repo.List(ctx, string(model.AgentTypeLeadMining), -1, strings.TrimSpace(keyword))
	if err != nil {
		return nil, err
	}
	views := make([]*LeadMiningAgentView, 0, len(agents))
	for _, a := range agents {
		views = append(views, s.viewFor(ctx, a))
	}
	return views, nil
}

func (s *LeadMiningAgentService) viewFor(ctx context.Context, a *model.AIAgent) *LeadMiningAgentView {
	view := &LeadMiningAgentView{AIAgent: a, Keywords: []string{}, SemanticKeywords: []string{}, RuleEnabled: true}
	rule, err := s.rules.GetByScope(ctx, "agent", a.ID)
	if err != nil || rule == nil {
		return view
	}
	view.Keywords = append([]string{}, rule.Keywords...)
	view.SemanticKeywords = append([]string{}, rule.SemanticKeywords...)
	view.SystemDescription = rule.SystemDescription
	view.RuleEnabled = rule.Enabled
	view.RuleID = rule.ID
	return view
}

func (s *LeadMiningAgentService) GetDetail(ctx context.Context, id uint) (*LeadMiningAgentView, error) {
	if s == nil || s.repo == nil || id == 0 {
		return nil, errLeadMiningAgentStoreUnavailable
	}
	a, err := s.repo.GetByID(ctx, id)
	if err != nil || a == nil {
		if err != nil {
			return nil, err
		}
		return nil, nil
	}
	if !strings.EqualFold(a.AgentType, string(model.AgentTypeLeadMining)) {
		return nil, nil
	}
	return s.viewFor(ctx, a), nil
}

func (s *LeadMiningAgentService) Get(ctx context.Context, id uint) (*model.AIAgent, error) {
	view, err := s.GetDetail(ctx, id)
	if err != nil || view == nil {
		return nil, err
	}
	return view.AIAgent, nil
}

func ruleAgentStatus(requested *int, fallback int) int {
	if requested == nil {
		return fallback
	}
	return *requested
}

func (s *LeadMiningAgentService) Create(ctx context.Context, in *LeadMiningAgentInput) (*LeadMiningAgentView, error) {
	if s == nil || s.repo == nil {
		return nil, errLeadMiningAgentStoreUnavailable
	}
	if in == nil || in.Agent == nil || strings.TrimSpace(in.Agent.Name) == "" {
		return nil, errors.New("线索发现智能体名称不能为空")
	}
	a := in.Agent
	a.AgentType = string(model.AgentTypeLeadMining)
	a.AgentMode = normalizeAgentMode(a.AgentMode)
	a.AgentCode = strings.TrimSpace(a.AgentCode)
	if a.AgentCode == "" {
		a.AgentCode = fmt.Sprintf("lm_%d", time.Now().UnixNano())
	}
	if strings.TrimSpace(a.Persona) == "" {
		a.Persona = "你是线索发现智能体：只从双方对话中识别商机、判定类型并归档，不参与自动回复。"
	}
	a.Status = ruleAgentStatus(in.Status, 1)
	if err := s.repo.CreateRuleAgent(ctx, a); err != nil {
		return nil, err
	}
	if err := s.saveRule(ctx, a.ID, in); err != nil {
		return nil, err
	}
	return s.viewFor(ctx, a), nil
}

func (s *LeadMiningAgentService) Update(ctx context.Context, in *LeadMiningAgentInput) (*LeadMiningAgentView, error) {
	if s == nil || s.repo == nil || in == nil || in.Agent == nil || in.Agent.ID == 0 {
		return nil, errLeadMiningAgentStoreUnavailable
	}
	a := in.Agent
	existing, err := s.repo.GetByID(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	if existing == nil || !strings.EqualFold(existing.AgentType, string(model.AgentTypeLeadMining)) {
		return nil, errors.New("线索发现智能体不存在")
	}
	a.AgentType = string(model.AgentTypeLeadMining)
	a.AgentCode = existing.AgentCode
	a.Status = ruleAgentStatus(in.Status, existing.Status)
	if err := s.repo.Update(ctx, a); err != nil {
		return nil, err
	}
	if err := s.saveRule(ctx, a.ID, in); err != nil {
		return nil, err
	}
	return s.viewFor(ctx, a), nil
}

func (s *LeadMiningAgentService) saveRule(ctx context.Context, agentID uint, in *LeadMiningAgentInput) error {
	if s == nil || s.rules == nil || agentID == 0 || in == nil {
		return nil
	}
	existing, err := s.rules.GetByScope(ctx, "agent", agentID)
	if err != nil {
		return err
	}
	rule := &model.LeadMiningRule{
		Scope:             "agent",
		ScopeID:           agentID,
		Keywords:          model.JSONStrings(normalizeRuleWords(in.Keywords)),
		SemanticKeywords:  model.JSONStrings(normalizeRuleWords(in.SemanticKeywords)),
		SystemDescription: strings.TrimSpace(in.SystemDescription),
		Enabled:           boolOrDefaultTrue(in.RuleEnabled),
	}
	if existing == nil {
		return s.rules.Create(ctx, rule)
	}
	updates := map[string]any{
		"keywords":           rule.Keywords,
		"semantic_keywords":  rule.SemanticKeywords,
		"system_description": rule.SystemDescription,
	}
	if in.RuleEnabled != nil {
		updates["enabled"] = *in.RuleEnabled
	}
	return s.rules.Update(ctx, existing.ID, updates)
}

func normalizeRuleWords(words []string) []string {
	out := make([]string, 0, len(words))
	seen := make(map[string]struct{}, len(words))
	for _, raw := range words {
		w := strings.TrimSpace(raw)
		if w == "" {
			continue
		}
		if _, ok := seen[w]; ok {
			continue
		}
		seen[w] = struct{}{}
		out = append(out, w)
	}
	return out
}

func (s *LeadMiningAgentService) Delete(ctx context.Context, id uint) error {
	if s == nil || s.repo == nil || id == 0 {
		return errLeadMiningAgentStoreUnavailable
	}
	existing, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if existing == nil || !strings.EqualFold(existing.AgentType, string(model.AgentTypeLeadMining)) {
		return errors.New("线索发现智能体不存在")
	}
	if s.rules != nil {
		if rule, ruleErr := s.rules.GetByScope(ctx, "agent", id); ruleErr == nil && rule != nil {
			if delErr := s.rules.Delete(ctx, rule.ID); delErr != nil {
				return delErr
			}
		}
	}
	return s.repo.Delete(ctx, id)
}

func normalizeAgentMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case string(model.AgentModeActive):
		return string(model.AgentModeActive)
	default:
		return string(model.AgentModePassive)
	}
}
