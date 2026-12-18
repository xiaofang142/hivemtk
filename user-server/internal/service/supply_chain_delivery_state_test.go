package service

import (
	"errors"
	"testing"
	"time"
)

func TestEvaluateSupplyChainDeliveryTransition_AcceptedAndConfirmed(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	backoff := SupplyChainDeliveryBackoff{BaseDelay: time.Minute, Multiplier: 2, MaxDelay: time.Hour}

	sent, err := EvaluateSupplyChainDeliveryTransition(SupplyChainDeliveryTransitionInput{
		Current:     SupplyChainDeliveryRecord{State: SupplyChainDeliveryPending},
		Now:         now,
		Outcome:     SupplyChainDeliveryOutcomeAccepted,
		AttemptKey:  "attempt-1",
		MaxAttempts: 3,
		Backoff:     backoff,
	})
	if err != nil {
		t.Fatalf("有效接收结果不应报错: %v", err)
	}
	if sent.NextState != SupplyChainDeliverySent || sent.Attempts != 1 || sent.LastAttemptKey != "attempt-1" ||
		sent.RetryAllowed || !sent.NextAttemptAt.IsZero() || sent.FailureCode != "" ||
		sent.AuditAction != SupplyChainDeliveryAuditSent {
		t.Fatalf("待发接收后应进入已派发状态，实际为 %+v", sent)
	}

	delivered, err := EvaluateSupplyChainDeliveryTransition(SupplyChainDeliveryTransitionInput{
		Current:     SupplyChainDeliveryRecord{State: SupplyChainDeliverySent, Attempts: 1, LastAttemptKey: "attempt-1"},
		Now:         now,
		Outcome:     SupplyChainDeliveryOutcomeConfirmed,
		AttemptKey:  "receipt-1",
		MaxAttempts: 3,
		Backoff:     backoff,
	})
	if err != nil {
		t.Fatalf("有效确认回执不应报错: %v", err)
	}
	if delivered.NextState != SupplyChainDeliveryDelivered || delivered.Attempts != 1 || delivered.LastAttemptKey != "attempt-1" ||
		delivered.RetryAllowed || !delivered.NextAttemptAt.IsZero() || delivered.FailureCode != "" ||
		delivered.AuditAction != SupplyChainDeliveryAuditConfirmed {
		t.Fatalf("已派发确认后应进入已确认状态且不增加尝试次数，实际为 %+v", delivered)
	}
}

func TestEvaluateSupplyChainDeliveryTransition_PendingDirectDeliveryCountsAttempt(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	delivered, err := EvaluateSupplyChainDeliveryTransition(SupplyChainDeliveryTransitionInput{
		Current:     SupplyChainDeliveryRecord{State: SupplyChainDeliveryPending, Attempts: 1, LastAttemptKey: "attempt-1"},
		Now:         now,
		Outcome:     SupplyChainDeliveryOutcomeDelivered,
		AttemptKey:  "attempt-2",
		MaxAttempts: 3,
		Backoff:     SupplyChainDeliveryBackoff{BaseDelay: time.Minute, Multiplier: 2, MaxDelay: time.Hour},
	})
	if err != nil {
		t.Fatalf("有效送达结果不应报错: %v", err)
	}
	if delivered.NextState != SupplyChainDeliveryDelivered || delivered.Attempts != 2 || delivered.LastAttemptKey != "attempt-2" ||
		delivered.RetryAllowed || delivered.AuditAction != SupplyChainDeliveryAuditConfirmed {
		t.Fatalf("待发直接送达应计入本次新尝试并进入已确认状态，实际为 %+v", delivered)
	}
}

