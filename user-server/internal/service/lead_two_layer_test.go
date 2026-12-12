package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

func TestLeadTwoLayerRubricDeterministic(t *testing.T) {
	rubric := DefaultLeadScoreRubric()
	cases := []struct {
		name       string
		verdict    LeadVerdict
		wantScore  int
		wantIntent string
		wantRole   string
	}{
		{"inquiry-high-with-evidence", LeadVerdict{IsLead: true, IntentType: "询价", Urgency: "high", EvidenceMsgIDs: []string{"hub:1"}}, 90, leadIntentTypeInquiry, "demand"},
		{"inquiry-high-without-evidence", LeadVerdict{IsLead: true, IntentType: "询价", Urgency: "high"}, 55, leadIntentTypeInquiry, "demand"},
		{"appointment-medium", LeadVerdict{IsLead: true, IntentType: "预约", Urgency: "medium", EvidenceMsgIDs: []string{"hub:1"}}, 80, leadIntentTypeAppointment, "demand"},
		{"contact-low", LeadVerdict{IsLead: true, IntentType: "要联系方式", Urgency: "low", EvidenceMsgIDs: []string{"hub:1"}}, 85, leadIntentTypeContact, "demand"},
		{"deal-high", LeadVerdict{IsLead: true, IntentType: "成交", Urgency: "high", EvidenceMsgIDs: []string{"hub:1"}}, 100, leadIntentTypeDeal, "demand"},
		{"supply-high", LeadVerdict{IsLead: true, IntentType: "供货", Urgency: "high", EvidenceMsgIDs: []string{"hub:1"}}, 75, leadIntentTypeSupply, "supply"},
		{"cooperate-medium", LeadVerdict{IsLead: true, IntentType: "合作", Urgency: "medium", EvidenceMsgIDs: []string{"hub:1"}}, 65, leadIntentTypeCooperate, "resource"},
		{"consult-none", LeadVerdict{IsLead: true, IntentType: "咨询", Urgency: "none", EvidenceMsgIDs: []string{"hub:1"}}, 55, leadIntentTypeConsult, "resource"},
		{"irrelevant-non-lead", LeadVerdict{IsLead: false, IntentType: "无关", Urgency: "high"}, 10, leadIntentTypeIrrelevant, "unknown"},
		{"deal-non-lead-capped", LeadVerdict{IsLead: false, IntentType: "成交", Urgency: "high"}, 39, leadIntentTypeDeal, "demand"},
		{"synonym-intent-and-urgency", LeadVerdict{IsLead: true, IntentType: "报价", Urgency: "紧急", EvidenceMsgIDs: []string{"hub:1"}}, 90, leadIntentTypeInquiry, "demand"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			normalized := normalizeLeadVerdict(tc.verdict, map[string]bool{"hub:1": true})
			first := rubric.Score(normalized)
			for i := 0; i < 5; i++ {
				if got := rubric.Score(normalized); got.Value != first.Value || got.RubricVersion != first.RubricVersion {
					t.Fatalf("同一 verdict 必须得到确定分数，first=%+v got=%+v", first, got)
				}
			}
			if first.Value != tc.wantScore || first.RubricVersion != leadTwoLayerRubricVersion {
				t.Fatalf("分数=%d 版本=%s，want %d/%s", first.Value, first.RubricVersion, tc.wantScore, leadTwoLayerRubricVersion)
			}
			judgement := LeadJudgementFromVerdict(normalized, first, LeadRecallResult{})
			if judgement.IntentType != tc.wantIntent || judgement.LeadRole != tc.wantRole {
				t.Fatalf("intent=%s role=%s，want %s/%s", judgement.IntentType, judgement.LeadRole, tc.wantIntent, tc.wantRole)
			}
			if judgement.ScoreRubricVersion != first.RubricVersion || strings.TrimSpace(judgement.Reason) == "" {
				t.Fatalf("判定必须带 rubric 版本与理由: %+v", judgement)
			}
		})
	}
}

