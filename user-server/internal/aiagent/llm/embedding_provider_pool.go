package llm

import (
	"context"
	"errors"
	"strings"
	"time"

	"hivemtk-user/internal/aiagent/providerpool"
)

func (s *EmbeddingService) callProviderWithAccount(ctx context.Context, cfg *EmbeddingConfig, texts []string) ([][]float32, error) {
	if cfg.providerPool == nil {
		return s.callProvider(ctx, cfg, texts)
	}
	timeout := time.Duration(cfg.RequestTimeout) * time.Second
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	account, release, err := waitForEmbeddingAccount(ctx, cfg.providerPool)
	if err != nil {
		return nil, err
	}
	selected := *cfg
	selected.APIKey = account.APIKey
	selected.Model = strings.TrimSpace(account.Model)
	selected.Protocol = strings.ToLower(strings.TrimSpace(account.Protocol))
	selected.RequestDimensions = account.Dimensions
	candidates := s.baseURLCandidates(strings.TrimSpace(account.BaseURL))
	for index, baseURL := range candidates {
		if index > 0 {
			accountPool := providerpool.New([]EmbeddingProviderAccount{account}, s.accountLimiter, "embedding")
			_, release, err = waitForEmbeddingAccount(ctx, accountPool)
			if err != nil {
				return nil, err
			}
		}
		selected.BaseURL = baseURL
		vectors, requestErr := s.callProvider(ctx, &selected, texts)
		release()
		if requestErr == nil {
			return vectors, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if index == len(candidates)-1 || !isConnError(requestErr) {
			return nil, requestErr
		}
	}
	return nil, errors.New("embedding 账号没有可用候选地址")
}

func waitForEmbeddingAccount(ctx context.Context, pool *providerpool.Pool[EmbeddingProviderAccount]) (EmbeddingProviderAccount, func(), error) {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return EmbeddingProviderAccount{}, nil, err
		}
		account, release, err := pool.Acquire(ctx)
		if err == nil {
			return account, release, nil
		}
		select {
		case <-ctx.Done():
			return EmbeddingProviderAccount{}, nil, ctx.Err()
		case <-ticker.C:
		}
	}
}
