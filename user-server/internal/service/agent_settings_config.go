package service

import (
	"context"
	"encoding/json"

	"hivemtk-user/internal/repository"
)

const (
	kvAgentSettings = "agent.settings"
)

type AgentSettingsConfig struct {
	MaxTools          int      `json:"max_tools"`
	MaxLoopIterations int      `json:"max_loop_iterations"`
	DisabledTools     []string `json:"disabled_tools,omitempty"`
}

func DefaultAgentSettingsConfig() *AgentSettingsConfig {
	return &AgentSettingsConfig{
		MaxTools:          agentLoopMaxTools,
		MaxLoopIterations: agentLoopMaxIterations,
	}
}

func LoadAgentSettingsConfig(ctx context.Context) (*AgentSettingsConfig, error) {
	cfg := DefaultAgentSettingsConfig()
	repo := repository.NewSystemConfigKVRepository()
	raw, err := repo.Get(ctx, kvAgentSettings)
	if err != nil {
		return cfg, err
	}
	if raw == "" {
		return cfg, nil
	}
	if err := json.Unmarshal([]byte(raw), cfg); err != nil {
		return cfg, err
	}
	return cfg, nil
}

func SaveAgentSettingsConfig(ctx context.Context, cfg *AgentSettingsConfig) error {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	repo := repository.NewSystemConfigKVRepository()
	_, err = repo.Upsert(ctx, kvAgentSettings, string(raw))
	return err
}