func TestLeadTwoLayerRubricBoundaries(t *testing.T) {
	rubric := DefaultLeadScoreRubric()
	cases := []struct {
		name      string
		verdict   LeadVerdict
		wantScore int
	}{
		{"other-none-with-evidence", LeadVerdict{IsLead: true, IntentType: "其他", Urgency: "none", EvidenceMsgIDs: []string{"hub:1"}}, 45},
		{"other-high-with-evidence", LeadVerdict{IsLead: true, IntentType: "其他", Urgency: "high", EvidenceMsgIDs: []string{"hub:1"}}, 55},
		{"other-high-without-evidence", LeadVerdict{IsLead: true, IntentType: "其他", Urgency: "high"}, 55},
		{"consult-high-without-evidence", LeadVerdict{IsLead: true, IntentType: "咨询", Urgency: "high"}, 55},
		{"inquiry-high-without-evidence", LeadVerdict{IsLead: true, IntentType: "询价", Urgency: "high"}, 55},
		{"purchase-none-without-evidence", LeadVerdict{IsLead: true, IntentType: "采购", Urgency: "none"}, 55},
		{"contact-low-without-evidence", LeadVerdict{IsLead: true, IntentType: "要联系方式", Urgency: "low"}, 55},
		{"irrelevant-high-without-evidence", LeadVerdict{IsLead: true, IntentType: "无关", Urgency: "high"}, 20},
		{"non-lead-inquiry", LeadVerdict{IsLead: false, IntentType: "询价", Urgency: "high"}, 39},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			normalized := normalizeLeadVerdict(tc.verdict, map[string]bool{"hub:1": true})
			if got := rubric.Score(normalized); got.Value != tc.wantScore {
				t.Fatalf("分数=%d，want %d（cap 不得低于本身更低的基础分，也不得把 is_lead 压到 50 以下）", got.Value, tc.wantScore)
			}
		})
	}
}

func TestLeadTwoLayerMissingEvidenceStaysCandidate(t *testing.T) {
	verdict := normalizeLeadVerdict(LeadVerdict{IsLead: true, IntentType: "询价", Urgency: "high"}, nil)
	score := DefaultLeadScoreRubric().Score(verdict)
	if score.Value != 55 {
		t.Fatalf("无证据 is_lead 必须封顶在阈值之上，实际=%d", score.Value)
	}
	judgement := LeadJudgementFromVerdict(verdict, score, LeadRecallResult{})
	if !containsString(judgement.MissingInfo, leadMissingInfoEvidence) {
		t.Fatalf("无证据必须在 missing_info 留痕: %+v", judgement.MissingInfo)
	}
	if status := classifyLeadStatus(judgement, &model.LeadMiningConfig{MinIntentScore: 50}); status != "candidate" {
		t.Fatalf("无证据 is_lead 只能进候选待审，实际=%s", status)
	}
}

func TestLeadTwoLayerRubricVersionTravelsWithRubric(t *testing.T) {
	if got := DefaultLeadScoreRubric().Version; got != "lead-rubric-v2" {
		t.Fatalf("新判定必须写当前 rubric 版本，实际=%s", got)
	}
	legacy := DefaultLeadScoreRubric()
	legacy.Version = "lead-rubric-v1"
	verdict := normalizeLeadVerdict(LeadVerdict{IsLead: true, IntentType: "询价", Urgency: "low", EvidenceMsgIDs: []string{"hub:1"}}, map[string]bool{"hub:1": true})
	score := legacy.Score(verdict)
	if score.RubricVersion != "lead-rubric-v1" {
		t.Fatalf("历史判定保留旧版本号，不得被新常量覆盖: %s", score.RubricVersion)
	}
	if judgement := LeadJudgementFromVerdict(verdict, score, LeadRecallResult{}); judgement.ScoreRubricVersion != "lead-rubric-v1" {
		t.Fatalf("判定记录必须沿用打分时的版本号: %s", judgement.ScoreRubricVersion)
	}
}

func TestLeadRecallUsesKeywordOrSemantic(t *testing.T) {
	cases := []struct {
		name         string
		rule         *model.LeadMiningRule
		content      string
		wantMatched  bool
		wantKeyword  bool
		wantSemantic bool
	}{
		{"keyword-only", &model.LeadMiningRule{Keywords: model.JSONStrings{"采购"}}, "我想采购一批原料", true, true, false},
		{"semantic-only", &model.LeadMiningRule{SemanticKeywords: model.JSONStrings{"价格"}}, "这个多少钱", true, false, true},
		{"both", &model.LeadMiningRule{Keywords: model.JSONStrings{"采购"}, SemanticKeywords: model.JSONStrings{"价格"}}, "采购价格咨询", true, true, true},
		{"neither", &model.LeadMiningRule{Keywords: model.JSONStrings{"采购"}, SemanticKeywords: model.JSONStrings{"价格"}}, "今天天气不错", false, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			recall := RecallLeadMessages(tc.rule, []DetectionMessage{{MessageID: "hub:1", Content: tc.content, Role: "user"}})
			if recall.Matched != tc.wantMatched || recall.KeywordMatched != tc.wantKeyword || recall.SemanticMatched != tc.wantSemantic {
				t.Fatalf("matched=%t keyword=%t semantic=%t，want %t/%t/%t", recall.Matched, recall.KeywordMatched, recall.SemanticMatched, tc.wantMatched, tc.wantKeyword, tc.wantSemantic)
			}
			for _, hit := range recall.Hits {
				if !hit.Complete || hit.Degraded {
					t.Fatalf("本地召回必须在命中与未命中时都给出完整证据: %+v", hit)
				}
			}
			if tc.wantMatched && len(recall.Evidence) == 0 {
				t.Fatal("命中必须带证据")
			}
		})
	}
}