func TestEvaluateSupplyChainDeliveryTransition_RetryableFailureSchedulesCappedBackoff(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	backoff := SupplyChainDeliveryBackoff{BaseDelay: time.Minute, Multiplier: 3, MaxDelay: 5 * time.Minute}

	first, err := EvaluateSupplyChainDeliveryTransition(SupplyChainDeliveryTransitionInput{
		Current:     SupplyChainDeliveryRecord{State: SupplyChainDeliveryPending},
		Now:         now,
		Outcome:     SupplyChainDeliveryOutcomeFailedRetryable,
		AttemptKey:  "attempt-1",
		MaxAttempts: 4,
		Backoff:     backoff,
	})
	if err != nil {
		t.Fatalf("可重试失败不应报错: %v", err)
	}
	if first.NextState != SupplyChainDeliveryPending || first.Attempts != 1 || !first.RetryAllowed ||
		!first.NextAttemptAt.Equal(now.Add(time.Minute)) || first.FailureCode != SupplyChainDeliveryFailureRetryable ||
		first.AuditAction != SupplyChainDeliveryAuditRetryScheduled {
		t.Fatalf("首次可重试失败应按基础退避进入待发，实际为 %+v", first)
	}

	second, err := EvaluateSupplyChainDeliveryTransition(SupplyChainDeliveryTransitionInput{
		Current:     SupplyChainDeliveryRecord{State: SupplyChainDeliveryPending, Attempts: 1, LastAttemptKey: "attempt-1"},
		Now:         now.Add(time.Minute),
		Outcome:     SupplyChainDeliveryOutcomeFailedRetryable,
		AttemptKey:  "attempt-2",
		MaxAttempts: 4,
		Backoff:     backoff,
	})
	if err != nil {
		t.Fatalf("第二次可重试失败不应报错: %v", err)
	}
	if second.NextState != SupplyChainDeliveryPending || second.Attempts != 2 || !second.RetryAllowed ||
		!second.NextAttemptAt.Equal(now.Add(time.Minute).Add(3*time.Minute)) {
		t.Fatalf("第二次可重试失败应按倍率退避，实际为 %+v", second)
	}

	capped, err := EvaluateSupplyChainDeliveryTransition(SupplyChainDeliveryTransitionInput{
		Current:     SupplyChainDeliveryRecord{State: SupplyChainDeliveryPending, Attempts: 2, LastAttemptKey: "attempt-2"},
		Now:         now,
		Outcome:     SupplyChainDeliveryOutcomeFailedRetryable,
		AttemptKey:  "attempt-3",
		MaxAttempts: 4,
		Backoff:     backoff,
	})
	if err != nil {
		t.Fatalf("第三次可重试失败不应报错: %v", err)
	}
	if !capped.NextAttemptAt.Equal(now.Add(5*time.Minute)) || capped.Attempts != 3 {
		t.Fatalf("退避应被最大间隔封顶，实际为 %+v", capped)
	}
}

func TestEvaluateSupplyChainDeliveryTransition_RetryExhaustionIsTerminalFailure(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	exhausted, err := EvaluateSupplyChainDeliveryTransition(SupplyChainDeliveryTransitionInput{
		Current:     SupplyChainDeliveryRecord{State: SupplyChainDeliveryPending, Attempts: 2, LastAttemptKey: "attempt-2"},
		Now:         now,
		Outcome:     SupplyChainDeliveryOutcomeFailedRetryable,
		AttemptKey:  "attempt-3",
		MaxAttempts: 3,
		Backoff:     SupplyChainDeliveryBackoff{BaseDelay: time.Minute, Multiplier: 2, MaxDelay: time.Hour},
	})
	if err != nil {
		t.Fatalf("尝试耗尽不应报错: %v", err)
	}
	if exhausted.NextState != SupplyChainDeliveryFailed || exhausted.Attempts != 3 || exhausted.RetryAllowed ||
		!exhausted.NextAttemptAt.IsZero() || exhausted.FailureCode != SupplyChainDeliveryFailureRetryExhausted ||
		exhausted.AuditAction != SupplyChainDeliveryAuditFailedTerminal {
		t.Fatalf("达到最大尝试次数后应进入失败终态，实际为 %+v", exhausted)
	}
}

