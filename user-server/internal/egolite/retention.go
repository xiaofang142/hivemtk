package egolite

import (
	"context"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

func RetentionSweep(ctx context.Context, db *gorm.DB, keepDays int) (int64, error) {
	if keepDays <= 0 {
		return 0, nil
	}
	cutoff := time.Now().UTC().Add(-time.Duration(keepDays) * 24 * time.Hour)
	const batchSize = 2000
	scoped := db.WithContext(ctx).Model(&model.EgoliteRound{}).
		Where("observation IS NOT NULL AND created_at < ?", cutoff)
	if tenantID, ok := tenant.FromContext(ctx); ok && tenantID > 0 {
		scoped = scoped.Where("tenant_id = ?", tenantID)
	}
	var total int64
	for {
		res := scoped.Session(&gorm.Session{}).
			Where("id IN (?)", db.WithContext(ctx).Model(&model.EgoliteRound{}).
				Select("id").
				Where("observation IS NOT NULL AND created_at < ?", cutoff).
				Scopes(func(q *gorm.DB) *gorm.DB {
					if tenantID, ok := tenant.FromContext(ctx); ok && tenantID > 0 {
						return q.Where("tenant_id = ?", tenantID)
					}
					return q
				}).
				Order("id ASC").Limit(batchSize)).
			UpdateColumn("observation", gorm.Expr("NULL"))
		if res.Error != nil {
			return total, res.Error
		}
		total += res.RowsAffected
		if res.RowsAffected < batchSize {
			return total, nil
		}
	}
}

func ObserveRetentionDays(ctx context.Context, db *gorm.DB) int {
	var v string
	err := db.WithContext(ctx).Model(&model.ConfigParam{}).
		Select("param_value").
		Where("param_group = ? AND key = ?", "egolite", "observation_retention_days").
		Limit(1).
		Scan(&v).Error
	if err != nil || v == "" {
		return 30
	}
	n := 0
	for _, r := range v {
		if r < '0' || r > '9' {
			return 30
		}
		n = n*10 + int(r-'0')
	}
	return n
}
