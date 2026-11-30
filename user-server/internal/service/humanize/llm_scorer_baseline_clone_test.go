package humanize

// T-P1-0239 / F-S109-03 回归：
// LLMScorerImpl 是进程级单例，销冠基线只属于单次请求。WithBaseline 必须返回
// 副本而不是改写共享实例，Evaluate 也必须走副本，否则并发请求会互相覆盖基线、
// 串 persona / 租户。本文件用纯内存 fake 钉住副本语义与 service 装配口径。

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
)

const baselineCloneEvalResponse = `{"scores":[{"dimension":"naturalness","score":0.9},{"dimension":"conciseness","score":0.9},{"dimension":"empathy","score":0.9},{"dimension":"professionalism","score":0.9},{"dimension":"persuasiveness","score":0.9}],"total_score":0.9}`

// baselineCaptureDispatcher 记录每次请求的完整 prompt，不依赖任何外部 LLM。
type baselineCaptureDispatcher struct {
	mu      sync.Mutex
	prompts []string
}

func (d *baselineCaptureDispatcher) ChatSend(_ context.Context, prompt string) (string, string, error) {
	d.mu.Lock()
	d.prompts = append(d.prompts, prompt)
	d.mu.Unlock()
	return baselineCloneEvalResponse, "baseline-clone-stub", nil
}

func (d *baselineCaptureDispatcher) snapshot() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.prompts...)
}

// personaBaselineRepo 按 persona 返回不同基线，用于验证 service 没有串基线。
type personaBaselineRepo struct {
	byPersona map[string]*model.ChampionBaseline
}

func (r *personaBaselineRepo) FindByPersonaIndustryIntent(_ context.Context, persona, _, _ string) (*model.ChampionBaseline, error) {
	return r.byPersona[persona], nil
}

func (r *personaBaselineRepo) ListEnabled(context.Context) ([]model.ChampionBaseline, error) {
	return nil, nil
}

var (
	_ LLMDispatcher              = (*baselineCaptureDispatcher)(nil)
	_ ChampionBaselineRepository = (*personaBaselineRepo)(nil)
)

// TestWithBaselineDoesNotMutateOriginal 副本注入不得改写共享实例，也不得污染兄弟副本。
func TestWithBaselineDoesNotMutateOriginal(t *testing.T) {
	scorer := NewLLMScorer(newHumanizeStubLLMDispatcher(nil))
	if scorer.baseline != nil {
		t.Fatalf("前置条件不成立：原 baseline = %+v, 期望 nil", scorer.baseline)
	}

	b1 := &model.ChampionBaseline{Persona: "persona-a", TenantID: 1, Naturalness: 0.111}
	clone := scorer.WithBaseline(b1)
	if clone == scorer {
		t.Fatal("WithBaseline 必须返回新实例，不得返回原实例")
	}
	if scorer.baseline != nil {
		t.Errorf("原实例 baseline 被改写: %+v", scorer.baseline)
	}
	if clone.baseline != b1 {
		t.Errorf("副本 baseline=%+v want=%+v", clone.baseline, b1)
	}

	b2 := &model.ChampionBaseline{Persona: "persona-b", TenantID: 2, Naturalness: 0.999}
	clone2 := scorer.WithBaseline(b2)
	if clone2 == clone || clone2 == scorer {
		t.Error("两次注入必须得到两个互不相同的新实例")
	}
	if clone.baseline != b1 {
		t.Errorf("第二次注入污染了第一个副本: %+v", clone.baseline)
	}
	if clone2.baseline != b2 {
		t.Errorf("第二个副本 baseline=%+v want=%+v", clone2.baseline, b2)
	}
	if scorer.baseline != nil {
		t.Errorf("原实例 baseline 被改写: %+v", scorer.baseline)
	}

	// 原实例已有非 nil 基线时同样要保留原值。
	original := &model.ChampionBaseline{Persona: "original", TenantID: 9}
	withOriginal := NewLLMScorer(nil)
	withOriginal.baseline = original
	copyWithOriginal := withOriginal.WithBaseline(b1)
	if withOriginal.baseline != original {
		t.Errorf("原实例基线被覆盖: %+v", withOriginal.baseline)
	}
	if copyWithOriginal.baseline != b1 {
		t.Errorf("副本未携带新基线: %+v", copyWithOriginal.baseline)
	}

	var nilScorer *LLMScorerImpl
	if got := nilScorer.WithBaseline(b1); got != nil {
		t.Errorf("nil receiver 应返回 nil, got %+v", got)
	}
}