func TestLeadRecallSemanticUsesFrozenRule(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 7)
	identity := repository.LeadAnalysisIdentity{CanonicalAccountID: 91, Platform: "qq", Namespace: AccountNamespacePlatform, AccountID: "41", ConversationID: "conversation", Module: "lead"}
	policy := leadCyclePolicy{Config: &model.LeadMiningConfig{}, Rule: &model.LeadMiningRule{Enabled: true, SemanticKeywords: model.JSONStrings{"需求"}}}
	snapshot := model.LeadAnalysisSnapshot{FrozenAt: time.Unix(1700001000, 0)}
	row := windowTestRow(1, "inbound", "member-1", time.Unix(1700000001, 0))
	row.Content = "想买一批火锅底料，怎么卖"
	snapshot.Messages = append(snapshot.Messages, row)
	snapshot.CycleMessageIDs = append(snapshot.CycleMessageIDs, "1")
	jctx, _, err := buildLeadAnalysisContext(ctx, "cycle-semantic", identity, policy, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	recall := RecallLeadMessages(jctx.Rule, jctx.Messages)
	if !recall.SemanticMatched || recall.KeywordMatched {
		t.Fatalf("语义关键词必须从冻结规则进入 L1 召回: %+v", recall)
	}
	if len(recall.Evidence) == 0 {
		t.Fatal("语义命中必须留证据")
	}
}

func TestLeadSnapshotWindowLimitsSpan(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 7)
	identity := repository.LeadAnalysisIdentity{CanonicalAccountID: 91, Platform: "qq", Namespace: AccountNamespacePlatform, AccountID: "41", ConversationID: "conversation", Module: "lead"}
	policy := leadCyclePolicy{WindowRounds: 3, Config: &model.LeadMiningConfig{}, Rule: &model.LeadMiningRule{Enabled: true}}
	snapshot := model.LeadAnalysisSnapshot{FrozenAt: time.Unix(1700001000, 0)}
	for i := 1; i <= 20; i++ {
		row := windowTestRow(uint(i), "inbound", "member-1", time.Unix(1700000000+int64(i), 0))
		snapshot.Messages = append(snapshot.Messages, row)
		snapshot.CycleMessageIDs = append(snapshot.CycleMessageIDs, strconv.Itoa(i))
	}
	for i := 21; i <= 267; i++ {
		direction := "inbound"
		if i%2 == 0 {
			direction = "outbound"
		}
		snapshot.Messages = append(snapshot.Messages, windowTestRow(uint(i), direction, fmt.Sprintf("member-%d", i%4), time.Unix(1700000000+int64(i), 0)))
	}
	jctx, _, err := buildLeadAnalysisContext(ctx, "cycle-window", identity, policy, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Messages) != 267 {
		t.Fatalf("fixture 必须覆盖跨度放大场景，实际=%d", len(snapshot.Messages))
	}
	if jctx.ConversationRounds != 3 || jctx.WindowRounds != 3 {
		t.Fatalf("窗口必须限定 3 回，实际 window=%d conversation=%d", jctx.WindowRounds, jctx.ConversationRounds)
	}
	if len(jctx.Messages) > 30 {
		t.Fatalf("20 条收据不得拉出整段跨度，实际保留=%d", len(jctx.Messages))
	}
	for _, row := range snapshot.Messages[20:] {
		id := fmt.Sprintf("hub:%d", row.ID)
		for _, message := range jctx.Messages {
			if message.MessageID != id {
				continue
			}
			var payload leadAnalysisMessagePayload
			if err := json.Unmarshal([]byte(message.Content), &payload); err == nil && payload.Round > 3 {
				t.Fatalf("窗口外消息不得进入打包: %s round=%d", id, payload.Round)
			}
		}
	}
	if len(jctx.Evidence.Messages) != len(jctx.Messages) {
		t.Fatal("证据快照必须与打包消息一致")
	}
}

