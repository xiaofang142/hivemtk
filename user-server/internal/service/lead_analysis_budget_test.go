package service

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

type leadAnalysisBudgetJudge struct {
	calls     []*LeadJudgeContext
	tasks     []LeadReactTask
	judge     func(int, *LeadJudgeContext) (*LeadJudgement, error)
	fallback  bool
	allPinned bool
}

func (j *leadAnalysisBudgetJudge) Judge(context.Context, *model.LeadMiningConfig, []llm.ChatMessage) (*LeadJudgement, error) {
	j.fallback = true
	return nil, errors.New("rich frozen judgement required")
}

func (j *leadAnalysisBudgetJudge) JudgeWithContext(ctx context.Context, in *LeadJudgeContext) (*LeadJudgement, error) {
	task, ok := leadReactTaskFromContext(ctx)
	j.allPinned = j.allPinned && ok && validLeadReactTaskContext(ctx, task) && task.CanonicalAccountID == 91 && task.ChannelID == 3 && task.ContextView == in.ContextView && reflect.DeepEqual(task.Scope, in.Scope)
	j.calls = append(j.calls, in)
	j.tasks = append(j.tasks, task)
	if j.judge != nil {
		return j.judge(len(j.calls), in)
	}
	return &LeadJudgement{IntentScore: 10, Reason: "完整覆盖，未发现采购"}, nil
}

