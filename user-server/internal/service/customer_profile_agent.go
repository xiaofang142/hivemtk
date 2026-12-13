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

type CustomerProfileAgentService struct {
	repo  *repository.AIAgentRepository
	rules repository.CustomerProfileRuleRepository
}

func NewCustomerProfileAgentServiceWithRepo(repo *repository.AIAgentRepository) *CustomerProfileAgentService {
	return &CustomerProfileAgentService{repo: repo, rules: repository.NewCustomerProfileRuleRepository()}
}

func NewCustomerProfileAgentServiceWithRepos(repo *repository.AIAgentRepository, rules repository.CustomerProfileRuleRepository) *CustomerProfileAgentService {
	return &CustomerProfileAgentService{repo: repo, rules: rules}
}

var errCustomerProfileAgentStoreUnavailable = errors.New("客户画像智能体存储不可用")

type CustomerProfileAgentInput struct {
	Agent             *model.AIAgent
	Status            *int
	TagPool           []string
	Keywords          []string
	SemanticKeywords  []string
	SystemDescription string
	RuleEnabled       *bool
}

type CustomerProfileAgentView struct {
	*model.AIAgent
	TagPool           []string `json:"tag_pool"`
	Keywords          []string `json:"keywords"`
	SemanticKeywords  []string `json:"semantic_keywords"`
	SystemDescription string   `json:"system_description"`
	RuleEnabled       bool     `json:"rule_enabled"`
	RuleID            int64    `json:"rule_id"`
}

func (s *CustomerProfileAgentService) List(ctx context.Context, keyword string) ([]*CustomerProfileAgentView, error) {
	if s == nil || s.repo == nil {
		return nil, errCustomerProfileAgentStoreUnavailable
	}
	agents, err := s.repo.List(ctx, string(model.AgentTypeCustomerProfile), -1, strings.TrimSpace(keyword))
	if err != nil {
		return nil, err
	}
	views := make([]*CustomerProfileAgentView, 0, len(agents))
	for _, a := range agents {
		views = append(views, s.viewFor(ctx, a))
	}
	return views, nil
}

func (s *CustomerProfileAgentService) viewFor(ctx context.Context, a *model.AIAgent) *CustomerProfileAgentView {
	view := &CustomerProfileAgentView{
		AIAgent:          a,
		TagPool:          []string{},
		Keywords:         []string{},
		SemanticKeywords: []string{},
		RuleEnabled:      true,
	}
	rule, err := s.rules.GetByScope(ctx, "agent", a.ID)
	if err != nil || rule == nil {
		return view
	}
	view.TagPool = append([]string{}, rule.TagPool...)
	view.Keywords = append([]string{}, rule.Keywords...)
	view.SemanticKeywords = append([]string{}, rule.SemanticKeywords...)
	view.SystemDescription = rule.SystemDescription
	view.RuleEnabled = rule.Enabled
	view.RuleID = rule.ID
	return view
}

func (s *CustomerProfileAgentService) GetDetail(ctx context.Context, id uint) (*CustomerProfileAgentView, error) {
	if s == nil || s.repo == nil || id == 0 {
		return nil, errCustomerProfileAgentStoreUnavailable
	}
	a, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if a == nil || !strings.EqualFold(a.AgentType, string(model.AgentTypeCustomerProfile)) {
		return nil, nil
	}
	return s.viewFor(ctx, a), nil
}

func (s *CustomerProfileAgentService) Create(ctx context.Context, in *CustomerProfileAgentInput) (*CustomerProfileAgentView, error) {
	if s == nil || s.repo == nil {
		return nil, errCustomerProfileAgentStoreUnavailable
	}
	if in == nil || in.Agent == nil || strings.TrimSpace(in.Agent.Name) == "" {
		return nil, errors.New("客户画像智能体名称不能为空")
	}
	a := in.Agent
	a.AgentType = string(model.AgentTypeCustomerProfile)
	a.AgentMode = normalizeAgentMode(a.AgentMode)
	a.AgentCode = strings.TrimSpace(a.AgentCode)
	if a.AgentCode == "" {
		a.AgentCode = fmt.Sprintf("cp_%d", time.Now().UnixNano())
	}
	if strings.TrimSpace(a.Persona) == "" {
		a.Persona = "你是客户画像智能体：从双方对话中提取客户特征并输出可复用的画像标签，不参与自动回复。"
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

func (s *CustomerProfileAgentService) Update(ctx context.Context, in *CustomerProfileAgentInput) (*CustomerProfileAgentView, error) {
	if s == nil || s.repo == nil || in == nil || in.Agent == nil || in.Agent.ID == 0 {
		return nil, errCustomerProfileAgentStoreUnavailable
	}
	a := in.Agent
	existing, err := s.repo.GetByID(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	if existing == nil || !strings.EqualFold(existing.AgentType, string(model.AgentTypeCustomerProfile)) {
		return nil, errors.New("客户画像智能体不存在")
	}
	a.AgentType = string(model.AgentTypeCustomerProfile)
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

func (s *CustomerProfileAgentService) saveRule(ctx context.Context, agentID uint, in *CustomerProfileAgentInput) error {
	if s == nil || s.rules == nil || agentID == 0 || in == nil {
		return nil
	}
	existing, err := s.rules.GetByScope(ctx, "agent", agentID)
	if err != nil {
		return err
	}
	rule := &model.CustomerProfileRule{
		Scope:             "agent",
		ScopeID:           agentID,
		TagPool:           model.JSONStrings(normalizeRuleWords(in.TagPool)),
		Keywords:          model.JSONStrings(normalizeRuleWords(in.Keywords)),
		SemanticKeywords:  model.JSONStrings(normalizeRuleWords(in.SemanticKeywords)),
		SystemDescription: strings.TrimSpace(in.SystemDescription),
		Enabled:           boolOrDefaultTrue(in.RuleEnabled),
	}
	if existing == nil {
		return s.rules.Create(ctx, rule)
	}
	updates := map[string]any{
		"tag_pool":           rule.TagPool,
		"keywords":           rule.Keywords,
		"semantic_keywords":  rule.SemanticKeywords,
		"system_description": rule.SystemDescription,
	}
	if in.RuleEnabled != nil {
		updates["enabled"] = *in.RuleEnabled
	}
	return s.rules.Update(ctx, existing.ID, updates)
}

func (s *CustomerProfileAgentService) Delete(ctx context.Context, id uint) error {
	if s == nil || s.repo == nil || id == 0 {
		return errCustomerProfileAgentStoreUnavailable
	}
	existing, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if existing == nil || !strings.EqualFold(existing.AgentType, string(model.AgentTypeCustomerProfile)) {
		return errors.New("客户画像智能体不存在")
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
