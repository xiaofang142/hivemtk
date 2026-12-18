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
	group := auth.Group("/supply-chain/notifications")
	group.POST("/:notification_id/actions", actionController.Record)
	group.POST("/:notification_id/opened", actionController.Opened)
	group.POST("/:notification_id/read", actionController.Read)
	group.POST("/:notification_id/source-clicked", actionController.SourceClicked)
}
