package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/dto"
)

func TestT07_ExtractConfidenceNilAgg(t *testing.T) {
	o := NewSmartCSOrchestrator(nil, nil, nil)
	resp := &SalesResponse{Reply: "您好", Polished: true, Audited: true}
	got, dec := o.extractConfidenceWithIncoming(context.Background(), resp, "s1", "在吗", nil, 0)

	if got < 0.74 || got > 0.76 {
		t.Errorf("nil agg 应回退启发式 0.75, got %v", got)
	}
	if dec != nil {
		t.Errorf("nil agg 走启发式路径不该有决策，得到 %+v", dec)
	}
}

func TestT07_FallbackPassthroughIntent(t *testing.T) {
	o := NewSmartCSOrchestrator(nil, nil, nil)
	resp := &SalesResponse{Intent: &dto.RecognizeResult{IntentType: "price_inquiry", Confidence: 0.83}}
	if got := o.fallbackConfidence(resp); got != 0.83 {
		t.Errorf("Intent.Confidence>0 应透传 0.83, got %v", got)
	}
}
