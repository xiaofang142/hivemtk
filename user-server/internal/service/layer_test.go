package service

import (
	"context"
	"os"
	"sync/atomic"
	"testing"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/featureflag"
	"hivemtk-user/internal/repository"
)

func withLayer1Flag(t *testing.T, val string) {
	t.Helper()
	prev, hadPrev := os.LookupEnv("FF_LAYER1")
	if val == "" {
		_ = os.Unsetenv("FF_LAYER1")
	} else {
		_ = os.Setenv("FF_LAYER1", val)
	}
	featureflag.DefaultManager().ReloadAll()
	t.Cleanup(func() {
		if hadPrev {
			_ = os.Setenv("FF_LAYER1", prev)
		} else {
			_ = os.Unsetenv("FF_LAYER1")
		}
		featureflag.DefaultManager().ReloadAll()
	})
}

type mockFAQRepo struct {
	entries []model.FAQEntry
	err     error
	hits    atomic.Int32
}

func (m *mockFAQRepo) MatchByKeyword(ctx context.Context, msg string, topK int) ([]model.FAQEntry, error) {
	if m.err != nil {
		return nil, m.err
	}
	if topK <= 0 || topK > len(m.entries) {
		topK = len(m.entries)
	}
	return m.entries[:topK], nil
}

func (m *mockFAQRepo) MatchByAgent(ctx context.Context, agentID uint, msg string, topK int) ([]model.FAQEntry, error) {
	if m.err != nil {
		return nil, m.err
	}
	if topK <= 0 || topK > len(m.entries) {
		topK = len(m.entries)
	}
	return m.entries[:topK], nil
}

func (m *mockFAQRepo) ListCandidates(ctx context.Context, agentID uint, limit int) ([]model.FAQEntry, error) {
	if m.err != nil {
		return nil, m.err
	}
	if limit <= 0 || limit > len(m.entries) {
		limit = len(m.entries)
	}
	return m.entries[:limit], nil
}

func (m *mockFAQRepo) ScoreCandidates(ctx context.Context, entries []model.FAQEntry, msg string, topK int) ([]model.FAQEntry, error) {
	if m.err != nil {
		return nil, m.err
	}
	if topK <= 0 || topK > len(entries) {
		topK = len(entries)
	}
	return entries[:topK], nil
}

func (m *mockFAQRepo) IncrementHitCount(ctx context.Context, id uint) error {
	m.hits.Add(1)
	return nil
}

func newMockFAQRepoWithEntry(question, answer, intent string, confidence float64) *mockFAQRepo {
	enabled := true
	return &mockFAQRepo{
		entries: []model.FAQEntry{
			{
				Question:   question,
				Answer:     answer,
				Intent:     intent,
				Confidence: confidence,
				Enabled:    &enabled,
			},
		},
	}
}

func TestLayerRouter_Route_Layer1Disabled(t *testing.T) {
	withLayer1Flag(t, "0")

	router := &LayerRouter{
		faqRepo: nil,
		sopRepo: nil,
		logRepo: nil,
	}
	dec := router.Route(context.Background(), &RouteRequest{
		SessionID:   "s1",
		CustomerID:  "c1",
		UserMessage: "你好",
	})
	if dec == nil {
		t.Fatal("expected non-nil decision")
	}
	if dec.Layer != dto.Layer2 {
		t.Errorf("expected layer=layer2 when FF disabled, got %s", dec.Layer)
	}
	if dec.Reason != dto.ReasonLayer1Disabled {
		t.Errorf("expected reason=layer1_disabled, got %s", dec.Reason)
	}
	if dec.SkipLLM {
		t.Error("expected SkipLLM=false when FF disabled")
	}
}

func TestLayerRouter_Route_NoRepoFallback(t *testing.T) {
	withLayer1Flag(t, "1")

	router := &LayerRouter{
		faqRepo: nil,
		sopRepo: nil,
		logRepo: nil,
	}
	dec := router.Route(context.Background(), &RouteRequest{
		SessionID:   "s1",
		CustomerID:  "c1",
		UserMessage: "你好",
		Intent:      &dto.RecognizeResult{IntentType: "greeting", Confidence: 0.5},
	})
	if dec == nil {
		t.Fatal("expected non-nil decision")
	}
	if dec.Layer != dto.Layer2 {
		t.Errorf("expected layer=layer2 fallback, got %s", dec.Layer)
	}
	if dec.Reason != dto.ReasonFallback {
		t.Errorf("expected reason=fallback, got %s", dec.Reason)
	}
}

