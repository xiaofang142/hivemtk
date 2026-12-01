package eval

// dialogue_gold_test.go 对话级 gold set 的评分语义（F-S065-02 整改后）。
//
// 旧行为（缺陷）：基线相把 s.Turns 同时当 reference 和 candidate，ChrF(text,text)=1，
// 关键词/动作全中 ⇒ 恒 1.0。新契约：
//   - 没有 Candidate 的样本一律 skipped，整批返回 fixture-selfcheck（分数全 0）；
//   - 真实 candidate 才走评分路径，故意错误的 candidate 必须 CompositeAvg < 0.7；
//   - bad-case 的 Turns 是坏答案，ReferenceIsBadCase=true，任何相都不参与聚合。

import (
	"math"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func loadGoldFixture(t *testing.T) []DialogueSample {
	t.Helper()
	samples, err := LoadDialogueGold("testdata/dialogue_gold.json")
	if err != nil {
		t.Fatalf("读 fixture 失败: %v", err)
	}
	if len(samples) != 8 {
		if len(samples) < 50 {
			t.Fatalf("样本数 = %d，应 ≥50（P0-1 扩集下界）", len(samples))
		}
	}
	return samples
}

// candidateFromTurns 构造一份「模型原样复述标准答案」的候选 transcript。
// 这是合法的 candidate-vs-reference 全等（不是 reference 自评：两份切片独立）。
func candidateFromTurns(turns []DialogueTurn) []DialogueTurn {
	out := make([]DialogueTurn, len(turns))
	for i, t := range turns {
		out[i] = t
		if t.MustContain != nil {
			out[i].MustContain = append([]string(nil), t.MustContain...)
		}
	}
	return out
}

// TestDialogueGold_NoCandidateIsSelfCheck 无 candidate 不得用 reference 自评：
// 结果是 fixture-selfcheck，所有分数为 0（不是恒 1.0），且每个样本都记录跳过原因。
func TestDialogueGold_NoCandidateIsSelfCheck(t *testing.T) {
	samples := loadGoldFixture(t)
	res, err := RunDialogueGold(NewChrFEvaluator(), samples, DialogueGoldPhaseCandidate)
	if err != nil {
		t.Fatalf("RunDialogueGold(no candidate): %v", err)
	}
	if res.Mode != model.DialogueEvalModeSelfCheck {
		t.Errorf("Mode = %q want %q", res.Mode, model.DialogueEvalModeSelfCheck)
	}
	if res.SampleCount != 0 {
		t.Errorf("SampleCount = %d want 0（没有候选就没有参评样本）", res.SampleCount)
	}
	if res.SkippedSampleCount != len(samples) {
		t.Errorf("SkippedSampleCount = %d want %d", res.SkippedSampleCount, len(samples))
	}
	for _, tc := range []struct {
		name string
		got  float64
	}{
		{"CompositeAvg", res.CompositeAvg},
		{"ChrfAvg", res.ChrfAvg},
		{"KeyCoverageAvg", res.KeyCoverageAvg},
		{"ActionMatchRate", res.ActionMatchRate},
		{"IntentHitRate", res.IntentHitRate},
	} {
		if tc.got != 0 {
			t.Errorf("自检模式 %s = %v want 0（旧实现此处是 1.0 假绿）", tc.name, tc.got)
		}
	}
	if len(res.Samples) != len(samples) {
		t.Fatalf("Samples 长度 = %d want %d（跳过的样本也要留审计记录）", len(res.Samples), len(samples))
	}
	for _, ss := range res.Samples {
		if ss.Scored {
			t.Errorf("样本 %s 无 candidate 却标记为 Scored", ss.SampleID)
		}
		if ss.SkipReason != "no_candidate" {
			t.Errorf("样本 %s SkipReason = %q want no_candidate", ss.SampleID, ss.SkipReason)
		}
	}
	rec := res.ToRunRecord("selfcheck")
	if rec.Mode != model.DialogueEvalModeSelfCheck || rec.CompositeAvg != 0 {
		t.Errorf("自检结果转运行记录 = mode %q composite %v，不得伪装成评测分", rec.Mode, rec.CompositeAvg)
	}
}

// TestDialogueGold_PerfectCandidateScoresOne 真实候选与标准答案全等时满分是合法读数。
func TestDialogueGold_PerfectCandidateScoresOne(t *testing.T) {
	samples := loadGoldFixture(t)
	for i := range samples {
		samples[i].Candidate = candidateFromTurns(samples[i].Turns)
	}
	res, err := RunDialogueGold(NewChrFEvaluator(), samples, DialogueGoldPhaseCandidate)
	if err != nil {
		t.Fatalf("RunDialogueGold(candidate): %v", err)
	}
	if res.Mode != model.DialogueEvalModeCandidate {
		t.Errorf("Mode = %q want candidate", res.Mode)
	}
	if res.SampleCount != len(samples) || res.SkippedSampleCount != 0 {
		t.Errorf("SampleCount/Skipped = %d/%d want %d/0", res.SampleCount, res.SkippedSampleCount, len(samples))
	}
	for _, tc := range []struct {
		name string
		got  float64
	}{
		{"CompositeAvg", res.CompositeAvg},
		{"ChrfAvg", res.ChrfAvg},
		{"KeyCoverageAvg", res.KeyCoverageAvg},
		{"ActionMatchRate", res.ActionMatchRate},
	} {
		if math.Abs(tc.got-1.0) > 1e-9 {
			t.Errorf("%s = %v want 1.0", tc.name, tc.got)
		}
	}
}

// TestDialogueGold_WrongCandidateBelowThreshold 故意错误（翻动作 + 丢关键词）的
// candidate 必须 CompositeAvg < 0.7——这是 F-S065-02 的硬验收线。
func TestDialogueGold_WrongCandidateBelowThreshold(t *testing.T) {
	samples := loadGoldFixture(t)[:1]
	cand := candidateFromTurns(samples[0].Turns)
	assistantTurns := 0
	for i := range cand {
		if cand[i].Role != DialogueTurnRoleAssistant {
			continue
		}
		assistantTurns++
		cand[i].Text = "您好，请稍等。"
		cand[i].ExpectedAction = "defer"
		cand[i].ExpectedIntent = "greeting"
		cand[i].MustContain = nil
	}
	if assistantTurns == 0 {
		t.Fatal("fixture 没有 assistant 回合，用例失效")
	}
	samples[0].Candidate = cand
	res, err := RunDialogueGold(NewChrFEvaluator(), samples, DialogueGoldPhaseCandidate)
	if err != nil {
		t.Fatalf("RunDialogueGold(wrong candidate): %v", err)
	}
	if res.Mode != model.DialogueEvalModeCandidate {
		t.Errorf("Mode = %q want candidate", res.Mode)
	}
	if res.CompositeAvg >= 0.7 {
		t.Errorf("错误 candidate CompositeAvg = %v want < 0.7（旧实现恒 1.0）", res.CompositeAvg)
	}
	if res.ActionMatchRate != 0 {
		t.Errorf("ActionMatchRate = %v want 0（动作全错）", res.ActionMatchRate)
	}
	if res.KeyCoverageAvg != 0 {
		t.Errorf("KeyCoverageAvg = %v want 0（关键词全缺）", res.KeyCoverageAvg)
	}
}

// TestDialogueGold_DegradedControlDrops 退化对照相：正确候选 1.0 vs 合成错误候选
// 显著掉分，且 Mode 标成 fixture-degraded-control（不是模型读数）。
func TestDialogueGold_DegradedControlDrops(t *testing.T) {
	samples := loadGoldFixture(t)
	withCand := make([]DialogueSample, len(samples))
	copy(withCand, samples)
	for i := range withCand {
		withCand[i].Candidate = candidateFromTurns(withCand[i].Turns)
	}
	chrf := NewChrFEvaluator()
	base, err := RunDialogueGold(chrf, withCand, DialogueGoldPhaseCandidate)
	if err != nil {
		t.Fatalf("baseline: %v", err)
	}
	degraded, err := RunDialogueGold(chrf, samples, DialogueGoldPhaseDegradedControl)
	if err != nil {
		t.Fatalf("degraded: %v", err)
	}
	if degraded.Mode != model.DialogueEvalModeDegradedControl {
		t.Errorf("Mode = %q want %q", degraded.Mode, model.DialogueEvalModeDegradedControl)
	}
	if degraded.CompositeAvg >= 0.7 {
		t.Errorf("退化对照 CompositeAvg = %v want < 0.7", degraded.CompositeAvg)
	}
	if drop := base.CompositeAvg - degraded.CompositeAvg; drop < 0.3 {
		t.Errorf("掉分 = %v（基线 %v → 退化 %v），want >= 0.3", drop, base.CompositeAvg, degraded.CompositeAvg)
	}
	if degraded.ActionMatchRate != 0.0 {
		t.Errorf("退化 ActionMatchRate = %v want 0.0（全部翻动作）", degraded.ActionMatchRate)
	}
	// P0-1 扩集后 KeyCoverageAvg 不再恒 0：退化 assistant 文本（您好…）可能与部分
	// must_contain（如"帮您"）重叠，断言改为"显著低于基线"而非写死 0。
	if degraded.KeyCoverageAvg >= 0.5 {
		t.Errorf("退化 KeyCoverageAvg = %v，应显著低于基线（<0.5）", degraded.KeyCoverageAvg)
	}
}

// TestDialogueGold_BaselinePersisted 真实候选的基线入库 dialogue_eval_runs，读回核对 Mode。
func TestDialogueGold_BaselinePersisted(t *testing.T) {
	samples := loadGoldFixture(t)
	for i := range samples {
		samples[i].Candidate = candidateFromTurns(samples[i].Turns)
	}
	res, err := RunDialogueGold(NewChrFEvaluator(), samples, DialogueGoldPhaseCandidate)
	if err != nil {
		t.Fatalf("RunDialogueGold: %v", err)
	}
	db := testutil.NewTestDB(t, &model.DialogueEvalRun{})
	rec := res.ToRunRecord("gold-baseline-test")
	if err := db.Create(&rec).Error; err != nil {
		t.Fatalf("基线入库失败: %v", err)
	}
	var back model.DialogueEvalRun
	if err := db.First(&back, rec.ID).Error; err != nil {
		t.Fatalf("读回基线失败: %v", err)
	}
	if back.Mode != model.DialogueEvalModeCandidate {
		t.Errorf("Mode = %q want candidate", back.Mode)
	}
	if back.SampleCount != len(samples) {
		t.Errorf("SampleCount = %d want %d", back.SampleCount, len(samples))
	}
	for _, tc := range []struct {
		name string
		got  float64
	}{
		{"CompositeAvg", back.CompositeAvg},
		{"KeyCoverageAvg", back.KeyCoverageAvg},
		{"ActionMatchRate", back.ActionMatchRate},
		{"ChrfAvg", back.ChrfAvg},
	} {
		if math.Abs(tc.got-1.0) > 1e-9 {
			t.Errorf("%s = %v want 1.0", tc.name, tc.got)
		}
	}
	if back.Details == "" || back.Details == "null" {
		t.Errorf("Details 为空，反向掉分定位不到样本")
	}
}

// TestDialogueGold_DegradedLengthMismatch 长度不一致直接报错，不静默截断。
func TestDialogueGold_DegradedLengthMismatch(t *testing.T) {
	samples := loadGoldFixture(t)
	samples[0].Degraded = samples[0].Degraded[:1]
	if _, err := RunDialogueGold(NewChrFEvaluator(), samples, DialogueGoldPhaseDegradedControl); err == nil {
		t.Errorf("degraded 长度不一致 want error，got nil")
	}
}

// TestDialogueGold_CandidateLengthMismatch 候选 transcript 必须与 reference 对齐。
func TestDialogueGold_CandidateLengthMismatch(t *testing.T) {
	samples := loadGoldFixture(t)
	samples[0].Candidate = candidateFromTurns(samples[0].Turns[:1])
	if _, err := RunDialogueGold(NewChrFEvaluator(), samples, DialogueGoldPhaseCandidate); err == nil {
		t.Errorf("candidate 长度不一致 want error，got nil")
	}
}

// TestBadCaseToDialogueSample bad-case 的 assistant 是坏答案：必须标记
// ReferenceIsBadCase，且没有候选时只能自检（旧实现自评恒 1.0，奖励复述坏答案）。
func TestBadCaseToDialogueSample(t *testing.T) {
	if got := BadCaseToDialogueSample(nil); got.ID != "" {
		t.Errorf("nil 输入 want 空样本，got %+v", got)
	}
	row := &model.BadCase{
		ID: "bc-1", Label: model.BadCaseLabelKBMissing,
		FixLayer:  model.BadCaseFixLayerKnowledge,
		QueryText: "退货政策是什么？", AnswerText: "库里没有这条。",
	}
	s := BadCaseToDialogueSample(row)
	if s.ID != "badcase-bc-1" || s.Scene != "badcase" {
		t.Errorf("样本头 = %+v want ID badcase-bc-1/scene badcase", s)
	}
	if !s.ReferenceIsBadCase {
		t.Error("bad-case 样本必须标记 ReferenceIsBadCase=true（Turns 是坏答案）")
	}
	if len(s.Candidate) != 0 {
		t.Errorf("bad-case 样本不应自带 candidate，实际 %d 回合", len(s.Candidate))
	}
	if len(s.Turns) != 2 {
		t.Fatalf("回合数 = %d want 2", len(s.Turns))
	}
	res, err := RunDialogueGold(NewChrFEvaluator(), []DialogueSample{s}, DialogueGoldPhaseCandidate)
	if err != nil {
		t.Fatalf("RunDialogueGold: %v", err)
	}
	if res.Mode != model.DialogueEvalModeSelfCheck {
		t.Errorf("Mode = %q want fixture-selfcheck", res.Mode)
	}
	if res.CompositeAvg != 0 {
		t.Errorf("bad-case 自评 = %v want 0（旧实现是 1.0，会奖励复述坏答案）", res.CompositeAvg)
	}
	if res.ActionMatchRate != 0 {
		t.Errorf("无评分时 ActionMatchRate = %v want 0（旧实现空分母按 1.0）", res.ActionMatchRate)
	}
}

// TestDialogueGold_BadCaseExcludedFromAggregation 即使 bad-case 样本被塞了
// Candidate，也不能参与基线聚合——它的 reference 本身是坏答案。
func TestDialogueGold_BadCaseExcludedFromAggregation(t *testing.T) {
	good := loadGoldFixture(t)[:1]
	good[0].Candidate = candidateFromTurns(good[0].Turns)

	bad := BadCaseToDialogueSample(&model.BadCase{
		ID: "bc-agg", QueryText: "怎么退款？", AnswerText: "不知道。",
	})
	// 故意塞一个与坏 reference 全等的 candidate：若聚合未排除，会贡献 1.0。
	bad.Candidate = candidateFromTurns(bad.Turns)

	res, err := RunDialogueGold(NewChrFEvaluator(), []DialogueSample{good[0], bad}, DialogueGoldPhaseCandidate)
	if err != nil {
		t.Fatalf("RunDialogueGold: %v", err)
	}
	if res.SampleCount != 1 || res.SkippedSampleCount != 1 {
		t.Errorf("SampleCount/Skipped = %d/%d want 1/1", res.SampleCount, res.SkippedSampleCount)
	}
	if math.Abs(res.CompositeAvg-1.0) > 1e-9 {
		t.Errorf("CompositeAvg = %v want 1.0（只应包含 good 样本）", res.CompositeAvg)
	}
	var badScore *DialogueSampleScore
	for i := range res.Samples {
		if res.Samples[i].SampleID == bad.ID {
			badScore = &res.Samples[i]
		}
	}
	if badScore == nil {
		t.Fatal("bad-case 样本在 Samples 中缺失（审计链断）")
	}
	if badScore.Scored || badScore.SkipReason != "reference_is_bad_case" {
		t.Errorf("bad-case 评分状态 = scored:%v reason:%q，want 排除", badScore.Scored, badScore.SkipReason)
	}
}
