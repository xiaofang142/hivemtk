package router

import (
	"hivemtk-user/internal/controller"
	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func RegisterSupplyChainAccountGroupRoutes(auth *gin.RouterGroup, database *gorm.DB) {
	groupController := controller.NewSupplyChainAccountGroupController(
		service.NewSupplyChainAccountGroupService(repository.NewSupplyChainAccountGroupRepositoryWithDB(database)),
	)
	auth.GET("/supply-chain/account-notification-groups", middleware.RequireAdminMiddleware(), groupController.List)
	auth.PUT("/supply-chain/account-notification-groups/members", middleware.RequireAdminMiddleware(), groupController.ReplaceMembers)
}