func TestEvaluateSupplyChainDeliveryTransition_PermanentFailureIsTerminal(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	failed, err := EvaluateSupplyChainDeliveryTransition(SupplyChainDeliveryTransitionInput{
		Current:     SupplyChainDeliveryRecord{State: SupplyChainDeliveryPending},
		Now:         now,
		Outcome:     SupplyChainDeliveryOutcomePermanent,
		AttemptKey:  "attempt-1",
		MaxAttempts: 5,
		Backoff:     SupplyChainDeliveryBackoff{BaseDelay: time.Minute, Multiplier: 2, MaxDelay: time.Hour},
	})
	if err != nil {
		t.Fatalf("永久失败不应报错: %v", err)
	}
	if failed.NextState != SupplyChainDeliveryFailed || failed.Attempts != 1 || failed.RetryAllowed ||
		!failed.NextAttemptAt.IsZero() || failed.FailureCode != SupplyChainDeliveryFailurePermanent ||
		failed.AuditAction != SupplyChainDeliveryAuditFailedTerminal {
		t.Fatalf("永久失败应立即进入失败终态，实际为 %+v", failed)
	}
	replay, err := EvaluateSupplyChainDeliveryTransition(SupplyChainDeliveryTransitionInput{
		Current:     SupplyChainDeliveryRecord{State: failed.NextState, Attempts: failed.Attempts, LastAttemptKey: failed.LastAttemptKey},
		Now:         now.Add(time.Hour),
		Outcome:     SupplyChainDeliveryOutcomeAccepted,
		AttemptKey:  "attempt-2",
		MaxAttempts: 5,
		Backoff:     SupplyChainDeliveryBackoff{BaseDelay: time.Minute, Multiplier: 2, MaxDelay: time.Hour},
	})
	if err != nil {
		t.Fatalf("终态拒绝重放不应报错: %v", err)
	}
	if replay.NextState != SupplyChainDeliveryFailed || replay.Attempts != 1 || replay.RetryAllowed ||
		!replay.NextAttemptAt.IsZero() || replay.FailureCode != SupplyChainDeliveryFailurePermanent ||
		replay.AuditAction != SupplyChainDeliveryAuditTerminalReplayRejected {
		t.Fatalf("失败终态不允许重放或增加尝试次数，实际为 %+v", replay)
	}
}

func TestEvaluateSupplyChainDeliveryTransition_UnknownAndTimeoutRequireManualReconciliation(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		name         string
		outcome      SupplyChainDeliveryOutcome
		failureCode  string
		initial      SupplyChainDeliveryRecord
		expectedSent int
	}{
		{
			name:         "unknown from pending",
			outcome:      SupplyChainDeliveryOutcomeUnknown,
			failureCode:  SupplyChainDeliveryFailureUnknown,
			initial:      SupplyChainDeliveryRecord{State: SupplyChainDeliveryPending},
			expectedSent: 1,
		},
		{
			name:         "timeout from pending",
			outcome:      SupplyChainDeliveryOutcomeTimeout,
			failureCode:  SupplyChainDeliveryFailureTimeout,
			initial:      SupplyChainDeliveryRecord{State: SupplyChainDeliveryPending},
			expectedSent: 1,
		},
		{
			name:         "timeout after sent",
			outcome:      SupplyChainDeliveryOutcomeTimeout,
			failureCode:  SupplyChainDeliveryFailureTimeout,
			initial:      SupplyChainDeliveryRecord{State: SupplyChainDeliverySent, Attempts: 1, LastAttemptKey: "attempt-1"},
			expectedSent: 1,
		},
		{
			name:         "retryable failure after sent does not reschedule",
			outcome:      SupplyChainDeliveryOutcomeFailedRetryable,
			failureCode:  SupplyChainDeliveryFailureUnknown,
			initial:      SupplyChainDeliveryRecord{State: SupplyChainDeliverySent, Attempts: 1, LastAttemptKey: "attempt-1"},
			expectedSent: 1,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			unknown, err := EvaluateSupplyChainDeliveryTransition(SupplyChainDeliveryTransitionInput{
				Current:     test.initial,
				Now:         now,
				Outcome:     test.outcome,
				AttemptKey:  "attempt-2",
				MaxAttempts: 5,
				Backoff:     SupplyChainDeliveryBackoff{BaseDelay: time.Minute, Multiplier: 2, MaxDelay: time.Hour},
			})
			if err != nil {
				t.Fatalf("未知结果不应报错: %v", err)
			}
			if unknown.NextState != SupplyChainDeliveryUnknown || unknown.Attempts != test.expectedSent ||
				unknown.RetryAllowed || !unknown.NextAttemptAt.IsZero() || unknown.FailureCode != test.failureCode ||
				unknown.AuditAction != SupplyChainDeliveryAuditManualReconciliation {
				t.Fatalf("无法确认外发的结果应进入未知终态等待人工核对，实际为 %+v", unknown)
			}
			replay, err := EvaluateSupplyChainDeliveryTransition(SupplyChainDeliveryTransitionInput{
				Current:     SupplyChainDeliveryRecord{State: unknown.NextState, Attempts: unknown.Attempts, LastAttemptKey: unknown.LastAttemptKey},
				Now:         now.Add(time.Minute),
				Outcome:     SupplyChainDeliveryOutcomeAccepted,
				AttemptKey:  "attempt-3",
				MaxAttempts: 5,
				Backoff:     SupplyChainDeliveryBackoff{BaseDelay: time.Minute, Multiplier: 2, MaxDelay: time.Hour},
			})
			if err != nil {
				t.Fatalf("未知终态自动重放应被稳定拒绝而非报错: %v", err)
			}
			if replay.NextState != SupplyChainDeliveryUnknown || replay.Attempts != unknown.Attempts ||
				replay.RetryAllowed || !replay.NextAttemptAt.IsZero() ||
				replay.FailureCode != SupplyChainDeliveryFailureManualReconciliation ||
				replay.AuditAction != SupplyChainDeliveryAuditManualReconciliation {
				t.Fatalf("未知终态不得自动重放，实际为 %+v", replay)
			}
		})
	}
}

