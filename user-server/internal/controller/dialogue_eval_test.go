package controller

import (
	"strings"
	"testing"

	"hivemtk-user/internal/model"
)

// TestDialogueEvalRunMessage_SelfCheck 展示层不得把无候选自检说成「评测完成」。
func TestDialogueEvalRunMessage_SelfCheck(t *testing.T) {
	onlySelfCheck := []*model.DialogueEvalRun{
		{Name: "x-baseline-selfcheck", Mode: model.DialogueEvalModeSelfCheck, Ephemeral: true},
	}
	if got := dialogueEvalRunMessage(onlySelfCheck); !strings.Contains(got, "自检") || !strings.Contains(got, "未写入") {
		t.Errorf("纯自检文案 = %q，应明确「自检/未写入」", got)
	}

	mixed := []*model.DialogueEvalRun{
		{Name: "x-baseline-selfcheck", Mode: model.DialogueEvalModeSelfCheck, Ephemeral: true},
		{Name: "x-degraded", Mode: model.DialogueEvalModeDegradedControl},
	}
	if got := dialogueEvalRunMessage(mixed); !strings.Contains(got, "没有候选") {
		t.Errorf("混合文案 = %q，应明确没有候选", got)
	}

	controlOnly := []*model.DialogueEvalRun{
		{Name: "x-degraded", Mode: model.DialogueEvalModeDegradedControl},
	}
	if got := dialogueEvalRunMessage(controlOnly); !strings.Contains(got, "对照") {
		t.Errorf("对照文案 = %q，应标明 fixture 对照", got)
	}

	candidate := []*model.DialogueEvalRun{
		{Name: "x-baseline", Mode: model.DialogueEvalModeCandidate},
	}
	if got := dialogueEvalRunMessage(candidate); got != "评测完成" {
		t.Errorf("真实候选文案 = %q want 评测完成", got)
	}
}
