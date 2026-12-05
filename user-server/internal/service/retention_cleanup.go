package service

import (
	"context"
	"fmt"
	"time"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

type RetentionSpec struct {
	Table       string
	Model       any
	TimeCol     string
	Days        func(ctx context.Context) int
	DefaultDays int
}

type RetentionTableResult struct {
	Table   string
	Deleted int64
	Skipped string
	Err     error
}

type RetentionCleaner struct {
	repo       *repository.RetentionCleanupRepo
	specs      []RetentionSpec
	nowFn      func() time.Time
	batchLimit int
}

const retentionBatchLimit = 1000

func NewRetentionCleaner(repo *repository.RetentionCleanupRepo, specs []RetentionSpec) *RetentionCleaner {
	return &RetentionCleaner{
		repo:       repo,
		specs:      specs,
		nowFn:      time.Now,
		batchLimit: retentionBatchLimit,
	}
}

func (c *RetentionCleaner) RunOnce(ctx context.Context) []RetentionTableResult {
	if c == nil || c.repo == nil || len(c.specs) == 0 {
		return nil
	}
	out := make([]RetentionTableResult, 0, len(c.specs))
	for _, spec := range c.specs {
		out = append(out, c.cleanOne(ctx, spec))
	}
	return out
}

func (c *RetentionCleaner) cleanOne(ctx context.Context, spec RetentionSpec) RetentionTableResult {
	res := RetentionTableResult{Table: spec.Table}
	if spec.Model == nil || spec.TimeCol == "" {
		res.Skipped = "spec 缺 Model/TimeCol，跳过"
		return res
	}
	if spec.Days == nil {
		res.Skipped = "spec 缺 Days 读取函数，跳过"
		return res
	}
	deleted, err := tenant.Fanout(ctx, nil, func(tenantCtx context.Context, tenantID uint) (int64, error) {
		if err := tenantCtx.Err(); err != nil {
			return 0, err
		}
		boundTenantID, bound := tenant.FromContext(tenantCtx)
		if tenantID == 0 || !bound || boundTenantID != tenantID || tenant.IsSystemScope(tenantCtx) {
			return 0, fmt.Errorf("retention %s requires an isolated tenant context", spec.Table)
		}
		days := spec.Days(tenantCtx)
		if days <= 0 {
			days = spec.DefaultDays
			if days <= 0 {
				return 0, fmt.Errorf("retention %s tenant %d has no positive retention window", spec.Table, tenantID)
			}
			logger.Warnf("[retention_cleanup] %s 租户 %d 保留天数参数非法(<=0)，回落兜底 %d 天",
				spec.Table, tenantID, days)
		}
		cutoff := c.nowFn().AddDate(0, 0, -days)
		var total int64
		for {
			if err := tenantCtx.Err(); err != nil {
				return total, err
			}
			n, derr := c.repo.DeleteBeforeBatch(tenantCtx, spec.Model, spec.TimeCol, cutoff, c.batchLimit)
			if derr != nil {
				return total, derr
			}
			total += n
			if n < int64(c.batchLimit) {
				break
			}
		}
		return total, nil
	})
	if err != nil {
		res.Err = err
		return res
	}
	res.Deleted = deleted
	if deleted > 0 {
		logger.Infof("[retention_cleanup] %s 按租户保留窗口删除 %d 行", spec.Table, deleted)
	}
	return res
}
