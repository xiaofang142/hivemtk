package service

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gorm.io/gorm"

	"hivemtk-user/internal/aiagent/eval"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

// dialogueEvalTestDB 测试库底座（testutil.NewTestDB，AutoMigrate 由调用方指定模型）。
func dialogueEvalTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	return testutil.NewTestDB(t)
}

// singleTenantMode 让 cron 的 tenant.Fanout 走默认租户（测试进程里其他用例可能
// 切到 on 模式，恢复后不影响它们）。
func singleTenantMode(t *testing.T) {
	t.Helper()
	old := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOff)
	t.Cleanup(func() { tenant.SetMode(old) })
}

// fakeDialogueEvalStore 内存持久化面：让落库策略测试不依赖 PostgreSQL。
type fakeDialogueEvalStore struct {
	runs      []*model.DialogueEvalRun
	sets      []*model.DialogueEvalSet
	nextRunID uint
	nextSetID uint
}

func (f *fakeDialogueEvalStore) CreateRun(_ context.Context, run *model.DialogueEvalRun) error {
	f.nextRunID++
	run.ID = f.nextRunID
	cp := *run
	f.runs = append(f.runs, &cp)
	return nil
}

func (f *fakeDialogueEvalStore) ListRuns(_ context.Context, limit int) ([]*model.DialogueEvalRun, error) {
	out := make([]*model.DialogueEvalRun, 0, len(f.runs))
	for i := len(f.runs) - 1; i >= 0 && len(out) < limit; i-- {
		out = append(out, f.runs[i])
	}
	return out, nil
}

