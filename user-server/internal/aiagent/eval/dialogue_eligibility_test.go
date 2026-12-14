package eval

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDialogueEligibilitySeparatesMissingAnswersAndMissingLabels(t *testing.T) {
	user := DialogueTurn{Role: DialogueTurnRoleUser, Text: "如何联系人工"}
	reference := DialogueTurn{Role: DialogueTurnRoleAssistant, Text: "请点击转人工"}
	answer := DialogueTurn{Role: DialogueTurnRoleAssistant, Text: "点击转人工即可"}
	samples := []DialogueSample{
		{ID: "question", Turns: []DialogueTurn{user}, Candidate: []DialogueTurn{user}},
		{ID: "answer", Turns: []DialogueTurn{user, reference}, Candidate: []DialogueTurn{user, answer}},
	}
	evaluator := NewChrFEvaluator()
	result, err := RunDialogueGold(evaluator, samples, DialogueGoldPhaseCandidate)
	if err != nil || result.SampleCount != 1 || result.SkippedSampleCount != 1 || len(result.Samples) != 2 || result.Samples[0].SkipReason != "no_assistant_turn" {
		t.Fatalf("参评样本不符 %+v，错误 %v", result, err)
	}
	if result.IntentHitRate != 1 || result.ActionMatchRate != 1 {
		t.Fatalf("未标注意图或动作时不应扣分 %+v", result)
	}
	control, err := RunDialogueGold(evaluator, samples, DialogueGoldPhaseDegradedControl)
	if err != nil || control.SampleCount != 0 || control.SkippedSampleCount != 2 || len(control.Samples) != 2 || control.Samples[1].SkipReason != "no_degraded_control" {
		t.Fatalf("缺失对照的样本不应计分 %+v，错误 %v", control, err)
	}
	if _, err := RunDialogueGold(evaluator, samples, "unknown"); err == nil {
		t.Fatal("未知评测模式被接受")
	}
	samples[1].Candidate[1].Role = DialogueTurnRoleUser
	if _, err := RunDialogueGold(evaluator, samples, DialogueGoldPhaseCandidate); err == nil {
		t.Fatal("角色错位的样本被接受")
	}
}

func TestDialogueGoldRequiresReadableNonemptySamples(t *testing.T) {
	path := filepath.Join(t.TempDir(), "samples.json")
	if _, err := LoadDialogueGold(path); err == nil {
		t.Fatal("缺少评测集时应报错")
	}
	for _, contents := range []string{"[", "[]"} {
		if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadDialogueGold(path); err == nil {
			t.Fatalf("接受了不可用评测集 %q", contents)
		}
	}
}

func TestJudgeCalibrationRejectsMissingOrSingleClassEvidence(t *testing.T) {
	if result := CalibrateJudge([]bool{true}, nil); result.N != 0 || result.Qualified {
		t.Fatalf("不等长标注参与了校准 %+v", result)
	}
	unanimous := make([]bool, MinCalibrationSamples)
	if result := CalibrateJudge(unanimous, unanimous); result.Agreement != 1 || result.Kappa != 0 || result.Qualified {
		t.Fatalf("单一类别的一致性不足以通过校准 %+v", result)
	}
}
