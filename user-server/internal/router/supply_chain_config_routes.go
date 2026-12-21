package router

import (
	"hivemtk-user/internal/controller"
	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func RegisterSupplyChainConfigRoutes(auth *gin.RouterGroup, database *gorm.DB) {
	configController := controller.NewSupplyChainConfigController(
		service.NewSupplyChainConfigService(repository.NewSupplyChainConfigRepositoryWithDB(database)),
	)
	group := auth.Group("/supply-chain/config", middleware.RequireAdminMiddleware())
	group.GET("/agents", configController.ListAgents)
	group.POST("/agents", configController.CreateAgent)
	group.PUT("/agents", configController.UpdateAgent)
	group.DELETE("/agents/:agent_id", configController.DeleteAgent)
	group.GET("/bindings", configController.ListBindings)
	group.PUT("/bindings", configController.UpdateBinding)
	group.PUT("/account-bindings", configController.SaveAccountBinding)
	group.GET("/bindings/preview", configController.PreviewBinding)
}