// TestWithBaselineChainKeepsOptions 副本随带原有配置，链式调用继续生效且不回写原实例。
func TestWithBaselineChainKeepsOptions(t *testing.T) {
	dispatcher := newHumanizeStubLLMDispatcher(nil)
	scorer := NewLLMScorer(dispatcher)
	if scorer.selfConsistencyN != 3 || scorer.temperature != 0.3 {
		t.Fatalf("前置条件不成立：N=%d T=%v", scorer.selfConsistencyN, scorer.temperature)
	}

	opts := scorer.WithSelfConsistencyN(5).WithTemperature(0.7)
	baseline := &model.ChampionBaseline{Persona: "美妆顾问", Naturalness: 0.88}
	clone := opts.WithBaseline(baseline)
	if clone == scorer || clone == opts {
		t.Fatal("WithBaseline 必须返回新实例")
	}
	if clone.baseline != baseline {
		t.Errorf("副本 baseline=%+v want=%+v", clone.baseline, baseline)
	}
	if clone.selfConsistencyN != 5 {
		t.Errorf("副本 selfConsistencyN=%d want 5", clone.selfConsistencyN)
	}
	if clone.temperature != 0.7 {
		t.Errorf("副本 temperature=%v want 0.7", clone.temperature)
	}
	if clone.dispatcher != dispatcher {
		t.Error("副本应继承 dispatcher")
	}
	// WithSelfConsistencyN / WithTemperature 仍是构造期的 mutating builder，
	// 会改写 opts / scorer 本身；本用例只要求 WithBaseline 不把基线写回共享实例。
	if opts.baseline != nil {
		t.Errorf("链式中间实例被污染: %+v", opts.baseline)
	}
	if scorer.baseline != nil {
		t.Errorf("原实例被写入基线: %+v", scorer.baseline)
	}

	// 反序链式：先注入基线再改配置，后续配置也只改副本，原实例保持构造期值。
	fresh := NewLLMScorer(dispatcher)
	clone2 := fresh.WithBaseline(baseline).WithSelfConsistencyN(7).WithTemperature(0.9)
	if clone2.baseline != baseline || clone2.selfConsistencyN != 7 || clone2.temperature != 0.9 {
		t.Errorf("反序链式配置不正确: baseline=%+v N=%d T=%v", clone2.baseline, clone2.selfConsistencyN, clone2.temperature)
	}
	if fresh.baseline != nil || fresh.selfConsistencyN != 3 || fresh.temperature != 0.3 {
		t.Errorf("反序链式污染了原实例: baseline=%+v N=%d T=%v", fresh.baseline, fresh.selfConsistencyN, fresh.temperature)
	}
}