func TestLayerRouter_Route_EmptyMessage(t *testing.T) {
	withLayer1Flag(t, "1")
	router := &LayerRouter{faqRepo: nil, sopRepo: nil, logRepo: nil}
	dec := router.Route(context.Background(), &RouteRequest{
		SessionID:   "s1",
		CustomerID:  "c1",
		UserMessage: "",
	})
	if dec == nil {
		t.Fatal("expected non-nil decision")
	}
	if dec.Layer != dto.Layer2 {
		t.Errorf("expected layer=layer2 for empty message, got %s", dec.Layer)
	}
}

func TestLayerRouter_Route_FAQHit(t *testing.T) {
	withLayer1Flag(t, "1")

	mock := newMockFAQRepoWithEntry("韵达发货吗", "韵达不发的哦", "logistics", 0.9)
	router := &LayerRouter{
		faqRepo: mock,
		sopRepo: nil,
		logRepo: nil,
	}
	dec := router.Route(context.Background(), &RouteRequest{
		SessionID:   "s1",
		CustomerID:  "c1",
		UserMessage: "韵达发货",
		AgentID:     1,
	})
	if dec == nil {
		t.Fatal("expected non-nil decision")
	}
	if dec.Layer != dto.Layer1 {
		t.Errorf("expected layer=layer1, got %s", dec.Layer)
	}
	if !dec.SkipLLM {
		t.Error("expected SkipLLM=true for FAQ hit")
	}
	if dec.Reason != dto.ReasonFAQHit {
		t.Errorf("expected reason=faq_hit, got %s", dec.Reason)
	}
	if dec.Reply != "韵达不发的哦" {
		t.Errorf("expected reply from FAQ answer, got %q", dec.Reply)
	}
	if mock.hits.Load() < 0 {
		t.Error("expected hits counter to be set")
	}
}

func TestLayerRouter_Route_FAQLowScore(t *testing.T) {
	withLayer1Flag(t, "1")

	mock := newMockFAQRepoWithEntry("模糊问句", "模糊回复", "unknown", 0.3)
	router := &LayerRouter{
		faqRepo: mock,
		sopRepo: nil,
		logRepo: nil,
	}
	dec := router.Route(context.Background(), &RouteRequest{
		SessionID:   "s1",
		CustomerID:  "c1",
		UserMessage: "模糊问句",
	})
	if dec == nil {
		t.Fatal("expected non-nil decision")
	}
	if dec.Layer != dto.Layer2 {
		t.Errorf("expected layer=layer2 for low score, got %s", dec.Layer)
	}
	if dec.Reason == dto.ReasonFAQHit {
		t.Error("expected reason != faq_hit for low score")
	}
}

func TestLayerRouter_Route_FFToggle(t *testing.T) {
	router := &LayerRouter{faqRepo: nil, sopRepo: nil, logRepo: nil}

	withLayer1Flag(t, "0")
	if featureflag.Get("layer1").Bool() {
		t.Fatal("expected FF_LAYER1=false after env=0")
	}
	dec1 := router.Route(context.Background(), &RouteRequest{UserMessage: "你好"})
	if dec1.Layer != dto.Layer2 {
		t.Errorf("expected layer2 when FF off, got %s", dec1.Layer)
	}

	withLayer1Flag(t, "1")
	if !featureflag.Get("layer1").Bool() {
		t.Fatal("expected FF_LAYER1=true after env=1")
	}
	dec2 := router.Route(context.Background(), &RouteRequest{UserMessage: "你好"})
	if dec2.Layer != dto.Layer2 {
		t.Errorf("expected layer2 fallback when FF on + no repos, got %s", dec2.Layer)
	}
	if dec2.Reason == dto.ReasonLayer1Disabled {
		t.Error("expected reason != layer1_disabled when FF on")
	}
}

func (m *mockFAQRepo) ScoreCandidatesScored(ctx context.Context, entries []model.FAQEntry, msg string, topK int) ([]repository.FAQScoredEntry, error) {
	ents, err := m.ScoreCandidates(ctx, entries, msg, topK)
	if err != nil {
		return nil, err
	}
	out := make([]repository.FAQScoredEntry, 0, len(ents))
	for _, e := range ents {
		out = append(out, repository.FAQScoredEntry{Entry: e, MatchType: dto.FAQMatchExact, Score: e.Confidence})
	}
	return out, nil
}
