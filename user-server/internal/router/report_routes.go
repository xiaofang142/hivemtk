package router

import (
	"context"

	"hivemtk-user/internal/controller"
	"hivemtk-user/internal/pkg/cron"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func SetupReportRoutes(auth *gin.RouterGroup, gormDB *gorm.DB) {
	reportSvc := service.NewReportService(repository.NewLLMUsageReportRepository(gormDB))
	reportCtrl := controller.NewReportController(reportSvc)

	auth.GET("/reports/llm/overview", reportCtrl.GetOverview)
	auth.GET("/reports/llm/timeseries", reportCtrl.GetTimeseries)
	auth.GET("/reports/llm/breakdown", reportCtrl.GetBreakdown)
	auth.GET("/reports/llm/errors", reportCtrl.GetErrors)

	sharedUsage := service.NewSharedKeyUsageReporter(repository.NewSharedKeyUsageRepository(gormDB))
	mgr := cron.GetTaskManager()
	scanCtx := tenant.WithSystemScope(context.Background())
	runAgg := func(name string, fn func(context.Context) error) {
		if err := fn(scanCtx); err != nil {
			logger.Errorf("[Report] %s failed: %v", name, err)
		}
	}
	if _, err := mgr.AddTask("30 */5 * * * *", func() {
		runAgg("SyncSharedKeyUsage", sharedUsage.Sync)
	}); err != nil {
		logger.Errorf("[Report] register SyncSharedKeyUsage task failed: %v", err)
	}
	if _, err := mgr.AddTask("0 */5 * * * *", func() {
		runAgg("AggregateRecent", reportSvc.AggregateRecent)
	}); err != nil {
		logger.Errorf("[Report] register AggregateRecent task failed: %v", err)
	}
	if _, err := mgr.AddTask("0 10 0 * * *", func() {
		runAgg("RunDailyRecalc", reportSvc.RunDailyRecalc)
	}); err != nil {
		logger.Errorf("[Report] register RunDailyRecalc task failed: %v", err)
	}
}
