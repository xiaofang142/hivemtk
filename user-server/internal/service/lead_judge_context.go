package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"

	agentcontext "hivemtk-user/internal/aiagent/context"
	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/model"
)

// ---- LEAD-04：共享业务标签/备注输入（双方实际模型请求消费） ----

const (
	// BusinessNoteFact 表示已发生事实（来自转人工/情感/线索判定的既成事件）。
	BusinessNoteFact = "fact"
	// BusinessNoteSuggestion 表示模型或坐席给出的建议，不得被当成已发生事实。
	BusinessNoteSuggestion = "suggestion"
	// sharedBusinessInputBudget 单侧共享业务信息进入模型请求的长度预算（runes）。
	sharedBusinessInputBudget = 800
)

// BusinessNote 带来源/时间/属性的一条业务备注。
// Source 取 ContextNoteNamespaceAutoReply / ContextNoteNamespaceLeadMining；
// Attribute 取 BusinessNoteFact / BusinessNoteSuggestion / BusinessNoteLegacyUnverified。
type BusinessNote struct {
	Source    string `json:"source"`
	At        int64  `json:"at,omitempty"`
	Attribute string `json:"attribute"`
	Text      string `json:"text"`
}

// SharedBusinessInput 一方从共享上下文读到、准备送入模型的业务信息。
type SharedBusinessInput struct {
	Notes   []BusinessNote `json:"notes,omitempty"`
	Tags    []string       `json:"tags,omitempty"`
	Summary string         `json:"summary,omitempty"`
}

// EncodeBusinessNote 把结构备注编码为 tags 列中的 note: 条目（不改 schema）。
func EncodeBusinessNote(n BusinessNote) string {
	attr := NormalizeBusinessNoteAttribute(n.Attribute)
	return contextNotePrefix + n.Source + ":" + attr + "|" + strconv.FormatInt(n.At, 10) + "|" + n.Text
}

// DecodeBusinessNote 解码备注；存量 note:namespace:文本 只能降级为待核实历史信息。
func DecodeBusinessNote(tag string) (BusinessNote, bool) {
	if !strings.HasPrefix(tag, contextNotePrefix) {
		return BusinessNote{}, false
	}
	raw := strings.TrimPrefix(tag, contextNotePrefix)
	idx := strings.Index(raw, ":")
	if idx <= 0 {
		return BusinessNote{}, false
	}
	note := BusinessNote{Source: raw[:idx]}
	payload := raw[idx+1:]
	if parts := strings.SplitN(payload, "|", 3); len(parts) == 3 {
		at, err := strconv.ParseInt(parts[1], 10, 64)
		if err == nil {
			note.Attribute = NormalizeBusinessNoteAttribute(parts[0])
			note.At, note.Text = at, parts[2]
			return note, note.Text != ""
		}
	}
	note.Attribute, note.Text = BusinessNoteLegacyUnverified, payload
	return note, note.Text != ""
}

// SharedBusinessInputFromContext 从共享上下文读取对方备注 + 纯业务标签 + 摘要。
// 传自己的 namespace，跳过自己写的条目；按长度预算裁剪，避免超长备注放大模型请求。
func SharedBusinessInputFromContext(conv *model.ConversationContext, ownNamespace string, budget int) SharedBusinessInput {
	out := SharedBusinessInput{}
	if conv == nil {
		return out
	}
	out.Summary = strings.TrimSpace(conv.Summary)
	for _, tag := range conv.Tags {
		tag = strings.TrimSpace(tag)
		if tag == "" {
			continue
		}
		if strings.HasPrefix(tag, contextNotePrefix) {
			note, ok := DecodeBusinessNote(tag)
			if ok && note.Source != ownNamespace {
				out.Notes = append(out.Notes, note)
			}
			continue
		}
		out.Tags = append(out.Tags, tag)
	}
	if budget <= 0 {
		budget = sharedBusinessInputBudget
	}
	budgetRunes := []rune(strings.Join([]string{out.Summary, strings.Join(out.Tags, "")}, ""))
	for i := range out.Notes {
		budgetRunes = append(budgetRunes, []rune(out.Notes[i].Text)...)
	}
	if len(budgetRunes) > budget {
		// 超预算时按备注倒序（最近写入优先）裁剪，再裁标签/摘要。
		kept := make([]BusinessNote, 0, len(out.Notes))
		used := len([]rune(out.Summary))
		for i := len(out.Notes) - 1; i >= 0; i-- {
			n := len([]rune(out.Notes[i].Text))
			if used+n > budget {
				continue
			}
			used += n
			kept = append([]BusinessNote{out.Notes[i]}, kept...)
		}
		out.Notes = kept
	}
	return out
}

