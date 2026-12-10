package router

import (
	"hivemtk-user/internal/controller"
	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func setupCustomerProfileAgentRoutes(auth *gin.RouterGroup, gormDB *gorm.DB) {
	ctl := controller.NewCustomerProfileAgentController(
		service.NewCustomerProfileAgentServiceWithRepo(repository.NewAIAgentRepositoryWithDB(gormDB)),
	)

	g := auth.Group("/manage/customer-profile-agents")
	{
		g.GET("", ctl.List)
		g.GET("/:id", ctl.Get)
	}
	admin := auth.Group("/manage/customer-profile-agents", middleware.AdminAuthMiddleware())
	{
		admin.POST("", ctl.Create)
		admin.PUT("/:id", ctl.Update)
		admin.DELETE("/:id", ctl.Delete)
	}
}
