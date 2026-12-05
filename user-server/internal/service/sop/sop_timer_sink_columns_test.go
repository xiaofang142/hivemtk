package sop

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestSOPTimer_SinkColumns_Persist(t *testing.T) {
	db := testutil.NewTestDB(t, &model.SOPTimer{}, &model.SOPDispatchClaim{})
	now := time.Now().Truncate(time.Microsecond).Add(-time.Minute)
	expires := now.Add(time.Hour)
	timer := &model.SOPTimer{
		ExecutionID: 1,
		NodeID:      "wait_1",
		WaitEvent:   WaitEventTimer,
		WaitUntil:   expires,
		Status:      "pending",
		ExpiresAt:   &expires,
		MaxWaitAt:   &now,
		ClaimCount:  2,
	}
	if err := db.Create(timer).Error; err != nil {
		t.Fatalf("create timer with sink columns: %v", err)
	}

	var got model.SOPTimer
	if err := db.First(&got, timer.ID).Error; err != nil {
		t.Fatalf("reload: %v", err)
	}
	if got.MaxWaitAt == nil || !got.MaxWaitAt.Equal(now) {
		t.Errorf("MaxWaitAt = %v, want %v", got.MaxWaitAt, now)
	}
	if got.ExpiresAt == nil || !got.ExpiresAt.Equal(now.Add(time.Hour)) {
		t.Errorf("ExpiresAt = %v, want %v", got.ExpiresAt, now.Add(time.Hour))
	}
	if got.ClaimCount != 2 {
		t.Errorf("ClaimCount = %d, want 2", got.ClaimCount)
	}
}

func TestSOPDispatcher_SweepSkipsOverdueByColumn(t *testing.T) {
	db := testutil.NewTestDB(t, &model.SOPExecution{}, &model.SOPExecEvent{}, &model.SOPTimer{}, &model.SOPDispatchClaim{})
	exec := &model.SOPExecution{SOPID: 1, CustomerID: "c1", Status: SOPStatusRunning, CurrentNode: "wait", StartedAt: time.Now()}
	db.Create(exec)

	past := time.Now().Add(-time.Hour)
	timer := &model.SOPTimer{
		ExecutionID: exec.ID,
		NodeID:      "wait",
		WaitEvent:   WaitEventCustomerReply,
		WaitUntil:   time.Now().Add(24 * time.Hour),
		Status:      "pending",
		MaxWaitAt:   &past,
	}
	db.Create(timer)

	var dispatched int32
	outbox := NewSOPOutboxDispatcher(nil)
	outbox.execDispatcher = &mockExecDispatcher{dispatchFn: func(task *dispatchTask) {
		if task.SkipWait {
			atomic.AddInt32(&dispatched, 1)
		}
	}}
	outbox.sweepPendingTimers(context.Background(), time.Now())

	var updated model.SOPTimer
	db.First(&updated, timer.ID)
	if updated.Status != sopTimerStatusSkipped {
		t.Errorf("status=%s want=skipped（列值过期应被扫描到）", updated.Status)
	}
	if atomic.LoadInt32(&dispatched) != 1 {
		t.Errorf("SkipWait dispatched=%d want=1", dispatched)
	}
}

func TestSOPDispatcher_SweepLegacyPayloadOnlyTimer(t *testing.T) {
	db := testutil.NewTestDB(t, &model.SOPExecution{}, &model.SOPTimer{}, &model.SOPDispatchClaim{})
	exec := &model.SOPExecution{SOPID: 1, CustomerID: "c1", Status: SOPStatusRunning, StartedAt: time.Now()}
	db.Create(exec)

	past := time.Now().Add(-2 * time.Hour).UTC().Format(time.RFC3339)
	timer := &model.SOPTimer{
		ExecutionID: exec.ID,
		NodeID:      "wait",
		WaitEvent:   WaitEventCustomerReply,
		WaitUntil:   time.Now().Add(24 * time.Hour),
		Status:      "pending",
		Payload:     model.JSONMap{"max_wait_at": past},
	}
	db.Create(timer)

	outbox := NewSOPOutboxDispatcher(nil)
	outbox.execDispatcher = &mockExecDispatcher{dispatchFn: func(task *dispatchTask) {}}
	outbox.sweepPendingTimers(context.Background(), time.Now())

	var updated model.SOPTimer
	db.First(&updated, timer.ID)
	if updated.Status != sopTimerStatusSkipped {
		t.Errorf("status=%s want=skipped（旧 payload 数据应回退读取）", updated.Status)
	}
}

func TestSOPDispatcher_ClaimCountColumnDeadLetter(t *testing.T) {
	db := testutil.NewTestDB(t, &model.SOPTimer{}, &model.SOPDispatchClaim{})
	timer := &model.SOPTimer{
		ExecutionID: 9,
		NodeID:      "wait",
		WaitEvent:   WaitEventCustomerReply,
		WaitUntil:   time.Now().Add(24 * time.Hour),
		Status:      "pending",
		ClaimCount:  sopTimerMaxClaims,
	}
	db.Create(timer)

	outbox := NewSOPOutboxDispatcher(nil)
	outbox.sweepPendingTimers(context.Background(), time.Now())

	var updated model.SOPTimer
	db.First(&updated, timer.ID)
	if updated.Status != sopTimerStatusDeadLetter {
		t.Errorf("status=%s want=dead_letter（claim_count 列应驱动死信迁移）", updated.Status)
	}
	if updated.FiredAt == nil {
		t.Error("dead_letter timer FiredAt should be set")
	}
}

func TestSOPDispatcher_BumpClaimWritesColumn(t *testing.T) {
	db := testutil.NewTestDB(t, &model.SOPTimer{}, &model.SOPDispatchClaim{})
	timer := &model.SOPTimer{
		ExecutionID: 9,
		NodeID:      "wait",
		WaitEvent:   WaitEventCustomerReply,
		WaitUntil:   time.Now().Add(24 * time.Hour),
		Status:      "pending",
		ClaimCount:  1,
		Payload:     model.JSONMap{"claim_count": 1},
	}
	db.Create(timer)

	outbox := NewSOPOutboxDispatcher(nil)
	outbox.bumpTimerClaimOrDeadLetter(context.Background(), timer, time.Now())

	var updated model.SOPTimer
	db.First(&updated, timer.ID)
	if updated.ClaimCount != 2 {
		t.Errorf("ClaimCount=%d want=2", updated.ClaimCount)
	}
	if got := timerClaimCount(&updated); got != 2 {
		t.Errorf("timerClaimCount=%d want=2", got)
	}
}