func windowTestRow(id uint, direction, sender string, at time.Time) model.MessageHub {
	return model.MessageHub{ID: id, TenantID: 7, Platform: "qq", AccountID: "41", MsgID: fmt.Sprintf("source-%d", id),
		ConversationID: "conversation", SenderID: sender, SenderName: "成员", Content: fmt.Sprintf("消息-%d", id), Direction: direction,
		MsgType: "text", Visibility: "public", SentAt: at, CreatedAt: at,
		Extra: model.JSONMap{"account_namespace": AccountNamespacePlatform, "analysis_account_id": "91"}}
}

type leadTwoLayerVerdictJudge struct {
	verdict func(call int, in *LeadJudgeContext) (*LeadVerdict, error)
	calls   []*LeadJudgeContext
}

func (j *leadTwoLayerVerdictJudge) Judge(context.Context, *model.LeadMiningConfig, []llm.ChatMessage) (*LeadJudgement, error) {
	return nil, errors.New("legacy judge must not run in two-layer pipeline")
}

func (j *leadTwoLayerVerdictJudge) JudgeVerdict(_ context.Context, in *LeadJudgeContext, _ LeadRecallResult) (*LeadVerdict, error) {
	j.calls = append(j.calls, in)
	if j.verdict != nil {
		return j.verdict(len(j.calls), in)
	}
	return &LeadVerdict{IsLead: true, IntentType: "询价", Urgency: "low", Summary: "询价", EvidenceMsgIDs: []string{in.Messages[0].MessageID}}, nil
}

func TestLeadTwoLayerPipelineRetryableFailureIsNotJudgedDead(t *testing.T) {
	svc, _, ctx, jctx, current := leadAnalysisBudgetFixture(t, 9)
	judge := &leadTwoLayerVerdictJudge{verdict: func(int, *LeadJudgeContext) (*LeadVerdict, error) {
		return nil, context.DeadlineExceeded
	}}
	svc.twoLayer = true
	svc.judge = judge
	result, err := svc.judgeLeadAnalysisContextTwoLayer(ctx, &model.LeadMiningConfig{}, jctx, current, LeadAnalysisBudget{MaxInputBytes: 18000, ReserveBytes: 2000, MaxMessages: 20})
	if result != nil || !errors.Is(err, errLeadAnalysisUpstreamRetryable) {
		t.Fatalf("上游超时必须交还周期退避重试而不是判死，result=%+v err=%v", result, err)
	}
}

func TestLeadTwoLayerPipelineNonRetryableFailureFallsBackToCandidate(t *testing.T) {
	svc, _, ctx, jctx, current := leadAnalysisBudgetFixture(t, 9)
	judge := &leadTwoLayerVerdictJudge{verdict: func(int, *LeadJudgeContext) (*LeadVerdict, error) {
		return nil, errors.New("invalid structured output")
	}}
	svc.twoLayer = true
	svc.judge = judge
	result, err := svc.judgeLeadAnalysisContextTwoLayer(ctx, &model.LeadMiningConfig{}, jctx, current, LeadAnalysisBudget{MaxInputBytes: 18000, ReserveBytes: 2000, MaxMessages: 20})
	if err != nil {
		t.Fatal(err)
	}
	if result == nil || !result.IsLead || !result.RecallFallback || result.IntentScore != leadCandidateFallbackScore ||
		classifyLeadStatus(result, &model.LeadMiningConfig{MinIntentScore: 50}) != "candidate" {
		t.Fatalf("不可重试失败必须落 candidate 而不是非线索: %+v", result)
	}
}

