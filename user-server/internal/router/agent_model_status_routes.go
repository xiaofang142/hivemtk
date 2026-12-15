package router

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/app"
	"hivemtk-user/internal/controller"
	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"
)

func setupAgentModelStatusRoutes(auth *gin.RouterGroup, db *gorm.DB) {
	dispatcher := app.GetGlobalDispatcher()
	if dispatcher == nil {
		dispatcher = llm.GetGlobalDispatcher()
	}
	statusService := service.NewAgentModelStatusService(
		repository.NewModelDispatchOutcomeRepositoryWithDB(db), dispatcher,
		service.NewCustomerPermissionService().Resolve,
	)
	statusController := controller.NewAgentModelStatusController(statusService)
	admin := auth.Group("/agent-quality/accounts", middleware.AdminAuthMiddleware())
	admin.GET("/:account_id/model-status", statusController.Status)
}