func TestEvaluateSupplyChainDeliveryTransition_SentAndDeliveredNeverRegress(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	backoff := SupplyChainDeliveryBackoff{BaseDelay: time.Minute, Multiplier: 2, MaxDelay: time.Hour}

	sentRetryable, err := EvaluateSupplyChainDeliveryTransition(SupplyChainDeliveryTransitionInput{
		Current:     SupplyChainDeliveryRecord{State: SupplyChainDeliverySent, Attempts: 1, LastAttemptKey: "attempt-1"},
		Now:         now,
		Outcome:     SupplyChainDeliveryOutcomeAccepted,
		AttemptKey:  "receipt-1",
		MaxAttempts: 3,
		Backoff:     backoff,
	})
	if err != nil {
		t.Fatalf("已派发重复接收回执不应报错: %v", err)
	}
	if sentRetryable.NextState != SupplyChainDeliverySent || sentRetryable.Attempts != 1 || sentRetryable.RetryAllowed ||
		sentRetryable.AuditAction != SupplyChainDeliveryAuditDuplicateIgnored {
		t.Fatalf("已派发状态不得回退或重复计数，实际为 %+v", sentRetryable)
	}

	sentPermanent, err := EvaluateSupplyChainDeliveryTransition(SupplyChainDeliveryTransitionInput{
		Current:     SupplyChainDeliveryRecord{State: SupplyChainDeliverySent, Attempts: 1, LastAttemptKey: "attempt-1"},
		Now:         now,
		Outcome:     SupplyChainDeliveryOutcomePermanent,
		AttemptKey:  "receipt-2",
		MaxAttempts: 3,
		Backoff:     backoff,
	})
	if err != nil {
		t.Fatalf("已派发永久失败不应报错: %v", err)
	}
	if sentPermanent.NextState != SupplyChainDeliveryFailed || sentPermanent.Attempts != 1 ||
		sentPermanent.RetryAllowed || sentPermanent.FailureCode != SupplyChainDeliveryFailurePermanent {
		t.Fatalf("已派发后的永久失败应进入失败终态但不得重试，实际为 %+v", sentPermanent)
	}

	delivered, err := EvaluateSupplyChainDeliveryTransition(SupplyChainDeliveryTransitionInput{
		Current:     SupplyChainDeliveryRecord{State: SupplyChainDeliveryDelivered, Attempts: 1, LastAttemptKey: "attempt-1"},
		Now:         now,
		Outcome:     SupplyChainDeliveryOutcomeTimeout,
		AttemptKey:  "attempt-2",
		MaxAttempts: 3,
		Backoff:     backoff,
	})
	if err != nil {
		t.Fatalf("已确认后的异常回执不应报错: %v", err)
	}
	if delivered.NextState != SupplyChainDeliveryDelivered || delivered.Attempts != 1 || delivered.RetryAllowed ||
		delivered.FailureCode != "" || delivered.AuditAction != SupplyChainDeliveryAuditTerminalReplayRejected {
		t.Fatalf("已确认状态不得回退为未知或失败，实际为 %+v", delivered)
	}
}