func TestLeadTwoLayerPipelineDeterministicMergeWithoutExtraLLM(t *testing.T) {
	svc, _, ctx, jctx, current := leadAnalysisBudgetFixture(t, 31)
	judge := &leadTwoLayerVerdictJudge{verdict: func(call int, in *LeadJudgeContext) (*LeadVerdict, error) {
		intent, urgency := "询价", "low"
		if call == 2 {
			intent, urgency = "成交", "high"
		}
		return &LeadVerdict{IsLead: true, IntentType: intent, Urgency: urgency, Summary: "分块" + strconv.Itoa(call),
			EvidenceMsgIDs: []string{in.Messages[0].MessageID}}, nil
	}}
	svc.twoLayer = true
	svc.judge = judge
	svc.summaryGenerator = nil
	result, err := svc.judgeLeadAnalysisContextTwoLayer(ctx, &model.LeadMiningConfig{}, jctx, current, LeadAnalysisBudget{MaxInputBytes: 18000, ReserveBytes: 2000, MaxMessages: 5, MaxChunks: 32})
	if err != nil {
		t.Fatal(err)
	}
	if len(judge.calls) < 2 {
		t.Fatalf("fixture 必须产生多个分块，实际=%d", len(judge.calls))
	}
	if result == nil || !result.IsLead || result.IntentScore != 100 {
		t.Fatalf("根判定必须取子节点最强证据，实际=%+v", result)
	}
	if len(result.EvidenceMsgIDs) != len(judge.calls) {
		t.Fatalf("归并必须并集全部子节点证据，want=%d got=%d", len(judge.calls), len(result.EvidenceMsgIDs))
	}
	if !strings.Contains(result.Reason, "确定性归并") {
		t.Fatalf("归并必须走确定性聚合，reason=%s", result.Reason)
	}
}

func TestLeadRecallFallbackSignalCoverage(t *testing.T) {
	rule := &model.LeadMiningRule{Keywords: model.JSONStrings{"不存在的词"}}
	cases := []struct {
		name    string
		role    string
		content string
		want    bool
	}{
		{"疑问句", "user", "这个东西多少钱？", true},
		{"价格数字加货币词", "user", "火锅底料 3000 元起批", true},
		{"纯数字货币", "user", "这个 200块", true},
		{"手机号", "user", "联系我 13700000001", true},
		{"邮箱", "user", "发我邮箱 a.b@example.com", true},
		{"座机", "user", "电话 010-12345678", true},
		{"报名动词", "user", "我想报名下期课程", true},
		{"预约动词", "user", "想约个时间面谈", true},
		{"找货源", "user", "帮我找货源", true},
		{"加微信", "user", "加我微信聊", true},
		{"无信号", "user", "今天天气不错", false},
		{"闲聊带数字", "user", "第 3 个问题", false},
		{"助手消息不触发", "assistant", "预算 3000 元，微信联系", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := LeadRecallFallbackEligible(rule, []DetectionMessage{{MessageID: "hub:1", Role: tc.role, Content: tc.content}})
			if got != tc.want {
				t.Fatalf("content=%q 触发=%t，want %t", tc.content, got, tc.want)
			}
		})
	}
	if !LeadRecallFallbackEligible(&model.LeadMiningRule{}, []DetectionMessage{{MessageID: "hub:1", Role: "user", Content: "随便"}}) {
		t.Fatal("规则未配置任何关键词时必须兜底")
	}
}

func TestLeadRecallFallbackRespectsCycleBudget(t *testing.T) {
	setup := func(t *testing.T) (context.Context, *LeadJudgeContext, *model.MessageHub, *leadTwoLayerVerdictJudge) {
		t.Helper()
		ctx, identity, policy, snapshot := leadAnalysisContextFixture(31, true)
		policy.Rule = &model.LeadMiningRule{Enabled: true, Keywords: model.JSONStrings{"不存在的词"}}
		for i := range snapshot.Messages {
			if snapshot.Messages[i].Direction == "inbound" {
				snapshot.Messages[i].Content = "我想找货源，预算 3000 元"
			}
		}
		scope := &leadHistoryScope{MessageHubHistoryScope: repository.MessageHubHistoryScope{Platform: "qq", AccountIDs: []string{"41"}, IsGroup: true}, tenantID: 7, accountID: 91, channelID: 3, sourceRef: "41"}
		ctx = context.WithValue(ctx, leadHistoryScopeKey{}, scope)
		jctx, current, err := buildLeadAnalysisContext(ctx, "cycle-fallback", identity, policy, snapshot)
		if err != nil {
			t.Fatal(err)
		}
		return ctx, jctx, current, &leadTwoLayerVerdictJudge{}
	}
	t.Run("块数上限", func(t *testing.T) {
		ctx, jctx, current, judge := setup(t)
		svc := &Service{judge: judge, twoLayer: true}
		budget := LeadAnalysisBudget{MaxInputBytes: 18000, ReserveBytes: 2000, MaxMessages: 5, MaxChunks: 2}
		if _, err := svc.judgeLeadAnalysisContextTwoLayer(ctx, &model.LeadMiningConfig{}, jctx, current, budget); !errors.Is(err, errLeadAnalysisBudgetExhausted) {
			t.Fatalf("兜底仍须受单周期块数上限约束，实际=%v", err)
		}
		if len(judge.calls) != budget.MaxChunks {
			t.Fatalf("兜底不得超出块数上限调用模型，calls=%d limit=%d", len(judge.calls), budget.MaxChunks)
		}
		for _, call := range judge.calls {
			if leadAnalysisInputBytes(call)+budget.ReserveBytes > budget.MaxInputBytes {
				t.Fatalf("兜底分块也必须满足输入预算，实际=%d", leadAnalysisInputBytes(call))
			}
		}
	})
	t.Run("token 上限", func(t *testing.T) {
		ctx, jctx, current, judge := setup(t)
		svc := &Service{judge: judge, twoLayer: true}
		if _, err := svc.judgeLeadAnalysisContextTwoLayer(ctx, &model.LeadMiningConfig{}, jctx, current,
			LeadAnalysisBudget{MaxInputBytes: 18000, ReserveBytes: 2000, MaxMessages: 5, MaxChunks: 32, MaxTotalTokens: 1}); !errors.Is(err, errLeadAnalysisBudgetExhausted) {
			t.Fatalf("兜底仍须受单周期 token 上限约束，实际=%v", err)
		}
		if len(judge.calls) != 0 {
			t.Fatalf("token 预算不足时兜底也不得调用模型，calls=%d", len(judge.calls))
		}
	})
}

