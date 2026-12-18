package router

import (
	"hivemtk-user/internal/controller"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func RegisterSupplyChainReadonlyTraceRoutes(auth *gin.RouterGroup, database *gorm.DB) {
	traceController := controller.NewSupplyChainReadonlyTraceController(
		service.NewSupplyChainReadonlyTraceService(
			repository.NewSupplyChainReadonlyTraceRepositoryWithDB(database),
			repository.NewSupplyChainTraceRoleAuthorizerWithDB(database),
		),
	)
	auth.GET("/supply-chain/trace", traceController.GetTrace)
}
