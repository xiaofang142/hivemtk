package router

import (
	"hivemtk-user/internal/controller"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func RegisterSupplyChainNotificationDetailRoutes(auth *gin.RouterGroup, database *gorm.DB) {
	detailController := controller.NewSupplyChainNotificationDetailController(
		service.NewSupplyChainNotificationDetailService(repository.NewSupplyChainNotificationDetailRepositoryWithDB(database), newSupplyChainNotificationDetailAuthorizer(database)),
	)
	auth.GET("/supply-chain/notifications/:notification_id/recipients/:recipient_id", detailController.Read)
}
