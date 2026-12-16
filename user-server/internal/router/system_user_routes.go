package router

import (
	"hivemtk-user/internal/controller"
	"hivemtk-user/internal/middleware"

	"github.com/gin-gonic/gin"
)

func setupSystemUserRoutes(auth *gin.RouterGroup) {
	ctrl := controller.NewSystemUserAdminController()
	notifyCtrl := controller.NewEmployeeNotifyController()
	admin := auth.Group("/system/users", middleware.RequireAdminMiddleware())
	{
		admin.GET("/notify-settings/overview", notifyCtrl.ListOverview)
		admin.GET("/notify-settings/identity-options", notifyCtrl.GetIdentityOptions)
		admin.GET("/notify-settings", notifyCtrl.GetTenantSettings)
		admin.PUT("/notify-settings", notifyCtrl.UpdateTenantSettings)
		admin.GET("", ctrl.GetUsers)
		admin.GET("/stats", ctrl.GetStats)
		admin.GET("/:id", ctrl.GetByID)
		admin.GET("/:id/notify-settings", notifyCtrl.GetUserSettings)
		admin.PUT("/:id/notify-settings", notifyCtrl.UpdateUserSettings)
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
		admin.PUT("/:id/enabled", middleware.DeprecatedRouteWithID("/api/system/users/", "/enabled"), accountCtrl.SetEnabled)
		admin.PUT("/:id/password", middleware.DeprecatedRouteWithID("/api/system/users/", "/password"), accountCtrl.ResetPassword)
	}
}
