package trace_learning

import (
	"context"

	"hivemtk-user/internal/aiagent/llm"
)

type Config struct {
	Scenario      llm.DispatchScenario
	BadThreshold  int
	GoodThreshold int
	Decay         float64
	Boost         float64
	MinWeight     float64
	MaxWeight     float64
	MeanReversion float64
	BatchSize     int
	Concurrency   int
	SinceHours    int
	Industry      string
}

func DefaultConfig() Config {
	return Config{
		Scenario:      llm.ScenarioHighQuality,
		BadThreshold:  60,
		GoodThreshold: 85,
		Decay:         0.85,
		Boost:         1.12,
		MinWeight:     0.1,
		MaxWeight:     3.0,
		MeanReversion: 0.1,
		BatchSize:     200,
		Concurrency:   4,
		SinceHours:    0,
	}
}

func (c Config) getMeanReversion() float64 {
	if c.MeanReversion > 0 {
		return c.MeanReversion
	}
	return 0.1
}

type EvalResult struct {
	Score      int                `json:"score"`
	Dimensions map[string]float64 `json:"dimensions"`
	Reason     string             `json:"reason"`
	Bad        bool               `json:"bad"`
	Raw        string             `json:"-"`
}

type AggregatedTrace struct {
	TraceID          string
	ConversationID   string
	Channel          string
	Query            string
	Reply            string
	RecalledChunkIDs []string
	HasAbnormal      bool
}

var global *Service

func SetGlobal(s *Service) { global = s }

func Global() *Service { return global }

func ensureCtx(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}
