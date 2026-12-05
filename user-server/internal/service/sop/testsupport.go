package sop

import (
	"context"
	"time"

	"hivemtk-user/internal/model"
)

const (
	ApprovalOutcomeUnreadable      = approvalOutcomeUnreadable
	ApprovalTimerPayloadToken      = approvalTimerPayloadToken
	ApprovalTimerPayloadApprovalID = approvalTimerPayloadApprovalID
	OutputKeyReachSkip             = outputKeyReachSkip
	OutputKeyReachChannel          = outputKeyReachChannel
	OutputKeyReachMessageID        = outputKeyReachMessageID
	ReachNodeOneIDKey              = reachNodeOneIDKey
)

type DispatchTask = dispatchTask

func FindNodeByID(graph *SOPGraph, id string) *SOPNode     { return findNodeByID(graph, id) }
func MustJSON(v any) []byte                                { return mustJSON(v) }
func ToJSONMapBytes(data []byte) model.JSONMap             { return toJSONMapBytes(data) }
func PayloadString(payload model.JSONMap, k string) string { return payloadString(payload, k) }

func (d *SOPExecutionDispatcher) ProcessTaskForTest(ctx context.Context, workerID int, task *DispatchTask) {
	d.processTask(ctx, workerID, task)
}

func (d *SOPExecutionDispatcher) DrainQueueForTest() []*DispatchTask {
	var out []*DispatchTask
	for {
		select {
		case t := <-d.dispatchQueue:
			out = append(out, t)
		default:
			return out
		}
	}
}

func (o *SOPOutboxDispatcher) ProcessDueTimersForTest(ctx context.Context) { o.processDueTimers(ctx) }

func DispatchWorkerCount(ctx context.Context) int       { return sopDispatcherWorkerCount(ctx) }
func DispatchQueueCapacity(ctx context.Context) int     { return sopDispatcherQueueCapacity(ctx) }
func DispatchLLMConcurrency(ctx context.Context) int    { return sopDispatcherLLMConcurrency(ctx) }
func CompensationMaxAttempts(ctx context.Context) int   { return sopCompensationMaxAttempts(ctx) }
func CompensationTTL(ctx context.Context) time.Duration { return sopCompensationTTL(ctx) }
func CompensationMaxPlansKept(ctx context.Context) int  { return sopCompensationMaxPlansKept(ctx) }

func (d *SOPExecutionDispatcher) WorkerCountForTest() int { return d.workerCount }
func (d *SOPExecutionDispatcher) QueueCapForTest() int    { return cap(d.dispatchQueue) }
func (d *SOPExecutionDispatcher) LLMSemCapForTest() int   { return cap(d.llmSem) }

func SwapCompensationEnabledFn(fn func() bool) func() {
	old := compensationEnabledFn
	if fn != nil {
		compensationEnabledFn = fn
	}
	return func() { compensationEnabledFn = old }
}

func (m *CompensationManager) ConfigForTest() CompensationConfig { return m.config }
