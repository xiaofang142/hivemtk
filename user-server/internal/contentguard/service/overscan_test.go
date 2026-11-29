// overscan_test.go 超长内容的审查口径：只审了前缀不等于全文通过。
//
// 原缺陷：engine 截断到 max_scan_runes 后只对前缀做裁决，pipeline 把结果直接写成
// guard_records 的 pass；唯一用到 Truncated 的地方是"跳过升级重算"。于是
// `strings.Repeat("安", MaxScanRunes) + "毒品"` 会被记录为"审查通过"。
// 修复后：截断且前缀未命中 block ⇒ review（转人工），并带一条 truncated 证据。
package service_test

import (
	"strings"
	"testing"

	"hivemtk-user/internal/contentguard/model"
	"hivemtk-user/internal/contentguard/service"
)

func TestScan_OverCapContentWithoutPrefixHitIsReview(t *testing.T) {
	e := newEnv(t, envOptions{words: []model.GuardWord{word("毒品", 3)}})
	content := strings.Repeat("安", service.MaxScanRunes) + "毒品"

	got, err := e.rt.ScanNow(e.ctx, service.ScanRequest{
		SubjectType: model.SubjectUser,
		SubjectID:   "u_over_cap",
		Scene:       model.SceneInboundMessage,
		Content:     content,
	})
	if err != nil {
		t.Fatalf("ScanNow 报错：%v", err)
	}
	if !got.Truncated {
		t.Fatal("超过 MaxScanRunes 的内容必须标记 Truncated")
	}
	if got.Verdict != model.VerdictReview || got.Action != model.ActionReview {
		t.Fatalf("尾部未审的截断内容裁决 = {%s,%s}，期望 review/review（绝不能是 pass）",
			got.Verdict, got.Action)
	}
	if got.FreezeLevel != "" {
		t.Fatalf("转人工不得同时施加冻结，得 %q", got.FreezeLevel)
	}

	var evidence *model.GuardHit
	for i := range got.Hits {
		if got.Hits[i].Category == "truncated" {
			evidence = &got.Hits[i]
			break
		}
	}
	if evidence == nil {
		t.Fatalf("缺少 truncated 证据（运营无法知道为什么转人工）：%+v", got.Hits)
	}
	wantStart, wantEnd := service.MaxScanRunes, len([]rune(content))
	if evidence.Start != wantStart || evidence.End != wantEnd {
		t.Fatalf("truncated 证据区间 = [%d,%d)，期望 [%d,%d)",
			evidence.Start, evidence.End, wantStart, wantEnd)
	}
}

func TestProcessDue_OverCapContentGoesToManualReview(t *testing.T) {
	e := newEnv(t, envOptions{words: []model.GuardWord{word("毒品", 3)}})
	content := strings.Repeat("安", service.MaxScanRunes) + "毒品"

	e.submit(t, model.SubjectUser, "u_over_cap", model.SceneInboundMessage, content)
	if n := e.process(t); n != 1 {
		t.Fatalf("应处理 1 条，得 %d", n)
	}

	recs := e.store.Records()
	if len(recs) != 1 {
		t.Fatalf("审查记录数 = %d，期望 1", len(recs))
	}
	rec := recs[0]
	if rec.Verdict != model.VerdictReview {
		t.Fatalf("超长内容的记录 verdict = %s，期望 review（pass 等于把未审的尾部洗白）", rec.Verdict)
	}
	if rec.ManualStatus != model.ManualStatusPending {
		t.Fatalf("超长内容必须进人工队列，manual_status = %s", rec.ManualStatus)
	}
	if n := len(e.store.Sanctions()); n != 0 {
		t.Fatalf("review 不得施加处置，得 %d 条", n)
	}
}

func TestScan_ContentExactlyAtCapIsPass(t *testing.T) {
	e := newEnv(t, envOptions{})
	got, err := e.rt.ScanNow(e.ctx, service.ScanRequest{
		SubjectType: model.SubjectUser,
		SubjectID:   "u_at_cap",
		Scene:       model.SceneInboundMessage,
		Content:     strings.Repeat("安", service.MaxScanRunes),
	})
	if err != nil {
		t.Fatalf("ScanNow 报错：%v", err)
	}
	if got.Truncated {
		t.Fatal("长度恰好等于上限不应标记截断")
	}
	if got.Verdict != model.VerdictPass {
		t.Fatalf("恰好等于上限且无命中应为 pass，得 %s", got.Verdict)
	}
}

func TestScan_OverCapWithPrefixHitStaysBlock(t *testing.T) {
	e := newEnv(t, envOptions{words: []model.GuardWord{word("毒品", 3)}})
	content := "毒品" + strings.Repeat("安", service.MaxScanRunes)

	got, err := e.rt.ScanNow(e.ctx, service.ScanRequest{
		SubjectType: model.SubjectUser,
		SubjectID:   "u_prefix_hit",
		Scene:       model.SceneInboundMessage,
		Content:     content,
	})
	if err != nil {
		t.Fatalf("ScanNow 报错：%v", err)
	}
	if !got.Truncated {
		t.Fatal("超长内容应标记 Truncated")
	}
	if got.Verdict != model.VerdictBlock || got.Action != model.ActionReject {
		t.Fatalf("前缀已命中 block 时不得降级：裁决 = {%s,%s}，期望 block/reject",
			got.Verdict, got.Action)
	}
	if got.FreezeLevel == "" {
		t.Fatal("block 且有临时冻结策略时应给出冻结档")
	}
}
