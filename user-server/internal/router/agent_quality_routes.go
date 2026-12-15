package router

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"hivemtk-user/internal/controller"
	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"
)

func setupAgentQualityReviewsRoutes(auth *gin.RouterGroup, gormDB *gorm.DB) {
	sampleRepository := repository.NewAgentQualitySampleRepository(gormDB)
	reviewService := service.NewAgentQualityReviewService(sampleRepository, service.NewCustomerPermissionService().Resolve)
	reviewController := controller.NewAgentQualityReviewController(reviewService)
	admin := auth.Group("/agent-quality/reviews", middleware.AdminAuthMiddleware())
	admin.GET("", reviewController.List)
	admin.POST("/:id/verdicts", reviewController.CreateVerdict)
}
