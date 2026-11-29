package bridge

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/service"
)

type ackDispositionRecorder struct {
	calls    int
	platform string
	account  string
	inputs   []service.OutboxAckDispositionInput
	err      error
}

func (r *ackDispositionRecorder) Apply(_ context.Context, platform, account string, inputs []service.OutboxAckDispositionInput) (int, error) {
	r.calls++
	r.platform, r.account = platform, account
	r.inputs = append([]service.OutboxAckDispositionInput(nil), inputs...)
	if r.err != nil {
		return 0, r.err
	}
	return len(inputs), nil
}

func TestApplyAckDispositions_V1DeliveredMappedWithScope(t *testing.T) {
	rec := &ackDispositionRecorder{}
	h := NewBridgeIngestHandler(nil)
	h.SetOutboxAckDisposition(rec)

	h.applyAckDispositions(context.Background(), "douyin", "42",
		&BridgeOutboxAckRequest{MsgIDs: []string{"douyin-out-ack-1"}},
		&service.AckOutboundResult{AckedItemsCount: 1})

	if rec.calls != 1 || rec.platform != "douyin" || rec.account != "42" {
		t.Fatalf("ACK 必须带权威 scope 反查处置: calls=%d platform=%q account=%q", rec.calls, rec.platform, rec.account)
	}
	if len(rec.inputs) != 1 || rec.inputs[0].MsgID != "douyin-out-ack-1" || rec.inputs[0].Status != model.BridgeAckStatusDelivered {
		t.Fatalf("v1 缺省状态按 delivered 处理: %+v", rec.inputs)
	}
}

func TestApplyAckDispositions_V2OnlyDeliveredForwarded(t *testing.T) {
	rec := &ackDispositionRecorder{}
	h := NewBridgeIngestHandler(nil)
	h.SetOutboxAckDisposition(rec)

	h.applyAckDispositions(context.Background(), "douyin", "42", &BridgeOutboxAckRequest{
		Items: []BridgeOutboxAckItem{
			{MsgID: "out-delivered", ConversationID: "conv-1", Status: model.BridgeAckStatusDelivered},
			{MsgID: "out-failed", ConversationID: "conv-1", Status: model.BridgeAckStatusFailed},
			{MsgID: "out-unknown", ConversationID: "conv-1", Status: model.BridgeAckStatusUnknown},
			{MsgID: "out-default", ConversationID: "conv-2"},
		},
	}, &service.AckOutboundResult{})

	if len(rec.inputs) != 2 {
		t.Fatalf("只把真实 delivered ACK 交给处置台账: %+v", rec.inputs)
	}
	if rec.inputs[0].MsgID != "out-delivered" || rec.inputs[0].ConversationID != "conv-1" {
		t.Fatalf("v2 必须携带会话作用域: %+v", rec.inputs[0])
	}
	if rec.inputs[1].MsgID != "out-default" || rec.inputs[1].Status != model.BridgeAckStatusDelivered {
		t.Fatalf("v2 缺省状态按 delivered 处理: %+v", rec.inputs[1])
	}
}

func TestApplyAckDispositions_UnwiredAndFailedAckAreNoOp(t *testing.T) {
	h := NewBridgeIngestHandler(nil)
	// 未注入时不得 panic，也不得改变 ACK 返回。
	h.applyAckDispositions(context.Background(), "douyin", "42", &BridgeOutboxAckRequest{
		MsgIDs: []string{"out-1"}, Status: model.BridgeAckStatusDelivered,
	}, &service.AckOutboundResult{})

	rec := &ackDispositionRecorder{err: errors.New("scoped store unavailable")}
	h.SetOutboxAckDisposition(rec)
	// 处置推进失败只记日志，ACK 结果不被改写（本 helper 不返回错误）。
	h.applyAckDispositions(context.Background(), "douyin", "42", &BridgeOutboxAckRequest{
		MsgIDs: []string{"out-1"}, Status: model.BridgeAckStatusDelivered,
	}, &service.AckOutboundResult{})
	if rec.calls != 1 {
		t.Fatalf("失败也要留下调用记录: %d", rec.calls)
	}
}

// 2026-11-29 二轮复核：迟到 ACK 被 fenced 判 duplicate 时，hub 行未被翻转；
// 处置台账不得单独推进到 replied，否则「台账已回复、hub 仍 pending」会被再次下发。
func TestApplyAckDispositions_DuplicateAckDoesNotAdvanceDisposition(t *testing.T) {
	rec := &ackDispositionRecorder{}
	h := NewBridgeIngestHandler(nil)
	h.SetOutboxAckDisposition(rec)

	h.applyAckDispositions(context.Background(), "personal_wx", "10", &BridgeOutboxAckRequest{
		Items: []BridgeOutboxAckItem{
			{MsgID: "out-dup", ConversationID: "conv-1", Status: model.BridgeAckStatusDelivered},
			{MsgID: "out-acked", ConversationID: "conv-1", Status: model.BridgeAckStatusDelivered},
		},
	}, &service.AckOutboundResult{Items: []service.AckOutboundItem{
		{MsgID: "out-dup", Status: model.BridgeAckStatusDuplicate},
		{MsgID: "out-acked", Status: model.BridgeAckStatusAcked},
	}})

	if rec.calls != 1 {
		t.Fatalf("只应调用一次处置推进: %d", rec.calls)
	}
	if len(rec.inputs) != 1 || rec.inputs[0].MsgID != "out-acked" {
		t.Fatalf("duplicate 不得推进处置台账，只允许 acked: %+v", rec.inputs)
	}
}

// 全部 item 都是 duplicate 时，acked 集合为空，但 ack.Items 非空——
// 必须识别为「有逐项结果且无一 acked」，不得回落到不筛选。
func TestApplyAckDispositions_AllDuplicateIsNoOp(t *testing.T) {
	rec := &ackDispositionRecorder{}
	h := NewBridgeIngestHandler(nil)
	h.SetOutboxAckDisposition(rec)

	h.applyAckDispositions(context.Background(), "personal_wx", "10", &BridgeOutboxAckRequest{
		Items: []BridgeOutboxAckItem{
			{MsgID: "out-dup-1", ConversationID: "conv-1", Status: model.BridgeAckStatusDelivered},
			{MsgID: "out-dup-2", ConversationID: "conv-2", Status: model.BridgeAckStatusDelivered},
		},
	}, &service.AckOutboundResult{Items: []service.AckOutboundItem{
		{MsgID: "out-dup-1", Status: model.BridgeAckStatusDuplicate},
		{MsgID: "out-dup-2", Status: model.BridgeAckStatusDuplicate},
	}})

	if rec.calls != 0 {
		t.Fatalf("全部 duplicate 时不得调用处置推进: calls=%d inputs=%+v", rec.calls, rec.inputs)
	}
}