func leadAnalysisBudgetFixture(t *testing.T, count int) (*Service, *leadAnalysisBudgetJudge, context.Context, *LeadJudgeContext, *model.MessageHub) {
	t.Helper()
	ctx, identity, policy, snapshot := leadAnalysisContextFixture(count, true)
	scope := &leadHistoryScope{MessageHubHistoryScope: repository.MessageHubHistoryScope{GroupCode: "qq", AccountIDs: []string{"41"}, IsGroup: true}, tenantID: 7, accountID: 91, channelID: 3, sourceRef: "41"}
	ctx = context.WithValue(ctx, leadHistoryScopeKey{}, scope)
	jctx, current, err := buildLeadAnalysisContext(ctx, "cycle-budget", identity, policy, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	judge := &leadAnalysisBudgetJudge{allPinned: true}
	svc := &Service{judge: judge, hitsProvider: func(_ context.Context, in DetectionInput) ([]model.LeadMiningHit, error) {
		ids := make(model.JSONStrings, 0, len(in.Messages))
		for _, msg := range in.Messages {
			ids = append(ids, msg.MessageID)
		}
		return []model.LeadMiningHit{{Type: "llm", Complete: true, EvidenceMessageIDs: ids}}, nil
	}}
	return svc, judge, ctx, jctx, current
}

func TestLeadAnalysisBudget_EveryReceiptBackgroundAndInterveningMessage(t *testing.T) {
	svc, judge, ctx, jctx, current := leadAnalysisBudgetFixture(t, 137)
	want := make(map[string]string, len(jctx.Messages))
	for _, msg := range jctx.Messages {
		want[msg.MessageID] = msg.Content
	}
	seen := make(map[string]string)
	detections := 0
	svc.hitsProvider = func(_ context.Context, in DetectionInput) ([]model.LeadMiningHit, error) {
		detections++
		modelMessages := BuildLeadDetectionMessages(in)
		if len(modelMessages) != len(in.Messages) {
			t.Fatal("检测不得过滤任何冻结消息")
		}
		ids := model.JSONStrings{}
		for i, msg := range in.Messages {
			if !strings.HasSuffix(modelMessages[i].Content, msg.Content) {
				t.Fatalf("检测模型不得改写结构化原文，消息=%s", msg.MessageID)
			}
			seen[msg.MessageID] = msg.Content
			ids = append(ids, msg.MessageID)
		}
		return []model.LeadMiningHit{{Type: "llm", Complete: true, EvidenceMessageIDs: ids}}, nil
	}
	budget := LeadAnalysisBudget{MaxInputBytes: 18000, ReserveBytes: 2000, MaxMessages: 9, MaxChunks: 32}
	result, err := svc.judgeLeadAnalysisContext(ctx, &model.LeadMiningConfig{}, jctx, current, budget)
	if err != nil {
		t.Fatal(err)
	}
	if result == nil || !reflect.DeepEqual(want, seen) || detections < 2 || !judge.allPinned || judge.fallback {
		t.Fatalf("必须覆盖全部137条消息并固定ReAct账号，覆盖=%d，检测=%d，固定=%t", len(seen), detections, judge.allPinned)
	}
	if len(judge.calls) <= detections || !jctx.EvidenceComplete() {
		t.Fatal("多分块必须经过模型汇总判定，全部证据成功后才能完成")
	}
	for _, call := range judge.calls {
		if leadAnalysisInputBytes(call)+budget.ReserveBytes > budget.MaxInputBytes {
			t.Fatalf("每个模型输入必须满足显式预算，实际=%d", leadAnalysisInputBytes(call))
		}
	}
	if len(jctx.Messages) != 137 || len(jctx.Evidence.Messages) != 137 || len(jctx.ContextView.Provenance.Omitted) != 0 {
		t.Fatal("分块后原始证据、消息与覆盖快照必须完整保留")
	}
}

func TestLeadAnalysisBudget_AnyFailureReturnsNoConsumableJudgement(t *testing.T) {
	cases := []struct {
		name string
		edit func(*Service, *leadAnalysisBudgetJudge)
	}{
		{"detection-error", func(s *Service, _ *leadAnalysisBudgetJudge) {
			s.hitsProvider = func(context.Context, DetectionInput) ([]model.LeadMiningHit, error) {
				return nil, errors.New("storage failure")
			}
		}},
		{"optional-route-degraded", func(s *Service, _ *leadAnalysisBudgetJudge) {
			s.hitsProvider = func(context.Context, DetectionInput) ([]model.LeadMiningHit, error) {
				return []model.LeadMiningHit{{Type: "keyword", Complete: true}, {Type: "llm", Degraded: true}}, nil
			}
		}},
		{"incomplete-route", func(s *Service, _ *leadAnalysisBudgetJudge) {
			s.hitsProvider = func(context.Context, DetectionInput) ([]model.LeadMiningHit, error) {
				return []model.LeadMiningHit{{Type: "llm"}}, nil
			}
		}},
		{"forged-evidence", func(s *Service, _ *leadAnalysisBudgetJudge) {
			s.hitsProvider = func(context.Context, DetectionInput) ([]model.LeadMiningHit, error) {
				return []model.LeadMiningHit{{Type: "llm", Complete: true, EvidenceMessageIDs: model.JSONStrings{"hub:99999"}}}, nil
			}
		}},
		{"model-error", func(_ *Service, j *leadAnalysisBudgetJudge) {
			j.judge = func(int, *LeadJudgeContext) (*LeadJudgement, error) { return nil, errors.New("model failed") }
		}},
		{"model-degraded", func(_ *Service, j *leadAnalysisBudgetJudge) {
			j.judge = func(int, *LeadJudgeContext) (*LeadJudgement, error) {
				return &LeadJudgement{Degraded: true, Reason: "fallback"}, nil
			}
		}},
		{"model-invalid", func(_ *Service, j *leadAnalysisBudgetJudge) {
			j.judge = func(int, *LeadJudgeContext) (*LeadJudgement, error) {
				return &LeadJudgement{IntentScore: 101, Reason: "invalid"}, nil
			}
		}},
		{"react-context-degraded", func(_ *Service, j *leadAnalysisBudgetJudge) {
			j.judge = func(_ int, in *LeadJudgeContext) (*LeadJudgement, error) {
				in.ReactDegraded = true
				return &LeadJudgement{Reason: "unavailable"}, nil
			}
		}},
		{"react-outcome-degraded", func(_ *Service, j *leadAnalysisBudgetJudge) {
			j.judge = func(int, *LeadJudgeContext) (*LeadJudgement, error) {
				return &LeadJudgement{Reason: "unavailable", ReactOutcome: &LeadReactOutcome{Degraded: true}}, nil
			}
		}},
		{"later-chunk-error", func(_ *Service, j *leadAnalysisBudgetJudge) {
			j.judge = func(n int, _ *LeadJudgeContext) (*LeadJudgement, error) {
				if n == 2 {
					return nil, errors.New("second chunk failed")
				}
				return &LeadJudgement{Reason: "complete"}, nil
			}
		}},
		{"merge-model-error", func(_ *Service, j *leadAnalysisBudgetJudge) {
			j.judge = func(_ int, in *LeadJudgeContext) (*LeadJudgement, error) {
				if in.Conversation != nil && in.Conversation.Summary != "" {
					return nil, errors.New("merge failed")
				}
				return &LeadJudgement{Reason: "complete"}, nil
			}
		}},
		{"later-detection-error", func(s *Service, _ *leadAnalysisBudgetJudge) {
			detect := s.hitsProvider
			calls := 0
			s.hitsProvider = func(ctx context.Context, in DetectionInput) ([]model.LeadMiningHit, error) {
				calls++
				if calls == 2 {
					return nil, errors.New("later detection failed")
				}
				return detect(ctx, in)
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, judge, ctx, jctx, current := leadAnalysisBudgetFixture(t, 31)
			tc.edit(svc, judge)
			result, err := svc.judgeLeadAnalysisContext(ctx, &model.LeadMiningConfig{}, jctx, current, LeadAnalysisBudget{MaxInputBytes: 18000, ReserveBytes: 2000, MaxMessages: 7})
			if err == nil || result != nil {
				t.Fatalf("任一分块、检测或模型降级必须阻止消费，result=%+v，err=%v", result, err)
			}
			if len(jctx.Hits) != 0 {
				t.Fatal("失败时不得发布部分成功的周期证据")
			}
		})
	}
}

func TestLeadAnalysisBudget_UnicodeOversizedMessageHasExplicitCompleteFragments(t *testing.T) {
	svc, _, ctx, jctx, current := leadAnalysisBudgetFixture(t, 8)
	var payload leadAnalysisMessagePayload
	if err := json.Unmarshal([]byte(jctx.Messages[0].Content), &payload); err != nil {
		t.Fatal(err)
	}
	payload.Text = strings.Repeat("中文🙂\n这是完整消息", 5000)
	encoded, _ := json.Marshal(payload)
	jctx.Messages[0].Content = string(encoded)
	jctx.ContextView.Recent[0].Content = string(encoded)
	jctx.Evidence.Messages[0].Content = payload.Text
	fragments := strings.Builder{}
	svc.hitsProvider = func(_ context.Context, in DetectionInput) ([]model.LeadMiningHit, error) {
		for _, msg := range in.Messages {
			if msg.MessageID == "hub:1" {
				var piece leadAnalysisMessagePayload
				if err := json.Unmarshal([]byte(msg.Content), &piece); err != nil {
					t.Fatal(err)
				}
				fragments.WriteString(piece.Text)
			}
		}
		return []model.LeadMiningHit{{Type: "llm", Complete: true}}, nil
	}
	if _, err := svc.judgeLeadAnalysisContext(ctx, &model.LeadMiningConfig{}, jctx, current, LeadAnalysisBudget{MaxInputBytes: 18000, ReserveBytes: 2000, MaxMessages: 8, MaxChunks: 128, MaxTotalTokens: 1 << 30}); err != nil {
		t.Fatal(err)
	}
	if fragments.String() != payload.Text {
		t.Fatalf("超预算消息必须按Unicode边界完整覆盖，期望字节=%d，实际=%d", len(payload.Text), fragments.Len())
	}
}

func TestLeadAnalysisBudget_ContextCancellationAndPinnedScopeAreRequired(t *testing.T) {
	svc, judge, ctx, jctx, current := leadAnalysisBudgetFixture(t, 8)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	for name, in := range map[string]context.Context{"canceled": canceled, "missing-scope": tenant.WithTenantID(context.Background(), 7), "other-tenant": tenant.WithTenantID(ctx, 8)} {
		if result, err := svc.judgeLeadAnalysisContext(in, &model.LeadMiningConfig{}, jctx, current, LeadAnalysisBudget{}); err == nil || result != nil {
			t.Fatalf("缺失授权或取消上下文不得调用模型，场景=%s", name)
		}
	}
	if len(judge.calls) != 0 {
		t.Fatalf("越权和取消时模型调用必须为零，实际=%d", len(judge.calls))
	}
}

func TestLeadAnalysisBudget_RejectsTamperedContextBeforeModel(t *testing.T) {
	cases := []struct {
		name string
		edit func(*LeadJudgeContext)
	}{
		{"canonical-scope", func(j *LeadJudgeContext) { j.ContextView.Scope.ChannelAccountID = 92 }},
		{"platform-scope", func(j *LeadJudgeContext) { j.ContextView.Scope.GroupCode = "wecom" }},
		{"conversation-scope", func(j *LeadJudgeContext) { j.ContextView.Scope.GroupID = "other" }},
		{"group-conversation-root", func(j *LeadJudgeContext) { j.ContextView.Scope.ConversationID = "other" }},
		{"peer-scope", func(j *LeadJudgeContext) { j.ContextView.Scope.StablePeerID = "other" }},
		{"snapshot-id", func(j *LeadJudgeContext) { j.ContextView.SnapshotID = "other-cycle" }},
		{"coverage-omission", func(j *LeadJudgeContext) { j.ContextView.Provenance.Omitted = []string{"hub:1"} }},
		{"coverage-manifest", func(j *LeadJudgeContext) { j.ContextView.Provenance.Included = []string{"hub:1"} }},
		{"message-content", func(j *LeadJudgeContext) { j.Messages[0].Content = "forged" }},
		{"message-sender", func(j *LeadJudgeContext) { j.Messages[0].SenderID = "other-member" }},
		{"sender-header-and-view", func(j *LeadJudgeContext) {
			j.Messages[0].SenderID, j.ContextView.Recent[0].SenderID = "other-member", "other-member"
		}},
		{"view-source-metadata", func(j *LeadJudgeContext) { j.ContextView.Recent[0].SourceMetadata["account_id"] = "other-account" }},
		{"payload-time", func(j *LeadJudgeContext) {
			var payload leadAnalysisMessagePayload
			_ = json.Unmarshal([]byte(j.Messages[0].Content), &payload)
			payload.SentAt = "2099-01-01T00:00:00Z"
			encoded, _ := json.Marshal(payload)
			j.Messages[0].Content, j.ContextView.Recent[0].Content = string(encoded), string(encoded)
		}},
		{"view-visibility", func(j *LeadJudgeContext) { j.ContextView.Recent[0].Visibility = "unknown" }},
		{"view-direction", func(j *LeadJudgeContext) { j.ContextView.Recent[0].Direction = "outbound" }},
		{"evidence-namespace", func(j *LeadJudgeContext) { j.Evidence.Messages[0].Extra["account_namespace"] = AccountNamespaceChannel }},
		{"evidence-coverage", func(j *LeadJudgeContext) { j.Evidence.Messages = j.Evidence.Messages[1:] }},
		{"session-binding", func(j *LeadJudgeContext) { j.ContextView.LLMConversation.ScopeHash = "forged" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, judge, ctx, jctx, current := leadAnalysisBudgetFixture(t, 8)
			tc.edit(jctx)
			if result, err := svc.judgeLeadAnalysisContext(ctx, &model.LeadMiningConfig{}, jctx, current, LeadAnalysisBudget{}); err == nil || result != nil {
				t.Fatal("消息、可见性或scope被改写时必须拒绝")
			}
			if len(judge.calls) != 0 {
				t.Fatal("快照冲突不得调用任何模型")
			}
		})
	}
}

func TestLeadAnalysisBudget_MergeModelCanFindCrossChunkDemand(t *testing.T) {
	svc, judge, ctx, jctx, current := leadAnalysisBudgetFixture(t, 31)
	judge.judge = func(_ int, in *LeadJudgeContext) (*LeadJudgement, error) {
		if in.Conversation != nil && strings.Contains(in.Conversation.Summary, "derived_analysis") {
			return &LeadJudgement{IsLead: true, IntentScore: 95, LeadRole: "demand", Reason: "跨分块合并采购对象与数量", Summary: "跨分块采购"}, nil
		}
		return &LeadJudgement{IntentScore: 5, Reason: "当前分块单独不足以构成线索", Summary: "局部采购要素"}, nil
	}
	result, err := svc.judgeLeadAnalysisContext(ctx, &model.LeadMiningConfig{}, jctx, current, LeadAnalysisBudget{MaxInputBytes: 18000, ReserveBytes: 2000, MaxMessages: 7})
	if err != nil {
		t.Fatal(err)
	}
	if !result.IsLead || result.IntentScore != 95 || result.Summary != "跨分块采购" {
		t.Fatal("最终判定必须来自跨分块模型汇总，不得只选局部最大值或按规则合并")
	}
}

func TestLeadAnalysisBudget_MergeCarriesBothTailsAndFloorsScore(t *testing.T) {
	svc, judge, ctx, jctx, current := leadAnalysisBudgetFixture(t, 17)
	leafSeen := 0
	mergeSeen := 0
	judge.judge = func(_ int, in *LeadJudgeContext) (*LeadJudgement, error) {
		if in.Conversation == nil {
			leafSeen++
			score := 10
			if leafSeen == 1 {
				score = 80
			}
			return &LeadJudgement{IntentScore: score, Reason: "叶分块判定"}, nil
		}
		mergeSeen++
		if len(in.Messages) != 2 {
			t.Fatalf("归并必须携带两个子节点的末条原文，实际=%d", len(in.Messages))
		}
		var children []leadAnalysisNode
		if err := json.Unmarshal([]byte(in.Conversation.Summary), &children); err != nil || len(children) != 2 {
			t.Fatalf("归并摘要必须保留两个子节点证据链: %v", err)
		}
		for _, child := range children {
			if child.LastMessageID == "" || child.Judgement == nil || child.Digest == "" {
				t.Fatal("归并摘要不得丢失子节点末条消息、判定或摘要")
			}
		}
		return &LeadJudgement{IntentScore: 5, Reason: "归并低估"}, nil
	}
	result, err := svc.judgeLeadAnalysisContext(ctx, &model.LeadMiningConfig{}, jctx, current, LeadAnalysisBudget{MaxInputBytes: 18000, ReserveBytes: 2000, MaxMessages: 5})
	if err != nil {
		t.Fatal(err)
	}
	if mergeSeen == 0 || result.IntentScore < 80 {
		t.Fatalf("根判定不得低于子节点最高分，实际=%d，归并次数=%d", result.IntentScore, mergeSeen)
	}
}

func TestLeadAnalysisBudget_EvidenceScoresReachPromptAndRootJudgement(t *testing.T) {
	svc, judge, ctx, jctx, current := leadAnalysisBudgetFixture(t, 17)
	svc.hitsProvider = func(_ context.Context, in DetectionInput) ([]model.LeadMiningHit, error) {
		ids := make(model.JSONStrings, 0, len(in.Messages))
		for _, message := range in.Messages {
			ids = append(ids, message.MessageID)
		}
		return []model.LeadMiningHit{
			{Type: "keyword", Complete: true, Payload: model.JSONPayload{"match_count": 1}, EvidenceMessageIDs: ids},
			{Type: "llm", Complete: true, Payload: model.JSONPayload{"score": 66}, EvidenceMessageIDs: ids},
		}, nil
	}
	judge.judge = func(_ int, in *LeadJudgeContext) (*LeadJudgement, error) {
		if in.EvidenceScores == nil {
			t.Fatal("判定上下文必须携带子分")
		}
		if prompt := buildLeadJudgeSystemPrompt(in); !strings.Contains(prompt, "【证据子分】") {
			t.Fatal("子分必须进入判定提示")
		}
		return &LeadJudgement{IntentScore: in.EvidenceScores.Intent, Reason: "按子分判定"}, nil
	}
	result, err := svc.judgeLeadAnalysisContext(ctx, &model.LeadMiningConfig{}, jctx, current,
		LeadAnalysisBudget{MaxInputBytes: 18000, ReserveBytes: 2000, MaxMessages: 5})
	if err != nil {
		t.Fatal(err)
	}
	if result.EvidenceScores == nil || result.EvidenceScores.Intent != 66 {
		t.Fatalf("根判定必须记录子分: %+v", result.EvidenceScores)
	}
}

func TestLeadAnalysisBudget_UnrepresentableBudgetOrModelOutputFailsClosed(t *testing.T) {
	for _, tc := range []string{"negative-budget", "reserved-overflow", "tiny-budget", "oversized-metadata", "oversized-model-result"} {
		t.Run(tc, func(t *testing.T) {
			svc, judge, ctx, jctx, current := leadAnalysisBudgetFixture(t, 31)
			budget := LeadAnalysisBudget{MaxInputBytes: 18000, ReserveBytes: 2000, MaxMessages: 7}
			switch tc {
			case "negative-budget":
				budget.MaxInputBytes = -1
			case "reserved-overflow":
				budget.ReserveBytes = budget.MaxInputBytes
			case "tiny-budget":
				budget.MaxInputBytes, budget.ReserveBytes = 200, 20
			case "oversized-metadata":
				jctx.Rule.SystemDescription = strings.Repeat("不可裁剪的冻结规则", 10000)
			case "oversized-model-result":
				judge.judge = func(int, *LeadJudgeContext) (*LeadJudgement, error) {
					return &LeadJudgement{Reason: strings.Repeat("模型长输出", 10000)}, nil
				}
			}
			if result, err := svc.judgeLeadAnalysisContext(ctx, &model.LeadMiningConfig{}, jctx, current, budget); err == nil || result != nil || len(jctx.Hits) != 0 {
				t.Fatal("无法在显式预算内保留完整输入或汇总时必须报错，不能截断或发布成功")
			}
		})
	}
}

func TestLeadAnalysisBudget_SourceAndMergeCallsHaveDistinctIdempotency(t *testing.T) {
	svc, judge, ctx, jctx, current := leadAnalysisBudgetFixture(t, 31)
	if _, err := svc.judgeLeadAnalysisContext(ctx, &model.LeadMiningConfig{}, jctx, current, LeadAnalysisBudget{MaxInputBytes: 18000, ReserveBytes: 2000, MaxMessages: 7}); err != nil {
		t.Fatal(err)
	}
	keys := make(map[string]bool)
	for _, in := range judge.calls {
		request := leadJudgeDispatchRequest(in, leadJudgeMessagesWithEvidence(in))
		if request.RequestIdempotencyKey == "" || keys[request.RequestIdempotencyKey] || request.LLMSessionRef != jctx.Scope.BusLLMSessionID {
			t.Fatal("各原文分块和汇总必须固定canonical会话，使用不同幂等键")
		}
		keys[request.RequestIdempotencyKey] = true
	}
}

func TestLeadAnalysisBudget_ChangedChunkCoverageChangesIdempotency(t *testing.T) {
	keys := []string{}
	for _, maxMessages := range []int{7, 3} {
		svc, judge, ctx, jctx, current := leadAnalysisBudgetFixture(t, 31)
		if _, err := svc.judgeLeadAnalysisContext(ctx, &model.LeadMiningConfig{}, jctx, current, LeadAnalysisBudget{MaxInputBytes: 18000, ReserveBytes: 2000, MaxMessages: maxMessages, MaxChunks: 32}); err != nil {
			t.Fatal(err)
		}
		request := leadJudgeDispatchRequest(judge.calls[0], leadJudgeMessagesWithEvidence(judge.calls[0]))
		keys = append(keys, request.RequestIdempotencyKey)
	}
	if keys[0] == keys[1] {
		t.Fatal("同一冻结周期的分块边界变化时，不得复用不同覆盖内容的模型幂等键")
	}
}

type leadAnalysisBudgetPlainJudge struct {
	history [][]llm.ChatMessage
	pinned  bool
}

func (j *leadAnalysisBudgetPlainJudge) Judge(ctx context.Context, _ *model.LeadMiningConfig, history []llm.ChatMessage) (*LeadJudgement, error) {
	task, ok := leadReactTaskFromContext(ctx)
	j.pinned = j.pinned && ok && validLeadReactTaskContext(ctx, task) && task.CanonicalAccountID == 91 && task.ContextView != nil
	j.history = append(j.history, history)
	if len(history) > 0 && strings.Contains(history[0].Content, "derived_analysis") {
		return &LeadJudgement{IsLead: true, IntentScore: 90, Reason: "普通Judge汇总完整分块"}, nil
	}
	return &LeadJudgement{IntentScore: 5, Reason: "普通Judge完整原文分块"}, nil
}

func TestLeadAnalysisBudget_PlainJudgeReceivesAllSourcesAndModelSummaries(t *testing.T) {
	svc, _, ctx, jctx, current := leadAnalysisBudgetFixture(t, 31)
	plain := &leadAnalysisBudgetPlainJudge{pinned: true}
	svc.judge = plain
	result, err := svc.judgeLeadAnalysisContext(ctx, &model.LeadMiningConfig{}, jctx, current, LeadAnalysisBudget{MaxInputBytes: 18000, ReserveBytes: 2000, MaxMessages: 7})
	if err != nil {
		t.Fatal(err)
	}
	seen := make(map[string]bool)
	for _, history := range plain.history {
		for _, message := range history[1:] {
			for _, source := range jctx.Messages {
				if strings.HasSuffix(message.Content, source.Content) {
					seen[source.MessageID] = true
				}
			}
		}
	}
	if !plain.pinned || len(seen) != 31 || !result.IsLead || result.IntentScore != 90 {
		t.Fatalf("普通Judge必须保留同样的ReAct授权、全部原文及模型汇总，覆盖=%d，固定=%t", len(seen), plain.pinned)
	}
}

func TestLeadAnalysisBudget_PlainJudgeRunsPinnedReactBeforeJudgement(t *testing.T) {
	for _, outcome := range []string{"complete", "degraded", "oversized-evidence"} {
		t.Run(outcome, func(t *testing.T) {
			svc, _, ctx, jctx, current := leadAnalysisBudgetFixture(t, 31)
			plain := &leadAnalysisBudgetPlainJudge{pinned: true}
			svc.judge = plain
			hookCalls := 0
			previous := getLeadReactHook()
			leadReactHookMu.Lock()
			leadReactHook = func(ctx context.Context, in *LeadJudgeContext) ([]string, bool) {
				hookCalls++
				task, ok := leadReactTaskFromContext(ctx)
				if !ok || !validLeadReactTaskContext(ctx, task) || task.ContextView != in.ContextView || len(task.Messages) != len(in.Messages) {
					t.Fatal("普通Judge的ReAct必须绑定同一个完整分块")
				}
				if outcome == "oversized-evidence" {
					return []string{strings.Repeat("工具证据", 10000)}, false
				}
				return []string{"同账号只读取证"}, outcome == "degraded"
			}
			leadReactHookMu.Unlock()
			t.Cleanup(func() {
				leadReactHookMu.Lock()
				leadReactHook = previous
				leadReactHookMu.Unlock()
			})
			result, err := svc.judgeLeadAnalysisContext(ctx, &model.LeadMiningConfig{}, jctx, current, LeadAnalysisBudget{MaxInputBytes: 18000, ReserveBytes: 2000, MaxMessages: 7})
			if outcome != "complete" {
				if err == nil || result != nil || len(jctx.Hits) != 0 || len(plain.history) != 0 {
					t.Fatal("ReAct降级或完整证据超预算时普通Judge必须停止且禁止消费")
				}
				return
			}
			if err != nil || result == nil || hookCalls == 0 || hookCalls != len(plain.history) {
				t.Fatalf("普通Judge必须先完成每个原文分块和合并的ReAct，hook=%d，judge=%d，err=%v", hookCalls, len(plain.history), err)
			}
			for _, history := range plain.history {
				if !strings.Contains(history[0].Content, "同账号只读取证") {
					t.Fatal("完整ReAct证据必须进入普通Judge的真实提示")
				}
			}
		})
	}
}

func TestLeadAnalysisBudget_HierarchyCarriesEveryLeafExactlyOnce(t *testing.T) {
	svc, judge, ctx, jctx, current := leadAnalysisBudgetFixture(t, 137)
	if _, err := svc.judgeLeadAnalysisContext(ctx, &model.LeadMiningConfig{}, jctx, current, LeadAnalysisBudget{MaxInputBytes: 18000, ReserveBytes: 2000, MaxMessages: 9, MaxChunks: 32}); err != nil {
		t.Fatal(err)
	}
	coverage := make(map[string]map[string]bool)
	referenced := make(map[string]int)
	for _, call := range judge.calls {
		leaves := make(map[string]bool)
		if call.Conversation == nil {
			for _, message := range call.Messages {
				leaves[message.MessageID] = true
			}
		} else {
			var children []leadAnalysisNode
			if err := json.Unmarshal([]byte(call.Conversation.Summary), &children); err != nil {
				t.Fatal(err)
			}
			if len(children) != 2 {
				t.Fatal("每次汇总必须明确覆盖两个完整子树")
			}
			for _, child := range children {
				ids, exists := coverage[child.ID]
				if !exists || len(ids) != child.CoverageCount || child.Judgement == nil || child.Digest == "" {
					t.Fatal("汇总不得遗漏完整子节点的来源、覆盖数量与模型判断")
				}
				referenced[child.ID]++
				for id := range ids {
					if leaves[id] {
						t.Fatal("同一来源叶节点不得在合并树中重复计算")
					}
					leaves[id] = true
				}
			}
		}
		coverage[call.JudgementID] = leaves
	}
	rootID := judge.calls[len(judge.calls)-1].JudgementID
	if len(coverage[rootID]) != len(jctx.Messages) {
		t.Fatal("最终根判定必须覆盖全部137条消息而非尾部子树")
	}
	for id := range coverage {
		if id != rootID && referenced[id] != 1 {
			t.Fatal("每个非根节点必须且只能进入一次后续模型汇总")
		}
	}
	t.Logf("all %d source messages reached the root across %d model calls", len(coverage[rootID]), len(judge.calls))
}

func TestLeadAnalysisBudget_ProductionRichJudgeGetsPinnedReactAndAllPayloads(t *testing.T) {
	svc, _, ctx, jctx, current := leadAnalysisBudgetFixture(t, 31)
	responses := make([]string, 100)
	for i := range responses {
		responses[i] = `{"is_lead":false,"intent_score":10,"reason":"完整冻结上下文","confidence":0.8}`
	}
	dispatcher, capture := newLeadReactTestDispatcher(t, true, responses...)
	svc.judge = &leadReactDispatcherJudge{dispatcher: dispatcher}
	previous := getLeadReactHook()
	t.Cleanup(func() {
		leadReactHookMu.Lock()
		leadReactHook = previous
		leadReactHookMu.Unlock()
	})
	hookCalls := 0
	SetLeadReactHook(LeadReactResolver{
		Customer360:     func(context.Context, LeadReactTask, string) (string, error) { return "", nil },
		HistoricalLeads: func(context.Context, LeadReactTask, string) (string, error) { return "", nil },
	}, func(ctx context.Context, request llm.DispatchRequest) (*llm.DispatchResult, error) {
		hookCalls++
		task, ok := leadReactTaskFromContext(ctx)
		if !ok || !validLeadReactTaskContext(ctx, task) || task.CanonicalAccountID != 91 || task.ContextView == nil || request.LLMSessionRef != jctx.Scope.BusLLMSessionID {
			t.Fatal("生产rich Judge的ReAct请求必须固定canonical账号与会话")
		}
		for _, message := range task.Messages {
			if !strings.Contains(request.SystemPrompt, message.Content) {
				t.Fatal("真实ReAct请求不得截断分块原文")
			}
		}
		return &llm.DispatchResult{Content: "Final Answer: 已完成只读取证"}, nil
	})
	result, err := svc.judgeLeadAnalysisContext(ctx, &model.LeadMiningConfig{}, jctx, current, LeadAnalysisBudget{MaxInputBytes: 18000, ReserveBytes: 2000, MaxMessages: 7})
	if err != nil {
		t.Fatal(err)
	}
	capture.mu.Lock()
	requests := append([]map[string]any(nil), capture.requests...)
	capture.mu.Unlock()
	seen := make(map[string]bool)
	for _, request := range requests {
		messages, _ := request["messages"].([]any)
		for _, raw := range messages {
			message, _ := raw.(map[string]any)
			content, _ := message["content"].(string)
			for _, source := range jctx.Messages {
				if content == source.Content {
					seen[source.MessageID] = true
				}
			}
		}
	}
	if result == nil || len(seen) != len(jctx.Messages) || hookCalls != len(requests) || hookCalls < 2 {
		t.Fatalf("生产rich Judge真实请求必须覆盖每条消息及逐块ReAct，覆盖=%d，hook=%d，judge=%d", len(seen), hookCalls, len(requests))
	}
}

func TestLeadAnalysisBudget_MissingIntentScoreFailsClosed(t *testing.T) {
	svc, _, ctx, jctx, current := leadAnalysisBudgetFixture(t, 6)
	dispatcher, _ := newLeadReactTestDispatcher(t, true, `{"is_lead":true,"reason":"模型漏掉分数字段"}`)
	svc.judge = &leadReactDispatcherJudge{dispatcher: dispatcher}
	result, err := svc.judgeLeadAnalysisContext(ctx, &model.LeadMiningConfig{}, jctx, current, LeadAnalysisBudget{MaxInputBytes: 18000, ReserveBytes: 2000})
	if err == nil || result != nil {
		t.Fatalf("缺少 intent_score 必须按失败收口而不是 0 分，result=%+v err=%v", result, err)
	}
}

func TestLeadAnalysisBudget_PlainJudgeConfigurationMustFitWithoutTruncation(t *testing.T) {
	svc, _, ctx, jctx, current := leadAnalysisBudgetFixture(t, 8)
	plain := &leadAnalysisBudgetPlainJudge{pinned: true}
	svc.judge = plain
	config := &model.LeadMiningConfig{Requirement: strings.Repeat("冻结的完整配置", 10000)}
	if result, err := svc.judgeLeadAnalysisContext(ctx, config, jctx, current, LeadAnalysisBudget{MaxInputBytes: 18000, ReserveBytes: 2000}); err == nil || result != nil || len(plain.history) != 0 {
		t.Fatal("普通Judge的固定配置也必须进入显式预算，不能交给下游裁剪")
	}
}

func TestLeadAnalysisBudget_ChunkCapStopsBeforeLeaseExhaustion(t *testing.T) {
	svc, judge, ctx, jctx, current := leadAnalysisBudgetFixture(t, 31)
	_, err := svc.judgeLeadAnalysisContext(ctx, &model.LeadMiningConfig{}, jctx, current,
		LeadAnalysisBudget{MaxInputBytes: 18000, ReserveBytes: 2000, MaxMessages: 3, MaxChunks: 4})
	if !errors.Is(err, errLeadAnalysisBudgetExhausted) {
		t.Fatalf("超过单周期块数上限必须按预算耗尽收口，实际=%v", err)
	}
	if len(judge.calls) != 4 || len(jctx.Hits) != 0 {
		t.Fatalf("块数上限必须精确阻断后续模型调用且不发布部分证据，calls=%d hits=%d", len(judge.calls), len(jctx.Hits))
	}
}

func TestLeadAnalysisBudget_TotalTokenCapStopsBeforeLeaseExhaustion(t *testing.T) {
	svc, judge, ctx, jctx, current := leadAnalysisBudgetFixture(t, 31)
	_, err := svc.judgeLeadAnalysisContext(ctx, &model.LeadMiningConfig{}, jctx, current,
		LeadAnalysisBudget{MaxInputBytes: 18000, ReserveBytes: 2000, MaxMessages: 3, MaxChunks: 32, MaxTotalTokens: 1})
	if !errors.Is(err, errLeadAnalysisBudgetExhausted) {
		t.Fatalf("超过单周期 token 预算必须按预算耗尽收口，实际=%v", err)
	}
	if len(judge.calls) != 0 || len(jctx.Hits) != 0 {
		t.Fatalf("token 预算不足时不得调用模型，calls=%d", len(judge.calls))
	}
}

func TestLeadAnalysisBudget_CancellationAfterChunkStopsFurtherCalls(t *testing.T) {
	svc, judge, ctx, jctx, current := leadAnalysisBudgetFixture(t, 31)
	runCtx, cancel := context.WithCancel(ctx)
	calls := 0
	judge.judge = func(_ int, _ *LeadJudgeContext) (*LeadJudgement, error) {
		calls++
		cancel()
		return &LeadJudgement{IntentScore: 10, Reason: "已取消"}, nil
	}
	if _, err := svc.judgeLeadAnalysisContext(runCtx, &model.LeadMiningConfig{}, jctx, current,
		LeadAnalysisBudget{MaxInputBytes: 18000, ReserveBytes: 2000, MaxMessages: 3, MaxChunks: 32}); err == nil {
		t.Fatal("取消后必须停止")
	}
	if calls != 1 {
		t.Fatalf("取消后不得继续下一块，实际调用=%d", calls)
	}
}

// 上游限流/5xx 是"这次没问到"，不是"这条消息的证据不可用"。
// 前者必须上抛可重试错误让周期延迟重来；折成判定失败会把消息判死，
// 且周期立刻重入，线上表现就是每 10 秒一次的全表恢复扫描空转。
func TestLeadAnalysisBudget_UpstreamRetryableIsNotJudgedDead(t *testing.T) {
	svc, judge, ctx, jctx, current := leadAnalysisBudgetFixture(t, 6)
	svc.hitsProvider = func(_ context.Context, in DetectionInput) ([]model.LeadMiningHit, error) {
		ids := make(model.JSONStrings, 0, len(in.Messages))
		for _, msg := range in.Messages {
			ids = append(ids, msg.MessageID)
		}
		return []model.LeadMiningHit{{
			Type: "llm", Complete: false, Degraded: false,
			Payload:            model.JSONPayload{"retryable": true},
			EvidenceMessageIDs: ids,
			Reason:             "LLM 上游暂时不可用",
		}}, nil
	}
	_, err := svc.judgeLeadAnalysisContext(ctx, &model.LeadMiningConfig{}, jctx, current, LeadAnalysisBudget{MaxInputBytes: 18000, ReserveBytes: 2000})
	if !errors.Is(err, errLeadAnalysisUpstreamRetryable) {
		t.Fatalf("上游可重试错误必须原样上抛，实际=%v", err)
	}
	if len(judge.calls) != 0 {
		t.Fatal("上游不可用时不得继续调用二次判定模型")
	}
}
