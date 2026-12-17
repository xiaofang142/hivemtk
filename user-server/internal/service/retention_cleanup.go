package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

type RetentionSpec struct {
	Table                     string
	Model                     any
	TimeCol                   string
	Days                      func(ctx context.Context) int
	DefaultDays               int
	AutomaticDeletionApproved bool
	Enabled                   func(ctx context.Context) bool
	DryRun                    func(ctx context.Context) bool
	Count                     func(ctx context.Context, cutoff time.Time) (int64, error)
	Delete                    func(ctx context.Context, cutoff time.Time, batchLimit int) (int64, error)
}

type RetentionTableResult struct {
	Table   string
	Deleted int64
	Matched int64
	Skipped string
	Err     error
}

type RetentionCleaner struct {
	repo       *repository.RetentionCleanupRepo
	specs      []RetentionSpec
	nowFn      func() time.Time
	batchLimit int
	maxRows    int
}

const (
	retentionBatchLimit    = 1000
	retentionMaxRowsPerRun = 50000
)

func NewRetentionCleaner(repo *repository.RetentionCleanupRepo, specs []RetentionSpec) *RetentionCleaner {
	return &RetentionCleaner{
		repo:       repo,
		specs:      specs,
		nowFn:      time.Now,
		batchLimit: retentionBatchLimit,
		maxRows:    retentionMaxRowsPerRun,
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
	if !spec.AutomaticDeletionApproved {
		res.Skipped = "未获明确业务准删契约，保留历史记录"
		return res
	}
	if c.repo == nil && spec.Delete == nil {
		res.Skipped = "spec 缺删除实现，跳过"
		return res
	}
	budget := c.maxRows
	_, err := tenant.Fanout(ctx, nil, func(tenantCtx context.Context, tenantID uint) (total int64, tenantErr error) {
		dryRun := false
		defer func() {
			if dryRun {
				res.Matched += total
			} else {
				res.Deleted += total
			}
			if tenantErr != nil {
				res.Err = errors.Join(res.Err, fmt.Errorf("retention %s tenant %d: %w", spec.Table, tenantID, tenantErr))
			}
		}()
		if err := tenantCtx.Err(); err != nil {
			return 0, err
		}
		boundTenantID, bound := tenant.FromContext(tenantCtx)
		if tenantID == 0 || !bound || boundTenantID != tenantID || tenant.IsSystemScope(tenantCtx) {
			return 0, fmt.Errorf("retention %s requires an isolated tenant context", spec.Table)
		}
		if spec.Enabled != nil && !spec.Enabled(tenantCtx) {
			res.Skipped = "按租户关闭"
			return 0, nil
		}
		dryRun = spec.DryRun != nil && spec.DryRun(tenantCtx)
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
		if dryRun {
			if spec.Count == nil {
				return 0, errors.New("retention: dry-run requires a counter")
			}
			return spec.Count(tenantCtx, cutoff)
		}
		for budget > 0 {
			if err := tenantCtx.Err(); err != nil {
				return total, err
			}
			batch := c.batchLimit
			if c.maxRows > 0 && batch > budget {
				batch = budget
			}
			var n int64
			var derr error
			if spec.Delete != nil {
				n, derr = spec.Delete(tenantCtx, cutoff, batch)
			} else {
				n, derr = c.repo.DeleteBeforeBatch(tenantCtx, spec.Model, spec.TimeCol, cutoff, batch)
			}
			if derr != nil {
				return total, derr
			}
			total += n
			budget -= int(n)
			if n < int64(batch) {
				break
			}
		}
		return total, nil
	})
	res.Err = errors.Join(res.Err, err)
	if res.Deleted > 0 {
		logger.Infof("[retention_cleanup] %s 按租户保留窗口删除 %d 行", spec.Table, res.Deleted)
	}
	if res.Matched > 0 {
		logger.Infof("[retention_cleanup] %s dry-run 命中 %d 行（未删除）", spec.Table, res.Matched)
	}
	return res
}
