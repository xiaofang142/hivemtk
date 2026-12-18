package router

import (
	"hivemtk-user/internal/controller"
	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func RegisterSupplyChainNotificationTemplateRoutes(auth *gin.RouterGroup, database *gorm.DB) {
	adminRepository := repository.NewSupplyChainConfigRepositoryWithDB(database)
	templateController := controller.NewSupplyChainNotificationTemplateController(
		service.NewSupplyChainNotificationTemplateService(repository.NewSupplyChainNotificationTemplateRepositoryWithDB(database), adminRepository),
	)
	group := auth.Group("/supply-chain/notification-templates", middleware.RequireAdminMiddleware())
	group.GET("", templateController.List)
	group.POST("", templateController.Create)
	group.POST("/publish", templateController.Publish)
	group.POST("/rollback", templateController.Rollback)
	group.POST("/disable", templateController.Disable)
	group.POST("/preview", templateController.Preview)
}
