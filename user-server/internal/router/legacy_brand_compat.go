package router

import (
	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/pkg/utils/response"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func legacyBrandCompat(ctx *gin.Context) {
	response.SuccessWithList(ctx, []any{}, 0)
}

func setupWhatsappRoutes(auth *gin.RouterGroup, _ *gorm.DB) {
	auth.GET("/whatsapp/accounts", legacyBrandCompat)
	auth.GET("/whatsapp/login-status", legacyBrandCompat)
	auth.GET("/whatsapp/drafts", legacyBrandCompat)
	auth.GET("/whatsapp/jobs", legacyBrandCompat)
	auth.GET("/whatsapp/jobs/:id", legacyBrandCompat)
	auth.GET("/whatsapp/jobs/:id/progress", legacyBrandCompat)
	auth.GET("/whatsapp/accounts/:id/login/status", legacyBrandCompat)
	auth.GET("/whatsapp/lead-groups", legacyBrandCompat)
	auth.GET("/whatsapp/group-messaging/status/:queue_id", legacyBrandCompat)
	auth.GET("/whatsapp/group-messaging/records", legacyBrandCompat)
	auth.GET("/whatsapp/templates", legacyBrandCompat)
	auth.GET("/whatsapp/templates/:id", legacyBrandCompat)

	admin := auth.Group("/whatsapp", middleware.AdminAuthMiddleware())
	admin.POST("/accounts", legacyBrandCompat)
	admin.PUT("/accounts/:id", legacyBrandCompat)
	admin.DELETE("/accounts/:id", legacyBrandCompat)
	admin.POST("/accounts/:id/login/start", legacyBrandCompat)
	admin.POST("/start-login", legacyBrandCompat)
	admin.POST("/drafts", legacyBrandCompat)
	admin.PUT("/drafts/:id", legacyBrandCompat)
	admin.DELETE("/drafts/:id", legacyBrandCompat)
	admin.POST("/jobs", legacyBrandCompat)
	admin.DELETE("/jobs/:id", legacyBrandCompat)
	admin.POST("/group-messaging/send", legacyBrandCompat)
	admin.GET("/group-messaging/senders", legacyBrandCompat)
	admin.POST("/group-messaging/send-confirmed", legacyBrandCompat)
	admin.POST("/bulk-send", legacyBrandCompat)
	admin.POST("/templates", legacyBrandCompat)
	admin.PUT("/templates/:id", legacyBrandCompat)
	admin.DELETE("/templates/:id", legacyBrandCompat)
}

func setupCommunityRoutes(auth *gin.RouterGroup, _ *gorm.DB) {
	auth.GET("/community/groups", legacyBrandCompat)
	auth.GET("/community/groups/:id", legacyBrandCompat)
	auth.GET("/community/members", legacyBrandCompat)
	auth.GET("/community/members/:id", legacyBrandCompat)
	auth.GET("/community/messages", legacyBrandCompat)
	auth.GET("/community/stats", legacyBrandCompat)

	admin := auth.Group("/community", middleware.AdminAuthMiddleware())
	admin.POST("/groups", legacyBrandCompat)
	admin.PUT("/groups/:id", legacyBrandCompat)
	admin.DELETE("/groups/:id", legacyBrandCompat)
	admin.POST("/members", legacyBrandCompat)
	admin.DELETE("/members/:id", legacyBrandCompat)
	admin.PUT("/members/:id", legacyBrandCompat)
	admin.POST("/import", legacyBrandCompat)
	admin.POST("/export", legacyBrandCompat)
}