// PromptBlock 生成可直接放入双方模型请求的业务信息块。
// 建议属性明确标注为建议，禁止被当成已发生事实。
func (in SharedBusinessInput) PromptBlock() string {
	if in.empty() {
		return ""
	}
	var b strings.Builder
	b.WriteString("【共享业务信息（另一智能体写入）】\n")
	if in.Summary != "" {
		b.WriteString("- 会话摘要：" + in.Summary + "\n")
	}
	for _, tag := range in.Tags {
		b.WriteString("- 业务标签：" + tag + "\n")
	}
	for _, note := range in.Notes {
		label := businessNoteAttributeLabel(note.Attribute)
		b.WriteString(fmt.Sprintf("- 备注[来源=%s 时间=%d 属性=%s]：%s\n", note.Source, note.At, label, note.Text))
	}
	b.WriteString("以上仅为另一智能体写入的信息，不替代当前消息证据。\n")
	return b.String()
}

func (in SharedBusinessInput) empty() bool {
	return len(in.Notes) == 0 && len(in.Tags) == 0 && strings.TrimSpace(in.Summary) == ""
}

// LeadJudgeContext 二次 LLM 汇总判断的富上下文（FR-013）。
//
// 相比旧的 Judge(cfg, history)，本上下文额外携带：账号/渠道两级规则、三路检测证据、
// ConversationContext 多轮/历史消息与成员角色分类。dispatcherJudge 新增
// JudgeWithContext 使用本结构；测试注入的 fake LLMJudge 未实现该可选方法，
// 走原有 Judge 路径，保持向后兼容。
type LeadJudgeContext struct {
	JudgementID      string
	Rule             *model.LeadMiningRule
	Messages         []DetectionMessage
	Hits             []model.LeadMiningHit
	Conversation     *model.ConversationContext
	ChannelAccountID uint
	AccountID        string
	GroupCode        string
	IsGroup          bool
	GroupID          string
	// GroupRoleCounts 群成员发言角色计数（由 AggregateGroupContext 聚合得到）。
	// 仅群聊场景填充；单聊为 nil，提示中不输出群成员统计行。
	GroupRoleCounts map[string]int
	// GroupAggregateFailed 群聊聚合失败：提示里标注证据不完整，不静默降级。
	GroupAggregateFailed bool
	// LM-12：三路检测落库失败时保留已计算结果与失败原因，但不把空 Hits 当完整证据。
	DetectionFailed bool
	// Evidence 本次授权的源消息级快照（真实 MsgID/成员/时间/覆盖水位）；
	// 合成 history_N 不属于快照，不得作为结论引用。
	Evidence *LeadEvidenceSnapshot
	// ReactEvidence D18 ReAct 工具取证收集到的证据（只读取证，失败带降级标记）。
	ReactEvidence []string
	ReactDegraded bool
	// SharedBusiness LEAD-04：自动回复侧写入的标签/备注/摘要，进入判定模型请求。
	SharedBusiness SharedBusinessInput
	// AgentSnapshot FR-026：本次冻结的线索发现智能体配置（与 gate/判定同版本）。
	// 智能体的 system_prompt / persona 据此进入判定提示，model 用于计量归因。
	AgentSnapshot *LeadMiningConfigSnapshot
	PolicyVersion uint
	// Scope / ContextView 为不可变上下文快照；存在时判定必须按 audience 过滤历史并绑定 canonical session。
	Scope              *agentcontext.ConversationScope
	ContextView        *agentcontext.AgentConversationContext
	EvidenceScores     *LeadEvidenceScores `json:"evidence_scores,omitempty"`
	WindowRounds       int                 `json:"window_rounds,omitempty"`
	ConversationRounds int                 `json:"conversation_rounds,omitempty"`
}

// leadReactHook 由装配点注入 ReAct 取证循环；未注入时判定走既有主链（向后兼容）。
// 签名与 runLeadReactLoop 对齐，便于单测注入假实现。
// 并发安全：Set 与判定读写经 RWMutex 保护（多次 -race 审计的无锁全局变量缺陷）。
var (
	leadReactHookMu sync.RWMutex
	leadReactHook   func(context.Context, *LeadJudgeContext) ([]string, bool)
)

func getLeadReactHook() func(context.Context, *LeadJudgeContext) ([]string, bool) {
	leadReactHookMu.RLock()
	defer leadReactHookMu.RUnlock()
	return leadReactHook
}

