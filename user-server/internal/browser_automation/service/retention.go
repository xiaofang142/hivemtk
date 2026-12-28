package service

import (
	"context"
	"os"
	"strconv"
	"time"

	"hivemtk-user/internal/browser_automation/repository"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
)

const (
	auditRetentionEnv     = "BROWSER_AUDIT_RETENTION_DAYS"
	auditRetentionDefault = 90
	cutoffSourceMaxLen    = 64
)

type AuditRetentionDaysFunc func(ctx context.Context) int

func AuditRetentionDaysFromEnv() int {
	v := os.Getenv(auditRetentionEnv)
	if v == "" {
		return auditRetentionDefault
	}
	n, err := strconv.Atoi(v)
	if err == nil && n >= 0 {
		return n
	}
	return auditRetentionDefault
}

func auditRetentionSource(days int) string {
	v := os.Getenv(auditRetentionEnv)
	if v == "" {
		return cutoffSourceLabel("default:" + strconv.Itoa(days))
	}
	if n, err := strconv.Atoi(v); err == nil && n >= 0 {
		return cutoffSourceLabel(auditRetentionEnv + "=" + v)
	}
	return cutoffSourceLabel(auditRetentionEnv + "=" + v + "(invalid," + strconv.Itoa(days) + ")")
}

func cutoffSourceLabel(s string) string {
	if len(s) <= cutoffSourceMaxLen {
		return s
	}
	r := []rune(s)
	if len(r) > cutoffSourceMaxLen {
		r = r[:cutoffSourceMaxLen]
	}
	return string(r)
}

func auditRetention() (days int, source string) {
	days = AuditRetentionDaysFromEnv()
	return days, auditRetentionSource(days)
}

func retentionEnabled(cmdLogRepo repository.BrowserCommandLogRepository, planRepo repository.BrowserLLMPlanRepository) bool {
	if cmdLogRepo == nil || planRepo == nil {
		return false
	}
	days, _ := auditRetention()
	return days > 0
}

func StartAuditRetention(ctx context.Context, cmdLogRepo repository.BrowserCommandLogRepository, planRepo repository.BrowserLLMPlanRepository, daysFn AuditRetentionDaysFunc) {
	if cmdLogRepo == nil || planRepo == nil {
		return
	}
	if daysFn == nil {
		daysFn = func(context.Context) int { return AuditRetentionDaysFromEnv() }
	}
	if AuditRetentionDaysFromEnv() < 0 {
		return
	}
	utils.SafeGo(ctx, "browser.retention.audit", func(ctx context.Context) {
		t := time.NewTicker(time.Hour)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				pruneAuditOnce(ctx, cmdLogRepo, planRepo, daysFn)
			}
		}
	})
}

func pruneAuditOnce(ctx context.Context, cmdLogRepo repository.BrowserCommandLogRepository, planRepo repository.BrowserLLMPlanRepository, daysFn AuditRetentionDaysFunc) {
	if daysFn == nil {
		daysFn = func(context.Context) int { return AuditRetentionDaysFromEnv() }
	}
	deleted, err := tenant.Fanout(ctx, nil, func(tctx context.Context, _ uint) (int64, error) {
		days := daysFn(tctx)
		if days < 0 {
			days = auditRetentionDefault
		}
		if days == 0 {
			return 0, nil
		}
		cutoff := time.Now().AddDate(0, 0, -days)
		return cmdLogRepo.PruneBefore(tctx, cutoff, auditRetentionSource(days))
	})
	if err != nil {
		logger.Warnf("[BrowserRetention] command_log 裁剪失败: %v", err)
	} else if deleted > 0 {
		logger.Infof("[BrowserRetention] command_log 裁剪完成: deleted=%d", deleted)
	}
	cleared, err := tenant.Fanout(ctx, nil, func(tctx context.Context, _ uint) (int64, error) {
		days := daysFn(tctx)
		if days < 0 {
			days = auditRetentionDefault
		}
		if days == 0 {
			return 0, nil
		}
		cutoff := time.Now().AddDate(0, 0, -days)
		return planRepo.PruneSnapshotText(tctx, cutoff)
	})
	if err != nil {
		logger.Warnf("[BrowserRetention] llm_plans 快照裁剪失败: %v", err)
	} else if cleared > 0 {
		logger.Infof("[BrowserRetention] llm_plans 清空旧快照文本 %d 行", cleared)
	}
}
