package router

import (
	"hivemtk-user/internal/controller"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func RegisterSupplyChainEmployeeActionRoutes(auth *gin.RouterGroup, database *gorm.DB) {
	actionController := controller.NewSupplyChainEmployeeActionController(
		service.NewSupplyChainEmployeeActionService(repository.NewSupplyChainEmployeeActionRepositoryWithDB(database), newSupplyChainEmployeeEvidenceAuthorizer(database)),
	)
	auth.POST("/supply-chain/notifications/:notification_id/actions", actionController.Record)
}