// JudgeWithContext 二次 LLM 汇总判断：多轮 + 历史消息 + 三路证据 + 角色分类。
// 与 Judge 共用 llm.GetGlobalDispatcher() 单一路径，不新建 LLM 客户端。
func (j *dispatcherJudge) JudgeWithContext(ctx context.Context, jctx *LeadJudgeContext) (*LeadJudgement, error) {
	if jctx == nil {
		return nil, errors.New("二次判断上下文为空")
	}
	// D18：装配了 ReAct 取证钩子时先跑工具取证（只读、有步数上限、失败可见），
	// 证据进入系统提示；钩子未装配时行为与既有主链完全一致（向后兼容）。
	if hook := getLeadReactHook(); hook != nil {
		ev, degraded := hook(ctx, jctx)
		jctx.ReactEvidence = ev
		jctx.ReactDegraded = degraded
	}
	dispatcher := llm.GetGlobalDispatcher()
	if dispatcher == nil {
		return nil, fmt.Errorf("llm dispatcher 未初始化")
	}
	var messages []llm.ChatMessage
	if jctx.ContextView != nil {
		messages = leadJudgeMessagesWithEvidence(jctx)
	} else {
		messages = make([]llm.ChatMessage, 0, len(jctx.Messages)+1)
		for _, m := range jctx.Messages {
			role := "user"
			if m.Role == "assistant" || m.Role == "self" {
				role = "assistant"
			}
			messages = append(messages, llm.ChatMessage{Role: role, Content: m.Content})
		}
	}
	req := leadJudgeDispatchRequest(jctx, messages)
	var jd LeadJudgement
	if _, err := dispatcher.DispatchStructured(ctx, req, &jd); err != nil {
		return nil, err
	}
	jd.LeadRole = normalizeLeadRole(jd.LeadRole)
	if strings.TrimSpace(jd.ClueType) == "" {
		jd.ClueType = inferLeadClueType(jd.LeadRole, jd.IntentScore)
	}
	return &jd, nil
}

