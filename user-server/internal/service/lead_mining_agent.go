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

// LeadMiningAgentService 「线索发现智能体」独立注册服务（FR-026，T047）。
//
// 设计口径（R8.3-B）：
//   - 不新建表；复用既有 ai_agents 表 / AIAgentRepository，以 agent_type='lead_mining' 子类型区分。
//   - 对外只暴露线索发现智能体的 CRUD，所有写操作强制把 agent_type 固定为 lead_mining，
//     避免调用方把销售型智能体挂进线索发现注册表。
//   - 列表/详情以 Status=-1 取全量（管理端要能看到停用项），关键字沿用仓储既有口径。
type LeadMiningAgentService struct {
	repo  *repository.AIAgentRepository
	rules repository.LeadMiningRuleRepository
}

// NewLeadMiningAgentServiceWithRepo 用显式仓储构造（装配点/测试用）；repo 为 nil 时方法走 fail-closed。
func NewLeadMiningAgentServiceWithRepo(repo *repository.AIAgentRepository) *LeadMiningAgentService {
	return &LeadMiningAgentService{repo: repo, rules: repository.NewLeadMiningRuleRepository()}
}

// NewLeadMiningAgentServiceWithRepos 同时注入智能体仓储与规则仓储（测试用）。
func NewLeadMiningAgentServiceWithRepos(repo *repository.AIAgentRepository, rules repository.LeadMiningRuleRepository) *LeadMiningAgentService {
	return &LeadMiningAgentService{repo: repo, rules: rules}
}

var errLeadMiningAgentStoreUnavailable = errors.New("线索发现智能体存储不可用")

// LeadMiningAgentInput 线索发现智能体保存输入：智能体本体 + 其发掘规则。
//
// 规则落 lead_mining_rules 的 scope='agent' 行（scope_id = ai_agents.id），
// 检测链路按 agent > account > channel 顺序取值，因此「线索发现智能体」页是
// 关键词/语义词/规则描述的唯一可写入口，不再另设账号级规则页。
type LeadMiningAgentInput struct {
	Agent             *model.AIAgent
	Keywords          []string
	SemanticKeywords  []string
	SystemDescription string
	RuleEnabled       bool
}

// LeadMiningAgentView 读侧视图：智能体本体 + 该智能体自己的规则。
type LeadMiningAgentView struct {
	*model.AIAgent
	Keywords          []string `json:"keywords"`
	SemanticKeywords  []string `json:"semantic_keywords"`
	SystemDescription string   `json:"system_description"`
	RuleEnabled       bool     `json:"rule_enabled"`
	RuleID            int64    `json:"rule_id"`
}

// List 线索发现智能体列表（FR-026 列表），每个智能体带上它自己的规则。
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

// viewFor 组装智能体 + 规则；规则缺失时返回空关键词与「启用」缺省，
// 让前端新增后立刻可编辑同一份配置。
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

// Get 线索发现智能体详情（智能体本体 + 规则）；非本子类型返回 nil（fail-closed）。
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

// Get 只返回智能体本体，满足 LeadMiningAgentReader 接口（配置解析链路只需要本体）。
func (s *LeadMiningAgentService) Get(ctx context.Context, id uint) (*model.AIAgent, error) {
	view, err := s.GetDetail(ctx, id)
	if err != nil || view == nil {
		return nil, err
	}
	return view.AIAgent, nil
}

// Create 新增线索发现智能体（FR-026 新增）。强制子类型 + 生成 agent_code + 必填兜底，
// 同时把关键词/语义词/规则描述写成该智能体的规则行。
func (s *LeadMiningAgentService) Create(ctx context.Context, in *LeadMiningAgentInput) (*LeadMiningAgentView, error) {
	if s == nil || s.repo == nil {
		return nil, errLeadMiningAgentStoreUnavailable
	}
	a := in.Agent
	if a == nil || strings.TrimSpace(a.Name) == "" {
		return nil, errors.New("线索发现智能体名称不能为空")
	}
	a.AgentType = string(model.AgentTypeLeadMining)
	a.AgentMode = normalizeAgentMode(a.AgentMode)
	a.AgentCode = strings.TrimSpace(a.AgentCode)
	if a.AgentCode == "" {
		a.AgentCode = fmt.Sprintf("lm_%d", time.Now().UnixNano())
	}
	if strings.TrimSpace(a.Persona) == "" {
		a.Persona = "你是线索发现智能体：只从双方对话中识别商机、判定类型并归档，不参与自动回复。"
	}
	if a.Status == 0 {
		a.Status = 1
	}
	if err := s.repo.Create(ctx, a); err != nil {
		return nil, err
	}
	if err := s.saveRule(ctx, a.ID, in); err != nil {
		return nil, err
	}
	return s.viewFor(ctx, a), nil
}

// Update 修改线索发现智能体（FR-026 修改）。强制子类型，不允许把本类改成别类。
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
	if err := s.repo.Update(ctx, a); err != nil {
		return nil, err
	}
	if err := s.saveRule(ctx, a.ID, in); err != nil {
		return nil, err
	}
	return s.viewFor(ctx, a), nil
}

// saveRule 把智能体的发掘规则 upsert 到 scope='agent' 那一行。
// 已存在则原地更新（保留 rule id 与创建时间），不存在则新建。
func (s *LeadMiningAgentService) saveRule(ctx context.Context, agentID uint, in *LeadMiningAgentInput) error {
	if s == nil || s.rules == nil || agentID == 0 || in == nil {
		return nil
	}
	existing, err := s.rules.GetByScope(ctx, "agent", agentID)
	if err != nil {
		return err
	}
	rule := &model.LeadMiningRule{
		ID:                0,
		Scope:             "agent",
		ScopeID:           agentID,
		Keywords:          model.JSONStrings(normalizeRuleWords(in.Keywords)),
		SemanticKeywords:  model.JSONStrings(normalizeRuleWords(in.SemanticKeywords)),
		SystemDescription: strings.TrimSpace(in.SystemDescription),
		Enabled:           in.RuleEnabled,
	}
	if existing != nil {
		return s.rules.Update(ctx, existing.ID, map[string]any{
			"keywords":           rule.Keywords,
			"semantic_keywords":  rule.SemanticKeywords,
			"system_description": rule.SystemDescription,
			"enabled":            rule.Enabled,
		})
	}
	return s.rules.Create(ctx, rule)
}

// normalizeRuleWords 去掉空白项与重复项，避免同一关键词重复计入命中证据。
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

// Delete 删除线索发现智能体（FR-026 删除）。仅允许删本子类型，连带清理它的规则行。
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
