package service

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/model"
)

func TestWebhookIngestAckMatrix(t *testing.T) {
	cases := []struct {
		name   string
		result ReceiveResult
		want   string
	}{
		{"accepted", ReceiveResult{Accepted: true, EventID: "e1"}, WebhookIngestAckAccepted},
		{"duplicate", ReceiveResult{Accepted: true, Duplicate: true, EventID: "e2"}, WebhookIngestAckDuplicate},
		{"rate limited", ReceiveResult{Reason: "rate limited", RateLimit: true, EventID: "e3"}, WebhookIngestAckRetry},
		{"queue full", ReceiveResult{Reason: "queue full", QueueFull: true, EventID: "e4"}, WebhookIngestAckRetry},
		{"verify failed", ReceiveResult{Reason: "signature mismatch", VerifyFail: true, EventID: "e5"}, WebhookIngestAckRejected},
		{"persist error", ReceiveResult{Reason: "persist error", EventID: "e6"}, WebhookIngestAckRejected},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := tc.result
			r.Ack.fillFromResult(&r)
			if r.Ack.Status != tc.want {
				t.Errorf("ack status=%q，期望 %q", r.Ack.Status, tc.want)
			}
			if r.Ack.EventID != r.EventID {
				t.Errorf("ack event_id=%q，期望 %q", r.Ack.EventID, r.EventID)
			}
		})
	}
}

type stubIngressPipeline struct {
	called int
	err    error
}

func (p *stubIngressPipeline) HandleIngressMessage(_ context.Context, _ *model.MessageEvent) error {
	p.called++
	return p.err
}

func TestWebhookIngressPipelineInjection(t *testing.T) {
	s := &WebhookService{}
	stub := &stubIngressPipeline{}
	s.SetIngressPipeline(stub)
	err := s.ingressHandler(context.Background()).HandleIngressMessage(context.Background(), &model.MessageEvent{})
	if err != nil {
		t.Fatalf("pipeline 调用失败: %v", err)
	}
	if stub.called != 1 {
		t.Fatalf("pipeline 调用次数=%d，期望 1", stub.called)
	}

	stub.err = errors.New("synthetic pipeline failure")
	if err := s.ingressHandler(context.Background()).HandleIngressMessage(context.Background(), &model.MessageEvent{}); err == nil {
		t.Error("pipeline 错误必须向上传播（门禁/落库失败不能被静默吞掉）")
	}
}