func TestEvaluateSupplyChainDeliveryTransition_DuplicateAttemptKeyDoesNotIncrementAttempts(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	backoff := SupplyChainDeliveryBackoff{BaseDelay: time.Minute, Multiplier: 2, MaxDelay: time.Hour}

	duplicate, err := EvaluateSupplyChainDeliveryTransition(SupplyChainDeliveryTransitionInput{
		Current:     SupplyChainDeliveryRecord{State: SupplyChainDeliveryPending, Attempts: 2, LastAttemptKey: "attempt-2"},
		Now:         now,
		Outcome:     SupplyChainDeliveryOutcomeAccepted,
		AttemptKey:  "attempt-2",
		MaxAttempts: 5,
		Backoff:     backoff,
	})
	if err != nil {
		t.Fatalf("重复尝试标识不应报错: %v", err)
	}
	if duplicate.NextState != SupplyChainDeliveryPending || duplicate.Attempts != 2 || duplicate.LastAttemptKey != "attempt-2" ||
		duplicate.RetryAllowed || !duplicate.NextAttemptAt.IsZero() || duplicate.FailureCode != "" ||
		duplicate.AuditAction != SupplyChainDeliveryAuditDuplicateIgnored || !duplicate.Duplicate {
		t.Fatalf("相同尝试标识的重复事件不得推进状态或增加尝试次数，实际为 %+v", duplicate)
	}

	fresh, err := EvaluateSupplyChainDeliveryTransition(SupplyChainDeliveryTransitionInput{
		Current:     SupplyChainDeliveryRecord{State: SupplyChainDeliveryPending, Attempts: 2, LastAttemptKey: "attempt-2"},
		Now:         now,
		Outcome:     SupplyChainDeliveryOutcomeAccepted,
		AttemptKey:  "attempt-3",
		MaxAttempts: 5,
		Backoff:     backoff,
	})
	if err != nil {
		t.Fatalf("新尝试标识不应报错: %v", err)
	}
	if fresh.NextState != SupplyChainDeliverySent || fresh.Attempts != 3 || fresh.LastAttemptKey != "attempt-3" || fresh.Duplicate {
		t.Fatalf("带新唯一尝试标识的实际发送应增加尝试次数，实际为 %+v", fresh)
	}

	duplicateAccepted, err := EvaluateSupplyChainDeliveryTransition(SupplyChainDeliveryTransitionInput{
		Current:     SupplyChainDeliveryRecord{State: SupplyChainDeliverySent, Attempts: 3, LastAttemptKey: "attempt-3"},
		Now:         now,
		Outcome:     SupplyChainDeliveryOutcomeConfirmed,
		AttemptKey:  "attempt-3",
		MaxAttempts: 5,
		Backoff:     backoff,
	})
	if err != nil {
		t.Fatalf("相同尝试标识的重复确认不应报错: %v", err)
	}
	if duplicateAccepted.NextState != SupplyChainDeliverySent || duplicateAccepted.Attempts != 3 ||
		duplicateAccepted.AuditAction != SupplyChainDeliveryAuditDuplicateIgnored || !duplicateAccepted.Duplicate {
		t.Fatalf("重复回执事件不得改变已派发状态或增加尝试次数，实际为 %+v", duplicateAccepted)
	}
}

