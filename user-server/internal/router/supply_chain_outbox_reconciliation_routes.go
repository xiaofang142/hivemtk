package router

import (
	"hivemtk-user/internal/controller"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func RegisterSupplyChainOutboxReconciliationRoutes(auth *gin.RouterGroup, database *gorm.DB) {
	reconciliationController := controller.NewSupplyChainOutboxReconciliationController(
		service.NewSupplyChainOutboxDeliveryService(repository.NewSupplyChainOutboxDeliveryRepositoryWithDB(database)),
	)
	auth.POST("/supply-chain/outbox/deliveries/:delivery_id/reconcile", reconciliationController.Reconcile)
}
