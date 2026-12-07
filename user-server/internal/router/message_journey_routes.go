package router

import (
	"gorm.io/gorm"

	"hivemtk-user/internal/controller"
	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

// setupMessageJourneyRoutes 消息旅程监测（任务四）。
//
// 只读、管理员档：读的是全租户的接入/回复/判定/通知分母，属于运营排障面，
// 与「AI 观测与渠道健康」同一档位。仓储在装配点构造，controller 不碰 DB。
func setupMessageJourneyRoutes(auth *gin.RouterGroup, gormDB *gorm.DB) {
	svc := service.NewMessageJourneyService(repository.NewMessageJourneyRepository(gormDB))
	ctl := controller.NewMessageJourneyController(svc)

	admin := auth.Group("/message-journey", middleware.AdminAuthMiddleware())
	{
		admin.GET("", ctl.Snapshot)
	}
}