// TestWithBaselineConcurrentDoesNotCrossPersonas 两个 persona 同时注入后评估，
// 屏障保证两次注入都完成之后才开始评估：旧实现会让两边看到同一份共享基线。
func TestWithBaselineConcurrentDoesNotCrossPersonas(t *testing.T) {
	dispatcher := &baselineCaptureDispatcher{}
	shared := NewLLMScorer(dispatcher)

	cases := []struct {
		name     string
		persona  string
		marker   string
		baseline *model.ChampionBaseline
		wantNat  string
		wantPer  string
		otherNat string
	}{
		{
			name: "persona-a", persona: "销冠A", marker: "MARKER-PERSONA-A",
			baseline: &model.ChampionBaseline{Persona: "销冠A", TenantID: 1, Naturalness: 0.111, Persuasiveness: 0.112},
			wantNat:  "naturalness=0.111", wantPer: "persuasiveness=0.112", otherNat: "naturalness=0.999",
		},
		{
			name: "persona-b", persona: "销冠B", marker: "MARKER-PERSONA-B",
			baseline: &model.ChampionBaseline{Persona: "销冠B", TenantID: 2, Naturalness: 0.999, Persuasiveness: 0.998},
			wantNat:  "naturalness=0.999", wantPer: "persuasiveness=0.998", otherNat: "naturalness=0.111",
		},
	}

	ready := make(chan struct{}, len(cases))
	start := make(chan struct{})
	errCh := make(chan error, len(cases))
	var wg sync.WaitGroup
	for _, tc := range cases {
		tc := tc
		wg.Add(1)
		go func() {
			defer wg.Done()
			scorer := shared.WithBaseline(tc.baseline).WithSelfConsistencyN(1)
			ready <- struct{}{}
			<-start
			input := &dto.HumanizeEvalInput{
				AIReply:         "测试回复",
				CustomerMessage: tc.marker,
				Persona:         tc.persona,
			}
			if _, err := scorer.Evaluate(context.Background(), input); err != nil {
				errCh <- fmt.Errorf("%s: Evaluate: %w", tc.name, err)
			}
		}()
	}
	for range cases {
		<-ready
	}
	close(start)
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Error(err)
	}

	if shared.baseline != nil {
		t.Errorf("共享单例 baseline 被改写: %+v", shared.baseline)
	}
	if shared.selfConsistencyN != 3 {
		t.Errorf("共享单例 selfConsistencyN=%d want 3", shared.selfConsistencyN)
	}

	prompts := dispatcher.snapshot()
	if len(prompts) != len(cases) {
		t.Fatalf("prompt 数=%d want %d", len(prompts), len(cases))
	}
	for _, prompt := range prompts {
		var tc struct {
			wantNat, wantPer, otherNat string
		}
		switch {
		case strings.Contains(prompt, "MARKER-PERSONA-A"):
			tc.wantNat, tc.wantPer, tc.otherNat = "naturalness=0.111", "persuasiveness=0.112", "naturalness=0.999"
		case strings.Contains(prompt, "MARKER-PERSONA-B"):
			tc.wantNat, tc.wantPer, tc.otherNat = "naturalness=0.999", "persuasiveness=0.998", "naturalness=0.111"
		default:
			t.Errorf("prompt 缺少 persona 标记: %s", prompt)
			continue
		}
		if !strings.Contains(prompt, tc.wantNat) || !strings.Contains(prompt, tc.wantPer) {
			t.Errorf("prompt 未携带本请求的基线（want %s / %s）:\n%s", tc.wantNat, tc.wantPer, prompt)
		}
		if strings.Contains(prompt, tc.otherNat) {
			t.Errorf("prompt 串了另一个 persona 的基线（%s）:\n%s", tc.otherNat, prompt)
		}
	}
}