func (f *fakeDialogueEvalStore) GetRun(_ context.Context, id uint) (*model.DialogueEvalRun, error) {
	for _, r := range f.runs {
		if r.ID == id {
			return r, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (f *fakeDialogueEvalStore) CreateSet(_ context.Context, set *model.DialogueEvalSet) error {
	f.nextSetID++
	set.ID = f.nextSetID
	cp := *set
	f.sets = append(f.sets, &cp)
	return nil
}

func (f *fakeDialogueEvalStore) ListSets(_ context.Context, limit int) ([]model.DialogueEvalSet, error) {
	out := make([]model.DialogueEvalSet, 0, len(f.sets))
	for i := len(f.sets) - 1; i >= 0 && len(out) < limit; i-- {
		out = append(out, *f.sets[i])
	}
	return out, nil
}

func (f *fakeDialogueEvalStore) GetSet(_ context.Context, id uint) (*model.DialogueEvalSet, error) {
	for _, s := range f.sets {
		if s.ID == id {
			return s, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func cloneTurns(turns []eval.DialogueTurn) []eval.DialogueTurn {
	out := make([]eval.DialogueTurn, len(turns))
	copy(out, turns)
	return out
}

// TestRunGoldEvaluation_FixtureOnlyDoesNotPersistSelfScore F-S065-02 核心：
// 内置 fixture 没有 candidate，基线相只能返回 fixture-selfcheck，不得落 1.0 行；
// 退化相仍落一行但 Mode=fixture-degraded-control。
func TestRunGoldEvaluation_FixtureOnlyDoesNotPersistSelfScore(t *testing.T) {
	store := &fakeDialogueEvalStore{}
	svc := NewDialogueEvalService(nil) // bad_case 不装配：只用内置 gold 集
	svc.repo = store

	runs, err := svc.RunGoldEvaluation(context.Background(), "ut_selfcheck", 0)
	if err != nil {
		t.Fatalf("RunGoldEvaluation: %v", err)
	}
	if len(runs) != 2 {
		t.Fatalf("期望 selfcheck 标记 + 退化对照两行，实际 %d 行: %+v", len(runs), runs)
	}
	if !runs[0].Ephemeral || runs[0].Mode != model.DialogueEvalModeSelfCheck {
		t.Errorf("基线相应为 ephemeral fixture-selfcheck，实际 %+v", runs[0])
	}
	if runs[0].SampleCount != 0 || runs[0].CompositeAvg != 0 {
		t.Errorf("自检标记不得携带参评样本/分数: samples=%d composite=%v", runs[0].SampleCount, runs[0].CompositeAvg)
	}
	if runs[1].Name != "ut_selfcheck-degraded" || runs[1].Mode != model.DialogueEvalModeDegradedControl {
		t.Errorf("退化对照行异常: %+v", runs[1])
	}

	if len(store.runs) != 1 {
		t.Fatalf("仓库应只有退化对照 1 行（自检不落库），实际 %d 行: %+v", len(store.runs), store.runs)
	}
	for _, r := range store.runs {
		if r.Mode == model.DialogueEvalModeSelfCheck {
			t.Errorf("fixture-selfcheck 不得落库: %+v", r)
		}
		if r.CompositeAvg >= 1-1e-9 {
			t.Errorf("无 candidate 的 cron 路径写出了 1.0 假评测: %+v", r)
		}
	}
}

// TestRunGoldEvaluation_WrongCandidateBelowThreshold 真实错误 candidate 走评分路径：
// 基线行 CompositeAvg < 0.7，Mode=candidate。
func TestRunGoldEvaluation_WrongCandidateBelowThreshold(t *testing.T) {
	store := &fakeDialogueEvalStore{}
	svc := NewDialogueEvalService(nil)
	svc.repo = store

	samples, err := eval.LoadDialogueGold(dialogueGoldDataPath())
	if err != nil {
		t.Fatalf("加载 gold 集: %v", err)
	}
	samples = samples[:1]
	cand := cloneTurns(samples[0].Turns)
	for i := range cand {
		if cand[i].Role == eval.DialogueTurnRoleAssistant {
			cand[i].Text = "您好，请稍等。"
			cand[i].ExpectedAction = "defer"
			cand[i].ExpectedIntent = "greeting"
		}
	}
	samples[0].Candidate = cand

	runs, err := svc.runGold(context.Background(), "ut_wrong", samples, 0)
	if err != nil {
		t.Fatalf("runGold: %v", err)
	}
	if len(runs) != 1 {
		t.Fatalf("单样本无 degraded 应只落基线 1 行，实际 %d", len(runs))
	}
	if runs[0].Mode != model.DialogueEvalModeCandidate {
		t.Errorf("Mode = %q want candidate", runs[0].Mode)
	}
	if runs[0].CompositeAvg >= 0.7 {
		t.Errorf("错误 candidate CompositeAvg = %v want < 0.7", runs[0].CompositeAvg)
	}
	if len(store.runs) != 1 || store.runs[0].CompositeAvg >= 0.7 {
		t.Fatalf("仓库读数不符合错误 candidate 下限: %+v", store.runs)
	}
}

// TestDialogueEvalCron_NoCandidateDoesNotWriteOne 直接驱动 cron 的一轮：
// 无 candidate 时不得写任何 1.0 评测行，也不得把 selfcheck 写进仓库。
func TestDialogueEvalCron_NoCandidateDoesNotWriteOne(t *testing.T) {
	singleTenantMode(t)
	store := &fakeDialogueEvalStore{}
	svc := NewDialogueEvalService(nil)
	svc.repo = store

	cron := &DialogueEvalCron{svc: svc}
	if err := cron.runOnce(context.Background()); err != nil {
		t.Fatalf("cron.runOnce: %v", err)
	}
	if len(store.runs) != 1 {
		t.Fatalf("cron 无 candidate 时应只落退化对照 1 行，实际 %d: %+v", len(store.runs), store.runs)
	}
	for _, r := range store.runs {
		if r.CompositeAvg >= 1-1e-9 {
			t.Errorf("cron 写出 1.0 假评测: %+v", r)
		}
		if r.Mode != model.DialogueEvalModeDegradedControl {
			t.Errorf("cron 落库模式 = %q，want %q", r.Mode, model.DialogueEvalModeDegradedControl)
		}
	}
}

// TestRunGoldEvaluation_BadCaseFeed 送料管道：bad_case 导出行转 gold 样本，CaseID 可追溯，
// 且必须标记 ReferenceIsBadCase（坏答案不能当标准答案）。
func TestRunGoldEvaluation_BadCaseFeed(t *testing.T) {
	s := eval.BadCaseToDialogueSample(&model.BadCase{
		ID: "bc_ut_1", Label: "wrong_answer",
		QueryText: "怎么退款？", AnswerText: "联系客服处理。",
	})
	if len(s.Degraded) != 0 {
		t.Fatal("bad_case 送料样本不应有 degraded")
	}
	if !s.ReferenceIsBadCase {
		t.Fatal("bad_case 送料样本必须标记 ReferenceIsBadCase")
	}
	if s.CaseID != "bc_ut_1" || s.ID != "badcase-bc_ut_1" {
		t.Errorf("CaseID/ID 可追溯性破坏: %q / %q", s.CaseID, s.ID)
	}
	res, err := eval.RunDialogueGold(eval.NewChrFEvaluator(), []eval.DialogueSample{s}, eval.DialogueGoldPhaseCandidate)
	if err != nil {
		t.Fatalf("RunDialogueGold: %v", err)
	}
	if res.Mode != model.DialogueEvalModeSelfCheck || res.CompositeAvg != 0 {
		t.Errorf("坏答案样本不得自评: mode=%q composite=%v", res.Mode, res.CompositeAvg)
	}
}

// TestRunGoldEvaluation_GoldSetExpansionGate AC：gold 集 ≥50 条。
// 读同一 JSON（生产路径 dialogueGoldDataPath），失败=扩集未达标。
func TestRunGoldEvaluation_GoldSetExpansionGate(t *testing.T) {
	samples, err := eval.LoadDialogueGold(dialogueGoldDataPath())
	if err != nil {
		t.Fatalf("加载 gold 集: %v", err)
	}
	if len(samples) < 50 {
		t.Fatalf("gold 集 %d 条 < 50（P0-1 扩集 AC 未达标）", len(samples))
	}
}

// TestRunGoldEvaluation_IntentHitRate P0-1 AC：intent_hit 维度入 Details 且进汇总。
func TestRunGoldEvaluation_IntentHitRate(t *testing.T) {
	chrf := eval.NewChrFEvaluator()
	sample := eval.DialogueSample{
		ID: "it-1", Scene: "quote",
		Turns: []eval.DialogueTurn{
			{Role: eval.DialogueTurnRoleUser, Text: "多少钱"},
			{Role: eval.DialogueTurnRoleAssistant, Text: "4999 元", ExpectedAction: "quote", ExpectedIntent: "price_inquiry"},
		},
		Degraded: []eval.DialogueTurn{
			{Role: eval.DialogueTurnRoleUser, Text: "多少钱"},
			{Role: eval.DialogueTurnRoleAssistant, Text: "您好", ExpectedAction: "greet", ExpectedIntent: "greeting"},
		},
	}
	sample.Candidate = cloneTurns(sample.Turns)
	base, err := eval.RunDialogueGold(chrf, []eval.DialogueSample{sample}, eval.DialogueGoldPhaseCandidate)
	if err != nil {
		t.Fatal(err)
	}
	if base.IntentHitRate != 1.0 {
		t.Errorf("基线 intent 命中应为 1.0，实际 %f", base.IntentHitRate)
	}
	deg, err := eval.RunDialogueGold(chrf, []eval.DialogueSample{sample}, eval.DialogueGoldPhaseDegradedControl)
	if err != nil {
		t.Fatal(err)
	}
	if deg.IntentHitRate != 0 {
		t.Errorf("退化 intent 应 0 命中，实际 %f", deg.IntentHitRate)
	}
	// Details 序列化含 intent 字段
	raw, _ := json.Marshal(base.Samples)
	if !strings.Contains(string(raw), "intent_hit") {
		t.Error("Details JSON 应含 intent_hit 字段")
	}
}

// TestAnnotateDialogueEvalRunMode 历史行（Mode 为空）读取期标注：恒 1.0 的旧行
// 必须显式标成 legacy-selfscore，不能继续以「评测结果」原样返回。
func TestAnnotateDialogueEvalRunMode(t *testing.T) {
	legacySelf := &model.DialogueEvalRun{SampleCount: 61, CompositeAvg: 1, ChrfAvg: 1, ActionMatchRate: 1}
	annotateDialogueEvalRunMode(legacySelf)
	if legacySelf.Mode != model.DialogueEvalModeLegacySelfScore {
		t.Errorf("历史恒 1.0 行 Mode = %q want %q", legacySelf.Mode, model.DialogueEvalModeLegacySelfScore)
	}
	legacy := &model.DialogueEvalRun{SampleCount: 61, CompositeAvg: 0.55, ChrfAvg: 0.6, ActionMatchRate: 0.5}
	annotateDialogueEvalRunMode(legacy)
	if legacy.Mode != model.DialogueEvalModeLegacy {
		t.Errorf("普通历史行 Mode = %q want %q", legacy.Mode, model.DialogueEvalModeLegacy)
	}
	current := &model.DialogueEvalRun{Mode: model.DialogueEvalModeCandidate, CompositeAvg: 1}
	annotateDialogueEvalRunMode(current)
	if current.Mode != model.DialogueEvalModeCandidate {
		t.Errorf("新行 Mode 被改写为 %q", current.Mode)
	}
}

// TestDialogueGoldDataPath 路径推导指向真实文件。
func TestDialogueGoldDataPath(t *testing.T) {
	p := dialogueGoldDataPath()
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("gold 集 %s 不可读: %v", p, err)
	}
	if filepath.Base(p) != "dialogue_gold.json" {
		t.Errorf("文件名漂移: %s", p)
	}
}
