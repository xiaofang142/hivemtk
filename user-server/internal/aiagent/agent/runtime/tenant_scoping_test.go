package agent_runtime

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/pkg/tenant"
)

type staticExecutionPolicy struct {
	allowed bool
	err     error
}

func (p staticExecutionPolicy) ExecutionModeAllowed(context.Context, CustomerMessagePayload) (bool, error) {
	return p.allowed, p.err
}

// TestDenyByDefaultExecutionGate 生产装配的闸必须拒绝一切执行请求（S062-02）。
func TestDenyByDefaultExecutionGate(t *testing.T) {
	gate := NewDenyByDefaultExecutionGate("test: 未配置审批策略")
	for name, req := range map[string]ExecutionRequest{
		"直答":   {},
		"工具调用": {ToolCall: &PlannedToolCall{ToolName: "customer.create"}},
		"转人工":  {Handoff: true},
		"带上下文": {AgentContext: &AgentContext{AgentCode: "cs"}, Plan: &ActionPlan{}},
	} {
		state, err := gate.Authorize(context.Background(), req)
		if err != nil {
			t.Fatalf("%s：不应返回错误：%v", name, err)
		}
		if state != ExecutionDenied {
			t.Fatalf("%s：状态=%q，期望 %q", name, state, ExecutionDenied)
		}
	}
}

// TestExecutionModePermitted_DenyByDefault 执行模式只能由服务端策略开启（S062-02）。
func TestExecutionModePermitted_DenyByDefault(t *testing.T) {
	orch := NewCoreDataFlowOrchestrator(NewInferenceCycle(), nil)
	payload := CustomerMessagePayload{ChannelType: "telegram", CustomerID: "c1"}
	ctx := context.Background()

	if orch.ExecutionModePermitted(ctx, payload) {
		t.Fatal("未装配执行策略时必须拒绝执行模式")
	}

	orch.SetExecutionModePolicy(staticExecutionPolicy{allowed: false})
	if orch.ExecutionModePermitted(ctx, payload) {
		t.Fatal("策略明确拒绝时必须返回 false")
	}

	orch.SetExecutionModePolicy(staticExecutionPolicy{err: errors.New("policy backend down")})
	if orch.ExecutionModePermitted(ctx, payload) {
		t.Fatal("策略评估报错必须按拒绝处理（fail-closed）")
	}

	orch.SetExecutionModePolicy(staticExecutionPolicy{allowed: true})
	if !orch.ExecutionModePermitted(ctx, payload) {
		t.Fatal("策略放行时应返回 true")
	}

	orch.SetExecutionModePolicy(nil)
	if orch.ExecutionModePermitted(ctx, payload) {
		t.Fatal("卸载策略后必须回到默认拒绝")
	}
}

// TestChatHistoryKeyTenantScoped 会话历史键必须带租户（S062-04）。
func TestChatHistoryKeyTenantScoped(t *testing.T) {
	defer tenant.SetMode(tenant.ModeOff)

	tenant.SetMode(tenant.ModeOn)
	ctxA := tenant.WithTenantID(context.Background(), 7)
	keyA, err := chatHistoryKey(ctxA, "telegram:123")
	if err != nil {
		t.Fatalf("已绑定租户不应报错：%v", err)
	}
	ctxB := tenant.WithTenantID(context.Background(), 8)
	keyB, err := chatHistoryKey(ctxB, "telegram:123")
	if err != nil {
		t.Fatalf("已绑定租户不应报错：%v", err)
	}
	if keyA == keyB {
		t.Fatalf("不同租户同一会话 ID 必须落到不同键：%q", keyA)
	}
	if _, err := chatHistoryKey(context.Background(), "telegram:123"); err == nil {
		t.Fatal("多租户模式下无租户绑定的读取必须 fail-closed")
	}

	tenant.SetMode(tenant.ModeOff)
	offKey, err := chatHistoryKey(context.Background(), "telegram:123")
	if err != nil {
		t.Fatalf("单租户模式不应报错：%v", err)
	}
	if want := "chat_history:1:telegram:123"; offKey != want {
		t.Fatalf("单租户键=%q，期望 %q", offKey, want)
	}
}