// TestHumanizeEvalService_BaselineUsesClone service 装配必须把注入后的副本交给 Evaluate，
// 并且连续请求之间互不污染共享单例。
func TestHumanizeEvalService_BaselineUsesClone(t *testing.T) {
	dispatcher := &baselineCaptureDispatcher{}
	shared := NewLLMScorer(dispatcher)
	repo := &personaBaselineRepo{byPersona: map[string]*model.ChampionBaseline{
		"销冠A": {Persona: "销冠A", TenantID: 1, Naturalness: 0.111, Persuasiveness: 0.112},
		"销冠B": {Persona: "销冠B", TenantID: 2, Naturalness: 0.999, Persuasiveness: 0.998},
	}}

	// 0.78 落在边界区间，必然触发 LLM；分数值来自 stub，不依赖真实规则打分。
	for _, persona := range []string{"销冠A", "销冠B", "销冠A"} {
		rule := newStubEvaluator(makeResult(0.78))
		svc := newServiceWithStubs(rule, shared, repo, newStubScoreRepo(), nil)
		input := &dto.HumanizeEvalInput{
			AIReply:         "测试回复",
			CustomerMessage: "MARKER-" + persona,
			Persona:         persona,
			Industry:        "美妆",
			Intent:          "ask_product",
		}
		result, err := svc.Evaluate(context.Background(), input)
		if err != nil {
			t.Fatalf("%s: Evaluate failed: %v", persona, err)
		}
		if result == nil {
			t.Fatalf("%s: result is nil", persona)
		}
	}

	if shared.baseline != nil {
		t.Errorf("共享单例 baseline 被 service 改写: %+v", shared.baseline)
	}

	prompts := dispatcher.snapshot()
	if len(prompts) != 9 { // 3 次请求 × self-consistency 默认 3 次
		t.Fatalf("prompt 数=%d want 9", len(prompts))
	}
	for _, prompt := range prompts {
		var wantNat, otherNat string
		switch {
		case strings.Contains(prompt, "MARKER-销冠A"):
			wantNat, otherNat = "naturalness=0.111", "naturalness=0.999"
		case strings.Contains(prompt, "MARKER-销冠B"):
			wantNat, otherNat = "naturalness=0.999", "naturalness=0.111"
		default:
			t.Errorf("prompt 缺少 persona 标记: %s", prompt)
			continue
		}
		if !strings.Contains(prompt, wantNat) {
			t.Errorf("prompt 未携带本请求的基线（want %s）:\n%s", wantNat, prompt)
		}
		if strings.Contains(prompt, otherNat) {
			t.Errorf("prompt 串了另一个 persona 的基线（%s）:\n%s", otherNat, prompt)
		}
	}
}

// 静态判据：源码必须体现「返回副本 + Evaluate 用副本」，防止行为测试被绕过。
func readHumanizeSource(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(name)
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", name, err)
	}
	return string(raw)
}

// funcBody 返回从函数签名到函数结束花括号之间的源码（含签名）。
func funcBody(t *testing.T, src, signature string) string {
	t.Helper()
	start := strings.Index(src, signature)
	if start < 0 {
		t.Fatalf("源码中找不到函数签名 %q（签名变更需同步本判据）", signature)
	}
	rest := src[start:]
	end := strings.Index(rest, "\n}")
	if end < 0 {
		t.Fatalf("找不到函数 %q 的结束花括号", signature)
	}
	return rest[:end]
}

func TestWithBaselineSourceReturnsClone(t *testing.T) {
	body := funcBody(t, readHumanizeSource(t, "llm_scorer.go"), "func (s *LLMScorerImpl) WithBaseline(")
	if !strings.Contains(body, "clone := *s") {
		t.Error("WithBaseline 必须通过 clone := *s 复制 receiver")
	}
	if strings.Contains(body, "s.baseline = b") {
		t.Error("WithBaseline 不得原地改写共享实例的基线")
	}
	if !strings.Contains(body, "clone.baseline = b") {
		t.Error("WithBaseline 必须把基线写到副本上")
	}
	if !strings.Contains(body, "return &clone") {
		t.Error("WithBaseline 必须返回副本指针")
	}
}

func TestServiceEvaluateSourceUsesClonedScorer(t *testing.T) {
	body := funcBody(t, readHumanizeSource(t, "service.go"), "func (s *HumanizeEvalService) Evaluate(")
	for _, want := range []string{
		"scorer := s.llmScorer",
		"if ls, ok := scorer.(*LLMScorerImpl); ok {",
		"scorer = ls.WithBaseline(baseline)",
		"scorer.Evaluate(ctx, input)",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("Evaluate 必须包含 %q（基线注入后的副本要用于评估）", want)
		}
	}
	if strings.Contains(body, "s.llmScorer.Evaluate(") {
		t.Error("Evaluate 不得直接调用共享实例 s.llmScorer.Evaluate(")
	}
}
