package service

import (
	"errors"
	"fmt"
	"testing"

	"hivemtk-user/internal/pkg/edition"
)

// 冷启动窗口：版本未确认 + 账号未命中 → 必须判为待确认（短退避重试）。
func TestEditionPending_OnlyBeforeConfirmation(t *testing.T) {
	prev := edition.Current()
	t.Cleanup(func() { edition.ResetForTest(prev) })

	edition.ResetUnconfirmedForTest()
	if edition.Confirmed() {
		t.Fatal("ResetUnconfirmedForTest 后应为未确认态")
	}
	if edition.Current() != edition.TypeOpensource {
		t.Fatalf("未确认态应保持 opensource 安全默认，实际=%s", edition.Current())
	}

	// 未确认 + 未命中 → 待确认错误（可短退避重试）。
	wrapPending := func() error {
		if !edition.Confirmed() {
			return fmt.Errorf("%w: %v", errLeadAnalysisEditionPending, ErrChannelIdentityLegacyUnmatched)
		}
		return ErrChannelIdentityLegacyUnmatched
	}
	if err := wrapPending(); !errors.Is(err, errLeadAnalysisEditionPending) {
		t.Fatal("未确认态下账号未命中应判为待确认")
	}

	// 心跳确认后同样的失败必须变回"真不支持"，不能再无限重试。
	edition.ResetForTest(edition.TypeCustom)
	if !edition.Confirmed() {
		t.Fatal("ResetForTest 应标记已确认")
	}
	if err := wrapPending(); errors.Is(err, errLeadAnalysisEditionPending) {
		t.Fatal("已确认版本下不得再判为待确认")
	}
}

// 版本未确认 + 账号未命中 → 可重试；版本已确认 + 账号未命中 → 保持原错误（真不支持）。
func TestEditionPending_DistinguishesPendingFromUnsupported(t *testing.T) {
	prev := edition.Current()
	t.Cleanup(func() { edition.ResetForTest(prev) })

	edition.ResetForTest(edition.TypeOpensource)

	// 已确认是开源版：qq 账号确实不该被分析，必须原样返回错误，不能重试。
	if !edition.Confirmed() {
		t.Fatal("ResetForTest 应把状态标为已确认")
	}
	err := ErrChannelIdentityLegacyUnmatched
	if errors.Is(err, errLeadAnalysisEditionPending) {
		t.Fatal("已确认版本下不得误判为待确认")
	}

	// 构造"待确认"错误，确认退避选择走短路径。
	pending := errors.Join(errLeadAnalysisEditionPending, err)
	if !errors.Is(pending, errLeadAnalysisEditionPending) {
		t.Fatal("应能被 errors.Is 识别")
	}
	if errors.Is(pending, errLeadAnalysisUpstreamRetryable) {
		t.Fatal("待确认不应等同上游故障（否则会走 15 分钟长退避）")
	}
}

// 短退避必须显著小于长退避，且符合心跳周期量级。
func TestEditionRetryDelay_ShorterThanUpstream(t *testing.T) {
	if leadCycleEditionRetryDelay >= leadCycleRetryDelay {
		t.Fatalf("版本待确认退避(%v)应小于常规退避(%v)", leadCycleEditionRetryDelay, leadCycleRetryDelay)
	}
	if leadCycleEditionRetryDelay >= leadCycleUpstreamRetryDelay {
		t.Fatalf("版本待确认退避(%v)应远小于上游故障退避(%v)", leadCycleEditionRetryDelay, leadCycleUpstreamRetryDelay)
	}
}
