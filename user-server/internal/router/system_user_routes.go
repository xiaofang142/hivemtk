package router

import (
	"hivemtk-user/internal/controller"
	"hivemtk-user/internal/middleware"

	"github.com/gin-gonic/gin"
)

func setupSystemUserRoutes(auth *gin.RouterGroup) {
	ctrl := controller.NewSystemUserAdminController()
	admin := auth.Group("/system/users", middleware.RequireAdminMiddleware())
	{
		admin.GET("", ctrl.GetUsers)
		admin.GET("/:id", ctrl.GetByID)
		admin.POST("", ctrl.Create)
		admin.PUT("/:id", ctrl.Update)
		admin.PUT("/:id/enabled", ctrl.SetEnabled)
		admin.PUT("/:id/password", ctrl.ResetPassword)
		admin.DELETE("/:id", ctrl.Delete)
	}
}

func setupRoleRoutes(auth *gin.RouterGroup) {
	ctrl := controller.NewRoleController()
	admin := auth.Group("/system/roles", middleware.RequireAdminMiddleware())
	{
		admin.GET("", ctrl.ListRoles)
		admin.GET("/:code", ctrl.GetRole)
		admin.GET("/:code/members", ctrl.ListMembers)
	}
}

func setupPermissionRoutes(auth *gin.RouterGroup) {
	auditCtrl := controller.NewPermissionAuditController()
	accountCtrl := controller.NewSystemUserAdminController()
	admin := auth.Group("/system/permissions", middleware.RequireAdminMiddleware())
	{
		admin.GET("/audit-logs", auditCtrl.ListAuditLogs)
		admin.PUT("/:id/enabled", deprecatedAccountRoute("/enabled"), accountCtrl.SetEnabled)
		admin.PUT("/:id/password", deprecatedAccountRoute("/password"), accountCtrl.ResetPassword)
	}
}

func deprecatedAccountRoute(suffix string) gin.HandlerFunc {
	return middleware.DeprecatedRoute(func(c *gin.Context) string {
		return "/api/system/users/" + c.Param("id") + suffix
	})
}
