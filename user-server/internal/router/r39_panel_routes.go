package router

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"hivemtk-user/internal/controller"
	"hivemtk-user/internal/middleware"
	opssvc "hivemtk-user/internal/ops/service"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"
)

func setupR39PanelRoutes(auth *gin.RouterGroup, db *gorm.DB) {
	kbTplSvc := service.NewKbTemplateService(
		repository.NewKbTemplateRepository(),
		service.NewKnowledgeBaseServiceWithRepos(
			repository.NewKnowledgeBaseRepository(db),
			repository.NewAgentKBBindingRepository(db),
			repository.NewKBItemBindingRepository(db)))
	kbTpl := controller.NewKbTemplateController(kbTplSvc)

	auth.GET("/kb-templates", kbTpl.ListKbTemplates)
	auth.GET("/kb-templates/:id", kbTpl.GetKbTemplate)
	auth.POST("/kb-templates/:id/apply", kbTpl.ApplyKbTemplate)
	auth.POST("/kb-templates/:id/rate", kbTpl.RateKbTemplate)

	kbAdmin := auth.Group("/kb-templates", middleware.AdminAuthMiddleware())
	kbAdmin.POST("", kbTpl.CreateKbTemplate)
	kbAdmin.PUT("/:id", kbTpl.UpdateKbTemplate)
	kbAdmin.DELETE("/:id", kbTpl.DeleteKbTemplate)

	dashTplSvc := service.NewDashboardTemplateService(
		repository.NewDashboardTemplateRepository(),
		opssvc.NewDashboardScreenService())
	dashTpl := controller.NewDashboardTemplateController(dashTplSvc)

	auth.GET("/dashboard-templates", dashTpl.ListDashboardTemplates)
	auth.GET("/dashboard-templates/:id", dashTpl.GetDashboardTemplate)
	auth.POST("/dashboard-templates/:id/rate", dashTpl.RateDashboardTemplate)

	dashAdmin := auth.Group("/dashboard-templates", middleware.AdminAuthMiddleware())
	dashAdmin.POST("", dashTpl.CreateDashboardTemplate)
	dashAdmin.PUT("/:id", dashTpl.UpdateDashboardTemplate)
	dashAdmin.DELETE("/:id", dashTpl.DeleteDashboardTemplate)
	dashAdmin.POST("/:id/publish", dashTpl.PublishDashboardTemplate)
	dashAdmin.POST("/publish-from-screen", dashTpl.PublishScreenAsTemplate)
	dashAdmin.POST("/:id/clone", dashTpl.CloneDashboardTemplate)
}