// buildLeadJudgeSystemPrompt 把多轮上下文、角色分类、三路证据写进系统提示。
func buildLeadJudgeSystemPrompt(jctx *LeadJudgeContext) string {
	var b strings.Builder
	b.WriteString("你是企业私域的「线索发掘」助手。基于提供的多轮客户对话与三路检测证据，判断是否构成值得跟进的销售线索。\n\n")
	if jctx.Rule != nil {
		if strings.TrimSpace(jctx.Rule.SystemDescription) != "" {
			b.WriteString("【发掘规则】" + jctx.Rule.SystemDescription + "\n")
		}
		if len(jctx.Rule.Keywords) > 0 {
			b.WriteString("【关键词】" + strings.Join([]string(jctx.Rule.Keywords), "、") + "\n")
		}
		if len(jctx.Rule.SemanticKeywords) > 0 {
			b.WriteString("【语义关键词】" + strings.Join([]string(jctx.Rule.SemanticKeywords), "、") + "\n")
		}
	}
	if jctx.AgentSnapshot != nil {
		if len(jctx.AgentSnapshot.Tags) > 0 {
			b.WriteString("【期望标签】命中线索后应给客户打的标签：" + strings.Join(jctx.AgentSnapshot.Tags, "、") + "\n")
		}
		if strings.TrimSpace(jctx.AgentSnapshot.Requirement) != "" {
			b.WriteString("【线索要求】运营对「什么是线索」的明确要求：\n" + strings.TrimSpace(jctx.AgentSnapshot.Requirement) + "\n")
		}
	}
	// FR-026：账号级线索发现智能体的人设/系统提示必须真正进入判定模型请求。
	// 没有绑定智能体时不输出该段，保持存量租户行为不变。
	if jctx.AgentSnapshot != nil {
		if strings.TrimSpace(jctx.AgentSnapshot.LeadAgentPersona) != "" {
			b.WriteString("【线索发现智能体人设】" + strings.TrimSpace(jctx.AgentSnapshot.LeadAgentPersona) + "\n")
		}
		if strings.TrimSpace(jctx.AgentSnapshot.LeadAgentPrompt) != "" {
			b.WriteString("【线索发现智能体系统提示】" + strings.TrimSpace(jctx.AgentSnapshot.LeadAgentPrompt) + "\n")
		}
	}
	// P0-d / D8：历史摘要（ConversationContext.Summary）是 compaction 产物，
	// 判定前必须读入提示，让模型在长会话里也能看到被裁剪掉的早期诉求与结论。
	if jctx.Conversation != nil && strings.TrimSpace(jctx.Conversation.Summary) != "" {
		b.WriteString("【会话历史摘要】" + strings.TrimSpace(jctx.Conversation.Summary) + "\n")
		b.WriteString("以上为早期对话压缩摘要；与下方逐条消息冲突时以逐条消息为准。\n")
	}
	// LEAD-04：对方刚写的业务备注/标签/摘要进入真实判定模型请求（不是日志）。
	if block := jctx.SharedBusiness.PromptBlock(); block != "" {
		b.WriteString(block)
	}
	if jctx.Conversation != nil && len(jctx.Conversation.MemberRoles) > 0 {
		roles := make([]string, 0, len(jctx.Conversation.MemberRoles))
		for sender, role := range jctx.Conversation.MemberRoles {
			roles = append(roles, fmt.Sprintf("%s=%s", sender, role))
		}
		b.WriteString("【群成员角色分类】" + strings.Join(roles, "、") + "\n")
	}
	if len(jctx.ReactEvidence) > 0 {
		b.WriteString("【ReAct 取证证据】\n")
		for _, ev := range jctx.ReactEvidence {
			b.WriteString("- " + ev + "\n")
		}
	}
	if jctx.ReactDegraded {
		b.WriteString("【证据不完整】ReAct 取证失败或降级，结论需人工复核。\n")
	}
	if jctx.IsGroup {
		b.WriteString("【会话类型】群聊，群ID=" + jctx.GroupID + "\n")
		if len(jctx.GroupRoleCounts) > 0 {
			roles := make([]string, 0, len(jctx.GroupRoleCounts))
			for role, count := range jctx.GroupRoleCounts {
				roles = append(roles, fmt.Sprintf("%s=%d", role, count))
			}
			b.WriteString("【群成员发言统计】" + strings.Join(roles, "、") + "\n")
			b.WriteString("群聊消息已按 [角色:发送者] 标注，请区分求购方/供货方/资源方/撮合方的发言。\n")
		}
		if jctx.GroupAggregateFailed {
			b.WriteString("【证据不完整】群聊上下文聚合失败，角色标注不可用，不得据此确定成员角色。\n")
		}
	}
	if len(jctx.Hits) > 0 {
		b.WriteString("【三路检测证据】\n")
		for _, h := range jctx.Hits {
			b.WriteString(fmt.Sprintf("- 类型=%s 完整=%t 降级=%t 证据消息=%v 载荷=%v 说明=%s\n",
				h.Type, h.Complete, h.Degraded, []string(h.EvidenceMessageIDs), map[string]any(h.Payload), h.Reason))
		}
		b.WriteString("注意：complete=false 或 degraded=true 的证据表示 LLM 未初始化/超时，结论必须标明证据不完整，不得当成完整证据。\n")
	}
	if jctx.EvidenceScores != nil {
		b.WriteString(jctx.EvidenceScores.PromptBlock())
	}
	b.WriteString("\n请综合全部对话，先列证据再落分，输出严格 JSON：\n")
	b.WriteString("intent_score 锚点（0-100 整数）：0=无线索信号；20=仅寒暄或与业务无关；40=出现需求/供给/资源词但无具体对象；60=有明确品类、数量、预算或时间之一；80=对象与数量/预算清晰且有明确采购或供货意向；100=已确认成交条件或明确下单。分段：20-39 弱信号，40-59 中等，60-79 较强，80-99 强，100 确定。reason 必须先列证据（消息/关键词/子分）再给结论，intent_score 必须与锚点一致。\n")
	b.WriteString("{\n  \"is_lead\": bool,\n  \"intent_score\": 0-100 整数,\n")
	b.WriteString("  \"clue_type\": \"需求线索|供货线索|资源线索|中介线索|待分类\",\n")
	b.WriteString("  \"lead_role\": \"demand|supply|resource|broker|unknown\",\n")
	b.WriteString("  \"matched_keywords\": [命中的关键词],\n  \"matched_tags\": [建议标签],\n")
	b.WriteString("  \"summary\": \"一句话线索摘要\",\n  \"followup_suggestion\": \"跟进建议\",\n")
	b.WriteString("  \"confidence\": 0-1 置信度,\n  \"reason\": \"判定理由\"\n}\n")
	b.WriteString("只输出 JSON，不要额外解释。")
	return b.String()
}

func inferLeadClueType(role string, score int) string {
	switch role {
	case "demand":
		return "需求线索"
	case "supply":
		return "供货线索"
	case "resource":
		return "资源线索"
	case "broker":
		return "中介线索"
	default:
		if score >= 40 {
			return "待分类"
		}
		return ""
	}
}

// EvidenceComplete 判定快照的必需证据是否齐全：三路命中完整、群聚合成功且 ReAct 未降级。
func (c *LeadJudgeContext) EvidenceComplete() bool {
	if c == nil || len(c.Hits) == 0 || c.GroupAggregateFailed || c.ReactDegraded || c.DetectionFailed {
		return false
	}
	// 必需证据 = 至少一路完整命中；LLM/语义等可选路降级不构成挡单。
	// 与判定记录的 EvidenceComplete 口径一致：任一路上报 Complete=false 会在记录里留痕，
	// 但只有「全部证据路都降级」才让副作用闸判定证据不足。
	for _, h := range c.Hits {
		if h.Complete && !h.Degraded {
			return true
		}
	}
	return false
}
