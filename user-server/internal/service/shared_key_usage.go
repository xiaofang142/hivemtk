package service

import (
	"context"
	"net/http"
	"time"

	"hivemtk-user/internal/config"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/platform"
	"hivemtk-user/internal/repository"
)

type SharedKeyUsageReporter struct {
	repo             *repository.SharedKeyUsageRepository
	lastBackfillDate string
}

func NewSharedKeyUsageReporter(repo *repository.SharedKeyUsageRepository) *SharedKeyUsageReporter {
	return &SharedKeyUsageReporter{repo: repo}
}

func (r *SharedKeyUsageReporter) Sync(ctx context.Context) error {
	if !tenant.IsMultiTenant() || !config.PlatformEnabled() {
		return nil
	}
	merchantKey := platform.GetMerchantKey()
	if merchantKey == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	now := time.Now().In(time.FixedZone("CST", 8*3600))
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	from := today.AddDate(0, 0, -1)
	if r.lastBackfillDate != today.Format(time.DateOnly) {
		from = today.AddDate(0, 0, -29)
	}
	rows, err := r.repo.Daily(ctx, from, now)
	if err != nil {
		return err
	}
	client := platform.NewPlatformClient(merchantKey)
	for start := 0; start < len(rows); start += 200 {
		batch := map[string][]repository.DailySharedKeyUsage{"rows": rows[start:min(start+200, len(rows))]}
		if err := client.DoContext(ctx, http.MethodPost, "/merchant-api/llm/shared-usage", batch, nil); err != nil {
			return err
		}
	}
	r.lastBackfillDate = today.Format(time.DateOnly)
	return nil
}
