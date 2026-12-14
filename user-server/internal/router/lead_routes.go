package router

import (
	"hivemtk-user/internal/controller"
	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

// setupLeadRoutes US2 线索管理路由（T044）。
// 仅做 URL→Controller 映射 + 依赖装配：通知出口在装配点用 setter 注入，无内联闭包。
// 写口收在 AdminAuth 档；读口沿用 auth 组，数据范围由 LeadScopedListService 强制过滤。
//
// 2026-12-07：发掘规则（关键词/语义词/规则描述）的唯一写入口是「线索发现智能体」
// （/api/manage/lead-mining-agents），/manage/leads/rules 的读写口随「线索治理」页一并下线。
func setupLeadRoutes(auth *gin.RouterGroup) {
	archiveSvc := service.NewLeadClueArchiveService()
	archiveSvc.SetNotifier(service.NewLeadNotifyService())

	ctl := controller.NewLeadController(
		service.NewLeadEvidenceService(),
		service.NewLeadScopedListService(),
		archiveSvc,
		service.NewLeadMiningNotifyRouteService(),
	)
	ctl.SetNotifySenderOptionsService(service.NewLeadNotifySenderOptionsService())

	g := auth.Group("/manage/leads")
	{
		g.GET("/notify-routes", ctl.ListNotifyRoutes)
		g.GET("/messages", ctl.ListScopedMessages)
		g.GET("/customers", ctl.ListScopedCustomers)
		g.GET("/judgements/:judgement_id/hits", ctl.GetJudgementHits)
	}

	admin := auth.Group("/manage/leads", middleware.AdminAuthMiddleware())
	{
		admin.GET("/notify-senders", ctl.ListNotifySenders)
		admin.POST("/notify-routes", ctl.CreateNotifyRoute)
		admin.DELETE("/notify-routes/:route_id", ctl.DeleteNotifyRoute)
		admin.POST("/archive", ctl.Archive)
	}
}
