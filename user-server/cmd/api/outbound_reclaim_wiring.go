package main

import (
	"context"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"gorm.io/gorm"
)

const outboundReclaimInterval = 2 * time.Minute

func startTenantScopedOutboundReclaim(gormDB *gorm.DB) {
	if gormDB == nil {
		service.ReportOutboundReclaimDisabled()
		return
	}

	scanCtx := tenant.WithSystemScope(context.Background())
	var tenantIDs []uint
	if err := gormDB.WithContext(scanCtx).
		Model(&model.ChannelAccount{}).
		Where("identify_code <> ''").
		Distinct("tenant_id").
		Pluck("tenant_id", &tenantIDs).Error; err != nil {
		logger.Warnf("[OutboundReclaim] 租户清单读取失败，保持 disabled: %v", err)
		service.ReportOutboundReclaimDisabled()
		return
	}
	if len(tenantIDs) == 0 {
		service.ReportOutboundReclaimDisabled()
		return
	}

	task := service.NewOutboundReclaimTask(
		repository.NewMessageHubRepositoryWithDB(gormDB),
		service.NewBridgeAccountOutboundAuthorizerWithRepositories(
			repository.NewChannelAccountRepositoryWithDB(gormDB),
			repository.NewChannelRepositoryWithDB(gormDB),
		),
	)
	utils.SafeGo(context.Background(), "outbound_reclaim.loop", func(ctx context.Context) {
		ticker := time.NewTicker(outboundReclaimInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				runOutboundReclaimForTenants(task, tenantIDs)
			}
		}
	})
	logger.Infof("[OutboundReclaim] 已装配租户级出站回收: tenants=%d interval=%s", len(tenantIDs), outboundReclaimInterval)
}

func runOutboundReclaimForTenants(task *service.OutboundReclaimTask, tenantIDs []uint) {
	for _, tenantID := range tenantIDs {
		if tenantID == 0 {
			continue
		}
		ctx := tenant.WithTenantID(context.Background(), tenantID)
		reclaimed, exhausted, aged, err := task.RunOnce(ctx)
		if err != nil {
			logger.Warnf("[OutboundReclaim] 租户 %d 巡检失败: %v", tenantID, err)
			continue
		}
		if reclaimed+exhausted+aged > 0 {
			logger.Infof("[OutboundReclaim] 租户 %d 巡检: reclaimed=%d exhausted=%d aged=%d",
				tenantID, reclaimed, exhausted, aged)
		}
	}
}
