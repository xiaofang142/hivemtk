//go:build integration

package service

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils"
)

type blockingProfileJudge struct {
	started chan struct{}
	release chan struct{}
}

func (judge *blockingProfileJudge) Judge(ctx context.Context, _ customerProfileJudgeRequest) (*customerProfileJudgement, error) {
	select {
	case judge.started <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	select {
	case <-judge.release:
		return &customerProfileJudgement{Tags: []customerProfileTag{{Tag: "关注价格"}}}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (fixture *profileProcessingFixture) acceptProfileTask(t *testing.T, sender, conversation string) uint {
	t.Helper()
	hub := fixture.storeProfileMessage(t, sender, conversation, false)
	if err := fixture.service.taskRepo.Accept(fixture.ctx, hub.ID, customerProfileSessionKey(hub), time.Now()); err != nil {
		t.Fatalf("受理消息 %d 失败 %v", hub.ID, err)
	}
	return hub.ID
}

func (fixture *profileProcessingFixture) requireProfileTaskState(t *testing.T, hubID uint, status string, attempts int) {
	t.Helper()
	task, err := fixture.service.taskRepo.GetByHub(fixture.ctx, hubID)
	if err != nil || task == nil || task.Status != status || task.Attempts != attempts || task.LeaseUntil != nil || task.ClaimToken != "" {
		t.Fatalf("消息 %d 应为 %s、尝试 %d 次且无租约，实际 %+v，错误 %v", hubID, status, attempts, task, err)
	}
}

func TestCustomerProfileRecovery_ClaimsOnlyAvailableSlots(t *testing.T) {
	const slots = 8
	judge := &blockingProfileJudge{started: make(chan struct{}, slots+1), release: make(chan struct{})}
	fixture := newProfileTaskFixture(t, false, judge)
	fixture.account.GroupCode = "qq"
	fixture.account.PrivateProfileMessageThreshold = 1
	accepted := make([]uint, 0, slots+2)
	for index := range slots {
		accepted = append(accepted, fixture.acceptProfileTask(t, fmt.Sprintf("buyer-%d", index), fmt.Sprintf("chat-%d", index)))
	}
	queued := fixture.acceptProfileTask(t, "waiting-buyer", "waiting-chat")
	follower := fixture.acceptProfileTask(t, "next-buyer", "chat-0")
	accepted = append(accepted, queued, follower)
	ctx, cancel := context.WithCancel(fixture.ctx)
	finished := make(chan struct{})
	var recoveryErr error
	utils.SafeGo(ctx, "test.profile-recovery", func(ctx context.Context) {
		defer close(finished)
		recoveryErr = fixture.service.recoverProfileMessages(ctx, time.Now(), customerProfileRecoveryBatch)
	})
	defer func() {
		cancel()
		<-finished
	}()
	awaitJudgements := func(count int) {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for index := range count {
			select {
			case <-judge.started:
			case <-finished:
				t.Fatalf("画像恢复提前退出，错误 %v", recoveryErr)
			case <-deadline:
				t.Fatalf("应有 %d 个判定开始，实际 %d 个，慢会话阻塞了其他会话", count, index)
			}
		}
	}
	taskIDs := func(status string) []uint {
		t.Helper()
		ids := make([]uint, 0, len(accepted))
		for _, hubID := range accepted {
			task, err := fixture.service.taskRepo.GetByHub(fixture.ctx, hubID)
			if err != nil || task == nil {
				t.Fatalf("读取消息 %d 的任务失败，任务 %+v，错误 %v", hubID, task, err)
			}
			if task.Status == status {
				ids = append(ids, hubID)
			}
		}
		return ids
	}
	awaitJudgements(slots)
	processing := taskIDs(model.CustomerProfileTaskProcessing)
	pending := taskIDs(model.CustomerProfileTaskPending)
	if len(processing) != slots || len(pending) != 2 {
		t.Fatalf("初始应占用 %d 个槽位并保留 2 个待处理消息，实际 processing=%v pending=%v", slots, processing, pending)
	}
	fixture.requireProfileTaskState(t, follower, model.CustomerProfileTaskPending, 0)
	for _, hubID := range pending {
		fixture.requireProfileTaskState(t, hubID, model.CustomerProfileTaskPending, 0)
	}
	judge.release <- struct{}{}
	awaitJudgements(1)
	processing = taskIDs(model.CustomerProfileTaskProcessing)
	pending = taskIDs(model.CustomerProfileTaskPending)
	completed := taskIDs(model.CustomerProfileTaskCompleted)
	if len(processing) != slots || len(pending) != 1 || len(completed) != 1 {
		t.Fatalf("释放一个槽位后应保持 %d 个处理中、1 个待处理与 1 个已完成，实际 processing=%v pending=%v completed=%v", slots, processing, pending, completed)
	}
	remainingPending := pending[0]
	fixture.requireProfileTaskState(t, remainingPending, model.CustomerProfileTaskPending, 0)
	inFlightBeforeCancel := taskIDs(model.CustomerProfileTaskProcessing)
	cancel()
	select {
	case <-finished:
		if !errors.Is(recoveryErr, context.Canceled) {
			t.Fatalf("取消后应返回上下文错误，实际 %v", recoveryErr)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("取消后恢复任务未退出")
	}
	for _, hubID := range inFlightBeforeCancel {
		fixture.requireProfileTaskState(t, hubID, model.CustomerProfileTaskRetry, 1)
	}
	fixture.requireProfileTaskState(t, remainingPending, model.CustomerProfileTaskPending, 0)
}

func TestCustomerProfileRecovery_FollowsCompletedHeadWithinBudget(t *testing.T) {
	fixture, judge := newProfileRecoveryFixture(t, false)
	first := fixture.acceptProfileTask(t, "first", fixture.conversation)
	second := fixture.acceptProfileTask(t, "second", fixture.conversation)
	third := fixture.acceptProfileTask(t, "third", fixture.conversation)
	if err := fixture.service.recoverProfileMessages(fixture.ctx, time.Now(), 2); err != nil {
		t.Fatalf("恢复同会话消息失败 %v", err)
	}
	fixture.requireProfileTaskState(t, first, model.CustomerProfileTaskCompleted, 1)
	fixture.requireProfileTaskState(t, second, model.CustomerProfileTaskCompleted, 1)
	fixture.requireProfileTaskState(t, third, model.CustomerProfileTaskPending, 0)
	if run := fixture.latestRun(t); run.LastMessageID != second || judge.calls != 2 {
		t.Fatalf("本轮应依次处理前两条，实际游标 %d，判定 %d 次", run.LastMessageID, judge.calls)
	}
}