func TestEvaluateSupplyChainDeliveryTransition_RejectsInvalidInput(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	validBackoff := SupplyChainDeliveryBackoff{BaseDelay: time.Minute, Multiplier: 2, MaxDelay: time.Hour}
	tests := []struct {
		name  string
		input SupplyChainDeliveryTransitionInput
	}{
		{
			name: "unknown current state",
			input: SupplyChainDeliveryTransitionInput{
				Current: SupplyChainDeliveryRecord{State: "queued"}, Now: now,
				Outcome: SupplyChainDeliveryOutcomeAccepted, AttemptKey: "attempt-1",
				MaxAttempts: 3, Backoff: validBackoff,
			},
		},
		{
			name: "unknown outcome",
			input: SupplyChainDeliveryTransitionInput{
				Current: SupplyChainDeliveryRecord{State: SupplyChainDeliveryPending}, Now: now,
				Outcome: "maybe", AttemptKey: "attempt-1",
				MaxAttempts: 3, Backoff: validBackoff,
			},
		},
		{
			name: "missing attempt key",
			input: SupplyChainDeliveryTransitionInput{
				Current: SupplyChainDeliveryRecord{State: SupplyChainDeliveryPending}, Now: now,
				Outcome: SupplyChainDeliveryOutcomeAccepted, AttemptKey: "   ",
				MaxAttempts: 3, Backoff: validBackoff,
			},
		},
		{
			name: "negative attempts",
			input: SupplyChainDeliveryTransitionInput{
				Current: SupplyChainDeliveryRecord{State: SupplyChainDeliveryPending, Attempts: -1}, Now: now,
				Outcome: SupplyChainDeliveryOutcomeAccepted, AttemptKey: "attempt-1",
				MaxAttempts: 3, Backoff: validBackoff,
			},
		},
		{
			name: "zero max attempts",
			input: SupplyChainDeliveryTransitionInput{
				Current: SupplyChainDeliveryRecord{State: SupplyChainDeliveryPending}, Now: now,
				Outcome: SupplyChainDeliveryOutcomeAccepted, AttemptKey: "attempt-1",
				MaxAttempts: 0, Backoff: validBackoff,
			},
		},
		{
			name: "zero now",
			input: SupplyChainDeliveryTransitionInput{
				Current: SupplyChainDeliveryRecord{State: SupplyChainDeliveryPending},
				Outcome: SupplyChainDeliveryOutcomeAccepted, AttemptKey: "attempt-1",
				MaxAttempts: 3, Backoff: validBackoff,
			},
		},
		{
			name: "non positive base delay",
			input: SupplyChainDeliveryTransitionInput{
				Current: SupplyChainDeliveryRecord{State: SupplyChainDeliveryPending}, Now: now,
				Outcome: SupplyChainDeliveryOutcomeFailedRetryable, AttemptKey: "attempt-1",
				MaxAttempts: 3, Backoff: SupplyChainDeliveryBackoff{BaseDelay: 0, Multiplier: 2, MaxDelay: time.Hour},
			},
		},
		{
			name: "invalid multiplier",
			input: SupplyChainDeliveryTransitionInput{
				Current: SupplyChainDeliveryRecord{State: SupplyChainDeliveryPending}, Now: now,
				Outcome: SupplyChainDeliveryOutcomeFailedRetryable, AttemptKey: "attempt-1",
				MaxAttempts: 3, Backoff: SupplyChainDeliveryBackoff{BaseDelay: time.Minute, Multiplier: 0, MaxDelay: time.Hour},
			},
		},
		{
			name: "max delay below base delay",
			input: SupplyChainDeliveryTransitionInput{
				Current: SupplyChainDeliveryRecord{State: SupplyChainDeliveryPending}, Now: now,
				Outcome: SupplyChainDeliveryOutcomeFailedRetryable, AttemptKey: "attempt-1",
				MaxAttempts: 3, Backoff: SupplyChainDeliveryBackoff{BaseDelay: time.Hour, Multiplier: 2, MaxDelay: time.Minute},
			},
		},
		{
			name: "attempts already at limit",
			input: SupplyChainDeliveryTransitionInput{
				Current: SupplyChainDeliveryRecord{State: SupplyChainDeliveryPending, Attempts: 3, LastAttemptKey: "attempt-3"}, Now: now,
				Outcome: SupplyChainDeliveryOutcomeAccepted, AttemptKey: "attempt-4",
				MaxAttempts: 3, Backoff: validBackoff,
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := EvaluateSupplyChainDeliveryTransition(test.input); !errors.Is(err, ErrInvalidSupplyChainDeliveryTransition) {
				t.Fatalf("非法输入应返回稳定错误，实际为 %v", err)
			}
		})
	}
}

func TestEvaluateSupplyChainDeliveryTransition_BackoffOverflowIsCapped(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	decision, err := EvaluateSupplyChainDeliveryTransition(SupplyChainDeliveryTransitionInput{
		Current:     SupplyChainDeliveryRecord{State: SupplyChainDeliveryPending, Attempts: 99, LastAttemptKey: "attempt-99"},
		Now:         now,
		Outcome:     SupplyChainDeliveryOutcomeFailedRetryable,
		AttemptKey:  "attempt-100",
		MaxAttempts: 200,
		Backoff:     SupplyChainDeliveryBackoff{BaseDelay: time.Minute, Multiplier: 10, MaxDelay: 2 * time.Hour},
	})
	if err != nil {
		t.Fatalf("大指数退避不应报错: %v", err)
	}
	if !decision.RetryAllowed || decision.NextState != SupplyChainDeliveryPending ||
		!decision.NextAttemptAt.Equal(now.Add(2*time.Hour)) {
		t.Fatalf("指数退避溢出前应被最大间隔封顶，实际为 %+v", decision)
	}
}