func TestLeadTwoLayerRecallFallbackLeadBecomesNew(t *testing.T) {
	rule := &model.LeadMiningRule{Keywords: model.JSONStrings{"不存在的词"}}
	messages := []DetectionMessage{{MessageID: "hub:1", Role: "user", Content: "这个东西多少钱？"}}
	if !LeadRecallFallbackEligible(rule, messages) {
		t.Fatal("疑问句必须在 L1 未命中时触发兜底")
	}
	if LeadRecallFallbackEligible(&model.LeadMiningRule{Keywords: model.JSONStrings{"采购"}}, []DetectionMessage{{MessageID: "hub:1", Role: "user", Content: "随便聊聊"}}) {
		t.Fatal("有配置关键词且无疑问信号时不应无条件兜底")
	}
	judgement := &LeadJudgement{IsLead: true, IntentScore: 95, RecallFallback: true}
	if status := classifyLeadStatus(judgement, &model.LeadMiningConfig{MinIntentScore: 50}); status != "new" {
		t.Fatalf("兜底召回只是补召回，判定为线索且证据完整就必须进 new 并通知，实际=%s", status)
	}

	degraded := &LeadJudgement{IsLead: true, IntentScore: 95, RecallFallback: true, Degraded: true}
	if status := classifyLeadStatus(degraded, &model.LeadMiningConfig{MinIntentScore: 50}); status != "candidate" {
		t.Fatalf("LLM 降级判定证据不完整，仍须待审，实际=%s", status)
	}

	lowScore := &LeadJudgement{IsLead: true, IntentScore: 30, RecallFallback: true}
	if status := classifyLeadStatus(lowScore, &model.LeadMiningConfig{MinIntentScore: 50}); status != "candidate" {
		t.Fatalf("分数未达阈值仍须待审，实际=%s", status)
	}
}

type leadTwoLayerSummaryGenerator struct {
	calls int
}

func (g *leadTwoLayerSummaryGenerator) Summarize(context.Context, *LeadJudgeContext, *LeadJudgement) (*LeadClueSummary, error) {
	g.calls++
	return &LeadClueSummary{Summary: "L3 摘要", Keywords: []string{"火锅底料"}}, nil
}

func TestLeadTwoLayerL3SummaryDoesNotChangeVerdict(t *testing.T) {
	svc, _, ctx, jctx, current := leadAnalysisBudgetFixture(t, 9)
	judge := &leadTwoLayerVerdictJudge{}
	summary := &leadTwoLayerSummaryGenerator{}
	svc.twoLayer = true
	svc.judge = judge
	svc.summaryGenerator = summary
	result, err := svc.judgeLeadAnalysisContextTwoLayer(ctx, &model.LeadMiningConfig{}, jctx, current, LeadAnalysisBudget{MaxInputBytes: 18000, ReserveBytes: 2000, MaxMessages: 20})
	if err != nil {
		t.Fatal(err)
	}
	if summary.calls != 1 || result.Summary != "L3 摘要" || result.IntentScore != 80 || result.IntentType != leadIntentTypeInquiry {
		t.Fatalf("L3 只更新摘要/关键词，不得改判定: calls=%d result=%+v", summary.calls, result)
	}
}