// TestReplyGuardKeyTenantScoped 回复幂等键必须按租户隔离（S062-05）。
func TestReplyGuardKeyTenantScoped(t *testing.T) {
	defer tenant.SetMode(tenant.ModeOff)

	tenant.SetMode(tenant.ModeOn)
	keyA, ok := replyGuardKeyForTenant(7, "42")
	if !ok {
		t.Fatal("已绑定租户的键不应被拒")
	}
	keyB, ok := replyGuardKeyForTenant(8, "42")
	if !ok {
		t.Fatal("已绑定租户的键不应被拒")
	}
	if keyA == keyB {
		t.Fatalf("不同租户同一 EventID 必须落到不同键：%q", keyA)
	}
	if _, ok := replyGuardKeyForTenant(0, "42"); ok {
		t.Fatal("多租户模式下无租户的 EventID 不可认领")
	}
	// 无租户时 HasRepliedScoped 必须按"已回复"处理，避免发出无幂等保护的回复。
	if !HasRepliedScoped(0, "42") {
		t.Fatal("多租户模式下无租户的 HasRepliedScoped 必须 fail-closed 返回 true")
	}

	tenant.SetMode(tenant.ModeOff)
	offKey, ok := replyGuardKeyForTenant(0, "42")
	if !ok {
		t.Fatal("单租户模式必须允许无租户键")
	}
	if want := replyGuardKeyPrefix + "42"; offKey != want {
		t.Fatalf("单租户键=%q，期望 %q（与既有同步出站路径同形）", offKey, want)
	}
}

// TestSentimentWindowPerSession 情绪窗口必须按会话隔离（S062-03）。
//
// 三元组：会话 A 连续三条下降分 ⇒ A 被判 Medium；同一检测器上的会话 B 只有
// 一条平静分，不得因为 A 的下降趋势被判 Medium（修复前共享一个窗口，B 会被误判）。
func TestSentimentWindowPerSession(t *testing.T) {
	d := NewDefaultCrisisDetector()
	ctx := context.Background()

	detect := func(sessionID string, score float64) CrisisSignal {
		ic := &InferenceContext{
			Payload: CustomerMessagePayload{
				ChannelType: "telegram",
				CustomerID:  "c-" + sessionID,
				SessionID:   sessionID,
				Content:     "嗯",
			},
			Sentiment: SentimentScore{Label: SentimentCalm, Score: score},
			Alignment: AlignmentScore{Empathy: 3},
		}
		return d.Detect(ctx, ic)
	}

	for _, score := range []float64{0.9, 0.6, 0.3} {
		detect("session-a", score)
	}
	if got := detect("session-a", 0.1); got.Level < CrisisMedium || got.Reason != "sentiment_sliding_decline" {
		t.Fatalf("会话 A 连续下降应判 Medium/sentiment_sliding_decline，实际 level=%d reason=%s", got.Level, got.Reason)
	}

	if got := detect("session-b", 0.1); got.Level >= CrisisMedium {
		t.Fatalf("会话 B 不得继承会话 A 的下降趋势：level=%d reason=%s", got.Level, got.Reason)
	}
}

// TestSentimentWindowPerTenant 同一会话 ID 在不同租户下也必须互不影响（S062-03）。
func TestSentimentWindowPerTenant(t *testing.T) {
	d := NewDefaultCrisisDetector()
	detect := func(ctx context.Context, score float64) CrisisSignal {
		ic := &InferenceContext{
			Payload: CustomerMessagePayload{
				ChannelType: "telegram",
				CustomerID:  "same-customer",
				SessionID:   "telegram:1001",
				Content:     "嗯",
			},
			Sentiment: SentimentScore{Label: SentimentCalm, Score: score},
			Alignment: AlignmentScore{Empathy: 3},
		}
		return d.Detect(ctx, ic)
	}
	ctxA := tenant.WithTenantID(context.Background(), 11)
	ctxB := tenant.WithTenantID(context.Background(), 12)

	for _, score := range []float64{0.9, 0.6} {
		detect(ctxA, score)
	}
	// 租户 B 的第一条：租户 A 的历史不得参与判定。
	if got := detect(ctxB, 0.1); got.Level >= CrisisMedium {
		t.Fatalf("租户 B 不得继承租户 A 的下降趋势：level=%d reason=%s", got.Level, got.Reason)
	}
}
