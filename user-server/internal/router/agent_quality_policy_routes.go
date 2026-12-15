package router

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"hivemtk-user/internal/controller"
	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"
)

func setupAgentQualityPolicyRoutes(auth *gin.RouterGroup, db *gorm.DB) {
	policies := repository.NewAgentQualityPolicyRepository(db)
	policyService := service.NewAgentQualityPolicyService(policies, service.NewCustomerPermissionService().Resolve)
	policyController := controller.NewAgentQualityPolicyController(policyService)
	admin := auth.Group("/agent-quality/accounts", middleware.AdminAuthMiddleware())
	admin.GET("/:account_id/policy", policyController.Get)
	admin.PUT("/:account_id/policy", policyController.Update)
}
